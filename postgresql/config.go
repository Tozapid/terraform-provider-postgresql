package postgresql

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/blang/semver"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/retry"
	"github.com/lib/pq"
	"gocloud.dev/gcp"
	"gocloud.dev/gcp/cloudsql"
	"gocloud.dev/postgres"
	_ "gocloud.dev/postgres/awspostgres"
	"gocloud.dev/postgres/gcppostgres"
	"google.golang.org/api/impersonate"
)

type featureName uint

const (
	featureCreateRoleWith featureName = iota
	featureDatabaseOwnerRole
	featureDBAllowConnections
	featureDBIsTemplate
	featureFallbackApplicationName
	featureRLS
	featureSchemaCreateIfNotExist
	featureReplication
	featureExtension
	featurePrivileges
	featureProcedure
	featureRoutine
	featurePrivilegesOnSchemas
	featureForceDropDatabase
	featurePid
	featureBackendType
	featurePublishViaRoot
	featurePublicationSchemas
	featureEventTrigger
	featureEventTriggerLogin
	featureExecuteFunction
	featurePubTruncate
	featurePublication
	featurePubWithoutTruncate
	featureFunction
	featureServer
	featureCreateRoleSelfGrant
	featureSecurityLabel
	featureMaintainPrivilege
	featurePubAllSequences
	featurePubExceptTables
)

// versionRange is the PostgreSQL versions with a feature, with the range as
// written (e.g. ">=11.0.0") to tell it.
type versionRange struct {
	check semver.Range
	text  string
}

func newVersionRange(text string) versionRange {
	return versionRange{check: semver.MustParseRange(text), text: text}
}

var (
	dbRegistryLock sync.Mutex
	dbRegistry     map[string]*DBConnection = make(map[string]*DBConnection, 1)

	// Mapping of feature flags to versions
	featureSupported = map[featureName]versionRange{
		// CREATE ROLE WITH
		featureCreateRoleWith: newVersionRange(">=8.1.0"),

		// CREATE DATABASE has ALLOW_CONNECTIONS support
		featureDBAllowConnections: newVersionRange(">=9.5.0"),

		// CREATE DATABASE has IS_TEMPLATE support
		featureDBIsTemplate: newVersionRange(">=9.5.0"),

		// https://www.postgresql.org/docs/9.0/static/libpq-connect.html
		featureFallbackApplicationName: newVersionRange(">=9.0.0"),

		// CREATE SCHEMA IF NOT EXISTS
		featureSchemaCreateIfNotExist: newVersionRange(">=9.3.0"),

		// row-level security
		featureRLS: newVersionRange(">=9.5.0"),

		// CREATE ROLE has REPLICATION support.
		featureReplication: newVersionRange(">=9.1.0"),

		// CREATE EXTENSION support.
		featureExtension: newVersionRange(">=9.1.0"),

		// We do not support postgresql_grant and postgresql_default_privileges
		// for Postgresql < 9.
		featurePrivileges: newVersionRange(">=9.0.0"),

		// Object PROCEDURE support
		featureProcedure: newVersionRange(">=11.0.0"),

		// Object ROUTINE support
		featureRoutine: newVersionRange(">=11.0.0"),
		// ALTER DEFAULT PRIVILEGES has ON SCHEMAS support
		// for Postgresql >= 10
		featurePrivilegesOnSchemas: newVersionRange(">=10.0.0"),

		// DROP DATABASE WITH FORCE
		// for Postgresql >= 13
		featureForceDropDatabase: newVersionRange(">=13.0.0"),

		// Column procpid was replaced by pid in pg_stat_activity
		// for Postgresql >= 9.2 and above
		featurePid: newVersionRange(">=9.2.0"),

		// pg_stat_activity.backend_type and the role pg_signal_backend
		featureBackendType: newVersionRange(">=10.0.0"),

		// attribute publish_via_partition_root for partition is supported
		featurePublishViaRoot: newVersionRange(">=13.0.0"),

		// FOR TABLES IN SCHEMA in publications
		featurePublicationSchemas: newVersionRange(">=15.0.0"),

		featureEventTrigger:      newVersionRange(">=9.3.0"),
		featureEventTriggerLogin: newVersionRange(">=17.0.0"),
		// CREATE TRIGGER ... EXECUTE FUNCTION (EXECUTE PROCEDURE before)
		featureExecuteFunction: newVersionRange(">=11.0.0"),

		// attribute pubtruncate for publications is supported
		featurePubTruncate: newVersionRange(">=11.0.0"),

		// attribute pubtruncate for publications is supported
		featurePubWithoutTruncate: newVersionRange("<11.0.0"),

		// publication is Supported
		featurePublication: newVersionRange(">=10.0.0"),

		// We do not support CREATE FUNCTION for Postgresql < 8.4
		featureFunction: newVersionRange(">=8.4.0"),
		// CREATE SERVER support
		featureServer: newVersionRange(">=10.0.0"),

		featureDatabaseOwnerRole: newVersionRange(">=15.0.0"),

		// New privileges rules in version 16
		// https://www.postgresql.org/docs/16/release-16.html#RELEASE-16-PRIVILEGES
		featureCreateRoleSelfGrant: newVersionRange(">=16.0.0"),
		featureSecurityLabel:       newVersionRange(">=11.0.0"),

		// MAINTAIN privilege on tables (PG 17+)
		featureMaintainPrivilege: newVersionRange(">=17.0.0"),

		// CREATE PUBLICATION ... FOR ALL SEQUENCES (PG 19+)
		featurePubAllSequences: newVersionRange(">=19.0.0"),

		// CREATE PUBLICATION ... FOR ALL TABLES EXCEPT (TABLE ...) (PG 19+)
		featurePubExceptTables: newVersionRange(">=19.0.0"),
	}
)

type DBConnection struct {
	*sql.DB

	client *Client

	// version is the version number of the database as determined by parsing the
	// output of `SELECT VERSION()`.x
	version semver.Version
}

// featureSupported returns true if a given feature is supported or not. This is
// slightly different from Config's featureSupported in that here we're
// evaluating against the fingerprinted version, not the expected version.
func (db *DBConnection) featureSupported(name featureName) bool {
	fn, found := featureSupported[name]
	if !found {
		// panic'ing because this is a provider-only bug
		panic(fmt.Sprintf("unknown feature flag %v", name))
	}

	return fn.check(db.version)
}

// isSuperuser returns true if connected user is a Postgres SUPERUSER
func (db *DBConnection) isSuperuser() (bool, error) {
	var superuser bool

	if err := db.QueryRow("SELECT rolsuper FROM pg_roles WHERE rolname = CURRENT_USER").Scan(&superuser); err != nil {
		return false, fmt.Errorf("could not check if current user is superuser: %w", err)
	}

	return superuser, nil
}

type ClientCertificateConfig struct {
	CertificatePath string
	KeyPath         string
	SSLInline       bool
}

// Config - provider config
type Config struct {
	Scheme           string
	Host             string
	Port             int
	Username         string
	Password         string
	DatabaseUsername string
	// Role the connections act as (SET ROLE), e.g. a NOLOGIN group role.
	Role                          string
	Superuser                     bool
	SSLMode                       string
	ApplicationName               string
	Timeout                       int
	ConnectTimeoutSec             int
	MaxConnRetries                int
	ConnectionRetryTimeoutSeconds int
	ConnMaxLifetimeSeconds        int
	MaxConns                      int
	ExpectedVersion               semver.Version
	SSLClientCert                 *ClientCertificateConfig
	SSLRootCertPath               string
	// SSLInline: SSLClientCert and SSLRootCertPath hold the PEM data, not
	// file paths (see inlineSSLFiles).
	SSLInline                       bool
	GCPIAMImpersonateServiceAccount string
}

// Client struct holding connection string
type Client struct {
	// Configuration for the client
	config Config

	databaseName string
}

// NewClient returns client config for the specified database.
func (c *Config) NewClient(database string) *Client {
	return &Client{
		config:       *c,
		databaseName: database,
	}
}

// featureSupported returns true if a given feature is supported or not.  This
// is slightly different from Client's featureSupported in that here we're
// evaluating against the expected version, not the fingerprinted version.
func (c *Config) featureSupported(name featureName) bool {
	fn, found := featureSupported[name]
	if !found {
		// panic'ing because this is a provider-only bug
		panic(fmt.Sprintf("unknown feature flag %v", name))
	}

	return fn.check(c.ExpectedVersion)
}

// usesLibPQ tells whether lib/pq opens the connections (and applies sslmode,
// sslrootcert and connect_timeout). awspostgres goes through GoCloud, which
// ignores them, unless sslmode is set (cyrilgdn/terraform-provider-postgresql#343).
func (c *Config) usesLibPQ() bool {
	return c.Scheme == "postgres" || (c.Scheme == "awspostgres" && c.SSLMode != "")
}

func (c *Config) connParams() []string {
	params := map[string]string{}

	// sslmode and connect_timeout are not allowed with gocloud
	// (TLS is provided by gocloud directly)
	if c.usesLibPQ() {
		params["sslmode"] = c.SSLMode
		params["connect_timeout"] = strconv.Itoa(c.ConnectTimeoutSec)
	}

	if c.featureSupported(featureFallbackApplicationName) {
		params["fallback_application_name"] = c.ApplicationName
	}
	if c.SSLClientCert != nil {
		params["sslcert"] = c.SSLClientCert.CertificatePath
		params["sslkey"] = c.SSLClientCert.KeyPath
	}

	if c.SSLRootCertPath != "" {
		params["sslrootcert"] = c.SSLRootCertPath
	}

	// lib/pq reads sslcert, sslkey and sslrootcert all as contents or all as
	// paths: inlineSSLFiles makes them alike.
	if c.SSLInline {
		params["sslinline"] = "true"
	}

	// Every connection of the pool acts as the role from its start, as
	// SET ROLE would (cyrilgdn/terraform-provider-postgresql#604).
	if c.Role != "" {
		params["options"] = "-c role=" + escapeConnOption(c.Role)
	}

	paramsArray := []string{}
	for key, value := range params {
		paramsArray = append(paramsArray, fmt.Sprintf("%s=%s", key, url.QueryEscape(value)))
	}

	return paramsArray
}

func (c *Config) connStr(database string) string {
	host := c.Host
	// For GCP, support both project/region/instance and project:region:instance
	// (The second one allows to use the output of google_sql_database_instance as host
	if c.Scheme == "gcppostgres" {
		host = strings.ReplaceAll(host, ":", "/")
	}

	scheme := c.Scheme
	if c.usesLibPQ() {
		scheme = "postgres"
	}
	connStr := fmt.Sprintf(
		"%s://%s:%s@%s:%d/%s?%s",
		scheme,
		url.PathEscape(c.Username),
		url.PathEscape(c.Password),
		host,
		c.Port,
		database,
		strings.Join(c.connParams(), "&"),
	)

	return connStr
}

func (c *Config) getDatabaseUsername() string {
	// With a role set, it is the current user of every statement.
	if c.Role != "" {
		return c.Role
	}
	if c.DatabaseUsername != "" {
		return c.DatabaseUsername
	}
	return c.Username
}

// Connect returns a copy to an sql.Open()'ed database connection wrapped in a DBConnection struct.
// Callers must return their database resources. Use of QueryRow() or Exec() is encouraged.
// Query() must have their rows.Close()'ed.
func (c *Client) Connect() (*DBConnection, error) {
	ctx := context.Background()
	dsn := c.config.connStr(c.databaseName)

	dbRegistryLock.Lock()
	conn, found := dbRegistry[dsn]
	dbRegistryLock.Unlock()
	if found {
		return conn, nil
	}

	// Dialing and retrying happen outside the lock so a slow/flaky connection
	// to one DSN doesn't stall Connect() calls for other DSNs.
	db, err := c.connectWithRetry(ctx, proxyDriverName, dsn)
	if err != nil {
		return nil, err
	}

	// We don't want to retain connection
	// So when we connect on a specific database which might be managed by terraform,
	// we don't keep opened connection in case of the db has to be dropped in the plan.
	db.SetMaxIdleConns(0)
	db.SetMaxOpenConns(c.config.MaxConns)
	db.SetConnMaxLifetime(time.Duration(c.config.ConnMaxLifetimeSeconds) * time.Second)

	defaultVersion, _ := semver.Parse(defaultExpectedPostgreSQLVersion)
	version := &c.config.ExpectedVersion
	if defaultVersion.Equals(c.config.ExpectedVersion) {
		// Version hint not set by user, need to fingerprint
		version, err = fingerprintCapabilities(db)
		if err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("error detecting capabilities: %w", err)
		}
	}

	conn = &DBConnection{
		db,
		c,
		*version,
	}

	dbRegistryLock.Lock()
	defer dbRegistryLock.Unlock()
	if existing, found := dbRegistry[dsn]; found {
		// Another goroutine won the race and already published a connection
		// for this DSN; keep that one and discard ours.
		_ = db.Close()
		return existing, nil
	}
	dbRegistry[dsn] = conn
	return conn, nil
}

// connectWithRetry opens a connection to dsn, retrying transient failures up
// to c.config.MaxConnRetries times or until c.config.ConnectionRetryTimeoutSeconds
// elapses, whichever comes first. postgresDriverName is the database/sql
// driver used for the "postgres" scheme (overridable by tests).
func (c *Client) connectWithRetry(ctx context.Context, postgresDriverName, dsn string) (*sql.DB, error) {
	var db *sql.DB
	var err error
	retryCount := 0

	connectRetryTimeout := time.Duration(c.config.ConnectionRetryTimeoutSeconds) * time.Second
	retryError := retry.RetryContext(ctx, connectRetryTimeout, func() *retry.RetryError {
		if c.config.usesLibPQ() {
			db, err = sql.Open(postgresDriverName, dsn)
		} else if c.config.Scheme == "gcppostgres" && c.config.GCPIAMImpersonateServiceAccount != "" {
			db, err = openImpersonatedGCPDBConnection(ctx, dsn, c.config.GCPIAMImpersonateServiceAccount)
		} else {
			db, err = postgres.Open(ctx, dsn)
		}
		if err == nil {
			err = db.PingContext(ctx)
		}

		if err == nil {
			return nil
		}

		if db != nil {
			_ = db.Close()
			db = nil
		}

		if !isRetryableConnectionError(err) || retryCount >= c.config.MaxConnRetries {
			return retry.NonRetryableError(err)
		}
		retryCount++
		return retry.RetryableError(err)
	})
	if retryError != nil {
		errString := maskPassword(retryError.Error(), c.config.Password)
		return nil, fmt.Errorf("error connecting to PostgreSQL server %s (scheme: %s): %s", c.config.Host, c.config.Scheme, errString)
	}

	return db, nil
}

// isRetryableConnectionError reports whether a connection failure is likely
// transient (network blips, server not ready yet) as opposed to a
// configuration error (bad credentials, unknown database) that will not be
// fixed by retrying.
func isRetryableConnectionError(err error) bool {
	if pqErr, ok := errors.AsType[*pq.Error](err); ok {
		switch pqErr.Code.Class() {
		case "28", // Invalid Authorization Specification
			"3D": // Invalid Catalog Name
			return false
		}
	}
	return true
}

// fingerprintCapabilities queries PostgreSQL to populate a local catalog of
// capabilities.  This is only run once per Client.
func fingerprintCapabilities(db *sql.DB) (*semver.Version, error) {
	var pgVersion string
	err := db.QueryRow(`SELECT VERSION()`).Scan(&pgVersion)
	if err != nil {
		return nil, fmt.Errorf("error PostgreSQL version: %w", err)
	}

	// PostgreSQL 9.2.21 on x86_64-apple-darwin16.5.0, compiled by Apple LLVM version 8.1.0 (clang-802.0.42), 64-bit
	// PostgreSQL 9.6.7, compiled by Visual C++ build 1800, 64-bit
	fields := strings.FieldsFunc(pgVersion, func(c rune) bool {
		return unicode.IsSpace(c) || c == ','
	})
	if len(fields) < 2 {
		return nil, fmt.Errorf("error determining the server version: %q", pgVersion)
	}

	version, err := parseServerVersion(fields[1])
	if err != nil {
		return nil, fmt.Errorf("error parsing version: %w", err)
	}

	return &version, nil
}

// parseServerVersion reads the version that version() gives, e.g. "17.2",
// "9.6.24" or, before a major release, "19beta1", "19rc1" or "19devel". A
// pre-release counts as the release itself: its features are those of the
// release, and "19beta1" is not a semantic version.
func parseServerVersion(text string) (semver.Version, error) {
	end := strings.IndexFunc(text, func(c rune) bool {
		return c != '.' && !unicode.IsDigit(c)
	})
	if end == 0 {
		return semver.Version{}, fmt.Errorf("no version number in %q", text)
	}
	if end > 0 {
		text = text[:end]
	}
	return semver.ParseTolerant(strings.TrimSuffix(text, "."))
}

func openImpersonatedGCPDBConnection(ctx context.Context, dsn string, targetServiceAccountEmail string) (*sql.DB, error) {
	ts, err := impersonate.CredentialsTokenSource(ctx, impersonate.CredentialsConfig{
		TargetPrincipal: targetServiceAccountEmail,
		Scopes:          []string{"https://www.googleapis.com/auth/sqlservice.admin"},
	})
	if err != nil {
		return nil, fmt.Errorf("error creating token source with service account impersonation of %s: %w", targetServiceAccountEmail, err)
	}
	client, err := gcp.NewHTTPClient(gcp.DefaultTransport(), ts)
	if err != nil {
		return nil, fmt.Errorf("error creating HTTP client with service account impersonation of %s: %w", targetServiceAccountEmail, err)
	}
	certSource := cloudsql.NewCertSourceWithIAM(client, ts)
	opener := gcppostgres.URLOpener{CertSource: certSource}
	dbURL, err := url.Parse(dsn)
	if err != nil {
		return nil, fmt.Errorf("error parsing connection string: %w", err)
	}
	return opener.OpenPostgresURL(ctx, dbURL)
}

// maskPassword hides every escaped form of password in an error message
// (cyrilgdn/terraform-provider-postgresql#428).
func maskPassword(message, password string) string {
	if password == "" {
		return message
	}
	forms := []string{password, url.PathEscape(password), url.QueryEscape(password), url.UserPassword("", password).String()[1:]}
	for _, form := range forms {
		if form != "" {
			message = strings.ReplaceAll(message, form, "XXXX")
		}
	}
	return message
}

// escapeConnOption escapes a value of the libpq "options" parameter, where
// spaces separate the options.
func escapeConnOption(value string) string {
	return strings.NewReplacer(`\`, `\\`, " ", `\ `).Replace(value)
}

// isPEM tells a PEM value (the data) from a file path.
func isPEM(value string) bool {
	return strings.Contains(value, "-----BEGIN ")
}

// inlineSSLFiles lets sslrootcert be the PEM data itself
// (cyrilgdn/terraform-provider-postgresql#253). lib/pq takes the certificates
// all as data (sslinline, only with a client certificate) or all as paths, so
// a root certificate file is read for an inline client certificate, and root
// certificate data is written to a file otherwise.
func inlineSSLFiles(config *Config) error {
	if config.SSLClientCert != nil && config.SSLClientCert.SSLInline {
		config.SSLInline = true
		if config.SSLRootCertPath != "" && !isPEM(config.SSLRootCertPath) {
			data, err := os.ReadFile(config.SSLRootCertPath)
			if err != nil {
				return fmt.Errorf("could not read sslrootcert: %w", err)
			}
			config.SSLRootCertPath = string(data)
		}
		return nil
	}
	if isPEM(config.SSLRootCertPath) {
		path, err := writeCAFile(config.SSLRootCertPath)
		if err != nil {
			return fmt.Errorf("could not write sslrootcert to a file: %w", err)
		}
		config.SSLRootCertPath = path
	}
	return nil
}

// writeCAFile writes PEM data to a file of the user's cache directory named
// by its hash, and returns its path: the same data, the same file, so runs do
// not pile up files. A file there with other data is replaced.
func writeCAFile(data string) (string, error) {
	base, err := os.UserCacheDir()
	if err != nil {
		base = os.TempDir()
	}
	dir := filepath.Join(base, "terraform-provider-postgresql")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(data))
	path := filepath.Join(dir, "sslrootcert-"+hex.EncodeToString(sum[:8])+".pem")
	if existing, err := os.ReadFile(path); err == nil && string(existing) == data {
		return path, nil
	}
	// Written aside and renamed: a concurrent reader sees the whole file.
	tmp, err := os.CreateTemp(dir, "sslrootcert-*.tmp")
	if err != nil {
		return "", err
	}
	defer func() { _ = os.Remove(tmp.Name()) }() // gone once renamed
	if _, err := tmp.WriteString(data); err != nil {
		_ = tmp.Close()
		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}
	return path, os.Rename(tmp.Name(), path)
}

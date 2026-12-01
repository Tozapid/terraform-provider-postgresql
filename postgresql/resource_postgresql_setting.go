package postgresql

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"regexp"
	"strings"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/lib/pq"
)

// Configuration parameters set on a role, a role in a database, or a database
// (ALTER ROLE ... [IN DATABASE ...] SET / ALTER DATABASE ... SET), kept in
// pg_db_role_setting. One resource per parameter, so that parameters set
// elsewhere are left alone.

const (
	settingRoleAttr     = "role"
	settingDatabaseAttr = "database"
	settingNameAttr     = "name"
	settingValueAttr    = "value"
)

// settingNamePattern is a parameter name, possibly qualified by an extension
// (pgaudit.log). It is put in the statement as it is, so it must not need
// quoting.
var settingNamePattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_$]*(\.[A-Za-z_][A-Za-z0-9_$]*)*$`)

// listSettings take a list of values. Given as one quoted string, PostgreSQL
// would keep it as a single element ('a, b' becomes the schema "a, b"), so
// their value is split on commas and each element passed on its own.
var listSettings = map[string]bool{
	"search_path":               true,
	"temp_tablespaces":          true,
	"session_preload_libraries": true,
	"local_preload_libraries":   true,
}

func resourcePostgreSQLRoleSetting() *schema.Resource {
	return &schema.Resource{
		Create: PGResourceFunc(resourcePostgreSQLSettingCreate),
		Read:   PGResourceFunc(resourcePostgreSQLSettingRead),
		Update: PGResourceFunc(resourcePostgreSQLSettingUpdate),
		Delete: PGResourceFunc(resourcePostgreSQLSettingDelete),
		Importer: &schema.ResourceImporter{
			StateContext: importSetting(true),
		},

		Schema: map[string]*schema.Schema{
			settingRoleAttr: {
				Type:        schema.TypeString,
				Required:    true,
				ForceNew:    true,
				Description: "The role the parameter is set for.",
			},
			settingDatabaseAttr: {
				Type:        schema.TypeString,
				Optional:    true,
				ForceNew:    true,
				Description: "Only when the role is connected to this database (ALTER ROLE ... IN DATABASE). All databases when not set.",
			},
			settingNameAttr:  settingNameSchema(),
			settingValueAttr: settingValueSchema(),
		},
	}
}

func resourcePostgreSQLDatabaseSetting() *schema.Resource {
	return &schema.Resource{
		Create: PGResourceFunc(resourcePostgreSQLSettingCreate),
		Read:   PGResourceFunc(resourcePostgreSQLSettingRead),
		Update: PGResourceFunc(resourcePostgreSQLSettingUpdate),
		Delete: PGResourceFunc(resourcePostgreSQLSettingDelete),
		Importer: &schema.ResourceImporter{
			StateContext: importSetting(false),
		},

		Schema: map[string]*schema.Schema{
			settingDatabaseAttr: {
				Type:        schema.TypeString,
				Required:    true,
				ForceNew:    true,
				Description: "The database the parameter is set for, for every role.",
			},
			settingNameAttr:  settingNameSchema(),
			settingValueAttr: settingValueSchema(),
		},
	}
}

func settingNameSchema() *schema.Schema {
	return &schema.Schema{
		Type:     schema.TypeString,
		Required: true,
		ForceNew: true,
		ValidateFunc: func(v any, k string) ([]string, []error) {
			if !settingNamePattern.MatchString(v.(string)) {
				return nil, []error{fmt.Errorf("%s must be a parameter name, e.g. statement_timeout or pgaudit.log: %q", k, v)}
			}
			return nil, nil
		},
		// PostgreSQL keeps the canonical spelling of built-in parameters
		// (timezone becomes TimeZone).
		DiffSuppressFunc: func(_, old, new string, _ *schema.ResourceData) bool {
			return strings.EqualFold(old, new)
		},
		Description: "The name of the configuration parameter, e.g. statement_timeout or pgaudit.log.",
	}
}

func settingValueSchema() *schema.Schema {
	return &schema.Schema{
		Type:     schema.TypeString,
		Required: true,
		Description: "The value, as given to SET. List parameters (search_path, temp_tablespaces, " +
			"session_preload_libraries, local_preload_libraries) take a comma-separated list.",
		DiffSuppressFunc: func(_, old, new string, d *schema.ResourceData) bool {
			return normalizeSettingValue(d.Get(settingNameAttr).(string), old) ==
				normalizeSettingValue(d.Get(settingNameAttr).(string), new)
		},
	}
}

// settingTarget is the SQL object a parameter is set on.
func settingTarget(d *schema.ResourceData) string {
	role, _ := d.Get(settingRoleAttr).(string)
	database := d.Get(settingDatabaseAttr).(string)
	switch {
	case role != "" && database != "":
		return fmt.Sprintf("ROLE %s IN DATABASE %s", pq.QuoteIdentifier(role), pq.QuoteIdentifier(database))
	case role != "":
		return "ROLE " + pq.QuoteIdentifier(role)
	default:
		return "DATABASE " + pq.QuoteIdentifier(database)
	}
}

// splitSettingList splits the value of a list parameter into its elements,
// without the quotes PostgreSQL puts only where needed ("$user", public).
func splitSettingList(value string) []string {
	var items []string
	for _, item := range strings.Split(value, ",") {
		items = append(items, strings.Trim(strings.TrimSpace(item), `"`))
	}
	return items
}

// settingValueSQL renders the value for SET ... TO.
func settingValueSQL(name, value string) string {
	if !listSettings[strings.ToLower(name)] {
		return pq.QuoteLiteral(value)
	}
	items := splitSettingList(value)
	for i, item := range items {
		items[i] = pq.QuoteLiteral(item)
	}
	return strings.Join(items, ", ")
}

// normalizeSettingValue makes a configured value comparable with the one
// PostgreSQL keeps.
func normalizeSettingValue(name, value string) string {
	if !listSettings[strings.ToLower(name)] {
		return value
	}
	return strings.Join(splitSettingList(value), ", ")
}

// lockSetting serializes changes of the same pg_db_role_setting row, which
// otherwise fail with "tuple concurrently updated" when applied in parallel.
func lockSetting(txn *sql.Tx, d *schema.ResourceData) error {
	if err := pgLockPrivileges(txn); err != nil {
		return err
	}
	if role, _ := d.Get(settingRoleAttr).(string); role != "" {
		return pgLockRole(txn, role)
	}
	return pgLockDatabase(txn, d.Get(settingDatabaseAttr).(string))
}

func setSetting(db *DBConnection, d *schema.ResourceData) error {
	name := d.Get(settingNameAttr).(string)
	txn, err := startTransaction(db.client, "")
	if err != nil {
		return err
	}
	defer deferredRollback(txn)

	if err := lockSetting(txn, d); err != nil {
		return err
	}

	query := fmt.Sprintf("ALTER %s SET %s TO %s", settingTarget(d), name, settingValueSQL(name, d.Get(settingValueAttr).(string)))
	if _, err := txn.Exec(query); err != nil {
		return fmt.Errorf("could not set %s on %s: %w", name, settingTarget(d), err)
	}
	return txn.Commit()
}

func resourcePostgreSQLSettingCreate(db *DBConnection, d *schema.ResourceData) error {
	if err := setSetting(db, d); err != nil {
		return err
	}
	d.SetId(settingID(d))
	return resourcePostgreSQLSettingRead(db, d)
}

func resourcePostgreSQLSettingUpdate(db *DBConnection, d *schema.ResourceData) error {
	if err := setSetting(db, d); err != nil {
		return err
	}
	return resourcePostgreSQLSettingRead(db, d)
}

func resourcePostgreSQLSettingDelete(db *DBConnection, d *schema.ResourceData) error {
	name := d.Get(settingNameAttr).(string)
	txn, err := startTransaction(db.client, "")
	if err != nil {
		return err
	}
	defer deferredRollback(txn)

	if err := lockSetting(txn, d); err != nil {
		return err
	}

	query := fmt.Sprintf("ALTER %s RESET %s", settingTarget(d), name)
	if _, err := txn.Exec(query); err != nil {
		var pqErr *pq.Error
		// The role or the database is already gone, and the parameter with it.
		if errors.As(err, &pqErr) && (pqErr.Code == "42704" || pqErr.Code == "3D000") {
			return nil
		}
		return fmt.Errorf("could not reset %s on %s: %w", name, settingTarget(d), err)
	}
	return txn.Commit()
}

func resourcePostgreSQLSettingRead(db *DBConnection, d *schema.ResourceData) error {
	role, _ := d.Get(settingRoleAttr).(string)
	database := d.Get(settingDatabaseAttr).(string)
	name := d.Get(settingNameAttr).(string)

	// A missing role or database: the parameter is gone with it.
	var roleOID, databaseOID sql.NullInt64
	err := db.QueryRow(
		`SELECT (SELECT oid FROM pg_catalog.pg_roles WHERE rolname = $1),
		        (SELECT oid FROM pg_catalog.pg_database WHERE datname = $2)`,
		role, database,
	).Scan(&roleOID, &databaseOID)
	if err != nil {
		return fmt.Errorf("could not look up %s: %w", settingTarget(d), err)
	}
	if (role != "" && !roleOID.Valid) || (database != "" && !databaseOID.Valid) {
		log.Printf("[WARN] %s not found, parameter %s removed from state", settingTarget(d), name)
		d.SetId("")
		return nil
	}

	var config []string
	err = db.QueryRow(
		"SELECT setconfig FROM pg_catalog.pg_db_role_setting WHERE setrole = $1 AND setdatabase = $2",
		roleOID.Int64, databaseOID.Int64,
	).Scan(pq.Array(&config))
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("could not read the parameters of %s: %w", settingTarget(d), err)
	}

	for _, entry := range config {
		key, value, ok := strings.Cut(entry, "=")
		if ok && strings.EqualFold(key, name) {
			d.Set(settingValueAttr, value)
			return nil
		}
	}

	log.Printf("[WARN] parameter %s not set on %s, removed from state", name, settingTarget(d))
	d.SetId("")
	return nil
}

// settingID is "<role>|<database>|<name>" for a role, "<database>|<name>" for a
// database: names may contain dots, not pipes.
func settingID(d *schema.ResourceData) string {
	if role, ok := d.Get(settingRoleAttr).(string); ok {
		return strings.Join([]string{role, d.Get(settingDatabaseAttr).(string), d.Get(settingNameAttr).(string)}, "|")
	}
	return strings.Join([]string{d.Get(settingDatabaseAttr).(string), d.Get(settingNameAttr).(string)}, "|")
}

// importSetting reads the ID of settingID: "<role>|<database>|<name>" (database
// empty for every database) or "<database>|<name>".
func importSetting(forRole bool) schema.StateContextFunc {
	return func(_ context.Context, d *schema.ResourceData, _ any) ([]*schema.ResourceData, error) {
		parts := strings.Split(d.Id(), "|")
		switch {
		case forRole && len(parts) == 3 && parts[0] != "" && parts[2] != "":
			d.Set(settingRoleAttr, parts[0])
			if parts[1] != "" {
				d.Set(settingDatabaseAttr, parts[1])
			}
			d.Set(settingNameAttr, parts[2])
		case !forRole && len(parts) == 2 && parts[0] != "" && parts[1] != "":
			d.Set(settingDatabaseAttr, parts[0])
			d.Set(settingNameAttr, parts[1])
		case forRole:
			return nil, fmt.Errorf("role setting ID %q has not the expected format '<role>|<database>|<name>' (database may be empty)", d.Id())
		default:
			return nil, fmt.Errorf("database setting ID %q has not the expected format '<database>|<name>'", d.Id())
		}
		return []*schema.ResourceData{d}, nil
	}
}

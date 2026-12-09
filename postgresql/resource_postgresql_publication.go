package postgresql

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"sort"
	"strings"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
	"github.com/lib/pq"
)

const (
	pubNameAttr                    = "name"
	pubOwnerAttr                   = "owner"
	pubDatabaseAttr                = "database"
	pubAllTablesAttr               = "all_tables"
	pubAllSequencesAttr            = "all_sequences"
	pubExceptTablesAttr            = "except_tables"
	pubTablesAttr                  = "tables"
	pubSchemasAttr                 = "schemas"
	pubDropCascadeAttr             = "drop_cascade"
	pubPublishAttr                 = "publish_param"
	pubPublishViaPartitionRootAttr = "publish_via_partition_root_param"
)

func resourcePostgreSQLPublication() *schema.Resource {
	return &schema.Resource{
		Create: PGResourceFunc(resourcePostgreSQLPublicationCreate),
		Read:   PGResourceFunc(resourcePostgreSQLPublicationRead),
		Delete: PGResourceFunc(resourcePostgreSQLPublicationDelete),
		Update: PGResourceFunc(resourcePostgreSQLPublicationUpdate),
		Exists: PGResourceExistsFunc(resourcePostgreSQLPublicationExists),
		Importer: &schema.ResourceImporter{
			StateContext: schema.ImportStatePassthroughContext,
		},
		CustomizeDiff: customizeDiffPublication,

		Schema: map[string]*schema.Schema{
			commentAttr: commentSchema("publication"),
			pubNameAttr: {
				Type:         schema.TypeString,
				Required:     true,
				ForceNew:     false,
				ValidateFunc: validation.StringIsNotEmpty,
			},
			pubDatabaseAttr: {
				Type:        schema.TypeString,
				Optional:    true,
				Computed:    true,
				ForceNew:    true,
				Description: "Sets the database to add the publication for",
			},
			pubOwnerAttr: {
				Type:         schema.TypeString,
				Optional:     true,
				Computed:     true,
				ForceNew:     false,
				Description:  "Sets the owner of the publication",
				ValidateFunc: validation.StringIsNotEmpty,
			},
			pubTablesAttr: {
				Type:          schema.TypeSet,
				Optional:      true,
				Computed:      true,
				ForceNew:      false,
				Elem:          &schema.Schema{Type: schema.TypeString},
				Description:   "Sets the tables list to publish",
				ConflictsWith: []string{pubAllTablesAttr, pubAllSequencesAttr},
			},
			pubSchemasAttr: {
				Type:          schema.TypeSet,
				Optional:      true,
				Elem:          &schema.Schema{Type: schema.TypeString},
				Description:   "Publishes every current and future table of these schemas (FOR TABLES IN SCHEMA). Requires PostgreSQL 15 or above.",
				ConflictsWith: []string{pubAllTablesAttr, pubAllSequencesAttr},
			},
			pubAllTablesAttr: {
				Type:        schema.TypeBool,
				Optional:    true,
				Computed:    true,
				ForceNew:    true,
				Description: "Sets the tables list to publish to ALL tables",
			},
			pubAllSequencesAttr: {
				Type:        schema.TypeBool,
				Optional:    true,
				Computed:    true,
				ForceNew:    true,
				Description: "Publishes every current and future sequence of the database (FOR ALL SEQUENCES). Requires PostgreSQL 19 or above.",
			},
			pubExceptTablesAttr: {
				Type:         schema.TypeSet,
				Optional:     true,
				Elem:         &schema.Schema{Type: schema.TypeString},
				RequiredWith: []string{pubAllTablesAttr},
				Description:  "Tables left out of an ALL TABLES publication (FOR ALL TABLES EXCEPT). Requires PostgreSQL 19 or above.",
			},
			pubPublishAttr: {
				Type:        schema.TypeList,
				Optional:    true,
				Computed:    true,
				MinItems:    1,
				Elem:        &schema.Schema{Type: schema.TypeString},
				Description: "Sets which DML operations will be published",
			},
			pubPublishViaPartitionRootAttr: {
				Type:        schema.TypeBool,
				Optional:    true,
				ForceNew:    false,
				Description: "Sets whether changes in a partitioned table using the identity and schema of the partitioned table",
			},
			pubDropCascadeAttr: {
				Type:        schema.TypeBool,
				Optional:    true,
				Default:     false,
				Description: "When true, will also drop all the objects that depend on the publication, and in turn all objects that depend on those objects",
			},
		},
	}
}

func resourcePostgreSQLPublicationUpdate(db *DBConnection, d *schema.ResourceData) error {
	if !db.featureSupported(featurePublication) {
		return fmt.Errorf(
			"postgresql_publication resource is not supported for this Postgres version (%s)",
			db.version,
		)
	}

	database := getDatabaseForPublication(d, db.client.databaseName)
	txn, err := startTransaction(db.client, database)
	if err != nil {
		return fmt.Errorf("could not start transaction: %w", err)
	}

	defer deferredRollback(txn)

	if err := setPubOwner(txn, d); err != nil {
		return fmt.Errorf("could not update publication owner: %w", err)
	}

	if err := setPubTables(txn, d, db.featureSupported(featurePublicationSchemas)); err != nil {
		return fmt.Errorf("could not update publication tables: %w", err)
	}

	if err := setPubExceptTables(txn, d, db); err != nil {
		return fmt.Errorf("could not update publication excepted tables: %w", err)
	}

	if err := setPubParams(txn, d, db.featureSupported(featurePublishViaRoot)); err != nil {
		return fmt.Errorf("could not update publication tables: %w", err)
	}

	if err := setPubName(txn, d); err != nil {
		return fmt.Errorf("could not update publication name: %w", err)
	}

	if err := setCommentAsOwner(txn, d,
		"PUBLICATION "+pq.QuoteIdentifier(d.Get(pubNameAttr).(string)), d.Get(pubOwnerAttr).(string),
	); err != nil {
		return err
	}

	if err = txn.Commit(); err != nil {
		return fmt.Errorf("error updating publication: %w", err)
	}
	return resourcePostgreSQLPublicationReadImpl(db, d)
}

func setPubName(txn *sql.Tx, d *schema.ResourceData) error {
	if !d.HasChange(pubNameAttr) {
		return nil
	}
	oraw, nraw := d.GetChange(pubNameAttr)
	o := oraw.(string)
	n := nraw.(string)
	database := d.Get(pubDatabaseAttr).(string)
	sql := fmt.Sprintf("ALTER PUBLICATION %s RENAME TO %s", pq.QuoteIdentifier(o), pq.QuoteIdentifier(n))
	if _, err := txn.Exec(sql); err != nil {
		return fmt.Errorf("error updating publication name: %w", err)
	}
	d.SetId(generatePublicationID(d, database))
	return nil
}

func setPubOwner(txn *sql.Tx, d *schema.ResourceData) error {
	if !d.HasChange(pubOwnerAttr) {
		return nil
	}

	_, nraw := d.GetChange(pubOwnerAttr)
	n := nraw.(string)
	pubName := d.Get(pubNameAttr).(string)

	sql := fmt.Sprintf("ALTER PUBLICATION %s OWNER TO %s", pubName, n)
	if _, err := txn.Exec(sql); err != nil {
		return fmt.Errorf("error updating publication owner: %w", err)
	}
	return nil
}

// customizeDiffPublication marks the tables of an ALL TABLES publication as
// known after apply when its excepted tables change: they are the tables it
// publishes, read back from the server.
func customizeDiffPublication(_ context.Context, d *schema.ResourceDiff, _ any) error {
	if d.Id() != "" && d.Get(pubAllTablesAttr).(bool) && d.HasChange(pubExceptTablesAttr) {
		return d.SetNewComputed(pubTablesAttr)
	}
	return nil
}

var errPublicationSchemasUnsupported = fmt.Errorf("`%s` needs PostgreSQL 15 or above", pubSchemasAttr)

// setPubExceptTables changes the tables left out of an ALL TABLES
// publication. ALTER PUBLICATION ... SET ALL TABLES replaces every "ALL"
// object, so ALL SEQUENCES is repeated when the publication has it.
func setPubExceptTables(txn *sql.Tx, d *schema.ResourceData, db *DBConnection) error {
	if !d.HasChange(pubExceptTablesAttr) {
		return nil
	}
	allObjects, err := getPublicationAllObjects(d, db)
	if err != nil {
		return err
	}
	if allObjects == "" {
		return fmt.Errorf("`%s` needs `%s` = true", pubExceptTablesAttr, pubAllTablesAttr)
	}
	query := fmt.Sprintf("ALTER PUBLICATION %s SET %s", pq.QuoteIdentifier(d.Get(pubNameAttr).(string)), allObjects)
	if _, err := txn.Exec(query); err != nil {
		return fmt.Errorf("could not alter publication excepted tables: %w", err)
	}
	return nil
}

// getPublicationAllObjects gives the "ALL" objects of the publication, e.g.
// `ALL TABLES EXCEPT (TABLE "public"."a"), ALL SEQUENCES`, or "" when it has
// none.
func getPublicationAllObjects(d *schema.ResourceData, db *DBConnection) (string, error) {
	var objects []string
	allTables := d.Get(pubAllTablesAttr).(bool)
	except := d.Get(pubExceptTablesAttr).(*schema.Set).List()

	if len(except) > 0 {
		if !allTables {
			return "", fmt.Errorf("`%s` needs `%s` = true", pubExceptTablesAttr, pubAllTablesAttr)
		}
		if !db.featureSupported(featurePubExceptTables) {
			return "", fmt.Errorf("`%s` needs PostgreSQL %s, server is %s",
				pubExceptTablesAttr, featureSupported[featurePubExceptTables].text, db.version)
		}
	}
	if allTables {
		object := "ALL TABLES"
		if len(except) > 0 {
			var tlist []string
			for _, t := range except {
				tlist = append(tlist, quoteTableName(t.(string)))
			}
			sort.Strings(tlist)
			object += " EXCEPT (TABLE " + strings.Join(tlist, ", ") + ")"
		}
		objects = append(objects, object)
	}

	if d.Get(pubAllSequencesAttr).(bool) {
		if !db.featureSupported(featurePubAllSequences) {
			return "", fmt.Errorf("`%s` needs PostgreSQL %s, server is %s",
				pubAllSequencesAttr, featureSupported[featurePubAllSequences].text, db.version)
		}
		objects = append(objects, "ALL SEQUENCES")
	}
	return strings.Join(objects, ", "), nil
}

func setPubTables(txn *sql.Tx, d *schema.ResourceData, schemasSupported bool) error {
	if !d.HasChange(pubTablesAttr) && !d.HasChange(pubSchemasAttr) {
		return nil
	}
	if d.HasChange(pubSchemasAttr) && !schemasSupported {
		return errPublicationSchemasUnsupported
	}

	var queries []string
	pubName := d.Get(pubNameAttr).(string)

	oraw, nraw := d.GetChange(pubTablesAttr)
	oldList := oraw.(*schema.Set).List()
	newList := nraw.(*schema.Set).List()
	if elem, ok := isUniqueArr(newList); !ok {
		return fmt.Errorf("'%s' is duplicated for attribute `%s`", elem.(string), pubTablesAttr)
	}
	oldSchemas, newSchemas := d.GetChange(pubSchemasAttr)

	// Schemas are dropped first and added last: a table may move from an
	// explicit table to one published by its schema, or back.
	for _, s := range arrayDifference(oldSchemas.(*schema.Set).List(), newSchemas.(*schema.Set).List()) {
		queries = append(queries, fmt.Sprintf("ALTER PUBLICATION %s DROP TABLES IN SCHEMA %s", pubName, pq.QuoteIdentifier(s.(string))))
	}
	for _, p := range arrayDifference(oldList, newList) {
		queries = append(queries, fmt.Sprintf("ALTER PUBLICATION %s DROP TABLE %s", pubName, quoteTableName(p.(string))))
	}
	for _, p := range arrayDifference(newList, oldList) {
		queries = append(queries, fmt.Sprintf("ALTER PUBLICATION %s ADD TABLE %s", pubName, quoteTableName(p.(string))))
	}
	for _, s := range arrayDifference(newSchemas.(*schema.Set).List(), oldSchemas.(*schema.Set).List()) {
		queries = append(queries, fmt.Sprintf("ALTER PUBLICATION %s ADD TABLES IN SCHEMA %s", pubName, pq.QuoteIdentifier(s.(string))))
	}

	for _, query := range queries {
		if _, err := txn.Exec(query); err != nil {
			return fmt.Errorf("could not alter publication tables or schemas: %w", err)
		}
	}
	return nil
}

func setPubParams(txn *sql.Tx, d *schema.ResourceData, pubViaRootEnabled bool) error {
	pubName := d.Get(pubNameAttr).(string)
	paramAlterTemplate := "ALTER PUBLICATION %s %s"
	publicationParametersString, err := getPublicationParameters(d, pubViaRootEnabled)
	if err != nil {
		return fmt.Errorf("error getting publication parameters: %w", err)
	}
	if publicationParametersString != "" {
		sql := fmt.Sprintf(paramAlterTemplate, pubName, publicationParametersString)
		if _, err := txn.Exec(sql); err != nil {
			return fmt.Errorf("error updating publication parameters: %w", err)
		}
	}
	return nil
}

func resourcePostgreSQLPublicationCreate(db *DBConnection, d *schema.ResourceData) error {
	if !db.featureSupported(featurePublication) {
		return fmt.Errorf(
			"postgresql_publication resource is not supported for this Postgres version (%s)",
			db.version,
		)
	}

	name := d.Get(pubNameAttr).(string)
	databaseName := getDatabaseForPublication(d, db.client.databaseName)
	tables, err := getTablesForPublication(d, db)
	if err != nil {
		return fmt.Errorf("could not get tables for publication: %w", err)
	}
	publicationParameters, err := getPublicationParameters(d, db.featureSupported(featurePublishViaRoot))
	if err != nil {
		return fmt.Errorf("could not get publication parameters: %w", err)
	}
	txn, err := startTransaction(db.client, databaseName)
	if err != nil {
		return fmt.Errorf("could not start transaction: %w", err)
	}
	defer deferredRollback(txn)

	sql := fmt.Sprintf("CREATE PUBLICATION %s %s %s", name, tables, publicationParameters)

	if _, err := txn.Exec(sql); err != nil {
		return fmt.Errorf("error creating Publication: %w", err)
	}
	// Before a change of owner: the current user owns the new publication.
	if err := setComment(txn, d, "PUBLICATION "+pq.QuoteIdentifier(d.Get(pubNameAttr).(string))); err != nil {
		return err
	}
	if err := setPubOwner(txn, d); err != nil {
		return fmt.Errorf("could not set publication owner during creation: %w", err)
	}

	if err = txn.Commit(); err != nil {
		return fmt.Errorf("error creating Publication: %w", err)
	}

	d.SetId(generatePublicationID(d, databaseName))

	return resourcePostgreSQLPublicationReadImpl(db, d)
}

func resourcePostgreSQLPublicationExists(db *DBConnection, d *schema.ResourceData) (bool, error) {
	if !db.featureSupported(featurePublication) {
		return false, fmt.Errorf(
			"postgresql_publication resource is not supported for this Postgres version (%s)",
			db.version,
		)
	}

	var PublicationName string

	database, PublicationName, err := getDBPublicationName(d, db.client)
	if err != nil {
		return false, err
	}

	// Check if the database exists
	exists, err := dbExists(db, database)
	if err != nil || !exists {
		return false, err
	}

	txn, err := startTransaction(db.client, database)
	if err != nil {
		return false, err
	}
	defer deferredRollback(txn)

	query := "SELECT pubname FROM pg_catalog.pg_publication WHERE pubname = $1"
	err = txn.QueryRow(query, pqQuoteLiteral(PublicationName)).Scan(&PublicationName)
	switch {
	case err == sql.ErrNoRows:
		return false, nil
	case err != nil:
		return false, err
	}

	return true, nil
}

func resourcePostgreSQLPublicationRead(db *DBConnection, d *schema.ResourceData) error {
	return resourcePostgreSQLPublicationReadImpl(db, d)
}

func resourcePostgreSQLPublicationReadImpl(db *DBConnection, d *schema.ResourceData) error {
	if !db.featureSupported(featurePublication) {
		return fmt.Errorf(
			"postgresql_publication resource is not supported for this Postgres version (%s)",
			db.version,
		)
	}

	database, PublicationName, err := getDBPublicationName(d, db.client)
	if err != nil {
		return fmt.Errorf("could not get publication name: %w", err)
	}

	txn, err := startTransaction(db.client, database)
	if err != nil {
		return fmt.Errorf("could not start transaction: %w", err)
	}
	defer deferredRollback(txn)

	var tables []string
	var publishParams []string
	var puballtables, pubinsert, pubupdate, pubdelete, pubtruncate, pubviaroot bool
	var pubowner string
	columns := []string{"puballtables", "pubinsert", "pubupdate", "pubdelete", "r.rolname as pubownername"}
	values := []any{
		&puballtables,
		&pubinsert,
		&pubupdate,
		&pubdelete,
		&pubowner,
	}

	if db.featureSupported(featurePublishViaRoot) {
		columns = append(columns, "pubviaroot")
		values = append(values, &pubviaroot)
	}
	if db.featureSupported(featurePubTruncate) {
		columns = append(columns, "pubtruncate")
		values = append(values, &pubtruncate)
	}
	var puballsequences bool
	if db.featureSupported(featurePubAllSequences) {
		columns = append(columns, "puballsequences")
		values = append(values, &puballsequences)
	}

	query := fmt.Sprintf("SELECT %s FROM pg_catalog.pg_publication as p join pg_catalog.pg_roles as r on p.pubowner = r.oid WHERE pubname = $1", strings.Join(columns, ", "))
	err = txn.QueryRow(query, pqQuoteLiteral(PublicationName)).Scan(values...)

	switch {
	case err == sql.ErrNoRows:
		log.Printf("[WARN] PostgreSQL Publication (%s) not found for database %s", PublicationName, database)
		d.SetId("")
		return nil
	case err != nil:
		return fmt.Errorf("error reading publication info: %w", err)
	}

	// The tables of the publication. Without FOR ALL TABLES, only the
	// explicit ones: pg_publication_tables also lists those published through
	// their schema, which belong to `schemas`.
	query = `SELECT CONCAT(schemaname,'.',tablename) as fulltablename ` +
		`FROM pg_catalog.pg_publication_tables ` +
		`WHERE pubname = $1`
	if !puballtables {
		query = `SELECT CONCAT(n.nspname,'.',c.relname) as fulltablename ` +
			`FROM pg_catalog.pg_publication_rel pr ` +
			`JOIN pg_catalog.pg_publication p ON p.oid = pr.prpubid ` +
			`JOIN pg_catalog.pg_class c ON c.oid = pr.prrelid ` +
			`JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace ` +
			`WHERE p.pubname = $1`
	}

	rows, err := txn.Query(query, pqQuoteLiteral(PublicationName))
	if err != nil {
		return fmt.Errorf("could not get publication tables: %w", err)
	}
	defer closeRows(rows)

	for rows.Next() {
		var table string
		err := rows.Scan(&table)
		if err != nil {
			return fmt.Errorf("could not get tables: %w", err)
		}
		tables = append(tables, table)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("got rows.Err: %w", err)
	}

	var schemas []string
	if db.featureSupported(featurePublicationSchemas) {
		schemas, err = readPublicationSchemas(txn, PublicationName)
		if err != nil {
			return err
		}
	}
	d.Set(pubSchemasAttr, schemas)

	var exceptTables []string
	if puballtables && db.featureSupported(featurePubExceptTables) {
		exceptTables, err = readPublicationExceptTables(txn, PublicationName)
		if err != nil {
			return err
		}
	}
	d.Set(pubExceptTablesAttr, exceptTables)

	if pubinsert {
		publishParams = append(publishParams, "insert")
	}
	if pubupdate {
		publishParams = append(publishParams, "update")
	}
	if pubdelete {
		publishParams = append(publishParams, "delete")
	}
	if pubtruncate {
		publishParams = append(publishParams, "truncate")
	}

	d.Set(pubNameAttr, PublicationName)
	d.Set(pubDatabaseAttr, database)
	// After the name: when importing, it was empty until now.
	d.SetId(generatePublicationID(d, database))
	d.Set(pubOwnerAttr, pubowner)
	d.Set(pubTablesAttr, tables)
	d.Set(pubAllTablesAttr, puballtables)
	d.Set(pubAllSequencesAttr, puballsequences)
	d.Set(pubPublishAttr, publishParams)
	if sliceContainsStr(columns, "pubviaroot") {
		d.Set(pubPublishViaPartitionRootAttr, pubviaroot)
	}
	return readComment(txn, d,
		"SELECT obj_description(oid, 'pg_publication') FROM pg_catalog.pg_publication WHERE pubname = $1", PublicationName,
	)
}

func resourcePostgreSQLPublicationDelete(db *DBConnection, d *schema.ResourceData) error {
	if !db.featureSupported(featurePublication) {
		return fmt.Errorf(
			"postgresql_publication resource is not supported for this Postgres version (%s)",
			db.version,
		)
	}

	publicationName := d.Get(pubNameAttr).(string)
	database := getDatabaseForPublication(d, db.client.databaseName)

	txn, err := startTransaction(db.client, database)
	if err != nil {
		return fmt.Errorf("could not start transaction: %w", err)
	}
	defer deferredRollback(txn)
	dropMode := "RESTRICT"
	if d.Get(pubDropCascadeAttr).(bool) {
		dropMode = "CASCADE"
	}

	sql := fmt.Sprintf("DROP PUBLICATION %s %s", pq.QuoteIdentifier(publicationName), dropMode)
	if _, err := txn.Exec(sql); err != nil {
		return fmt.Errorf("could not execute sql: %w", err)
	}

	if err = txn.Commit(); err != nil {
		return fmt.Errorf("error deleting Publication: %w", err)
	}
	d.SetId("")

	return nil
}

func getDatabaseForPublication(d *schema.ResourceData, databaseName string) string {
	if v, ok := d.GetOk(pubDatabaseAttr); ok {
		databaseName = v.(string)
	}

	return databaseName
}

func getTablesForPublication(d *schema.ResourceData, db *DBConnection) (string, error) {
	allObjects, err := getPublicationAllObjects(d, db)
	if err != nil {
		return "", err
	}
	if allObjects != "" {
		return "FOR " + allObjects, nil
	}
	schemasSupported := db.featureSupported(featurePublicationSchemas)

	var objects []string
	if setTables, ok := d.GetOk(pubTablesAttr); ok {
		tables := setTables.(*schema.Set).List()
		if elem, ok := isUniqueArr(tables); !ok {
			return "", fmt.Errorf("'%s' is duplicated for attribute `%s`", elem.(string), pubTablesAttr)
		}
		var tlist []string
		for _, t := range tables {
			tlist = append(tlist, quoteTableName(t.(string)))
		}
		objects = append(objects, "TABLE "+strings.Join(tlist, ", "))
	}
	if setSchemas, ok := d.GetOk(pubSchemasAttr); ok {
		if !schemasSupported {
			return "", errPublicationSchemasUnsupported
		}
		var slist []string
		for _, s := range setSchemas.(*schema.Set).List() {
			slist = append(slist, pq.QuoteIdentifier(s.(string)))
		}
		objects = append(objects, "TABLES IN SCHEMA "+strings.Join(slist, ", "))
	}

	if len(objects) == 0 {
		return "", nil
	}
	return "FOR " + strings.Join(objects, ", "), nil
}

func validatedPublicationPublishParams(paramList []any) ([]string, error) {
	var attrs []string
	if elem, ok := isUniqueArr(paramList); !ok {
		return make([]string, 0), fmt.Errorf("'%s' is duplicated for attribute `%s`", elem.(string), pubTablesAttr)
	}

	validation := []string{"insert", "update", "delete", "truncate"}
	for _, attr := range paramList {
		if !sliceContainsStr(validation, attr.(string)) {
			return make([]string, 0), fmt.Errorf("invalid value of `%s`: %s. Should be at least one of '%s'", pubPublishAttr, attr, strings.Join(validation, ", "))
		}
		attrs = append(attrs, attr.(string))
	}

	return attrs, nil
}

func getPublicationParameters(d *schema.ResourceData, pubViaRootEnabled bool) (string, error) {
	parameterSQLTemplate := ""
	returnValue := ""
	pubParams := make(map[string]string, 2)
	if d.IsNewResource() {
		if v, ok := d.GetOk(pubPublishViaPartitionRootAttr); ok {
			if !pubViaRootEnabled {
				return "", fmt.Errorf(
					"publish_via_partition_root attribute is supported only for postgres version 13 and above",
				)
			}
			pubParams["publish_via_partition_root"] = fmt.Sprintf("%v", v.(bool))
		}

		if v, ok := d.GetOk(pubPublishAttr); ok {
			if paramsList, err := validatedPublicationPublishParams(v.([]any)); err != nil {
				return "", err
			} else {
				pubParams["publish"] = fmt.Sprintf("'%s'", strings.Join(paramsList, ", "))
			}
		}

		parameterSQLTemplate = "WITH (%s)"

	} else {

		if d.HasChange(pubPublishViaPartitionRootAttr) {
			if !pubViaRootEnabled {
				return "", fmt.Errorf(
					"publish_via_partition_root attribute is supported only for postgres version 13 and above",
				)
			}
			_, nraw := d.GetChange(pubPublishViaPartitionRootAttr)
			pubParams["publish_via_partition_root"] = fmt.Sprintf("%v", nraw.(bool))
		}

		if d.HasChange(pubPublishAttr) {
			_, nraw := d.GetChange(pubPublishAttr)
			if paramsList, err := validatedPublicationPublishParams(nraw.([]any)); err != nil {
				return "", err
			} else {
				pubParams["publish"] = fmt.Sprintf("'%s'", strings.Join(paramsList, ", "))
			}
		}
		parameterSQLTemplate = "SET (%s)"

	}
	var paramsList []string
	for k, v := range pubParams {
		paramsList = append(paramsList, fmt.Sprintf("%s = %s", k, v))
	}
	if len(paramsList) > 0 {
		returnValue = fmt.Sprintf(parameterSQLTemplate, strings.Join(paramsList, ","))
	}
	return returnValue, nil
}

func generatePublicationID(d *schema.ResourceData, databaseName string) string {
	return strings.Join([]string{
		databaseName,
		d.Get(pubNameAttr).(string),
	}, ".")
}

// getDBPublicationName returns database and publication name. If we are importing this
// resource, they will be parsed from the resource ID (it will return an error if parsing failed)
// otherwise they will be simply get from the state.
func getDBPublicationName(d *schema.ResourceData, client *Client) (string, string, error) {
	database := getDatabaseForPublication(d, client.databaseName)
	PublicationName := d.Get(pubNameAttr).(string)

	// When importing, we have to parse the ID to find publication and database names.
	if PublicationName == "" {
		parsed := strings.Split(d.Id(), ".")
		if len(parsed) != 2 {
			return "", "", fmt.Errorf("publication ID %s has not the expected format 'database.publication_name': %v", d.Id(), parsed)
		}
		database = parsed[0]
		PublicationName = parsed[1]
	}
	return database, PublicationName, nil
}

// readPublicationSchemas lists the schemas published with FOR TABLES IN SCHEMA.
func readPublicationSchemas(txn *sql.Tx, publication string) ([]string, error) {
	rows, err := txn.Query(
		`SELECT n.nspname FROM pg_catalog.pg_publication_namespace pn
		 JOIN pg_catalog.pg_publication p ON p.oid = pn.pnpubid
		 JOIN pg_catalog.pg_namespace n ON n.oid = pn.pnnspid
		 WHERE p.pubname = $1`,
		publication,
	)
	if err != nil {
		return nil, fmt.Errorf("could not get publication schemas: %w", err)
	}
	defer closeRows(rows)

	var schemas []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return nil, fmt.Errorf("could not scan publication schema: %w", err)
		}
		schemas = append(schemas, s)
	}
	return schemas, rows.Err()
}

// readPublicationExceptTables lists the tables left out of an ALL TABLES
// publication (FOR ALL TABLES EXCEPT, PostgreSQL 19+).
func readPublicationExceptTables(txn *sql.Tx, publication string) ([]string, error) {
	rows, err := txn.Query(
		`SELECT CONCAT(n.nspname, '.', c.relname) FROM pg_catalog.pg_publication_rel pr
		 JOIN pg_catalog.pg_publication p ON p.oid = pr.prpubid
		 JOIN pg_catalog.pg_class c ON c.oid = pr.prrelid
		 JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
		 WHERE p.pubname = $1 AND pr.prexcept`,
		publication,
	)
	if err != nil {
		return nil, fmt.Errorf("could not get publication excepted tables: %w", err)
	}
	defer closeRows(rows)

	var tables []string
	for rows.Next() {
		var t string
		if err := rows.Scan(&t); err != nil {
			return nil, fmt.Errorf("could not scan publication excepted table: %w", err)
		}
		tables = append(tables, t)
	}
	return tables, rows.Err()
}

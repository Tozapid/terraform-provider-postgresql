package postgresql

import (
	"fmt"
	"log"
	"strings"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/lib/pq"
)

const databasesDataQuery = `
SELECT d.datname, pg_catalog.pg_get_userbyid(d.datdba),
       pg_catalog.pg_encoding_to_char(d.encoding), d.datcollate, d.datctype,
       d.datallowconn, d.datistemplate, d.datconnlimit, t.spcname,
       COALESCE(shobj_description(d.oid, 'pg_database'), '')
FROM pg_catalog.pg_database d
JOIN pg_catalog.pg_tablespace t ON t.oid = d.dattablespace
`

func dataSourcePostgreSQLDatabases() *schema.Resource {
	str := func(description string) *schema.Schema {
		return &schema.Schema{Type: schema.TypeString, Computed: true, Description: description}
	}
	return &schema.Resource{
		Read: PGResourceFunc(dataSourcePostgreSQLDatabasesRead),
		Schema: patternFilterSchema("database", map[string]*schema.Schema{
			"include_templates": {
				Type:        schema.TypeBool,
				Optional:    true,
				Default:     false,
				Description: "Whether to include the template databases (template0, template1...). Default false.",
			},
			"databases": {
				Type:     schema.TypeList,
				Computed: true,
				Elem: &schema.Resource{Schema: map[string]*schema.Schema{
					"name":              str("The name of the database."),
					"owner":             str("The owner of the database."),
					"encoding":          str("The character set encoding."),
					"lc_collate":        str("The collation order (LC_COLLATE)."),
					"lc_ctype":          str("The character classification (LC_CTYPE)."),
					"allow_connections": {Type: schema.TypeBool, Computed: true, Description: "Whether connections are allowed."},
					"is_template":       {Type: schema.TypeBool, Computed: true, Description: "Whether the database is a template."},
					"connection_limit":  {Type: schema.TypeInt, Computed: true, Description: "The connection limit (-1: no limit)."},
					"tablespace_name":   str("The default tablespace."),
					"comment":           str("The comment of the database."),
				}},
				Description: "The databases, sorted by name.",
			},
		}),
	}
}

func dataSourcePostgreSQLDatabasesRead(db *DBConnection, d *schema.ResourceData) error {
	filters := applyPatternMatchingToQuery("d.datname", d)
	if !d.Get("include_templates").(bool) {
		filters = append(filters, "NOT d.datistemplate")
	}
	query := finalizeQueryWithFilters(databasesDataQuery, queryConcatKeywordWhere, filters) + " ORDER BY d.datname"

	rows, err := db.Query(query)
	if err != nil {
		return fmt.Errorf("could not list databases: %w", err)
	}
	defer func() {
		if err := rows.Close(); err != nil {
			log.Printf("error closing rows: %v", err)
		}
	}()

	databases := []any{}
	var names []string
	for rows.Next() {
		var name, owner, encoding, collate, ctype, tablespace, comment string
		var allowConn, isTemplate bool
		var connLimit int
		if err := rows.Scan(&name, &owner, &encoding, &collate, &ctype, &allowConn, &isTemplate, &connLimit, &tablespace, &comment); err != nil {
			return fmt.Errorf("could not scan database: %w", err)
		}
		databases = append(databases, map[string]any{
			"name": name, "owner": owner, "encoding": encoding, "lc_collate": collate, "lc_ctype": ctype,
			"allow_connections": allowConn, "is_template": isTemplate, "connection_limit": connLimit,
			"tablespace_name": tablespace, "comment": comment,
		})
		names = append(names, name)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("could not list databases: %w", err)
	}

	if err := d.Set("databases", databases); err != nil {
		return fmt.Errorf("could not set databases: %w", err)
	}
	d.SetId(generateDataSourceID("databases", query, names))
	return nil
}

func dataSourcePostgreSQLViews() *schema.Resource {
	return &schema.Resource{
		Read: PGResourceFunc(dataSourcePostgreSQLViewsRead),
		Schema: patternFilterSchema("view", map[string]*schema.Schema{
			"database": {
				Type:        schema.TypeString,
				Required:    true,
				Description: "The database to list the views of.",
			},
			"schemas": {
				Type:        schema.TypeList,
				Optional:    true,
				Elem:        &schema.Schema{Type: schema.TypeString},
				Description: "The schemas to list the views of. Every schema but pg_catalog and information_schema when not set.",
			},
			"include_materialized": {
				Type:        schema.TypeBool,
				Optional:    true,
				Default:     true,
				Description: "Whether to include materialized views. Default true.",
			},
			"views": {
				Type:     schema.TypeList,
				Computed: true,
				Elem: &schema.Resource{Schema: map[string]*schema.Schema{
					"object_name":  {Type: schema.TypeString, Computed: true, Description: "The name of the view."},
					"schema_name":  {Type: schema.TypeString, Computed: true, Description: "The schema of the view."},
					"owner":        {Type: schema.TypeString, Computed: true, Description: "The owner of the view."},
					"materialized": {Type: schema.TypeBool, Computed: true, Description: "Whether it is a materialized view."},
				}},
				Description: "The views, sorted by schema and name.",
			},
		}),
	}
}

func dataSourcePostgreSQLViewsRead(db *DBConnection, d *schema.ResourceData) error {
	database := d.Get("database").(string)
	txn, err := startTransaction(db.client, database)
	if err != nil {
		return err
	}
	defer deferredRollback(txn)

	kinds := "'v'"
	if d.Get("include_materialized").(bool) {
		kinds = "'v', 'm'"
	}
	filters := applyPatternMatchingToQuery("c.relname", d)
	filters = append(filters, fmt.Sprintf("c.relkind IN (%s)", kinds))
	if schemas := d.Get("schemas").([]any); len(schemas) > 0 {
		var quoted []string
		for _, s := range schemas {
			quoted = append(quoted, pq.QuoteLiteral(s.(string)))
		}
		filters = append(filters, fmt.Sprintf("n.nspname IN (%s)", strings.Join(quoted, ", ")))
	} else {
		filters = append(filters, "n.nspname NOT IN ('pg_catalog', 'information_schema')")
	}
	query := finalizeQueryWithFilters(`
SELECT c.relname, n.nspname, pg_catalog.pg_get_userbyid(c.relowner), c.relkind = 'm'
FROM pg_catalog.pg_class c
JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
`, queryConcatKeywordWhere, filters) + " ORDER BY n.nspname, c.relname"

	rows, err := txn.Query(query)
	if err != nil {
		return fmt.Errorf("could not list views: %w", err)
	}
	defer func() {
		if err := rows.Close(); err != nil {
			log.Printf("error closing rows: %v", err)
		}
	}()

	views := []any{}
	var names []string
	for rows.Next() {
		var name, schemaName, owner string
		var materialized bool
		if err := rows.Scan(&name, &schemaName, &owner, &materialized); err != nil {
			return fmt.Errorf("could not scan view: %w", err)
		}
		views = append(views, map[string]any{
			"object_name": name, "schema_name": schemaName, "owner": owner, "materialized": materialized,
		})
		names = append(names, schemaName+"."+name)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("could not list views: %w", err)
	}

	if err := d.Set("views", views); err != nil {
		return fmt.Errorf("could not set views: %w", err)
	}
	d.SetId(generateDataSourceID("views_"+database, query, names))
	return nil
}

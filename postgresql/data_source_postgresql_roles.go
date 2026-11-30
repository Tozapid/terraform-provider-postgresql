package postgresql

import (
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"sort"
	"strings"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/lib/pq"
)

// roleDataQuery reads every attribute the role data sources expose.
const roleDataQuery = `
SELECT r.rolname, r.rolsuper, r.rolinherit, r.rolcreaterole, r.rolcreatedb,
       r.rolcanlogin, r.rolreplication, r.rolbypassrls, r.rolconnlimit,
       COALESCE(r.rolvaliduntil::text, 'infinity'),
       COALESCE(ARRAY(
           SELECT g.rolname FROM pg_catalog.pg_auth_members m
           JOIN pg_catalog.pg_roles g ON g.oid = m.roleid
           WHERE m.member = r.oid ORDER BY g.rolname
       ), '{}'),
       COALESCE(shobj_description(r.oid, 'pg_authid'), ''),
       COALESCE(r.rolconfig, '{}')
FROM pg_catalog.pg_roles r
`

// patternFilterSchema adds the name filters shared by the list data sources.
func patternFilterSchema(object string, s map[string]*schema.Schema) map[string]*schema.Schema {
	list := func(description string) *schema.Schema {
		return &schema.Schema{
			Type:        schema.TypeList,
			Optional:    true,
			Elem:        &schema.Schema{Type: schema.TypeString},
			Description: description,
		}
	}
	s["like_any_patterns"] = list(fmt.Sprintf("Expression(s) matched against %s names with LIKE ANY.", object))
	s["like_all_patterns"] = list(fmt.Sprintf("Expression(s) matched against %s names with LIKE ALL.", object))
	s["not_like_all_patterns"] = list(fmt.Sprintf("Expression(s) matched against %s names with NOT LIKE ALL.", object))
	s["regex_pattern"] = &schema.Schema{
		Type:        schema.TypeString,
		Optional:    true,
		Description: fmt.Sprintf("Regular expression matched against %s names (~).", object),
	}
	return s
}

func roleDataSchema(computed bool) map[string]*schema.Schema {
	str := func(description string) *schema.Schema {
		return &schema.Schema{Type: schema.TypeString, Computed: true, Description: description}
	}
	boolean := func(description string) *schema.Schema {
		return &schema.Schema{Type: schema.TypeBool, Computed: true, Description: description}
	}
	s := map[string]*schema.Schema{
		"superuser":                 boolean("Whether the role is a superuser."),
		"inherit":                   boolean("Whether the role inherits the privileges of the roles it is a member of."),
		"create_role":               boolean("Whether the role may create roles."),
		"create_database":           boolean("Whether the role may create databases."),
		"login":                     boolean("Whether the role may log in."),
		"replication":               boolean("Whether the role is a replication role."),
		"bypass_row_level_security": boolean("Whether the role bypasses row level security."),
		"connection_limit":          {Type: schema.TypeInt, Computed: true, Description: "The connection limit of the role (-1: no limit)."},
		"valid_until":               str("Until when the password of the role is valid ('infinity' when always)."),
		"roles": {
			Type:        schema.TypeList,
			Computed:    true,
			Elem:        &schema.Schema{Type: schema.TypeString},
			Description: "The roles this role is a member of.",
		},
		"comment": str("The comment of the role."),
		"settings": {
			Type:        schema.TypeMap,
			Computed:    true,
			Elem:        &schema.Schema{Type: schema.TypeString},
			Description: "The configuration parameters set on the role for every database (ALTER ROLE ... SET).",
		},
	}
	if computed {
		s["name"] = str("The name of the role.")
	} else {
		s["name"] = &schema.Schema{Type: schema.TypeString, Required: true, Description: "The name of the role."}
	}
	return s
}

func dataSourcePostgreSQLRole() *schema.Resource {
	return &schema.Resource{
		Read:   PGResourceFunc(dataSourcePostgreSQLRoleRead),
		Schema: roleDataSchema(false),
	}
}

func dataSourcePostgreSQLRoles() *schema.Resource {
	return &schema.Resource{
		Read: PGResourceFunc(dataSourcePostgreSQLRolesRead),
		Schema: patternFilterSchema("role", map[string]*schema.Schema{
			"login": {
				Type:        schema.TypeBool,
				Optional:    true,
				Description: "Only the roles that may (true) or may not (false) log in. All roles when not set.",
			},
			"include_system_roles": {
				Type:        schema.TypeBool,
				Optional:    true,
				Default:     false,
				Description: "Whether to include the predefined roles (pg_*). Default false.",
			},
			"roles": {
				Type:        schema.TypeList,
				Computed:    true,
				Elem:        &schema.Resource{Schema: roleDataSchema(true)},
				Description: "The roles, sorted by name.",
			},
		}),
	}
}

func scanRoleData(scanner interface{ Scan(...any) error }) (map[string]any, error) {
	var name, validUntil, comment string
	var superuser, inherit, createRole, createDB, login, replication, bypassRLS bool
	var connLimit int
	var roles, config []string
	if err := scanner.Scan(
		&name, &superuser, &inherit, &createRole, &createDB, &login, &replication, &bypassRLS,
		&connLimit, &validUntil, pq.Array(&roles), &comment, pq.Array(&config),
	); err != nil {
		return nil, err
	}

	settings := map[string]any{}
	for _, entry := range config {
		if key, value, ok := strings.Cut(entry, "="); ok {
			settings[key] = value
		}
	}
	if roles == nil {
		roles = []string{}
	}

	return map[string]any{
		"name":                      name,
		"superuser":                 superuser,
		"inherit":                   inherit,
		"create_role":               createRole,
		"create_database":           createDB,
		"login":                     login,
		"replication":               replication,
		"bypass_row_level_security": bypassRLS,
		"connection_limit":          connLimit,
		"valid_until":               validUntil,
		"roles":                     roles,
		"comment":                   comment,
		"settings":                  settings,
	}, nil
}

func dataSourcePostgreSQLRoleRead(db *DBConnection, d *schema.ResourceData) error {
	name := d.Get("name").(string)
	role, err := scanRoleData(db.QueryRow(roleDataQuery+"WHERE r.rolname = $1", name))
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return fmt.Errorf("role %s not found", name)
	case err != nil:
		return fmt.Errorf("could not read role %s: %w", name, err)
	}

	for key, value := range role {
		if err := d.Set(key, value); err != nil {
			return fmt.Errorf("could not set %s: %w", key, err)
		}
	}
	d.SetId(name)
	return nil
}

func dataSourcePostgreSQLRolesRead(db *DBConnection, d *schema.ResourceData) error {
	filters := applyPatternMatchingToQuery("r.rolname", d)
	if !d.Get("include_system_roles").(bool) {
		filters = append(filters, "r.rolname !~ '^pg_'")
	}
	var args []any
	if v, ok := d.GetOkExists("login"); ok { //nolint:staticcheck // false is a filter too
		args = append(args, v.(bool))
		filters = append(filters, fmt.Sprintf("r.rolcanlogin = $%d", len(args)))
	}
	query := finalizeQueryWithFilters(roleDataQuery, queryConcatKeywordWhere, filters) + " ORDER BY r.rolname"

	rows, err := db.Query(query, args...)
	if err != nil {
		return fmt.Errorf("could not list roles: %w", err)
	}
	defer func() {
		if err := rows.Close(); err != nil {
			log.Printf("error closing rows: %v", err)
		}
	}()

	roles := []any{}
	var names []string
	for rows.Next() {
		role, err := scanRoleData(rows)
		if err != nil {
			return fmt.Errorf("could not scan role: %w", err)
		}
		roles = append(roles, role)
		names = append(names, role["name"].(string))
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("could not list roles: %w", err)
	}

	if err := d.Set("roles", roles); err != nil {
		return fmt.Errorf("could not set roles: %w", err)
	}
	sort.Strings(names)
	d.SetId(generateDataSourceID("roles", query, names))
	return nil
}

// generateDataSourceID is a stable ID for a list data source: its query and
// result.
func generateDataSourceID(kind, query string, names []string) string {
	sum := sha256.Sum256([]byte(query + "|" + strings.Join(names, ",")))
	return fmt.Sprintf("%s_%x", kind, sum[:8])
}

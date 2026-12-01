package postgresql

import (
	"context"
	"fmt"
	"log"
	"slices"
	"strings"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/lib/pq"
)

// The IDs of postgresql_grant and postgresql_default_privileges join their
// attributes with "_", which role, database and schema names may contain too:
// they cannot be split back. Their import IDs use "|" instead:
//
//	postgresql_grant:              role|database|object_type[|schema[|objects[|columns[|privilege]]]]
//	postgresql_default_privileges: role|database|owner|object_type[|schema]
//
// objects and columns are comma-separated. privilege is only for a column
// grant (one privilege each) whose columns have several. The privileges are read from
// PostgreSQL; with_grant_option is not, it is false after the import.

func splitImportID(id string, minParts, maxParts int, format string) ([]string, error) {
	parts := strings.Split(id, "|")
	if len(parts) < minParts || len(parts) > maxParts || slices.Contains(parts[:minParts], "") {
		return nil, fmt.Errorf("import ID %q has not the expected format %s", id, format)
	}
	for len(parts) < maxParts {
		parts = append(parts, "")
	}
	return parts, nil
}

func splitList(value string) []any {
	if value == "" {
		return []any{}
	}
	var items []any
	for _, item := range strings.Split(value, ",") {
		items = append(items, strings.TrimSpace(item))
	}
	return items
}

// setAll sets the attributes; an empty schema stays unset, as in the state of
// a resource without it.
func setAll(d *schema.ResourceData, values map[string]any) error {
	for key, value := range values {
		if key == "schema" && value == "" {
			continue
		}
		if err := d.Set(key, value); err != nil {
			return fmt.Errorf("could not set %s: %w", key, err)
		}
	}
	return nil
}

func importPostgreSQLGrant(_ context.Context, d *schema.ResourceData, meta any) ([]*schema.ResourceData, error) {
	const format = "role|database|object_type[|schema[|objects[|columns[|privilege]]]]"
	parts, err := splitImportID(d.Id(), 3, 7, format)
	if err != nil {
		return nil, err
	}
	role, database, objectType, pgSchema, objects, columns, privilege := parts[0], parts[1], parts[2], parts[3], parts[4], parts[5], parts[6]

	if !slices.Contains(allowedObjectTypes, objectType) {
		return nil, fmt.Errorf("object_type %q is not one of %s", objectType, strings.Join(allowedObjectTypes, ", "))
	}
	schemaless := objectType == "database" || objectType == "foreign_data_wrapper" || objectType == "foreign_server"
	switch {
	case schemaless && pgSchema != "":
		return nil, fmt.Errorf("object_type %s has no schema: leave it empty (%s)", objectType, format)
	case !schemaless && pgSchema == "":
		return nil, fmt.Errorf("object_type %s needs a schema (%s)", objectType, format)
	case (objectType == "foreign_data_wrapper" || objectType == "foreign_server" || objectType == "column") && objects == "":
		return nil, fmt.Errorf("object_type %s needs objects (%s)", objectType, format)
	case objectType == "column" && (columns == "" || strings.Contains(objects, ",")):
		return nil, fmt.Errorf("object_type column needs one table and columns (%s)", format)
	case objectType != "column" && privilege != "":
		return nil, fmt.Errorf("only object_type column takes a privilege (%s)", format)
	}

	if err := setAll(d, map[string]any{
		"role":              role,
		"database":          database,
		"schema":            pgSchema,
		"object_type":       objectType,
		"objects":           splitList(objects),
		"columns":           splitList(columns),
		"with_grant_option": false,
	}); err != nil {
		return nil, err
	}

	db, err := meta.(*Client).Connect()
	if err != nil {
		return nil, err
	}
	if objectType == "column" {
		// The read of a column grant checks the privilege of the state.
		if privilege, err = columnPrivilegeToImport(db, role, database, pgSchema, objects, splitList(columns), privilege); err != nil {
			return nil, err
		}
		if err := d.Set("privileges", []any{privilege}); err != nil {
			return nil, err
		}
	}
	if err := resourcePostgreSQLGrantRead(db, d); err != nil {
		return nil, err
	}
	if d.Id() == "" {
		return nil, fmt.Errorf("role %s, database %s or schema %s does not exist", role, database, pgSchema)
	}
	if d.Get("privileges").(*schema.Set).Len() == 0 {
		return nil, fmt.Errorf("role %s has no privilege to import on %s", role, strings.TrimPrefix(d.Id(), role+"_"))
	}
	return []*schema.ResourceData{d}, nil
}

func importPostgreSQLDefaultPrivileges(_ context.Context, d *schema.ResourceData, meta any) ([]*schema.ResourceData, error) {
	const format = "role|database|owner|object_type[|schema]"
	parts, err := splitImportID(d.Id(), 4, 5, format)
	if err != nil {
		return nil, err
	}
	role, database, owner, objectType, pgSchema := parts[0], parts[1], parts[2], parts[3], parts[4]

	allowed := []string{"table", "sequence", "function", "routine", "type", "schema"}
	if !slices.Contains(allowed, objectType) {
		return nil, fmt.Errorf("object_type %q is not one of %s", objectType, strings.Join(allowed, ", "))
	}

	if err := setAll(d, map[string]any{
		"role":              role,
		"database":          database,
		"owner":             owner,
		"object_type":       objectType,
		"schema":            pgSchema,
		"with_grant_option": false,
	}); err != nil {
		return nil, err
	}

	db, err := meta.(*Client).Connect()
	if err != nil {
		return nil, err
	}
	if err := resourcePostgreSQLDefaultPrivilegesRead(db, d); err != nil {
		return nil, err
	}
	if d.Id() == "" {
		return nil, fmt.Errorf("role %s, database %s or schema %s does not exist", role, database, pgSchema)
	}
	if d.Get("privileges").(*schema.Set).Len() == 0 {
		return nil, fmt.Errorf("%s has no default privilege for %s on the %ss of %s", role, owner, objectType, database)
	}
	d.SetId(generateDefaultPrivilegesID(d))
	return []*schema.ResourceData{d}, nil
}

// columnPrivilegeToImport returns the privilege of a column grant: the one
// asked, or the only one role has on the columns.
func columnPrivilegeToImport(db *DBConnection, role, database, pgSchema, table string, columns []any, asked string) (string, error) {
	txn, err := startTransaction(db.client, database)
	if err != nil {
		return "", err
	}
	defer deferredRollback(txn)

	names := make([]string, len(columns))
	for i, c := range columns {
		names[i] = c.(string)
	}
	rows, err := txn.Query(`
SELECT DISTINCT p.privilege_type
FROM (
    SELECT (pg_catalog.aclexplode(a.attacl)).*
    FROM pg_catalog.pg_attribute a
    JOIN pg_catalog.pg_class c ON c.oid = a.attrelid
    JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
    WHERE n.nspname = $2 AND c.relname = $3 AND a.attname = ANY($4) AND a.attacl IS NOT NULL
) p
JOIN pg_catalog.pg_roles r ON r.oid = p.grantee
WHERE r.rolname = $1
ORDER BY 1`, role, pgSchema, table, pq.Array(names))
	if err != nil {
		return "", fmt.Errorf("could not read the column privileges of %s: %w", role, err)
	}
	defer func() {
		if err := rows.Close(); err != nil {
			log.Printf("error closing rows: %v", err)
		}
	}()
	var found []string
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			return "", err
		}
		found = append(found, p)
	}
	if err := rows.Err(); err != nil {
		return "", err
	}

	switch {
	case asked != "":
		if !slices.Contains(found, strings.ToUpper(asked)) {
			return "", fmt.Errorf("role %s has no %s privilege on these columns of %s.%s (it has: %v)", role, strings.ToUpper(asked), pgSchema, table, found)
		}
		return strings.ToUpper(asked), nil
	case len(found) == 1:
		return found[0], nil
	case len(found) == 0:
		return "", fmt.Errorf("role %s has no privilege to import on these columns of %s.%s", role, pgSchema, table)
	default:
		return "", fmt.Errorf("role %s has several privileges on these columns of %s.%s (%v): add the one to import at the end of the ID, |%s", role, pgSchema, table, found, found[0])
	}
}

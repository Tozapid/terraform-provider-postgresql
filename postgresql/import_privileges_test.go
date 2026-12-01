package postgresql

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/resource"
)

func TestAccPostgresqlGrant_Import(t *testing.T) {
	skipIfNotAcc(t)

	dbSuffix, teardown := setupTestDatabase(t, true, true)
	defer teardown()
	dbName, _ := getTestDBNames(dbSuffix)
	createTestTables(t, dbSuffix, []string{"test_schema.test_table", "test_schema.other_table"}, "")
	dbExecute(t, testConnStr(t, dbName), `
		CREATE SEQUENCE test_schema.test_seq;
		CREATE FUNCTION test_schema.test_fn() RETURNS int LANGUAGE sql AS 'SELECT 1';
	`)

	const role = "tf_tests_import_grant"
	config := fmt.Sprintf(`
resource "postgresql_role" "app" {
  name = %[1]q
}

resource "postgresql_grant" "database" {
  database    = %[2]q
  role        = postgresql_role.app.name
  object_type = "database"
  privileges  = ["CONNECT", "TEMPORARY"]
}

resource "postgresql_grant" "schema" {
  database    = %[2]q
  role        = postgresql_role.app.name
  schema      = "test_schema"
  object_type = "schema"
  privileges  = ["USAGE"]
}

resource "postgresql_grant" "all_tables" {
  database    = %[2]q
  role        = postgresql_role.app.name
  schema      = "test_schema"
  object_type = "table"
  privileges  = ["SELECT"]
}

# Another role: two grants of a role on the same table fight each other.
resource "postgresql_role" "other" {
  name = "%[1]s_other"
}

resource "postgresql_grant" "some_tables" {
  database    = %[2]q
  role        = postgresql_role.other.name
  schema      = "test_schema"
  object_type = "table"
  objects     = ["test_table"]
  privileges  = ["SELECT", "UPDATE"]
}

# Not the role of all_tables either: its REVOKE ALL on the tables takes the
# column privileges too. Two column grants: the import needs the privilege.
resource "postgresql_grant" "columns" {
  database    = %[2]q
  role        = postgresql_role.other.name
  schema      = "test_schema"
  object_type = "column"
  objects     = ["other_table"]
  columns     = ["val"]
  privileges  = ["INSERT"]
}

resource "postgresql_grant" "columns_update" {
  database    = %[2]q
  role        = postgresql_role.other.name
  schema      = "test_schema"
  object_type = "column"
  objects     = ["other_table"]
  columns     = ["test_column_two"]
  privileges  = ["UPDATE"]
}

resource "postgresql_grant" "columns_select" {
  database    = %[2]q
  role        = postgresql_role.other.name
  schema      = "test_schema"
  object_type = "column"
  objects     = ["other_table"]
  columns     = ["val", "test_column_one"]
  privileges  = ["SELECT"]
}

resource "postgresql_grant" "sequences" {
  database    = %[2]q
  role        = postgresql_role.app.name
  schema      = "test_schema"
  object_type = "sequence"
  privileges  = ["USAGE"]
}

resource "postgresql_grant" "functions" {
  database    = %[2]q
  role        = postgresql_role.app.name
  schema      = "test_schema"
  object_type = "function"
  privileges  = ["EXECUTE"]
}
`, role, dbName)

	importStep := func(name, id string) resource.TestStep {
		return resource.TestStep{
			ResourceName:      "postgresql_grant." + name,
			ImportState:       true,
			ImportStateId:     id,
			ImportStateVerify: true,
		}
	}
	prefix := role + "|" + dbName + "|"

	resource.Test(t, resource.TestCase{
		PreCheck:  func() { testAccPreCheck(t) },
		Providers: testAccProviders,
		Steps: []resource.TestStep{
			{Config: config},
			importStep("database", prefix+"database"),
			importStep("schema", prefix+"schema|test_schema"),
			importStep("all_tables", prefix+"table|test_schema"),
			importStep("some_tables", role+"_other|"+dbName+"|table|test_schema|test_table"),
			importStep("columns", role+"_other|"+dbName+"|column|test_schema|other_table|val|INSERT"),
			{
				ResourceName:  "postgresql_grant.columns",
				ImportState:   true,
				ImportStateId: role + "_other|" + dbName + "|column|test_schema|other_table|val",
				ExpectError:   regexp.MustCompile(`several privileges on these columns`),
			},
			// The privilege in the ID, in any case.
			{
				ResourceName:      "postgresql_grant.columns_select",
				ImportState:       true,
				ImportStateId:     role + "_other|" + dbName + "|column|test_schema|other_table|val,test_column_one|select",
				ImportStateVerify: true,
			},
			// The only privilege on test_column_two: found by the import.
			importStep("columns_update", role+"_other|"+dbName+"|column|test_schema|other_table|test_column_two"),
			importStep("sequences", prefix+"sequence|test_schema"),
			importStep("functions", prefix+"function|test_schema"),
			{
				ResourceName:  "postgresql_grant.all_tables",
				ImportState:   true,
				ImportStateId: role + "_" + dbName + "_test_schema_table",
				ExpectError:   regexp.MustCompile(`has not the expected format role\|database\|object_type`),
			},
			{
				ResourceName:  "postgresql_grant.all_tables",
				ImportState:   true,
				ImportStateId: prefix + "table",
				ExpectError:   regexp.MustCompile(`object_type table needs a schema`),
			},
			{
				// No privilege at all on the tables of the schema public.
				ResourceName:  "postgresql_grant.some_tables",
				ImportState:   true,
				ImportStateId: prefix + "table|public",
				ExpectError:   regexp.MustCompile(`has no privilege to import`),
			},
		},
	})
}

func TestAccPostgresqlDefaultPrivileges_Import(t *testing.T) {
	skipIfNotAcc(t)

	dbSuffix, teardown := setupTestDatabase(t, true, true)
	defer teardown()
	dbName, owner := getTestDBNames(dbSuffix)

	const role = "tf_tests_import_defpriv"
	config := fmt.Sprintf(`
resource "postgresql_role" "app" {
  name = %[1]q
}

resource "postgresql_default_privileges" "in_schema" {
  database    = %[2]q
  role        = postgresql_role.app.name
  owner       = %[3]q
  schema      = "test_schema"
  object_type = "table"
  privileges  = ["SELECT", "INSERT"]
}

resource "postgresql_default_privileges" "everywhere" {
  database    = %[2]q
  role        = postgresql_role.app.name
  owner       = %[3]q
  object_type = "sequence"
  privileges  = ["USAGE"]
}
`, role, dbName, owner)

	prefix := role + "|" + dbName + "|" + owner + "|"
	resource.Test(t, resource.TestCase{
		PreCheck:  func() { testAccPreCheck(t) },
		Providers: testAccProviders,
		Steps: []resource.TestStep{
			{Config: config},
			{
				ResourceName:      "postgresql_default_privileges.in_schema",
				ImportState:       true,
				ImportStateId:     prefix + "table|test_schema",
				ImportStateVerify: true,
			},
			{
				ResourceName:      "postgresql_default_privileges.everywhere",
				ImportState:       true,
				ImportStateId:     prefix + "sequence",
				ImportStateVerify: true,
			},
			{
				ResourceName:  "postgresql_default_privileges.everywhere",
				ImportState:   true,
				ImportStateId: prefix + "function",
				ExpectError:   regexp.MustCompile(`has no default privilege`),
			},
		},
	})
}

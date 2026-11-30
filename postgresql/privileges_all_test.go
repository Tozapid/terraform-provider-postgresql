package postgresql

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/resource"
)

// privileges = ["ALL"] must stay as it is in the plan after the apply, on
// PostgreSQL 17+ too, where ALL includes MAINTAIN on tables
// (cyrilgdn/terraform-provider-postgresql#571, #303), and when the role owns
// the tables itself (#627). The test framework fails on a non-empty plan.
func TestAccPostgresqlPrivileges_All(t *testing.T) {
	skipIfNotAcc(t)

	dbSuffix, teardown := setupTestDatabase(t, true, true)
	defer teardown()
	dbName, ownerName := getTestDBNames(dbSuffix)

	createTestTables(t, dbSuffix, []string{"test_schema.all_1", "test_schema.all_2"}, "")
	// Owned by ownerName, the role of the owner case, with a sequence.
	dsn := testConnStr(t, dbName)
	// A non-superuser admin (RDS-like) must be a member of the new owner.
	dbExecute(t, dsn, fmt.Sprintf("GRANT %s TO CURRENT_USER", ownerName))
	dbExecute(t, dsn, fmt.Sprintf("GRANT CREATE ON SCHEMA test_schema TO %s", ownerName))
	for _, table := range []string{"test_schema.all_1", "test_schema.all_2"} {
		dbExecute(t, dsn, fmt.Sprintf("ALTER TABLE %s OWNER TO %s", table, ownerName))
	}
	dbExecute(t, dsn, "CREATE SEQUENCE test_schema.all_seq")

	config := fmt.Sprintf(`
locals {
  database = %[1]q
  owner    = %[2]q
}

resource "postgresql_role" "app" {
  name = "tf_tests_privileges_all"
}

resource "postgresql_grant" "tables" {
  database    = local.database
  schema      = "test_schema"
  role        = postgresql_role.app.name
  object_type = "table"
  privileges  = ["ALL"]
}

resource "postgresql_grant" "sequences" {
  database    = local.database
  schema      = "test_schema"
  role        = postgresql_role.app.name
  object_type = "sequence"
  privileges  = ["ALL"]
}

# The role owns the tables it is granted ALL on.
resource "postgresql_grant" "owner_tables" {
  database    = local.database
  schema      = "test_schema"
  role        = local.owner
  object_type = "table"
  privileges  = ["ALL"]
}

resource "postgresql_default_privileges" "tables" {
  database    = local.database
  owner       = local.owner
  schema      = "test_schema"
  role        = postgresql_role.app.name
  object_type = "table"
  privileges  = ["ALL"]
}

resource "postgresql_default_privileges" "sequences" {
  database    = local.database
  owner       = local.owner
  role        = postgresql_role.app.name
  object_type = "sequence"
  privileges  = ["ALL"]
}
`, dbName, ownerName)

	resource.Test(t, resource.TestCase{
		PreCheck:  func() { testAccPreCheck(t) },
		Providers: testAccProviders,
		Steps: []resource.TestStep{
			{Config: config},
			// Refreshed and planned again from scratch: still nothing to do.
			{Config: config, PlanOnly: true},
		},
	})
}

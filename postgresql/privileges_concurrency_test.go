package postgresql

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/resource"
)

// Terraform applies independent resources in parallel (10 at a time by
// default). Grants on the same database or schema, and default privileges of
// the same owner, for many roles at once used to fail with
// "pq: tuple concurrently updated" (cyrilgdn/terraform-provider-postgresql#178).
func TestAccPostgresqlPrivileges_Concurrent(t *testing.T) {
	skipIfNotAcc(t)

	dbSuffix, teardown := setupTestDatabase(t, true, true)
	defer teardown()
	dbName, ownerName := getTestDBNames(dbSuffix)

	const roles = 15
	config := func(privileges string) string {
		return fmt.Sprintf(`
locals {
  database = %[1]q
  owner    = %[2]q
}

resource "postgresql_role" "concurrent" {
  count = %[3]d
  name  = "tf_tests_concurrent_${count.index}"
}

resource "postgresql_grant" "database" {
  count       = %[3]d
  database    = local.database
  role        = postgresql_role.concurrent[count.index].name
  object_type = "database"
  privileges  = ["CONNECT"]
}

resource "postgresql_grant" "schema" {
  count       = %[3]d
  database    = local.database
  schema      = "test_schema"
  role        = postgresql_role.concurrent[count.index].name
  object_type = "schema"
  privileges  = %[4]s
}

resource "postgresql_grant" "tables" {
  count       = %[3]d
  database    = local.database
  schema      = "test_schema"
  role        = postgresql_role.concurrent[count.index].name
  object_type = "table"
  privileges  = ["SELECT"]
}

resource "postgresql_default_privileges" "tables" {
  count       = %[3]d
  database    = local.database
  owner       = local.owner
  role        = postgresql_role.concurrent[count.index].name
  object_type = "table"
  privileges  = ["SELECT"]
}
`, dbName, ownerName, roles, privileges)
	}

	createTestTables(t, dbSuffix, []string{"test_schema.test_table_1", "test_schema.test_table_2"}, "")

	resource.Test(t, resource.TestCase{
		PreCheck:  func() { testAccPreCheck(t) },
		Providers: testAccProviders,
		Steps: []resource.TestStep{
			{
				Config: config(`["USAGE"]`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("postgresql_grant.schema.0", "privileges.#", "1"),
					resource.TestCheckResourceAttr(fmt.Sprintf("postgresql_grant.schema.%d", roles-1), "privileges.#", "1"),
				),
			},
			{
				// Every grant on the schema is revoked and granted again at once.
				Config: config(`["USAGE", "CREATE"]`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("postgresql_grant.schema.0", "privileges.#", "2"),
					resource.TestCheckResourceAttr(fmt.Sprintf("postgresql_grant.schema.%d", roles-1), "privileges.#", "2"),
				),
			},
		},
	})
}

package postgresql

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/resource"
)

// Objects dropped outside of Terraform have nothing left to revoke: removing
// them from a grant, or destroying the grant, must not fail on
// "relation ... does not exist" (cyrilgdn/terraform-provider-postgresql#362).
func TestAccPostgresqlGrant_DroppedObjects(t *testing.T) {
	skipIfNotAcc(t)

	dbSuffix, teardown := setupTestDatabase(t, true, true)
	defer teardown()
	dbName, roleName := getTestDBNames(dbSuffix)
	dsn := testConnStr(t, dbName)

	createTestTables(t, dbSuffix, []string{"test_schema.dropped_1", "test_schema.dropped_2"}, "")

	grantConfig := func(objects string) string {
		return fmt.Sprintf(`
resource "postgresql_grant" "tables" {
  database    = %q
  schema      = "test_schema"
  role        = %q
  object_type = "table"
  objects     = %s
  privileges  = ["SELECT"]
}

resource "postgresql_grant" "schema" {
  database    = %q
  schema      = "test_schema"
  role        = %q
  object_type = "schema"
  privileges  = ["USAGE"]
}
`, dbName, roleName, objects, dbName, roleName)
	}
	// The grants are gone; something stays so that the configuration is valid.
	emptyConfig := `
resource "postgresql_role" "keep" {
  name = "tf_tests_dropped_objects_keep"
}
`

	resource.Test(t, resource.TestCase{
		PreCheck:  func() { testAccPreCheck(t) },
		Providers: testAccProviders,
		Steps: []resource.TestStep{
			{
				Config: grantConfig(`["dropped_1", "dropped_2"]`),
				Check:  resource.TestCheckResourceAttr("postgresql_grant.tables", "objects.#", "2"),
			},
			{
				// dropped_2 is dropped, then removed from objects: the update
				// revokes the previous objects, dropped_2 included.
				PreConfig: func() { dbExecute(t, dsn, "DROP TABLE test_schema.dropped_2") },
				Config:    grantConfig(`["dropped_1"]`),
				Check:     resource.TestCheckResourceAttr("postgresql_grant.tables", "objects.#", "1"),
			},
			{
				// Everything is dropped (the schema too), then the grants are
				// destroyed.
				PreConfig: func() { dbExecute(t, dsn, "DROP SCHEMA test_schema CASCADE") },
				Config:    emptyConfig,
			},
		},
	})
}

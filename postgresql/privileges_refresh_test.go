package postgresql

import (
	"fmt"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/resource"
)

// Many grants and default privileges of a single role, refreshed in parallel,
// used to deadlock (cyrilgdn/terraform-provider-postgresql#165).
func TestAccPostgresqlPrivileges_RefreshManyForOneRole(t *testing.T) {
	skipIfNotAcc(t)

	dbSuffix, teardown := setupTestDatabase(t, true, true)
	defer teardown()
	dbName, ownerName := getTestDBNames(dbSuffix)

	const tables = 12
	var names []string
	for i := 0; i < tables; i++ {
		names = append(names, fmt.Sprintf("test_schema.refresh_%d", i))
	}
	createTestTables(t, dbSuffix, names, "")

	var b strings.Builder
	fmt.Fprintf(&b, `
locals {
  database = %q
  owner    = %q
}

resource "postgresql_role" "app" {
  name = "tf_tests_refresh_many"
}

resource "postgresql_grant" "database" {
  database    = local.database
  role        = postgresql_role.app.name
  object_type = "database"
  privileges  = ["CONNECT", "TEMPORARY"]
}

resource "postgresql_grant" "schema" {
  database    = local.database
  schema      = "test_schema"
  role        = postgresql_role.app.name
  object_type = "schema"
  privileges  = ["USAGE"]
}
`, dbName, ownerName)
	for i := 0; i < tables; i++ {
		fmt.Fprintf(&b, `
resource "postgresql_grant" "table_%[1]d" {
  database    = local.database
  schema      = "test_schema"
  role        = postgresql_role.app.name
  object_type = "table"
  objects     = ["refresh_%[1]d"]
  privileges  = ["SELECT", "INSERT"]
}
`, i)
	}
	for _, objectType := range []string{"table", "sequence", "function", "type"} {
		fmt.Fprintf(&b, `
resource "postgresql_default_privileges" "%[1]s" {
  database    = local.database
  owner       = local.owner
  role        = postgresql_role.app.name
  object_type = %[1]q
  privileges  = [%[2]s]
}
`, objectType, map[string]string{
			"table": `"SELECT"`, "sequence": `"USAGE"`, "function": `"EXECUTE"`, "type": `"USAGE"`,
		}[objectType])
	}
	config := b.String()

	steps := []resource.TestStep{{Config: config}}
	for i := 0; i < 3; i++ {
		steps = append(steps, resource.TestStep{Config: config, PlanOnly: true})
	}

	resource.Test(t, resource.TestCase{
		PreCheck:  func() { testAccPreCheck(t) },
		Providers: testAccProviders,
		Steps:     steps,
	})
}

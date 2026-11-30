package postgresql

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/resource"
)

// A role that owns objects, or has privileges, in another database than the
// one of the provider is dropped: REASSIGN/DROP OWNED used to run only in the
// database of the provider, and DROP ROLE failed with "role ... cannot be
// dropped because some objects depend on it"
// (cyrilgdn/terraform-provider-postgresql#435).
func TestAccPostgresqlRole_DropWithObjectsInOtherDatabase(t *testing.T) {
	skipIfNotAcc(t)

	admin := getTestConfig(t).Username
	config := func(withRole bool) string {
		role, owner := "", fmt.Sprintf("%q", admin)
		if withRole {
			role = `
resource "postgresql_role" "owner" {
  name = "tf_tests_drop_owner"
}

resource "postgresql_default_privileges" "tables" {
  database    = postgresql_database.other.name
  owner       = postgresql_role.owner.name
  role        = "public"
  schema      = postgresql_schema.owned.name
  object_type = "table"
  privileges  = ["SELECT"]
}
`
			owner = "postgresql_role.owner.name"
		}
		return fmt.Sprintf(`
resource "postgresql_database" "other" {
  name = "tf_tests_drop_other_db"
}
%s
resource "postgresql_schema" "owned" {
  database = postgresql_database.other.name
  name     = "tf_tests_drop_schema"
  owner    = %s
}
`, role, owner)
	}

	resource.Test(t, resource.TestCase{
		PreCheck:     func() { testAccPreCheck(t) },
		Providers:    testAccProviders,
		CheckDestroy: testAccCheckPostgresqlRoleDestroy,
		Steps: []resource.TestStep{
			{
				Config: config(true),
				Check:  resource.TestCheckResourceAttr("postgresql_schema.owned", "owner", "tf_tests_drop_owner"),
			},
			{
				// The role is removed, and the schema goes to the admin.
				Config: config(false),
				Check:  resource.TestCheckResourceAttr("postgresql_schema.owned", "owner", admin),
			},
		},
	})
}

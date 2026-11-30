package postgresql

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/resource"
)

// A role granted ALL on the objects of a schema, which then creates objects
// itself (an application creating its tables on startup). Their ACL is NULL,
// the owner's default privileges, which used to read as no privilege at all:
// every plan wanted to grant them again (cyrilgdn/terraform-provider-postgresql#627).
func TestAccPostgresqlGrant_ObjectsOwnedByTheRole(t *testing.T) {
	skipIfNotAcc(t)

	dbSuffix, teardown := setupTestDatabase(t, true, true)
	defer teardown()
	dbName, _ := getTestDBNames(dbSuffix)

	const role = "tf_tests_owner_grant_app"
	config := fmt.Sprintf(`
resource "postgresql_role" "app" {
  name = %[1]q
}

resource "postgresql_schema" "app" {
  database     = %[2]q
  name         = "app"
  owner        = postgresql_role.app.name
  drop_cascade = true
}

resource "postgresql_grant" "tables" {
  database    = %[2]q
  role        = postgresql_role.app.name
  schema      = postgresql_schema.app.name
  object_type = "table"
  privileges  = ["ALL"]
}

resource "postgresql_grant" "sequences" {
  database    = %[2]q
  role        = postgresql_role.app.name
  schema      = postgresql_schema.app.name
  object_type = "sequence"
  privileges  = ["ALL"]
}

resource "postgresql_grant" "functions" {
  database    = %[2]q
  role        = postgresql_role.app.name
  schema      = postgresql_schema.app.name
  object_type = "function"
  privileges  = ["EXECUTE"]
}
`, role, dbName)

	resource.Test(t, resource.TestCase{
		PreCheck:  func() { testAccPreCheck(t) },
		Providers: testAccProviders,
		Steps: []resource.TestStep{
			{Config: config},
			{
				// The role creates its objects: no grant runs on them, their
				// ACL stays NULL. The admin is not a superuser on RDS: it grants
				// itself the role to act as it (PG 16+ gives the creator of a
				// role ADMIN, not SET).
				PreConfig: func() {
					dbExecute(t, testConnStr(t, dbName), fmt.Sprintf(`
						GRANT %[1]s TO CURRENT_USER;
						SET ROLE %[1]s;
						CREATE TABLE app.events (id bigserial PRIMARY KEY);
						CREATE VIEW app.recent AS SELECT id FROM app.events;
						CREATE SEQUENCE app.counter;
						CREATE FUNCTION app.answer() RETURNS int LANGUAGE sql AS 'SELECT 42';
						RESET ROLE;
						REVOKE %[1]s FROM CURRENT_USER;
					`, role))
				},
				Config:   config,
				PlanOnly: true,
			},
		},
	})
}

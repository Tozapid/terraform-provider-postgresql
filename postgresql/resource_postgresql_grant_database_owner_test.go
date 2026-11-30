package postgresql

import (
	"database/sql"
	"fmt"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/resource"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
)

// A database owned by another role than the admin, as in a module making an
// <app>_owner role per database. Without superuser (RDS), the GRANT used to run
// as the admin, who has no privilege on the database: PostgreSQL only warns
// "no privileges were granted", and every plan wanted to grant them again.
func TestAccPostgresqlGrant_DatabaseOwnedByAnotherRole(t *testing.T) {
	config := `
resource "postgresql_role" "owner" {
  name = "tf_tests_dbgrant_owner"
}

resource "postgresql_database" "app" {
  name  = "tf_tests_dbgrant_app"
  owner = postgresql_role.owner.name
}

resource "postgresql_role" "rw" {
  name = "tf_tests_dbgrant_rw"
}

resource "postgresql_grant" "rw_database" {
  database    = postgresql_database.app.name
  role        = postgresql_role.rw.name
  object_type = "database"
  privileges  = ["CONNECT", "CREATE"]
}
`
	resource.Test(t, resource.TestCase{
		PreCheck:     func() { testAccPreCheck(t) },
		Providers:    testAccProviders,
		CheckDestroy: testAccCheckPostgresqlDatabaseDestroy,
		Steps: []resource.TestStep{
			{
				// The framework also fails on a non-empty plan after the apply.
				Config: config,
				Check:  testAccCheckDatabaseACL("tf_tests_dbgrant_app", "tf_tests_dbgrant_rw", "CTc", "Cc"),
			},
		},
	})
}

// testAccCheckDatabaseACL checks that role has the privileges of the ACL
// letters in the database (any of the given spellings).
func testAccCheckDatabaseACL(database, role string, letters ...string) resource.TestCheckFunc {
	return func(*terraform.State) error {
		client := testAccProvider.Meta().(*Client)
		db, err := client.Connect()
		if err != nil {
			return err
		}
		var acl sql.NullString
		if err := db.QueryRow("SELECT datacl::text FROM pg_database WHERE datname = $1", database).Scan(&acl); err != nil {
			return err
		}
		for _, l := range letters {
			if strings.Contains(acl.String, role+"="+l+"/") {
				return nil
			}
		}
		return fmt.Errorf("%s has not the expected privileges on %s: %s", role, database, acl.String)
	}
}

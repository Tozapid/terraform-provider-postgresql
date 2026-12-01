package postgresql

import (
	"fmt"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/resource"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
	"github.com/lib/pq"
)

// testAccCheckNoSecretInState fails when a value of the state holds secret.
func testAccCheckNoSecretInState(secret string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		for name, rs := range s.RootModule().Resources {
			for key, value := range rs.Primary.Attributes {
				if strings.Contains(value, secret) {
					return fmt.Errorf("%s.%s holds the secret", name, key)
				}
			}
		}
		return nil
	}
}

// testAccCheckUserMappingOption compares an option of the user mapping in
// PostgreSQL with expected.
func testAccCheckUserMappingOption(user, server, option, expected string) resource.TestCheckFunc {
	return func(*terraform.State) error {
		client := testAccProvider.Meta().(*Client)
		db, err := client.Connect()
		if err != nil {
			return err
		}
		var options []string
		if err := db.QueryRow(
			"SELECT umoptions FROM pg_user_mappings WHERE usename = $1 AND srvname = $2", user, server,
		).Scan(pq.Array(&options)); err != nil {
			return err
		}
		for _, o := range options {
			if key, value, _ := strings.Cut(o, "="); key == option {
				if value != expected {
					return fmt.Errorf("option %s of the user mapping is %q, expected %q", option, value, expected)
				}
				return nil
			}
		}
		return fmt.Errorf("the user mapping has no option %s: %v", option, options)
	}
}

func TestAccPostgresqlUserMapping_PasswordWO(t *testing.T) {
	config := func(options, passwordWO string) string {
		return fmt.Sprintf(`
resource "postgresql_extension" "postgres_fdw" {
  name = "postgres_fdw"
}

resource "postgresql_server" "wo" {
  server_name = "tf_tests_wo_server"
  fdw_name    = "postgres_fdw"
  options     = { host = "foo", dbname = "foodb" }
  depends_on  = [postgresql_extension.postgres_fdw]
}

resource "postgresql_role" "wo" {
  name = "tf_tests_wo_mapping"
}

resource "postgresql_user_mapping" "wo" {
  server_name = postgresql_server.wo.server_name
  user_name   = postgresql_role.wo.name
  options     = %s
  %s
}
`, options, passwordWO)
	}

	resource.Test(t, resource.TestCase{
		PreCheck: func() {
			testAccPreCheck(t)
			testCheckCompatibleVersion(t, featureServer)
			testSuperuserPreCheck(t)
		},
		Providers:    testAccProviders,
		CheckDestroy: testAccCheckPostgresqlUserMappingDestroy,
		Steps: []resource.TestStep{
			{
				// The password in options, as before: in the state.
				Config: config(`{ user = "admin", password = "tf-old-secret" }`, ""),
				Check:  testAccCheckUserMappingOption("tf_tests_wo_mapping", "tf_tests_wo_server", "password", "tf-old-secret"),
			},
			{
				// Moved to password_wo: the option is replaced, the state
				// keeps no password.
				Config: config(`{ user = "admin" }`, `password_wo = "tf-new-secret"
  password_wo_version = "1"`),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckUserMappingOption("tf_tests_wo_mapping", "tf_tests_wo_server", "password", "tf-new-secret"),
					testAccCheckUserMappingOption("tf_tests_wo_mapping", "tf_tests_wo_server", "user", "admin"),
					resource.TestCheckNoResourceAttr("postgresql_user_mapping.wo", "options.password"),
					testAccCheckNoSecretInState("tf-new-secret"),
					testAccCheckNoSecretInState("tf-old-secret"),
				),
			},
			{
				// A new value without a new version: not applied.
				Config: config(`{ user = "admin" }`, `password_wo = "tf-ignored-secret"
  password_wo_version = "1"`),
				PlanOnly: true,
			},
			{
				Config: config(`{ user = "admin" }`, `password_wo = "tf-newer-secret"
  password_wo_version = "2"`),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckUserMappingOption("tf_tests_wo_mapping", "tf_tests_wo_server", "password", "tf-newer-secret"),
					testAccCheckNoSecretInState("tf-newer-secret"),
				),
			},
		},
	})
}

func TestAccPostgresqlSubscription_ConnInfoWO(t *testing.T) {
	skipIfNotAcc(t)

	dbSuffixPub, teardownPub := setupTestDatabase(t, true, true)
	dbSuffixSub, teardownSub := setupTestDatabase(t, true, true)
	defer teardownPub()
	defer teardownSub()
	testTables := []string{"test_schema.test_table_1"}
	createTestTables(t, dbSuffixPub, testTables, "")
	createTestTables(t, dbSuffixSub, testTables, "")

	dbNamePub, _ := getTestDBNames(dbSuffixPub)
	dbNameSub, _ := getTestDBNames(dbSuffixSub)
	conninfo := getConnInfo(t, dbNamePub)
	password := getTestConfig(t).Password
	var firstOID uint32

	config := func(version string) string {
		return fmt.Sprintf(`
resource "postgresql_publication" "pub" {
  name     = "tf_tests_wo_publication"
  database = %[1]q
  tables   = ["test_schema.test_table_1"]
}

resource "postgresql_replication_slot" "slot" {
  name     = "tf_tests_wo_subscription"
  database = %[1]q
  plugin   = "pgoutput"
}

resource "postgresql_subscription" "sub" {
  name                = postgresql_replication_slot.slot.name
  database            = %[2]q
  conninfo_wo         = %[3]q
  conninfo_wo_version = %[4]q
  publications        = [postgresql_publication.pub.name]
  create_slot         = false
}
`, dbNamePub, dbNameSub, conninfo, version)
	}

	resource.Test(t, resource.TestCase{
		PreCheck: func() {
			testAccPreCheck(t)
			testSuperuserPreCheck(t)
		},
		Providers:    testAccProviders,
		CheckDestroy: testAccCheckPostgresqlSubscriptionDestroy,
		Steps: []resource.TestStep{
			{
				Config: config("1"),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckPostgresqlSubscriptionExists("postgresql_subscription.sub"),
					testAccCheckSubscriptionOID(dbNameSub, "tf_tests_wo_subscription", &firstOID, true),
					resource.TestCheckNoResourceAttr("postgresql_subscription.sub", "conninfo"),
					testAccCheckNoSecretInState("password="+password),
				),
			},
			{
				// A new version recreates it, as a new conninfo does: another
				// OID. Not checked for streaming: the walsender of the new one
				// may not be up yet.
				Config: config("2"),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckSubscriptionOID(dbNameSub, "tf_tests_wo_subscription", &firstOID, false),
					testAccCheckNoSecretInState("password="+password),
				),
			},
		},
	})
	coolDown()
}

// testAccCheckSubscriptionOID saves the OID of the subscription in oid
// (save), or checks that it is another one now.
func testAccCheckSubscriptionOID(database, name string, oid *uint32, save bool) resource.TestCheckFunc {
	return func(*terraform.State) error {
		client := testAccProvider.Meta().(*Client)
		txn, err := startTransaction(client, database)
		if err != nil {
			return err
		}
		defer deferredRollback(txn)
		var current uint32
		if err := txn.QueryRow("SELECT oid FROM pg_catalog.pg_subscription WHERE subname = $1", name).Scan(&current); err != nil {
			return fmt.Errorf("subscription %s: %w", name, err)
		}
		if save {
			*oid = current
		} else if current == *oid {
			return fmt.Errorf("subscription %s was not recreated (OID %d)", name, current)
		}
		return nil
	}
}

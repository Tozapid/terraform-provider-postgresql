package postgresql

import (
	"database/sql"
	"fmt"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/resource"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
	"github.com/lib/pq"
)

// parallelSettings are user-settable parameters (a non-superuser may set them
// on a role), applied at once.
var parallelSettings = [][2]string{
	{"work_mem", "8MB"}, {"maintenance_work_mem", "128MB"}, {"temp_buffers", "16MB"},
	{"vacuum_cost_delay", "10ms"}, {"client_min_messages", "warning"},
	{"default_statistics_target", "200"}, {"random_page_cost", "1.1"}, {"enable_seqscan", "on"},
}

func TestAccPostgresqlSetting_Basic(t *testing.T) {
	skipIfNotAcc(t)

	dbSuffix, teardown := setupTestDatabase(t, true, true)
	defer teardown()
	dbName, _ := getTestDBNames(dbSuffix)

	const role = "tf_tests_setting_role"
	config := func(timeout, searchPath string) string {
		var parallel strings.Builder
		// Several parameters of the same role applied at once: they update
		// the same pg_db_role_setting row.
		for i, p := range parallelSettings {
			fmt.Fprintf(&parallel, `
resource "postgresql_role_setting" "parallel_%d" {
  role  = postgresql_role.app.name
  name  = %q
  value = %q
}
`, i, p[0], p[1])
		}
		return fmt.Sprintf(`
resource "postgresql_role" "app" {
  name = %[1]q
}

# Not statement_timeout: postgresql_role manages it itself.
resource "postgresql_role_setting" "timeout" {
  role  = postgresql_role.app.name
  name  = "lock_timeout"
  value = %[3]q
}

resource "postgresql_role_setting" "search_path" {
  role     = postgresql_role.app.name
  database = %[2]q
  name     = "search_path"
  value    = %[4]q
}

# A string with a comma and a quote, not a list.
resource "postgresql_role_setting" "string" {
  role  = postgresql_role.app.name
  name  = "application_name"
  value = "x,y, it's"
}

resource "postgresql_database_setting" "timezone" {
  database = %[2]q
  name     = "timezone"
  value    = "Europe/Berlin"
}
%[5]s`, role, dbName, timeout, searchPath, parallel.String())
	}

	resource.Test(t, resource.TestCase{
		PreCheck:     func() { testAccPreCheck(t) },
		Providers:    testAccProviders,
		CheckDestroy: testAccCheckSettingsDestroy(role, dbName),
		Steps: []resource.TestStep{
			{
				Config: config("30s", `"$user", public, My Schema`),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckSetting(role, "", "lock_timeout", "30s"),
					// One element per schema, quoted by PostgreSQL where needed.
					testAccCheckSetting(role, dbName, "search_path", `"$user", public, "My Schema"`),
					testAccCheckSetting(role, "", "application_name", "x,y, it's"),
					testAccCheckSetting("", dbName, "TimeZone", "Europe/Berlin"),
					testAccCheckSetting(role, "", "work_mem", "8MB"),
				),
			},
			{ResourceName: "postgresql_role_setting.timeout", ImportState: true, ImportStateVerify: true},
			{ResourceName: "postgresql_role_setting.search_path", ImportState: true, ImportStateVerify: true},
			{ResourceName: "postgresql_database_setting.timezone", ImportState: true, ImportStateVerify: true},
			{
				Config: config("1min", "public"),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckSetting(role, "", "lock_timeout", "1min"),
					testAccCheckSetting(role, dbName, "search_path", "public"),
				),
			},
			{
				// Changed outside of Terraform: the plan puts it back.
				PreConfig: func() {
					dbExecute(t, testConnStr(t, "postgres"), fmt.Sprintf("ALTER ROLE %s SET lock_timeout TO '5s'", role))
				},
				Config:             config("1min", "public"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
			{
				Config: config("1min", "public"),
				Check:  testAccCheckSetting(role, "", "lock_timeout", "1min"),
			},
		},
	})
}

// testAccCheckSetting compares a parameter in pg_db_role_setting with
// expected; role or database empty for every role or database.
func testAccCheckSetting(role, database, name, expected string) resource.TestCheckFunc {
	return func(*terraform.State) error {
		value, found, err := readTestSetting(role, database, name)
		if err != nil {
			return err
		}
		if !found {
			return fmt.Errorf("parameter %s not set (role %q, database %q)", name, role, database)
		}
		if value != expected {
			return fmt.Errorf("parameter %s is %q, expected %q", name, value, expected)
		}
		return nil
	}
}

func testAccCheckSettingsDestroy(role, database string) resource.TestCheckFunc {
	return func(*terraform.State) error {
		for _, name := range []string{"lock_timeout", "application_name", "work_mem"} {
			if _, found, err := readTestSetting(role, "", name); err != nil || found {
				return fmt.Errorf("parameter %s of %s still set (%v)", name, role, err)
			}
		}
		if _, found, err := readTestSetting("", database, "TimeZone"); err != nil || found {
			return fmt.Errorf("TimeZone of %s still set (%v)", database, err)
		}
		return nil
	}
}

func readTestSetting(role, database, name string) (string, bool, error) {
	client := testAccProvider.Meta().(*Client)
	db, err := client.Connect()
	if err != nil {
		return "", false, err
	}
	var config []string
	err = db.QueryRow(`
		SELECT setconfig FROM pg_db_role_setting
		WHERE setrole = COALESCE((SELECT oid FROM pg_roles WHERE rolname = $1), 0)
		  AND setdatabase = COALESCE((SELECT oid FROM pg_database WHERE datname = $2), 0)`,
		role, database,
	).Scan(pq.Array(&config))
	if err == sql.ErrNoRows {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	for _, entry := range config {
		if key, value, ok := strings.Cut(entry, "="); ok && key == name {
			return value, true, nil
		}
	}
	return "", false, nil
}

// A parameter of an extension (placeholder), which only a superuser may set on
// a role.
func TestAccPostgresqlSetting_CustomParameter(t *testing.T) {
	const role = "tf_tests_setting_custom"
	config := fmt.Sprintf(`
resource "postgresql_role" "app" {
  name = %q
}

resource "postgresql_role_setting" "custom" {
  role  = postgresql_role.app.name
  name  = "tf_tests.flags"
  value = "read, write"
}
`, role)

	resource.Test(t, resource.TestCase{
		PreCheck: func() {
			testAccPreCheck(t)
			testSuperuserPreCheck(t)
		},
		Providers: testAccProviders,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check:  testAccCheckSetting(role, "", "tf_tests.flags", "read, write"),
			},
			{ResourceName: "postgresql_role_setting.custom", ImportState: true, ImportStateVerify: true},
		},
	})
}

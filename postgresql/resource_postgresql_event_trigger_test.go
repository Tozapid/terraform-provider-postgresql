package postgresql

import (
	"database/sql"
	"fmt"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/resource"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
)

func TestAccPostgresqlEventTrigger_Basic(t *testing.T) {
	skipIfNotAcc(t)

	dbSuffix, teardown := setupTestDatabase(t, true, true)
	defer teardown()
	dbName, _ := getTestDBNames(dbSuffix)

	config := func(status string) string {
		return fmt.Sprintf(`
resource "postgresql_function" "deny" {
  name     = "tf_tests_deny_drop"
  database = %[1]q
  returns  = "event_trigger"
  language = "plpgsql"
  body     = <<-EOF
    BEGIN
      RAISE EXCEPTION 'command %% is disabled', tg_tag;
    END;
  EOF
}

resource "postgresql_event_trigger" "deny_drop" {
  name     = "tf_tests_deny_drop"
  database = %[1]q
  on       = "ddl_command_start"
  function = postgresql_function.deny.name
  status   = %[2]q
  comment  = "no DROP TABLE"

  filter {
    variable = "TAG"
    # Kept as written, whatever the case PostgreSQL stores.
    values = ["drop table", "DROP VIEW"]
  }
}
`, dbName, status)
	}
	const trigger = "postgresql_event_trigger.deny_drop"

	resource.Test(t, resource.TestCase{
		PreCheck: func() {
			testAccPreCheck(t)
			testCheckCompatibleVersion(t, featureEventTrigger)
			// Only a superuser may create event triggers.
			testSuperuserPreCheck(t)
		},
		Providers:    testAccProviders,
		CheckDestroy: testAccCheckEventTriggerDestroy(t, dbName),
		Steps: []resource.TestStep{
			{
				Config: config("enable"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(trigger, "on", "ddl_command_start"),
					resource.TestCheckResourceAttr(trigger, "function_schema", "public"),
					resource.TestCheckResourceAttr(trigger, "status", "enable"),
					resource.TestCheckResourceAttr(trigger, "comment", "no DROP TABLE"),
					resource.TestCheckResourceAttr(trigger, "filter.0.values.#", "2"),
					resource.TestCheckResourceAttr(trigger, "owner", getTestConfig(t).Username),
					testAccCheckDropTable(t, dbName, false),
				),
			},
			{ResourceName: trigger, ImportState: true, ImportStateVerify: true, ImportStateVerifyIgnore: []string{"filter"}},
			{
				Config: config("disable"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(trigger, "status", "disable"),
					testAccCheckDropTable(t, dbName, true),
				),
			},
		},
	})
}

// testAccCheckDropTable tries to drop a new table: allowed tells whether the
// event trigger lets it through.
func testAccCheckDropTable(t *testing.T, database string, allowed bool) resource.TestCheckFunc {
	return func(*terraform.State) error {
		db, err := sql.Open("postgres", testConnStr(t, database))
		if err != nil {
			return err
		}
		defer closeDB(t, db)

		if _, err := db.Exec("CREATE TABLE IF NOT EXISTS tf_tests_dropped (id int)"); err != nil {
			return err
		}
		_, err = db.Exec("DROP TABLE tf_tests_dropped")
		switch {
		case allowed && err != nil:
			return fmt.Errorf("DROP TABLE should be allowed: %w", err)
		case !allowed && (err == nil || !strings.Contains(err.Error(), "DROP TABLE is disabled")):
			return fmt.Errorf("DROP TABLE should be refused by the event trigger, got %v", err)
		}
		return nil
	}
}

func testAccCheckEventTriggerDestroy(t *testing.T, database string) resource.TestCheckFunc {
	return func(*terraform.State) error {
		db, err := sql.Open("postgres", testConnStr(t, database))
		if err != nil {
			return err
		}
		defer closeDB(t, db)

		var count int
		if err := db.QueryRow("SELECT count(*) FROM pg_event_trigger WHERE evtname LIKE 'tf_tests_%'").Scan(&count); err != nil {
			return err
		}
		if count != 0 {
			return fmt.Errorf("%d event trigger(s) still exist", count)
		}
		return nil
	}
}

func TestSameTags(t *testing.T) {
	if !sameTags([]string{"drop table", "DROP  VIEW"}, []string{"DROP VIEW", "DROP TABLE"}) {
		t.Error("tags differing by case, spaces and order should be the same")
	}
	if sameTags([]string{"DROP TABLE"}, []string{"DROP VIEW"}) {
		t.Error("different tags should differ")
	}
}

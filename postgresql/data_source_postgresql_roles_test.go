package postgresql

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/resource"
)

func TestAccPostgresqlDataSourceRolesDatabasesViews(t *testing.T) {
	skipIfNotAcc(t)

	dbSuffix, teardown := setupTestDatabase(t, true, true)
	defer teardown()
	dbName, _ := getTestDBNames(dbSuffix)

	dsn := testConnStr(t, dbName)
	dbExecute(t, dsn, "CREATE SCHEMA views_schema")
	dbExecute(t, dsn, "CREATE VIEW views_schema.plain AS SELECT 1 AS one")
	dbExecute(t, dsn, "CREATE MATERIALIZED VIEW views_schema.cached AS SELECT 2 AS two")

	resources := `
resource "postgresql_role" "group" {
  name = "tf_tests_ds_group"
}

resource "postgresql_role" "app" {
  name             = "tf_tests_ds_app"
  login            = true
  connection_limit = 7
  comment          = "the app"
  roles            = [postgresql_role.group.name]
}

resource "postgresql_role_setting" "app_work_mem" {
  role  = postgresql_role.app.name
  name  = "work_mem"
  value = "16MB"
}

resource "postgresql_database" "listed" {
  name    = "tf_tests_ds_listed"
  comment = "listed db"
}
`
	dataSources := fmt.Sprintf(`
data "postgresql_role" "app" {
  name       = postgresql_role.app.name
  depends_on = [postgresql_role_setting.app_work_mem]
}

data "postgresql_roles" "tests" {
  like_any_patterns = ["tf_tests_ds_%%"]
  depends_on        = [postgresql_role.app]
}

data "postgresql_roles" "login_only" {
  like_any_patterns = ["tf_tests_ds_%%"]
  login             = true
  depends_on        = [postgresql_role.app]
}

# A pattern with a quote used to break the query.
data "postgresql_roles" "quoted" {
  like_any_patterns = ["it's%%"]
}

data "postgresql_databases" "tests" {
  regex_pattern = "^tf_tests_ds_"
  depends_on    = [postgresql_database.listed]
}

data "postgresql_views" "all" {
  database = %[1]q
  schemas  = ["views_schema"]
}

data "postgresql_views" "plain_only" {
  database             = %[1]q
  schemas              = ["views_schema"]
  include_materialized = false
}
`, dbName)

	resource.Test(t, resource.TestCase{
		PreCheck:  func() { testAccPreCheck(t) },
		Providers: testAccProviders,
		Steps: []resource.TestStep{
			{Config: resources},
			{
				Config: resources + dataSources,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("data.postgresql_role.app", "login", "true"),
					resource.TestCheckResourceAttr("data.postgresql_role.app", "connection_limit", "7"),
					resource.TestCheckResourceAttr("data.postgresql_role.app", "comment", "the app"),
					resource.TestCheckResourceAttr("data.postgresql_role.app", "roles.#", "1"),
					resource.TestCheckResourceAttr("data.postgresql_role.app", "roles.0", "tf_tests_ds_group"),
					resource.TestCheckResourceAttr("data.postgresql_role.app", "settings.work_mem", "16MB"),

					resource.TestCheckResourceAttr("data.postgresql_roles.tests", "roles.#", "2"),
					resource.TestCheckResourceAttr("data.postgresql_roles.tests", "roles.0.name", "tf_tests_ds_app"),
					resource.TestCheckResourceAttr("data.postgresql_roles.tests", "roles.1.name", "tf_tests_ds_group"),
					resource.TestCheckResourceAttr("data.postgresql_roles.login_only", "roles.#", "1"),
					resource.TestCheckResourceAttr("data.postgresql_roles.quoted", "roles.#", "0"),

					resource.TestCheckResourceAttr("data.postgresql_databases.tests", "databases.#", "1"),
					resource.TestCheckResourceAttr("data.postgresql_databases.tests", "databases.0.name", "tf_tests_ds_listed"),
					resource.TestCheckResourceAttr("data.postgresql_databases.tests", "databases.0.comment", "listed db"),
					resource.TestCheckResourceAttr("data.postgresql_databases.tests", "databases.0.allow_connections", "true"),

					resource.TestCheckResourceAttr("data.postgresql_views.all", "views.#", "2"),
					resource.TestCheckResourceAttr("data.postgresql_views.all", "views.0.object_name", "cached"),
					resource.TestCheckResourceAttr("data.postgresql_views.all", "views.0.materialized", "true"),
					resource.TestCheckResourceAttr("data.postgresql_views.plain_only", "views.#", "1"),
					resource.TestCheckResourceAttr("data.postgresql_views.plain_only", "views.0.object_name", "plain"),
				),
			},
		},
	})
}

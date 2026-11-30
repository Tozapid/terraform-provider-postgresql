package postgresql

import (
	"database/sql"
	"fmt"
	"net/url"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/resource"
)

func TestConnStrRole(t *testing.T) {
	c := Config{Scheme: "postgres", Host: "h", Port: 5432, Username: "u", Role: `ops group\x`}
	query := c.connStr("db")[strings.Index(c.connStr("db"), "?")+1:]
	values, err := url.ParseQuery(query)
	if err != nil {
		t.Fatal(err)
	}
	if got, expected := values.Get("options"), `-c role=ops\ group\\x`; got != expected {
		t.Errorf("options = %q, expected %q", got, expected)
	}
	if got := c.getDatabaseUsername(); got != `ops group\x` {
		t.Errorf("getDatabaseUsername() = %q, expected the role", got)
	}
}

// With `role`, the provider acts as a NOLOGIN group role: what it creates is
// owned by the group (cyrilgdn/terraform-provider-postgresql#604).
func TestAccPostgresqlProvider_Role(t *testing.T) {
	skipIfNotAcc(t)

	dbSuffix, teardown := setupTestDatabase(t, true, true)
	defer teardown()
	dbName, _ := getTestDBNames(dbSuffix)

	const group = "tf_tests_provider_group"
	admin := testConnStr(t, "postgres")
	dbExecute(t, admin, "CREATE ROLE "+group+" NOLOGIN")
	defer dbExecute(t, admin, "DROP ROLE IF EXISTS "+group)
	dbExecute(t, admin, fmt.Sprintf("GRANT %s TO CURRENT_USER", group))
	// The group owns the database, as in a setup where the login users only
	// act through it.
	owner := ""
	if err := sqlQueryRow(t, admin, "SELECT pg_get_userbyid(datdba) FROM pg_database WHERE datname = $1", dbName, &owner); err != nil {
		t.Fatal(err)
	}
	dbExecute(t, admin, fmt.Sprintf("ALTER DATABASE %s OWNER TO %s", dbName, group))
	defer dbExecute(t, admin, fmt.Sprintf("ALTER DATABASE %s OWNER TO %s", dbName, owner))

	resource.Test(t, resource.TestCase{
		PreCheck:  func() { testAccPreCheck(t) },
		Providers: testAccProviders,
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
provider "postgresql" {
  alias = "group"
  role  = %q
}

resource "postgresql_schema" "owned_by_group" {
  provider = postgresql.group
  name     = "tf_tests_group_schema"
  database = %q
}
`, group, dbName),
				Check: resource.TestCheckResourceAttr("postgresql_schema.owned_by_group", "owner", group),
			},
		},
	})
}

func sqlQueryRow(t *testing.T, dsn, query string, arg any, dest any) error {
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		return err
	}
	defer closeDB(t, db)
	return db.QueryRow(query, arg).Scan(dest)
}

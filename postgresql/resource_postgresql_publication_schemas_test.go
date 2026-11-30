package postgresql

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/resource"
)

// FOR TABLES IN SCHEMA (PostgreSQL 15+): the tables published through their
// schema are not listed in `tables`, so the plan stays empty.
func TestAccPostgresqlPublication_Schemas(t *testing.T) {
	skipIfNotAcc(t)

	dbSuffix, teardown := setupTestDatabase(t, true, true)
	defer teardown()
	dbName, _ := getTestDBNames(dbSuffix)

	dsn := testConnStr(t, dbName)
	for _, statement := range []string{
		"CREATE SCHEMA pub_a", "CREATE SCHEMA pub_b",
		"CREATE TABLE pub_a.t1 (id int PRIMARY KEY)", "CREATE TABLE pub_a.t2 (id int PRIMARY KEY)",
		"CREATE TABLE pub_b.t1 (id int PRIMARY KEY)",
	} {
		dbExecute(t, dsn, statement)
	}

	config := func(schemas, tables string) string {
		return fmt.Sprintf(`
resource "postgresql_publication" "by_schema" {
  name     = "tf_tests_pub_schemas"
  database = %q
  schemas  = %s
  tables   = %s
}
`, dbName, schemas, tables)
	}
	const pub = "postgresql_publication.by_schema"

	resource.Test(t, resource.TestCase{
		PreCheck: func() {
			testAccPreCheck(t)
			testCheckCompatibleVersion(t, featurePublicationSchemas)
			testSuperuserPreCheck(t)
		},
		Providers:    testAccProviders,
		CheckDestroy: testAccCheckPostgresqlPublicationDestroy,
		Steps: []resource.TestStep{
			{
				Config: config(`["pub_a"]`, `["pub_b.t1"]`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(pub, "schemas.#", "1"),
					resource.TestCheckTypeSetElemAttr(pub, "schemas.*", "pub_a"),
					resource.TestCheckResourceAttr(pub, "tables.#", "1"),
					resource.TestCheckTypeSetElemAttr(pub, "tables.*", "pub_b.t1"),
				),
			},
			{ResourceName: pub, ImportState: true, ImportStateVerify: true, ImportStateVerifyIgnore: []string{"drop_cascade"}},
			{
				// pub_b.t1 goes from an explicit table to its schema.
				Config: config(`["pub_a", "pub_b"]`, `[]`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(pub, "schemas.#", "2"),
					resource.TestCheckResourceAttr(pub, "tables.#", "0"),
				),
			},
			{
				Config: config(`[]`, `["pub_a.t1"]`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(pub, "schemas.#", "0"),
					resource.TestCheckResourceAttr(pub, "tables.#", "1"),
					resource.TestCheckTypeSetElemAttr(pub, "tables.*", "pub_a.t1"),
				),
			},
		},
	})
}

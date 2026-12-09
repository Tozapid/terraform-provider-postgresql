package postgresql

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/resource"
)

// FOR ALL SEQUENCES and FOR ALL TABLES EXCEPT (PostgreSQL 19+): the excepted
// tables change in place, ALL SEQUENCES is kept when they do.
func TestAccPostgresqlPublication_AllSequencesExceptTables(t *testing.T) {
	skipIfNotAcc(t)

	dbSuffix, teardown := setupTestDatabase(t, true, true)
	defer teardown()
	dbName, _ := getTestDBNames(dbSuffix)

	dsn := testConnStr(t, dbName)
	for _, statement := range []string{
		"CREATE SCHEMA pub_x",
		"CREATE TABLE pub_x.t1 (id int PRIMARY KEY)", "CREATE TABLE pub_x.t2 (id int PRIMARY KEY)",
		"CREATE TABLE pub_x.t3 (id int PRIMARY KEY)", "CREATE SEQUENCE pub_x.s1",
	} {
		dbExecute(t, dsn, statement)
	}

	config := func(except string) string {
		return fmt.Sprintf(`
resource "postgresql_publication" "all" {
  name          = "tf_tests_pub_all"
  database      = %q
  all_tables    = true
  all_sequences = true
  except_tables = %s
}

resource "postgresql_publication" "sequences" {
  name          = "tf_tests_pub_sequences"
  database      = %q
  all_sequences = true
}
`, dbName, except, dbName)
	}
	const pub = "postgresql_publication.all"
	const seq = "postgresql_publication.sequences"

	resource.Test(t, resource.TestCase{
		PreCheck: func() {
			testAccPreCheck(t)
			testCheckCompatibleVersion(t, featurePubAllSequences)
			testCheckCompatibleVersion(t, featurePubExceptTables)
			testSuperuserPreCheck(t)
		},
		Providers:    testAccProviders,
		CheckDestroy: testAccCheckPostgresqlPublicationDestroy,
		Steps: []resource.TestStep{
			{
				Config: config(`["pub_x.t1"]`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(pub, "all_tables", "true"),
					resource.TestCheckResourceAttr(pub, "all_sequences", "true"),
					resource.TestCheckResourceAttr(pub, "except_tables.#", "1"),
					resource.TestCheckTypeSetElemAttr(pub, "except_tables.*", "pub_x.t1"),
					resource.TestCheckResourceAttr(pub, "tables.#", "2"),
					resource.TestCheckTypeSetElemAttr(pub, "tables.*", "pub_x.t2"),
					resource.TestCheckTypeSetElemAttr(pub, "tables.*", "pub_x.t3"),
					resource.TestCheckResourceAttr(seq, "all_tables", "false"),
					resource.TestCheckResourceAttr(seq, "all_sequences", "true"),
					resource.TestCheckResourceAttr(seq, "tables.#", "0"),
				),
			},
			{ResourceName: pub, ImportState: true, ImportStateVerify: true, ImportStateVerifyIgnore: []string{"drop_cascade"}},
			{ResourceName: seq, ImportState: true, ImportStateVerify: true, ImportStateVerifyIgnore: []string{"drop_cascade"}},
			{
				Config: config(`["pub_x.t2", "pub_x.t3"]`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(pub, "all_sequences", "true"),
					resource.TestCheckResourceAttr(pub, "except_tables.#", "2"),
					resource.TestCheckTypeSetElemAttr(pub, "except_tables.*", "pub_x.t2"),
					resource.TestCheckTypeSetElemAttr(pub, "except_tables.*", "pub_x.t3"),
				),
			},
			{
				Config: config(`[]`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(pub, "all_sequences", "true"),
					resource.TestCheckResourceAttr(pub, "except_tables.#", "0"),
					resource.TestCheckResourceAttr(pub, "tables.#", "3"),
				),
			},
		},
	})
}

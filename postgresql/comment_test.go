package postgresql

import (
	"database/sql"
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/resource"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
)

// commentTarget describes how a comment test reaches one kind of object.
type commentTarget struct {
	// resource is the Terraform address of the object.
	resource string
	// config renders the configuration; comment is an HCL expression
	// (`"text"`, `""`) or empty to leave the attribute out.
	config func(comment string) string
	// database is where the object lives ("postgres" for shared objects).
	database string
	// query returns the comment of the object (obj_description or
	// shobj_description); sqlTarget is the object in COMMENT ON.
	query     string
	sqlTarget string
	// importIgnore lists attributes import cannot restore.
	importIgnore []string
}

// commentSteps checks the lifecycle of the comment of one object:
//  1. created with a comment;
//  2. imported with it;
//  3. comment changed;
//  4. attribute removed from the configuration: the comment is left as it is;
//  5. comment changed outside of Terraform while unmanaged: empty plan;
//  6. comment = "": the comment is removed.
func commentSteps(t *testing.T, target commentTarget) []resource.TestStep {
	return []resource.TestStep{
		{
			Config: target.config(`"first comment"`),
			Check: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttr(target.resource, commentAttr, "first comment"),
				testAccCheckComment(t, target, "first comment"),
			),
		},
		{
			ResourceName:            target.resource,
			ImportState:             true,
			ImportStateVerify:       true,
			ImportStateVerifyIgnore: target.importIgnore,
		},
		{
			Config: target.config(`"second comment, with 'quotes'"`),
			Check: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttr(target.resource, commentAttr, "second comment, with 'quotes'"),
				testAccCheckComment(t, target, "second comment, with 'quotes'"),
			),
		},
		{
			Config: target.config(""),
			Check:  testAccCheckComment(t, target, "second comment, with 'quotes'"),
		},
		{
			PreConfig: func() {
				dbExecute(t, testConnStr(t, target.database),
					fmt.Sprintf("COMMENT ON %s IS 'set outside of Terraform'", target.sqlTarget))
			},
			Config:   target.config(""),
			PlanOnly: true,
		},
		{
			Config: target.config(`""`),
			Check: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttr(target.resource, commentAttr, ""),
				testAccCheckComment(t, target, ""),
			),
		},
	}
}

// testAccCheckComment compares the comment in PostgreSQL with expected
// ("" for no comment).
func testAccCheckComment(t *testing.T, target commentTarget, expected string) resource.TestCheckFunc {
	return func(*terraform.State) error {
		db, err := sql.Open("postgres", testConnStr(t, target.database))
		if err != nil {
			return fmt.Errorf("could not connect to %s: %w", target.database, err)
		}
		defer closeDB(t, db)

		var comment sql.NullString
		if err := db.QueryRow(target.query).Scan(&comment); err != nil {
			return fmt.Errorf("could not read the comment of %s: %w", target.sqlTarget, err)
		}
		if comment.String != expected {
			return fmt.Errorf("comment of %s is %q, expected %q", target.sqlTarget, comment.String, expected)
		}
		return nil
	}
}

func commentAttribute(comment string) string {
	if comment == "" {
		return ""
	}
	return "comment = " + comment
}

func TestAccPostgresqlComment_Role(t *testing.T) {
	target := commentTarget{
		resource: "postgresql_role.commented",
		config: func(comment string) string {
			return fmt.Sprintf(`
resource "postgresql_role" "commented" {
  name = "tf_tests_comment_role"
  %s
}
`, commentAttribute(comment))
		},
		database:     "postgres",
		query:        "SELECT shobj_description(oid, 'pg_authid') FROM pg_roles WHERE rolname = 'tf_tests_comment_role'",
		sqlTarget:    "ROLE tf_tests_comment_role",
		importIgnore: []string{"password"},
	}

	resource.Test(t, resource.TestCase{
		PreCheck:     func() { testAccPreCheck(t) },
		Providers:    testAccProviders,
		CheckDestroy: testAccCheckPostgresqlRoleDestroy,
		Steps:        commentSteps(t, target),
	})
}

func TestAccPostgresqlComment_Database(t *testing.T) {
	target := commentTarget{
		resource: "postgresql_database.commented",
		config: func(comment string) string {
			return fmt.Sprintf(`
resource "postgresql_database" "commented" {
  name = "tf_tests_comment_db"
  %s
}
`, commentAttribute(comment))
		},
		database:     "postgres",
		query:        "SELECT shobj_description(oid, 'pg_database') FROM pg_database WHERE datname = 'tf_tests_comment_db'",
		sqlTarget:    "DATABASE tf_tests_comment_db",
		importIgnore: []string{"alter_object_ownership", "template"},
	}

	resource.Test(t, resource.TestCase{
		PreCheck:     func() { testAccPreCheck(t) },
		Providers:    testAccProviders,
		CheckDestroy: testAccCheckPostgresqlDatabaseDestroy,
		Steps:        commentSteps(t, target),
	})
}

// testConnStr is the connection string of the test server to database.
func testConnStr(t *testing.T, database string) string {
	config := getTestConfig(t)
	return config.connStr(database)
}

func TestAccPostgresqlComment_Schema(t *testing.T) {
	skipIfNotAcc(t)
	dbSuffix, teardown := setupTestDatabase(t, true, true)
	defer teardown()
	dbName, _ := getTestDBNames(dbSuffix)

	target := commentTarget{
		resource: "postgresql_schema.commented",
		config: func(comment string) string {
			return fmt.Sprintf(`
resource "postgresql_schema" "commented" {
  name     = "tf_tests_comment_schema"
  database = %q
  %s
}
`, dbName, commentAttribute(comment))
		},
		database:     dbName,
		query:        "SELECT obj_description(oid, 'pg_namespace') FROM pg_namespace WHERE nspname = 'tf_tests_comment_schema'",
		sqlTarget:    "SCHEMA tf_tests_comment_schema",
		importIgnore: []string{"drop_cascade", "if_not_exists", "policy"},
	}

	resource.Test(t, resource.TestCase{
		PreCheck:     func() { testAccPreCheck(t) },
		Providers:    testAccProviders,
		CheckDestroy: testAccCheckPostgresqlSchemaDestroy,
		Steps:        commentSteps(t, target),
	})
}

func TestAccPostgresqlComment_Extension(t *testing.T) {
	skipIfNotAcc(t)
	dbSuffix, teardown := setupTestDatabase(t, true, true)
	defer teardown()
	dbName, _ := getTestDBNames(dbSuffix)

	target := commentTarget{
		resource: "postgresql_extension.commented",
		config: func(comment string) string {
			return fmt.Sprintf(`
resource "postgresql_extension" "commented" {
  name     = "pg_trgm"
  database = %q
  %s
}
`, dbName, commentAttribute(comment))
		},
		database:     dbName,
		query:        "SELECT obj_description(oid, 'pg_extension') FROM pg_extension WHERE extname = 'pg_trgm'",
		sqlTarget:    "EXTENSION pg_trgm",
		importIgnore: []string{"create_cascade", "drop_cascade"},
	}

	resource.Test(t, resource.TestCase{
		PreCheck: func() {
			testAccPreCheck(t)
			testCheckCompatibleVersion(t, featureExtension)
			testSuperuserPreCheck(t)
		},
		Providers:    testAccProviders,
		CheckDestroy: testAccCheckPostgresqlExtensionDestroy,
		Steps:        commentSteps(t, target),
	})
}

func TestAccPostgresqlComment_Function(t *testing.T) {
	skipIfNotAcc(t)
	dbSuffix, teardown := setupTestDatabase(t, true, true)
	defer teardown()
	dbName, _ := getTestDBNames(dbSuffix)

	target := commentTarget{
		resource: "postgresql_function.commented",
		config: func(comment string) string {
			return fmt.Sprintf(`
resource "postgresql_function" "commented" {
  name     = "tf_tests_comment_fn"
  database = %q
  arg {
    name = "x"
    type = "integer"
  }
  returns  = "integer"
  language = "sql"
  body     = "SELECT x;"
  %s
}
`, dbName, commentAttribute(comment))
		},
		database:     dbName,
		query:        "SELECT obj_description('public.tf_tests_comment_fn(integer)'::regprocedure, 'pg_proc')",
		sqlTarget:    "FUNCTION public.tf_tests_comment_fn(integer)",
		importIgnore: []string{"drop_cascade"},
	}

	resource.Test(t, resource.TestCase{
		PreCheck: func() {
			testAccPreCheck(t)
			testCheckCompatibleVersion(t, featureFunction)
		},
		Providers:    testAccProviders,
		CheckDestroy: testAccCheckPostgresqlFunctionDestroy,
		Steps:        commentSteps(t, target),
	})
}

func TestAccPostgresqlComment_Server(t *testing.T) {
	target := commentTarget{
		resource: "postgresql_server.commented",
		config: func(comment string) string {
			return fmt.Sprintf(`
resource "postgresql_extension" "postgres_fdw" {
  name = "postgres_fdw"
}

resource "postgresql_server" "commented" {
  server_name = "tf_tests_comment_server"
  fdw_name    = "postgres_fdw"
  %s

  depends_on = [postgresql_extension.postgres_fdw]
}
`, commentAttribute(comment))
		},
		database:     "postgres",
		query:        "SELECT obj_description(oid, 'pg_foreign_server') FROM pg_foreign_server WHERE srvname = 'tf_tests_comment_server'",
		sqlTarget:    "SERVER tf_tests_comment_server",
		importIgnore: []string{"drop_cascade"},
	}

	resource.Test(t, resource.TestCase{
		PreCheck: func() {
			testAccPreCheck(t)
			testCheckCompatibleVersion(t, featureServer)
			testSuperuserPreCheck(t)
		},
		Providers:    testAccProviders,
		CheckDestroy: testAccCheckPostgresqlServerDestroy,
		Steps:        commentSteps(t, target),
	})
}

func TestAccPostgresqlComment_Publication(t *testing.T) {
	skipIfNotAcc(t)
	dbSuffix, teardown := setupTestDatabase(t, true, true)
	defer teardown()
	dbName, _ := getTestDBNames(dbSuffix)

	target := commentTarget{
		resource: "postgresql_publication.commented",
		config: func(comment string) string {
			return fmt.Sprintf(`
resource "postgresql_publication" "commented" {
  name       = "tf_tests_comment_pub"
  database   = %q
  all_tables = true
  %s
}
`, dbName, commentAttribute(comment))
		},
		database:     dbName,
		query:        "SELECT obj_description(oid, 'pg_publication') FROM pg_publication WHERE pubname = 'tf_tests_comment_pub'",
		sqlTarget:    "PUBLICATION tf_tests_comment_pub",
		importIgnore: []string{"drop_cascade"},
	}

	resource.Test(t, resource.TestCase{
		PreCheck: func() {
			testAccPreCheck(t)
			testCheckCompatibleVersion(t, featurePublication)
			testSuperuserPreCheck(t)
		},
		Providers:    testAccProviders,
		CheckDestroy: testAccCheckPostgresqlPublicationDestroy,
		Steps:        commentSteps(t, target),
	})
}

func TestAccPostgresqlComment_Subscription(t *testing.T) {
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

	target := commentTarget{
		resource: "postgresql_subscription.commented",
		config: func(comment string) string {
			return fmt.Sprintf(`
resource "postgresql_publication" "pub" {
  name     = "tf_tests_comment_sub_pub"
  database = %q
  tables   = ["test_schema.test_table_1"]
}

resource "postgresql_replication_slot" "slot" {
  name     = "tf_tests_comment_sub"
  database = %q
  plugin   = "pgoutput"
}

resource "postgresql_subscription" "commented" {
  name         = postgresql_replication_slot.slot.name
  database     = %q
  conninfo     = %q
  publications = [postgresql_publication.pub.name]
  create_slot  = false
  %s
}
`, dbNamePub, dbNamePub, dbNameSub, conninfo, commentAttribute(comment))
		},
		database: dbNameSub,
		query: "SELECT obj_description(oid, 'pg_subscription') FROM pg_subscription " +
			"WHERE subname = 'tf_tests_comment_sub'",
		sqlTarget:    "SUBSCRIPTION tf_tests_comment_sub",
		importIgnore: []string{"create_slot"},
	}

	resource.Test(t, resource.TestCase{
		PreCheck: func() {
			testAccPreCheck(t)
			testCheckCompatibleVersion(t, featurePublication)
			testSuperuserPreCheck(t)
		},
		Providers:    testAccProviders,
		CheckDestroy: testAccCheckPostgresqlSubscriptionDestroy,
		Steps:        commentSteps(t, target),
	})
	// Like the other subscription tests: let the replication slot be released.
	coolDown()
}

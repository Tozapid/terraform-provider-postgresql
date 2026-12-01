package postgresql

import (
	"context"
	"database/sql"
	"testing"
)

// terminateBConnections terminates the client connections the user may: with
// superuser all of them; without, the ones of roles it has not the
// privileges of are left instead of failing the whole drop (the same for the
// background processes, e.g. an autovacuum worker in the database).
func TestAccPostgresqlDatabase_TerminateConnections(t *testing.T) {
	skipIfNotAcc(t)
	testAccPreCheck(t)

	dbSuffix, teardown := setupTestDatabase(t, true, false)
	defer teardown()
	dbName, _ := getTestDBNames(dbSuffix)

	const role = "tf_tests_terminate_other"
	admin := testConnStr(t, "postgres")
	dbExecute(t, admin, "CREATE ROLE "+role+" LOGIN PASSWORD 'tf_tests'")
	defer dbExecute(t, admin, "DROP ROLE "+role)

	// A connection of another role, which the admin did not get the
	// privileges of by creating it.
	config := getTestConfig(t)
	config.Username, config.Password, config.Role = role, "tf_tests", ""
	other, err := sql.Open("postgres", config.connStr(dbName))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	conn, err := other.Conn(ctx)
	if err != nil {
		t.Fatalf("could not connect as %s: %v", role, err)
	}
	defer func() {
		_ = conn.Close()
		_ = other.Close()
	}()

	client := testAccProvider.Meta().(*Client)
	db, err := client.Connect()
	if err != nil {
		t.Fatal(err)
	}
	if err := terminateBConnections(db, dbName); err != nil {
		t.Fatalf("terminateBConnections: %v", err)
	}

	pingErr := conn.PingContext(ctx)
	if client.config.Superuser && pingErr == nil {
		t.Errorf("the connection of %s was not terminated by a superuser", role)
	}
	if !client.config.Superuser && pingErr != nil {
		t.Errorf("the connection of %s was terminated without its privileges: %v", role, pingErr)
	}
}

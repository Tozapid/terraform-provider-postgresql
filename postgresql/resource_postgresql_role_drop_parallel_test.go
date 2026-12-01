package postgresql

import (
	"fmt"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/resource"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
)

// Roles with privileges on the same object, dropped at once: DROP OWNED of each
// revokes them, updating the same ACL, which failed with "tuple concurrently
// updated" until role deletion took the privileges lock.
func TestAccPostgresqlRole_DropInParallel(t *testing.T) {
	skipIfNotAcc(t)

	dbSuffix, teardown := setupTestDatabase(t, true, true)
	defer teardown()
	dbName, _ := getTestDBNames(dbSuffix)

	const count = 8
	var roles []string
	var config strings.Builder
	for i := range count {
		role := fmt.Sprintf("tf_tests_parallel_drop_%d", i)
		roles = append(roles, role)
		fmt.Fprintf(&config, "resource \"postgresql_role\" \"r%d\" {\n  name = %q\n}\n", i, role)
	}

	resource.Test(t, resource.TestCase{
		PreCheck:     func() { testAccPreCheck(t) },
		Providers:    testAccProviders,
		CheckDestroy: testAccCheckPostgresqlRoleDestroy,
		Steps: []resource.TestStep{
			{
				Config: config.String(),
				// Privileges outside of Terraform, on a schema it does not
				// manage either.
				Check: func(*terraform.State) error {
					dbExecute(t, testConnStr(t, dbName), fmt.Sprintf(
						"GRANT USAGE, CREATE ON SCHEMA test_schema TO %s", strings.Join(roles, ", ")))
					return nil
				},
			},
			{
				// Every role dropped in the same apply.
				Config: "# no role",
			},
		},
	})
}

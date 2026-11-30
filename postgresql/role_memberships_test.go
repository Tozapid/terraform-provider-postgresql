package postgresql

import (
	"database/sql"
	"fmt"
	"sort"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/resource"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
)

// A postgresql_role without `roles` leaves its memberships alone, so that
// postgresql_grant_role can manage them without `ignore_changes = [roles]`
// (cyrilgdn/terraform-provider-postgresql#285); `roles = []` revokes them all.
func TestAccPostgresqlRole_MembershipsNotManaged(t *testing.T) {
	config := func(memberOpts, managedRoles string) string {
		return fmt.Sprintf(`
resource "postgresql_role" "group_a" {
  name = "tf_tests_membership_group_a"
}

resource "postgresql_role" "group_b" {
  name = "tf_tests_membership_group_b"
}

# Memberships managed by postgresql_grant_role only.
resource "postgresql_role" "member" {
  name = "tf_tests_membership_member"
  %s
}

resource "postgresql_grant_role" "member_a" {
  role       = postgresql_role.member.name
  grant_role = postgresql_role.group_a.name
}

# Memberships managed by the role itself.
resource "postgresql_role" "managed" {
  name  = "tf_tests_membership_managed"
  roles = %s
}
`, memberOpts, managedRoles)
	}

	resource.Test(t, resource.TestCase{
		PreCheck:     func() { testAccPreCheck(t) },
		Providers:    testAccProviders,
		CheckDestroy: testAccCheckPostgresqlRoleDestroy,
		Steps: []resource.TestStep{
			{
				// The plan after the apply must be empty: before, the role
				// planned to revoke the membership of postgresql_grant_role.
				Config: config("", "[postgresql_role.group_a.name, postgresql_role.group_b.name]"),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckRoleMemberships("tf_tests_membership_member", "tf_tests_membership_group_a"),
					testAccCheckRoleMemberships("tf_tests_membership_managed",
						"tf_tests_membership_group_a", "tf_tests_membership_group_b"),
				),
			},
			{
				// Another change of the role keeps the membership.
				Config: config("connection_limit = 5", "[postgresql_role.group_b.name]"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("postgresql_role.member", "connection_limit", "5"),
					testAccCheckRoleMemberships("tf_tests_membership_member", "tf_tests_membership_group_a"),
					testAccCheckRoleMemberships("tf_tests_membership_managed", "tf_tests_membership_group_b"),
				),
			},
			{
				// An explicit empty list revokes every membership.
				Config: config("connection_limit = 5", "[]"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("postgresql_role.managed", "roles.#", "0"),
					testAccCheckRoleMemberships("tf_tests_membership_managed"),
					testAccCheckRoleMemberships("tf_tests_membership_member", "tf_tests_membership_group_a"),
				),
			},
		},
	})
}

// testAccCheckRoleMemberships compares the roles granted to role with expected.
func testAccCheckRoleMemberships(role string, expected ...string) resource.TestCheckFunc {
	return func(*terraform.State) error {
		client := testAccProvider.Meta().(*Client)
		db, err := client.Connect()
		if err != nil {
			return err
		}

		rows, err := db.Query(
			`SELECT pg_get_userbyid(roleid) FROM pg_auth_members
			 WHERE member = (SELECT oid FROM pg_roles WHERE rolname = $1)`, role)
		if err != nil {
			return fmt.Errorf("could not read the memberships of %s: %w", role, err)
		}
		defer func() { _ = rows.Close() }()

		var actual []string
		for rows.Next() {
			var granted sql.NullString
			if err := rows.Scan(&granted); err != nil {
				return err
			}
			// The connected (non superuser) admin may have been granted
			// temporarily; only the roles of the test count.
			if strings.HasPrefix(granted.String, "tf_tests_") {
				actual = append(actual, granted.String)
			}
		}
		if err := rows.Err(); err != nil {
			return err
		}

		sort.Strings(actual)
		sort.Strings(expected)
		if strings.Join(actual, ",") != strings.Join(expected, ",") {
			return fmt.Errorf("role %s is a member of %v, expected %v", role, actual, expected)
		}
		return nil
	}
}

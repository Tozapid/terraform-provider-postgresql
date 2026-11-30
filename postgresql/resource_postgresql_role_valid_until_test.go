package postgresql

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/resource"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
)

// valid_until in another format than PostgreSQL's output (timestamptz::text)
// used to show a diff on every plan.
func TestAccPostgresqlRole_ValidUntilFormats(t *testing.T) {
	config := func(rfc3339, date string) string {
		return fmt.Sprintf(`
resource "postgresql_role" "rfc3339" {
  name        = "tf_tests_valid_until_rfc3339"
  login       = true
  valid_until = %q
}

resource "postgresql_role" "date" {
  name        = "tf_tests_valid_until_date"
  login       = true
  valid_until = %q
}
`, rfc3339, date)
	}

	resource.Test(t, resource.TestCase{
		PreCheck:     func() { testAccPreCheck(t) },
		Providers:    testAccProviders,
		CheckDestroy: testAccCheckPostgresqlRoleDestroy,
		Steps: []resource.TestStep{
			{
				// The framework fails on a non-empty plan after the apply.
				Config: config("2099-01-31T10:00:00Z", "2099-02-01"),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckRoleValidUntil("tf_tests_valid_until_rfc3339", "2099-01-31T10:00:00Z"),
					testAccCheckRoleValidUntil("tf_tests_valid_until_date", "2099-02-01T00:00:00Z"),
				),
			},
			{
				// Another offset for the same instant: nothing to change.
				Config:   config("2099-01-31T13:00:00+03:00", "2099-02-01"),
				PlanOnly: true,
			},
			{
				// Another instant: updated.
				Config: config("2099-01-31T11:00:00Z", "2099-02-01"),
				Check:  testAccCheckRoleValidUntil("tf_tests_valid_until_rfc3339", "2099-01-31T11:00:00Z"),
			},
		},
	})
}

// testAccCheckRoleValidUntil compares rolvaliduntil with an RFC 3339 instant.
func testAccCheckRoleValidUntil(role, expected string) resource.TestCheckFunc {
	return func(*terraform.State) error {
		client := testAccProvider.Meta().(*Client)
		db, err := client.Connect()
		if err != nil {
			return err
		}
		var ok bool
		if err := db.QueryRow(
			"SELECT rolvaliduntil = $2::timestamptz FROM pg_roles WHERE rolname = $1", role, expected,
		).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("valid_until of %s is not %s", role, expected)
		}
		return nil
	}
}

func TestSuppressSameValidUntil(t *testing.T) {
	cases := []struct {
		old, new string
		same     bool
	}{
		{"infinity", "Infinity", true},
		{"2099-01-31 10:00:00+00", "2099-01-31T10:00:00Z", true},
		{"2099-01-31 13:00:00+03", "2099-01-31T10:00:00Z", true},
		{"2099-01-31 10:00:00.5+00", "2099-01-31T10:00:00.5Z", true},
		{"2099-01-31 10:00:00+05:30", "2099-01-31T04:30:00Z", true},
		{"2099-01-31 10:00:00+00", "2099-01-31T11:00:00Z", false},
		{"infinity", "2099-01-31T10:00:00Z", false},
		// No offset: PostgreSQL's session time zone decides, not this.
		{"2099-02-01 00:00:00+00", "2099-02-01", false},
	}
	for _, c := range cases {
		if got := suppressSameValidUntil("valid_until", c.old, c.new, nil); got != c.same {
			t.Errorf("suppressSameValidUntil(%q, %q) = %v, want %v", c.old, c.new, got, c.same)
		}
	}
}

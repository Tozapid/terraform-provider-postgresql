package postgresql

import (
	"database/sql"
	"errors"
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/resource"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
)

const testPhysicalSlotResource = "postgresql_physical_replication_slot.myslot"

func testAccPostgresqlPhysicalReplicationSlotConfig(name string) string {
	return fmt.Sprintf(`
resource "postgresql_physical_replication_slot" "myslot" {
  name = %q
}
`, name)
}

func TestAccPostgresqlPhysicalReplicationSlot_Basic(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck: func() {
			testAccPreCheck(t)
			// Creating a replication slot needs REPLICATION, which the
			// RDS-like role does not have.
			testSuperuserPreCheck(t)
		},
		Providers:    testAccProviders,
		CheckDestroy: testAccCheckPostgresqlPhysicalReplicationSlotDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccPostgresqlPhysicalReplicationSlotConfig("tf_tests_physical_slot"),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckPostgresqlPhysicalReplicationSlotExists("tf_tests_physical_slot"),
					resource.TestCheckResourceAttr(testPhysicalSlotResource, "id", "tf_tests_physical_slot"),
					resource.TestCheckResourceAttr(testPhysicalSlotResource, "name", "tf_tests_physical_slot"),
				),
			},
			{
				ResourceName:      testPhysicalSlotResource,
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				// name is ForceNew: the old slot is dropped, a new one created.
				Config: testAccPostgresqlPhysicalReplicationSlotConfig("tf_tests_physical_slot_renamed"),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckPostgresqlPhysicalReplicationSlotExists("tf_tests_physical_slot_renamed"),
					testAccCheckPostgresqlPhysicalReplicationSlotAbsent("tf_tests_physical_slot"),
					resource.TestCheckResourceAttr(testPhysicalSlotResource, "id", "tf_tests_physical_slot_renamed"),
				),
			},
		},
	})
}

// A slot dropped outside of Terraform is planned to be created again.
func TestAccPostgresqlPhysicalReplicationSlot_DroppedOutside(t *testing.T) {
	const name = "tf_tests_physical_slot_dropped"

	resource.Test(t, resource.TestCase{
		PreCheck: func() {
			testAccPreCheck(t)
			testSuperuserPreCheck(t)
		},
		Providers:    testAccProviders,
		CheckDestroy: testAccCheckPostgresqlPhysicalReplicationSlotDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccPostgresqlPhysicalReplicationSlotConfig(name),
				Check:  testAccCheckPostgresqlPhysicalReplicationSlotExists(name),
			},
			{
				PreConfig: func() {
					config := getTestConfig(t)
					dbExecute(t, config.connStr("postgres"), "SELECT pg_drop_replication_slot($1)", name)
				},
				Config:             testAccPostgresqlPhysicalReplicationSlotConfig(name),
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
		},
	})
}

func physicalReplicationSlotExists(name string) (bool, error) {
	client := testAccProvider.Meta().(*Client)
	db, err := client.Connect()
	if err != nil {
		return false, err
	}

	var unused int
	err = db.QueryRow(
		"SELECT 1 FROM pg_catalog.pg_replication_slots WHERE slot_name = $1 AND slot_type = 'physical'",
		name,
	).Scan(&unused)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return false, nil
	case err != nil:
		return false, fmt.Errorf("could not check replication slot %s: %w", name, err)
	}
	return true, nil
}

func testAccCheckPostgresqlPhysicalReplicationSlotExists(name string) resource.TestCheckFunc {
	return func(*terraform.State) error {
		exists, err := physicalReplicationSlotExists(name)
		if err != nil {
			return err
		}
		if !exists {
			return fmt.Errorf("physical replication slot %s not found", name)
		}
		return nil
	}
}

func testAccCheckPostgresqlPhysicalReplicationSlotAbsent(name string) resource.TestCheckFunc {
	return func(*terraform.State) error {
		exists, err := physicalReplicationSlotExists(name)
		if err != nil {
			return err
		}
		if exists {
			return fmt.Errorf("physical replication slot %s still exists", name)
		}
		return nil
	}
}

func testAccCheckPostgresqlPhysicalReplicationSlotDestroy(s *terraform.State) error {
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "postgresql_physical_replication_slot" {
			continue
		}
		exists, err := physicalReplicationSlotExists(rs.Primary.ID)
		if err != nil {
			return err
		}
		if exists {
			return fmt.Errorf("physical replication slot %s still exists after destroy", rs.Primary.ID)
		}
	}
	return nil
}

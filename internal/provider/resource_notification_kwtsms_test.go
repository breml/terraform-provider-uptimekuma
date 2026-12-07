package provider

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"

	kuma "github.com/breml/go-uptime-kuma-client"
	"github.com/breml/go-uptime-kuma-client/notification"
)

const kwtSMSResourceAddr = "uptimekuma_notification_kwtsms.test"

// TestAccNotificationKwtSMSResource goes from the minimal configuration to a fully populated one
// and back, so sender_id and test_mode must round-trip as null once they are unset again.
func TestAccNotificationKwtSMSResource(t *testing.T) {
	name := acctest.RandomWithPrefix("NotificationKwtSMS")
	nameUpdated := acctest.RandomWithPrefix("NotificationKwtSMSUpdated")

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			// Minimal configuration.
			{
				Config: testAccNotificationKwtSMSResourceConfig(name, "kwtsms-password", "96598765432", ""),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(kwtSMSResourceAddr, tfjsonpath.New("id"), knownvalue.NotNull()),
					statecheck.ExpectKnownValue(kwtSMSResourceAddr, tfjsonpath.New("name"), knownvalue.StringExact(name)),
					statecheck.ExpectKnownValue(
						kwtSMSResourceAddr,
						tfjsonpath.New("username"),
						knownvalue.StringExact("kwtsms-user"),
					),
					statecheck.ExpectKnownValue(
						kwtSMSResourceAddr,
						tfjsonpath.New("password"),
						knownvalue.StringExact("kwtsms-password"),
					),
					statecheck.ExpectKnownValue(
						kwtSMSResourceAddr,
						tfjsonpath.New("to_number"),
						knownvalue.StringExact("96598765432"),
					),
					statecheck.ExpectKnownValue(kwtSMSResourceAddr, tfjsonpath.New("sender_id"), knownvalue.Null()),
					statecheck.ExpectKnownValue(kwtSMSResourceAddr, tfjsonpath.New("test_mode"), knownvalue.Null()),
				},
			},
			{
				ResourceName:      kwtSMSResourceAddr,
				ImportState:       true,
				ImportStateVerify: true,
			},
			// Fully populated, with the password rotated.
			{
				Config: testAccNotificationKwtSMSResourceConfig(
					nameUpdated,
					"kwtsms-password-updated",
					"96598765432,96512345678",
					"sender_id = \"KUMA-ALERT\"\n  test_mode = true",
				),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(
						kwtSMSResourceAddr,
						tfjsonpath.New("name"),
						knownvalue.StringExact(nameUpdated),
					),
					statecheck.ExpectKnownValue(
						kwtSMSResourceAddr,
						tfjsonpath.New("password"),
						knownvalue.StringExact("kwtsms-password-updated"),
					),
					statecheck.ExpectKnownValue(
						kwtSMSResourceAddr,
						tfjsonpath.New("to_number"),
						knownvalue.StringExact("96598765432,96512345678"),
					),
					statecheck.ExpectKnownValue(
						kwtSMSResourceAddr,
						tfjsonpath.New("sender_id"),
						knownvalue.StringExact("KUMA-ALERT"),
					),
					statecheck.ExpectKnownValue(kwtSMSResourceAddr, tfjsonpath.New("test_mode"), knownvalue.Bool(true)),
				},
			},
			{
				ResourceName:      kwtSMSResourceAddr,
				ImportState:       true,
				ImportStateVerify: true,
			},
			// Test mode explicitly off.
			{
				Config: testAccNotificationKwtSMSResourceConfig(
					nameUpdated,
					"kwtsms-password-updated",
					"96598765432",
					"test_mode = false",
				),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(kwtSMSResourceAddr, tfjsonpath.New("sender_id"), knownvalue.Null()),
					statecheck.ExpectKnownValue(kwtSMSResourceAddr, tfjsonpath.New("test_mode"), knownvalue.Bool(false)),
				},
			},
			{
				ResourceName:      kwtSMSResourceAddr,
				ImportState:       true,
				ImportStateVerify: true,
			},
			// Back to the minimal configuration.
			{
				Config: testAccNotificationKwtSMSResourceConfig(nameUpdated, "kwtsms-password-updated", "96598765432", ""),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(kwtSMSResourceAddr, tfjsonpath.New("sender_id"), knownvalue.Null()),
					statecheck.ExpectKnownValue(kwtSMSResourceAddr, tfjsonpath.New("test_mode"), knownvalue.Null()),
				},
			},
		},
	})
}

// TestAccNotificationKwtSMSResourceSenderIDLength covers the length validator of sender_id.
func TestAccNotificationKwtSMSResourceSenderIDLength(t *testing.T) {
	name := acctest.RandomWithPrefix("NotificationKwtSMSSenderIDLength")

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      testAccNotificationKwtSMSResourceConfig(name, "kwtsms-password", "96598765432", `sender_id = ""`),
				ExpectError: regexp.MustCompile(`Attribute sender_id string length must be between 1 and 11`),
			},
			{
				Config: testAccNotificationKwtSMSResourceConfig(
					name, "kwtsms-password", "96598765432", `sender_id = "TWELVE-CHARS"`,
				),
				ExpectError: regexp.MustCompile(`Attribute sender_id string length must be between 1 and 11`),
			},
		},
	})
}

// TestAccNotificationKwtSMSResourceEmptySenderID covers a sender ID stored as "" outside of
// Terraform: it must read back as null, so a configuration without one plans no change.
func TestAccNotificationKwtSMSResourceEmptySenderID(t *testing.T) {
	name := acctest.RandomWithPrefix("NotificationKwtSMSEmptySenderID")
	kumaClient := testAccOutOfBandClient(t)
	config := testAccNotificationKwtSMSResourceConfig(name, "kwtsms-password", "96598765432", "")

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check:  testAccStoreKwtSMSEmptySenderID(t, kumaClient),
			},
			{
				Config: config,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(kwtSMSResourceAddr, tfjsonpath.New("sender_id"), knownvalue.Null()),
				},
			},
		},
	})
}

// testAccStoreKwtSMSEmptySenderID stores an empty sender ID through the out-of-band client.
func testAccStoreKwtSMSEmptySenderID(t *testing.T, kumaClient *kuma.Client) resource.TestCheckFunc {
	t.Helper()

	return func(s *terraform.State) error {
		id, err := testAccStateID(s, kwtSMSResourceAddr)
		if err != nil {
			return err
		}

		err = kumaClient.Resync(t.Context())
		if err != nil {
			return fmt.Errorf("resync out-of-band client: %w", err)
		}

		var kwtSMS notification.KwtSMS

		err = kumaClient.GetNotificationAs(t.Context(), id, &kwtSMS)
		if err != nil {
			return fmt.Errorf("get notification %d: %w", id, err)
		}

		kwtSMS.SenderID = new("")

		err = kumaClient.UpdateNotification(t.Context(), kwtSMS)
		if err != nil {
			return fmt.Errorf("update notification %d: %w", id, err)
		}

		return nil
	}
}

// testAccNotificationKwtSMSResourceConfig returns a configuration with the given password,
// recipients and extra attribute lines, which set sender_id and test_mode.
func testAccNotificationKwtSMSResourceConfig(name string, password string, toNumber string, extra string) string {
	return providerConfig() + fmt.Sprintf(`
resource "uptimekuma_notification_kwtsms" "test" {
  name      = %[1]q
  username  = "kwtsms-user"
  password  = %[2]q
  to_number = %[3]q
  %[4]s
}
`, name, password, toNumber, extra)
}

package provider

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

// TestAccNotificationTrigvResource covers the default shape, where channel stays unset and must
// therefore round-trip as null rather than as the empty string.
func TestAccNotificationTrigvResource(t *testing.T) {
	name := acctest.RandomWithPrefix("NotificationTrigv")
	nameUpdated := acctest.RandomWithPrefix("NotificationTrigvUpdated")

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccNotificationTrigvResourceConfig(name, "trigv-key-0000000000", false),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(
						"uptimekuma_notification_trigv.test",
						tfjsonpath.New("name"),
						knownvalue.StringExact(name),
					),
					statecheck.ExpectKnownValue(
						"uptimekuma_notification_trigv.test",
						tfjsonpath.New("is_default"),
						knownvalue.Bool(false),
					),
					statecheck.ExpectKnownValue(
						"uptimekuma_notification_trigv.test",
						tfjsonpath.New("id"),
						knownvalue.NotNull(),
					),
					statecheck.ExpectKnownValue(
						"uptimekuma_notification_trigv.test",
						tfjsonpath.New("api_key"),
						knownvalue.StringExact("trigv-key-0000000000"),
					),
					statecheck.ExpectKnownValue(
						"uptimekuma_notification_trigv.test",
						tfjsonpath.New("channel"),
						knownvalue.Null(),
					),
				},
			},
			{
				Config: testAccNotificationTrigvResourceConfig(nameUpdated, "trigv-key-1111111111", true),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(
						"uptimekuma_notification_trigv.test",
						tfjsonpath.New("name"),
						knownvalue.StringExact(nameUpdated),
					),
					statecheck.ExpectKnownValue(
						"uptimekuma_notification_trigv.test",
						tfjsonpath.New("is_default"),
						knownvalue.Bool(true),
					),
					statecheck.ExpectKnownValue(
						"uptimekuma_notification_trigv.test",
						tfjsonpath.New("api_key"),
						knownvalue.StringExact("trigv-key-1111111111"),
					),
					statecheck.ExpectKnownValue(
						"uptimekuma_notification_trigv.test",
						tfjsonpath.New("channel"),
						knownvalue.Null(),
					),
				},
			},
			{
				ResourceName:      "uptimekuma_notification_trigv.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

// TestAccNotificationTrigvResourceChannel covers setting and changing the channel, and clearing
// it again, which has to fall back to null so Uptime Kuma applies its "general" fallback.
func TestAccNotificationTrigvResourceChannel(t *testing.T) {
	name := acctest.RandomWithPrefix("NotificationTrigvChannel")

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccNotificationTrigvResourceChannelConfig(name, "alerts"),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(
						"uptimekuma_notification_trigv.channel",
						tfjsonpath.New("channel"),
						knownvalue.StringExact("alerts"),
					),
				},
			},
			{
				Config: testAccNotificationTrigvResourceChannelConfig(name, "on-call"),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(
						"uptimekuma_notification_trigv.channel",
						tfjsonpath.New("channel"),
						knownvalue.StringExact("on-call"),
					),
				},
			},
			{
				ResourceName:      "uptimekuma_notification_trigv.channel",
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				Config: testAccNotificationTrigvResourceNoChannelConfig(name),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(
						"uptimekuma_notification_trigv.channel",
						tfjsonpath.New("channel"),
						knownvalue.Null(),
					),
				},
			},
		},
	})
}

// TestAccNotificationTrigvResourceValidation covers the schema validation of the attributes.
func TestAccNotificationTrigvResourceValidation(t *testing.T) {
	name := acctest.RandomWithPrefix("NotificationTrigvInvalid")

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      testAccNotificationTrigvResourceConfig(name, "", false),
				ExpectError: regexp.MustCompile(`Attribute api_key string length must be at least 1`),
			},
			{
				Config:      testAccNotificationTrigvResourceChannelConfig(name, ""),
				ExpectError: regexp.MustCompile(`Attribute channel string length must be between 1 and 120`),
			},
			{
				Config:      testAccNotificationTrigvResourceChannelConfig(name, strings.Repeat("c", 121)),
				ExpectError: regexp.MustCompile(`Attribute channel string length must be between 1 and 120`),
			},
		},
	})
}

func testAccNotificationTrigvResourceConfig(name string, apiKey string, isDefault bool) string {
	return providerConfig() + fmt.Sprintf(`
resource "uptimekuma_notification_trigv" "test" {
  name       = %[1]q
  api_key    = %[2]q
  is_default = %[3]t
}
`, name, apiKey, isDefault)
}

func testAccNotificationTrigvResourceChannelConfig(name string, channel string) string {
	return providerConfig() + fmt.Sprintf(`
resource "uptimekuma_notification_trigv" "channel" {
  name    = %[1]q
  api_key = "trigv-key-0000000000"
  channel = %[2]q
}
`, name, channel)
}

func testAccNotificationTrigvResourceNoChannelConfig(name string) string {
	return providerConfig() + fmt.Sprintf(`
resource "uptimekuma_notification_trigv" "channel" {
  name    = %[1]q
  api_key = "trigv-key-0000000000"
}
`, name)
}

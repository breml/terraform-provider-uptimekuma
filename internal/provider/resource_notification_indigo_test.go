package provider

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

const indigoResourceAddr = "uptimekuma_notification_indigo.test"

func TestAccNotificationIndigoResource(t *testing.T) {
	name := acctest.RandomWithPrefix("NotificationIndigo")
	nameUpdated := acctest.RandomWithPrefix("NotificationIndigoUpdated")

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccNotificationIndigoResourceConfig(
					name,
					"https://reflector.example.com",
					"indigo-api-key",
					"",
				),
				ExpectError: regexp.MustCompile(`At least one of "variable_id" and "action_group_id"`),
			},
			// Variable only.
			{
				Config: testAccNotificationIndigoResourceConfig(
					name,
					"https://reflector.example.com",
					"indigo-api-key",
					"variable_id = 1234567",
				),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(indigoResourceAddr, tfjsonpath.New("name"), knownvalue.StringExact(name)),
					statecheck.ExpectKnownValue(
						indigoResourceAddr,
						tfjsonpath.New("url"),
						knownvalue.StringExact("https://reflector.example.com"),
					),
					statecheck.ExpectKnownValue(
						indigoResourceAddr,
						tfjsonpath.New("api_key"),
						knownvalue.StringExact("indigo-api-key"),
					),
					statecheck.ExpectKnownValue(
						indigoResourceAddr,
						tfjsonpath.New("variable_id"),
						knownvalue.Int64Exact(1234567),
					),
					statecheck.ExpectKnownValue(indigoResourceAddr, tfjsonpath.New("action_group_id"), knownvalue.Null()),
					statecheck.ExpectKnownValue(indigoResourceAddr, tfjsonpath.New("ignore_tls_error"), knownvalue.Null()),
				},
			},
			{
				ResourceName:      indigoResourceAddr,
				ImportState:       true,
				ImportStateVerify: true,
			},
			// Action group only, with the certificate check disabled.
			{
				Config: testAccNotificationIndigoResourceConfig(
					nameUpdated,
					"https://indigo.local:8176",
					"indigo-api-key",
					"action_group_id  = 7654321\n  ignore_tls_error = true",
				),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(
						indigoResourceAddr,
						tfjsonpath.New("name"),
						knownvalue.StringExact(nameUpdated),
					),
					statecheck.ExpectKnownValue(
						indigoResourceAddr,
						tfjsonpath.New("url"),
						knownvalue.StringExact("https://indigo.local:8176"),
					),
					statecheck.ExpectKnownValue(indigoResourceAddr, tfjsonpath.New("variable_id"), knownvalue.Null()),
					statecheck.ExpectKnownValue(
						indigoResourceAddr,
						tfjsonpath.New("action_group_id"),
						knownvalue.Int64Exact(7654321),
					),
					statecheck.ExpectKnownValue(indigoResourceAddr, tfjsonpath.New("ignore_tls_error"), knownvalue.Bool(true)),
				},
			},
			{
				ResourceName:      indigoResourceAddr,
				ImportState:       true,
				ImportStateVerify: true,
			},
			// Both targets, certificate check explicitly enabled, API key rotated.
			{
				Config: testAccNotificationIndigoResourceConfig(
					nameUpdated,
					"https://indigo.local:8176",
					"indigo-api-key-updated",
					"variable_id      = 1234567\n  action_group_id  = 7654321\n  ignore_tls_error = false",
				),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(
						indigoResourceAddr,
						tfjsonpath.New("api_key"),
						knownvalue.StringExact("indigo-api-key-updated"),
					),
					statecheck.ExpectKnownValue(
						indigoResourceAddr,
						tfjsonpath.New("variable_id"),
						knownvalue.Int64Exact(1234567),
					),
					statecheck.ExpectKnownValue(
						indigoResourceAddr,
						tfjsonpath.New("action_group_id"),
						knownvalue.Int64Exact(7654321),
					),
					statecheck.ExpectKnownValue(
						indigoResourceAddr,
						tfjsonpath.New("ignore_tls_error"),
						knownvalue.Bool(false),
					),
				},
			},
			{
				ResourceName:      indigoResourceAddr,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

// testAccNotificationIndigoResourceConfig returns a configuration with the given API key and extra
// attribute lines, which set the targets and ignore_tls_error.
func testAccNotificationIndigoResourceConfig(name string, url string, apiKey string, extra string) string {
	return providerConfig() + fmt.Sprintf(`
resource "uptimekuma_notification_indigo" "test" {
  name    = %[1]q
  url     = %[2]q
  api_key = %[3]q
  %[4]s
}
`, name, url, apiKey, extra)
}

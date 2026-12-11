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

const opsiMateResourceAddr = "uptimekuma_notification_opsimate.test"

func TestAccNotificationOpsiMateResource(t *testing.T) {
	name := acctest.RandomWithPrefix("NotificationOpsiMate")
	nameUpdated := acctest.RandomWithPrefix("NotificationOpsiMateUpdated")

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccNotificationOpsiMateResourceConfig(
					name,
					"https://opsimate.example.com:3001",
					"opsimate-token",
					false,
				),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(opsiMateResourceAddr, tfjsonpath.New("id"), knownvalue.NotNull()),
					statecheck.ExpectKnownValue(opsiMateResourceAddr, tfjsonpath.New("name"), knownvalue.StringExact(name)),
					statecheck.ExpectKnownValue(opsiMateResourceAddr, tfjsonpath.New("is_default"), knownvalue.Bool(false)),
					statecheck.ExpectKnownValue(
						opsiMateResourceAddr,
						tfjsonpath.New("url"),
						knownvalue.StringExact("https://opsimate.example.com:3001"),
					),
					statecheck.ExpectKnownValue(
						opsiMateResourceAddr,
						tfjsonpath.New("api_token"),
						knownvalue.StringExact("opsimate-token"),
					),
				},
			},
			{
				ResourceName:      opsiMateResourceAddr,
				ImportState:       true,
				ImportStateVerify: true,
			},
			// A trailing slash is stored verbatim, only stripped by the server when sending.
			{
				Config: testAccNotificationOpsiMateResourceConfig(
					nameUpdated,
					"https://opsimate-updated.example.com:3001/",
					"opsimate-token-updated",
					true,
				),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(
						opsiMateResourceAddr,
						tfjsonpath.New("name"),
						knownvalue.StringExact(nameUpdated),
					),
					statecheck.ExpectKnownValue(opsiMateResourceAddr, tfjsonpath.New("is_default"), knownvalue.Bool(true)),
					statecheck.ExpectKnownValue(
						opsiMateResourceAddr,
						tfjsonpath.New("url"),
						knownvalue.StringExact("https://opsimate-updated.example.com:3001/"),
					),
					statecheck.ExpectKnownValue(
						opsiMateResourceAddr,
						tfjsonpath.New("api_token"),
						knownvalue.StringExact("opsimate-token-updated"),
					),
				},
			},
			{
				ResourceName:      opsiMateResourceAddr,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

// TestAccNotificationOpsiMateResourceValidation covers the validators of url and api_token.
func TestAccNotificationOpsiMateResourceValidation(t *testing.T) {
	name := acctest.RandomWithPrefix("NotificationOpsiMateValidation")

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      testAccNotificationOpsiMateResourceConfig(name, "", "opsimate-token", false),
				ExpectError: regexp.MustCompile(`Attribute url string length must be at least 1`),
			},
			{
				Config: testAccNotificationOpsiMateResourceConfig(
					name, "opsimate.example.com:3001", "opsimate-token", false,
				),
				ExpectError: regexp.MustCompile(`Invalid URL`),
			},
			{
				Config: testAccNotificationOpsiMateResourceConfig(
					name, "https://opsimate.example.com:3001", "", false,
				),
				ExpectError: regexp.MustCompile(`Attribute api_token string length must be at least 1`),
			},
		},
	})
}

func testAccNotificationOpsiMateResourceConfig(name string, url string, apiToken string, isDefault bool) string {
	return providerConfig() + fmt.Sprintf(`
resource "uptimekuma_notification_opsimate" "test" {
  name       = %[1]q
  url        = %[2]q
  api_token  = %[3]q
  is_default = %[4]t
}
`, name, url, apiToken, isDefault)
}

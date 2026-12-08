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

const microsoftGraphResourceAddr = "uptimekuma_notification_microsoftgraph.test"

// TestAccNotificationMicrosoftGraphResource checks that a configuration without recipients is
// rejected, then goes from a minimal configuration to one with bcc only, to one with every optional
// attribute, to one with html_body = false, and back to the minimal one, so the optional attributes
// must round-trip as null once they are unset again.
func TestAccNotificationMicrosoftGraphResource(t *testing.T) {
	name := acctest.RandomWithPrefix("NotificationMicrosoftGraph")
	nameUpdated := acctest.RandomWithPrefix("NotificationMicrosoftGraphUpdated")

	minimal := `to = "alerts@example.com"`
	full := `to             = "alerts@example.com; oncall@example.com"
  cc             = "team@example.com"
  bcc            = "audit@example.com"
  custom_subject = "{{ status }} {{ name }}"
  custom_body    = "<p>{{ msg }}</p>"
  html_body      = true`

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      testAccNotificationMicrosoftGraphResourceConfig(name, "graph-secret", ""),
				ExpectError: regexp.MustCompile(`At least one of "to", "cc" and "bcc"`),
			},
			// Minimal configuration.
			{
				Config: testAccNotificationMicrosoftGraphResourceConfig(name, "graph-secret", minimal),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(
						microsoftGraphResourceAddr,
						tfjsonpath.New("name"),
						knownvalue.StringExact(name),
					),
					statecheck.ExpectKnownValue(
						microsoftGraphResourceAddr,
						tfjsonpath.New("tenant_id"),
						knownvalue.StringExact("contoso.onmicrosoft.com"),
					),
					statecheck.ExpectKnownValue(
						microsoftGraphResourceAddr,
						tfjsonpath.New("client_id"),
						knownvalue.StringExact("00000000-0000-0000-0000-000000000001"),
					),
					statecheck.ExpectKnownValue(
						microsoftGraphResourceAddr,
						tfjsonpath.New("client_secret"),
						knownvalue.StringExact("graph-secret"),
					),
					statecheck.ExpectKnownValue(
						microsoftGraphResourceAddr,
						tfjsonpath.New("mailbox"),
						knownvalue.StringExact("uptime@contoso.com"),
					),
					statecheck.ExpectKnownValue(
						microsoftGraphResourceAddr,
						tfjsonpath.New("to"),
						knownvalue.StringExact("alerts@example.com"),
					),
					statecheck.ExpectKnownValue(microsoftGraphResourceAddr, tfjsonpath.New("cc"), knownvalue.Null()),
					statecheck.ExpectKnownValue(microsoftGraphResourceAddr, tfjsonpath.New("bcc"), knownvalue.Null()),
					statecheck.ExpectKnownValue(
						microsoftGraphResourceAddr,
						tfjsonpath.New("custom_subject"),
						knownvalue.Null(),
					),
					statecheck.ExpectKnownValue(
						microsoftGraphResourceAddr,
						tfjsonpath.New("custom_body"),
						knownvalue.Null(),
					),
					statecheck.ExpectKnownValue(microsoftGraphResourceAddr, tfjsonpath.New("html_body"), knownvalue.Null()),
				},
			},
			{
				ResourceName:      microsoftGraphResourceAddr,
				ImportState:       true,
				ImportStateVerify: true,
			},
			// Blind carbon copy only.
			{
				Config: testAccNotificationMicrosoftGraphResourceConfig(
					nameUpdated,
					"graph-secret",
					`bcc = "audit@example.com"`,
				),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(
						microsoftGraphResourceAddr,
						tfjsonpath.New("name"),
						knownvalue.StringExact(nameUpdated),
					),
					statecheck.ExpectKnownValue(microsoftGraphResourceAddr, tfjsonpath.New("to"), knownvalue.Null()),
					statecheck.ExpectKnownValue(microsoftGraphResourceAddr, tfjsonpath.New("cc"), knownvalue.Null()),
					statecheck.ExpectKnownValue(
						microsoftGraphResourceAddr,
						tfjsonpath.New("bcc"),
						knownvalue.StringExact("audit@example.com"),
					),
				},
			},
			{
				ResourceName:      microsoftGraphResourceAddr,
				ImportState:       true,
				ImportStateVerify: true,
			},
			// Every optional attribute, client secret rotated.
			{
				Config: testAccNotificationMicrosoftGraphResourceConfig(nameUpdated, "graph-secret-updated", full),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(
						microsoftGraphResourceAddr,
						tfjsonpath.New("client_secret"),
						knownvalue.StringExact("graph-secret-updated"),
					),
					statecheck.ExpectKnownValue(
						microsoftGraphResourceAddr,
						tfjsonpath.New("to"),
						knownvalue.StringExact("alerts@example.com; oncall@example.com"),
					),
					statecheck.ExpectKnownValue(
						microsoftGraphResourceAddr,
						tfjsonpath.New("cc"),
						knownvalue.StringExact("team@example.com"),
					),
					statecheck.ExpectKnownValue(
						microsoftGraphResourceAddr,
						tfjsonpath.New("bcc"),
						knownvalue.StringExact("audit@example.com"),
					),
					statecheck.ExpectKnownValue(
						microsoftGraphResourceAddr,
						tfjsonpath.New("custom_subject"),
						knownvalue.StringExact("{{ status }} {{ name }}"),
					),
					statecheck.ExpectKnownValue(
						microsoftGraphResourceAddr,
						tfjsonpath.New("custom_body"),
						knownvalue.StringExact("<p>{{ msg }}</p>"),
					),
					statecheck.ExpectKnownValue(
						microsoftGraphResourceAddr,
						tfjsonpath.New("html_body"),
						knownvalue.Bool(true),
					),
				},
			},
			{
				ResourceName:      microsoftGraphResourceAddr,
				ImportState:       true,
				ImportStateVerify: true,
			},
			// An explicit html_body = false is kept in state.
			{
				Config: testAccNotificationMicrosoftGraphResourceConfig(
					nameUpdated,
					"graph-secret-updated",
					minimal+"\n  html_body = false",
				),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(
						microsoftGraphResourceAddr,
						tfjsonpath.New("html_body"),
						knownvalue.Bool(false),
					),
				},
			},
			// Import has no prior value, so a stored false reads back as null.
			{
				ResourceName:            microsoftGraphResourceAddr,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"html_body"},
			},
			// Back to the minimal configuration.
			{
				Config: testAccNotificationMicrosoftGraphResourceConfig(nameUpdated, "graph-secret-updated", minimal),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(microsoftGraphResourceAddr, tfjsonpath.New("cc"), knownvalue.Null()),
					statecheck.ExpectKnownValue(microsoftGraphResourceAddr, tfjsonpath.New("bcc"), knownvalue.Null()),
					statecheck.ExpectKnownValue(
						microsoftGraphResourceAddr,
						tfjsonpath.New("custom_subject"),
						knownvalue.Null(),
					),
					statecheck.ExpectKnownValue(
						microsoftGraphResourceAddr,
						tfjsonpath.New("custom_body"),
						knownvalue.Null(),
					),
					statecheck.ExpectKnownValue(microsoftGraphResourceAddr, tfjsonpath.New("html_body"), knownvalue.Null()),
				},
			},
		},
	})
}

// TestAccNotificationMicrosoftGraphResourceEmptyOptionals covers optional fields stored as "" (and
// html_body as false) outside of Terraform, as the Uptime Kuma form does when a field is cleared:
// they must read back as null, so a configuration without them plans no change.
func TestAccNotificationMicrosoftGraphResourceEmptyOptionals(t *testing.T) {
	name := acctest.RandomWithPrefix("NotificationMicrosoftGraphEmptyOptionals")
	kumaClient := testAccOutOfBandClient(t)
	config := testAccNotificationMicrosoftGraphResourceConfig(name, "graph-secret", `to = "alerts@example.com"`)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check:  testAccStoreMicrosoftGraphEmptyOptionals(t, kumaClient),
			},
			{
				Config: config,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(microsoftGraphResourceAddr, tfjsonpath.New("cc"), knownvalue.Null()),
					statecheck.ExpectKnownValue(microsoftGraphResourceAddr, tfjsonpath.New("bcc"), knownvalue.Null()),
					statecheck.ExpectKnownValue(
						microsoftGraphResourceAddr,
						tfjsonpath.New("custom_subject"),
						knownvalue.Null(),
					),
					statecheck.ExpectKnownValue(
						microsoftGraphResourceAddr,
						tfjsonpath.New("custom_body"),
						knownvalue.Null(),
					),
					statecheck.ExpectKnownValue(microsoftGraphResourceAddr, tfjsonpath.New("html_body"), knownvalue.Null()),
				},
			},
		},
	})
}

// testAccStoreMicrosoftGraphEmptyOptionals stores empty cc, bcc and templates and html_body false
// through the out-of-band client.
func testAccStoreMicrosoftGraphEmptyOptionals(t *testing.T, kumaClient *kuma.Client) resource.TestCheckFunc {
	t.Helper()

	return func(s *terraform.State) error {
		id, err := testAccStateID(s, microsoftGraphResourceAddr)
		if err != nil {
			return err
		}

		err = kumaClient.Resync(t.Context())
		if err != nil {
			return fmt.Errorf("resync out-of-band client: %w", err)
		}

		var msGraph notification.MicrosoftGraph

		err = kumaClient.GetNotificationAs(t.Context(), id, &msGraph)
		if err != nil {
			return fmt.Errorf("get notification %d: %w", id, err)
		}

		msGraph.CC = new("")
		msGraph.BCC = new("")
		msGraph.CustomSubject = new("")
		msGraph.CustomBody = new("")
		msGraph.HTMLBody = new(false)

		err = kumaClient.UpdateNotification(t.Context(), msGraph)
		if err != nil {
			return fmt.Errorf("update notification %d: %w", id, err)
		}

		return nil
	}
}

// testAccNotificationMicrosoftGraphResourceConfig returns a configuration with the given client
// secret and extra attribute lines, which set the recipients and the templates.
func testAccNotificationMicrosoftGraphResourceConfig(name string, clientSecret string, extra string) string {
	return providerConfig() + fmt.Sprintf(`
resource "uptimekuma_notification_microsoftgraph" "test" {
  name          = %[1]q
  tenant_id     = "contoso.onmicrosoft.com"
  client_id     = "00000000-0000-0000-0000-000000000001"
  client_secret = %[2]q
  mailbox       = "uptime@contoso.com"
  %[3]s
}
`, name, clientSecret, extra)
}

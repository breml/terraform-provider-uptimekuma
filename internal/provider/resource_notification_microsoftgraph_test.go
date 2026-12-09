package provider

import (
	"cmp"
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

// TestAccNotificationMicrosoftGraphResource checks that configurations Uptime Kuma could not send
// with are rejected, then goes from a minimal configuration to one with bcc only, to one with every
// optional attribute and changed credentials, back to the minimal one, to one with
// html_body = false, and to the minimal one again, so the optional attributes must round-trip as
// null once they are unset again, also from html_body = true.
func TestAccNotificationMicrosoftGraphResource(t *testing.T) {
	name := acctest.RandomWithPrefix("NotificationMicrosoftGraph")
	nameUpdated := acctest.RandomWithPrefix("NotificationMicrosoftGraphUpdated")

	minimal := microsoftGraphTestConfig{name: name, clientSecret: "graph-secret", extra: `to = "alerts@example.com"`}

	bccOnly := minimal
	bccOnly.name = nameUpdated
	bccOnly.extra = `bcc = "audit@example.com"`

	full := microsoftGraphTestConfig{
		name:         nameUpdated,
		tenantID:     "fabrikam.onmicrosoft.com",
		clientID:     "00000000-0000-0000-0000-000000000002",
		clientSecret: "graph-secret-updated",
		mailbox:      "alerts@fabrikam.com",
		extra: `to             = "alerts@example.com; oncall@example.com"
  cc             = "team@example.com"
  bcc            = "audit@example.com"
  custom_subject = "{{ status }} {{ name }}"
  custom_body    = "<p>{{ msg }}</p>"
  html_body      = true`,
	}

	minimalUpdated := minimal
	minimalUpdated.name = nameUpdated
	minimalUpdated.clientSecret = "graph-secret-updated"

	htmlBodyFalse := minimalUpdated
	htmlBodyFalse.extra += "\n  html_body = false"

	steps := testAccMicrosoftGraphRejectedSteps(name)
	steps = append(steps,
		// Minimal configuration.
		resource.TestStep{
			Config:            minimal.String(),
			ConfigStateChecks: testAccMicrosoftGraphMinimalChecks(name, "graph-secret"),
		},
		testAccMicrosoftGraphImportStep(),
		// Blind carbon copy only.
		resource.TestStep{
			Config: bccOnly.String(),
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
		testAccMicrosoftGraphImportStep(),
		// Every optional attribute, credentials and sender mailbox changed.
		resource.TestStep{
			Config:            full.String(),
			ConfigStateChecks: testAccMicrosoftGraphFullChecks(),
		},
		testAccMicrosoftGraphImportStep(),
		// Back to the minimal configuration: html_body = true and every other optional attribute
		// are removed in one step.
		resource.TestStep{
			Config:            minimalUpdated.String(),
			ConfigStateChecks: testAccMicrosoftGraphMinimalChecks(nameUpdated, "graph-secret-updated"),
		},
		testAccMicrosoftGraphImportStep(),
		// An explicit html_body = false is kept in state.
		resource.TestStep{
			Config: htmlBodyFalse.String(),
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue(
					microsoftGraphResourceAddr,
					tfjsonpath.New("html_body"),
					knownvalue.Bool(false),
				),
			},
		},
		// Import has no prior value, so a stored false reads back as null.
		resource.TestStep{
			ResourceName:            microsoftGraphResourceAddr,
			ImportState:             true,
			ImportStateVerify:       true,
			ImportStateVerifyIgnore: []string{"html_body"},
		},
		// Minimal again, from html_body = false.
		resource.TestStep{
			Config: minimalUpdated.String(),
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue(microsoftGraphResourceAddr, tfjsonpath.New("html_body"), knownvalue.Null()),
			},
		},
	)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps:                    steps,
	})
}

// testAccMicrosoftGraphRejectedSteps returns plan-time steps with configurations Uptime Kuma
// would accept but could not send with: no recipient, recipients without an address, a blank
// sender mailbox and an empty optional attribute.
func testAccMicrosoftGraphRejectedSteps(name string) []resource.TestStep {
	noRecipient := regexp.MustCompile(`At\s+least\s+one\s+of\s+"to",\s+"cc"\s+and\s+"bcc"`)

	blankMailbox := microsoftGraphTestConfig{
		name:         name,
		clientSecret: "graph-secret",
		mailbox:      " ",
		extra:        `to = "alerts@example.com"`,
	}

	return []resource.TestStep{
		{
			Config:      microsoftGraphTestConfig{name: name, clientSecret: "graph-secret"}.String(),
			ExpectError: noRecipient,
		},
		{
			Config: microsoftGraphTestConfig{
				name:         name,
				clientSecret: "graph-secret",
				extra:        `to = " ; "` + "\n  bcc = \",,\"",
			}.String(),
			ExpectError: noRecipient,
		},
		{
			Config:      blankMailbox.String(),
			ExpectError: regexp.MustCompile(`must\s+not\s+be\s+blank`),
		},
		{
			Config: microsoftGraphTestConfig{
				name:         name,
				clientSecret: "graph-secret",
				extra:        `to = "alerts@example.com"` + "\n  cc = \"\"",
			}.String(),
			ExpectError: regexp.MustCompile(`string\s+length\s+must\s+be\s+at\s+least\s+1`),
		},
	}
}

// testAccMicrosoftGraphImportStep imports the resource and verifies every attribute.
func testAccMicrosoftGraphImportStep() resource.TestStep {
	return resource.TestStep{
		ResourceName:      microsoftGraphResourceAddr,
		ImportState:       true,
		ImportStateVerify: true,
	}
}

// testAccMicrosoftGraphMinimalChecks checks the default credentials, to and every other optional
// attribute null.
func testAccMicrosoftGraphMinimalChecks(name string, clientSecret string) []statecheck.StateCheck {
	return []statecheck.StateCheck{
		statecheck.ExpectKnownValue(microsoftGraphResourceAddr, tfjsonpath.New("name"), knownvalue.StringExact(name)),
		statecheck.ExpectKnownValue(
			microsoftGraphResourceAddr,
			tfjsonpath.New("tenant_id"),
			knownvalue.StringExact(microsoftGraphTestTenantID),
		),
		statecheck.ExpectKnownValue(
			microsoftGraphResourceAddr,
			tfjsonpath.New("client_id"),
			knownvalue.StringExact(microsoftGraphTestClientID),
		),
		statecheck.ExpectKnownValue(
			microsoftGraphResourceAddr,
			tfjsonpath.New("client_secret"),
			knownvalue.StringExact(clientSecret),
		),
		statecheck.ExpectKnownValue(
			microsoftGraphResourceAddr,
			tfjsonpath.New("mailbox"),
			knownvalue.StringExact(microsoftGraphTestMailbox),
		),
		statecheck.ExpectKnownValue(
			microsoftGraphResourceAddr,
			tfjsonpath.New("to"),
			knownvalue.StringExact("alerts@example.com"),
		),
		statecheck.ExpectKnownValue(microsoftGraphResourceAddr, tfjsonpath.New("cc"), knownvalue.Null()),
		statecheck.ExpectKnownValue(microsoftGraphResourceAddr, tfjsonpath.New("bcc"), knownvalue.Null()),
		statecheck.ExpectKnownValue(microsoftGraphResourceAddr, tfjsonpath.New("custom_subject"), knownvalue.Null()),
		statecheck.ExpectKnownValue(microsoftGraphResourceAddr, tfjsonpath.New("custom_body"), knownvalue.Null()),
		statecheck.ExpectKnownValue(microsoftGraphResourceAddr, tfjsonpath.New("html_body"), knownvalue.Null()),
	}
}

// testAccMicrosoftGraphFullChecks checks the changed credentials and every optional attribute.
func testAccMicrosoftGraphFullChecks() []statecheck.StateCheck {
	values := map[string]string{
		"tenant_id":      "fabrikam.onmicrosoft.com",
		"client_id":      "00000000-0000-0000-0000-000000000002",
		"client_secret":  "graph-secret-updated",
		"mailbox":        "alerts@fabrikam.com",
		"to":             "alerts@example.com; oncall@example.com",
		"cc":             "team@example.com",
		"bcc":            "audit@example.com",
		"custom_subject": "{{ status }} {{ name }}",
		"custom_body":    "<p>{{ msg }}</p>",
	}

	checks := make([]statecheck.StateCheck, 0, len(values)+1)
	checks = append(checks, statecheck.ExpectKnownValue(
		microsoftGraphResourceAddr,
		tfjsonpath.New("html_body"),
		knownvalue.Bool(true),
	))

	for attr, value := range values {
		checks = append(checks, statecheck.ExpectKnownValue(
			microsoftGraphResourceAddr,
			tfjsonpath.New(attr),
			knownvalue.StringExact(value),
		))
	}

	return checks
}

// TestAccNotificationMicrosoftGraphResourceUnknownRecipient covers a recipient only known after
// apply, which the recipient check must let through.
func TestAccNotificationMicrosoftGraphResourceUnknownRecipient(t *testing.T) {
	name := acctest.RandomWithPrefix("NotificationMicrosoftGraphUnknownRecipient")

	config := `
resource "terraform_data" "recipient" {
  input = "alerts@example.com"
}
` + microsoftGraphTestConfig{
		name:         name,
		clientSecret: "graph-secret",
		extra:        "to = terraform_data.recipient.output",
	}.String()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectUnknownValue(microsoftGraphResourceAddr, tfjsonpath.New("to")),
					},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(
						microsoftGraphResourceAddr,
						tfjsonpath.New("to"),
						knownvalue.StringExact("alerts@example.com"),
					),
				},
			},
		},
	})
}

// TestAccNotificationMicrosoftGraphResourceEmptyOptionals covers optional fields stored as "" (and
// html_body as false) outside of Terraform, as the Uptime Kuma form does when a field is cleared:
// they must read back as null, so a configuration without them plans no change. A cleared to,
// which the configuration sets, must instead plan an update that restores it.
func TestAccNotificationMicrosoftGraphResourceEmptyOptionals(t *testing.T) {
	name := acctest.RandomWithPrefix("NotificationMicrosoftGraphEmptyOptionals")
	kumaClient := testAccOutOfBandClient(t)
	config := microsoftGraphTestConfig{
		name:         name,
		clientSecret: "graph-secret",
		extra:        `to = "alerts@example.com"`,
	}.String()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: testAccUpdateMicrosoftGraphOutOfBand(t, kumaClient, func(n *notification.MicrosoftGraph) {
					n.CC = new("")
					n.BCC = new("")
					n.CustomSubject = new("")
					n.CustomBody = new("")
					n.HTMLBody = new(false)
				}),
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
				// Clears to after the step, so the refresh plan restores it.
				Check: testAccUpdateMicrosoftGraphOutOfBand(t, kumaClient, func(n *notification.MicrosoftGraph) {
					n.To = new("")
				}),
				ExpectNonEmptyPlan: true,
			},
			{
				Config: config,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(microsoftGraphResourceAddr, plancheck.ResourceActionUpdate),
					},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(
						microsoftGraphResourceAddr,
						tfjsonpath.New("to"),
						knownvalue.StringExact("alerts@example.com"),
					),
				},
			},
		},
	})
}

// testAccUpdateMicrosoftGraphOutOfBand changes the stored notification with update through the
// out-of-band client.
func testAccUpdateMicrosoftGraphOutOfBand(
	t *testing.T,
	kumaClient *kuma.Client,
	update func(*notification.MicrosoftGraph),
) resource.TestCheckFunc {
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

		update(&msGraph)

		err = kumaClient.UpdateNotification(t.Context(), msGraph)
		if err != nil {
			return fmt.Errorf("update notification %d: %w", id, err)
		}

		return nil
	}
}

const (
	microsoftGraphTestTenantID = "contoso.onmicrosoft.com"
	microsoftGraphTestClientID = "00000000-0000-0000-0000-000000000001"
	microsoftGraphTestMailbox  = "uptime@contoso.com"
)

// microsoftGraphTestConfig describes a test configuration of the resource. Empty tenantID,
// clientID and mailbox take the microsoftGraphTest* defaults; extra holds further attribute lines,
// such as the recipients and the templates.
type microsoftGraphTestConfig struct {
	name         string
	tenantID     string
	clientID     string
	clientSecret string
	mailbox      string
	extra        string
}

// String returns the configuration, including the provider block.
func (c microsoftGraphTestConfig) String() string {
	return providerConfig() + fmt.Sprintf(`
resource "uptimekuma_notification_microsoftgraph" "test" {
  name          = %[1]q
  tenant_id     = %[2]q
  client_id     = %[3]q
  client_secret = %[4]q
  mailbox       = %[5]q
  %[6]s
}
`,
		c.name,
		cmp.Or(c.tenantID, microsoftGraphTestTenantID),
		cmp.Or(c.clientID, microsoftGraphTestClientID),
		c.clientSecret,
		cmp.Or(c.mailbox, microsoftGraphTestMailbox),
		c.extra,
	)
}

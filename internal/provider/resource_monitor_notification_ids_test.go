package provider

import (
	"fmt"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

// TestAccMonitorNotificationIDsOrder verifies that the order of notification_ids
// is irrelevant. Uptime Kuma stores the notifications of a monitor as a map, so
// the configured order is lost. Both orders are tested, since at least one of
// them differs from the order the IDs are read back in. The attribute is shared
// by all monitor types, hence one of them is sufficient.
func TestAccMonitorNotificationIDsOrder(t *testing.T) {
	name := acctest.RandomWithPrefix("TestNotificationIDsOrder")

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccMonitorNotificationIDsConfig(name, "first", "second"),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(
						"uptimekuma_monitor_http.test",
						tfjsonpath.New("notification_ids"),
						knownvalue.SetSizeExact(2),
					),
				},
			},
			{
				Config: testAccMonitorNotificationIDsConfig(name, "second", "first"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectEmptyPlan(),
					},
				},
			},
		},
	})
}

// TestAccMonitorNotificationIDsUpdate verifies that removing notifications from
// the configuration detaches them from the monitor. The refresh plan that follows
// every apply would not be empty if the server still had them attached.
func TestAccMonitorNotificationIDsUpdate(t *testing.T) {
	name := acctest.RandomWithPrefix("TestNotificationIDsUpdate")

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccMonitorNotificationIDsConfig(name, "first", "second"),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(
						"uptimekuma_monitor_http.test",
						tfjsonpath.New("notification_ids"),
						knownvalue.SetSizeExact(2),
					),
				},
			},
			testAccMonitorNotificationIDsUpdateStep(
				testAccMonitorNotificationIDsConfig(name, "second"),
				knownvalue.SetSizeExact(1),
			),
			testAccMonitorNotificationIDsUpdateStep(
				testAccMonitorNotificationIDsConfig(name),
				knownvalue.Null(),
			),
		},
	})
}

// testAccMonitorNotificationIDsUpdateStep returns a step that expects config to
// update the monitor in place and notification_ids to match want afterwards.
func testAccMonitorNotificationIDsUpdateStep(config string, want knownvalue.Check) resource.TestStep {
	return resource.TestStep{
		Config: config,
		ConfigPlanChecks: resource.ConfigPlanChecks{
			PreApply: []plancheck.PlanCheck{
				plancheck.ExpectResourceAction("uptimekuma_monitor_http.test", plancheck.ResourceActionUpdate),
			},
		},
		ConfigStateChecks: []statecheck.StateCheck{
			statecheck.ExpectKnownValue(
				"uptimekuma_monitor_http.test",
				tfjsonpath.New("notification_ids"),
				want,
			),
		},
	}
}

// testAccMonitorNotificationIDsConfig attaches the given notifications ("first",
// "second") in the given order. Without any, notification_ids is omitted.
func testAccMonitorNotificationIDsConfig(name string, notifications ...string) string {
	notificationIDs := ""

	if len(notifications) > 0 {
		refs := make([]string, 0, len(notifications))
		for _, notification := range notifications {
			refs = append(refs, fmt.Sprintf("uptimekuma_notification_webhook.%s.id", notification))
		}

		notificationIDs = fmt.Sprintf("notification_ids = [%s]", strings.Join(refs, ", "))
	}

	return providerConfig() + fmt.Sprintf(`
resource "uptimekuma_notification_webhook" "first" {
  name        = "%[1]s-first"
  webhook_url = "https://example.com/webhook"
}

resource "uptimekuma_notification_webhook" "second" {
  name        = "%[1]s-second"
  webhook_url = "https://example.com/webhook"
}

resource "uptimekuma_monitor_http" "test" {
  name = %[1]q
  url  = "https://example.com"

  %[2]s
}
`, name, notificationIDs)
}

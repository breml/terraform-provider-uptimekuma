package provider

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/compare"
	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

func TestAccNotificationTrigvDataSource(t *testing.T) {
	name := acctest.RandomWithPrefix("TestNotificationTrigv")

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccNotificationTrigvDataSourceConfig(name),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(
						"data.uptimekuma_notification_trigv.by_name",
						tfjsonpath.New("name"),
						knownvalue.StringExact(name),
					),
					statecheck.ExpectKnownValue(
						"data.uptimekuma_notification_trigv.by_name",
						tfjsonpath.New("id"),
						knownvalue.NotNull(),
					),
					statecheck.ExpectKnownValue(
						"data.uptimekuma_notification_trigv.by_id",
						tfjsonpath.New("name"),
						knownvalue.StringExact(name),
					),
					statecheck.CompareValuePairs(
						"data.uptimekuma_notification_trigv.by_id",
						tfjsonpath.New("id"),
						"uptimekuma_notification_trigv.test",
						tfjsonpath.New("id"),
						compare.ValuesSame(),
					),
					statecheck.CompareValuePairs(
						"data.uptimekuma_notification_trigv.by_name",
						tfjsonpath.New("id"),
						"uptimekuma_notification_trigv.test",
						tfjsonpath.New("id"),
						compare.ValuesSame(),
					),
				},
			},
		},
	})
}

func testAccNotificationTrigvDataSourceConfig(name string) string {
	return providerConfig() + fmt.Sprintf(`
resource "uptimekuma_notification_trigv" "test" {
  name    = %[1]q
  api_key = "trigv-key-0000000000"
}

data "uptimekuma_notification_trigv" "by_name" {
  name = uptimekuma_notification_trigv.test.name
}

data "uptimekuma_notification_trigv" "by_id" {
  id = uptimekuma_notification_trigv.test.id
}
`, name)
}

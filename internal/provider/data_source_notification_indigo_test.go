package provider

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

func TestAccNotificationIndigoDataSource(t *testing.T) {
	name := acctest.RandomWithPrefix("NotificationIndigo")

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccNotificationIndigoDataSourceConfig(name),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet(
						"data.uptimekuma_notification_indigo.by_name",
						"id",
					),
					resource.TestCheckResourceAttr(
						"data.uptimekuma_notification_indigo.by_name",
						"name",
						name,
					),
					resource.TestCheckResourceAttrSet(
						"data.uptimekuma_notification_indigo.by_id",
						"id",
					),
					resource.TestCheckResourceAttr(
						"data.uptimekuma_notification_indigo.by_id",
						"name",
						name,
					),
				),
			},
		},
	})
}

func testAccNotificationIndigoDataSourceConfig(name string) string {
	return providerConfig() + fmt.Sprintf(`
resource "uptimekuma_notification_indigo" "test" {
  name                    = %[1]q
  url             = "https://reflector.example.com"
  api_key         = "indigo-api-key"
  action_group_id = 7654321
}

data "uptimekuma_notification_indigo" "by_name" {
  name = uptimekuma_notification_indigo.test.name
}

data "uptimekuma_notification_indigo" "by_id" {
  id = uptimekuma_notification_indigo.test.id
}
`, name)
}

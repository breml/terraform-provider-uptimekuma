package provider

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

func TestAccNotificationMicrosoftGraphDataSource(t *testing.T) {
	name := acctest.RandomWithPrefix("NotificationMicrosoftGraph")

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccNotificationMicrosoftGraphDataSourceConfig(name),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrPair(
						"data.uptimekuma_notification_microsoftgraph.by_name",
						"id",
						"uptimekuma_notification_microsoftgraph.test",
						"id",
					),
					resource.TestCheckResourceAttr(
						"data.uptimekuma_notification_microsoftgraph.by_name",
						"name",
						name,
					),
					resource.TestCheckResourceAttrPair(
						"data.uptimekuma_notification_microsoftgraph.by_id",
						"id",
						"uptimekuma_notification_microsoftgraph.test",
						"id",
					),
					resource.TestCheckResourceAttr(
						"data.uptimekuma_notification_microsoftgraph.by_id",
						"name",
						name,
					),
				),
			},
		},
	})
}

func testAccNotificationMicrosoftGraphDataSourceConfig(name string) string {
	return providerConfig() + fmt.Sprintf(`
resource "uptimekuma_notification_microsoftgraph" "test" {
  name          = %[1]q
  tenant_id     = "contoso.onmicrosoft.com"
  client_id     = "00000000-0000-0000-0000-000000000001"
  client_secret = "graph-secret"
  mailbox       = "uptime@contoso.com"
  to            = "alerts@example.com"
}

data "uptimekuma_notification_microsoftgraph" "by_name" {
  name = uptimekuma_notification_microsoftgraph.test.name
}

data "uptimekuma_notification_microsoftgraph" "by_id" {
  id = uptimekuma_notification_microsoftgraph.test.id
}
`, name)
}

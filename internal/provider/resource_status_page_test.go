package provider

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

func TestAccStatusPageResource(t *testing.T) {
	slug := acctest.RandomWithPrefix("test-status")
	title := "Test Status Page"
	titleUpdated := "Updated Test Status Page"
	description := "Test status page description"
	descriptionUpdated := "Updated test status page description"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:             testAccStatusPageResourceConfig(slug, title, description, true),
				ExpectNonEmptyPlan: false,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(
						"uptimekuma_status_page.test",
						tfjsonpath.New("slug"),
						knownvalue.StringExact(slug),
					),
					statecheck.ExpectKnownValue(
						"uptimekuma_status_page.test",
						tfjsonpath.New("title"),
						knownvalue.StringExact(title),
					),
					statecheck.ExpectKnownValue(
						"uptimekuma_status_page.test",
						tfjsonpath.New("description"),
						knownvalue.StringExact(description),
					),
					statecheck.ExpectKnownValue(
						"uptimekuma_status_page.test",
						tfjsonpath.New("published"),
						knownvalue.Bool(true),
					),
				},
			},
			{
				// Dropping published from the configuration keeps the value read from the server.
				Config: testAccStatusPageResourceConfigWithoutPublished(slug, titleUpdated, descriptionUpdated),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(
						"uptimekuma_status_page.test",
						tfjsonpath.New("slug"),
						knownvalue.StringExact(slug),
					),
					statecheck.ExpectKnownValue(
						"uptimekuma_status_page.test",
						tfjsonpath.New("title"),
						knownvalue.StringExact(titleUpdated),
					),
					statecheck.ExpectKnownValue(
						"uptimekuma_status_page.test",
						tfjsonpath.New("description"),
						knownvalue.StringExact(descriptionUpdated),
					),
					statecheck.ExpectKnownValue(
						"uptimekuma_status_page.test",
						tfjsonpath.New("published"),
						knownvalue.Bool(true),
					),
				},
			},
		},
	})
}

func testAccStatusPageResourceConfigWithoutPublished(slug string, title string, description string) string {
	return providerConfig() + fmt.Sprintf(`
resource "uptimekuma_status_page" "test" {
  slug        = %[1]q
  title       = %[2]q
  description = %[3]q
}
`, slug, title, description)
}

func testAccStatusPageResourceConfig(slug string, title string, description string, published bool) string {
	return providerConfig() + fmt.Sprintf(`
resource "uptimekuma_status_page" "test" {
  slug        = %[1]q
  title       = %[2]q
  description = %[3]q
  published   = %[4]t
}
`, slug, title, description, published)
}

func TestAccStatusPageResourceMinimal(t *testing.T) {
	slug := acctest.RandomWithPrefix("test-minimal")
	title := "Minimal Status Page"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccStatusPageResourceConfigMinimal(slug, title),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(
						"uptimekuma_status_page.test",
						tfjsonpath.New("slug"),
						knownvalue.StringExact(slug),
					),
					statecheck.ExpectKnownValue(
						"uptimekuma_status_page.test",
						tfjsonpath.New("title"),
						knownvalue.StringExact(title),
					),
					statecheck.ExpectKnownValue(
						"uptimekuma_status_page.test",
						tfjsonpath.New("published"),
						knownvalue.Bool(true),
					),
					statecheck.ExpectKnownValue(
						"uptimekuma_status_page.test",
						tfjsonpath.New("show_tags"),
						knownvalue.Bool(false),
					),
					statecheck.ExpectKnownValue(
						"uptimekuma_status_page.test",
						tfjsonpath.New("show_powered_by"),
						knownvalue.Bool(true),
					),
					statecheck.ExpectKnownValue(
						"uptimekuma_status_page.test",
						tfjsonpath.New("show_certificate_expiry"),
						knownvalue.Bool(false),
					),
				},
			},
		},
	})
}

func testAccStatusPageResourceConfigMinimal(slug string, title string) string {
	return providerConfig() + fmt.Sprintf(`
resource "uptimekuma_status_page" "test" {
  slug  = %[1]q
  title = %[2]q
}
`, slug, title)
}

func TestAccStatusPageResourceWithAllOptions(t *testing.T) {
	slug := acctest.RandomWithPrefix("test-full")
	title := "Full Status Page"
	description := "Full test status page"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccStatusPageResourceConfigWithAllOptions(slug, title, description),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(
						"uptimekuma_status_page.test",
						tfjsonpath.New("slug"),
						knownvalue.StringExact(slug),
					),
					statecheck.ExpectKnownValue(
						"uptimekuma_status_page.test",
						tfjsonpath.New("title"),
						knownvalue.StringExact(title),
					),
					statecheck.ExpectKnownValue(
						"uptimekuma_status_page.test",
						tfjsonpath.New("description"),
						knownvalue.StringExact(description),
					),
					statecheck.ExpectKnownValue(
						"uptimekuma_status_page.test",
						tfjsonpath.New("theme"),
						knownvalue.StringExact("light"),
					),
					statecheck.ExpectKnownValue(
						"uptimekuma_status_page.test",
						tfjsonpath.New("published"),
						knownvalue.Bool(true),
					),
					statecheck.ExpectKnownValue(
						"uptimekuma_status_page.test",
						tfjsonpath.New("show_tags"),
						knownvalue.Bool(true),
					),
					statecheck.ExpectKnownValue(
						"uptimekuma_status_page.test",
						tfjsonpath.New("show_powered_by"),
						knownvalue.Bool(false),
					),
					statecheck.ExpectKnownValue(
						"uptimekuma_status_page.test",
						tfjsonpath.New("show_certificate_expiry"),
						knownvalue.Bool(true),
					),
				},
			},
		},
	})
}

func testAccStatusPageResourceConfigWithAllOptions(slug string, title string, description string) string {
	return providerConfig() + fmt.Sprintf(`
resource "uptimekuma_status_page" "test" {
  slug                    = %[1]q
  title                   = %[2]q
  description             = %[3]q
  theme                   = "light"
  published               = true
  show_tags               = true
  show_powered_by         = false
  show_certificate_expiry = true
  footer_text             = "© 2024 Test Company"
  custom_css              = "body { background: #f0f0f0; }"
}
`, slug, title, description)
}

func TestAccStatusPageResourceWithAnalytics(t *testing.T) {
	slug := acctest.RandomWithPrefix("test-analytics")
	title := "Analytics Status Page"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccStatusPageResourceConfigWithAnalytics(slug, title),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(
						"uptimekuma_status_page.test",
						tfjsonpath.New("analytics_type"),
						knownvalue.StringExact("google"),
					),
					statecheck.ExpectKnownValue(
						"uptimekuma_status_page.test",
						tfjsonpath.New("analytics_id"),
						knownvalue.StringExact("G-TEST12345"),
					),
				},
			},
		},
	})
}

func testAccStatusPageResourceConfigWithAnalytics(slug string, title string) string {
	return providerConfig() + fmt.Sprintf(`
resource "uptimekuma_status_page" "test" {
  slug           = %[1]q
  title          = %[2]q
  analytics_type = "google"
  analytics_id   = "G-TEST12345"
}
`, slug, title)
}

func TestAccStatusPageResourceWithRybbitAnalytics(t *testing.T) {
	slug := acctest.RandomWithPrefix("test-rybbit")
	title := "Rybbit Status Page"
	titleUpdated := "Updated Rybbit Status Page"
	scriptURL := "https://app.rybbit.io/api/script.js"
	scriptURLUpdated := "https://rybbit.example.com/api/script.js"
	siteID := "rybbit-site-1"
	siteIDUpdated := "rybbit-site-2"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			// Start on google so the following step exercises a change of the analytics
			// type itself, not just of its companion attributes.
			{
				Config: testAccStatusPageResourceConfigWithGoogleAnalytics(slug, title),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(
						"uptimekuma_status_page.test",
						tfjsonpath.New("analytics_type"),
						knownvalue.StringExact("google"),
					),
				},
			},
			{
				Config: testAccStatusPageResourceConfigWithRybbit(slug, title, siteID, scriptURL),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(
						"uptimekuma_status_page.test",
						tfjsonpath.New("title"),
						knownvalue.StringExact(title),
					),
					statecheck.ExpectKnownValue(
						"uptimekuma_status_page.test",
						tfjsonpath.New("analytics_type"),
						knownvalue.StringExact("rybbit"),
					),
					statecheck.ExpectKnownValue(
						"uptimekuma_status_page.test",
						tfjsonpath.New("analytics_id"),
						knownvalue.StringExact(siteID),
					),
					statecheck.ExpectKnownValue(
						"uptimekuma_status_page.test",
						tfjsonpath.New("analytics_script_url"),
						knownvalue.StringExact(scriptURL),
					),
				},
			},
			// The same configuration must produce an empty plan. analytics_script_url
			// round trips through stringOrNullPreserveEmpty, the helper family behind the
			// earlier perpetual diffs on this resource.
			{
				Config:             testAccStatusPageResourceConfigWithRybbit(slug, title, siteID, scriptURL),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: testAccStatusPageResourceConfigWithRybbit(slug, titleUpdated, siteIDUpdated, scriptURLUpdated),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(
						"uptimekuma_status_page.test",
						tfjsonpath.New("title"),
						knownvalue.StringExact(titleUpdated),
					),
					statecheck.ExpectKnownValue(
						"uptimekuma_status_page.test",
						tfjsonpath.New("analytics_id"),
						knownvalue.StringExact(siteIDUpdated),
					),
					statecheck.ExpectKnownValue(
						"uptimekuma_status_page.test",
						tfjsonpath.New("analytics_script_url"),
						knownvalue.StringExact(scriptURLUpdated),
					),
				},
			},
			// Dropping the analytics attributes has to clear them on the server, or the
			// status page keeps serving a tracking snippet the configuration no longer asks
			// for.
			{
				Config: testAccStatusPageResourceConfigMinimal(slug, titleUpdated),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(
						"uptimekuma_status_page.test",
						tfjsonpath.New("analytics_type"),
						knownvalue.Null(),
					),
					statecheck.ExpectKnownValue(
						"uptimekuma_status_page.test",
						tfjsonpath.New("analytics_id"),
						knownvalue.Null(),
					),
					statecheck.ExpectKnownValue(
						"uptimekuma_status_page.test",
						tfjsonpath.New("analytics_script_url"),
						knownvalue.Null(),
					),
				},
			},
		},
	})
}

func testAccStatusPageResourceConfigWithGoogleAnalytics(slug string, title string) string {
	return providerConfig() + fmt.Sprintf(`
resource "uptimekuma_status_page" "test" {
  slug           = %[1]q
  title          = %[2]q
  analytics_type = "google"
  analytics_id   = "G-RYBBITSWAP"
}
`, slug, title)
}

func testAccStatusPageResourceConfigWithRybbit(slug string, title string, siteID string, scriptURL string) string {
	return providerConfig() + fmt.Sprintf(`
resource "uptimekuma_status_page" "test" {
  slug                 = %[1]q
  title                = %[2]q
  analytics_type       = "rybbit"
  analytics_id         = %[3]q
  analytics_script_url = %[4]q
}
`, slug, title, siteID, scriptURL)
}

func TestAccStatusPageResourceWithDeprecatedGoogleAnalyticsID(t *testing.T) {
	slug := acctest.RandomWithPrefix("test-ga-compat")
	title := "GA Compat Status Page"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccStatusPageResourceConfigWithDeprecatedGA(slug, title),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(
						"uptimekuma_status_page.test",
						tfjsonpath.New("google_analytics_id"),
						knownvalue.StringExact("UA-123456-1"),
					),
					statecheck.ExpectKnownValue(
						"uptimekuma_status_page.test",
						tfjsonpath.New("analytics_type"),
						knownvalue.Null(),
					),
					statecheck.ExpectKnownValue(
						"uptimekuma_status_page.test",
						tfjsonpath.New("analytics_id"),
						knownvalue.Null(),
					),
				},
			},
		},
	})
}

func testAccStatusPageResourceConfigWithDeprecatedGA(slug string, title string) string {
	return providerConfig() + fmt.Sprintf(`
resource "uptimekuma_status_page" "test" {
  slug                = %[1]q
  title               = %[2]q
  google_analytics_id = "UA-123456-1"
}
`, slug, title)
}

func TestAccStatusPageResourceWithIcon(t *testing.T) {
	slug := acctest.RandomWithPrefix("test-icon")
	title := "Status Page with Icon"
	titleUpdated := "Updated Status Page with Icon"

	// 1x1 pixel transparent PNG as data URI.
	icon := "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAAC0lEQVQIHWNgAAIABAABAN4TIQAAAABJRU5ErkJggg=="

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:             testAccStatusPageResourceConfigWithIcon(slug, title, icon),
				ExpectNonEmptyPlan: false,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(
						"uptimekuma_status_page.test",
						tfjsonpath.New("slug"),
						knownvalue.StringExact(slug),
					),
					statecheck.ExpectKnownValue(
						"uptimekuma_status_page.test",
						tfjsonpath.New("title"),
						knownvalue.StringExact(title),
					),
					statecheck.ExpectKnownValue(
						"uptimekuma_status_page.test",
						tfjsonpath.New("icon"),
						knownvalue.StringExact(icon),
					),
				},
			},
			{
				Config:             testAccStatusPageResourceConfigWithIcon(slug, titleUpdated, icon),
				ExpectNonEmptyPlan: false,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(
						"uptimekuma_status_page.test",
						tfjsonpath.New("title"),
						knownvalue.StringExact(titleUpdated),
					),
					statecheck.ExpectKnownValue(
						"uptimekuma_status_page.test",
						tfjsonpath.New("icon"),
						knownvalue.StringExact(icon),
					),
				},
			},
		},
	})
}

func testAccStatusPageResourceConfigWithIcon(slug string, title string, icon string) string {
	return providerConfig() + fmt.Sprintf(`
resource "uptimekuma_status_page" "test" {
  slug  = %[1]q
  title = %[2]q
  icon  = %[3]q
}
`, slug, title, icon)
}

func TestAccStatusPageResourceWithIconPath(t *testing.T) {
	slug := acctest.RandomWithPrefix("test-icon-path")
	title := "Status Page with Icon Path"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:             testAccStatusPageResourceConfigWithIcon(slug, title, "/icon.svg"),
				ExpectNonEmptyPlan: false,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(
						"uptimekuma_status_page.test",
						tfjsonpath.New("icon"),
						knownvalue.StringExact("/icon.svg"),
					),
				},
			},
		},
	})
}

func TestAccStatusPageResourceWithMonitors(t *testing.T) {
	slug := acctest.RandomWithPrefix("test-monitors")
	title := "Status Page with Monitors"
	monitorName := acctest.RandomWithPrefix("test-monitor")

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccStatusPageResourceConfigWithMonitors(
					slug, title, monitorName, "https://example.com/",
				),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(
						"uptimekuma_status_page.test",
						tfjsonpath.New("slug"),
						knownvalue.StringExact(slug),
					),
					statecheck.ExpectKnownValue(
						"uptimekuma_status_page.test",
						tfjsonpath.New("title"),
						knownvalue.StringExact(title),
					),
					statecheck.ExpectKnownValue(
						"uptimekuma_status_page.test",
						tfjsonpath.New("public_group_list").AtSliceIndex(0).AtMapKey("monitor_list").
							AtSliceIndex(0).AtMapKey("send_url"),
						knownvalue.Bool(true),
					),
					statecheck.ExpectKnownValue(
						"uptimekuma_status_page.test",
						tfjsonpath.New("public_group_list").AtSliceIndex(0).AtMapKey("monitor_list").
							AtSliceIndex(0).AtMapKey("url"),
						knownvalue.StringExact("https://example.com/"),
					),
				},
			},
			{
				// Update the custom url on an already-created status page to
				// exercise the Update code path (as opposed to Create).
				Config: testAccStatusPageResourceConfigWithMonitors(
					slug, title, monitorName, "https://example.com/v2",
				),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(
						"uptimekuma_status_page.test",
						tfjsonpath.New("public_group_list").AtSliceIndex(0).AtMapKey("monitor_list").
							AtSliceIndex(0).AtMapKey("url"),
						knownvalue.StringExact("https://example.com/v2"),
					),
				},
			},
		},
	})
}

func testAccStatusPageResourceConfigWithMonitors(slug string, title string, monitorName string, url string) string {
	return providerConfig() + fmt.Sprintf(`
resource "uptimekuma_monitor_http" "test" {
  name = %[3]q
  url  = "https://example.com/healthz"
}

resource "uptimekuma_status_page" "test" {
  slug      = %[1]q
  title     = %[2]q
  published = true

  public_group_list = [
    {
      name   = "Production Services"
      weight = 1
      monitor_list = [
        {
          id       = uptimekuma_monitor_http.test.id
          send_url = true
          url      = %[4]q
        }
      ]
    }
  ]
}
`, slug, title, monitorName, url)
}

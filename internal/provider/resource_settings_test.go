package provider

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"

	kuma "github.com/breml/go-uptime-kuma-client"
)

func TestAccSettingsResource(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:             testAccSettingsResourceConfig("Europe/Berlin", 30),
				ExpectNonEmptyPlan: false,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(
						"uptimekuma_settings.test",
						tfjsonpath.New("id"),
						knownvalue.StringExact("settings"),
					),
					statecheck.ExpectKnownValue(
						"uptimekuma_settings.test",
						tfjsonpath.New("server_timezone"),
						knownvalue.StringExact("Europe/Berlin"),
					),
					statecheck.ExpectKnownValue(
						"uptimekuma_settings.test",
						tfjsonpath.New("keep_data_period_days"),
						knownvalue.Int64Exact(30),
					),
				},
			},
			{
				Config:             testAccSettingsResourceConfig("America/New_York", 7),
				ExpectNonEmptyPlan: false,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(
						"uptimekuma_settings.test",
						tfjsonpath.New("server_timezone"),
						knownvalue.StringExact("America/New_York"),
					),
					statecheck.ExpectKnownValue(
						"uptimekuma_settings.test",
						tfjsonpath.New("keep_data_period_days"),
						knownvalue.Int64Exact(7),
					),
				},
			},
			{
				ResourceName:      "uptimekuma_settings.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
			// Reset to defaults so subsequent tests see a clean baseline.
			{
				Config: testAccSettingsResourceConfigDefaults(),
			},
		},
	})
}

func testAccSettingsResourceConfig(timezone string, keepDays int) string {
	return providerConfig() + fmt.Sprintf(`
resource "uptimekuma_settings" "test" {
  server_timezone       = %[1]q
  keep_data_period_days = %[2]d
}
`, timezone, keepDays)
}

func TestAccSettingsResourceAllFields(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:             testAccSettingsResourceConfigAllFields(),
				ExpectNonEmptyPlan: false,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(
						"uptimekuma_settings.test",
						tfjsonpath.New("server_timezone"),
						knownvalue.StringExact("UTC"),
					),
					statecheck.ExpectKnownValue(
						"uptimekuma_settings.test",
						tfjsonpath.New("keep_data_period_days"),
						knownvalue.Int64Exact(14),
					),
					statecheck.ExpectKnownValue(
						"uptimekuma_settings.test",
						tfjsonpath.New("check_update"),
						knownvalue.Bool(false),
					),
					statecheck.ExpectKnownValue(
						"uptimekuma_settings.test",
						tfjsonpath.New("search_engine_index"),
						knownvalue.Bool(false),
					),
					statecheck.ExpectKnownValue(
						"uptimekuma_settings.test",
						tfjsonpath.New("entry_page"),
						knownvalue.StringExact("dashboard"),
					),
					statecheck.ExpectKnownValue(
						"uptimekuma_settings.test",
						tfjsonpath.New("nscd"),
						knownvalue.Bool(true),
					),
					statecheck.ExpectKnownValue(
						"uptimekuma_settings.test",
						tfjsonpath.New("tls_expiry_notify_days"),
						knownvalue.ListExact([]knownvalue.Check{
							knownvalue.Int64Exact(7),
							knownvalue.Int64Exact(14),
							knownvalue.Int64Exact(21),
						}),
					),
					statecheck.ExpectKnownValue(
						"uptimekuma_settings.test",
						tfjsonpath.New("trust_proxy"),
						knownvalue.Bool(false),
					),
				},
			},
			// Reset to defaults so subsequent tests see a clean baseline.
			{
				Config: testAccSettingsResourceConfigDefaults(),
			},
		},
	})
}

func testAccSettingsResourceConfigDefaults() string {
	return providerConfig() + `
resource "uptimekuma_settings" "test" {
  server_timezone        = "UTC"
  keep_data_period_days  = 180
  check_update           = true
  search_engine_index    = true
  entry_page             = "dashboard"
  nscd                   = false
  tls_expiry_notify_days = [7, 14, 21]
  trust_proxy            = false
  primary_base_url       = ""
  steam_api_key          = ""
  chrome_executable      = ""
}
`
}

func testAccSettingsResourceConfigAllFields() string {
	return providerConfig() + `
resource "uptimekuma_settings" "test" {
  server_timezone        = "UTC"
  keep_data_period_days  = 14
  check_update           = false
  search_engine_index    = false
  entry_page             = "dashboard"
  nscd                   = true
  tls_expiry_notify_days = [7, 14, 21]
  trust_proxy            = false
}
`
}

// TestAccSettingsResourceWriteOnly runs non-parallel like every settings test, because settings
// are a singleton. It starts from a stored steam_api_key, which the write-only steps must drop
// from state, and ends by removing the write-only pair, after which Read refreshes the key from
// the server again. The last step clears the key, as destroying the resource leaves the server
// settings as they are.
func TestAccSettingsResourceWriteOnly(t *testing.T) {
	testCase := testAccWriteOnlyTestCase(t, writeOnlyTestCase{
		addr:      "uptimekuma_settings.test",
		attrs:     []string{"steam_api_key"},
		singleton: true,
		config: func(secret string, version string) string {
			return providerConfig() + fmt.Sprintf(`
resource "uptimekuma_settings" "test" {
%s}
`, writeOnlyAttrLines(secret, version, "steam_api_key"))
		},
		serverSecrets: func(ctx context.Context, kumaClient *kuma.Client, _ int64) (map[string]string, error) {
			s, err := kumaClient.GetSettings(ctx)
			if err != nil {
				return nil, fmt.Errorf("get settings: %w", err)
			}

			return map[string]string{"steam_api_key": s.SteamAPIKey}, nil
		},
	})

	testCase.Steps = append([]resource.TestStep{{
		Config: providerConfig() + `
resource "uptimekuma_settings" "test" {
  steam_api_key = "stored"
}
`,
		ConfigStateChecks: []statecheck.StateCheck{
			statecheck.ExpectKnownValue("uptimekuma_settings.test", tfjsonpath.New("steam_api_key"),
				knownvalue.StringExact("stored")),
		},
	}}, testCase.Steps...)

	testCase.Steps = append(testCase.Steps, resource.TestStep{
		Config: providerConfig() + `
resource "uptimekuma_settings" "test" {}
`,
		ConfigStateChecks: []statecheck.StateCheck{
			statecheck.ExpectKnownValue("uptimekuma_settings.test", tfjsonpath.New("steam_api_key"),
				knownvalue.StringExact(writeOnlyTestSecret("steam_api_key", "second"))),
		},
	}, resource.TestStep{
		Config: providerConfig() + `
resource "uptimekuma_settings" "test" {
  steam_api_key = ""
}
`,
		ConfigStateChecks: []statecheck.StateCheck{
			statecheck.ExpectKnownValue("uptimekuma_settings.test", tfjsonpath.New("steam_api_key"),
				knownvalue.StringExact("")),
		},
	})

	resource.Test(t, testCase)
}

// TestAccSettingsResourceKuma3 covers the settings only Uptime Kuma 3.x knows.
// It runs non-parallel like every settings test and ends with both turned off,
// which behaves like the server's default.
func TestAccSettingsResourceKuma3(t *testing.T) {
	testAccSkipBelowKumaMajor(t, 3)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccSettingsResourceConfigKuma3(true, true),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue("uptimekuma_settings.test",
						tfjsonpath.New("prometheus_api_enabled"), knownvalue.Bool(true)),
					statecheck.ExpectKnownValue("uptimekuma_settings.test",
						tfjsonpath.New("api_enabled"), knownvalue.Bool(true)),
				},
			},
			{
				Config: testAccSettingsResourceConfigKuma3(true, false),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue("uptimekuma_settings.test",
						tfjsonpath.New("prometheus_api_enabled"), knownvalue.Bool(true)),
					statecheck.ExpectKnownValue("uptimekuma_settings.test",
						tfjsonpath.New("api_enabled"), knownvalue.Bool(false)),
					statecheck.ExpectKnownValue("data.uptimekuma_settings.test",
						tfjsonpath.New("prometheus_api_enabled"), knownvalue.Bool(true)),
					statecheck.ExpectKnownValue("data.uptimekuma_settings.test",
						tfjsonpath.New("api_enabled"), knownvalue.Bool(false)),
				},
			},
			{
				ResourceName:      "uptimekuma_settings.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				// Changing another setting while leaving both out of the
				// configuration must keep what the server has.
				Config: providerConfig() + `
resource "uptimekuma_settings" "test" {
  nscd = true
}
`,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue("uptimekuma_settings.test",
						tfjsonpath.New("prometheus_api_enabled"), knownvalue.Bool(true)),
					statecheck.ExpectKnownValue("uptimekuma_settings.test",
						tfjsonpath.New("api_enabled"), knownvalue.Bool(false)),
				},
				Check: testAccCheckServerKuma3Settings(new(true), new(false)),
			},
			{
				Config: providerConfig() + `
resource "uptimekuma_settings" "test" {
  nscd                   = false
  prometheus_api_enabled = false
  api_enabled            = true
}
`,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue("uptimekuma_settings.test",
						tfjsonpath.New("prometheus_api_enabled"), knownvalue.Bool(false)),
					statecheck.ExpectKnownValue("uptimekuma_settings.test",
						tfjsonpath.New("api_enabled"), knownvalue.Bool(true)),
				},
				Check: testAccCheckServerKuma3Settings(new(false), new(true)),
			},
			{
				Config: testAccSettingsResourceConfigKuma3(false, false),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue("uptimekuma_settings.test",
						tfjsonpath.New("prometheus_api_enabled"), knownvalue.Bool(false)),
					statecheck.ExpectKnownValue("uptimekuma_settings.test",
						tfjsonpath.New("api_enabled"), knownvalue.Bool(false)),
				},
			},
		},
	})
}

func testAccSettingsResourceConfigKuma3(prometheusAPIEnabled bool, apiEnabled bool) string {
	return providerConfig() + fmt.Sprintf(`
resource "uptimekuma_settings" "test" {
  prometheus_api_enabled = %[1]t
  api_enabled            = %[2]t
}

data "uptimekuma_settings" "test" {
  depends_on = [uptimekuma_settings.test]
}
`, prometheusAPIEnabled, apiEnabled)
}

// testAccCheckServerKuma3Settings checks the 3.x-only settings on the server
// itself, through the out-of-band client. Nil stands for a setting the server
// does not have stored.
func testAccCheckServerKuma3Settings(prometheusAPIEnabled *bool, apiEnabled *bool) resource.TestCheckFunc {
	return func(*terraform.State) error {
		s, err := outOfBandClient.GetSettings(context.Background())
		if err != nil {
			return fmt.Errorf("get settings: %w", err)
		}

		for _, field := range []struct {
			name      string
			got, want *bool
		}{
			{name: "prometheusApiEnabled", got: s.PrometheusAPIEnabled, want: prometheusAPIEnabled},
			{name: "apiEnabled", got: s.APIEnabled, want: apiEnabled},
		} {
			if (field.got == nil) != (field.want == nil) || (field.got != nil && *field.got != *field.want) {
				return fmt.Errorf("server setting %s: expected %s, got %s",
					field.name, formatBoolPointer(field.want), formatBoolPointer(field.got))
			}
		}

		return nil
	}
}

func formatBoolPointer(b *bool) string {
	if b == nil {
		return "unset"
	}

	return strconv.FormatBool(*b)
}

// TestAccSettingsResourceKuma3FieldsOnKuma2 pins that a 2.x server, which does
// not know the 3.x-only settings, reads them back as null, and that the
// provider refuses a configured value rather than letting the server store an
// unknown key: at plan time, and at apply time for a value unknown at plan
// time.
func TestAccSettingsResourceKuma3FieldsOnKuma2(t *testing.T) {
	testAccSkipFromKumaMajor(t, 3)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckServerKuma3Settings(nil, nil),
		Steps: []resource.TestStep{
			{
				Config: providerConfig() + `
resource "uptimekuma_settings" "test" {
  prometheus_api_enabled = true
}
`,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`prometheus_api_enabled needs Uptime Kuma 3\.0 or later`),
			},
			{
				// terraform_data keeps the value unknown until apply, so it
				// passes the plan and reaches the check in Create.
				Config: providerConfig() + `
resource "terraform_data" "enabled" {
  input = true
}

resource "uptimekuma_settings" "test" {
  prometheus_api_enabled = terraform_data.enabled.output
}
`,
				ExpectError: regexp.MustCompile(`prometheus_api_enabled needs Uptime Kuma 3\.0 or later`),
			},
			{
				Config: providerConfig() + `
resource "uptimekuma_settings" "test" {}

data "uptimekuma_settings" "test" {
  depends_on = [uptimekuma_settings.test]
}
`,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue("uptimekuma_settings.test",
						tfjsonpath.New("prometheus_api_enabled"), knownvalue.Null()),
					statecheck.ExpectKnownValue("uptimekuma_settings.test",
						tfjsonpath.New("api_enabled"), knownvalue.Null()),
					statecheck.ExpectKnownValue("data.uptimekuma_settings.test",
						tfjsonpath.New("prometheus_api_enabled"), knownvalue.Null()),
					statecheck.ExpectKnownValue("data.uptimekuma_settings.test",
						tfjsonpath.New("api_enabled"), knownvalue.Null()),
				},
				Check: testAccCheckServerKuma3Settings(nil, nil),
			},
			{
				Config: providerConfig() + `
resource "uptimekuma_settings" "test" {
  api_enabled = false
}
`,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`api_enabled needs Uptime Kuma 3\.0 or later`),
			},
		},
	})
}

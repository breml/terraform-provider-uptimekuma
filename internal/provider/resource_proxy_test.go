package provider

import (
	"context"
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"

	kuma "github.com/breml/go-uptime-kuma-client"
	"github.com/breml/go-uptime-kuma-client/monitor"
)

func TestAccProxyResource(t *testing.T) {
	host := "proxy.example.com"
	hostUpdated := "proxy-updated.example.com"
	port := "8080"
	portUpdated := "3128"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:             testAccProxyResourceConfig(host, port, "http"),
				ExpectNonEmptyPlan: false,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(
						"uptimekuma_proxy.test",
						tfjsonpath.New("host"),
						knownvalue.StringExact(host),
					),
					statecheck.ExpectKnownValue(
						"uptimekuma_proxy.test",
						tfjsonpath.New("port"),
						knownvalue.Int64Exact(8080),
					),
					statecheck.ExpectKnownValue(
						"uptimekuma_proxy.test",
						tfjsonpath.New("protocol"),
						knownvalue.StringExact("http"),
					),
					statecheck.ExpectKnownValue(
						"uptimekuma_proxy.test",
						tfjsonpath.New("active"),
						knownvalue.Bool(true),
					),
					statecheck.ExpectKnownValue(
						"uptimekuma_proxy.test",
						tfjsonpath.New("default"),
						knownvalue.Bool(false),
					),
					statecheck.ExpectKnownValue(
						"uptimekuma_proxy.test",
						tfjsonpath.New("auth"),
						knownvalue.Bool(false),
					),
				},
			},
			{
				Config:             testAccProxyResourceConfig(hostUpdated, portUpdated, "https"),
				ExpectNonEmptyPlan: false,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(
						"uptimekuma_proxy.test",
						tfjsonpath.New("host"),
						knownvalue.StringExact(hostUpdated),
					),
					statecheck.ExpectKnownValue(
						"uptimekuma_proxy.test",
						tfjsonpath.New("port"),
						knownvalue.Int64Exact(3128),
					),
					statecheck.ExpectKnownValue(
						"uptimekuma_proxy.test",
						tfjsonpath.New("protocol"),
						knownvalue.StringExact("https"),
					),
					statecheck.ExpectKnownValue(
						"uptimekuma_proxy.test",
						tfjsonpath.New("active"),
						knownvalue.Bool(true),
					),
				},
			},
			{
				ResourceName:      "uptimekuma_proxy.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func TestAccProxyResourceWithAuth(t *testing.T) {
	host := "proxy.example.com"
	port := "8080"
	username := "testuser"
	password := "testpass"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:             testAccProxyResourceConfigWithAuth(host, port, "socks5", username, password),
				ExpectNonEmptyPlan: false,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(
						"uptimekuma_proxy.test",
						tfjsonpath.New("host"),
						knownvalue.StringExact(host),
					),
					statecheck.ExpectKnownValue(
						"uptimekuma_proxy.test",
						tfjsonpath.New("port"),
						knownvalue.Int64Exact(8080),
					),
					statecheck.ExpectKnownValue(
						"uptimekuma_proxy.test",
						tfjsonpath.New("protocol"),
						knownvalue.StringExact("socks5"),
					),
					statecheck.ExpectKnownValue("uptimekuma_proxy.test", tfjsonpath.New("auth"), knownvalue.Bool(true)),
					statecheck.ExpectKnownValue(
						"uptimekuma_proxy.test",
						tfjsonpath.New("username"),
						knownvalue.StringExact(username),
					),
				},
			},
			// Read does not refresh the password, so an import leaves it unset.
			{
				ResourceName:            "uptimekuma_proxy.test",
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"password"},
			},
		},
	})
}

func TestAccProxyResourceAuthToggle(t *testing.T) {
	host := "proxy.example.com"
	port := "8080"
	username := "testuser"
	password := "testpass"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:             testAccProxyResourceConfigWithAuth(host, port, "http", username, password),
				ExpectNonEmptyPlan: false,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue("uptimekuma_proxy.test", tfjsonpath.New("auth"), knownvalue.Bool(true)),
					statecheck.ExpectKnownValue(
						"uptimekuma_proxy.test",
						tfjsonpath.New("username"),
						knownvalue.StringExact(username),
					),
				},
			},
			{
				Config:             testAccProxyResourceConfig(host, port, "http"),
				ExpectNonEmptyPlan: false,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(
						"uptimekuma_proxy.test",
						tfjsonpath.New("auth"),
						knownvalue.Bool(false),
					),
					statecheck.ExpectKnownValue("uptimekuma_proxy.test", tfjsonpath.New("username"), knownvalue.Null()),
					statecheck.ExpectKnownValue("uptimekuma_proxy.test", tfjsonpath.New("password"), knownvalue.Null()),
				},
			},
		},
	})
}

func TestAccProxyResourceWithDefault(t *testing.T) {
	host := "proxy.example.com"
	port := "8080"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:             testAccProxyResourceConfigWithDefault(host, port, "http"),
				ExpectNonEmptyPlan: false,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(
						"uptimekuma_proxy.test",
						tfjsonpath.New("host"),
						knownvalue.StringExact(host),
					),
					statecheck.ExpectKnownValue(
						"uptimekuma_proxy.test",
						tfjsonpath.New("default"),
						knownvalue.Bool(true),
					),
				},
			},
		},
	})
}

func TestAccProxyResourceDelete(t *testing.T) {
	host := "proxy.example.com"
	port := "8080"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccProxyResourceConfig(host, port, "http"),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(
						"uptimekuma_proxy.test",
						tfjsonpath.New("host"),
						knownvalue.StringExact(host),
					),
				},
			},
			{
				Config:             testAccProxyResourceConfigEmpty(),
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func testAccProxyResourceConfig(host string, port string, protocol string) string {
	return providerConfig() + fmt.Sprintf(`
resource "uptimekuma_proxy" "test" {
  host     = %[1]q
  port     = %[2]s
  protocol = %[3]q
  active   = true
}
`, host, port, protocol)
}

func testAccProxyResourceConfigWithAuth(
	host string,
	port string,
	protocol string,
	username string,
	password string,
) string {
	return providerConfig() + fmt.Sprintf(`
resource "uptimekuma_proxy" "test" {
  host     = %[1]q
  port     = %[2]s
  protocol = %[3]q
  auth     = true
  username = %[4]q
  password = %[5]q
  active   = true
}
`, host, port, protocol, username, password)
}

func testAccProxyResourceConfigWithDefault(host string, port string, protocol string) string {
	return providerConfig() + fmt.Sprintf(`
resource "uptimekuma_proxy" "test" {
  host     = %[1]q
  port     = %[2]s
  protocol = %[3]q
  active   = true
  default  = true
}
`, host, port, protocol)
}

func testAccProxyResourceConfigEmpty() string {
	return providerConfig()
}

// TestAccProxyResourceWriteOnly runs non-parallel like every proxy test, see
// TestAccProxyResource.
func TestAccProxyResourceWriteOnly(t *testing.T) {
	host := acctest.RandomWithPrefix("wo") + ".proxy.example.com"

	resource.Test(t, testAccWriteOnlyTestCase(t, writeOnlyTestCase{
		addr:        "uptimekuma_proxy.test",
		attrs:       []string{"password"},
		importOmits: []string{"password"},
		config: func(secret string, version string) string {
			return providerConfig() + fmt.Sprintf(`
resource "uptimekuma_proxy" "test" {
  host     = %[1]q
  port     = 8080
  protocol = "http"
  auth     = true
  username = "monitor"
  active   = true
%[2]s}
`, host, writeOnlyAttrLines(secret, version, "password"))
		},
		serverSecrets: func(ctx context.Context, kumaClient *kuma.Client, id int64) (map[string]string, error) {
			// GetProxy serves from a cache that nothing waits to refresh after a write.
			err := kumaClient.Resync(ctx)
			if err != nil {
				return nil, fmt.Errorf("resync out-of-band client: %w", err)
			}

			p, err := kumaClient.GetProxy(ctx, id)
			if err != nil {
				return nil, fmt.Errorf("get proxy %d: %w", id, err)
			}

			return map[string]string{"password": p.Password}, nil
		},
	}))
}

const (
	proxyApplyExistingMonitorAddr = "uptimekuma_monitor_http.test"
	proxyApplyExistingProxyAddr   = "uptimekuma_proxy.test"
)

// TestAccProxyResourceApplyExisting verifies that apply_existing acts as a
// one-time action: the provider sends applyExisting only on create and on a
// false to true change, so Uptime Kuma sets the proxy on every monitor then,
// but not on other updates. It runs non-parallel like every proxy test, see
// TestAccProxyResource.
func TestAccProxyResourceApplyExisting(t *testing.T) {
	name := acctest.RandomWithPrefix("ProxyApplyExisting")
	host := name + ".proxy.example.com"
	kumaClient := testAccOutOfBandClient(t)

	applyExisting := func(want bool) statecheck.StateCheck {
		return statecheck.ExpectKnownValue(
			proxyApplyExistingProxyAddr,
			tfjsonpath.New("apply_existing"),
			knownvalue.Bool(want),
		)
	}

	// Every change after create must be an in-place update: a replacement would
	// set the new proxy on create and mask a wrong re-apply.
	expectUpdate := resource.ConfigPlanChecks{
		PreApply: []plancheck.PlanCheck{
			plancheck.ExpectResourceAction(proxyApplyExistingProxyAddr, plancheck.ResourceActionUpdate),
		},
	}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				// Create sets the proxy on the existing monitor. The implicit
				// post-apply plan check proves that Read keeps true.
				Config:            testAccProxyApplyExistingConfig(name, host, 8080, true),
				ConfigStateChecks: []statecheck.StateCheck{applyExisting(true)},
				Check: resource.ComposeAggregateTestCheckFunc(
					testAccCheckMonitorProxy(t, kumaClient, true),
					testAccClearMonitorProxy(t, kumaClient),
				),
			},
			{
				// An unrelated update must not set the proxy again.
				Config:            testAccProxyApplyExistingConfig(name, host, 3128, true),
				ConfigPlanChecks:  expectUpdate,
				ConfigStateChecks: []statecheck.StateCheck{applyExisting(true)},
				Check:             testAccCheckMonitorProxy(t, kumaClient, false),
			},
			{
				Config:            testAccProxyApplyExistingConfig(name, host, 3128, false),
				ConfigPlanChecks:  expectUpdate,
				ConfigStateChecks: []statecheck.StateCheck{applyExisting(false)},
				Check:             testAccCheckMonitorProxy(t, kumaClient, false),
			},
			{
				// A false to true change sets it again.
				Config:            testAccProxyApplyExistingConfig(name, host, 3128, true),
				ConfigPlanChecks:  expectUpdate,
				ConfigStateChecks: []statecheck.StateCheck{applyExisting(true)},
				Check:             testAccCheckMonitorProxy(t, kumaClient, true),
			},
			{
				// Import leaves apply_existing null and Read falls back to false,
				// while the pre-import state holds true, so the attribute is
				// excluded from the verify and checked explicitly instead.
				ResourceName:            proxyApplyExistingProxyAddr,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"apply_existing"},
				ImportStateCheck:        testAccCheckImportedApplyExistingFalse,
			},
		},
	})
}

// testAccProxyApplyExistingConfig returns an HTTP monitor and a proxy created
// after it. The monitor ignores proxy_id, since apply_existing and the test set
// and clear the proxy out of band. It is paused, so it never sends a request.
func testAccProxyApplyExistingConfig(name string, host string, port int, applyExisting bool) string {
	return providerConfig() + fmt.Sprintf(`
resource "uptimekuma_monitor_http" "test" {
  name   = %[1]q
  url    = "https://example.com"
  active = false

  lifecycle {
    ignore_changes = [proxy_id]
  }
}

resource "uptimekuma_proxy" "test" {
  host           = %[2]q
  port           = %[3]d
  protocol       = "http"
  active         = true
  apply_existing = %[4]t

  depends_on = [uptimekuma_monitor_http.test]
}
`, name, host, port, applyExisting)
}

// testAccCheckMonitorProxy asserts whether Uptime Kuma has the test proxy set
// on the test monitor.
//
//revive:disable-next-line:flag-parameter // want is the expected outcome, not a control flag.
func testAccCheckMonitorProxy(t *testing.T, kumaClient *kuma.Client, want bool) resource.TestCheckFunc {
	t.Helper()

	return func(s *terraform.State) error {
		monitorID, err := testAccStateID(s, proxyApplyExistingMonitorAddr)
		if err != nil {
			return err
		}

		proxyID, err := testAccStateID(s, proxyApplyExistingProxyAddr)
		if err != nil {
			return err
		}

		var httpMonitor monitor.HTTP

		err = kumaClient.GetMonitorAs(t.Context(), monitorID, &httpMonitor)
		if err != nil {
			return fmt.Errorf("get monitor %d: %w", monitorID, err)
		}

		got := httpMonitor.ProxyID != nil && *httpMonitor.ProxyID == proxyID
		if got != want {
			return fmt.Errorf(
				"proxy %d set on monitor %d is %t, want %t (proxy_id: %v)",
				proxyID, monitorID, got, want, httpMonitor.ProxyID,
			)
		}

		return nil
	}
}

// testAccClearMonitorProxy clears the proxy of the test monitor out of band, as
// a user would to let one monitor connect directly.
func testAccClearMonitorProxy(t *testing.T, kumaClient *kuma.Client) resource.TestCheckFunc {
	t.Helper()

	return func(s *terraform.State) error {
		monitorID, err := testAccStateID(s, proxyApplyExistingMonitorAddr)
		if err != nil {
			return err
		}

		var httpMonitor monitor.HTTP

		err = kumaClient.GetMonitorAs(t.Context(), monitorID, &httpMonitor)
		if err != nil {
			return fmt.Errorf("get monitor %d: %w", monitorID, err)
		}

		httpMonitor.ProxyID = nil

		err = kumaClient.UpdateMonitor(t.Context(), &httpMonitor)
		if err != nil {
			return fmt.Errorf("clear proxy of monitor %d: %w", monitorID, err)
		}

		return nil
	}
}

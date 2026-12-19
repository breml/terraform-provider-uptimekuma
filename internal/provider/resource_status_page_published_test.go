package provider

import (
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"

	"github.com/breml/go-uptime-kuma-client/statuspage"
)

func TestValidateStatusPagePublished(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		value     types.Bool
		wantError bool
	}{
		"null":    {value: types.BoolNull(), wantError: false},
		"unknown": {value: types.BoolUnknown(), wantError: false},
		"true":    {value: types.BoolValue(true), wantError: false},
		"false":   {value: types.BoolValue(false), wantError: true},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			resp := &resource.ValidateConfigResponse{}
			validateStatusPagePublished(&StatusPageResourceModel{Published: tc.value}, resp)

			if got := resp.Diagnostics.HasError(); got != tc.wantError {
				t.Fatalf("HasError() = %t, want %t: %v", got, tc.wantError, resp.Diagnostics)
			}

			if tc.wantError {
				errs := resp.Diagnostics.Errors()
				withPath, ok := errs[0].(diag.DiagnosticWithPath)
				if !ok || !withPath.Path().Equal(path.Root("published")) {
					t.Fatalf("error %v is not attached to the published attribute", errs[0])
				}
			}
		})
	}
}

// TestAccStatusPageResourcePublishedFalseRejected pins that published = false
// fails at plan time: Uptime Kuma serves every status page publicly, so the
// value could never match what Read gets back.
func TestAccStatusPageResourcePublishedFalseRejected(t *testing.T) {
	slug := acctest.RandomWithPrefix("test-unpublished")

	tfresource.ParallelTest(t, tfresource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []tfresource.TestStep{
			{
				Config:      testAccStatusPageResourceConfig(slug, "Unpublished", "Unpublished page", false),
				ExpectError: regexp.MustCompile(`Unsupported published value`),
			},
		},
	})
}

// TestAccStatusPageResourceUpgradeFromPublishedFalse pins the upgrade from
// v0.7.0, whose default stored published = false in state although the server
// holds true: the refresh corrects the state without planning a change.
// It is skipped on Uptime Kuma 3.x, where the client in v0.7.0 has a reconnect
// race; the server handles published the same way on 2.x and 3.x.
func TestAccStatusPageResourceUpgradeFromPublishedFalse(t *testing.T) {
	testAccSkipFromKumaMajor(t, 3)

	slug := acctest.RandomWithPrefix("test-upgrade")
	title := "Upgraded Status Page"

	tfresource.ParallelTest(t, tfresource.TestCase{
		PreCheck: func() { testAccPreCheck(t) },
		Steps: []tfresource.TestStep{
			{
				ExternalProviders: map[string]tfresource.ExternalProvider{
					"uptimekuma": {
						Source:            "breml/uptimekuma",
						VersionConstraint: "0.7.0",
					},
				},
				Config: testAccStatusPageResourceConfig(slug, title, "Upgrade test", false),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(
						"uptimekuma_status_page.test", tfjsonpath.New("published"), knownvalue.Bool(false),
					),
				},
			},
			{
				ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
				Config:                   testAccStatusPageResourceConfigWithoutPublished(slug, title, "Upgrade test"),
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(
						"uptimekuma_status_page.test", tfjsonpath.New("published"), knownvalue.Bool(true),
					),
				},
			},
		},
	})
}

// TestAccStatusPageResourceReadsDisplayFlags verifies that show_tags,
// show_powered_by and show_certificate_expiry are read back from the server,
// so a change made outside Terraform shows up in the plan and is reverted.
func TestAccStatusPageResourceReadsDisplayFlags(t *testing.T) {
	slug := acctest.RandomWithPrefix("test-flags")
	title := "Display Flags Status Page"
	config := testAccStatusPageResourceConfigMinimal(slug, title)

	flagChecks := func(showTags bool, showPoweredBy bool, showCertificateExpiry bool) []statecheck.StateCheck {
		return []statecheck.StateCheck{
			statecheck.ExpectKnownValue(
				"uptimekuma_status_page.test", tfjsonpath.New("show_tags"), knownvalue.Bool(showTags),
			),
			statecheck.ExpectKnownValue(
				"uptimekuma_status_page.test", tfjsonpath.New("show_powered_by"), knownvalue.Bool(showPoweredBy),
			),
			statecheck.ExpectKnownValue(
				"uptimekuma_status_page.test",
				tfjsonpath.New("show_certificate_expiry"),
				knownvalue.Bool(showCertificateExpiry),
			),
		}
	}

	tfresource.ParallelTest(t, tfresource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []tfresource.TestStep{
			{
				Config:            config,
				ConfigStateChecks: flagChecks(false, true, false),
			},
			{
				// Each flag must come back flipped from the server on its own: an
				// Update plan alone would show up as soon as any one of them drifted.
				PreConfig:          func() { testAccFlipStatusPageDisplayFlags(t, slug) },
				RefreshState:       true,
				ExpectNonEmptyPlan: true,
				Check: tfresource.ComposeAggregateTestCheckFunc(
					tfresource.TestCheckResourceAttr("uptimekuma_status_page.test", "show_tags", "true"),
					tfresource.TestCheckResourceAttr("uptimekuma_status_page.test", "show_powered_by", "false"),
					tfresource.TestCheckResourceAttr("uptimekuma_status_page.test", "show_certificate_expiry", "true"),
				),
			},
			{
				Config: config,
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("uptimekuma_status_page.test", plancheck.ResourceActionUpdate),
					},
				},
				ConfigStateChecks: flagChecks(false, true, false),
			},
		},
	})
}

// testAccFlipStatusPageDisplayFlags inverts the three display flags of the
// status page out of band, the way an edit in the Uptime Kuma UI would.
func testAccFlipStatusPageDisplayFlags(t *testing.T, slug string) {
	t.Helper()

	sp, err := outOfBandClient.GetStatusPage(t.Context(), slug)
	if err != nil {
		t.Fatalf("get status page %s: %v", slug, err)
	}

	sp.ShowTags = !sp.ShowTags
	sp.ShowPoweredBy = !sp.ShowPoweredBy
	sp.ShowCertificateExpiry = !sp.ShowCertificateExpiry

	// The page has no domains or groups; send empty lists rather than null,
	// as buildStatusPageFromModel does.
	if sp.DomainNameList == nil {
		sp.DomainNameList = []string{}
	}

	if sp.PublicGroupList == nil {
		sp.PublicGroupList = []statuspage.PublicGroup{}
	}

	_, err = outOfBandClient.SaveStatusPage(t.Context(), sp)
	if err != nil {
		t.Fatalf("save status page %s: %v", slug, err)
	}
}

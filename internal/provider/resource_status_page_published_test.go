package provider

import (
	"regexp"
	"testing"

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
				PreConfig: func() { testAccFlipStatusPageDisplayFlags(t, slug) },
				Config:    config,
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

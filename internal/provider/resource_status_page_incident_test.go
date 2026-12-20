package provider

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"testing"
	"time"

	fwresource "github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-testing/compare"
	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"

	kuma "github.com/breml/go-uptime-kuma-client"
	"github.com/breml/go-uptime-kuma-client/statuspage"
)

const statusPageIncidentAddr = "uptimekuma_status_page_incident.test"

func TestParseStatusPageIncidentImportID(t *testing.T) {
	tests := []struct {
		name     string
		importID string
		wantSlug string
		wantID   int64
		wantErr  bool
	}{
		{name: "valid", importID: "my-status-page/42", wantSlug: "my-status-page", wantID: 42},
		{name: "missing separator", importID: "42", wantErr: true},
		{name: "empty slug", importID: "/42", wantErr: true},
		{name: "empty id", importID: "my-status-page/", wantErr: true},
		{name: "non-numeric id", importID: "my-status-page/abc", wantErr: true},
		{name: "zero id", importID: "my-status-page/0", wantErr: true},
		{name: "negative id", importID: "my-status-page/-1", wantErr: true},
		{name: "extra part", importID: "my-status-page/42/1", wantErr: true},
		{name: "empty", importID: "", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			slug, id, err := parseStatusPageIncidentImportID(tt.importID)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("parseStatusPageIncidentImportID(%q) = %q, %d, want error", tt.importID, slug, id)
				}

				return
			}

			if err != nil {
				t.Fatalf("parseStatusPageIncidentImportID(%q) error: %v", tt.importID, err)
			}

			if slug != tt.wantSlug || id != tt.wantID {
				t.Errorf(
					"parseStatusPageIncidentImportID(%q) = %q, %d, want %q, %d",
					tt.importID, slug, id, tt.wantSlug, tt.wantID,
				)
			}
		})
	}
}

// testAccStatusPageIncidentImportID builds the `<slug>/<id>` import ID of the
// test incident.
func testAccStatusPageIncidentImportID(s *terraform.State) (string, error) {
	rs, ok := s.RootModule().Resources[statusPageIncidentAddr]
	if !ok {
		return "", fmt.Errorf("resource %s not found in state", statusPageIncidentAddr)
	}

	return rs.Primary.Attributes["status_page_slug"] + "/" + rs.Primary.Attributes["id"], nil
}

func testAccStatusPageIncidentImportStep() resource.TestStep {
	return resource.TestStep{
		ResourceName:      statusPageIncidentAddr,
		ImportState:       true,
		ImportStateVerify: true,
		ImportStateIdFunc: testAccStatusPageIncidentImportID,
	}
}

// testAccStatusPageIncidentResourceConfig returns a status page and, unless
// incidentAttrs is empty, an incident on it with the given extra attributes.
func testAccStatusPageIncidentResourceConfig(slug string, incidentAttrs string) string {
	config := providerConfig() + fmt.Sprintf(`
resource "uptimekuma_status_page" "test" {
  slug  = %[1]q
  title = "Test Status Page"
}
`, slug)

	if incidentAttrs == "" {
		return config
	}

	return config + fmt.Sprintf(`
resource "uptimekuma_status_page_incident" "test" {
  status_page_slug = uptimekuma_status_page.test.slug
%[1]s
}
`, incidentAttrs)
}

// checkRFC3339 verifies that a date attribute is an RFC 3339 timestamp.
func checkRFC3339(value string) error {
	_, err := time.Parse(time.RFC3339, value)
	if err != nil {
		return fmt.Errorf("not an RFC 3339 timestamp: %w", err)
	}

	return nil
}

func testAccIncidentAttrs(title string, content string, extra string) string {
	return fmt.Sprintf("  title   = %q\n  content = %q\n%s", title, content, extra)
}

func TestAccStatusPageIncidentResource(t *testing.T) {
	slug := acctest.RandomWithPrefix("test-incident")
	incidentTitle := "Test Incident"
	incidentContent := "This is a test incident"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccStatusPageIncidentResourceConfig(
					slug,
					testAccIncidentAttrs(incidentTitle, incidentContent, ""),
				),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(
						statusPageIncidentAddr,
						tfjsonpath.New("id"),
						knownvalue.Int64Func(func(v int64) error {
							if v <= 0 {
								return fmt.Errorf("id must be positive, got %d", v)
							}

							return nil
						}),
					),
					statecheck.ExpectKnownValue(
						statusPageIncidentAddr,
						tfjsonpath.New("title"),
						knownvalue.StringExact(incidentTitle),
					),
					statecheck.ExpectKnownValue(
						statusPageIncidentAddr,
						tfjsonpath.New("content"),
						knownvalue.StringExact(incidentContent),
					),
					statecheck.ExpectKnownValue(
						statusPageIncidentAddr,
						tfjsonpath.New("style"),
						knownvalue.StringExact("warning"),
					),
					statecheck.ExpectKnownValue(
						statusPageIncidentAddr,
						tfjsonpath.New("pin"),
						knownvalue.Bool(false),
					),
					statecheck.ExpectKnownValue(
						statusPageIncidentAddr,
						tfjsonpath.New("active"),
						knownvalue.Bool(true),
					),
					statecheck.ExpectKnownValue(
						statusPageIncidentAddr,
						tfjsonpath.New("created_date"),
						knownvalue.StringFunc(checkRFC3339),
					),
				},
			},
			// The import reads pin from the server, so this verifies that an
			// incident created with pin = false really is unpinned.
			testAccStatusPageIncidentImportStep(),
		},
	})
}

func TestAccStatusPageIncidentResourceWithStyle(t *testing.T) {
	slug := acctest.RandomWithPrefix("test-incident-style")
	incidentTitle := "Maintenance Window"
	incidentContent := "Scheduled maintenance"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccStatusPageIncidentResourceConfig(
					slug,
					testAccIncidentAttrs(incidentTitle, incidentContent, "  style = \"info\"\n  pin   = true\n"),
				),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(
						statusPageIncidentAddr,
						tfjsonpath.New("style"),
						knownvalue.StringExact("info"),
					),
					statecheck.ExpectKnownValue(
						statusPageIncidentAddr,
						tfjsonpath.New("pin"),
						knownvalue.Bool(true),
					),
				},
			},
			testAccStatusPageIncidentImportStep(),
		},
	})
}

func TestAccStatusPageIncidentResourceUpdate(t *testing.T) {
	slug := acctest.RandomWithPrefix("test-incident-update")
	sameID := statecheck.CompareValue(compare.ValuesSame())

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccStatusPageIncidentResourceConfig(
					slug,
					testAccIncidentAttrs("Initial Incident", "Initial content", "  style = \"info\"\n  pin   = true\n"),
				),
				ConfigStateChecks: []statecheck.StateCheck{
					sameID.AddStateValue(statusPageIncidentAddr, tfjsonpath.New("id")),
				},
			},
			{
				Config: testAccStatusPageIncidentResourceConfig(
					slug,
					testAccIncidentAttrs("Updated Incident", "Updated content", "  style = \"danger\"\n"),
				),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(statusPageIncidentAddr, plancheck.ResourceActionUpdate),
					},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					sameID.AddStateValue(statusPageIncidentAddr, tfjsonpath.New("id")),
					statecheck.ExpectKnownValue(
						statusPageIncidentAddr,
						tfjsonpath.New("title"),
						knownvalue.StringExact("Updated Incident"),
					),
					statecheck.ExpectKnownValue(
						statusPageIncidentAddr,
						tfjsonpath.New("content"),
						knownvalue.StringExact("Updated content"),
					),
					statecheck.ExpectKnownValue(
						statusPageIncidentAddr,
						tfjsonpath.New("style"),
						knownvalue.StringExact("danger"),
					),
					statecheck.ExpectKnownValue(
						statusPageIncidentAddr,
						tfjsonpath.New("pin"),
						knownvalue.Bool(false),
					),
					statecheck.ExpectKnownValue(
						statusPageIncidentAddr,
						tfjsonpath.New("last_updated_date"),
						knownvalue.StringFunc(checkRFC3339),
					),
				},
			},
			testAccStatusPageIncidentImportStep(),
		},
	})
}

func TestAccStatusPageIncidentResourceInvalidStyle(t *testing.T) {
	slug := acctest.RandomWithPrefix("test-incident-invalid")

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccStatusPageIncidentResourceConfig(
					slug,
					testAccIncidentAttrs("Invalid", "Invalid style", "  style = \"critical\"\n"),
				),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`value must be one of`),
			},
		},
	})
}

func TestAccStatusPageIncidentResourceBlankContent(t *testing.T) {
	slug := acctest.RandomWithPrefix("test-incident-blank")

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      testAccStatusPageIncidentResourceConfig(slug, testAccIncidentAttrs("Blank", "  ", "")),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`must not be blank`),
			},
		},
	})
}

// TestAccStatusPageIncidentResourceMany creates more incidents in one apply
// than fit on one page of Uptime Kuma's incident history. Most of them share
// their created second, which makes the history skip some of them; the
// refreshes of the apply and of the plan after it must still succeed.
func TestAccStatusPageIncidentResourceMany(t *testing.T) {
	slug := acctest.RandomWithPrefix("test-incident-many")

	config := testAccStatusPageIncidentResourceConfig(slug, "") + `
resource "uptimekuma_status_page_incident" "many" {
  count            = 12
  status_page_slug = uptimekuma_status_page.test.slug
  title            = "Incident ${count.index}"
  content          = "One of many"
}
`

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: config},
			{
				Config: config,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
		},
	})
}

// testAccStatusPageIncidentID returns the incident ID of the test incident.
func testAccStatusPageIncidentID(s *terraform.State) (int64, error) {
	rs, ok := s.RootModule().Resources[statusPageIncidentAddr]
	if !ok {
		return 0, fmt.Errorf("resource %s not found in state", statusPageIncidentAddr)
	}

	id, err := strconv.ParseInt(rs.Primary.Attributes["id"], 10, 64)
	if err != nil {
		return 0, fmt.Errorf("parse incident id: %w", err)
	}

	return id, nil
}

// TestAccStatusPageIncidentResource_delete verifies that removing the incident
// from the configuration deletes it from the status page, which stays.
func TestAccStatusPageIncidentResource_delete(t *testing.T) {
	slug := acctest.RandomWithPrefix("test-incident-delete")
	kumaClient := testAccOutOfBandClient(t)

	var incidentID int64

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccStatusPageIncidentResourceConfig(
					slug,
					testAccIncidentAttrs("Delete me", "Deleted on destroy", ""),
				),
				Check: func(s *terraform.State) error {
					id, err := testAccStatusPageIncidentID(s)
					incidentID = id

					return err
				},
			},
			{
				Config: testAccStatusPageIncidentResourceConfig(slug, ""),
				Check: func(_ *terraform.State) error {
					ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
					defer cancel()

					_, err := kumaClient.GetIncident(ctx, slug, incidentID)
					if !errors.Is(err, kuma.ErrNotFound) {
						return fmt.Errorf("incident %d still exists or lookup failed: %w", incidentID, err)
					}

					return nil
				},
			},
		},
	})
}

// TestAccStatusPageIncidentResource_disappears verifies that an incident
// deleted outside Terraform is dropped from state and planned for creation.
func TestAccStatusPageIncidentResource_disappears(t *testing.T) {
	slug := acctest.RandomWithPrefix("test-incident-disappears")
	kumaClient := testAccOutOfBandClient(t)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: testAccDisappearsSteps(
			testAccStatusPageIncidentResourceConfig(
				slug,
				testAccIncidentAttrs("Disappearing", "Deleted out of band", ""),
			),
			statusPageIncidentAddr,
			testAccDeleteExternally(t, statusPageIncidentAddr, func(ctx context.Context, id int64) error {
				return kumaClient.DeleteIncident(ctx, slug, id)
			}),
		),
	})
}

// TestAccStatusPageIncidentResource_importMissing verifies that importing an
// incident that does not exist on an existing status page reports it as a
// non-existent remote object. The first step creates the status page, because
// an import step never applies its config: without it the import would only
// exercise a missing status page.
func TestAccStatusPageIncidentResource_importMissing(t *testing.T) {
	slug := acctest.RandomWithPrefix("test-incident-import-missing")

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccStatusPageIncidentResourceConfig(slug, ""),
			},
			{
				Config: testAccStatusPageIncidentResourceConfig(
					slug,
					testAccIncidentAttrs("Missing", "Never created", ""),
				),
				ResourceName:  statusPageIncidentAddr,
				ImportState:   true,
				ImportStateId: slug + "/999999999",
				ExpectError:   regexp.MustCompile(`Cannot import non-existent remote object`),
			},
		},
	})
}

// TestStatusPageIncidentReadRemovesStateWithoutID verifies that Read drops
// state with id = 0, as written by provider versions before the client returned
// the incident ID, with a warning and without asking the server.
func TestStatusPageIncidentReadRemovesStateWithoutID(t *testing.T) {
	ctx := t.Context()
	r := &StatusPageIncidentResource{}

	var schemaResp fwresource.SchemaResponse

	r.Schema(ctx, fwresource.SchemaRequest{}, &schemaResp)

	state := tfsdk.State{Schema: schemaResp.Schema}

	diags := state.Set(ctx, &StatusPageIncidentResourceModel{
		ID:              types.Int64Value(0),
		StatusPageSlug:  types.StringValue("legacy-status"),
		Title:           types.StringValue("Legacy Incident"),
		Content:         types.StringValue("Created by v0.7.0"),
		Style:           types.StringNull(),
		Pin:             types.BoolValue(false),
		Active:          types.BoolNull(),
		CreatedDate:     types.StringNull(),
		LastUpdatedDate: types.StringNull(),
	})
	if diags.HasError() {
		t.Fatalf("set state: %v", diags)
	}

	resp := fwresource.ReadResponse{State: state}

	r.Read(ctx, fwresource.ReadRequest{State: state}, &resp)

	if resp.Diagnostics.HasError() {
		t.Fatalf("want no error, got %v", resp.Diagnostics.Errors())
	}

	if !resp.State.Raw.IsNull() {
		t.Error("want the resource removed from state")
	}

	warnings := resp.Diagnostics.Warnings()
	if len(warnings) != 1 || warnings[0].Summary() != "Incident without ID removed from state" {
		t.Errorf("want one warning about the missing ID, got %v", warnings)
	}
}

// TestAccStatusPageIncidentResourceUpgradeFromV070 pins the upgrade from
// v0.7.0, whose client never returned the incident ID, so its state holds
// id = 0: the refresh removes that state and the incident is created again,
// now with an ID. It is skipped on Uptime Kuma 3.x, where the client in v0.7.0
// has a reconnect race.
func TestAccStatusPageIncidentResourceUpgradeFromV070(t *testing.T) {
	testAccSkipFromKumaMajor(t, 3)

	slug := acctest.RandomWithPrefix("test-incident-upgrade")
	config := testAccStatusPageIncidentResourceConfig(
		slug,
		testAccIncidentAttrs("Legacy Incident", "Created by v0.7.0", ""),
	)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck: func() { testAccPreCheck(t) },
		Steps: []resource.TestStep{
			{
				ExternalProviders: map[string]resource.ExternalProvider{
					"uptimekuma": {
						Source:            "breml/uptimekuma",
						VersionConstraint: "0.7.0",
					},
				},
				Config: config,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(statusPageIncidentAddr, tfjsonpath.New("id"), knownvalue.Int64Exact(0)),
				},
			},
			{
				ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
				Config:                   config,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(statusPageIncidentAddr, plancheck.ResourceActionCreate),
					},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(
						statusPageIncidentAddr,
						tfjsonpath.New("id"),
						knownvalue.Int64Func(func(v int64) error {
							if v <= 0 {
								return fmt.Errorf("id must be positive, got %d", v)
							}

							return nil
						}),
					),
				},
			},
		},
	})
}

// TestAccStatusPageIncidentResource_drift verifies that Read picks up an
// incident edited outside Terraform, so that the next apply reverts the edit.
func TestAccStatusPageIncidentResource_drift(t *testing.T) {
	slug := acctest.RandomWithPrefix("test-incident-drift")
	kumaClient := testAccOutOfBandClient(t)
	config := testAccStatusPageIncidentResourceConfig(
		slug,
		testAccIncidentAttrs("Managed", "Managed content", "  style = \"info\"\n  pin   = true\n"),
	)

	var incidentID int64

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: func(s *terraform.State) error {
					id, err := testAccStatusPageIncidentID(s)
					incidentID = id

					return err
				},
			},
			{
				PreConfig: func() {
					ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
					defer cancel()

					err := kumaClient.EditIncident(ctx, slug, &statuspage.Incident{
						ID:      incidentID,
						Title:   "Changed",
						Content: "Changed content",
						Style:   "danger",
						Pin:     false,
					})
					if err != nil {
						t.Fatalf("edit incident %d out of band: %v", incidentID, err)
					}
				},
				Config: config,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(statusPageIncidentAddr, plancheck.ResourceActionUpdate),
					},
				},
				Check: func(_ *terraform.State) error {
					ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
					defer cancel()

					incident, err := kumaClient.GetIncident(ctx, slug, incidentID)
					if err != nil {
						return fmt.Errorf("get incident %d: %w", incidentID, err)
					}

					if incident.Title != "Managed" || incident.Content != "Managed content" ||
						incident.Style != "info" || !incident.Pin {
						return fmt.Errorf("out-of-band edit not reverted on the server: %+v", incident)
					}

					return nil
				},
			},
		},
	})
}

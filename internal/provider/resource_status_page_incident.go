package provider

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	kuma "github.com/breml/go-uptime-kuma-client"
	"github.com/breml/go-uptime-kuma-client/statuspage"
)

var (
	_ resource.Resource                = &StatusPageIncidentResource{}
	_ resource.ResourceWithImportState = &StatusPageIncidentResource{}
)

// incidentStyles are the styles Uptime Kuma accepts for an incident. Uptime Kuma
// replaces any other style with "warning" when an incident is edited.
func incidentStyles() []string {
	return []string{"info", "warning", "danger", "primary", "light", "dark"}
}

// notBlank requires a value that is not only whitespace. Uptime Kuma refuses
// to edit an incident with a blank title or content.
func notBlank() validator.String {
	return stringvalidator.RegexMatches(regexp.MustCompile(`\S`), "must not be blank")
}

// NewStatusPageIncidentResource returns a new instance of the status page incident resource.
func NewStatusPageIncidentResource() resource.Resource {
	return &StatusPageIncidentResource{}
}

// StatusPageIncidentResource manages incidents on status pages.
//
// Uptime Kuma has no command that returns a single incident, so Read looks the
// incident up in the status page's incident history. Uptime Kuma always pins a
// newly posted incident, so Create unpins it again with an edit if pin is false.
type StatusPageIncidentResource struct {
	client *kuma.Client
}

// StatusPageIncidentResourceModel describes the resource data model.
type StatusPageIncidentResourceModel struct {
	ID              types.Int64  `tfsdk:"id"`
	StatusPageSlug  types.String `tfsdk:"status_page_slug"`
	Title           types.String `tfsdk:"title"`
	Content         types.String `tfsdk:"content"`
	Style           types.String `tfsdk:"style"`
	Pin             types.Bool   `tfsdk:"pin"`
	Active          types.Bool   `tfsdk:"active"`
	CreatedDate     types.String `tfsdk:"created_date"`
	LastUpdatedDate types.String `tfsdk:"last_updated_date"`
}

// Metadata returns the metadata for the resource.
func (*StatusPageIncidentResource) Metadata(
	_ context.Context,
	req resource.MetadataRequest,
	resp *resource.MetadataResponse,
) {
	resp.TypeName = req.ProviderTypeName + "_status_page_incident"
}

// Schema returns the schema for the resource.
func (*StatusPageIncidentResource) Schema(
	_ context.Context,
	_ resource.SchemaRequest,
	resp *resource.SchemaResponse,
) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Status page incident resource. Destroying the resource deletes the incident " +
			"from the status page.",
		Attributes: map[string]schema.Attribute{
			"id": schema.Int64Attribute{
				MarkdownDescription: "Incident ID",
				Computed:            true,
				PlanModifiers: []planmodifier.Int64{
					int64planmodifier.UseStateForUnknown(),
				},
			},
			"status_page_slug": schema.StringAttribute{
				MarkdownDescription: "Reference to status page slug",
				Required:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"title": schema.StringAttribute{
				MarkdownDescription: "Incident title",
				Required:            true,
				Validators:          []validator.String{notBlank()},
			},
			"content": schema.StringAttribute{
				MarkdownDescription: "Incident description",
				Required:            true,
				Validators:          []validator.String{notBlank()},
			},
			"style": schema.StringAttribute{
				MarkdownDescription: "Incident style/severity, one of `info`, `warning`, `danger`, `primary`, " +
					"`light` or `dark`. Defaults to `warning`.",
				Optional: true,
				Computed: true,
				Default:  stringdefault.StaticString("warning"),
				Validators: []validator.String{
					stringvalidator.OneOf(incidentStyles()...),
				},
			},
			"pin": schema.BoolAttribute{
				MarkdownDescription: "Pin incident to top of status page",
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(false),
			},
			"active": schema.BoolAttribute{
				MarkdownDescription: "Whether the incident is active. It is `false` once the incident has been " +
					"resolved in Uptime Kuma.",
				Computed: true,
				PlanModifiers: []planmodifier.Bool{
					boolplanmodifier.UseStateForUnknown(),
				},
			},
			"created_date": schema.StringAttribute{
				MarkdownDescription: "When the incident was created, as an RFC 3339 timestamp in UTC.",
				Computed:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"last_updated_date": schema.StringAttribute{
				MarkdownDescription: "When the incident was last edited, as an RFC 3339 timestamp in UTC. Null " +
					"if it never was. Creating an incident with `pin = false` (the default) edits it once to " +
					"unpin it, so it is set from the start.",
				Computed: true,
			},
		},
	}
}

// Configure configures the resource with the API client.
func (r *StatusPageIncidentResource) Configure(
	_ context.Context,
	req resource.ConfigureRequest,
	resp *resource.ConfigureResponse,
) {
	r.client = configureClient(req.ProviderData, &resp.Diagnostics)
}

// incidentFromModel returns the incident data holds.
func incidentFromModel(data *StatusPageIncidentResourceModel) *statuspage.Incident {
	return &statuspage.Incident{
		ID:      data.ID.ValueInt64(),
		Title:   data.Title.ValueString(),
		Content: data.Content.ValueString(),
		Style:   data.Style.ValueString(),
		Pin:     data.Pin.ValueBool(),
	}
}

// incidentToModel writes the incident as the server reports it into data.
func incidentToModel(incident *statuspage.Incident, data *StatusPageIncidentResourceModel) {
	data.ID = types.Int64Value(incident.ID)
	data.Title = types.StringValue(incident.Title)
	data.Content = types.StringValue(incident.Content)
	data.Style = types.StringValue(incident.Style)
	data.Pin = types.BoolValue(incident.Pin)
	data.Active = types.BoolValue(incident.Active)
	data.CreatedDate = timeOrNull(incident.CreatedDate)
	data.LastUpdatedDate = timeOrNull(incident.LastUpdatedDate)
}

// timeOrNull formats t as RFC 3339 in UTC, or returns null for the zero time.
func timeOrNull(t time.Time) types.String {
	if t.IsZero() {
		return types.StringNull()
	}

	return types.StringValue(t.UTC().Format(time.RFC3339))
}

// Create creates a new resource.
func (r *StatusPageIncidentResource) Create(
	ctx context.Context,
	req resource.CreateRequest,
	resp *resource.CreateResponse,
) {
	var data StatusPageIncidentResourceModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)

	if resp.Diagnostics.HasError() {
		return
	}

	slug := data.StatusPageSlug.ValueString()
	incident := incidentFromModel(&data)

	err := r.client.PostIncident(ctx, slug, incident)
	if err != nil {
		resp.Diagnostics.AddError("failed to create incident", err.Error())
		return
	}

	// Uptime Kuma pins every posted incident, whatever it is sent.
	if incident.Pin != data.Pin.ValueBool() {
		incident.Pin = data.Pin.ValueBool()

		err = r.client.EditIncident(ctx, slug, incident)
		if err != nil {
			// The incident exists. Keep it in state as the server stored it, so
			// that Terraform replaces the tainted resource instead of orphaning it.
			incident.Pin = true
			incidentToModel(incident, &data)
			resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
			resp.Diagnostics.AddError("failed to unpin created incident", err.Error())

			return
		}
	}

	incidentToModel(incident, &data)

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Read reads the current state of the resource.
func (r *StatusPageIncidentResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data StatusPageIncidentResourceModel

	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)

	if resp.Diagnostics.HasError() {
		return
	}

	// Provider versions before the incident ID was returned by the client
	// stored 0. Such an incident cannot be identified on the server.
	if data.ID.ValueInt64() == 0 {
		resp.Diagnostics.AddWarning(
			"Incident without ID removed from state",
			fmt.Sprintf(
				"The incident %q on status page %q was created by an older provider version, which did not "+
					"record its ID. It has been removed from state and will be created again. The previous "+
					"incident is left on the status page; delete it in Uptime Kuma if it is no longer wanted.",
				data.Title.ValueString(),
				data.StatusPageSlug.ValueString(),
			),
		)
		resp.State.RemoveResource(ctx)

		return
	}

	incident, err := r.client.GetIncident(ctx, data.StatusPageSlug.ValueString(), data.ID.ValueInt64())

	switch {
	case errors.Is(err, kuma.ErrNotFound):
		resp.State.RemoveResource(ctx)
		return

	case errors.Is(err, kuma.ErrIncidentNotLocated) && !data.Title.IsNull():
		// The incident may well exist, but Uptime Kuma's incident history skips
		// it. If the skip is permanent (too many incidents created within one
		// second), an error here would block every plan; keep the prior state
		// instead.
		resp.Diagnostics.AddWarning(
			"Incident not refreshed",
			fmt.Sprintf(
				"%s. Uptime Kuma's incident history skips incidents when more than fit on one page "+
					"were created within the same second, and it can miss incidents while other "+
					"incidents on the status page are created or deleted. Changes made outside "+
					"Terraform to this incident are not detected by this refresh; if incidents were "+
					"created or deleted concurrently, a later refresh may succeed.",
				err,
			),
		)

		return

	case err != nil:
		resp.Diagnostics.AddError("failed to read incident", err.Error())
		return
	}

	incidentToModel(incident, &data)

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Update updates the resource.
func (r *StatusPageIncidentResource) Update(
	ctx context.Context,
	req resource.UpdateRequest,
	resp *resource.UpdateResponse,
) {
	var data StatusPageIncidentResourceModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	incident := incidentFromModel(&data)

	err := r.client.EditIncident(ctx, data.StatusPageSlug.ValueString(), incident)
	if errors.Is(err, kuma.ErrNotFound) {
		// Read keeps an incident it could not locate in the history, so the
		// incident may have been deleted outside Terraform without Read noticing.
		resp.Diagnostics.AddError(
			"Incident no longer exists",
			fmt.Sprintf(
				"The incident %d on status page %q could not be updated because it no longer exists: %s. "+
					"Remove it from state with `terraform state rm`, and apply again to create it anew.",
				data.ID.ValueInt64(),
				data.StatusPageSlug.ValueString(),
				err,
			),
		)

		return
	}

	if err != nil {
		resp.Diagnostics.AddError("failed to update incident", err.Error())
		return
	}

	incidentToModel(incident, &data)

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Delete deletes the resource.
func (r *StatusPageIncidentResource) Delete(
	ctx context.Context,
	req resource.DeleteRequest,
	resp *resource.DeleteResponse,
) {
	var data StatusPageIncidentResourceModel

	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)

	if resp.Diagnostics.HasError() {
		return
	}

	if data.ID.ValueInt64() == 0 {
		return
	}

	err := r.client.DeleteIncident(ctx, data.StatusPageSlug.ValueString(), data.ID.ValueInt64())
	if err != nil && !errors.Is(err, kuma.ErrNotFound) {
		resp.Diagnostics.AddError("failed to delete incident", err.Error())
	}
}

// ImportState imports an existing incident by `<status_page_slug>/<incident_id>`.
func (*StatusPageIncidentResource) ImportState(
	ctx context.Context,
	req resource.ImportStateRequest,
	resp *resource.ImportStateResponse,
) {
	slug, id, err := parseStatusPageIncidentImportID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid Import ID", err.Error())
		return
	}

	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("status_page_slug"), slug)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
}

// parseStatusPageIncidentImportID splits an import ID of the form
// `<status_page_slug>/<incident_id>`.
func parseStatusPageIncidentImportID(importID string) (slug string, id int64, err error) {
	slug, rawID, found := strings.Cut(importID, "/")
	if !found || slug == "" || strings.Contains(rawID, "/") {
		return "", 0, fmt.Errorf(
			"import ID must have the form <status_page_slug>/<incident_id>, got: %q",
			importID,
		)
	}

	id, err = strconv.ParseInt(rawID, 10, 64)
	if err != nil || id <= 0 {
		return "", 0, fmt.Errorf("incident ID in import ID must be a positive integer, got: %q", rawID)
	}

	return slug, id, nil
}

package provider

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	kuma "github.com/breml/go-uptime-kuma-client"
	"github.com/breml/go-uptime-kuma-client/statuspage"
)

var (
	_ resource.Resource                   = &StatusPageResource{}
	_ resource.ResourceWithValidateConfig = &StatusPageResource{}
)

// statusPageIconValidator validates the icon field format.
type statusPageIconValidator struct{}

// Description returns a plain text description of the validator's behavior.
func (statusPageIconValidator) Description(_ context.Context) string {
	return "string must be a data:image/png;base64,... data URI or a URL/path (max 255 characters)"
}

// MarkdownDescription returns a markdown formatted description of the validator's behavior.
func (statusPageIconValidator) MarkdownDescription(_ context.Context) string {
	return "string must be a `data:image/png;base64,...` data URI or a URL/path (max 255 characters)"
}

// ValidateString checks that the provided string value is a valid status page icon.
func (statusPageIconValidator) ValidateString(
	_ context.Context,
	req validator.StringRequest,
	resp *validator.StringResponse,
) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}

	value := req.ConfigValue.ValueString()
	if strings.HasPrefix(value, "data:") {
		if !strings.HasPrefix(value, "data:image/png;base64,") {
			resp.Diagnostics.Append(
				diag.NewAttributeErrorDiagnostic(
					req.Path,
					"Invalid icon data URI",
					"Icon data URI must use PNG format: data:image/png;base64,...",
				),
			)
		}

		return
	}

	const maxIconPathLength = 255
	if len(value) > maxIconPathLength {
		resp.Diagnostics.Append(
			diag.NewAttributeErrorDiagnostic(
				req.Path,
				"Icon URL/path too long",
				fmt.Sprintf(
					"Icon URL/path must be at most %d characters, got %d."+
						" Use a data:image/png;base64,... data URI for inline images.",
					maxIconPathLength,
					len(value),
				),
			),
		)
	}
}

func validateStatusPageIcon() validator.String {
	return statusPageIconValidator{}
}

// NewStatusPageResource returns a new instance of the status page resource.
func NewStatusPageResource() resource.Resource {
	return &StatusPageResource{}
}

// StatusPageResource defines the resource implementation.
type StatusPageResource struct {
	client *kuma.Client
}

// StatusPageResourceModel describes the resource data model.
type StatusPageResourceModel struct {
	ID                    types.Int64  `tfsdk:"id"`
	Slug                  types.String `tfsdk:"slug"`
	Title                 types.String `tfsdk:"title"`
	Description           types.String `tfsdk:"description"`
	Icon                  types.String `tfsdk:"icon"`
	Theme                 types.String `tfsdk:"theme"`
	Published             types.Bool   `tfsdk:"published"`
	ShowTags              types.Bool   `tfsdk:"show_tags"`
	DomainNameList        types.List   `tfsdk:"domain_name_list"`
	GoogleAnalyticsID     types.String `tfsdk:"google_analytics_id"`
	AnalyticsType         types.String `tfsdk:"analytics_type"`
	AnalyticsID           types.String `tfsdk:"analytics_id"`
	AnalyticsScriptURL    types.String `tfsdk:"analytics_script_url"`
	CustomCSS             types.String `tfsdk:"custom_css"`
	FooterText            types.String `tfsdk:"footer_text"`
	ShowPoweredBy         types.Bool   `tfsdk:"show_powered_by"`
	ShowCertificateExpiry types.Bool   `tfsdk:"show_certificate_expiry"`
	PublicGroupList       types.List   `tfsdk:"public_group_list"`
}

// PublicGroupModel describes a public group in a status page.
type PublicGroupModel struct {
	ID          types.Int64  `tfsdk:"id"`
	Name        types.String `tfsdk:"name"`
	Weight      types.Int64  `tfsdk:"weight"`
	MonitorList types.List   `tfsdk:"monitor_list"`
}

// PublicMonitorModel describes a monitor in a public group.
type PublicMonitorModel struct {
	ID      types.Int64  `tfsdk:"id"`
	SendURL types.Bool   `tfsdk:"send_url"`
	URL     types.String `tfsdk:"url"`
}

// Metadata returns the metadata for the resource.
func (*StatusPageResource) Metadata(
	_ context.Context,
	req resource.MetadataRequest,
	resp *resource.MetadataResponse,
) {
	resp.TypeName = req.ProviderTypeName + "_status_page"
}

// Schema returns the schema for the resource.
//
//nolint:revive // function length is acceptable for Terraform provider schema definitions
func (*StatusPageResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Status page resource",
		Attributes: map[string]schema.Attribute{
			"id": schema.Int64Attribute{
				MarkdownDescription: "Status page ID",
				Computed:            true,
				PlanModifiers: []planmodifier.Int64{
					int64planmodifier.UseStateForUnknown(),
				},
			},
			"slug": schema.StringAttribute{
				MarkdownDescription: "URL-friendly slug for the status page",
				Required:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"title": schema.StringAttribute{
				MarkdownDescription: "Display title",
				Required:            true,
			},
			"description": schema.StringAttribute{
				MarkdownDescription: "Status page description",
				Optional:            true,
			},
			"icon": schema.StringAttribute{
				MarkdownDescription: "Icon for the status page. Accepts a PNG data URI (`data:image/png;base64,...`)" +
					" or a URL/path (max 255 characters). When a data URI is provided," +
					" Uptime Kuma converts it to a file on disk.",
				Optional:   true,
				Validators: []validator.String{validateStatusPageIcon()},
			},
			"theme": schema.StringAttribute{
				MarkdownDescription: "Theme name for styling",
				Optional:            true,
			},
			"published": schema.BoolAttribute{
				MarkdownDescription: "Whether the status page is publicly visible. Uptime Kuma does not" +
					" store this setting and serves every status page publicly, so the value is read" +
					" from the server and is `true` for every page created by Uptime Kuma." +
					" Setting it to `false` is rejected.",
				Optional: true,
				Computed: true,
				DeprecationMessage: "Uptime Kuma does not support changing whether a status page is" +
					" published, so this attribute has no effect. Remove it from the configuration." +
					" It will become read-only in the next major version.",
				PlanModifiers: []planmodifier.Bool{
					boolplanmodifier.UseStateForUnknown(),
				},
			},
			"show_tags": schema.BoolAttribute{
				MarkdownDescription: "Show monitor tags on status page",
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(false),
			},
			"domain_name_list": schema.ListAttribute{
				MarkdownDescription: "Custom domain names",
				ElementType:         types.StringType,
				Optional:            true,
			},
			"google_analytics_id": schema.StringAttribute{
				MarkdownDescription: "Google Analytics tracking ID",
				Optional:            true,
				DeprecationMessage: "Use `analytics_type` and `analytics_id` instead." +
					" This attribute will be removed in the next major version.",
				Validators: []validator.String{
					stringvalidator.ConflictsWith(path.MatchRoot("analytics_type")),
				},
			},
			"analytics_type": schema.StringAttribute{
				MarkdownDescription: "Analytics provider whose tracking snippet Uptime Kuma renders on the" +
					" public status page. One of `" + strings.Join(analyticsTypes(), "`, `") + "`." +
					" `google` requires `analytics_id`; every other type requires both `analytics_id`" +
					" and `analytics_script_url`. When null, no snippet is rendered at all.",
				Optional: true,
				Validators: []validator.String{
					stringvalidator.ConflictsWith(path.MatchRoot("google_analytics_id")),
					stringvalidator.OneOf(analyticsTypes()...),
				},
			},
			"analytics_id": schema.StringAttribute{
				MarkdownDescription: "Site identifier passed to the analytics snippet. Its meaning depends on" +
					" `analytics_type`: the gtag property ID for `google`, `data-website-id` for `umami`," +
					" `data-site-id` for `rybbit`, and the numeric site ID for `matomo`. For `plausible` it" +
					" is `data-domain`, which is a comma separated list of domains rather than an ID." +
					" Uptime Kuma interpolates the `matomo` value into the snippet unquoted, so a" +
					" non-numeric value there emits broken JavaScript.",
				Optional: true,
			},
			"analytics_script_url": schema.StringAttribute{
				MarkdownDescription: "Location of the analytics script, required by `umami`, `plausible`," +
					" `matomo` and `rybbit` and unused by `google`. For `umami`, `plausible` and `rybbit`" +
					" this is the full script URL. For `matomo` it is the bare host of the Matomo" +
					" installation (`matomo.example.com`), which Uptime Kuma expands into the tracker and" +
					" script URLs itself; a value carrying a scheme or a path produces a broken snippet.",
				Optional: true,
			},
			"custom_css": schema.StringAttribute{
				MarkdownDescription: "Custom CSS styling",
				Optional:            true,
			},
			"footer_text": schema.StringAttribute{
				MarkdownDescription: "Footer content",
				Optional:            true,
			},
			"show_powered_by": schema.BoolAttribute{
				MarkdownDescription: "Display 'Powered by Uptime Kuma'",
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(true),
			},
			"show_certificate_expiry": schema.BoolAttribute{
				MarkdownDescription: "Show certificate expiry dates",
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(false),
			},
			"public_group_list": schema.ListNestedAttribute{
				MarkdownDescription: "Monitor grouping configuration",
				Optional:            true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id": schema.Int64Attribute{
							MarkdownDescription: "Public group ID",
							Computed:            true,
							Optional:            true,
							PlanModifiers: []planmodifier.Int64{
								int64planmodifier.UseStateForUnknown(),
							},
						},
						"name": schema.StringAttribute{
							MarkdownDescription: "Group display name",
							Required:            true,
						},
						"weight": schema.Int64Attribute{
							MarkdownDescription: "Display order/weight",
							Optional:            true,
						},
						"monitor_list": schema.ListNestedAttribute{
							MarkdownDescription: "Monitors in group",
							Optional:            true,
							NestedObject: schema.NestedAttributeObject{
								Attributes: map[string]schema.Attribute{
									"id": schema.Int64Attribute{
										MarkdownDescription: "Monitor ID",
										Required:            true,
									},
									"send_url": schema.BoolAttribute{
										MarkdownDescription: "Include monitor URL in status page",
										Optional:            true,
									},
									"url": schema.StringAttribute{
										MarkdownDescription: "Custom URL to use as the clickable link for this" +
											" monitor on the status page, overriding the monitor's own check URL." +
											" Only takes effect when `send_url` is also set to `true`",
										Optional: true,
									},
								},
							},
						},
					},
				},
			},
		},
	}
}

// Configure configures the resource with the API client.
func (r *StatusPageResource) Configure(
	_ context.Context,
	req resource.ConfigureRequest,
	resp *resource.ConfigureResponse,
) {
	r.client = configureClient(req.ProviderData, &resp.Diagnostics)
}

// Create creates a new status page resource.
// First creates the base status page via AddStatusPage, then saves configuration with groups/domains.
func (r *StatusPageResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	// Extract planned configuration from Terraform.
	var data StatusPageResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// First, create the base status page. Some fields like domain names and groups
	// are managed separately via SaveStatusPage, so we start with title and slug.
	err := r.client.AddStatusPage(ctx, data.Title.ValueString(), data.Slug.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("failed to create status page", err.Error())
		return
	}

	// Build the status page object with all configuration, using the same
	// conversion logic as Update so Create and Update never diverge.
	sp := buildStatusPageFromModel(ctx, &data, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	// Save the complete status page configuration and get back group IDs.
	savedGroups, err := r.client.SaveStatusPage(ctx, sp)
	if err != nil {
		resp.Diagnostics.AddError("failed to save status page", err.Error())
		return
	}

	// Retrieve the saved status page to get the assigned ID.
	retrievedSP, err := r.client.GetStatusPage(ctx, data.Slug.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("failed to read status page after creation", err.Error())
		return
	}

	data.ID = types.Int64Value(retrievedSP.ID)

	if data.Published.IsUnknown() {
		data.Published = types.BoolValue(retrievedSP.Published)
	}

	updateStatusPageDataAfterSave(ctx, &data, savedGroups, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// statusPageLister is the part of *kuma.Client statusPageExists needs. It is a
// seam of its own for the reason monitorLister is one: the presence check can then
// be exercised without a socket.io server.
type statusPageLister interface {
	// GetStatusPages returns the status pages the client's state cache holds, keyed
	// by ID. It emits nothing and cannot fail.
	GetStatusPages(ctx context.Context) (map[int64]statuspage.StatusPage, error)
}

// statusPageExists builds the presence check removeOnServerMiss confirms a status
// page deletion against.
//
// It matches on the slug, because that is what a status page is read by and what
// carries RequiresReplace, so a page renamed outside Terraform really is gone
// under the identity Terraform tracks. GetStatusPages is keyed by ID, so the slug
// has to be looked for in the values.
//
// That list is served purely from the client's state cache and emits nothing,
// unlike the GetStatusPage that produced the error being confirmed, so the resync
// existsWithResync forces is the whole reason the answer is worth asking for.
// Unlike maintenanceList, statusPageList is a required ready event, so Client.New
// fails outright when the server never sends it and the cache is never simply
// empty here.
//
// The error branch is defensive rather than live - GetStatusPages returns a nil
// error unconditionally - but the closure signature requires it and upstream may
// yet make the getter ask the server.
func statusPageExists(client statusPageLister, slug string) func(context.Context) (bool, error) {
	return func(ctx context.Context) (bool, error) {
		pages, err := client.GetStatusPages(ctx)
		if err != nil {
			return false, fmt.Errorf("list status pages: %w", err)
		}

		for _, page := range pages {
			if page.Slug == slug {
				return true, nil
			}
		}

		return false, nil
	}
}

// Read reads the current state of the resource.
func (r *StatusPageResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data StatusPageResourceModel

	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)

	if resp.Diagnostics.HasError() {
		return
	}

	sp, err := r.client.GetStatusPage(ctx, data.Slug.ValueString())
	if err != nil {
		removeOnServerMiss(
			ctx, r.client, err, statusPageExists(r.client, data.Slug.ValueString()), "status page", resp,
		)

		return
	}

	data.ID = types.Int64Value(sp.ID)
	data.Title = types.StringValue(sp.Title)
	data.Description = stringOrNullPreserveEmpty(sp.Description, data.Description)

	if !data.Icon.IsNull() && !strings.HasPrefix(data.Icon.ValueString(), "data:") {
		data.Icon = stringOrNullPreserveEmpty(sp.Icon, data.Icon)
	}

	data.Theme = stringOrNullPreserveEmpty(sp.Theme, data.Theme)

	// Uptime Kuma's saveStatusPage never writes published, so the server value is
	// what the page really is; ValidateConfig rejects a configured false, which is
	// the only value that could disagree with it.
	data.Published = types.BoolValue(sp.Published)
	data.ShowTags = types.BoolValue(sp.ShowTags)
	data.ShowPoweredBy = types.BoolValue(sp.ShowPoweredBy)
	data.ShowCertificateExpiry = types.BoolValue(sp.ShowCertificateExpiry)

	// When the deprecated google_analytics_id is in use, only update that field
	// and leave the new analytics fields as null to avoid perpetual diffs.
	if !data.GoogleAnalyticsID.IsNull() {
		data.GoogleAnalyticsID = stringOrNullPreserveEmpty(sp.AnalyticsID, data.GoogleAnalyticsID)
	} else {
		data.AnalyticsType = ptrToTypes(sp.AnalyticsType)
		data.AnalyticsID = stringOrNullPreserveEmpty(sp.AnalyticsID, data.AnalyticsID)
		data.AnalyticsScriptURL = stringOrNullPreserveEmpty(sp.AnalyticsScriptURL, data.AnalyticsScriptURL)
	}

	data.CustomCSS = stringOrNullPreserveEmpty(sp.CustomCSS, data.CustomCSS)
	data.FooterText = stringOrNullPreserveEmpty(sp.FooterText, data.FooterText)

	if len(sp.DomainNameList) > 0 {
		domainNames, diags := types.ListValueFrom(ctx, types.StringType, sp.DomainNameList)
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}

		data.DomainNameList = domainNames
	} else {
		data.DomainNameList = types.ListNull(types.StringType)
	}

	// Note: public_group_list is managed entirely by the provider through Create and Update.
	// We do NOT try to read it back from the server because:
	// 1. GetStatusPage doesn't return it (see comment at line 28-29 of statuspage.go)
	// 2. GetStatusPages returns cached data that doesn't include monitor associations
	// Therefore, we preserve whatever is in the current state without modification.
	//
	// The public_group_list in state comes from Create/Update operations which call
	// SaveStatusPage and receive the group IDs in the response.

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Update updates the resource.
func (r *StatusPageResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var data StatusPageResourceModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	sp := buildStatusPageFromModel(ctx, &data, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	savedGroups, err := r.client.SaveStatusPage(ctx, sp)
	if err != nil {
		resp.Diagnostics.AddError("failed to update status page", err.Error())
		return
	}

	// UseStateForUnknown keeps published known on every update of a page created
	// by this provider; the lookup only covers a state that lacks the value.
	if data.Published.IsUnknown() {
		retrievedSP, err := r.client.GetStatusPage(ctx, data.Slug.ValueString())
		if err != nil {
			resp.Diagnostics.AddError("failed to read status page after update", err.Error())
			return
		}

		data.Published = types.BoolValue(retrievedSP.Published)
	}

	updateStatusPageDataAfterSave(ctx, &data, savedGroups, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func buildStatusPageFromModel(
	ctx context.Context,
	data *StatusPageResourceModel,
	diags *diag.Diagnostics,
) *statuspage.StatusPage {
	analyticsType, analyticsID := resolveAnalyticsFields(data)

	sp := &statuspage.StatusPage{
		Slug:                  data.Slug.ValueString(),
		Title:                 data.Title.ValueString(),
		Description:           data.Description.ValueString(),
		Icon:                  data.Icon.ValueString(),
		Theme:                 data.Theme.ValueString(),
		Published:             data.Published.ValueBool(),
		ShowTags:              data.ShowTags.ValueBool(),
		AnalyticsType:         analyticsType,
		AnalyticsID:           analyticsID,
		AnalyticsScriptURL:    data.AnalyticsScriptURL.ValueString(),
		CustomCSS:             data.CustomCSS.ValueString(),
		FooterText:            data.FooterText.ValueString(),
		ShowPoweredBy:         data.ShowPoweredBy.ValueBool(),
		ShowCertificateExpiry: data.ShowCertificateExpiry.ValueBool(),
		DomainNameList:        []string{},
		PublicGroupList:       []statuspage.PublicGroup{},
	}

	if !data.DomainNameList.IsNull() {
		var domainNames []string
		diags.Append(data.DomainNameList.ElementsAs(ctx, &domainNames, false)...)
		if diags.HasError() {
			return sp
		}

		sp.DomainNameList = domainNames
	}

	if !data.PublicGroupList.IsNull() {
		var groups []PublicGroupModel
		diags.Append(data.PublicGroupList.ElementsAs(ctx, &groups, false)...)
		if diags.HasError() {
			return sp
		}

		sp.PublicGroupList = convertGroupModelsToAPI(ctx, groups, diags)
	}

	return sp
}

func convertGroupModelsToAPI(
	ctx context.Context,
	groups []PublicGroupModel,
	diags *diag.Diagnostics,
) []statuspage.PublicGroup {
	publicGroups := make([]statuspage.PublicGroup, len(groups))

	for i, group := range groups {
		publicGroup := statuspage.PublicGroup{
			Name:        group.Name.ValueString(),
			Weight:      int(group.Weight.ValueInt64()),
			MonitorList: []statuspage.PublicMonitor{},
		}
		if !group.ID.IsNull() {
			publicGroup.ID = group.ID.ValueInt64()
		}

		if !group.MonitorList.IsNull() {
			var monitors []PublicMonitorModel
			diags.Append(group.MonitorList.ElementsAs(ctx, &monitors, false)...)
			if diags.HasError() {
				return publicGroups
			}

			publicGroup.MonitorList = convertMonitorModelsToAPI(monitors)
		}

		publicGroups[i] = publicGroup
	}

	return publicGroups
}

func convertMonitorModelsToAPI(monitors []PublicMonitorModel) []statuspage.PublicMonitor {
	apiMonitors := make([]statuspage.PublicMonitor, len(monitors))

	for j, monitor := range monitors {
		apiMonitors[j] = statuspage.PublicMonitor{
			ID: monitor.ID.ValueInt64(),
		}
		if !monitor.SendURL.IsNull() {
			sendURL := monitor.SendURL.ValueBool()
			apiMonitors[j].SendURL = &sendURL
		}

		if !monitor.URL.IsNull() {
			url := monitor.URL.ValueString()
			apiMonitors[j].URL = &url
		}
	}

	return apiMonitors
}

func updateStatusPageDataAfterSave(
	ctx context.Context,
	data *StatusPageResourceModel,
	savedGroups []statuspage.PublicGroup,
	diags *diag.Diagnostics,
) {
	if data.PublicGroupList.IsNull() {
		return
	}

	data.PublicGroupList = mergeGroupIDsIntoPlan(ctx, data.PublicGroupList, savedGroups, diags)
}

// Delete deletes the resource.
func (r *StatusPageResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var data StatusPageResourceModel

	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)

	if resp.Diagnostics.HasError() {
		return
	}

	err := r.client.DeleteStatusPage(ctx, data.Slug.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("failed to delete status page", err.Error())
		return
	}
}

// ValidateConfig validates the configuration for the status page resource.
//
// Uptime Kuma renders an analytics snippet only once the fields the chosen provider needs are
// present, and it reports nothing when they are not: the snippet is either omitted or emitted
// with an empty site identifier, so the tracking silently does not work.
// `stringvalidator.AlsoRequires` cannot express this, because `analytics_script_url` is needed by
// four of the five types rather than by all of them, which depends on the value of
// `analytics_type` rather than on it being set at all.
func (*StatusPageResource) ValidateConfig(
	ctx context.Context,
	req resource.ValidateConfigRequest,
	resp *resource.ValidateConfigResponse,
) {
	var config StatusPageResourceModel

	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)

	if resp.Diagnostics.HasError() {
		return
	}

	validateStatusPagePublished(&config, resp)
	validateStatusPageAnalytics(&config, resp)
}

// validateStatusPagePublished rejects published = false. Uptime Kuma's
// saveStatusPage does not write published and no route checks it, so every
// status page stays public; a false in the configuration would only ever
// disagree with the value Read gets back from the server.
func validateStatusPagePublished(config *StatusPageResourceModel, resp *resource.ValidateConfigResponse) {
	if config.Published.IsNull() || config.Published.IsUnknown() || config.Published.ValueBool() {
		return
	}

	resp.Diagnostics.AddAttributeError(
		path.Root("published"),
		"Unsupported published value",
		"Uptime Kuma does not support unpublishing a status page: it ignores the published setting"+
			" and serves every status page publicly. Remove the published attribute from the configuration.",
	)
}

// validateStatusPageAnalytics reports an analytics configuration that Uptime Kuma would accept on
// write but could not render a working snippet from.
func validateStatusPageAnalytics(config *StatusPageResourceModel, resp *resource.ValidateConfigResponse) {
	if config.AnalyticsType.IsNull() || config.AnalyticsType.IsUnknown() {
		// A null type means no analytics at all, and is also what the deprecated
		// google_analytics_id path leaves behind. An unknown value is only known after
		// apply, so there is nothing to validate against.
		return
	}

	analyticsType := config.AnalyticsType.ValueString()

	if config.AnalyticsID.IsNull() {
		resp.Diagnostics.Append(diag.NewAttributeErrorDiagnostic(
			path.Root("analytics_id"),
			"Missing Attribute Configuration",
			fmt.Sprintf(
				"When %q is set to %q, the attribute %q must be set. "+
					"Uptime Kuma passes it to the analytics snippet as the site identifier.",
				"analytics_type", analyticsType, "analytics_id",
			),
		))
	}

	if analyticsType == statuspage.AnalyticsTypeGoogle() {
		// Google Analytics is loaded from Google's own tag manager, so it needs no script URL.
		return
	}

	if config.AnalyticsScriptURL.IsNull() {
		resp.Diagnostics.Append(diag.NewAttributeErrorDiagnostic(
			path.Root("analytics_script_url"),
			"Missing Attribute Configuration",
			fmt.Sprintf(
				"When %q is set to %q, the attribute %q must be set. "+
					"Uptime Kuma has no default location for the %s script.",
				"analytics_type", analyticsType, "analytics_script_url", analyticsType,
			),
		))
	}
}

// analyticsTypes returns the analytics provider types Uptime Kuma accepts on a
// status page, matching the server side allowlist in its status page socket
// handler. The identifiers come from the client helpers rather than from string
// literals, so a typo cannot slip in, but the enumeration itself is maintained
// by hand: `statuspage` exposes one accessor per type and no way to iterate
// them, so a type added to `statuspage.ValidAnalyticsType` has to be added here
// too or the provider rejects a value the server accepts.
func analyticsTypes() []string {
	return []string{
		statuspage.AnalyticsTypeGoogle(),
		statuspage.AnalyticsTypeUmami(),
		statuspage.AnalyticsTypePlausible(),
		statuspage.AnalyticsTypeMatomo(),
		statuspage.AnalyticsTypeRybbit(),
	}
}

// resolveAnalyticsFields returns the analytics type and ID from the model,
// mapping the deprecated google_analytics_id to the new fields if set.
func resolveAnalyticsFields(data *StatusPageResourceModel) (analyticsType *string, analyticsID string) {
	if !data.GoogleAnalyticsID.IsNull() && !data.GoogleAnalyticsID.IsUnknown() {
		googleType := statuspage.AnalyticsTypeGoogle()
		return &googleType, data.GoogleAnalyticsID.ValueString()
	}

	return strToPtr(data.AnalyticsType), data.AnalyticsID.ValueString()
}

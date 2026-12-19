package provider

import (
	"context"
	"fmt"
	"maps"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"

	kuma "github.com/breml/go-uptime-kuma-client"
	"github.com/breml/go-uptime-kuma-client/settings"
)

var (
	_ resource.Resource                = &SettingsResource{}
	_ resource.ResourceWithImportState = &SettingsResource{}
	_ resource.ResourceWithModifyPlan  = &SettingsResource{}
)

// NewSettingsResource returns a new instance of the settings resource.
func NewSettingsResource() resource.Resource {
	return &SettingsResource{}
}

// SettingsResource defines the singleton resource for Uptime Kuma server settings.
type SettingsResource struct {
	client *kuma.Client
	// password is empty for a provider that authenticates without one, see
	// applySettings.
	password string
}

// SettingsResourceModel describes the resource data model.
type SettingsResourceModel struct {
	ID                   types.String `tfsdk:"id"`
	ServerTimezone       types.String `tfsdk:"server_timezone"`
	KeepDataPeriodDays   types.Int64  `tfsdk:"keep_data_period_days"`
	CheckUpdate          types.Bool   `tfsdk:"check_update"`
	SearchEngineIndex    types.Bool   `tfsdk:"search_engine_index"`
	EntryPage            types.String `tfsdk:"entry_page"`
	NSCD                 types.Bool   `tfsdk:"nscd"`
	TLSExpiryNotifyDays  types.List   `tfsdk:"tls_expiry_notify_days"`
	TrustProxy           types.Bool   `tfsdk:"trust_proxy"`
	PrimaryBaseURL       types.String `tfsdk:"primary_base_url"`
	SteamAPIKey          types.String `tfsdk:"steam_api_key"`
	SteamAPIKeyWO        types.String `tfsdk:"steam_api_key_wo"`
	SteamAPIKeyWOVersion types.String `tfsdk:"steam_api_key_wo_version"`
	ChromeExecutable     types.String `tfsdk:"chrome_executable"`
	PrometheusAPIEnabled types.Bool   `tfsdk:"prometheus_api_enabled"`
	APIEnabled           types.Bool   `tfsdk:"api_enabled"`
}

// Metadata returns the metadata for the resource.
func (*SettingsResource) Metadata(
	_ context.Context,
	req resource.MetadataRequest,
	resp *resource.MetadataResponse,
) {
	resp.TypeName = req.ProviderTypeName + "_settings"
}

// Schema returns the schema for the resource.
func (*SettingsResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages Uptime Kuma server settings. This is a singleton resource " +
			"— only one instance should exist per Uptime Kuma server. " +
			"Deleting this resource only removes it from Terraform state; " +
			"the settings persist on the server.",
		Attributes: settingsAttributes(),
	}

	resp.Schema.Attributes = withWriteOnlySecret(resp.Schema.Attributes, "steam_api_key",
		"Steam API key for Steam Game Server monitoring")
}

// settingsAttributes returns the attributes of the settings resource.
func settingsAttributes() map[string]schema.Attribute {
	attrs := settingsServerAttributes()
	maps.Copy(attrs, settingsIntegrationAttributes())

	return attrs
}

// settingsServerAttributes returns the attributes of the general server settings.
func settingsServerAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"id": schema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Settings identifier (always `settings`).",
			PlanModifiers: []planmodifier.String{
				stringplanmodifier.UseStateForUnknown(),
			},
		},
		"server_timezone": schema.StringAttribute{
			Optional:            true,
			Computed:            true,
			MarkdownDescription: "Server timezone (e.g. `Europe/Berlin`).",
			PlanModifiers: []planmodifier.String{
				stringplanmodifier.UseStateForUnknown(),
			},
		},
		"keep_data_period_days": schema.Int64Attribute{
			Optional:            true,
			Computed:            true,
			MarkdownDescription: "Number of days to keep monitoring data.",
			PlanModifiers: []planmodifier.Int64{
				int64planmodifier.UseStateForUnknown(),
			},
		},
		"check_update": schema.BoolAttribute{
			Optional:            true,
			Computed:            true,
			MarkdownDescription: "Enable automatic update checks.",
			PlanModifiers: []planmodifier.Bool{
				boolplanmodifier.UseStateForUnknown(),
			},
		},
		"search_engine_index": schema.BoolAttribute{
			Optional:            true,
			Computed:            true,
			MarkdownDescription: "Allow search engines to index the status pages.",
			PlanModifiers: []planmodifier.Bool{
				boolplanmodifier.UseStateForUnknown(),
			},
		},
		"entry_page": schema.StringAttribute{
			Optional:            true,
			Computed:            true,
			MarkdownDescription: "Entry page shown after login (e.g. `dashboard` or `statusPage-<slug>`).",
			PlanModifiers: []planmodifier.String{
				stringplanmodifier.UseStateForUnknown(),
			},
		},
		"nscd": schema.BoolAttribute{
			Optional:            true,
			Computed:            true,
			MarkdownDescription: "Enable NSCD (Name Service Cache Daemon) for DNS caching.",
			PlanModifiers: []planmodifier.Bool{
				boolplanmodifier.UseStateForUnknown(),
			},
		},
	}
}

// settingsIntegrationAttributes returns the attributes of the TLS, proxy, monitor
// integration and API settings.
func settingsIntegrationAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"tls_expiry_notify_days": schema.ListAttribute{
			ElementType:         types.Int64Type,
			Optional:            true,
			Computed:            true,
			MarkdownDescription: "Days before TLS certificate expiry to send notifications (e.g. `[7, 14, 21]`).",
			PlanModifiers: []planmodifier.List{
				listplanmodifier.UseStateForUnknown(),
			},
		},
		"trust_proxy": schema.BoolAttribute{
			Optional:            true,
			Computed:            true,
			MarkdownDescription: "Trust reverse proxy headers.",
			PlanModifiers: []planmodifier.Bool{
				boolplanmodifier.UseStateForUnknown(),
			},
		},
		"primary_base_url": schema.StringAttribute{
			Optional:            true,
			Computed:            true,
			MarkdownDescription: "Primary base URL for the Uptime Kuma instance.",
			PlanModifiers: []planmodifier.String{
				stringplanmodifier.UseStateForUnknown(),
			},
		},
		"steam_api_key": schema.StringAttribute{
			Optional:            true,
			Computed:            true,
			Sensitive:           true,
			MarkdownDescription: "Steam API key for Steam Game Server monitoring.",
			PlanModifiers: []planmodifier.String{
				stringplanmodifier.UseStateForUnknown(),
			},
		},
		"chrome_executable": schema.StringAttribute{
			Optional:            true,
			Computed:            true,
			MarkdownDescription: "Path to Chrome/Chromium executable for Real Browser monitoring.",
			PlanModifiers: []planmodifier.String{
				stringplanmodifier.UseStateForUnknown(),
			},
		},
		"prometheus_api_enabled": schema.BoolAttribute{
			Optional: true,
			Computed: true,
			MarkdownDescription: "Serve the Prometheus metrics on `/metrics`. Uptime Kuma 3.0 answers " +
				"`/metrics` with 404 unless this is `true`, and it is off by default. Scraping also takes " +
				"valid credentials, unless authentication is disabled on the server. Uptime Kuma 3.0 only: " +
				"null while never saved and on an older server, where the provider refuses a configured value.",
			PlanModifiers: []planmodifier.Bool{
				boolplanmodifier.UseStateForUnknown(),
			},
		},
		"api_enabled": schema.BoolAttribute{
			Optional: true,
			Computed: true,
			MarkdownDescription: "Enable \"API and MCP\": the HTTP API, MCP and the login with an API key, " +
				"which the provider's `api_key` needs. Off by default, and marked alpha upstream, so its " +
				"behaviour may still change. Turn it on with another login first: a provider configured " +
				"only with `api_key` cannot connect while it is off. For the same reason, do not turn it " +
				"off from a provider that logs in only with `api_key`: the apply succeeds, and the next " +
				"run cannot connect. Uptime Kuma 3.0 only: null on an older server or while never saved; " +
				"on an older server the provider refuses a configured value.",
			PlanModifiers: []planmodifier.Bool{
				boolplanmodifier.UseStateForUnknown(),
			},
		},
	}
}

// Configure configures the resource with the API client and password.
func (r *SettingsResource) Configure(
	_ context.Context,
	req resource.ConfigureRequest,
	resp *resource.ConfigureResponse,
) {
	if req.ProviderData == nil {
		return
	}

	pd, ok := req.ProviderData.(*providerData)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Configure Type",
			fmt.Sprintf(
				"Expected *providerData, got: %T. Please report this issue to the provider developers.",
				req.ProviderData,
			),
		)

		return
	}

	r.client = pd.client
	r.password = pd.password
}

// Create applies the planned settings to the server.
func (r *SettingsResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data SettingsResourceModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// If no attributes are explicitly set, adopt existing server settings
	// without performing a write (import-like behavior).
	if hasExplicitlySetFields(&data) {
		r.applySettings(ctx, req.Config, &data, &resp.Diagnostics)
		if resp.Diagnostics.HasError() {
			return
		}
	} else {
		r.readSettings(ctx, &data, &resp.Diagnostics)
		if resp.Diagnostics.HasError() {
			return
		}
	}

	data.ID = types.StringValue("settings")

	// Populate state.
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Read reads the current server settings.
func (r *SettingsResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data SettingsResourceModel

	// Get resource from state.
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	r.readSettings(ctx, &data, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	// Populate state.
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Update applies the planned settings to the server.
func (r *SettingsResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var data SettingsResourceModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	r.applySettings(ctx, req.Config, &data, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	// Populate state.
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// ModifyPlan refuses a configured 3.x-only setting on an older server, so the
// error shows in the plan rather than only in the apply. A value that is still
// unknown at plan time is checked again in applySettings.
func (r *SettingsResource) ModifyPlan(
	ctx context.Context,
	req resource.ModifyPlanRequest,
	resp *resource.ModifyPlanResponse,
) {
	// The client is nil while the provider is not configured yet, for example
	// during validate; a null plan is a destroy.
	if r.client == nil || req.Plan.Raw.IsNull() {
		return
	}

	rejectKuma3OnlyFields(ctx, r.client, req.Config, &resp.Diagnostics)
}

// Delete is a no-op for singleton settings — it only removes from Terraform state.
func (*SettingsResource) Delete(
	_ context.Context,
	_ resource.DeleteRequest,
	_ *resource.DeleteResponse,
) {
	// Settings are a server-wide singleton and cannot be deleted.
	// Removing from state is sufficient.
}

// ImportState imports the settings resource into Terraform state.
func (*SettingsResource) ImportState(
	ctx context.Context,
	_ resource.ImportStateRequest,
	resp *resource.ImportStateResponse,
) {
	// Set the synthetic ID; Read() will populate the rest.
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), "settings")...)
}

// hasExplicitlySetFields reports whether any user-configurable attribute
// in the plan is explicitly set (non-null and non-unknown).
func hasExplicitlySetFields(data *SettingsResourceModel) bool {
	return (!data.ServerTimezone.IsNull() && !data.ServerTimezone.IsUnknown()) ||
		(!data.KeepDataPeriodDays.IsNull() && !data.KeepDataPeriodDays.IsUnknown()) ||
		(!data.CheckUpdate.IsNull() && !data.CheckUpdate.IsUnknown()) ||
		(!data.SearchEngineIndex.IsNull() && !data.SearchEngineIndex.IsUnknown()) ||
		(!data.EntryPage.IsNull() && !data.EntryPage.IsUnknown()) ||
		(!data.NSCD.IsNull() && !data.NSCD.IsUnknown()) ||
		(!data.TLSExpiryNotifyDays.IsNull() && !data.TLSExpiryNotifyDays.IsUnknown()) ||
		(!data.TrustProxy.IsNull() && !data.TrustProxy.IsUnknown()) ||
		(!data.PrimaryBaseURL.IsNull() && !data.PrimaryBaseURL.IsUnknown()) ||
		(!data.SteamAPIKey.IsNull() && !data.SteamAPIKey.IsUnknown()) ||
		!data.SteamAPIKeyWOVersion.IsNull() ||
		(!data.ChromeExecutable.IsNull() && !data.ChromeExecutable.IsUnknown()) ||
		(!data.PrometheusAPIEnabled.IsNull() && !data.PrometheusAPIEnabled.IsUnknown()) ||
		(!data.APIEnabled.IsNull() && !data.APIEnabled.IsUnknown())
}

// applySettings reads current settings from the server, merges
// user-specified values from the plan, and writes them back.
//
// It needs no password: Uptime Kuma checks the one sent along only when a write
// turns authentication off (`disableAuth`), which settings.Settings does not
// contain. Without a password the provider sends an empty string.
func (r *SettingsResource) applySettings(
	ctx context.Context,
	config tfsdk.Config,
	data *SettingsResourceModel,
	diags *diag.Diagnostics,
) {
	// The backstop for ModifyPlan, for a value that was unknown at plan time.
	rejectKuma3OnlyFields(ctx, r.client, config, diags)
	if diags.HasError() {
		return
	}

	// Read current settings to preserve values the user did not specify.
	current, err := r.client.GetSettings(ctx)
	if err != nil {
		diags.AddError("failed to read settings", fmt.Sprintf("could not read current settings: %s", err.Error()))
		return
	}

	// steam_api_key_wo only exists in the configuration. The merge works on a copy, so the key
	// never reaches data, which becomes state.
	apiData := *data
	apiData.SteamAPIKey = writeOnlyOrPlanValue(ctx, config, "steam_api_key", data.SteamAPIKey, diags)

	merged := mergeSettingsFromPlan(ctx, &apiData, current, diags)
	if diags.HasError() {
		return
	}

	err = r.client.SetSettings(ctx, merged, r.password)
	if err != nil {
		diags.AddError("failed to update settings", fmt.Sprintf("failed to update settings: %s", err.Error()))
		return
	}

	// Re-read to capture any server-side normalisation.
	r.readSettings(ctx, data, diags)
}

// readSettings fetches settings from the server and populates the model.
func (r *SettingsResource) readSettings(
	ctx context.Context,
	data *SettingsResourceModel,
	diags *diag.Diagnostics,
) {
	s, err := r.client.GetSettings(ctx)
	if err != nil {
		diags.AddError("failed to read settings", err.Error())
		return
	}

	data.ID = types.StringValue("settings")
	data.ServerTimezone = types.StringValue(s.ServerTimezone)
	data.KeepDataPeriodDays = types.Int64Value(int64(s.KeepDataPeriodDays))
	data.CheckUpdate = types.BoolValue(s.CheckUpdate)
	data.SearchEngineIndex = types.BoolValue(s.SearchEngineIndex)
	data.EntryPage = types.StringValue(s.EntryPage)
	data.NSCD = types.BoolValue(s.NSCD)
	data.TrustProxy = types.BoolValue(s.TrustProxy)
	data.PrimaryBaseURL = types.StringValue(s.PrimaryBaseURL)
	// A steam_api_key_wo_version in the model means steam_api_key_wo is in use, so state must not
	// learn the key from the server. An import has no version yet and does pick the key up.
	if data.SteamAPIKeyWOVersion.IsNull() {
		data.SteamAPIKey = types.StringValue(s.SteamAPIKey)
	}

	data.ChromeExecutable = types.StringValue(s.ChromeExecutable)
	// Uptime Kuma 2.x does not know these settings and does not return them,
	// unless something stored them there.
	data.PrometheusAPIEnabled = types.BoolPointerValue(s.PrometheusAPIEnabled)
	data.APIEnabled = types.BoolPointerValue(s.APIEnabled)

	tlsDays, tlsDiags := types.ListValueFrom(ctx, types.Int64Type, s.TLSExpiryNotifyDays)
	diags.Append(tlsDiags...)
	data.TLSExpiryNotifyDays = tlsDays
}

// mergeSettingsFromPlan overlays user-specified plan values onto
// the current server settings, preserving unspecified fields.
func mergeSettingsFromPlan(
	ctx context.Context,
	data *SettingsResourceModel,
	current *settings.Settings,
	diags *diag.Diagnostics,
) settings.Settings {
	merged := *current

	mergeStringFields(data, &merged)
	mergeBoolFields(data, &merged)
	mergeNumericAndListFields(ctx, data, &merged, diags)

	return merged
}

// mergeStringFields overlays string plan values onto the merged settings.
func mergeStringFields(data *SettingsResourceModel, merged *settings.Settings) {
	if !data.ServerTimezone.IsNull() && !data.ServerTimezone.IsUnknown() {
		merged.ServerTimezone = data.ServerTimezone.ValueString()
	}

	if !data.EntryPage.IsNull() && !data.EntryPage.IsUnknown() {
		merged.EntryPage = data.EntryPage.ValueString()
	}

	if !data.PrimaryBaseURL.IsNull() && !data.PrimaryBaseURL.IsUnknown() {
		merged.PrimaryBaseURL = data.PrimaryBaseURL.ValueString()
	}

	if !data.SteamAPIKey.IsNull() && !data.SteamAPIKey.IsUnknown() {
		merged.SteamAPIKey = data.SteamAPIKey.ValueString()
	}

	if !data.ChromeExecutable.IsNull() && !data.ChromeExecutable.IsUnknown() {
		merged.ChromeExecutable = data.ChromeExecutable.ValueString()
	}
}

// mergeBoolFields overlays boolean plan values onto the merged settings.
func mergeBoolFields(data *SettingsResourceModel, merged *settings.Settings) {
	if !data.CheckUpdate.IsNull() && !data.CheckUpdate.IsUnknown() {
		merged.CheckUpdate = data.CheckUpdate.ValueBool()
	}

	if !data.SearchEngineIndex.IsNull() && !data.SearchEngineIndex.IsUnknown() {
		merged.SearchEngineIndex = data.SearchEngineIndex.ValueBool()
	}

	if !data.NSCD.IsNull() && !data.NSCD.IsUnknown() {
		merged.NSCD = data.NSCD.ValueBool()
	}

	if !data.TrustProxy.IsNull() && !data.TrustProxy.IsUnknown() {
		merged.TrustProxy = data.TrustProxy.ValueBool()
	}

	// An unconfigured (null or unknown) value keeps what GetSettings returned
	// and sends it back: if prometheusApiEnabled were left out while the server
	// has it set to true, the server would take that for a change and stop its
	// event loop lag sampling until the next request to /metrics.
	if !data.PrometheusAPIEnabled.IsNull() && !data.PrometheusAPIEnabled.IsUnknown() {
		merged.PrometheusAPIEnabled = data.PrometheusAPIEnabled.ValueBoolPointer()
	}

	if !data.APIEnabled.IsNull() && !data.APIEnabled.IsUnknown() {
		merged.APIEnabled = data.APIEnabled.ValueBoolPointer()
	}
}

// rejectKuma3OnlyFields adds an attribute error for every setting in the
// configuration that only Uptime Kuma 3.x knows, if the server is older. Such
// a server would store the unknown key without using it. It reads the
// configuration rather than the plan: the plan also carries values over from
// state, which the user cannot remove from the configuration.
func rejectKuma3OnlyFields(ctx context.Context, server serverInfo, config tfsdk.Config, diags *diag.Diagnostics) {
	if !kumaServerBeforeV3(server) {
		return
	}

	running := "an older version"
	if version := server.ServerVersion(); version != "" {
		running = version
	}

	for _, name := range []string{"prometheus_api_enabled", "api_enabled"} {
		var value types.Bool

		diags.Append(config.GetAttribute(ctx, path.Root(name), &value)...)
		if value.IsNull() || value.IsUnknown() {
			continue
		}

		diags.AddAttributeError(
			path.Root(name),
			"Setting not supported by this Uptime Kuma server",
			fmt.Sprintf("%s needs Uptime Kuma 3.0 or later, the server runs %s. Remove it from the configuration.",
				name, running),
		)
	}
}

// mergeNumericAndListFields overlays numeric and list plan values onto the merged settings.
func mergeNumericAndListFields(
	ctx context.Context,
	data *SettingsResourceModel,
	merged *settings.Settings,
	diags *diag.Diagnostics,
) {
	if !data.KeepDataPeriodDays.IsNull() && !data.KeepDataPeriodDays.IsUnknown() {
		merged.KeepDataPeriodDays = int(data.KeepDataPeriodDays.ValueInt64())
	}

	if !data.TLSExpiryNotifyDays.IsNull() && !data.TLSExpiryNotifyDays.IsUnknown() {
		var days64 []int64
		diags.Append(data.TLSExpiryNotifyDays.ElementsAs(ctx, &days64, false)...)
		if diags.HasError() {
			return
		}

		days := make([]int, len(days64))
		for i, d := range days64 {
			days[i] = int(d)
		}

		merged.TLSExpiryNotifyDays = days
	}
}

package provider

import (
	"context"
	"fmt"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	kuma "github.com/breml/go-uptime-kuma-client"
	"github.com/breml/go-uptime-kuma-client/proxy"
)

var (
	_ resource.Resource                = &ProxyResource{}
	_ resource.ResourceWithImportState = &ProxyResource{}
)

// proxyApplyExistingDescription documents the apply_existing attribute of the proxy resource.
const proxyApplyExistingDescription = "Set this proxy on all existing monitors. This is a one-time action: it " +
	"runs when the proxy is created with `true`, or when the value changes from `false` to `true`. Other " +
	"updates do not set it again, so monitors you move to another proxy afterwards keep it. Uptime Kuma does " +
	"not store the value, so the provider does not refresh it from the server; the value in state is the one " +
	"last applied. An imported proxy starts with `false`, so the first apply of a configuration with `true` " +
	"after an import sets it on all monitors."

// NewProxyResource returns a new instance of the proxy resource.
func NewProxyResource() resource.Resource {
	return &ProxyResource{}
}

// ProxyResource defines the resource implementation.
type ProxyResource struct {
	client *kuma.Client
}

// ProxyResourceModel describes the resource data model.
type ProxyResourceModel struct {
	ID                types.Int64  `tfsdk:"id"`
	Protocol          types.String `tfsdk:"protocol"`
	Host              types.String `tfsdk:"host"`
	Port              types.Int64  `tfsdk:"port"`
	Auth              types.Bool   `tfsdk:"auth"`
	Username          types.String `tfsdk:"username"`
	Password          types.String `tfsdk:"password"`
	PasswordWO        types.String `tfsdk:"password_wo"`
	PasswordWOVersion types.String `tfsdk:"password_wo_version"`
	Active            types.Bool   `tfsdk:"active"`
	Default           types.Bool   `tfsdk:"default"`
	ApplyExisting     types.Bool   `tfsdk:"apply_existing"`
}

// Metadata returns the metadata for the resource.
func (*ProxyResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_proxy"
}

// Schema returns the schema for the resource.
func (*ProxyResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Proxy resource for managing HTTP/HTTPS/SOCKS proxies in Uptime Kuma",
		Attributes: map[string]schema.Attribute{
			"id": schema.Int64Attribute{
				Computed:            true,
				MarkdownDescription: "Proxy identifier",
				PlanModifiers: []planmodifier.Int64{
					int64planmodifier.UseStateForUnknown(),
				},
			},
			"protocol": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Proxy protocol (http, https, or socks5)",
				Validators: []validator.String{
					stringvalidator.OneOf("http", "https", "socks5"),
				},
			},
			"host": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Proxy server hostname or IP address",
			},
			"port": schema.Int64Attribute{
				Required:            true,
				MarkdownDescription: "Proxy server port",
				Validators: []validator.Int64{
					int64validator.Between(1, 65535),
				},
			},
			"auth": schema.BoolAttribute{
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(false),
				MarkdownDescription: "Whether proxy authentication is required",
			},
			"username": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Username for proxy authentication",
			},
			"password": schema.StringAttribute{
				Optional:            true,
				Sensitive:           true,
				MarkdownDescription: "Password for proxy authentication.",
			},
			"active": schema.BoolAttribute{
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(false),
				MarkdownDescription: "Enable or disable the proxy",
			},
			"default": schema.BoolAttribute{
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(false),
				MarkdownDescription: "Set as the default proxy",
			},
			"apply_existing": schema.BoolAttribute{
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(false),
				MarkdownDescription: proxyApplyExistingDescription,
			},
		},
	}
	resp.Schema.Attributes = withWriteOnlySecret(resp.Schema.Attributes, "password", "Password for proxy authentication")
}

// Configure configures the resource with the API client.
func (r *ProxyResource) Configure(
	_ context.Context,
	req resource.ConfigureRequest,
	resp *resource.ConfigureResponse,
) {
	r.client = configureClient(req.ProviderData, &resp.Diagnostics)
}

// Create creates a new resource.
func (r *ProxyResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data ProxyResourceModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Build configuration from plan.
	p := proxy.Config{
		Protocol:      data.Protocol.ValueString(),
		Host:          data.Host.ValueString(),
		Port:          int(data.Port.ValueInt64()),
		Auth:          data.Auth.ValueBool(),
		Active:        data.Active.ValueBool(),
		Default:       data.Default.ValueBool(),
		ApplyExisting: data.ApplyExisting.ValueBool(),
	}

	password := writeOnlyOrPlan(ctx, req.Config, "password", data.Password, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	if data.Auth.ValueBool() {
		if data.Username.IsNull() || data.Username.ValueString() == "" {
			resp.Diagnostics.AddError("validation error", "username is required when auth is enabled")
			return
		}

		if password == "" {
			resp.Diagnostics.AddError("validation error", "password or password_wo is required when auth is enabled")
			return
		}

		p.Username = data.Username.ValueString()
		p.Password = password
	}

	id, err := r.client.CreateProxy(ctx, p)
	// Handle error.
	if err != nil && !createdWithoutEvent(&resp.Diagnostics, err, id, "failed to create proxy") {
		return
	}

	data.ID = types.Int64Value(id)

	// Populate state.
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Read reads the current state of the resource.
func (r *ProxyResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data ProxyResourceModel

	// Get resource from state.
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	p, found, err := readWithResync(ctx, r.client, data.ID.ValueInt64(), r.client.GetProxy)
	if err != nil {
		resp.Diagnostics.AddError("failed to read proxy", err.Error())

		return
	}

	if !found {
		removeOnMiss(ctx, r.client, proxyListEvent, "proxy", resp)

		return
	}

	data.ID = types.Int64Value(p.ID)
	data.Protocol = types.StringValue(p.Protocol)
	data.Host = types.StringValue(p.Host)
	data.Port = types.Int64Value(int64(p.Port))
	data.Auth = types.BoolValue(p.Auth)
	data.Active = types.BoolValue(p.Active)
	data.Default = types.BoolValue(p.Default)
	// apply_existing is not returned by the API, so we preserve the state value; an import
	// has none and starts at the schema default false.
	data.ApplyExisting = applyExistingFromState(data.ApplyExisting)
	// password is not set from API response to avoid storing plaintext password in state
	// password is preserved from Terraform state

	if p.Auth {
		data.Username = types.StringValue(p.Username)
		// Do not overwrite password from API response - preserve from state
	} else {
		data.Username = types.StringNull()
		data.Password = types.StringNull()
	}

	// Populate state.
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Update updates the resource.
func (r *ProxyResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var data ProxyResourceModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Build configuration from plan.
	p := proxy.Config{
		ID:       data.ID.ValueInt64(),
		Protocol: data.Protocol.ValueString(),
		Host:     data.Host.ValueString(),
		Port:     int(data.Port.ValueInt64()),
		Auth:     data.Auth.ValueBool(),
		Active:   data.Active.ValueBool(),
		Default:  data.Default.ValueBool(),
		// Uptime Kuma points every monitor at the proxy each time it is saved
		// with applyExisting true, so only a false to true change sends it.
		ApplyExisting: applyExistingOnUpdate(ctx, req, &resp.Diagnostics),
	}

	password := writeOnlyOrPlan(ctx, req.Config, "password", data.Password, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	if data.Auth.ValueBool() {
		if data.Username.IsNull() || data.Username.ValueString() == "" {
			resp.Diagnostics.AddError("validation error", "username is required when auth is enabled")
			return
		}

		if password == "" {
			resp.Diagnostics.AddError("validation error", "password or password_wo is required when auth is enabled")
			return
		}

		p.Username = data.Username.ValueString()
		p.Password = password
	}

	err := r.client.UpdateProxy(ctx, p)
	if err != nil && !updatedWithoutEvent(&resp.Diagnostics, err, "failed to update proxy") {
		return
	}

	// Populate state.
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Delete deletes the resource.
func (r *ProxyResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var data ProxyResourceModel

	// Get resource from state.
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	err := r.client.DeleteProxy(ctx, data.ID.ValueInt64())
	deletedWithoutEvent(&resp.Diagnostics, err, "failed to delete proxy")
}

// ImportState imports an existing proxy by ID. Read does not refresh the password, so an
// imported proxy with authentication has no password in state until the next apply sets it.
func (*ProxyResource) ImportState(
	ctx context.Context,
	req resource.ImportStateRequest,
	resp *resource.ImportStateResponse,
) {
	id, err := strconv.ParseInt(req.ID, 10, 64)
	if err != nil {
		resp.Diagnostics.AddError(
			"Invalid Import ID",
			fmt.Sprintf("Import ID must be a valid integer, got: %s", req.ID),
		)

		return
	}

	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
}

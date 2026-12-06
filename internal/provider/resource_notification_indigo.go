package provider

import (
	"context"
	"fmt"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"

	kuma "github.com/breml/go-uptime-kuma-client"
	"github.com/breml/go-uptime-kuma-client/notification"
)

var (
	_ resource.Resource                   = &NotificationIndigoResource{}
	_ resource.ResourceWithImportState    = &NotificationIndigoResource{}
	_ resource.ResourceWithValidateConfig = &NotificationIndigoResource{}
)

// NewNotificationIndigoResource returns a new instance of the Indigo notification resource.
func NewNotificationIndigoResource() resource.Resource {
	return &NotificationIndigoResource{}
}

// NotificationIndigoResource defines the resource implementation.
type NotificationIndigoResource struct {
	client *kuma.Client
}

// NotificationIndigoResourceModel describes the resource data model.
type NotificationIndigoResourceModel struct {
	NotificationBaseModel

	URL             types.String `tfsdk:"url"`
	APIKey          types.String `tfsdk:"api_key"`
	APIKeyWO        types.String `tfsdk:"api_key_wo"`
	APIKeyWOVersion types.String `tfsdk:"api_key_wo_version"`
	IgnoreTLSError  types.Bool   `tfsdk:"ignore_tls_error"`
	VariableID      types.Int64  `tfsdk:"variable_id"`
	ActionGroupID   types.Int64  `tfsdk:"action_group_id"`
}

// Metadata returns the metadata for the resource.
func (*NotificationIndigoResource) Metadata(
	_ context.Context,
	req resource.MetadataRequest,
	resp *resource.MetadataResponse,
) {
	resp.TypeName = req.ProviderTypeName + "_notification_indigo"
}

// Schema returns the schema for the resource.
func (*NotificationIndigoResource) Schema(
	_ context.Context,
	_ resource.SchemaRequest,
	resp *resource.SchemaResponse,
) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Indigo notification resource. Indigo is a home automation server; Uptime Kuma " +
			"writes the alert message to an Indigo variable, executes an Indigo action group, or both. " +
			"At least one of `variable_id` and `action_group_id` must be set. Sending requires " +
			"Uptime Kuma 3.0 or later.",
		Attributes: withNotificationBaseAttributes(map[string]schema.Attribute{
			"url": schema.StringAttribute{
				MarkdownDescription: "Base URL of the Indigo Reflector or Indigo Web Server. Uptime Kuma strips " +
					"trailing slashes and posts the command to `<url>/v2/api/command`.",
				Required: true,
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
				},
			},
			"api_key": schema.StringAttribute{
				MarkdownDescription: "Indigo API key, sent as a bearer token in the `Authorization` header",
				Required:            true,
				Sensitive:           true,
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
				},
			},
			"ignore_tls_error": schema.BoolAttribute{
				MarkdownDescription: "Skip the TLS certificate verification, for an Indigo Web Server with a " +
					"self-signed certificate. When null, Uptime Kuma verifies the certificate.",
				Optional: true,
			},
			"variable_id": schema.Int64Attribute{
				MarkdownDescription: "ID of the Indigo variable that receives the alert message. Must be at least 1.",
				Optional:            true,
				Validators: []validator.Int64{
					int64validator.AtLeast(1),
				},
			},
			"action_group_id": schema.Int64Attribute{
				MarkdownDescription: "ID of the Indigo action group to execute. When `variable_id` is set too, " +
					"the variable is written first, so the action group can read the message. Must be at least 1.",
				Optional: true,
				Validators: []validator.Int64{
					int64validator.AtLeast(1),
				},
			},
		}),
	}

	resp.Schema.Attributes = withWriteOnlySecret(
		resp.Schema.Attributes,
		"api_key",
		"Indigo API key",
	)
}

// Configure configures the Indigo notification resource with the API client.
func (r *NotificationIndigoResource) Configure(
	_ context.Context,
	req resource.ConfigureRequest,
	resp *resource.ConfigureResponse,
) {
	r.client = configureClient(req.ProviderData, &resp.Diagnostics)
}

// ValidateConfig validates the configuration for the Indigo notification resource.
//
// Uptime Kuma accepts an Indigo notification without any target on save and only fails when an
// alert is sent, so the check is done here to fail at plan time instead.
func (*NotificationIndigoResource) ValidateConfig(
	ctx context.Context,
	req resource.ValidateConfigRequest,
	resp *resource.ValidateConfigResponse,
) {
	var config NotificationIndigoResourceModel

	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)

	if resp.Diagnostics.HasError() {
		return
	}

	validateIndigoTarget(&config, &resp.Diagnostics)
}

// validateIndigoTarget reports a configuration with neither variable_id nor action_group_id.
func validateIndigoTarget(config *NotificationIndigoResourceModel, diags *diag.Diagnostics) {
	if config.VariableID.IsUnknown() || config.ActionGroupID.IsUnknown() {
		// A value only known after apply may still provide the target.
		return
	}

	if config.VariableID.IsNull() && config.ActionGroupID.IsNull() {
		diags.Append(diag.NewAttributeErrorDiagnostic(
			path.Root("variable_id"),
			"Missing Attribute Configuration",
			"At least one of \"variable_id\" and \"action_group_id\" must be set. "+
				"Without either, Uptime Kuma has nothing to send the alert to.",
		))
	}
}

// indigoFromModel builds the Indigo notification from the planned model, taking the API key from
// its write-only variant when that is set.
func indigoFromModel(
	ctx context.Context,
	data *NotificationIndigoResourceModel,
	config tfsdk.Config,
	base notification.Base,
	diags *diag.Diagnostics,
) notification.Indigo {
	return notification.Indigo{
		Base: base,
		IndigoDetails: notification.IndigoDetails{
			URL:            data.URL.ValueString(),
			APIKey:         writeOnlyOrPlan(ctx, config, "api_key", data.APIKey, diags),
			IgnoreTLSError: data.IgnoreTLSError.ValueBoolPointer(),
			VariableID:     data.VariableID.ValueInt64Pointer(),
			ActionGroupID:  data.ActionGroupID.ValueInt64Pointer(),
		},
	}
}

// Create creates a new Indigo notification resource.
func (r *NotificationIndigoResource) Create(
	ctx context.Context,
	req resource.CreateRequest,
	resp *resource.CreateResponse,
) {
	var data NotificationIndigoResourceModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)

	if resp.Diagnostics.HasError() {
		return
	}

	indigo := indigoFromModel(ctx, &data, req.Config, notification.Base{
		ApplyExisting: data.ApplyExisting.ValueBool(),
		IsDefault:     data.IsDefault.ValueBool(),
		IsActive:      true,
		Name:          data.Name.ValueString(),
	}, &resp.Diagnostics)

	if resp.Diagnostics.HasError() {
		return
	}

	id, err := r.client.CreateNotification(ctx, indigo)
	// Handle error.
	if err != nil && !createdWithoutEvent(&resp.Diagnostics, err, id, "failed to create notification") {
		return
	}

	tflog.Info(ctx, "Got ID", map[string]any{"id": id})

	data.ID = types.Int64Value(id)

	// Populate state.
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Read reads the current state of the Indigo notification resource.
func (r *NotificationIndigoResource) Read(
	ctx context.Context,
	req resource.ReadRequest,
	resp *resource.ReadResponse,
) {
	var data NotificationIndigoResourceModel

	// Get resource from state.
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)

	if resp.Diagnostics.HasError() {
		return
	}

	id := data.ID.ValueInt64()

	base, found := readNotification(ctx, r.client, id, notification.IndigoDetails{}.Type(), &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	if !found {
		removeOnMiss(ctx, r.client, notificationListEvent, "notification", resp)

		return
	}

	indigo := notification.Indigo{}
	err := base.As(&indigo)
	// Handle error.
	if err != nil {
		resp.Diagnostics.AddError(
			fmt.Sprintf("failed to convert notification to type %q", notification.IndigoDetails{}.Type()),
			err.Error(),
		)
		return
	}

	data.ID = types.Int64Value(id)
	data.Name = types.StringValue(indigo.Name)
	data.IsDefault = types.BoolValue(indigo.IsDefault)
	data.ApplyExisting = applyExistingFromState(data.ApplyExisting)

	data.URL = types.StringValue(indigo.URL)

	if data.APIKeyWOVersion.IsNull() {
		data.APIKey = types.StringValue(indigo.APIKey)
	}

	data.IgnoreTLSError = types.BoolPointerValue(indigo.IgnoreTLSError)
	data.VariableID = types.Int64PointerValue(indigo.VariableID)
	data.ActionGroupID = types.Int64PointerValue(indigo.ActionGroupID)

	// Populate state.
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Update updates the Indigo notification resource.
func (r *NotificationIndigoResource) Update(
	ctx context.Context,
	req resource.UpdateRequest,
	resp *resource.UpdateResponse,
) {
	var data NotificationIndigoResourceModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)

	if resp.Diagnostics.HasError() {
		return
	}

	applyExisting := applyExistingOnUpdate(ctx, req, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	indigo := indigoFromModel(ctx, &data, req.Config, notification.Base{
		ID:            data.ID.ValueInt64(),
		ApplyExisting: applyExisting,
		IsDefault:     data.IsDefault.ValueBool(),
		IsActive:      true,
		Name:          data.Name.ValueString(),
	}, &resp.Diagnostics)

	if resp.Diagnostics.HasError() {
		return
	}

	err := r.client.UpdateNotification(ctx, indigo)
	if err != nil && !updatedWithoutEvent(&resp.Diagnostics, err, "failed to update notification") {
		return
	}

	// Populate state.
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Delete deletes the Indigo notification resource.
func (r *NotificationIndigoResource) Delete(
	ctx context.Context,
	req resource.DeleteRequest,
	resp *resource.DeleteResponse,
) {
	var data NotificationIndigoResourceModel

	// Get resource from state.
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)

	if resp.Diagnostics.HasError() {
		return
	}

	err := r.client.DeleteNotification(ctx, data.ID.ValueInt64())
	deletedWithoutEvent(&resp.Diagnostics, err, "failed to delete notification")
}

// ImportState imports an existing resource by ID.
func (*NotificationIndigoResource) ImportState(
	ctx context.Context,
	req resource.ImportStateRequest,
	resp *resource.ImportStateResponse,
) {
	id, err := strconv.ParseInt(req.ID, 10, 64)
	// Handle error.
	if err != nil {
		resp.Diagnostics.AddError(
			"Invalid Import ID",
			fmt.Sprintf("Import ID must be a valid integer, got: %s", req.ID),
		)
		return
	}

	// Populate state.
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
}

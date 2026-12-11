package provider

import (
	"context"
	"fmt"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"

	kuma "github.com/breml/go-uptime-kuma-client"
	"github.com/breml/go-uptime-kuma-client/notification"
)

var (
	_ resource.Resource                = &NotificationOpsiMateResource{}
	_ resource.ResourceWithImportState = &NotificationOpsiMateResource{}
)

// NewNotificationOpsiMateResource returns a new instance of the OpsiMate notification resource.
func NewNotificationOpsiMateResource() resource.Resource {
	return &NotificationOpsiMateResource{}
}

// NotificationOpsiMateResource defines the resource implementation.
type NotificationOpsiMateResource struct {
	client *kuma.Client
}

// NotificationOpsiMateResourceModel describes the resource data model.
type NotificationOpsiMateResourceModel struct {
	NotificationBaseModel

	URL               types.String `tfsdk:"url"`
	APIToken          types.String `tfsdk:"api_token"`
	APITokenWO        types.String `tfsdk:"api_token_wo"`
	APITokenWOVersion types.String `tfsdk:"api_token_wo_version"`
}

// Metadata returns the metadata for the resource.
func (*NotificationOpsiMateResource) Metadata(
	_ context.Context,
	req resource.MetadataRequest,
	resp *resource.MetadataResponse,
) {
	resp.TypeName = req.ProviderTypeName + "_notification_opsimate"
}

// Schema returns the schema for the resource.
func (*NotificationOpsiMateResource) Schema(
	_ context.Context,
	_ resource.SchemaRequest,
	resp *resource.SchemaResponse,
) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "OpsiMate notification resource. Uptime Kuma posts the heartbeat, the monitor " +
			"and the message to the custom alert endpoint of an OpsiMate server. Sending requires " +
			"Uptime Kuma 3.0.0-beta.1 or later.",
		Attributes: withNotificationBaseAttributes(map[string]schema.Attribute{
			"url": schema.StringAttribute{
				MarkdownDescription: "The base URL of the OpsiMate API, with an `http://` or `https://` " +
					"scheme. It points at the port of the OpsiMate server, not at the one of its web UI " +
					"(e.g. `https://opsimate.example.com:3001`). Uptime Kuma strips one trailing slash and " +
					"appends `/api/v1/alerts/custom/uptimekuma`.",
				Required: true,
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
					validateURL(),
				},
			},
			"api_token": schema.StringAttribute{
				MarkdownDescription: "The `API_TOKEN` setting of the OpsiMate server, sent in the " +
					"`x-api-token` header.",
				Required:  true,
				Sensitive: true,
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
				},
			},
		}),
	}

	resp.Schema.Attributes = withWriteOnlySecret(resp.Schema.Attributes, "api_token", "The OpsiMate API token")
}

// Configure configures the OpsiMate notification resource with the API client.
func (r *NotificationOpsiMateResource) Configure(
	_ context.Context,
	req resource.ConfigureRequest,
	resp *resource.ConfigureResponse,
) {
	r.client = configureClient(req.ProviderData, &resp.Diagnostics)
}

// Create creates a new OpsiMate notification resource.
func (r *NotificationOpsiMateResource) Create(
	ctx context.Context,
	req resource.CreateRequest,
	resp *resource.CreateResponse,
) {
	var data NotificationOpsiMateResourceModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)

	if resp.Diagnostics.HasError() {
		return
	}

	opsiMate := opsiMateFromModel(&data)
	opsiMate.APIToken = writeOnlyOrPlan(ctx, req.Config, "api_token", data.APIToken, &resp.Diagnostics)

	if resp.Diagnostics.HasError() {
		return
	}

	id, err := r.client.CreateNotification(ctx, opsiMate)
	// Handle error.
	if err != nil && !createdWithoutEvent(&resp.Diagnostics, err, id, "failed to create notification") {
		return
	}

	data.ID = types.Int64Value(id)

	tflog.Info(ctx, "Got ID", map[string]any{"id": id})

	// Populate state.
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Read reads the current state of the OpsiMate notification resource.
func (r *NotificationOpsiMateResource) Read(
	ctx context.Context,
	req resource.ReadRequest,
	resp *resource.ReadResponse,
) {
	var data NotificationOpsiMateResourceModel

	// Get resource from state.
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)

	if resp.Diagnostics.HasError() {
		return
	}

	id := data.ID.ValueInt64()

	base, found := readNotification(ctx, r.client, id, notification.OpsiMateDetails{}.Type(), &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	if !found {
		removeOnMiss(ctx, r.client, notificationListEvent, "notification", resp)

		return
	}

	opsiMate := notification.OpsiMate{}
	err := base.As(&opsiMate)
	// Handle error.
	if err != nil {
		resp.Diagnostics.AddError(
			fmt.Sprintf("failed to convert notification to type %q", notification.OpsiMateDetails{}.Type()),
			err.Error(),
		)
		return
	}

	data.ID = types.Int64Value(id)
	data.Name = types.StringValue(opsiMate.Name)
	data.IsDefault = types.BoolValue(opsiMate.IsDefault)
	data.ApplyExisting = applyExistingFromState(data.ApplyExisting)

	data.URL = types.StringValue(opsiMate.URL)

	if data.APITokenWOVersion.IsNull() {
		data.APIToken = types.StringValue(opsiMate.APIToken)
	}

	// Populate state.
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Update updates the OpsiMate notification resource.
func (r *NotificationOpsiMateResource) Update(
	ctx context.Context,
	req resource.UpdateRequest,
	resp *resource.UpdateResponse,
) {
	var data NotificationOpsiMateResourceModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)

	if resp.Diagnostics.HasError() {
		return
	}

	applyExisting := applyExistingOnUpdate(ctx, req, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	id := data.ID.ValueInt64()
	if id == 0 {
		resp.Diagnostics.AddError(
			"Invalid resource state",
			"Cannot update notification: resource ID is missing from state. This is a provider bug.",
		)

		return
	}

	opsiMate := opsiMateFromModel(&data)
	opsiMate.ApplyExisting = applyExisting
	opsiMate.ID = id
	opsiMate.APIToken = writeOnlyOrPlan(ctx, req.Config, "api_token", data.APIToken, &resp.Diagnostics)

	if resp.Diagnostics.HasError() {
		return
	}

	err := r.client.UpdateNotification(ctx, opsiMate)
	if err != nil && !updatedWithoutEvent(&resp.Diagnostics, err, "failed to update notification") {
		return
	}

	// Populate state.
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Delete deletes the OpsiMate notification resource.
func (r *NotificationOpsiMateResource) Delete(
	ctx context.Context,
	req resource.DeleteRequest,
	resp *resource.DeleteResponse,
) {
	var data NotificationOpsiMateResourceModel

	// Get resource from state.
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)

	if resp.Diagnostics.HasError() {
		return
	}

	err := r.client.DeleteNotification(ctx, data.ID.ValueInt64())
	deletedWithoutEvent(&resp.Diagnostics, err, "failed to delete notification")
}

// ImportState imports an existing resource by ID.
func (*NotificationOpsiMateResource) ImportState(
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

// opsiMateFromModel builds an OpsiMate notification from the resource model.
func opsiMateFromModel(data *NotificationOpsiMateResourceModel) notification.OpsiMate {
	return notification.OpsiMate{
		Base: notification.Base{
			ApplyExisting: data.ApplyExisting.ValueBool(),
			IsDefault:     data.IsDefault.ValueBool(),
			IsActive:      true,
			Name:          data.Name.ValueString(),
		},
		OpsiMateDetails: notification.OpsiMateDetails{
			URL:      data.URL.ValueString(),
			APIToken: data.APIToken.ValueString(),
		},
	}
}

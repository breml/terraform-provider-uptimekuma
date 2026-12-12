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
	_ resource.Resource                = &NotificationTrigvResource{}
	_ resource.ResourceWithImportState = &NotificationTrigvResource{}
)

// NewNotificationTrigvResource returns a new instance of the Trigv notification resource.
func NewNotificationTrigvResource() resource.Resource {
	return &NotificationTrigvResource{}
}

// NotificationTrigvResource defines the resource implementation.
type NotificationTrigvResource struct {
	client *kuma.Client
}

// NotificationTrigvResourceModel describes the resource data model.
type NotificationTrigvResourceModel struct {
	NotificationBaseModel

	APIKey          types.String `tfsdk:"api_key"`
	APIKeyWO        types.String `tfsdk:"api_key_wo"`
	APIKeyWOVersion types.String `tfsdk:"api_key_wo_version"`
	Channel         types.String `tfsdk:"channel"`
}

// Metadata returns the metadata for the resource.
func (*NotificationTrigvResource) Metadata(
	_ context.Context,
	req resource.MetadataRequest,
	resp *resource.MetadataResponse,
) {
	resp.TypeName = req.ProviderTypeName + "_notification_trigv"
}

// Schema returns the schema for the resource.
func (*NotificationTrigvResource) Schema(
	_ context.Context,
	_ resource.SchemaRequest,
	resp *resource.SchemaResponse,
) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Trigv notification resource. Uptime Kuma posts an event to the hosted Trigv " +
			"API at `https://api.trigv.com/v1/events`. The event level, title and URL are derived from the " +
			"heartbeat and the monitor. Sending requires Uptime Kuma 3.0.0-beta.1 or later.",
		Attributes: withNotificationBaseAttributes(map[string]schema.Attribute{
			"api_key": schema.StringAttribute{
				MarkdownDescription: "The Trigv API key, sent as an `Authorization: Bearer` header.",
				Required:            true,
				Sensitive:           true,
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
				},
			},
			"channel": schema.StringAttribute{
				MarkdownDescription: "The Trigv channel the events are posted to, 1 to 120 characters as " +
					"limited by the Uptime Kuma form. If unset, Uptime Kuma falls back to `general`.",
				Optional: true,
				Validators: []validator.String{
					stringvalidator.LengthBetween(1, 120),
				},
			},
		}),
	}

	resp.Schema.Attributes = withWriteOnlySecret(resp.Schema.Attributes, "api_key", "The Trigv API key")
}

// Configure configures the Trigv notification resource with the API client.
func (r *NotificationTrigvResource) Configure(
	_ context.Context,
	req resource.ConfigureRequest,
	resp *resource.ConfigureResponse,
) {
	r.client = configureClient(req.ProviderData, &resp.Diagnostics)
}

// Create creates a new Trigv notification resource.
func (r *NotificationTrigvResource) Create(
	ctx context.Context,
	req resource.CreateRequest,
	resp *resource.CreateResponse,
) {
	var data NotificationTrigvResourceModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)

	if resp.Diagnostics.HasError() {
		return
	}

	trigv := trigvFromModel(&data)
	trigv.APIKey = writeOnlyOrPlan(ctx, req.Config, "api_key", data.APIKey, &resp.Diagnostics)

	if resp.Diagnostics.HasError() {
		return
	}

	id, err := r.client.CreateNotification(ctx, trigv)
	// Handle error.
	if err != nil && !createdWithoutEvent(&resp.Diagnostics, err, id, "failed to create notification") {
		return
	}

	data.ID = types.Int64Value(id)

	tflog.Info(ctx, "Got ID", map[string]any{"id": id})

	// Populate state.
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Read reads the current state of the Trigv notification resource.
func (r *NotificationTrigvResource) Read(
	ctx context.Context,
	req resource.ReadRequest,
	resp *resource.ReadResponse,
) {
	var data NotificationTrigvResourceModel

	// Get resource from state.
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)

	if resp.Diagnostics.HasError() {
		return
	}

	id := data.ID.ValueInt64()

	base, found := readNotification(ctx, r.client, id, notification.TrigvDetails{}.Type(), &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	if !found {
		removeOnMiss(ctx, r.client, notificationListEvent, "notification", resp)

		return
	}

	trigv := notification.Trigv{}
	err := base.As(&trigv)
	// Handle error.
	if err != nil {
		resp.Diagnostics.AddError(
			fmt.Sprintf("failed to convert notification to type %q", notification.TrigvDetails{}.Type()),
			err.Error(),
		)
		return
	}

	data.ID = types.Int64Value(id)
	data.Name = types.StringValue(trigv.Name)
	data.IsDefault = types.BoolValue(trigv.IsDefault)
	data.ApplyExisting = applyExistingFromState(data.ApplyExisting)

	if data.APIKeyWOVersion.IsNull() {
		data.APIKey = types.StringValue(trigv.APIKey)
	}

	// Channel (JSON trigvChannel) is a *string, so omitempty drops it only when it is nil, not
	// when it points at the empty string. A channel cleared in the Uptime Kuma UI comes back as
	// "", and keeping that in state against a null configuration would be a perpetual diff.
	if trigv.Channel == nil || *trigv.Channel == "" {
		data.Channel = types.StringNull()
	} else {
		data.Channel = types.StringValue(*trigv.Channel)
	}

	// Populate state.
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Update updates the Trigv notification resource.
func (r *NotificationTrigvResource) Update(
	ctx context.Context,
	req resource.UpdateRequest,
	resp *resource.UpdateResponse,
) {
	var data NotificationTrigvResourceModel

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

	trigv := trigvFromModel(&data)
	trigv.ApplyExisting = applyExisting
	trigv.ID = id
	trigv.APIKey = writeOnlyOrPlan(ctx, req.Config, "api_key", data.APIKey, &resp.Diagnostics)

	if resp.Diagnostics.HasError() {
		return
	}

	err := r.client.UpdateNotification(ctx, trigv)
	if err != nil && !updatedWithoutEvent(&resp.Diagnostics, err, "failed to update notification") {
		return
	}

	// Populate state.
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Delete deletes the Trigv notification resource.
func (r *NotificationTrigvResource) Delete(
	ctx context.Context,
	req resource.DeleteRequest,
	resp *resource.DeleteResponse,
) {
	var data NotificationTrigvResourceModel

	// Get resource from state.
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)

	if resp.Diagnostics.HasError() {
		return
	}

	err := r.client.DeleteNotification(ctx, data.ID.ValueInt64())
	deletedWithoutEvent(&resp.Diagnostics, err, "failed to delete notification")
}

// ImportState imports an existing resource by ID.
func (*NotificationTrigvResource) ImportState(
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

// trigvFromModel builds a Trigv notification from the resource model.
//
// Channel (JSON trigvChannel) is omitempty, so a null channel maps to nil, which keeps it out of the
// request entirely and lets Uptime Kuma fall back to the "general" channel.
func trigvFromModel(data *NotificationTrigvResourceModel) notification.Trigv {
	return notification.Trigv{
		Base: notification.Base{
			ApplyExisting: data.ApplyExisting.ValueBool(),
			IsDefault:     data.IsDefault.ValueBool(),
			IsActive:      true,
			Name:          data.Name.ValueString(),
		},
		TrigvDetails: notification.TrigvDetails{
			APIKey:  data.APIKey.ValueString(),
			Channel: strToPtr(data.Channel),
		},
	}
}

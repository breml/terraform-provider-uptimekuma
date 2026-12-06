package provider

import (
	"context"
	"fmt"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"

	kuma "github.com/breml/go-uptime-kuma-client"
	"github.com/breml/go-uptime-kuma-client/notification"
)

var (
	_ resource.Resource                = &NotificationSMSManagerResource{}
	_ resource.ResourceWithImportState = &NotificationSMSManagerResource{}
)

// NewNotificationSMSManagerResource returns a new instance of the SMS Manager notification resource.
func NewNotificationSMSManagerResource() resource.Resource {
	return &NotificationSMSManagerResource{}
}

// NotificationSMSManagerResource defines the resource implementation.
type NotificationSMSManagerResource struct {
	client *kuma.Client
}

// NotificationSMSManagerResourceModel describes the resource data model.
type NotificationSMSManagerResourceModel struct {
	NotificationBaseModel

	APIKey          types.String `tfsdk:"api_key"`
	APIKeyWO        types.String `tfsdk:"api_key_wo"`
	APIKeyWOVersion types.String `tfsdk:"api_key_wo_version"`
	Numbers         types.String `tfsdk:"numbers"`
	MessageType     types.String `tfsdk:"message_type"`
}

// Metadata returns the metadata for the resource.
func (*NotificationSMSManagerResource) Metadata(
	_ context.Context,
	req resource.MetadataRequest,
	resp *resource.MetadataResponse,
) {
	resp.TypeName = req.ProviderTypeName + "_notification_smsmanager"
}

// Schema returns the schema for the resource.
func (*NotificationSMSManagerResource) Schema(
	_ context.Context,
	_ resource.SchemaRequest,
	resp *resource.SchemaResponse,
) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "SMS Manager notification resource",
		Attributes: withNotificationBaseAttributes(map[string]schema.Attribute{
			"api_key": schema.StringAttribute{
				MarkdownDescription: "SMS Manager API key for authentication",
				Required:            true,
				Sensitive:           true,
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
				},
			},
			"numbers": schema.StringAttribute{
				MarkdownDescription: "Recipient phone number. Up to Uptime Kuma 3.0.0-beta.3, and on 2.x up to at " +
					"least 2.5.13, the server does not URL-encode the number or the message, so a `&`, `#` or `+` " +
					"in either cuts them off or is misread.",
				Required: true,
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
				},
			},
			"message_type": schema.StringAttribute{
				MarkdownDescription: "Message gateway type. Takes effect as of Uptime Kuma 3.0; 2.x servers up to " +
					"at least 2.5.13 store it, but always send `undefined` as the gateway.",
				Optional: true,
				Computed: true,
				Default:  stringdefault.StaticString("sms"),
			},
		}),
	}

	resp.Schema.Attributes = withWriteOnlySecret(resp.Schema.Attributes, "api_key", "SMSManager API key")
}

// Configure configures the SMS Manager notification resource with the API client.
func (r *NotificationSMSManagerResource) Configure(
	_ context.Context,
	req resource.ConfigureRequest,
	resp *resource.ConfigureResponse,
) {
	r.client = configureClient(req.ProviderData, &resp.Diagnostics)
}

// Create creates a new SMS Manager notification resource.
func (r *NotificationSMSManagerResource) Create(
	ctx context.Context,
	req resource.CreateRequest,
	resp *resource.CreateResponse,
) {
	var data NotificationSMSManagerResourceModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)

	if resp.Diagnostics.HasError() {
		return
	}

	smsmanager := notification.SMSManager{
		Base: notification.Base{
			ApplyExisting: data.ApplyExisting.ValueBool(),
			IsDefault:     data.IsDefault.ValueBool(),
			IsActive:      true,
			Name:          data.Name.ValueString(),
		},
		SMSManagerDetails: notification.SMSManagerDetails{
			APIKey:      writeOnlyOrPlan(ctx, req.Config, "api_key", data.APIKey, &resp.Diagnostics),
			Numbers:     data.Numbers.ValueString(),
			MessageType: data.MessageType.ValueString(),
		},
	}

	if resp.Diagnostics.HasError() {
		return
	}

	id, err := r.client.CreateNotification(ctx, smsmanager)
	// Handle error.
	if err != nil && !createdWithoutEvent(&resp.Diagnostics, err, id, "failed to create notification") {
		return
	}

	tflog.Info(ctx, "Got ID", map[string]any{"id": id})

	data.ID = types.Int64Value(id)

	// Populate state.
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Read reads the current state of the SMS Manager notification resource.
func (r *NotificationSMSManagerResource) Read(
	ctx context.Context,
	req resource.ReadRequest,
	resp *resource.ReadResponse,
) {
	var data NotificationSMSManagerResourceModel

	// Get resource from state.
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)

	if resp.Diagnostics.HasError() {
		return
	}

	id := data.ID.ValueInt64()

	base, found := readNotification(ctx, r.client, id, notification.SMSManagerDetails{}.Type(), &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	if !found {
		removeOnMiss(ctx, r.client, notificationListEvent, "notification", resp)

		return
	}

	smsmanager := notification.SMSManager{}
	err := base.As(&smsmanager)
	// Handle error.
	if err != nil {
		resp.Diagnostics.AddError(
			fmt.Sprintf("failed to convert notification to type %q", notification.SMSManagerDetails{}.Type()),
			err.Error(),
		)
		return
	}

	data.ID = types.Int64Value(id)
	data.Name = types.StringValue(smsmanager.Name)
	data.IsDefault = types.BoolValue(smsmanager.IsDefault)
	data.ApplyExisting = applyExistingFromState(data.ApplyExisting)

	// Preserve existing APIKey from state if the API does not return a usable value.
	if data.APIKeyWOVersion.IsNull() && smsmanager.APIKey != "" {
		data.APIKey = types.StringValue(smsmanager.APIKey)
	}

	data.Numbers = types.StringValue(smsmanager.Numbers)
	data.MessageType = types.StringValue(smsmanager.MessageType)

	// Populate state.
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Update updates the SMS Manager notification resource.
func (r *NotificationSMSManagerResource) Update(
	ctx context.Context,
	req resource.UpdateRequest,
	resp *resource.UpdateResponse,
) {
	var data NotificationSMSManagerResourceModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)

	if resp.Diagnostics.HasError() {
		return
	}

	applyExisting := applyExistingOnUpdate(ctx, req, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	smsmanager := notification.SMSManager{
		Base: notification.Base{
			ID:            data.ID.ValueInt64(),
			ApplyExisting: applyExisting,
			IsDefault:     data.IsDefault.ValueBool(),
			IsActive:      true,
			Name:          data.Name.ValueString(),
		},
		SMSManagerDetails: notification.SMSManagerDetails{
			APIKey:      writeOnlyOrPlan(ctx, req.Config, "api_key", data.APIKey, &resp.Diagnostics),
			Numbers:     data.Numbers.ValueString(),
			MessageType: data.MessageType.ValueString(),
		},
	}

	if resp.Diagnostics.HasError() {
		return
	}

	err := r.client.UpdateNotification(ctx, smsmanager)
	if err != nil && !updatedWithoutEvent(&resp.Diagnostics, err, "failed to update notification") {
		return
	}

	// Populate state.
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Delete deletes the SMS Manager notification resource.
func (r *NotificationSMSManagerResource) Delete(
	ctx context.Context,
	req resource.DeleteRequest,
	resp *resource.DeleteResponse,
) {
	var data NotificationSMSManagerResourceModel

	// Get resource from state.
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)

	if resp.Diagnostics.HasError() {
		return
	}

	err := r.client.DeleteNotification(ctx, data.ID.ValueInt64())
	deletedWithoutEvent(&resp.Diagnostics, err, "failed to delete notification")
}

// ImportState imports an existing resource by ID.
func (*NotificationSMSManagerResource) ImportState(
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

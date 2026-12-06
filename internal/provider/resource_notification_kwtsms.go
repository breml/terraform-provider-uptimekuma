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
	_ resource.Resource                = &NotificationKwtSMSResource{}
	_ resource.ResourceWithImportState = &NotificationKwtSMSResource{}
)

// NewNotificationKwtSMSResource returns a new instance of the kwtSMS notification resource.
func NewNotificationKwtSMSResource() resource.Resource {
	return &NotificationKwtSMSResource{}
}

// NotificationKwtSMSResource defines the resource implementation.
type NotificationKwtSMSResource struct {
	client *kuma.Client
}

// NotificationKwtSMSResourceModel describes the resource data model.
type NotificationKwtSMSResourceModel struct {
	NotificationBaseModel

	Username          types.String `tfsdk:"username"`
	Password          types.String `tfsdk:"password"`
	PasswordWO        types.String `tfsdk:"password_wo"`
	PasswordWOVersion types.String `tfsdk:"password_wo_version"`
	ToNumber          types.String `tfsdk:"to_number"`
	SenderID          types.String `tfsdk:"sender_id"`
	TestMode          types.Bool   `tfsdk:"test_mode"`
}

// Metadata returns the metadata for the resource.
func (*NotificationKwtSMSResource) Metadata(
	_ context.Context,
	req resource.MetadataRequest,
	resp *resource.MetadataResponse,
) {
	resp.TypeName = req.ProviderTypeName + "_notification_kwtsms"
}

// Schema returns the schema for the resource.
func (*NotificationKwtSMSResource) Schema(
	_ context.Context,
	_ resource.SchemaRequest,
	resp *resource.SchemaResponse,
) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "kwtSMS (Kuwait SMS gateway) notification resource. Sending requires " +
			"Uptime Kuma 3.0.0-beta.3 or later.",
		Attributes: withNotificationBaseAttributes(map[string]schema.Attribute{
			"username": schema.StringAttribute{
				MarkdownDescription: "The kwtSMS API username.",
				Required:            true,
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
				},
			},
			"password": schema.StringAttribute{
				MarkdownDescription: "The kwtSMS API password.",
				Required:            true,
				Sensitive:           true,
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
				},
			},
			"to_number": schema.StringAttribute{
				MarkdownDescription: "One or more recipient phone numbers in international format, separated " +
					"by comma, semicolon or newline. Uptime Kuma drops every non-digit character and a " +
					"leading `00`, keeps the numbers of 7 to 15 digits and removes duplicates. The numbers " +
					"are not validated when the notification is saved: Uptime Kuma only rejects it at send " +
					"time if no number remains.",
				Required: true,
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
				},
			},
			"sender_id": schema.StringAttribute{
				MarkdownDescription: "The sender ID shown to the recipient. The Uptime Kuma form limits it " +
					"to 11 characters. If unset, Uptime Kuma falls back to `KWT-SMS`.",
				Optional: true,
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
				},
			},
			"test_mode": schema.BoolAttribute{
				MarkdownDescription: "Send the messages in the test mode of the kwtSMS API, which accepts " +
					"them without delivering them. If unset, messages are delivered.",
				Optional: true,
			},
		}),
	}

	resp.Schema.Attributes = withWriteOnlySecret(resp.Schema.Attributes, "password", "The kwtSMS API password")
}

// Configure configures the kwtSMS notification resource with the API client.
func (r *NotificationKwtSMSResource) Configure(
	_ context.Context,
	req resource.ConfigureRequest,
	resp *resource.ConfigureResponse,
) {
	r.client = configureClient(req.ProviderData, &resp.Diagnostics)
}

// Create creates a new kwtSMS notification resource.
func (r *NotificationKwtSMSResource) Create(
	ctx context.Context,
	req resource.CreateRequest,
	resp *resource.CreateResponse,
) {
	var data NotificationKwtSMSResourceModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)

	if resp.Diagnostics.HasError() {
		return
	}

	kwtSMS := kwtSMSFromModel(&data)
	kwtSMS.Password = writeOnlyOrPlan(ctx, req.Config, "password", data.Password, &resp.Diagnostics)

	if resp.Diagnostics.HasError() {
		return
	}

	id, err := r.client.CreateNotification(ctx, kwtSMS)
	// Handle error.
	if err != nil && !createdWithoutEvent(&resp.Diagnostics, err, id, "failed to create notification") {
		return
	}

	data.ID = types.Int64Value(id)

	tflog.Info(ctx, "Got ID", map[string]any{"id": id})

	// Populate state.
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Read reads the current state of the kwtSMS notification resource.
func (r *NotificationKwtSMSResource) Read(
	ctx context.Context,
	req resource.ReadRequest,
	resp *resource.ReadResponse,
) {
	var data NotificationKwtSMSResourceModel

	// Get resource from state.
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)

	if resp.Diagnostics.HasError() {
		return
	}

	id := data.ID.ValueInt64()

	base, found := readNotification(ctx, r.client, id, notification.KwtSMSDetails{}.Type(), &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	if !found {
		removeOnMiss(ctx, r.client, notificationListEvent, "notification", resp)

		return
	}

	kwtSMS := notification.KwtSMS{}
	err := base.As(&kwtSMS)
	// Handle error.
	if err != nil {
		resp.Diagnostics.AddError(
			fmt.Sprintf("failed to convert notification to type %q", notification.KwtSMSDetails{}.Type()),
			err.Error(),
		)
		return
	}

	data.ID = types.Int64Value(id)
	data.Name = types.StringValue(kwtSMS.Name)
	data.IsDefault = types.BoolValue(kwtSMS.IsDefault)
	data.ApplyExisting = applyExistingFromState(data.ApplyExisting)

	data.Username = types.StringValue(kwtSMS.Username)

	if data.PasswordWOVersion.IsNull() {
		data.Password = types.StringValue(kwtSMS.Password)
	}

	data.ToNumber = types.StringValue(kwtSMS.ToNumber)

	// kwtsmsSenderId is a *string, so omitempty drops it only when it is nil. A sender ID cleared
	// in the Uptime Kuma UI comes back as "", which the server treats like an unset one; keeping it
	// in state against a null configuration would be a perpetual diff.
	if kwtSMS.SenderID == nil || *kwtSMS.SenderID == "" {
		data.SenderID = types.StringNull()
	} else {
		data.SenderID = types.StringValue(*kwtSMS.SenderID)
	}

	data.TestMode = boolPtrToTypes(kwtSMS.TestMode)

	// Populate state.
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Update updates the kwtSMS notification resource.
func (r *NotificationKwtSMSResource) Update(
	ctx context.Context,
	req resource.UpdateRequest,
	resp *resource.UpdateResponse,
) {
	var data NotificationKwtSMSResourceModel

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

	kwtSMS := kwtSMSFromModel(&data)
	kwtSMS.ApplyExisting = applyExisting
	kwtSMS.ID = id
	kwtSMS.Password = writeOnlyOrPlan(ctx, req.Config, "password", data.Password, &resp.Diagnostics)

	if resp.Diagnostics.HasError() {
		return
	}

	err := r.client.UpdateNotification(ctx, kwtSMS)
	if err != nil && !updatedWithoutEvent(&resp.Diagnostics, err, "failed to update notification") {
		return
	}

	// Populate state.
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Delete deletes the kwtSMS notification resource.
func (r *NotificationKwtSMSResource) Delete(
	ctx context.Context,
	req resource.DeleteRequest,
	resp *resource.DeleteResponse,
) {
	var data NotificationKwtSMSResourceModel

	// Get resource from state.
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)

	if resp.Diagnostics.HasError() {
		return
	}

	err := r.client.DeleteNotification(ctx, data.ID.ValueInt64())
	deletedWithoutEvent(&resp.Diagnostics, err, "failed to delete notification")
}

// ImportState imports an existing resource by ID.
func (*NotificationKwtSMSResource) ImportState(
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

// kwtSMSFromModel builds a kwtSMS notification from the resource model.
//
// kwtsmsSenderId and kwtsmsTestMode are omitempty on the wire, so a null sender_id or test_mode
// maps to nil and stays out of the request; the server then falls back to its own defaults.
func kwtSMSFromModel(data *NotificationKwtSMSResourceModel) notification.KwtSMS {
	return notification.KwtSMS{
		Base: notification.Base{
			ApplyExisting: data.ApplyExisting.ValueBool(),
			IsDefault:     data.IsDefault.ValueBool(),
			IsActive:      true,
			Name:          data.Name.ValueString(),
		},
		KwtSMSDetails: notification.KwtSMSDetails{
			Username: data.Username.ValueString(),
			Password: data.Password.ValueString(),
			ToNumber: data.ToNumber.ValueString(),
			SenderID: strToPtr(data.SenderID),
			TestMode: boolToPtr(data.TestMode),
		},
	}
}

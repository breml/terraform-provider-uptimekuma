package provider

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"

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
	_ resource.Resource                   = &NotificationMicrosoftGraphResource{}
	_ resource.ResourceWithImportState    = &NotificationMicrosoftGraphResource{}
	_ resource.ResourceWithValidateConfig = &NotificationMicrosoftGraphResource{}
)

// NewNotificationMicrosoftGraphResource returns a new instance of the Microsoft Graph notification resource.
func NewNotificationMicrosoftGraphResource() resource.Resource {
	return &NotificationMicrosoftGraphResource{}
}

// NotificationMicrosoftGraphResource defines the resource implementation.
type NotificationMicrosoftGraphResource struct {
	client *kuma.Client
}

// NotificationMicrosoftGraphResourceModel describes the resource data model.
type NotificationMicrosoftGraphResourceModel struct {
	NotificationBaseModel

	TenantID              types.String `tfsdk:"tenant_id"`
	ClientID              types.String `tfsdk:"client_id"`
	ClientSecret          types.String `tfsdk:"client_secret"`
	ClientSecretWO        types.String `tfsdk:"client_secret_wo"`
	ClientSecretWOVersion types.String `tfsdk:"client_secret_wo_version"`
	Mailbox               types.String `tfsdk:"mailbox"`
	To                    types.String `tfsdk:"to"`
	CC                    types.String `tfsdk:"cc"`
	BCC                   types.String `tfsdk:"bcc"`
	CustomSubject         types.String `tfsdk:"custom_subject"`
	CustomBody            types.String `tfsdk:"custom_body"`
	HTMLBody              types.Bool   `tfsdk:"html_body"`
}

// Metadata returns the metadata for the resource.
func (*NotificationMicrosoftGraphResource) Metadata(
	_ context.Context,
	req resource.MetadataRequest,
	resp *resource.MetadataResponse,
) {
	resp.TypeName = req.ProviderTypeName + "_notification_microsoftgraph"
}

// microsoftGraphRecipientsDescription is the shared tail of the to, cc and bcc descriptions.
const microsoftGraphRecipientsDescription = "E-mail addresses separated by comma or semicolon. " +
	"At least one of `to`, `cc` and `bcc` must contain an address."

// Schema returns the schema for the resource.
func (*NotificationMicrosoftGraphResource) Schema(
	_ context.Context,
	_ resource.SchemaRequest,
	resp *resource.SchemaResponse,
) {
	nonEmpty := []validator.String{stringvalidator.LengthAtLeast(1)}
	// Uptime Kuma trims these before use, so a blank value would only fail when an alert is sent.
	notBlank := []validator.String{
		stringvalidator.RegexMatches(regexp.MustCompile(`\S`), "must not be blank"),
	}

	resp.Schema = schema.Schema{
		MarkdownDescription: "Microsoft Graph notification resource. Uptime Kuma sends the alert as e-mail " +
			"through the Microsoft Graph `sendMail` endpoint, authenticated with the OAuth2 client " +
			"credentials flow. The app registration needs the `Mail.Send` application permission with " +
			"admin consent, or an Exchange Online application RBAC assignment that allows it to send as " +
			"`mailbox`. Uptime Kuma 2.x stores the notification but cannot send it; sending requires " +
			"Uptime Kuma 3.0 or later.",
		Attributes: withNotificationBaseAttributes(map[string]schema.Attribute{
			"tenant_id": schema.StringAttribute{
				MarkdownDescription: "Microsoft Entra tenant ID, or a domain of the tenant",
				Required:            true,
				Validators:          notBlank,
			},
			"client_id": schema.StringAttribute{
				MarkdownDescription: "Application (client) ID of the app registration",
				Required:            true,
				Validators:          notBlank,
			},
			"client_secret": schema.StringAttribute{
				MarkdownDescription: "Client secret of the app registration",
				Required:            true,
				Sensitive:           true,
				Validators:          nonEmpty,
			},
			"mailbox": schema.StringAttribute{
				MarkdownDescription: "Sender mailbox: the user principal name (usually the primary " +
					"e-mail address) or object ID of the user or shared mailbox the message is sent as",
				Required:   true,
				Validators: notBlank,
			},
			"to": schema.StringAttribute{
				MarkdownDescription: "Recipients. " + microsoftGraphRecipientsDescription,
				Optional:            true,
				Validators:          nonEmpty,
			},
			"cc": schema.StringAttribute{
				MarkdownDescription: "Carbon copy recipients. " + microsoftGraphRecipientsDescription,
				Optional:            true,
				Validators:          nonEmpty,
			},
			"bcc": schema.StringAttribute{
				MarkdownDescription: "Blind carbon copy recipients. " + microsoftGraphRecipientsDescription,
				Optional:            true,
				Validators:          nonEmpty,
			},
			"custom_subject": schema.StringAttribute{
				MarkdownDescription: "Subject template, applied to monitor up and down alerts and to test " +
					"notifications. When null or blank, and for other alerts, the subject is the alert message.",
				Optional:   true,
				Validators: nonEmpty,
			},
			"custom_body": schema.StringAttribute{
				MarkdownDescription: "Body template, applied to monitor up and down alerts and to test " +
					"notifications. When null or blank, and for other alerts, the body is the alert message, " +
					"followed by the time of the heartbeat for monitor alerts.",
				Optional:   true,
				Validators: nonEmpty,
			},
			"html_body": schema.BoolAttribute{
				MarkdownDescription: "Send the body as HTML instead of plain text. Has an effect only when " +
					"`custom_body` is applied (see there). When null or `false`, the body is sent as plain text. " +
					"An import reads a stored `false` as null, so a configuration with `html_body = false` " +
					"plans one update after an import.",
				Optional: true,
			},
		}),
	}

	resp.Schema.Attributes = withWriteOnlySecret(
		resp.Schema.Attributes,
		"client_secret",
		"Client secret of the app registration",
	)
}

// Configure configures the Microsoft Graph notification resource with the API client.
func (r *NotificationMicrosoftGraphResource) Configure(
	_ context.Context,
	req resource.ConfigureRequest,
	resp *resource.ConfigureResponse,
) {
	r.client = configureClient(req.ProviderData, &resp.Diagnostics)
}

// ValidateConfig validates the configuration for the Microsoft Graph notification resource.
//
// Uptime Kuma accepts a Microsoft Graph notification without any recipient on save and only fails
// when an alert is sent, so the check is done here to fail at plan time instead.
func (*NotificationMicrosoftGraphResource) ValidateConfig(
	ctx context.Context,
	req resource.ValidateConfigRequest,
	resp *resource.ValidateConfigResponse,
) {
	var config NotificationMicrosoftGraphResourceModel

	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)

	if resp.Diagnostics.HasError() {
		return
	}

	validateMicrosoftGraphRecipients(&config, &resp.Diagnostics)
}

// validateMicrosoftGraphRecipients reports a configuration in which none of to, cc and bcc holds
// an address.
func validateMicrosoftGraphRecipients(config *NotificationMicrosoftGraphResourceModel, diags *diag.Diagnostics) {
	recipients := []types.String{config.To, config.CC, config.BCC}

	for _, recipient := range recipients {
		if recipient.IsUnknown() {
			// A value only known after apply may still provide a recipient.
			return
		}

		if hasMicrosoftGraphRecipient(recipient.ValueString()) {
			return
		}
	}

	diags.Append(diag.NewAttributeErrorDiagnostic(
		path.Root("to"),
		"Missing Attribute Configuration",
		"At least one of \"to\", \"cc\" and \"bcc\" must contain an address. "+
			"Without a recipient, Uptime Kuma fails to send the alert.",
	))
}

// hasMicrosoftGraphRecipient reports whether value holds an address, parsed the way Uptime Kuma
// does: split on comma and semicolon, with blank parts dropped.
func hasMicrosoftGraphRecipient(value string) bool {
	for part := range strings.FieldsFuncSeq(value, func(r rune) bool { return r == ',' || r == ';' }) {
		if strings.TrimSpace(part) != "" {
			return true
		}
	}

	return false
}

// microsoftGraphFromModel builds the Microsoft Graph notification from the planned model, taking
// the client secret from its write-only variant when that is set.
func microsoftGraphFromModel(
	ctx context.Context,
	data *NotificationMicrosoftGraphResourceModel,
	config tfsdk.Config,
	base notification.Base,
	diags *diag.Diagnostics,
) notification.MicrosoftGraph {
	return notification.MicrosoftGraph{
		Base: base,
		MicrosoftGraphDetails: notification.MicrosoftGraphDetails{
			TenantID:      data.TenantID.ValueString(),
			ClientID:      data.ClientID.ValueString(),
			ClientSecret:  writeOnlyOrPlan(ctx, config, "client_secret", data.ClientSecret, diags),
			Mailbox:       data.Mailbox.ValueString(),
			To:            strToPtr(data.To),
			CC:            strToPtr(data.CC),
			BCC:           strToPtr(data.BCC),
			CustomSubject: strToPtr(data.CustomSubject),
			CustomBody:    strToPtr(data.CustomBody),
			HTMLBody:      boolToPtr(data.HTMLBody),
		},
	}
}

// microsoftGraphOptionalString maps an optional field read back from Uptime Kuma to state. A field
// cleared in the Uptime Kuma UI comes back as the empty string rather than absent; keeping that
// against a null configuration would be a perpetual diff. Mapping "" to null is safe only because
// the attributes' validators reject "" in the configuration.
func microsoftGraphOptionalString(value *string) types.String {
	if value == nil || *value == "" {
		return types.StringNull()
	}

	return types.StringValue(*value)
}

// microsoftGraphHTMLBody maps html_body read back from Uptime Kuma to state. The Uptime Kuma form
// stores false once its checkbox has been toggled, which sends plain text just as an absent value
// does; while the prior value is null, false is kept as null so that a configuration without
// html_body plans no change.
func microsoftGraphHTMLBody(value *bool, prior types.Bool) types.Bool {
	if value != nil && !*value && prior.IsNull() {
		return types.BoolNull()
	}

	return boolPtrToTypes(value)
}

// Create creates a new Microsoft Graph notification resource.
func (r *NotificationMicrosoftGraphResource) Create(
	ctx context.Context,
	req resource.CreateRequest,
	resp *resource.CreateResponse,
) {
	var data NotificationMicrosoftGraphResourceModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)

	if resp.Diagnostics.HasError() {
		return
	}

	msGraph := microsoftGraphFromModel(ctx, &data, req.Config, notification.Base{
		ApplyExisting: data.ApplyExisting.ValueBool(),
		IsDefault:     data.IsDefault.ValueBool(),
		IsActive:      true,
		Name:          data.Name.ValueString(),
	}, &resp.Diagnostics)

	if resp.Diagnostics.HasError() {
		return
	}

	id, err := r.client.CreateNotification(ctx, msGraph)
	// Handle error.
	if err != nil && !createdWithoutEvent(&resp.Diagnostics, err, id, "failed to create notification") {
		return
	}

	tflog.Info(ctx, "Got ID", map[string]any{"id": id})

	data.ID = types.Int64Value(id)

	// Populate state.
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Read reads the current state of the Microsoft Graph notification resource.
func (r *NotificationMicrosoftGraphResource) Read(
	ctx context.Context,
	req resource.ReadRequest,
	resp *resource.ReadResponse,
) {
	var data NotificationMicrosoftGraphResourceModel

	// Get resource from state.
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)

	if resp.Diagnostics.HasError() {
		return
	}

	id := data.ID.ValueInt64()

	base, found := readNotification(
		ctx,
		r.client,
		id,
		notification.MicrosoftGraphDetails{}.Type(),
		&resp.Diagnostics,
	)
	if resp.Diagnostics.HasError() {
		return
	}

	if !found {
		removeOnMiss(ctx, r.client, notificationListEvent, "notification", resp)

		return
	}

	msGraph := notification.MicrosoftGraph{}
	err := base.As(&msGraph)
	// Handle error.
	if err != nil {
		resp.Diagnostics.AddError(
			fmt.Sprintf("failed to convert notification to type %q", notification.MicrosoftGraphDetails{}.Type()),
			err.Error(),
		)
		return
	}

	data.ID = types.Int64Value(id)
	data.Name = types.StringValue(msGraph.Name)
	data.IsDefault = types.BoolValue(msGraph.IsDefault)
	data.ApplyExisting = applyExistingFromState(data.ApplyExisting)

	data.TenantID = types.StringValue(msGraph.TenantID)
	data.ClientID = types.StringValue(msGraph.ClientID)

	if data.ClientSecretWOVersion.IsNull() {
		data.ClientSecret = types.StringValue(msGraph.ClientSecret)
	}

	data.Mailbox = types.StringValue(msGraph.Mailbox)
	data.To = microsoftGraphOptionalString(msGraph.To)
	data.CC = microsoftGraphOptionalString(msGraph.CC)
	data.BCC = microsoftGraphOptionalString(msGraph.BCC)
	data.CustomSubject = microsoftGraphOptionalString(msGraph.CustomSubject)
	data.CustomBody = microsoftGraphOptionalString(msGraph.CustomBody)
	data.HTMLBody = microsoftGraphHTMLBody(msGraph.HTMLBody, data.HTMLBody)

	// Populate state.
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Update updates the Microsoft Graph notification resource.
func (r *NotificationMicrosoftGraphResource) Update(
	ctx context.Context,
	req resource.UpdateRequest,
	resp *resource.UpdateResponse,
) {
	var data NotificationMicrosoftGraphResourceModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)

	if resp.Diagnostics.HasError() {
		return
	}

	applyExisting := applyExistingOnUpdate(ctx, req, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	msGraph := microsoftGraphFromModel(ctx, &data, req.Config, notification.Base{
		ID:            data.ID.ValueInt64(),
		ApplyExisting: applyExisting,
		IsDefault:     data.IsDefault.ValueBool(),
		IsActive:      true,
		Name:          data.Name.ValueString(),
	}, &resp.Diagnostics)

	if resp.Diagnostics.HasError() {
		return
	}

	err := r.client.UpdateNotification(ctx, msGraph)
	if err != nil && !updatedWithoutEvent(&resp.Diagnostics, err, "failed to update notification") {
		return
	}

	// Populate state.
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Delete deletes the Microsoft Graph notification resource.
func (r *NotificationMicrosoftGraphResource) Delete(
	ctx context.Context,
	req resource.DeleteRequest,
	resp *resource.DeleteResponse,
) {
	var data NotificationMicrosoftGraphResourceModel

	// Get resource from state.
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)

	if resp.Diagnostics.HasError() {
		return
	}

	err := r.client.DeleteNotification(ctx, data.ID.ValueInt64())
	deletedWithoutEvent(&resp.Diagnostics, err, "failed to delete notification")
}

// ImportState imports an existing resource by ID.
func (*NotificationMicrosoftGraphResource) ImportState(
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

package provider

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"

	kuma "github.com/breml/go-uptime-kuma-client"
	"github.com/breml/go-uptime-kuma-client/maintenance"
)

var (
	// Ensure MaintenanceResource satisfies various resource interfaces.
	_ resource.Resource                = &MaintenanceResource{}
	_ resource.ResourceWithImportState = &MaintenanceResource{}
)

// NewMaintenanceResource returns a new instance of the Maintenance resource.
func NewMaintenanceResource() resource.Resource {
	return &MaintenanceResource{}
}

// maintenanceUIDateNote explains in the descriptions of start_date and end_date
// how a date the Uptime Kuma UI wrote is read back, see maintenanceDateValue.
const maintenanceUIDateNote = "A window created in the Uptime Kuma UI stores wall-clock time without UTC offset " +
	"in the window's timezone, which is read back as those digits in UTC (`Z`), " +
	"e.g. `2030-06-29T13:39` as `2030-06-29T13:39:00Z`. " +
	"Configuring the same digits with `Z` matches such a window."

// maintenanceTimeslotDateNote describes the dates of timeslot_list, which go
// through the same mapping as start_date and end_date, see maintenanceDateValue.
const maintenanceTimeslotDateNote = "RFC3339 timestamp, or null when Uptime Kuma returns none. " +
	"For a single window created in the Uptime Kuma UI it holds the wall-clock digits with `Z`, " +
	"as `start_date` and `end_date` do; for a single window the provider created it holds the dates as " +
	"configured; for the recurring strategies and cron it is an instant in UTC."

// MaintenanceResource defines the resource implementation for maintenance windows.
type MaintenanceResource struct {
	client *kuma.Client
}

// TimeOfDayModel describes the time of day data model.
type TimeOfDayModel struct {
	Hours   types.Int64 `tfsdk:"hours"`
	Minutes types.Int64 `tfsdk:"minutes"`
	Seconds types.Int64 `tfsdk:"seconds"`
}

// TimeslotModel describes the timeslot data model with start and end date times for the maintenance window.
type TimeslotModel struct {
	StartDate types.String `tfsdk:"start_date"`
	EndDate   types.String `tfsdk:"end_date"`
}

// MaintenanceResourceModel describes the Maintenance resource data model.
type MaintenanceResourceModel struct {
	ID               types.Int64  `tfsdk:"id"`
	Title            types.String `tfsdk:"title"`
	Description      types.String `tfsdk:"description"`
	Strategy         types.String `tfsdk:"strategy"`
	Active           types.Bool   `tfsdk:"active"`
	StartDate        types.String `tfsdk:"start_date"`
	EndDate          types.String `tfsdk:"end_date"`
	IntervalDay      types.Int64  `tfsdk:"interval_day"`
	Weekdays         types.List   `tfsdk:"weekdays"`
	DaysOfMonth      types.List   `tfsdk:"days_of_month"`
	Cron             types.String `tfsdk:"cron"`
	DurationMinutes  types.Int64  `tfsdk:"duration_minutes"`
	StartTime        types.Object `tfsdk:"start_time"`
	EndTime          types.Object `tfsdk:"end_time"`
	Timezone         types.String `tfsdk:"timezone"`
	Status           types.String `tfsdk:"status"`
	TimezoneResolved types.String `tfsdk:"timezone_resolved"`
	TimezoneOffset   types.String `tfsdk:"timezone_offset"`
	Duration         types.Int64  `tfsdk:"duration"`
	TimeslotList     types.List   `tfsdk:"timeslot_list"`
}

// Metadata returns the metadata for the resource.
func (*MaintenanceResource) Metadata(
	_ context.Context,
	req resource.MetadataRequest,
	resp *resource.MetadataResponse,
) {
	resp.TypeName = req.ProviderTypeName + "_maintenance"
}

// Schema returns the schema for the resource.
//
//revive:disable:function-length
func (*MaintenanceResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Maintenance window resource",
		Attributes: map[string]schema.Attribute{
			"id": schema.Int64Attribute{
				MarkdownDescription: "Maintenance window ID",
				Computed:            true,
				PlanModifiers: []planmodifier.Int64{
					int64planmodifier.UseStateForUnknown(),
				},
			},
			"title": schema.StringAttribute{
				MarkdownDescription: "Name of the maintenance window",
				Required:            true,
			},
			"description": schema.StringAttribute{
				MarkdownDescription: "Additional details about the maintenance",
				Optional:            true,
				Computed:            true,
				Default:             stringdefault.StaticString(""),
			},
			"strategy": schema.StringAttribute{
				MarkdownDescription: "Scheduling pattern: single, recurring-interval, recurring-weekday, recurring-day-of-month, cron, manual",
				Required:            true,
				Validators: []validator.String{
					stringvalidator.OneOf(
						"single",
						"recurring-interval",
						"recurring-weekday",
						"recurring-day-of-month",
						"cron",
						"manual",
					),
				},
			},
			"active": schema.BoolAttribute{
				MarkdownDescription: "Whether the maintenance window is active",
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(true),
			},
			"start_date": schema.StringAttribute{
				MarkdownDescription: "Start date/time for single strategy (RFC3339 format). " +
					maintenanceUIDateNote,
				Optional: true,
			},
			"end_date": schema.StringAttribute{
				MarkdownDescription: "End date/time for single strategy (RFC3339 format). " +
					maintenanceUIDateNote,
				Optional: true,
			},
			"interval_day": schema.Int64Attribute{
				MarkdownDescription: "Interval in days for recurring-interval strategy",
				Optional:            true,
			},
			"weekdays": schema.ListAttribute{
				MarkdownDescription: "Days of week for recurring-weekday (1=Monday...7=Sunday)",
				Optional:            true,
				ElementType:         types.Int64Type,
			},
			"days_of_month": schema.ListAttribute{
				MarkdownDescription: "Days of month for recurring-day-of-month (1-31 or lastDay1-lastDay4)",
				Optional:            true,
				ElementType:         types.StringType,
			},
			"cron": schema.StringAttribute{
				MarkdownDescription: "Cron expression for cron strategy",
				Optional:            true,
				Computed:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"duration_minutes": schema.Int64Attribute{
				MarkdownDescription: "Duration in minutes for cron strategy",
				Optional:            true,
			},
			"start_time": schema.SingleNestedAttribute{
				MarkdownDescription: "Start time for recurring strategies",
				Optional:            true,
				Attributes: map[string]schema.Attribute{
					"hours": schema.Int64Attribute{
						MarkdownDescription: "Hours (0-23)",
						Required:            true,
					},
					"minutes": schema.Int64Attribute{
						MarkdownDescription: "Minutes (0-59)",
						Required:            true,
					},
					"seconds": schema.Int64Attribute{
						MarkdownDescription: "Seconds (0-59)",
						Required:            true,
					},
				},
			},
			"end_time": schema.SingleNestedAttribute{
				MarkdownDescription: "End time for recurring strategies",
				Optional:            true,
				Attributes: map[string]schema.Attribute{
					"hours": schema.Int64Attribute{
						MarkdownDescription: "Hours (0-23)",
						Required:            true,
					},
					"minutes": schema.Int64Attribute{
						MarkdownDescription: "Minutes (0-59)",
						Required:            true,
					},
					"seconds": schema.Int64Attribute{
						MarkdownDescription: "Seconds (0-59)",
						Required:            true,
					},
				},
			},
			"timezone": schema.StringAttribute{
				MarkdownDescription: "Timezone option: UTC, SAME_AS_SERVER, or IANA timezone (e.g., America/New_York)",
				Optional:            true,
				Computed:            true,
				Default:             stringdefault.StaticString("UTC"),
			},
			"status": schema.StringAttribute{
				MarkdownDescription: "Current status: inactive, scheduled, under-maintenance, ended, unknown",
				Computed:            true,
			},
			"timezone_resolved": schema.StringAttribute{
				MarkdownDescription: "Resolved IANA timezone",
				Computed:            true,
			},
			"timezone_offset": schema.StringAttribute{
				MarkdownDescription: "Timezone offset from UTC",
				Computed:            true,
			},
			"duration": schema.Int64Attribute{
				MarkdownDescription: "Duration in seconds (computed)",
				Computed:            true,
			},
			"timeslot_list": schema.ListNestedAttribute{
				MarkdownDescription: "Scheduled maintenance windows",
				Computed:            true,
				// No UseStateForUnknown: the server computes the list from the
				// dates and the schedule, so a change to either changes it, and
				// keeping the prior list in the plan fails the apply.
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"start_date": schema.StringAttribute{
							MarkdownDescription: maintenanceTimeslotDateNote,
							Computed:            true,
						},
						"end_date": schema.StringAttribute{
							MarkdownDescription: maintenanceTimeslotDateNote,
							Computed:            true,
						},
					},
				},
			},
		},
	}
}

//revive:enable:function-length

// Configure configures the resource with the API client.
func (r *MaintenanceResource) Configure(
	_ context.Context,
	req resource.ConfigureRequest,
	resp *resource.ConfigureResponse,
) {
	r.client = configureClient(req.ProviderData, &resp.Diagnostics)
}

// Create creates a new resource.
func (r *MaintenanceResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	// Extract and validate configuration.
	var data MaintenanceResourceModel

	// Extract plan data.
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)

	if resp.Diagnostics.HasError() {
		return
	}

	m := &maintenance.Maintenance{
		Title:       data.Title.ValueString(),
		Description: data.Description.ValueString(),
		Strategy:    data.Strategy.ValueString(),
		Active:      data.Active.ValueBool(),
	}

	err := r.populateMaintenanceFromModel(ctx, &data, m, &resp.Diagnostics)
	// Handle error.
	if err != nil {
		resp.Diagnostics.AddError("failed to populate maintenance", err.Error())
		return
	}

	created, err := r.client.CreateMaintenance(ctx, m)

	created, ok := maintenanceCreated(&resp.Diagnostics, m, created, err)
	if !ok {
		return
	}

	if errors.Is(err, kuma.ErrUpdateEventTimeout) {
		created = readBackCreatedMaintenance(ctx, r.client, created, &resp.Diagnostics)
	}

	r.populateModelFromCreated(ctx, created, &data, &resp.Diagnostics)

	// Populate state.
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// maintenanceCreated reports a failed CreateMaintenance and tells the caller
// whether the window exists on the server nevertheless, returning the window
// to adopt into state.
//
// CreateMaintenance sets sent.ID only from an acknowledgement the server
// reported as successful, so a non-zero ID means the window exists whatever
// went wrong afterwards. That covers the lost update event createdWithoutEvent
// handles, where the client returns sent itself, a window the server broadcast
// in a form the client could not decode (kuma.ErrMaintenanceDecode), where it
// returns sent too, and a failed read-back, where GetMaintenance returns nil
// and sent is all there is. Reporting a plain error would orphan the window
// and make the next apply create a duplicate, so it is adopted with a warning.
// The lost update event keeps createdWithoutEvent's own warning.
func maintenanceCreated(
	diags *diag.Diagnostics,
	sent *maintenance.Maintenance,
	created *maintenance.Maintenance,
	err error,
) (*maintenance.Maintenance, bool) {
	if err == nil {
		return created, true
	}

	if created == nil {
		created = sent
	}

	var id int64
	if created != nil {
		id = created.ID
	}

	if id == 0 || errors.Is(err, kuma.ErrUpdateEventTimeout) {
		if !createdWithoutEvent(diags, err, id, "failed to create maintenance") {
			return nil, false
		}

		return created, true
	}

	addMaintenanceReadBackWarning(diags, "created", id, err)

	return created, true
}

// readBackCreatedMaintenance reads back a window adopted after a lost update
// event (kuma.ErrUpdateEventTimeout), for the values the server computes:
// status, timezone_resolved and timezone_offset. It returns adopted, with a
// warning in diags, when the read fails.
//
// Only that outcome needs it. CreateMaintenance reads the window back itself
// once the update event arrived, but returns what was sent when it did not.
// The wait may have ended with the client's operation timeout, which bounds
// each command on its own, so ctx can still be good for another read.
func readBackCreatedMaintenance(
	ctx context.Context,
	client maintenanceGetter,
	adopted *maintenance.Maintenance,
	diags *diag.Diagnostics,
) *maintenance.Maintenance {
	read, err := client.GetMaintenance(ctx, adopted.ID)
	if err != nil {
		addMaintenanceReadBackWarning(diags, "created", adopted.ID, err)

		return adopted
	}

	return read
}

// maintenanceDecodeAdvice tells the user how to repair a maintenance window the
// client could not decode. kuma.ErrMaintenanceDecode wraps any failure to
// decode a window, not only one of its dates, so it points at the field the
// error names.
const maintenanceDecodeAdvice = "Correct the field the error names, usually a date, in Uptime Kuma."

// maintenanceIncompatibilityAdvice is added for a window the provider wrote
// itself and then could not decode: its values came from the provider, so the
// cause is more likely an Uptime Kuma version the provider does not support
// than data to correct.
const maintenanceIncompatibilityAdvice = "If the provider wrote the window, this points to an Uptime Kuma " +
	"version the provider does not support yet; please report it."

// addMaintenanceReadBackWarning warns that a maintenance window was written
// (action is "created" or "updated") but reading it back failed, so state
// holds what was sent. For a window the client could not decode it explains
// that every refresh will fail until the window is fixed.
func addMaintenanceReadBackWarning(diags *diag.Diagnostics, action string, id int64, err error) {
	detail := fmt.Sprintf(
		"Uptime Kuma %s the maintenance window with ID %d, but reading it back failed: %v. "+
			"State holds the values as sent; the computed ones are filled in by the next refresh.",
		action, id, err,
	)

	if errors.Is(err, kuma.ErrMaintenanceDecode) {
		detail += " The window cannot be decoded, so that refresh fails until it is fixed. " +
			maintenanceIncompatibilityAdvice
	}

	diags.AddWarning("Maintenance "+action+" but could not be read back", detail)
}

// maintenanceDecodeErrorDetail explains a failed read of maintenance window id
// that the client could not decode, and how to get past it.
func maintenanceDecodeErrorDetail(id int64, err error) string {
	return fmt.Sprintf(
		"Maintenance window %d exists in Uptime Kuma, but the provider could not decode it: %v. %s %s "+
			"Until then, `terraform plan -refresh=false` skips the read, and `terraform state rm` "+
			"stops managing the window.",
		id, err, maintenanceDecodeAdvice, maintenanceIncompatibilityAdvice,
	)
}

// nullUnknownMaintenanceComputed sets status, timezone_resolved and
// timezone_offset to null where they are still unknown; populateModelFromMaintenance
// always sets the other computed attributes, duration and timeslot_list. A
// window adopted after a failed read-back holds only what was sent, and
// Terraform rejects an apply that leaves a value unknown; the next refresh
// reads the server's values.
func nullUnknownMaintenanceComputed(data *MaintenanceResourceModel) {
	if data.Status.IsUnknown() {
		data.Status = types.StringNull()
	}

	if data.TimezoneResolved.IsUnknown() {
		data.TimezoneResolved = types.StringNull()
	}

	if data.TimezoneOffset.IsUnknown() {
		data.TimezoneOffset = types.StringNull()
	}
}

// maintenanceLister is the part of *kuma.Client the maintenance list lookups
// need: maintenanceExists, findMaintenanceByTitle and listMaintenances. It is a
// seam of its own for the reason monitorLister is one: the lookups can then be
// exercised without a socket.io server.
type maintenanceLister interface {
	// GetMaintenances returns the maintenance windows the client's state cache
	// holds. It emits nothing. A window the client could not decode is left
	// out, and the windows that did decode come with an error wrapping
	// kuma.ErrMaintenanceDecode that names it.
	GetMaintenances(ctx context.Context) ([]maintenance.Maintenance, error)
}

// maintenanceGetter is the part of *kuma.Client storedMaintenance and
// readBackCreatedMaintenance need, a seam so they can be exercised without a
// socket.io server.
type maintenanceGetter interface {
	// GetMaintenance asks the server for window id. A window it cannot decode
	// comes back as nil with an error wrapping kuma.ErrMaintenanceDecode.
	GetMaintenance(ctx context.Context, id int64) (*maintenance.Maintenance, error)
}

// maintenanceExists builds the presence check removeOnServerMiss confirms a
// maintenance window deletion against.
//
// GetMaintenances is served purely from the client's state cache and emits
// nothing, unlike the GetMaintenance that produced the error being confirmed, so
// the resync existsWithResync forces is the whole reason the answer is worth
// asking for. maintenanceList is one of the best-effort ready events and
// resyncReadyEvents drops it for good once it was missing at connect time, so
// against a server that never sends it the cache stays empty, every window reads
// as absent and this confirmation is a no-op: the server's verdict then stands, as
// it did before there was a confirmation at all. removeOnServerMiss says so too.
//
// The windows are searched before the error is looked at, because GetMaintenances
// returns those that decoded alongside an error naming those that did not: a hit
// is an answer either way. Without a hit an error gives no verdict, since the
// window left out may be the one asked about. So one undecodable window, however
// unrelated, keeps every maintenance resource whose read fails from being
// removed after an out-of-band deletion until it is fixed. That is accepted:
// the client names the undecodable windows only in error text, not as IDs to
// rule this window out with, and a false absence would cost a duplicate window
// where this costs an error.
func maintenanceExists(client maintenanceLister, id int64) func(context.Context) (bool, error) {
	return func(ctx context.Context) (bool, error) {
		windows, err := client.GetMaintenances(ctx)

		if slices.ContainsFunc(windows, func(window maintenance.Maintenance) bool {
			return window.ID == id
		}) {
			return true, nil
		}

		if errors.Is(err, kuma.ErrMaintenanceDecode) {
			return false, fmt.Errorf(
				"list maintenance windows: the windows named here could not be decoded and window %d "+
					"may be among them; if it really is gone, `terraform state rm` removes it: %w",
				id, err,
			)
		}

		if err != nil {
			return false, fmt.Errorf("list maintenance windows: %w", err)
		}

		return false, nil
	}
}

// Read reads the current state of the resource.
func (r *MaintenanceResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data MaintenanceResourceModel

	// Get resource from state.
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)

	if resp.Diagnostics.HasError() {
		return
	}

	m, err := r.client.GetMaintenance(ctx, data.ID.ValueInt64())
	if errors.Is(err, kuma.ErrMaintenanceDecode) {
		// The window exists; suspectedNotFound would not take this for a miss
		// either, but the user needs to be told how to get past it.
		resp.Diagnostics.AddError(
			"Maintenance window could not be decoded",
			maintenanceDecodeErrorDetail(data.ID.ValueInt64(), err),
		)

		return
	}

	if err != nil {
		// GetMaintenance asks the server, so a window deleted outside Terraform
		// comes back in the server's own words rather than as kuma.ErrNotFound.
		removeOnServerMiss(
			ctx, r.client, err, maintenanceExists(r.client, data.ID.ValueInt64()), "maintenance", resp,
		)

		return
	}

	r.populateModelFromMaintenance(ctx, m, &data, &resp.Diagnostics)

	// Populate state.
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Update updates the resource.
func (r *MaintenanceResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var data MaintenanceResourceModel

	// Extract plan data.
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)

	if resp.Diagnostics.HasError() {
		return
	}

	stored, ok := storedMaintenance(ctx, r.client, data.ID.ValueInt64(), &resp.Diagnostics)
	if !ok {
		return
	}

	m := &maintenance.Maintenance{
		ID:          data.ID.ValueInt64(),
		Title:       data.Title.ValueString(),
		Description: data.Description.ValueString(),
		Strategy:    data.Strategy.ValueString(),
		Active:      data.Active.ValueBool(),
	}

	err := r.populateMaintenanceFromModel(ctx, &data, m, &resp.Diagnostics)
	// Handle error.
	if err != nil {
		resp.Diagnostics.AddError("failed to populate maintenance", err.Error())
		return
	}

	preserveStoredMaintenanceDates(m, stored)

	err = r.client.UpdateMaintenance(ctx, m)
	if err != nil && !updatedWithoutEvent(&resp.Diagnostics, err, "failed to update maintenance") {
		return
	}

	// The update landed, so a failed read-back must not fail the apply: that
	// would keep the prior values in state for a window the server already
	// changed. As in Create, state takes what was sent.
	updated, err := r.client.GetMaintenance(ctx, data.ID.ValueInt64())
	if err != nil {
		addMaintenanceReadBackWarning(&resp.Diagnostics, "updated", m.ID, err)

		updated = m
	}

	r.populateModelFromMaintenance(ctx, updated, &data, &resp.Diagnostics)
	nullUnknownMaintenanceComputed(&data)

	// Populate state.
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// storedMaintenance reads the window Update is about to overwrite, which tells
// preserveStoredMaintenanceDates which dates to keep as they are. It reports
// false, with an error in diags, when the read fails.
//
// A window the client cannot decode is the one exception: the update may be
// the repair, applied with -refresh=false, so it goes ahead with a warning and
// no stored window, sending the planned values as they are.
func storedMaintenance(
	ctx context.Context,
	client maintenanceGetter,
	id int64,
	diags *diag.Diagnostics,
) (*maintenance.Maintenance, bool) {
	stored, err := client.GetMaintenance(ctx, id)
	if err == nil {
		return stored, true
	}

	if !errors.Is(err, kuma.ErrMaintenanceDecode) {
		diags.AddError("failed to read maintenance before update", err.Error())

		return nil, false
	}

	diags.AddWarning(
		"Stored maintenance window could not be decoded",
		fmt.Sprintf(
			"Maintenance window %d could not be decoded before the update: %v. The planned values are "+
				"sent as they are and replace what is stored, so dates the Uptime Kuma UI stored without "+
				"UTC offset are sent with one, and the effective date range of a recurring or cron "+
				"window is cleared.",
			id, err,
		),
	)

	return nil, true
}

// preserveStoredMaintenanceDates keeps the dates of the stored window that the
// payload built from the plan would otherwise rewrite or erase without a plan
// line showing it. Create does not call it: a new window has nothing stored.
//
//   - single: a date whose stored counterpart is floating, as the Uptime Kuma
//     UI writes it, is sent floating again, with the digits of the planned
//     value, which are the digits state shows for a floating date. Sending them
//     with Z instead would keep the UI's edit form from showing them, be
//     rejected by MariaDB, and, depending on the Uptime Kuma version, change
//     how the server schedules the window. A planned
//     value with an offset other than zero is sent as planned: a floating date
//     reads back with Z, which would not be the value that was planned.
//   - recurring strategies and cron: the stored date range, which the UI calls
//     the effective date range and the provider does not manage, is sent back
//     as stored as long as the stored strategy is one of these too, also when
//     it changes between them. The range of a stored single window is that
//     window itself, not an effective date range, and is not carried over.
//   - manual, or a strategy changed from single or manual: the payload is left
//     as built.
func preserveStoredMaintenanceDates(planned *maintenance.Maintenance, stored *maintenance.Maintenance) {
	if stored == nil {
		return
	}

	switch planned.Strategy {
	case "single":
		for i, date := range planned.DateRange {
			if date.IsZero() || !storedMaintenanceDate(stored, i).Floating() {
				continue
			}

			if _, offset := date.Time().Zone(); offset != 0 {
				continue
			}

			planned.DateRange[i] = maintenance.NewFloatingDateTime(date.Time())
		}

	default:
		// manual sends two absent dates, nothing to keep.
		if !maintenanceHasEffectiveDateRange(planned.Strategy) ||
			!maintenanceHasEffectiveDateRange(stored.Strategy) {
			return
		}

		// Normalised to the two elements the server expects; copy leaves a
		// missing element absent.
		dateRange := make([]maintenance.DateTime, 2)
		copy(dateRange, stored.DateRange)
		planned.DateRange = dateRange
	}
}

// maintenanceHasEffectiveDateRange reports whether the date range of a window
// with strategy is the effective date range the Uptime Kuma UI offers for the
// recurring strategies and cron.
func maintenanceHasEffectiveDateRange(strategy string) bool {
	switch strategy {
	case "recurring-interval", "recurring-weekday", "recurring-day-of-month", "cron":
		return true

	default:
		return false
	}
}

// storedMaintenanceDate returns element i of the stored date range, absent
// when the range is shorter.
func storedMaintenanceDate(stored *maintenance.Maintenance, i int) maintenance.DateTime {
	if i >= len(stored.DateRange) {
		return maintenance.DateTime{}
	}

	return stored.DateRange[i]
}

// Delete deletes the resource.
func (r *MaintenanceResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var data MaintenanceResourceModel

	// Get resource from state.
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)

	if resp.Diagnostics.HasError() {
		return
	}

	err := r.client.DeleteMaintenance(ctx, data.ID.ValueInt64())
	deletedWithoutEvent(&resp.Diagnostics, err, "failed to delete maintenance")
}

// ValidateConfig validates the resource configuration.
func (*MaintenanceResource) ValidateConfig(
	ctx context.Context,
	req resource.ValidateConfigRequest,
	resp *resource.ValidateConfigResponse,
) {
	var data MaintenanceResourceModel

	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)

	if resp.Diagnostics.HasError() {
		return
	}

	strategy := data.Strategy.ValueString()

	switch strategy {
	case "single":
		validateMaintenanceSingleStrategy(&data, &resp.Diagnostics)

	case "recurring-interval":
		validateMaintenanceRecurringIntervalStrategy(&data, &resp.Diagnostics)

	case "recurring-weekday":
		validateMaintenanceRecurringWeekdayStrategy(&data, &resp.Diagnostics)

	case "recurring-day-of-month":
		validateMaintenanceRecurringDayOfMonthStrategy(&data, &resp.Diagnostics)

	case "cron":
		validateMaintenanceCronStrategy(&data, &resp.Diagnostics)

	default:
		// manual strategy has no validation
	}
}

func validateMaintenanceSingleStrategy(data *MaintenanceResourceModel, diags *diag.Diagnostics) {
	if data.StartDate.IsNull() || data.EndDate.IsNull() {
		diags.AddAttributeError(
			path.Root("strategy"),
			"Invalid Configuration",
			"start_date and end_date are required for single strategy",
		)
	}
}

func validateMaintenanceRecurringIntervalStrategy(data *MaintenanceResourceModel, diags *diag.Diagnostics) {
	if data.IntervalDay.IsNull() {
		diags.AddAttributeError(
			path.Root("strategy"),
			"Invalid Configuration",
			"interval_day is required for recurring-interval strategy",
		)
	}

	if data.StartTime.IsNull() || data.EndTime.IsNull() {
		diags.AddAttributeError(
			path.Root("strategy"),
			"Invalid Configuration",
			"start_time and end_time are required for recurring-interval strategy",
		)
	}
}

func validateMaintenanceRecurringWeekdayStrategy(data *MaintenanceResourceModel, diags *diag.Diagnostics) {
	if data.Weekdays.IsNull() {
		diags.AddAttributeError(
			path.Root("strategy"),
			"Invalid Configuration",
			"weekdays is required for recurring-weekday strategy",
		)
	}

	if data.StartTime.IsNull() || data.EndTime.IsNull() {
		diags.AddAttributeError(
			path.Root("strategy"),
			"Invalid Configuration",
			"start_time and end_time are required for recurring-weekday strategy",
		)
	}
}

func validateMaintenanceRecurringDayOfMonthStrategy(data *MaintenanceResourceModel, diags *diag.Diagnostics) {
	if data.DaysOfMonth.IsNull() {
		diags.AddAttributeError(
			path.Root("strategy"),
			"Invalid Configuration",
			"days_of_month is required for recurring-day-of-month strategy",
		)
	}

	if data.StartTime.IsNull() || data.EndTime.IsNull() {
		diags.AddAttributeError(
			path.Root("strategy"),
			"Invalid Configuration",
			"start_time and end_time are required for recurring-day-of-month strategy",
		)
	}
}

func validateMaintenanceCronStrategy(data *MaintenanceResourceModel, diags *diag.Diagnostics) {
	if data.Cron.IsNull() {
		diags.AddAttributeError(
			path.Root("strategy"),
			"Invalid Configuration",
			"cron is required for cron strategy",
		)
	}

	if data.DurationMinutes.IsNull() {
		diags.AddAttributeError(
			path.Root("strategy"),
			"Invalid Configuration",
			"duration_minutes is required for cron strategy",
		)
	}
}

// ImportState imports an existing resource by ID.
func (*MaintenanceResource) ImportState(
	// Import monitor by ID.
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

// populateModelFromCreated fills data, the plan of a create, from the window
// CreateMaintenance created or maintenanceCreated adopted.
func (r *MaintenanceResource) populateModelFromCreated(
	ctx context.Context,
	created *maintenance.Maintenance,
	data *MaintenanceResourceModel,
	diags *diag.Diagnostics,
) {
	data.ID = types.Int64Value(created.ID)
	r.populateModelFromMaintenance(ctx, created, data, diags)
	nullUnknownMaintenanceComputed(data)
}

func (r *MaintenanceResource) populateMaintenanceFromModel(
	ctx context.Context,
	data *MaintenanceResourceModel,
	m *maintenance.Maintenance,
	diags *diag.Diagnostics,
) error {
	strategy := data.Strategy.ValueString()

	switch strategy {
	case "single":
		return r.populateMaintenanceFromModelSingle(data, m)

	case "recurring-interval":
		return r.populateMaintenanceFromModelRecurringInterval(ctx, data, m, diags)

	case "recurring-weekday":
		return r.populateMaintenanceFromModelRecurringWeekday(ctx, data, m, diags)

	case "recurring-day-of-month":
		return r.populateMaintenanceFromModelRecurringDayOfMonth(ctx, data, m, diags)

	case "cron":
		return r.populateMaintenanceFromModelCron(data, m)

	default:
		m.DateRange = make([]maintenance.DateTime, 2)
	}

	return nil
}

func (*MaintenanceResource) populateMaintenanceFromModelSingle(
	data *MaintenanceResourceModel,
	m *maintenance.Maintenance,
) error {
	if !data.StartDate.IsNull() && !data.EndDate.IsNull() {
		startDate, err := time.Parse(time.RFC3339, data.StartDate.ValueString())
		if err != nil {
			return fmt.Errorf("invalid start_date: %w", err)
		}

		endDate, err := time.Parse(time.RFC3339, data.EndDate.ValueString())
		if err != nil {
			return fmt.Errorf("invalid end_date: %w", err)
		}

		m.DateRange = []maintenance.DateTime{maintenance.NewDateTime(startDate), maintenance.NewDateTime(endDate)}
	}

	if !data.Timezone.IsNull() {
		m.TimezoneOption = data.Timezone.ValueString()
	}

	return nil
}

func (r *MaintenanceResource) populateMaintenanceFromModelRecurringInterval(
	ctx context.Context,
	data *MaintenanceResourceModel,
	m *maintenance.Maintenance,
	diags *diag.Diagnostics,
) error {
	if !data.IntervalDay.IsNull() {
		m.IntervalDay = int(data.IntervalDay.ValueInt64())
	}

	m.DateRange = make([]maintenance.DateTime, 2)
	err := r.populateTimeRange(ctx, data, m, diags)
	if err != nil {
		return err
	}

	if !data.Timezone.IsNull() {
		m.TimezoneOption = data.Timezone.ValueString()
	}

	return nil
}

func (r *MaintenanceResource) populateMaintenanceFromModelRecurringWeekday(
	ctx context.Context,
	data *MaintenanceResourceModel,
	m *maintenance.Maintenance,
	diags *diag.Diagnostics,
) error {
	if !data.Weekdays.IsNull() {
		var weekdays []int64
		diags.Append(data.Weekdays.ElementsAs(ctx, &weekdays, false)...)
		if diags.HasError() {
			return errors.New("invalid weekdays")
		}

		m.Weekdays = make([]int, len(weekdays))
		for i, w := range weekdays {
			m.Weekdays[i] = int(w)
		}
	}

	m.DateRange = make([]maintenance.DateTime, 2)
	err := r.populateTimeRange(ctx, data, m, diags)
	if err != nil {
		return err
	}

	if !data.Timezone.IsNull() {
		m.TimezoneOption = data.Timezone.ValueString()
	}

	return nil
}

func (r *MaintenanceResource) populateMaintenanceFromModelRecurringDayOfMonth(
	ctx context.Context,
	data *MaintenanceResourceModel,
	m *maintenance.Maintenance,
	diags *diag.Diagnostics,
) error {
	if !data.DaysOfMonth.IsNull() {
		var daysOfMonth []string
		diags.Append(data.DaysOfMonth.ElementsAs(ctx, &daysOfMonth, false)...)
		if diags.HasError() {
			return errors.New("invalid days_of_month")
		}

		m.DaysOfMonth = make([]any, len(daysOfMonth))
		for i, d := range daysOfMonth {
			m.DaysOfMonth[i] = d
		}
	}

	m.DateRange = make([]maintenance.DateTime, 2)
	err := r.populateTimeRange(ctx, data, m, diags)
	if err != nil {
		return err
	}

	if !data.Timezone.IsNull() {
		m.TimezoneOption = data.Timezone.ValueString()
	}

	return nil
}

func (*MaintenanceResource) populateMaintenanceFromModelCron(
	data *MaintenanceResourceModel,
	m *maintenance.Maintenance,
) error {
	if !data.Cron.IsNull() {
		m.Cron = data.Cron.ValueString()
	}

	if !data.DurationMinutes.IsNull() {
		m.DurationMinutes = int(data.DurationMinutes.ValueInt64())
	}

	m.DateRange = make([]maintenance.DateTime, 2)
	if !data.Timezone.IsNull() {
		m.TimezoneOption = data.Timezone.ValueString()
	}

	return nil
}

func (*MaintenanceResource) populateTimeRange(
	ctx context.Context,
	data *MaintenanceResourceModel,
	m *maintenance.Maintenance,
	diags *diag.Diagnostics,
) error {
	if !data.StartTime.IsNull() && !data.EndTime.IsNull() {
		var startTime TimeOfDayModel
		diags.Append(data.StartTime.As(ctx, &startTime, basetypes.ObjectAsOptions{})...)
		// Check for configuration errors.
		if diags.HasError() {
			return errors.New("invalid start_time")
		}

		var endTime TimeOfDayModel
		diags.Append(data.EndTime.As(ctx, &endTime, basetypes.ObjectAsOptions{})...)
		// Check for configuration errors.
		if diags.HasError() {
			return errors.New("invalid end_time")
		}

		m.TimeRange = []maintenance.TimeOfDay{
			{
				Hours:   int(startTime.Hours.ValueInt64()),
				Minutes: int(startTime.Minutes.ValueInt64()),
				Seconds: int(startTime.Seconds.ValueInt64()),
			},
			{
				Hours:   int(endTime.Hours.ValueInt64()),
				Minutes: int(endTime.Minutes.ValueInt64()),
				Seconds: int(endTime.Seconds.ValueInt64()),
			},
		}
	}

	return nil
}

func (r *MaintenanceResource) populateModelFromMaintenance(
	ctx context.Context,
	m *maintenance.Maintenance,
	data *MaintenanceResourceModel,
	diags *diag.Diagnostics,
) {
	data.Title = types.StringValue(m.Title)
	data.Description = types.StringValue(m.Description)
	data.Strategy = types.StringValue(m.Strategy)
	data.Active = types.BoolValue(m.Active)

	if m.Status != "" {
		data.Status = types.StringValue(m.Status)
	}

	if m.Timezone != "" {
		data.TimezoneResolved = types.StringValue(m.Timezone)
	}

	if m.TimezoneOption != "" {
		data.Timezone = types.StringValue(m.TimezoneOption)
	}

	if m.TimezoneOffset != "" {
		data.TimezoneOffset = types.StringValue(m.TimezoneOffset)
	}

	if m.Duration > 0 {
		data.Duration = types.Int64Value(int64(m.Duration))
	} else {
		data.Duration = types.Int64Null()
	}

	if m.Cron != "" {
		data.Cron = types.StringValue(m.Cron)
	} else {
		data.Cron = types.StringNull()
	}

	switch m.Strategy {
	case "single":
		r.populateModelFromMaintenanceSingle(m, data)

	case "recurring-interval":
		r.populateModelFromMaintenanceRecurringInterval(ctx, m, data, diags)

	case "recurring-weekday":
		r.populateModelFromMaintenanceRecurringWeekday(ctx, m, data, diags)

	case "recurring-day-of-month":
		r.populateModelFromMaintenanceRecurringDayOfMonth(ctx, m, data, diags)

	case "cron":
		r.populateModelFromMaintenanceCron(m, data)

	default:
		// manual strategy has no special handling
	}

	r.populateMaintenanceTimeslotList(ctx, m, data, diags)
}

func (*MaintenanceResource) populateModelFromMaintenanceSingle(
	m *maintenance.Maintenance,
	data *MaintenanceResourceModel,
) {
	// Each date is set from what the server returns, and null when it returns
	// none, so a date cleared out of band shows up as a change in the plan.
	data.StartDate = types.StringNull()
	if len(m.DateRange) > 0 {
		data.StartDate = maintenanceDateValue(m.DateRange[0])
	}

	data.EndDate = types.StringNull()
	if len(m.DateRange) > 1 {
		data.EndDate = maintenanceDateValue(m.DateRange[1])
	}
}

// maintenanceDateValue returns d as RFC 3339, or null for the absent value
// (IsZero, decoded from null), so an absent date never shows up as
// 0001-01-01T00:00:00Z.
//
// A floating date, which is what a window created in the Uptime Kuma UI holds,
// is formatted as its wall-clock digits with a Z, the same digits the UI shows
// and the form a configuration of the provider's own single windows takes.
// Converting it with In instead would make the digits differ from both.
// preserveStoredMaintenanceDates writes such a date back floating.
func maintenanceDateValue(d maintenance.DateTime) types.String {
	if d.IsZero() {
		return types.StringNull()
	}

	return types.StringValue(d.Time().Format(time.RFC3339))
}

func (r *MaintenanceResource) populateModelFromMaintenanceRecurringInterval(
	_ context.Context,
	m *maintenance.Maintenance,
	data *MaintenanceResourceModel,
	diags *diag.Diagnostics,
) {
	if m.IntervalDay > 0 {
		data.IntervalDay = types.Int64Value(int64(m.IntervalDay))
	}

	r.populateModelTimeRange(m, data, diags)
}

func (r *MaintenanceResource) populateModelFromMaintenanceRecurringWeekday(
	ctx context.Context,
	m *maintenance.Maintenance,
	data *MaintenanceResourceModel,
	diags *diag.Diagnostics,
) {
	if len(m.Weekdays) > 0 {
		weekdays := make([]int64, len(m.Weekdays))
		for i, w := range m.Weekdays {
			weekdays[i] = int64(w)
		}

		listValue, d := types.ListValueFrom(ctx, types.Int64Type, weekdays)
		diags.Append(d...)
		data.Weekdays = listValue
	}

	r.populateModelTimeRange(m, data, diags)
}

func (r *MaintenanceResource) populateModelFromMaintenanceRecurringDayOfMonth(
	ctx context.Context,
	m *maintenance.Maintenance,
	data *MaintenanceResourceModel,
	diags *diag.Diagnostics,
) {
	if len(m.DaysOfMonth) > 0 {
		daysOfMonth := make([]string, len(m.DaysOfMonth))
		for i, d := range m.DaysOfMonth {
			daysOfMonth[i] = fmt.Sprintf("%v", d)
		}

		listValue, d := types.ListValueFrom(ctx, types.StringType, daysOfMonth)
		diags.Append(d...)
		data.DaysOfMonth = listValue
	}

	r.populateModelTimeRange(m, data, diags)
}

func (*MaintenanceResource) populateModelFromMaintenanceCron(
	m *maintenance.Maintenance,
	data *MaintenanceResourceModel,
) {
	if m.DurationMinutes > 0 {
		data.DurationMinutes = types.Int64Value(int64(m.DurationMinutes))
	}
}

func (*MaintenanceResource) populateMaintenanceTimeslotList(
	_ context.Context,
	m *maintenance.Maintenance,
	data *MaintenanceResourceModel,
	diags *diag.Diagnostics,
) {
	timeslotAttrTypes := map[string]attr.Type{
		"start_date": types.StringType,
		"end_date":   types.StringType,
	}

	if len(m.TimeslotList) > 0 {
		timeslots := make([]TimeslotModel, len(m.TimeslotList))
		for i, ts := range m.TimeslotList {
			timeslots[i] = TimeslotModel{
				StartDate: maintenanceDateValue(ts.StartDate),
				EndDate:   maintenanceDateValue(ts.EndDate),
			}
		}

		timeslotList := make([]attr.Value, len(timeslots))
		for i, ts := range timeslots {
			objValue, d := types.ObjectValue(timeslotAttrTypes, map[string]attr.Value{
				"start_date": ts.StartDate,
				"end_date":   ts.EndDate,
			})
			diags.Append(d...)
			timeslotList[i] = objValue
		}

		listValue, d := types.ListValue(types.ObjectType{AttrTypes: timeslotAttrTypes}, timeslotList)
		diags.Append(d...)
		data.TimeslotList = listValue
	} else {
		listValue, d := types.ListValue(types.ObjectType{AttrTypes: timeslotAttrTypes}, []attr.Value{})
		diags.Append(d...)
		data.TimeslotList = listValue
	}
}

func (*MaintenanceResource) populateModelTimeRange(
	m *maintenance.Maintenance,
	data *MaintenanceResourceModel,
	diags *diag.Diagnostics,
) {
	if len(m.TimeRange) == 2 {
		timeOfDayAttrTypes := map[string]attr.Type{
			"hours":   types.Int64Type,
			"minutes": types.Int64Type,
			"seconds": types.Int64Type,
		}

		startTimeObj, d := types.ObjectValue(timeOfDayAttrTypes, map[string]attr.Value{
			"hours":   types.Int64Value(int64(m.TimeRange[0].Hours)),
			"minutes": types.Int64Value(int64(m.TimeRange[0].Minutes)),
			"seconds": types.Int64Value(int64(m.TimeRange[0].Seconds)),
		})
		diags.Append(d...)
		data.StartTime = startTimeObj

		endTimeObj, d := types.ObjectValue(timeOfDayAttrTypes, map[string]attr.Value{
			"hours":   types.Int64Value(int64(m.TimeRange[1].Hours)),
			"minutes": types.Int64Value(int64(m.TimeRange[1].Minutes)),
			"seconds": types.Int64Value(int64(m.TimeRange[1].Seconds)),
		})
		diags.Append(d...)
		data.EndTime = endTimeObj
	}
}

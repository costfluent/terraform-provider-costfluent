package resources

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"time"

	"github.com/costfluent/terraform-provider-costfluent/internal/apidiag"
	"github.com/costfluent/terraform-provider-costfluent/internal/costfluent"
	"github.com/costfluent/terraform-provider-costfluent/internal/validators"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource                = &DashboardResource{}
	_ resource.ResourceWithConfigure   = &DashboardResource{}
	_ resource.ResourceWithModifyPlan  = &DashboardResource{}
	_ resource.ResourceWithImportState = &DashboardResource{}

	_ resource.ResourceWithValidateConfig = &DashboardResource{}
)

type DashboardResource struct {
	managed
}

type DashboardResourceModel struct {
	ID            types.String `tfsdk:"id"`
	WorkspaceID   types.String `tfsdk:"workspace_id"`
	Title         types.String `tfsdk:"title"`
	IsDefault     types.Bool   `tfsdk:"is_default"`
	DateInterval  types.String `tfsdk:"date_interval"`
	DateBin       types.String `tfsdk:"date_bin"`
	StartDate     types.String `tfsdk:"start_date"`
	EndDate       types.String `tfsdk:"end_date"`
	SavedFilterID types.String `tfsdk:"saved_filter_id"`
	Description   types.String `tfsdk:"description"`
	Tags          types.Set    `tfsdk:"tags"`
	OwnerID       types.String `tfsdk:"owner_id"`
	// ComparisonMode, GroupBy and Amount are the context the dashboard lends its report widgets,
	// written together.
	ComparisonMode types.String `tfsdk:"comparison_mode"`
	GroupBy        types.List   `tfsdk:"group_by"`
	Amount         types.String `tfsdk:"amount"`
	CreatedAt      types.String `tfsdk:"created_at"`
}

func NewDashboardResource() resource.Resource {
	return &DashboardResource{managed{name: "dashboard", needs: Needs{
		Create:      []costfluent.Capability{costfluent.CapabilityCreateDashboard, costfluent.CapabilityViewDashboards},
		Read:        []costfluent.Capability{costfluent.CapabilityViewDashboards},
		Update:      []costfluent.Capability{costfluent.CapabilityUpdateDashboard, costfluent.CapabilityViewDashboards},
		Delete:      []costfluent.Capability{costfluent.CapabilityDeleteDashboard, costfluent.CapabilityViewDashboards},
		Conditional: []Conditional{{Capability: costfluent.CapabilityUpdateDashboard, Sent: sentWhenSet(path.Root("saved_filter_id"))}},
	}}}
}

func (r *DashboardResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a Costfluent dashboard. Its widgets are costfluent_dashboard_widget resources. " +
			r.needs.sentence(),
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "Dashboard ID.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"workspace_id": schema.StringAttribute{
				Optional: true,
				Computed: true,
				Description: "Workspace ID. When omitted, the provider's default workspace at creation " +
					"is recorded and kept, so a later change to the provider's default does not move it.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
					stringplanmodifier.RequiresReplace(),
				},
				Validators: []validator.String{
					validators.TokenPrefix("wsp_"),
				},
			},
			"title": schema.StringAttribute{
				Required:    true,
				Description: "Dashboard title.",
			},
			// No UseStateForUnknown: another dashboard can take the default during the same apply, so
			// an omitted value is only known once this one is read back.
			"is_default": schema.BoolAttribute{
				Optional: true,
				Computed: true,
				Description: "Whether this is the workspace's default dashboard, of which a workspace has at most one. " +
					"True makes it the default in place, taking the default from the dashboard that had it, and an " +
					"apply takes it back when another dashboard has become the default since. False clears it, " +
					"leaving the workspace without a default. Omitted, it follows the workspace: a default moved to " +
					"or from it elsewhere plans no change. Set is_default = true on at most one dashboard per " +
					"workspace, or they take the default from each other on every apply.",
			},
			"date_interval": schema.StringAttribute{
				Optional: true,
				Computed: true,
				Description: "Window the dashboard shows, such as last30Days, last3CompleteMonths (the three whole months " +
					"before this one), throughNext3Months (the first of this month to the last day of the third month " +
					"after it; a widget whose report shows its forecast fills the days to come) or custom. " +
					"https://docs.costfluent.com/api/dashboards lists every value.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"date_bin": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "Period each point covers: hour, day, week, month or quarter.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"start_date": schema.StringAttribute{
				Optional: true,
				Description: "First day of a custom date_interval, YYYY-MM-DD; required with custom and " +
					"ignored otherwise. Every report widget on the dashboard is read over the dashboard's range, " +
					"unless the widget sets a range of its own.",
			},
			"end_date": schema.StringAttribute{
				Optional:    true,
				Description: "Last day of a custom date_interval, YYYY-MM-DD; required with custom and ignored otherwise.",
			},
			"saved_filter_id": schema.StringAttribute{
				Optional: true,
				Description: "ID of a saved filter in the same workspace. Every report widget on the dashboard " +
					"is read through it, on top of its report's own filter. Remove it to detach the filter.",
				Validators: []validator.String{
					validators.TokenPrefix("flt_"),
				},
			},
			"description": schema.StringAttribute{
				Optional:    true,
				Description: "What the dashboard is for, plain text of 1 to 500 characters. Remove it to clear the description.",
				Validators: []validator.String{
					stringvalidator.LengthBetween(1, 500),
				},
			},
			"tags": schema.SetAttribute{
				Optional:    true,
				ElementType: types.StringType,
				Description: "At most ten labels of 1 to 40 characters each, which the console filters dashboards by. " +
					"Tags differing only in case are one. Remove the attribute to clear them.",
				Validators: []validator.Set{
					setvalidator.SizeAtMost(10),
					setvalidator.ValueStringsAre(stringvalidator.LengthBetween(1, 40)),
				},
			},
			"owner_id": schema.StringAttribute{
				Optional: true,
				Computed: true,
				Description: "ID of the member answerable for the dashboard, who must be able to view the workspace's " +
					"dashboards. Unset, the dashboard is owned by the member whose token created it, or by no one " +
					"for an organization token without a creator; removing it keeps the current owner.",
				Validators: []validator.String{
					validators.TokenPrefix("usr_"),
				},
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"comparison_mode": schema.StringAttribute{
				Optional: true,
				Description: "What every CostReport widget on the dashboard compares with: previousPeriod or " +
					"samePeriodLastYear. A widget whose range sets a comparison_mode of its own keeps it. Remove it " +
					"to leave each report's own comparison.",
				Validators: []validator.String{
					stringvalidator.OneOf(dashboardComparisonModes...),
				},
			},
			"amount": schema.StringAttribute{
				Optional: true,
				Description: "The cost every CostReport widget on the dashboard reads in place of its report's: " +
					"billed, effective, list or contracted. Remove it to leave each report's own amount.",
				Validators: []validator.String{
					stringvalidator.OneOf(dashboardAmounts...),
				},
			},
			"group_by": schema.ListNestedAttribute{
				Optional: true,
				Description: fmt.Sprintf("Up to %d slots, outermost first and no slot twice, that the dashboard's "+
					"CostReport widgets with use_dashboard_grouping = true break their cost down by in place of their "+
					"report's grouping. Remove it to clear the dashboard's grouping.", costReportMaxGroupings),
				Validators: []validator.List{
					listvalidator.SizeAtMost(costReportMaxGroupings),
				},
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"dimension": schema.StringAttribute{
							Required:    true,
							Description: "One of " + strings.Join(costfluent.CostGroupDimensions(), ", ") + ".",
							Validators: []validator.String{
								stringvalidator.OneOfCaseInsensitive(costfluent.CostGroupDimensions()...),
							},
						},
						"key": schema.StringAttribute{
							Optional: true,
							Description: fmt.Sprintf("What the dimension needs to name a group, and only Tag and "+
								"VirtualTag take one: the tag key, at most %d characters, for Tag; the `id` of a "+
								"`costfluent_virtual_tag`, not its `key`, for VirtualTag.", costReportMaxGroupingKeyLength),
						},
					},
				},
			},
			"created_at": schema.StringAttribute{
				Computed:    true,
				Description: "Creation timestamp.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
		},
	}
}

// dashboardComparisonModes are the comparisons a dashboard lends its report widgets.
var dashboardComparisonModes = []string{"previousPeriod", "samePeriodLastYear"}

// dashboardAmounts are the cost amounts a dashboard lends its report widgets.
var dashboardAmounts = []string{"billed", "effective", "list", "contracted"}

// ValidateConfig refuses at plan the grouping slots the API refuses at apply, by the cost report's
// rules, which the API holds a dashboard's grouping to as well.
func (r *DashboardResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var config DashboardResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	validateCostReportGrouping(ctx, config.GroupBy, &resp.Diagnostics)
}

func (r *DashboardResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan DashboardResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.WorkspaceID = resolvedWorkspace(r.client, plan.WorkspaceID)

	input := &costfluent.CreateDashboardInput{
		WorkspaceID:  plan.WorkspaceID.ValueString(),
		Title:        plan.Title.ValueString(),
		IsDefault:    plan.IsDefault.ValueBool(),
		DateInterval: knownString(plan.DateInterval),
		DateBin:      knownString(plan.DateBin),
		StartDate:    knownString(plan.StartDate),
		EndDate:      knownString(plan.EndDate),
		Description:  knownString(plan.Description),
		Tags:         configuredTags(ctx, plan.Tags, &resp.Diagnostics),
		OwnerID:      knownString(plan.OwnerID),
	}
	// Unset, all are left out: a new dashboard has no context to clear.
	if !plan.ComparisonMode.IsNull() || !plan.GroupBy.IsNull() || !plan.Amount.IsNull() {
		input.Context = plannedDashboardContext(ctx, plan, &resp.Diagnostics)
	}
	if resp.Diagnostics.HasError() {
		return
	}

	dashboard, err := r.client.CreateDashboard(ctx, input)
	if err != nil {
		createFailed(ctx, resp, "Failed to create dashboard", err, plan.WorkspaceID)
		return
	}

	// The dashboard exists from here, so a failure to attach the filter still records it: the next
	// apply attaches the filter rather than creating a second dashboard.
	if !plan.SavedFilterID.IsNull() {
		attached, err := r.client.SetDashboardSavedFilter(ctx, plan.WorkspaceID.ValueString(), dashboard.ID, plan.SavedFilterID.ValueStringPointer())
		if err != nil {
			resp.Diagnostics.Append(mapDashboardToModel(ctx, dashboard, &plan)...)
			resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
			apidiag.AddError(&resp.Diagnostics, "Failed to attach the saved filter to the dashboard", err)
			return
		}
		dashboard = attached
	}

	resp.Diagnostics.Append(mapDashboardToModel(ctx, dashboard, &plan)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
	resp.Diagnostics.Append(setETag(ctx, resp.Private, dashboard.ETag)...)
}

func (r *DashboardResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state DashboardResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	state.WorkspaceID = resolvedWorkspace(r.client, state.WorkspaceID)

	dashboard, err := r.client.GetDashboard(ctx, state.WorkspaceID.ValueString(), state.ID.ValueString())
	if costfluent.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		apidiag.AddError(&resp.Diagnostics, "Failed to read dashboard", err)
		return
	}

	resp.Diagnostics.Append(mapDashboardToModel(ctx, dashboard, &state)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
	resp.Diagnostics.Append(setETag(ctx, resp.Private, dashboard.ETag)...)
}

func (r *DashboardResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state DashboardResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	workspaceID, id := state.WorkspaceID.ValueString(), state.ID.ValueString()
	input := &costfluent.UpdateDashboardInput{}
	if !plan.Title.Equal(state.Title) {
		input.Title = plan.Title.ValueStringPointer()
	}
	if !plan.DateInterval.Equal(state.DateInterval) {
		input.DateInterval = knownString(plan.DateInterval)
	}
	if !plan.DateBin.Equal(state.DateBin) {
		input.DateBin = knownString(plan.DateBin)
	}
	// A range is set whole: the dates go with the interval they belong to.
	if !plan.StartDate.Equal(state.StartDate) || !plan.EndDate.Equal(state.EndDate) || !plan.DateInterval.Equal(state.DateInterval) {
		input.DateInterval = knownString(plan.DateInterval)
		input.StartDate = knownString(plan.StartDate)
		input.EndDate = knownString(plan.EndDate)
	}

	var dashboard *costfluent.Dashboard
	var err error
	if !plan.Description.Equal(state.Description) {
		// Removed from the configuration, it is cleared, which the API takes as an empty one.
		cleared := plan.Description.ValueString()
		input.Description = &cleared
	}
	if !plan.Tags.Equal(state.Tags) {
		tags := configuredTags(ctx, plan.Tags, &resp.Diagnostics)
		if tags == nil {
			tags = []string{}
		}
		input.Tags = &tags
	}
	if !plan.OwnerID.IsUnknown() && !plan.OwnerID.IsNull() && !plan.OwnerID.Equal(state.OwnerID) {
		input.OwnerID = plan.OwnerID.ValueStringPointer()
	}
	// The API replaces the comparison, the grouping and the amount together, so all go when any
	// changed, and one removed from the configuration is cleared.
	if !plan.ComparisonMode.Equal(state.ComparisonMode) || !plan.GroupBy.Equal(state.GroupBy) || !plan.Amount.Equal(state.Amount) {
		input.Context = plannedDashboardContext(ctx, plan, &resp.Diagnostics)
	}
	if resp.Diagnostics.HasError() {
		return
	}

	if !reflect.ValueOf(*input).IsZero() {
		err = retryWhenUnchanged(ifMatch(ctx, req.Private, &resp.Diagnostics), func(condition costfluent.RequestOption) error {
			var err error
			dashboard, err = r.client.UpdateDashboard(ctx, workspaceID, id, input, condition)
			return err
		}, func() (string, bool, error) {
			return r.readUnchanged(ctx, workspaceID, id, state, &resp.Diagnostics)
		})
		if changedOutsideTerraform(err, &resp.Diagnostics, "Dashboard", false) {
			return
		}
		if err != nil {
			apidiag.AddError(&resp.Diagnostics, "Failed to update dashboard", err)
			return
		}
	}

	if !plan.SavedFilterID.Equal(state.SavedFilterID) {
		attached, err := r.client.SetDashboardSavedFilter(ctx, workspaceID, id, plan.SavedFilterID.ValueStringPointer())
		if err != nil {
			keepWrittenVersion(ctx, resp, dashboard)
			apidiag.AddError(&resp.Diagnostics, "Failed to set the dashboard's saved filter", err)
			return
		}
		dashboard = attached
	}

	// No If-Match: the target is absolute, and a sibling made default in this same apply moves this
	// row's version without changing anything Terraform wrote.
	if !plan.IsDefault.IsUnknown() && !plan.IsDefault.Equal(state.IsDefault) {
		set, err := r.client.SetDashboardDefault(ctx, workspaceID, id, plan.IsDefault.ValueBool())
		if err != nil {
			keepWrittenVersion(ctx, resp, dashboard)
			apidiag.AddError(&resp.Diagnostics, "Failed to set whether the dashboard is the default", err)
			return
		}
		dashboard = set
	}

	if dashboard == nil {
		// Nothing this resource writes changed, so the dashboard is read back instead.
		if dashboard, err = r.client.GetDashboard(ctx, workspaceID, id); err != nil {
			apidiag.AddError(&resp.Diagnostics, "Failed to read dashboard", err)
			return
		}
	}

	resp.Diagnostics.Append(mapDashboardToModel(ctx, dashboard, &plan)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
	resp.Diagnostics.Append(setETag(ctx, resp.Private, dashboard.ETag)...)
}

// keepWrittenVersion records the version a write before a failed one left: it is Terraform's own, so the
// next write is not refused for it.
func keepWrittenVersion(ctx context.Context, resp *resource.UpdateResponse, written *costfluent.Dashboard) {
	if written != nil {
		resp.Diagnostics.Append(setETag(ctx, resp.Private, written.ETag)...)
	}
}

// readUnchanged reads the dashboard again for retryWhenUnchanged: its version, and whether it reads
// as before does in everything Terraform manages. Restricting the dashboard or changing who it is
// shared with moves its version without changing any of that.
func (r *DashboardResource) readUnchanged(
	ctx context.Context, workspaceID, id string, before DashboardResourceModel, diags *diag.Diagnostics,
) (string, bool, error) {
	dashboard, err := r.client.GetDashboard(ctx, workspaceID, id)
	if err != nil {
		return "", false, err
	}
	read := before
	if d := mapDashboardToModel(ctx, dashboard, &read); d.HasError() {
		diags.Append(d...)
		return "", false, errNotCompared
	}
	return dashboard.ETag, sameAttributes(read, before), nil
}

func (r *DashboardResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state DashboardResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	workspaceID, id := state.WorkspaceID.ValueString(), state.ID.ValueString()
	err := retryWhenUnchanged(ifMatch(ctx, req.Private, &resp.Diagnostics), func(condition costfluent.RequestOption) error {
		return r.client.DeleteDashboard(ctx, workspaceID, id, condition)
	}, func() (string, bool, error) {
		return r.readUnchanged(ctx, workspaceID, id, state, &resp.Diagnostics)
	})
	if costfluent.IsNotFound(err) || changedOutsideTerraform(err, &resp.Diagnostics, "Dashboard", true) {
		return
	}
	if err != nil {
		apidiag.AddError(&resp.Diagnostics, "Failed to delete dashboard", err)
	}
}

// ImportState takes "<workspace ID>:<ID>", or a bare ID in the provider's workspace.
func (r *DashboardResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importOptionallyWorkspaceScoped(ctx, req, resp)
}

func mapDashboardToModel(ctx context.Context, d *costfluent.Dashboard, model *DashboardResourceModel) diag.Diagnostics {
	var diags diag.Diagnostics
	model.ID = types.StringValue(d.ID)
	model.Title = types.StringValue(d.Title)
	model.IsDefault = types.BoolValue(d.IsDefault)
	model.DateInterval = sameEnum(model.DateInterval, d.DateInterval)
	model.DateBin = sameEnum(model.DateBin, d.DateBin)
	// Only a custom interval has dates. The API drops those sent beside a preset, so the configured
	// ones are kept: the attributes are not computed, and taking the API's null would fail the
	// apply as an inconsistent result and plan them back on every refresh.
	if d.DateInterval == "custom" {
		model.StartDate = types.StringPointerValue(d.StartDate)
		model.EndDate = types.StringPointerValue(d.EndDate)
	}
	model.SavedFilterID = types.StringPointerValue(d.SavedFilterID)
	model.Description = types.StringPointerValue(d.Description)
	// No tags read back as an unset attribute, so a configuration without one plans nothing.
	if len(d.Tags) > 0 || !model.Tags.IsNull() {
		tags := make([]attr.Value, 0, len(d.Tags))
		for _, tag := range d.Tags {
			tags = append(tags, types.StringValue(tag))
		}
		model.Tags = types.SetValueMust(types.StringType, tags)
	}
	model.OwnerID = types.StringPointerValue(d.OwnerID)
	model.ComparisonMode = types.StringPointerValue(d.Context.ComparisonMode)
	model.Amount = types.StringPointerValue(d.Context.Amount)
	// No grouping reads back as an unset attribute, so a configuration without one plans nothing.
	if len(d.Context.GroupBy) > 0 || !model.GroupBy.IsNull() {
		groupBy, groupDiags := groupingList(ctx, model.GroupBy, d.Context.GroupBy)
		diags.Append(groupDiags...)
		model.GroupBy = groupBy
	}
	model.CreatedAt = types.StringValue(d.CreatedAt.Format(time.RFC3339))
	return diags
}

// plannedDashboardContext is the comparison, grouping and amount a plan sets, as one context: the
// API replaces every member together, so one the plan leaves unset is cleared.
func plannedDashboardContext(ctx context.Context, plan DashboardResourceModel, diags *diag.Diagnostics) *costfluent.DashboardContext {
	dashboardContext := &costfluent.DashboardContext{ComparisonMode: knownString(plan.ComparisonMode), Amount: knownString(plan.Amount)}
	if plan.GroupBy.IsNull() || plan.GroupBy.IsUnknown() {
		return dashboardContext
	}
	var slots []CostReportGroupingModel
	diags.Append(plan.GroupBy.ElementsAs(ctx, &slots, false)...)
	for _, slot := range slots {
		dashboardContext.GroupBy = append(dashboardContext.GroupBy, costfluent.Grouping{
			Dimension: slot.Dimension.ValueString(),
			Key:       knownString(slot.Key),
		})
	}
	return dashboardContext
}

// configuredTags reads the configured tags; nil when the attribute is unset or unknown.
func configuredTags(ctx context.Context, tags types.Set, diags *diag.Diagnostics) []string {
	if tags.IsNull() || tags.IsUnknown() {
		return nil
	}
	var values []string
	diags.Append(tags.ElementsAs(ctx, &values, false)...)
	return values
}

package resources

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"time"

	"github.com/costfluent/terraform-provider-costfluent/internal/apidiag"
	"github.com/costfluent/terraform-provider-costfluent/internal/costfluent"
	"github.com/costfluent/terraform-provider-costfluent/internal/validators"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource                   = &CostAlertResource{}
	_ resource.ResourceWithConfigure      = &CostAlertResource{}
	_ resource.ResourceWithModifyPlan     = &CostAlertResource{}
	_ resource.ResourceWithImportState    = &CostAlertResource{}
	_ resource.ResourceWithValidateConfig = &CostAlertResource{}
)

type CostAlertResource struct {
	managed
}

type CostAlertResourceModel struct {
	ID                         types.String `tfsdk:"id"`
	WorkspaceID                types.String `tfsdk:"workspace_id"`
	Name                       types.String `tfsdk:"name"`
	ThresholdType              types.String `tfsdk:"threshold_type"`
	ThresholdValue             types.String `tfsdk:"threshold_value"`
	ComparisonPeriod           types.String `tfsdk:"comparison_period"`
	MinimumAmount              types.String `tfsdk:"minimum_amount"`
	ProviderIDs                types.List   `tfsdk:"provider_ids"`
	Filter                     types.String `tfsdk:"filter"`
	AppIDs                     types.List   `tfsdk:"app_ids"`
	EvaluationFrequencyMinutes types.Int64  `tfsdk:"evaluation_frequency_minutes"`
	IsPaused                   types.Bool   `tfsdk:"is_paused"`
	Status                     types.String `tfsdk:"status"`
	LastEvaluatedAt            types.String `tfsdk:"last_evaluated_at"`
	CreatedAt                  types.String `tfsdk:"created_at"`
	UpdatedAt                  types.String `tfsdk:"updated_at"`
	Condition                  types.Object `tfsdk:"condition"`
	GroupBy                    types.Object `tfsdk:"group_by"`
	Severity                   types.String `tfsdk:"severity"`
	ArchivedAt                 types.String `tfsdk:"archived_at"`
	UnitCostMetricID           types.String `tfsdk:"unit_cost_metric_id"`
	UnitCostLabelFilter        types.List   `tfsdk:"unit_cost_label_filter"`
	UnitCostScale              types.Int64  `tfsdk:"unit_cost_scale"`
	SavedFilterID              types.String `tfsdk:"saved_filter_id"`
	Amount                     types.String `tfsdk:"amount"`
	Blocks                     types.List   `tfsdk:"blocks"`
}

func NewCostAlertResource() resource.Resource {
	return &CostAlertResource{managed{name: "cost_alert", needs: Needs{
		Create:      []costfluent.Capability{costfluent.CapabilityManageAlerts, costfluent.CapabilityViewCosts},
		Read:        []costfluent.Capability{costfluent.CapabilityViewCosts},
		Update:      []costfluent.Capability{costfluent.CapabilityManageAlerts, costfluent.CapabilityViewCosts},
		Delete:      []costfluent.Capability{costfluent.CapabilityManageAlerts, costfluent.CapabilityViewCosts},
		Conditional: []Conditional{{Capability: costfluent.CapabilityViewCosts, Sent: sentForCQL(path.MatchRoot("filter"))}},
	}}}
}

func (r *CostAlertResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a Costfluent cost alert: a threshold on a workspace's cost, optionally narrowed to " +
			"providers and a filter, that notifies the linked apps when it is crossed. " +
			r.needs.sentence(),
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "Cost alert ID.",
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
			"name": schema.StringAttribute{
				Required:    true,
				Description: "Alert name.",
			},
			"threshold_type": schema.StringAttribute{
				Required: true,
				Description: "What the threshold measures: absolute (the increase in cost against comparison_period, " +
					"in the alert's currency), percentageIncrease (that increase as a percentage), budgetPercentage " +
					"(the month-to-date spend, from the 1st of the month through the last settled day, reaching " +
					"threshold_value in the alert's currency; it references no budget), tagCoverageBelow (the " +
					"workspace's tag coverage falling below threshold_value percent), unitCostAbove (the cost per unit " +
					"of unit_cost_metric_id over the trailing seven settled days, as a report's unit cost line states it, " +
					"rising above threshold_value in the alert's currency), condition (the condition " +
					"attribute's window, comparison, direction and measure, optionally per group of group_by) or anomaly " +
					"(each value of group_by, which it needs, held against its own usual daily cost as anomaly detection " +
					"scores spend, firing for a value that stands out by at least threshold_value in the alert's currency).",
				Validators: []validator.String{
					stringvalidator.OneOf(
						costfluent.CostAlertThresholdAbsolute,
						costfluent.CostAlertThresholdPercentageIncrease,
						costfluent.CostAlertThresholdBudgetPercentage,
						costfluent.CostAlertThresholdTagCoverageBelow,
						costfluent.CostAlertThresholdUnitCostAbove,
						costfluent.CostAlertThresholdCondition,
						costfluent.CostAlertThresholdAnomaly,
					),
				},
			},
			"threshold_value": schema.StringAttribute{
				Required: true,
				Description: "Threshold, in the unit threshold_type names, as a decimal string (\"250\", \"12.5\"). " +
					"Must be greater than zero, or 0 or more for anomaly, where 0 tells every value that stands out. " +
					"The same number at another scale is not a change.",
				Validators: []validator.String{
					validators.Decimal(),
				},
			},
			"comparison_period": schema.StringAttribute{
				Optional: true,
				Description: "Period a percentageIncrease threshold compares against: previousDay, previousWeek, " +
					"previousMonth or sameDayLastMonth. Removing it clears it in place, so the alert compares with the previous day.",
				Validators: []validator.String{
					stringvalidator.OneOf(
						costfluent.CostAlertComparePreviousDay,
						costfluent.CostAlertComparePreviousWeek,
						costfluent.CostAlertComparePreviousMonth,
						costfluent.CostAlertCompareSameDayLastMonth,
					),
				},
			},
			"minimum_amount": schema.StringAttribute{
				Optional: true,
				Description: "Increase in the workspace currency a percentageIncrease alert's cost must also reach " +
					"before it fires, as a decimal string (\"50\"), so a large percentage of a small cost stays " +
					"quiet. Zero or none is no floor; only a percentageIncrease alert takes one.",
				Validators: []validator.String{
					validators.Decimal(),
				},
			},
			"provider_ids": schema.ListAttribute{
				Optional:    true,
				ElementType: types.StringType,
				Description: "Providers whose cost the alert watches. Omit or empty for every provider.",
			},
			"filter": schema.StringAttribute{
				Optional: true,
				Description: "Cost filter narrowing what the alert watches, as CQL text, such as " +
					"`costs.service = 'Amazon EC2'`, or as its JSON document (build it with jsonencode). The API " +
					"stores and returns the JSON document; the configured text is kept while it means the filter " +
					"the API stores. Removing it clears it in place.",
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
				},
			},
			"saved_filter_id": schema.StringAttribute{
				Optional: true,
				Description: "Saved filter token of the alert's workspace, measured on top of `filter`. It stays a live " +
					"reference: editing the saved filter changes what the alert measures. Removing it measures through none.",
				Validators: []validator.String{
					validators.TokenPrefix("flt_"),
				},
			},
			"app_ids": schema.ListAttribute{
				Optional:    true,
				ElementType: types.StringType,
				Description: "Connected apps the alert notifies. Emptying or removing it removes every channel in place.",
			},
			"evaluation_frequency_minutes": schema.Int64Attribute{
				Optional:    true,
				Computed:    true,
				Description: "How often the alert is evaluated, 15 to 1440 minutes. Defaults to 60.",
				Validators: []validator.Int64{
					int64validator.Between(15, 1440),
				},
				PlanModifiers: []planmodifier.Int64{
					int64planmodifier.UseStateForUnknown(),
				},
			},
			"is_paused": schema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(false),
				Description: "Whether evaluation is paused.",
			},
			"status": schema.StringAttribute{
				Computed:    true,
				Description: "Alert status.",
			},
			"last_evaluated_at": schema.StringAttribute{
				Computed:    true,
				Description: "When the alert was last evaluated.",
			},
			"created_at": schema.StringAttribute{
				Computed:    true,
				Description: "Creation timestamp.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"updated_at": schema.StringAttribute{
				Computed:    true,
				Description: "Last update timestamp.",
			},
			"condition": costAlertConditionSchema(),
			"group_by":  costAlertGroupBySchema(),
			"severity": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString(costfluent.CostAlertSeverityWarning),
				Description: "info, warning or critical, which messages and webhooks carry. Defaults to warning.",
				Validators: []validator.String{stringvalidator.OneOf(
					costfluent.CostAlertSeverityInfo, costfluent.CostAlertSeverityWarning, costfluent.CostAlertSeverityCritical,
				)},
			},
			"blocks": costAlertBlocksSchema(),
			"amount": schema.StringAttribute{
				Optional: true,
				Description: "The cost the alert measures: billed, effective, list or contracted. Unset measures effective " +
					"cost. Refused on tagCoverageBelow, anomaly and a commitmentCoverage condition, which measure no cost.",
				Validators: []validator.String{stringvalidator.OneOf(costfluent.Amounts()...)},
			},
			"unit_cost_metric_id": schema.StringAttribute{
				Optional: true,
				Description: "The `costfluent_business_metric` of the alert's workspace a unitCostAbove alert divides " +
					"its cost by. Required for unitCostAbove and refused on any other threshold type.",
				Validators: []validator.String{
					validators.TokenPrefix("bmt_"),
				},
			},
			// The API keeps a label filter an update leaves out and reads an empty one as none, which
			// the SDK cannot send, so taking the filter away replaces the alert.
			"unit_cost_label_filter": unitCostLabelFilterSchema("alert", []planmodifier.List{
				listplanmodifier.RequiresReplaceIf(labelFilterRemoved,
					"Removing the label filter replaces the alert.", "Removing the label filter replaces the alert."),
			}),
			"unit_cost_scale": schema.Int64Attribute{
				Optional: true,
				Description: "How many units of the metric a unitCostAbove alert's figure is for: `1`, `100`, `1000`, " +
					"`1000000` or `1000000000`. Unset is `1`. Only with unit_cost_metric_id.",
				Validators: []validator.Int64{
					int64validator.OneOf(1, 100, 1_000, 1_000_000, 1_000_000_000),
				},
			},
			"archived_at": schema.StringAttribute{
				Computed: true,
				Description: "When the alert was archived in the app or through the API: kept, never evaluated. " +
					"Archiving is not configuration, so Terraform neither sets nor clears it.",
			},
		},
	}
}

// ValidateConfig refuses at plan what the API would refuse at apply: a condition alert without its
// condition, a condition on another type, an anomaly alert without its grouping, a grouping on
// anything but a condition or anomaly alert, a unit cost alert without its metric, and the unit cost
// attributes on another type.
func (r *CostAlertResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var config CostAlertResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() || config.ThresholdType.IsUnknown() || config.Condition.IsUnknown() {
		return
	}
	isCondition := config.ThresholdType.ValueString() == costfluent.CostAlertThresholdCondition
	switch {
	case isCondition && config.Condition.IsNull():
		resp.Diagnostics.AddAttributeError(path.Root("condition"), "Missing condition",
			"A cost alert with threshold_type condition needs a condition.")
	case !isCondition && !config.Condition.IsNull():
		resp.Diagnostics.AddAttributeError(path.Root("condition"), "Condition on another threshold type",
			"Only a cost alert with threshold_type condition takes a condition.")
	}
	isAnomaly := config.ThresholdType.ValueString() == costfluent.CostAlertThresholdAnomaly
	switch {
	case isAnomaly && config.GroupBy.IsNull():
		resp.Diagnostics.AddAttributeError(path.Root("group_by"), "Missing grouping",
			"A cost alert with threshold_type anomaly needs group_by, the grouping whose values it scores.")
	case !isCondition && !isAnomaly && !config.GroupBy.IsNull() && !config.GroupBy.IsUnknown():
		resp.Diagnostics.AddAttributeError(path.Root("group_by"), "Grouping on another threshold type",
			"Only a cost alert with threshold_type condition or anomaly is evaluated per group.")
	}

	isUnitCost := config.ThresholdType.ValueString() == costfluent.CostAlertThresholdUnitCostAbove
	switch {
	case isUnitCost && config.UnitCostMetricID.IsNull():
		resp.Diagnostics.AddAttributeError(path.Root("unit_cost_metric_id"), "Missing business metric",
			"A cost alert with threshold_type unitCostAbove needs unit_cost_metric_id, the business metric it divides by.")
	case !isUnitCost:
		for _, attribute := range []struct {
			name string
			set  bool
		}{
			{"unit_cost_metric_id", !config.UnitCostMetricID.IsNull()},
			{"unit_cost_label_filter", !config.UnitCostLabelFilter.IsNull()},
			{"unit_cost_scale", !config.UnitCostScale.IsNull()},
		} {
			if attribute.set {
				resp.Diagnostics.AddAttributeError(path.Root(attribute.name), "Unit cost on another threshold type",
					"Only a cost alert with threshold_type unitCostAbove takes "+attribute.name+".")
			}
		}
	}
	validateUnitCostLabelFilter(ctx, config.UnitCostLabelFilter, path.Root("unit_cost_label_filter"), &resp.Diagnostics)
	validateCostAlertBlocks(ctx, config.Blocks, &resp.Diagnostics)
}

// labelFilterRemoved is true when a configured label filter is taken away from an alert that keeps
// its unit cost type; a change of type clears the filter in place.
func labelFilterRemoved(ctx context.Context, req planmodifier.ListRequest, resp *listplanmodifier.RequiresReplaceIfFuncResponse) {
	var threshold types.String
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("threshold_type"), &threshold)...)
	resp.RequiresReplace = !req.StateValue.IsNull() && req.PlanValue.IsNull() &&
		threshold.ValueString() == costfluent.CostAlertThresholdUnitCostAbove
}

func (r *CostAlertResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan CostAlertResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.WorkspaceID = resolvedWorkspace(r.client, plan.WorkspaceID)

	input := &costfluent.CreateCostAlertInput{
		WorkspaceID:      plan.WorkspaceID.ValueString(),
		Name:             plan.Name.ValueString(),
		ThresholdType:    plan.ThresholdType.ValueString(),
		ThresholdValue:   costfluent.Decimal(plan.ThresholdValue.ValueString()),
		ComparisonPeriod: knownString(plan.ComparisonPeriod),
		Filter:           knownString(plan.Filter),
		Condition:        conditionFromPlan(ctx, plan.Condition, &resp.Diagnostics),
		GroupBy:          groupingFromPlan(ctx, plan.GroupBy, &resp.Diagnostics),
		Severity:         knownString(plan.Severity),
		Amount:           knownString(plan.Amount),

		UnitCostMetricID:    knownString(plan.UnitCostMetricID),
		UnitCostLabelFilter: unitCostLabelFilter(ctx, plan.UnitCostLabelFilter, &resp.Diagnostics),
		UnitCostScale:       knownInt(plan.UnitCostScale),
		SavedFilterID:       knownString(plan.SavedFilterID),
	}
	if !plan.MinimumAmount.IsNull() && !plan.MinimumAmount.IsUnknown() {
		floor := costfluent.Decimal(plan.MinimumAmount.ValueString())
		input.MinimumAmount = &floor
	}
	if !plan.Blocks.IsNull() && !plan.Blocks.IsUnknown() {
		blocks, diags := subscriptionBlocksInput(ctx, plan.Blocks)
		resp.Diagnostics.Append(diags...)
		input.Blocks = blocks
	}
	if !plan.ProviderIDs.IsNull() {
		resp.Diagnostics.Append(plan.ProviderIDs.ElementsAs(ctx, &input.ProviderIDs, false)...)
	}
	if !plan.AppIDs.IsNull() {
		resp.Diagnostics.Append(plan.AppIDs.ElementsAs(ctx, &input.AppIDs, false)...)
	}
	if !plan.EvaluationFrequencyMinutes.IsNull() && !plan.EvaluationFrequencyMinutes.IsUnknown() {
		minutes := int(plan.EvaluationFrequencyMinutes.ValueInt64())
		input.EvaluationFrequencyMinutes = &minutes
	}
	if resp.Diagnostics.HasError() {
		return
	}

	alert, err := r.client.CreateCostAlert(ctx, input)
	if err != nil {
		createFailed(ctx, resp, "Failed to create cost alert", err, plan.WorkspaceID)
		return
	}
	if plan.IsPaused.ValueBool() {
		// In state before the pause, so a failure there leaves a tainted alert Terraform replaces,
		// not one no state knows of.
		created := plan
		diags := mapCostAlertToModel(ctx, r.client, alert, &created)
		if diags.HasError() {
			createdButUnmapped(ctx, resp, alert.ID, diags, plan.WorkspaceID)
			return
		}
		resp.Diagnostics.Append(diags...)
		resp.Diagnostics.Append(resp.State.Set(ctx, created)...)
		if resp.Diagnostics.HasError() {
			return
		}
		if alert, err = r.setPaused(ctx, plan.WorkspaceID.ValueString(), alert.ID, true); err != nil {
			apidiag.AddError(&resp.Diagnostics, "Failed to pause cost alert", err)
			return
		}
	}

	diags := mapCostAlertToModel(ctx, r.client, alert, &plan)
	if diags.HasError() {
		createdButUnmapped(ctx, resp, alert.ID, diags, plan.WorkspaceID)
		return
	}
	resp.Diagnostics.Append(diags...)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
	resp.Diagnostics.Append(setETag(ctx, resp.Private, alert.ETag)...)
}

func (r *CostAlertResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state CostAlertResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	state.WorkspaceID = resolvedWorkspace(r.client, state.WorkspaceID)

	alert, err := r.client.GetCostAlert(ctx, state.WorkspaceID.ValueString(), state.ID.ValueString())
	if costfluent.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		apidiag.AddError(&resp.Diagnostics, "Failed to read cost alert", err)
		return
	}

	resp.Diagnostics.Append(mapCostAlertToModel(ctx, r.client, alert, &state)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
	resp.Diagnostics.Append(setETag(ctx, resp.Private, alert.ETag)...)
}

func (r *CostAlertResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state CostAlertResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	workspaceID, id := state.WorkspaceID.ValueString(), state.ID.ValueString()
	input := &costfluent.UpdateCostAlertInput{}
	if !plan.Name.Equal(state.Name) {
		input.Name = plan.Name.ValueStringPointer()
	}
	if !plan.ThresholdType.Equal(state.ThresholdType) {
		input.ThresholdType = plan.ThresholdType.ValueStringPointer()
	}
	if !sameDecimal(plan.ThresholdValue, state.ThresholdValue) {
		threshold := costfluent.Decimal(plan.ThresholdValue.ValueString())
		input.ThresholdValue = &threshold
	}
	if !plan.ComparisonPeriod.Equal(state.ComparisonPeriod) {
		input.ComparisonPeriod = knownString(plan.ComparisonPeriod)
		input.ClearComparisonPeriod = plan.ComparisonPeriod.IsNull()
	}
	if !plan.Filter.Equal(state.Filter) {
		input.Filter = knownString(plan.Filter)
		input.ClearFilter = plan.Filter.IsNull()
	}
	if !plan.SavedFilterID.Equal(state.SavedFilterID) {
		input.SavedFilterID = knownString(plan.SavedFilterID)
		input.ClearSavedFilter = plan.SavedFilterID.IsNull()
	}
	if !plan.MinimumAmount.IsUnknown() && !sameDecimal(plan.MinimumAmount, state.MinimumAmount) {
		if plan.MinimumAmount.IsNull() {
			input.ClearMinimumAmount = true
		} else {
			floor := costfluent.Decimal(plan.MinimumAmount.ValueString())
			input.MinimumAmount = &floor
		}
	}
	if !plan.ProviderIDs.Equal(state.ProviderIDs) {
		input.ProviderIDs = replacedList(ctx, plan.ProviderIDs, &resp.Diagnostics)
	}
	if !plan.AppIDs.Equal(state.AppIDs) {
		input.AppIDs = replacedList(ctx, plan.AppIDs, &resp.Diagnostics)
	}
	if !plan.Condition.Equal(state.Condition) {
		// A condition alert always has one, so a removed condition is the threshold type's change,
		// which the API reads.
		input.Condition = conditionFromPlan(ctx, plan.Condition, &resp.Diagnostics)
	}
	if !plan.GroupBy.Equal(state.GroupBy) {
		input.GroupBy = groupingFromPlan(ctx, plan.GroupBy, &resp.Diagnostics)
		input.ClearGroupBy = plan.GroupBy.IsNull()
	}
	if !plan.Severity.IsUnknown() && !plan.Severity.Equal(state.Severity) {
		input.Severity = knownString(plan.Severity)
	}
	if !plan.Amount.IsUnknown() && !plan.Amount.Equal(state.Amount) {
		// Unset is effective cost, which the API takes on every alert, so a removed amount is cleared.
		amount := costfluent.AmountEffective
		if !plan.Amount.IsNull() {
			amount = plan.Amount.ValueString()
		}
		input.Amount = &amount
	}
	// Configured blocks are sent on every update, so a change of type that would strip a changes
	// block is refused rather than applied without it; removed blocks are cleared.
	if !plan.Blocks.IsUnknown() && (!plan.Blocks.IsNull() || !state.Blocks.IsNull()) {
		blocks := []costfluent.CostReportSubscriptionBlock{}
		if !plan.Blocks.IsNull() {
			var diags diag.Diagnostics
			blocks, diags = subscriptionBlocksInput(ctx, plan.Blocks)
			resp.Diagnostics.Append(diags...)
		}
		input.Blocks = &blocks
	}
	// A change of type clears the unit cost in place, so only a unit cost alert sends its own.
	if plan.ThresholdType.ValueString() == costfluent.CostAlertThresholdUnitCostAbove {
		if !plan.UnitCostMetricID.Equal(state.UnitCostMetricID) {
			input.UnitCostMetricID = knownString(plan.UnitCostMetricID)
		}
		if !plan.UnitCostLabelFilter.Equal(state.UnitCostLabelFilter) {
			input.UnitCostLabelFilter = unitCostLabelFilter(ctx, plan.UnitCostLabelFilter, &resp.Diagnostics)
		}
		if !plan.UnitCostScale.Equal(state.UnitCostScale) {
			// Unset is one unit, which the API keeps otherwise.
			scale := 1
			if !plan.UnitCostScale.IsNull() && !plan.UnitCostScale.IsUnknown() {
				scale = int(plan.UnitCostScale.ValueInt64())
			}
			input.UnitCostScale = &scale
		}
	}
	if resp.Diagnostics.HasError() {
		return
	}
	if !plan.EvaluationFrequencyMinutes.IsUnknown() && !plan.EvaluationFrequencyMinutes.Equal(state.EvaluationFrequencyMinutes) {
		minutes := int(plan.EvaluationFrequencyMinutes.ValueInt64())
		input.EvaluationFrequencyMinutes = &minutes
	}

	// The first write carries the ETag of the last read; a pause after an update carries the
	// update's, so a change made between the two is refused too.
	condition := ifMatch(ctx, req.Private, &resp.Diagnostics)
	var alert *costfluent.CostAlert
	var err error
	if !reflect.ValueOf(*input).IsZero() {
		// The update sends only what changed, so a retry over an unchanged alert writes what the
		// first attempt would have.
		err = retryWhenUnchanged(condition, func(condition costfluent.RequestOption) error {
			var err error
			alert, err = r.client.UpdateCostAlert(ctx, workspaceID, id, input, condition)
			return err
		}, func() (string, bool, error) {
			return r.readUnchanged(ctx, workspaceID, id, state, &resp.Diagnostics)
		})
		if changedOutsideTerraform(err, &resp.Diagnostics, "Cost alert", false) {
			return
		}
		if err != nil {
			apidiag.AddError(&resp.Diagnostics, "Failed to update cost alert", err)
			return
		}
		condition = costfluent.IfMatch(alert.ETag)
	}
	if !plan.IsPaused.Equal(state.IsPaused) {
		var paused *costfluent.CostAlert
		err := retryWhenUnchanged(condition, func(condition costfluent.RequestOption) error {
			var err error
			paused, err = r.setPaused(ctx, workspaceID, id, plan.IsPaused.ValueBool(), condition)
			return err
		}, func() (string, bool, error) {
			if alert == nil {
				return r.readUnchanged(ctx, workspaceID, id, state, &resp.Diagnostics)
			}
			// The update before it applied: the alert as that update left it is what to compare.
			updated := plan
			if diags := mapCostAlertToModel(ctx, r.client, alert, &updated); diags.HasError() {
				resp.Diagnostics.Append(diags...)
				return "", false, errCostAlertNotCompared
			}
			return r.readUnchanged(ctx, workspaceID, id, updated, &resp.Diagnostics)
		})
		if changedOutsideTerraform(err, &resp.Diagnostics, "Cost alert", false) {
			return
		}
		if err != nil {
			if alert != nil {
				// The update before it applied, and its version is Terraform's own: kept, so the next
				// write is not refused for it.
				resp.Diagnostics.Append(setETag(ctx, resp.Private, alert.ETag)...)
			}
			apidiag.AddError(&resp.Diagnostics, "Failed to change cost alert pause state", err)
			return
		}
		alert = paused
	}
	if alert == nil {
		// Only the scale of a decimal changed: nothing to send, so the alert is read back instead.
		if alert, err = r.client.GetCostAlert(ctx, workspaceID, id); err != nil {
			apidiag.AddError(&resp.Diagnostics, "Failed to read cost alert", err)
			return
		}
	}

	resp.Diagnostics.Append(mapCostAlertToModel(ctx, r.client, alert, &plan)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
	resp.Diagnostics.Append(setETag(ctx, resp.Private, alert.ETag)...)
}

// replacedList is the list an update sends for a changed list attribute: a removed list is sent
// empty, because the API reads an omitted list as "keep it", which would leave the old one.
func replacedList(ctx context.Context, planned types.List, diags *diag.Diagnostics) *[]string {
	ids := []string{}
	if !planned.IsNull() {
		diags.Append(planned.ElementsAs(ctx, &ids, false)...)
	}
	return &ids
}

// setPaused pauses or resumes the alert and reads it back, for its state and its new ETag.
func (r *CostAlertResource) setPaused(
	ctx context.Context, workspaceID, id string, paused bool, opts ...costfluent.RequestOption,
) (*costfluent.CostAlert, error) {
	var err error
	if paused {
		err = r.client.PauseCostAlert(ctx, workspaceID, id, opts...)
	} else {
		err = r.client.ResumeCostAlert(ctx, workspaceID, id, opts...)
	}
	if err != nil {
		return nil, err
	}
	return r.client.GetCostAlert(ctx, workspaceID, id)
}

// errCostAlertNotCompared is the reread's error when the alert read again cannot be put beside
// Terraform's state; the diagnostics added with it say why.
var errCostAlertNotCompared = errors.New("the cost alert read again could not be compared with Terraform's state")

// readUnchanged reads the alert again for retryWhenUnchanged: its version, and whether it reads as
// before does in everything but what Costfluent writes each time it evaluates the alert.
func (r *CostAlertResource) readUnchanged(
	ctx context.Context, workspaceID, id string, before CostAlertResourceModel, diags *diag.Diagnostics,
) (string, bool, error) {
	alert, err := r.client.GetCostAlert(ctx, workspaceID, id)
	if err != nil {
		return "", false, err
	}
	read := before
	if d := mapCostAlertToModel(ctx, r.client, alert, &read); d.HasError() {
		diags.Append(d...)
		return "", false, errCostAlertNotCompared
	}
	read.Status, read.LastEvaluatedAt, read.UpdatedAt = before.Status, before.LastEvaluatedAt, before.UpdatedAt
	return alert.ETag, sameAttributes(read, before), nil
}

func (r *CostAlertResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state CostAlertResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	workspaceID, id := state.WorkspaceID.ValueString(), state.ID.ValueString()
	err := retryWhenUnchanged(ifMatch(ctx, req.Private, &resp.Diagnostics), func(condition costfluent.RequestOption) error {
		return r.client.DeleteCostAlert(ctx, workspaceID, id, condition)
	}, func() (string, bool, error) {
		return r.readUnchanged(ctx, workspaceID, id, state, &resp.Diagnostics)
	})
	if costfluent.IsNotFound(err) || changedOutsideTerraform(err, &resp.Diagnostics, "Cost alert", true) {
		return
	}
	if err != nil {
		apidiag.AddError(&resp.Diagnostics, "Failed to delete cost alert", err)
	}
}

// ImportState takes "<workspace ID>:<ID>", or a bare ID in the provider's workspace.
func (r *CostAlertResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importOptionallyWorkspaceScoped(ctx, req, resp)
}

// mapCostAlertToModel writes the stored alert into the model. The API returns the filter as its JSON
// document, so a configured filter that means the stored one is kept as written.
func mapCostAlertToModel(
	ctx context.Context, client *costfluent.Client, a *costfluent.CostAlert, model *CostAlertResourceModel,
) diag.Diagnostics {
	var diags diag.Diagnostics
	filter, err := keepConfiguredFilter(ctx, client, model.Filter, a.Filter)
	if err != nil {
		apidiag.AddError(&diags, "Failed to compare the cost alert filter", err)
		return diags
	}

	model.ID = types.StringValue(a.ID)
	model.Name = types.StringValue(a.Name)
	model.ThresholdType = sameEnum(model.ThresholdType, a.ThresholdType)
	model.ThresholdValue = keepDecimal(model.ThresholdValue, a.ThresholdValue)
	if a.ComparisonPeriod != nil {
		model.ComparisonPeriod = sameEnum(model.ComparisonPeriod, *a.ComparisonPeriod)
	} else {
		model.ComparisonPeriod = types.StringNull()
	}
	model.MinimumAmount = keepFloor(model.MinimumAmount, a.MinimumAmount)
	model.Filter = filter
	model.SavedFilterID = types.StringPointerValue(a.SavedFilterID)
	model.EvaluationFrequencyMinutes = types.Int64Value(int64(a.EvaluationFrequencyMinutes))
	model.Status = types.StringValue(a.Status)
	model.IsPaused = types.BoolValue(strings.EqualFold(a.Status, "paused"))
	model.CreatedAt = types.StringValue(a.CreatedAt.Format(time.RFC3339))
	model.LastEvaluatedAt = optionalTime(a.LastEvaluatedAt)
	model.UpdatedAt = optionalTime(a.UpdatedAt)
	model.ArchivedAt = optionalTime(a.ArchivedAt)
	// An alert stored before severities reads warning.
	model.Severity = types.StringValue(costfluent.CostAlertSeverityWarning)
	if a.Severity != nil {
		model.Severity = types.StringValue(*a.Severity)
	}
	// The API stores effective as no amount, so a configured effective is kept as written.
	switch {
	case a.Amount != nil:
		model.Amount = types.StringValue(*a.Amount)
	case model.Amount.ValueString() != costfluent.AmountEffective:
		model.Amount = types.StringNull()
	}
	blocks, d := subscriptionBlocksList(ctx, model.Blocks, a.Blocks)
	diags.Append(d...)
	model.Blocks = blocks

	condition, d := conditionToModel(ctx, client, model.Condition, a.Condition)
	diags.Append(d...)
	model.Condition = condition
	grouping, d := groupingToModel(ctx, model.GroupBy, a.GroupBy)
	diags.Append(d...)
	model.GroupBy = grouping

	model.UnitCostMetricID = types.StringPointerValue(a.UnitCostMetricID)
	model.UnitCostLabelFilter = unitCostLabelList(ctx, model.UnitCostLabelFilter, a.UnitCostLabelFilter, &diags)
	// One unit is what an unset scale means; a configured 1 stays as written.
	if a.UnitCostScale > 1 || (!model.UnitCostScale.IsNull() && !model.UnitCostScale.IsUnknown()) {
		model.UnitCostScale = types.Int64Value(int64(max(a.UnitCostScale, 1)))
	} else {
		model.UnitCostScale = types.Int64Null()
	}

	// An omitted list and an empty one mean the same to the API; keep whichever was configured.
	if len(a.ProviderIDs) > 0 || !model.ProviderIDs.IsNull() {
		list, d := types.ListValueFrom(ctx, types.StringType, a.ProviderIDs)
		diags.Append(d...)
		model.ProviderIDs = list
	}
	if len(a.AppIDs) > 0 || !model.AppIDs.IsNull() {
		list, d := types.ListValueFrom(ctx, types.StringType, a.AppIDs)
		diags.Append(d...)
		model.AppIDs = list
	}
	return diags
}

// keepFloor is the minimum amount to store for the one the API returned. The API stores a floor of
// zero as none, so a configured zero stays zero while the alert has no floor.
func keepFloor(prior types.String, api costfluent.Decimal) types.String {
	if !api.IsSet() && !prior.IsNull() && !prior.IsUnknown() &&
		costfluent.Decimal(prior.ValueString()).Equal(costfluent.Decimal("0")) {
		return prior
	}
	return keepDecimal(prior, api)
}

func optionalTime(t *time.Time) types.String {
	if t == nil {
		return types.StringNull()
	}
	return types.StringValue(t.Format(time.RFC3339))
}

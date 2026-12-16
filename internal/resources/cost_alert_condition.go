package resources

import (
	"context"
	"strings"

	"github.com/costfluent/terraform-provider-costfluent/internal/costfluent"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
)

// costAlertConditionModel is a condition alert's condition as the configuration writes it.
type costAlertConditionModel struct {
	RollingDays   types.Int64  `tfsdk:"rolling_days"`
	ToDate        types.String `tfsdk:"to_date"`
	Weekdays      types.List   `tfsdk:"weekdays"`
	Compare       types.String `tfsdk:"compare"`
	ShiftDays     types.Int64  `tfsdk:"shift_days"`
	CompareFilter types.String `tfsdk:"compare_filter"`
	Direction     types.String `tfsdk:"direction"`
	By            types.String `tfsdk:"by"`
	Measure       types.String `tfsdk:"measure"`
}

var costAlertConditionAttrTypes = map[string]attr.Type{
	"rolling_days":   types.Int64Type,
	"to_date":        types.StringType,
	"weekdays":       types.ListType{ElemType: types.StringType},
	"compare":        types.StringType,
	"shift_days":     types.Int64Type,
	"compare_filter": types.StringType,
	"direction":      types.StringType,
	"by":             types.StringType,
	"measure":        types.StringType,
}

const (
	costAlertMaxRollingDays = 90
	costAlertMaxShiftDays   = 365
)

// costAlertToDates are the periods a to-date window runs from the start of, as the API spells them.
var costAlertToDates = []string{"week", "month", "quarter"}

// costAlertWeekdays are the days a weekday mask counts, as the API spells them.
var costAlertWeekdays = []string{"monday", "tuesday", "wednesday", "thursday", "friday", "saturday", "sunday"}

func costAlertConditionSchema() schema.SingleNestedAttribute {
	return schema.SingleNestedAttribute{
		Optional: true,
		Description: "A condition alert's condition, required with threshold_type condition and refused on any other: " +
			"a window (rolling_days or to_date), what it is held against (compare), the way it fires (direction), " +
			"whether threshold_value is an amount or a percent (by), and what it measures (measure).",
		Attributes: map[string]schema.Attribute{
			"rolling_days": schema.Int64Attribute{
				Optional:    true,
				Description: "A rolling window of this many settled days, 1 to 90. Set this or to_date.",
				Validators:  []validator.Int64{int64validator.Between(1, costAlertMaxRollingDays)},
			},
			"to_date": schema.StringAttribute{
				Optional:    true,
				Description: "A window from the start of the week, month or quarter. Set this or rolling_days.",
				Validators:  []validator.String{stringvalidator.OneOfCaseInsensitive(costAlertToDates...)},
			},
			"weekdays": schema.ListAttribute{
				Optional:    true,
				ElementType: types.StringType,
				Description: "The days the window sums, such as saturday and sunday; omit for every day. Only a rolling " +
					"window of at least 7 days that measures cost takes one.",
				Validators: []validator.List{
					listvalidator.ValueStringsAre(stringvalidator.OneOfCaseInsensitive(costAlertWeekdays...)),
				},
			},
			"compare": schema.StringAttribute{
				Required: true,
				Description: "none for a level, shiftDays to compare a rolling window with the same span shift_days " +
					"earlier, previousPeriod to compare a to-date window with the previous period, or filter to compare " +
					"with compare_filter over the same window.",
				Validators: []validator.String{stringvalidator.OneOf(
					costfluent.CostAlertConditionCompareNone,
					costfluent.CostAlertConditionCompareShiftDays,
					costfluent.CostAlertConditionComparePreviousPeriod,
					costfluent.CostAlertConditionCompareFilter,
				)},
			},
			"shift_days": schema.Int64Attribute{
				Optional:    true,
				Description: "How many days back the comparison window is shifted, 1 to 365; only with compare shiftDays.",
				Validators:  []validator.Int64{int64validator.Between(1, costAlertMaxShiftDays)},
			},
			"compare_filter": schema.StringAttribute{
				Optional: true,
				Description: "The second filter, as CQL text or its JSON document, which must differ from the alert's own " +
					"filter; only with compare filter. The configured text is kept while it means the filter the API stores.",
				Validators: []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"direction": schema.StringAttribute{
				Required:    true,
				Description: "rise, drop or either; a level takes rise (at or above threshold_value) or drop (below it).",
				Validators: []validator.String{stringvalidator.OneOf(
					costfluent.CostAlertDirectionRise, costfluent.CostAlertDirectionDrop, costfluent.CostAlertDirectionEither,
				)},
			},
			"by": schema.StringAttribute{
				Required:    true,
				Description: "amount or percent: how threshold_value holds the change; a level is held as an amount.",
				Validators: []validator.String{stringvalidator.OneOf(
					costfluent.CostAlertChangeByAmount, costfluent.CostAlertChangeByPercent,
				)},
			},
			"measure": schema.StringAttribute{
				Required: true,
				Description: "cost, or commitmentCoverage, the covered share of eligible on-demand cost in percent, " +
					"which is a level.",
				Validators: []validator.String{stringvalidator.OneOf(
					costfluent.CostAlertMeasureCost, costfluent.CostAlertMeasureCommitmentCoverage,
				)},
			},
		},
	}
}

func costAlertGroupBySchema() schema.SingleNestedAttribute {
	return schema.SingleNestedAttribute{
		Optional: true,
		Description: "The grouping a condition on cost, without weekdays or compare filter, is evaluated per group of: " +
			"each group is held against threshold_value alone and fires once per crossing. An anomaly alert needs one, " +
			"and scores each of its values against its own usual daily cost. Removing it clears it in place.",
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
				Description: "The tag key for Tag, the `id` of a `costfluent_virtual_tag` for VirtualTag, or the `id` of a " +
					"`costfluent_allocation_lookup` and one of its column names, joined by a dot, for LookupColumn; no " +
					"other dimension takes one.",
			},
		},
	}
}

// conditionFromPlan is the condition the configuration writes, nil when it writes none.
func conditionFromPlan(ctx context.Context, obj types.Object, diags *diag.Diagnostics) *costfluent.CostAlertCondition {
	if obj.IsNull() || obj.IsUnknown() {
		return nil
	}
	var m costAlertConditionModel
	diags.Append(obj.As(ctx, &m, basetypes.ObjectAsOptions{})...)
	c := &costfluent.CostAlertCondition{
		ToDate:        knownString(m.ToDate),
		Compare:       m.Compare.ValueString(),
		CompareFilter: knownString(m.CompareFilter),
		Direction:     m.Direction.ValueString(),
		By:            m.By.ValueString(),
		Measure:       m.Measure.ValueString(),
	}
	if !m.RollingDays.IsNull() && !m.RollingDays.IsUnknown() {
		days := int(m.RollingDays.ValueInt64())
		c.RollingDays = &days
	}
	if !m.ShiftDays.IsNull() && !m.ShiftDays.IsUnknown() {
		days := int(m.ShiftDays.ValueInt64())
		c.ShiftDays = &days
	}
	if !m.Weekdays.IsNull() && !m.Weekdays.IsUnknown() {
		diags.Append(m.Weekdays.ElementsAs(ctx, &c.Weekdays, false)...)
	}
	return c
}

// groupingFromPlan is the grouping the configuration writes, nil when it writes none.
func groupingFromPlan(ctx context.Context, obj types.Object, diags *diag.Diagnostics) *costfluent.Grouping {
	if obj.IsNull() || obj.IsUnknown() {
		return nil
	}
	var m CostReportGroupingModel
	diags.Append(obj.As(ctx, &m, basetypes.ObjectAsOptions{})...)
	return &costfluent.Grouping{Dimension: m.Dimension.ValueString(), Key: knownString(m.Key)}
}

// conditionToModel is the stored condition as state holds it: each enum in the configured spelling,
// a second filter kept as configured while it means the stored one, and no weekdays as the
// configuration wrote them, omitted or empty.
func conditionToModel(
	ctx context.Context, client *costfluent.Client, prior types.Object, c *costfluent.CostAlertCondition,
) (types.Object, diag.Diagnostics) {
	var diags diag.Diagnostics
	if c == nil {
		return types.ObjectNull(costAlertConditionAttrTypes), diags
	}
	var was costAlertConditionModel
	if !prior.IsNull() && !prior.IsUnknown() {
		diags.Append(prior.As(ctx, &was, basetypes.ObjectAsOptions{})...)
	} else {
		was = costAlertConditionModel{
			ToDate: types.StringNull(), Weekdays: types.ListNull(types.StringType), Compare: types.StringNull(),
			CompareFilter: types.StringNull(), Direction: types.StringNull(), By: types.StringNull(), Measure: types.StringNull(),
		}
	}

	compareFilter, err := keepConfiguredFilter(ctx, client, was.CompareFilter, c.CompareFilter)
	if err != nil {
		diags.AddError("Failed to compare the cost alert's second filter", err.Error())
		return types.ObjectNull(costAlertConditionAttrTypes), diags
	}

	m := costAlertConditionModel{
		RollingDays:   optionalInt(c.RollingDays),
		ToDate:        types.StringNull(),
		Weekdays:      was.Weekdays,
		Compare:       sameEnum(was.Compare, c.Compare),
		ShiftDays:     optionalInt(c.ShiftDays),
		CompareFilter: compareFilter,
		Direction:     sameEnum(was.Direction, c.Direction),
		By:            sameEnum(was.By, c.By),
		Measure:       sameEnum(was.Measure, c.Measure),
	}
	if c.ToDate != nil {
		m.ToDate = sameEnum(was.ToDate, *c.ToDate)
	}
	if len(c.Weekdays) > 0 || !sameDays(ctx, was.Weekdays, nil) {
		days, d := types.ListValueFrom(ctx, types.StringType, keepDaySpelling(ctx, was.Weekdays, c.Weekdays))
		diags.Append(d...)
		m.Weekdays = days
	}

	obj, d := types.ObjectValueFrom(ctx, costAlertConditionAttrTypes, m)
	diags.Append(d...)
	return obj, diags
}

// sameDays reports whether the configured weekdays name the days given, ignoring case; an omitted
// list names none.
func sameDays(ctx context.Context, configured types.List, days []string) bool {
	var written []string
	if !configured.IsNull() && !configured.IsUnknown() {
		configured.ElementsAs(ctx, &written, false)
	}
	if len(written) != len(days) {
		return false
	}
	for i := range written {
		if !strings.EqualFold(written[i], days[i]) {
			return false
		}
	}
	return true
}

// keepDaySpelling is the stored weekdays in the configured spelling where the configuration names
// the same days in the same order.
func keepDaySpelling(ctx context.Context, configured types.List, stored []string) []string {
	if !sameDays(ctx, configured, stored) {
		return stored
	}
	var written []string
	configured.ElementsAs(ctx, &written, false)
	return written
}

// groupingToModel is the stored grouping as state holds it, the dimension in the configured spelling.
func groupingToModel(ctx context.Context, prior types.Object, g *costfluent.Grouping) (types.Object, diag.Diagnostics) {
	if g == nil {
		return types.ObjectNull(costReportGroupingAttrTypes), nil
	}
	var diags diag.Diagnostics
	was := CostReportGroupingModel{Dimension: types.StringNull(), Key: types.StringNull()}
	if !prior.IsNull() && !prior.IsUnknown() {
		diags.Append(prior.As(ctx, &was, basetypes.ObjectAsOptions{})...)
	}
	m := CostReportGroupingModel{Dimension: sameEnum(was.Dimension, g.Dimension), Key: types.StringNull()}
	if g.Key != nil {
		m.Key = types.StringValue(*g.Key)
	}
	obj, d := types.ObjectValueFrom(ctx, costReportGroupingAttrTypes, m)
	diags.Append(d...)
	return obj, diags
}

func optionalInt(v *int) types.Int64 {
	if v == nil {
		return types.Int64Null()
	}
	return types.Int64Value(int64(*v))
}

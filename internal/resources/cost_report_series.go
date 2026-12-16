package resources

import (
	"context"
	"fmt"

	"github.com/costfluent/terraform-provider-costfluent/internal/costfluent"
	"github.com/costfluent/terraform-provider-costfluent/internal/validators"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
)

// The API's limits on a report's series.
const (
	costReportMaxSeries      = 5
	costReportMaxSeriesShift = 12
)

// CostReportSeriesModel is one of a report's series, B to F.
type CostReportSeriesModel struct {
	Letter            types.String `tfsdk:"letter"`
	Kind              types.String `tfsdk:"kind"`
	Filter            types.String `tfsdk:"filter"`
	Measure           types.String `tfsdk:"measure"`
	Amount            types.String `tfsdk:"amount"`
	Shift             types.Int64  `tfsdk:"shift"`
	MetricID          types.String `tfsdk:"metric_id"`
	MetricLabelFilter types.List   `tfsdk:"metric_label_filter"`
	BudgetID          types.String `tfsdk:"budget_id"`
}

var costReportSeriesAttrTypes = map[string]attr.Type{
	"letter":              types.StringType,
	"kind":                types.StringType,
	"filter":              types.StringType,
	"measure":             types.StringType,
	"amount":              types.StringType,
	"shift":               types.Int64Type,
	"metric_id":           types.StringType,
	"metric_label_filter": types.ListType{ElemType: types.ObjectType{AttrTypes: costReportUnitCostLabelAttrTypes}},
	"budget_id":           types.StringType,
}

var costReportSeriesType = types.ObjectType{AttrTypes: costReportSeriesAttrTypes}

func costReportSeriesSchema() schema.ListNestedAttribute {
	labelFilter := unitCostLabelFilterSchema("series", nil)
	labelFilter.Description = "Which of a `metric` series' values it counts: a value counts when its label in every " +
		"listed column is one of that column's values. Unset counts every value."
	return schema.ListNestedAttribute{
		Optional: true,
		Description: fmt.Sprintf("The series, at most %d, the report reads beside its own cost, which is `A`, for "+
			"`formula` to name. Unset, the report has none.", costReportMaxSeries),
		Validators: []validator.List{listvalidator.SizeBetween(1, costReportMaxSeries)},
		NestedObject: schema.NestedAttributeObject{
			Attributes: map[string]schema.Attribute{
				"letter": schema.StringAttribute{
					Required:    true,
					Description: "The series' letter, `B` to `F`, each once.",
					Validators:  []validator.String{stringvalidator.OneOf("B", "C", "D", "E", "F")},
				},
				"kind": schema.StringAttribute{
					Required: true,
					Description: "`cost`, the report's window read through a filter, measure and amount of its own, " +
						"optionally `shift` bins back; `metric`, a `costfluent_business_metric` of the report's " +
						"workspace rolled up per bin as the metric says; or `budget`, a `costfluent_budget` of the " +
						"report's workspace spread over the bins, not in an `hour` or `cumulative` report.",
					Validators: []validator.String{
						stringvalidator.OneOf(costfluent.SeriesKindCost, costfluent.SeriesKindMetric, costfluent.SeriesKindBudget),
					},
				},
				"filter": schema.StringAttribute{
					Optional: true,
					Description: "A `cost` series' filter, as the report's `filter` takes one: a JSON document or a " +
						"query. Unset reads every cost of the workspace, whatever the report's own filter.",
				},
				"measure": schema.StringAttribute{
					Optional:    true,
					Description: "What a `cost` series sums: `cost`, `usage` or `count`. Unset sums `cost`.",
					Validators: []validator.String{
						stringvalidator.OneOf(costfluent.MeasureCost, costfluent.MeasureUsage, costfluent.MeasureCount),
					},
				},
				"amount": schema.StringAttribute{
					Optional:    true,
					Description: "Which cost a `cost` series sums, as the report's `amount` takes it. Unset takes the report's.",
					Validators:  []validator.String{stringvalidator.OneOf(costfluent.Amounts()...)},
				},
				"shift": schema.Int64Attribute{
					Optional: true,
					Description: fmt.Sprintf("How many of the report's bins back a `cost` series reads, 0 to %d, so "+
						"`(A - B) / B` with `B` one bin back is the change from the bin before. Unset reads none back, "+
						"and a `cumulative` report takes none.", costReportMaxSeriesShift),
					Validators: []validator.Int64{int64validator.Between(0, costReportMaxSeriesShift)},
				},
				"metric_id": schema.StringAttribute{
					Optional:    true,
					Description: "A `metric` series' business metric, of the report's workspace.",
					Validators:  []validator.String{validators.TokenPrefix("bmt_")},
				},
				"metric_label_filter": labelFilter,
				"budget_id": schema.StringAttribute{
					Optional: true,
					Description: "A `budget` series' budget, of the report's workspace. On a report grouped by the " +
						"dimension the budget's lines split it by, each group reads its line.",
					Validators: []validator.String{validators.TokenPrefix("bud_")},
				},
			},
		},
	}
}

// validateCostReportSeries refuses at plan what the API refuses at apply and no attribute validator
// sees: a letter named twice, a metric series without its metric or a budget series without its
// budget, and a field of another kind.
func validateCostReportSeries(ctx context.Context, list types.List, at path.Path, diags *diag.Diagnostics) {
	if list.IsNull() || list.IsUnknown() {
		return
	}
	var elements []types.Object
	diags.Append(list.ElementsAs(ctx, &elements, false)...)
	seen := map[string]int{}
	for i, object := range elements {
		if object.IsUnknown() {
			continue
		}
		var series CostReportSeriesModel
		diags.Append(object.As(ctx, &series, basetypes.ObjectAsOptions{UnhandledUnknownAsEmpty: true})...)
		item := at.AtListIndex(i)
		if letter := series.Letter; !letter.IsNull() && !letter.IsUnknown() {
			if first, repeated := seen[letter.ValueString()]; repeated {
				diags.AddAttributeError(item.AtName("letter"), "Invalid cost report series",
					fmt.Sprintf("%s repeats the letter of %s: each series has a letter of its own.", item, at.AtListIndex(first)))
			} else {
				seen[letter.ValueString()] = i
			}
		}
		validateUnitCostLabelFilter(ctx, series.MetricLabelFilter, item.AtName("metric_label_filter"), diags)
		if series.Kind.IsUnknown() || series.Kind.IsNull() {
			continue
		}
		kind := series.Kind.ValueString()
		if kind == costfluent.SeriesKindMetric && series.MetricID.IsNull() {
			diags.AddAttributeError(item.AtName("metric_id"), "Invalid cost report series",
				fmt.Sprintf("%s: a metric series names its business metric.", item))
		}
		if kind == costfluent.SeriesKindBudget && series.BudgetID.IsNull() {
			diags.AddAttributeError(item.AtName("budget_id"), "Invalid cost report series",
				fmt.Sprintf("%s: a budget series names its budget.", item))
		}
		costFields := map[string]attr.Value{"filter": series.Filter, "measure": series.Measure, "amount": series.Amount, "shift": series.Shift}
		metricFields := map[string]attr.Value{"metric_id": series.MetricID, "metric_label_filter": series.MetricLabelFilter}
		wrong := map[string]attr.Value{"budget_id": series.BudgetID}
		for _, fields := range []map[string]attr.Value{costFields, metricFields} {
			for name, value := range fields {
				wrong[name] = value
			}
		}
		switch kind {
		case costfluent.SeriesKindCost:
			for name := range costFields {
				delete(wrong, name)
			}
		case costfluent.SeriesKindMetric:
			for name := range metricFields {
				delete(wrong, name)
			}
		case costfluent.SeriesKindBudget:
			delete(wrong, "budget_id")
		}
		for name, value := range wrong {
			if !value.IsNull() {
				diags.AddAttributeError(item.AtName(name), "Invalid cost report series",
					fmt.Sprintf("%s: a %s series has no %s.", item, series.Kind.ValueString(), name))
			}
		}
	}
}

// costReportSeriesInput is the configured series as the API takes them; unset or unknown sends
// nothing, which keeps the report's own (removeUnconfiguredSeries).
func costReportSeriesInput(ctx context.Context, list types.List, diags *diag.Diagnostics) *[]costfluent.CostReportSeriesInput {
	if list.IsNull() || list.IsUnknown() {
		return nil
	}
	inputs := []costfluent.CostReportSeriesInput{}
	var models []CostReportSeriesModel
	diags.Append(list.ElementsAs(ctx, &models, false)...)
	for _, series := range models {
		inputs = append(inputs, costfluent.CostReportSeriesInput{
			Letter:            series.Letter.ValueString(),
			Kind:              series.Kind.ValueString(),
			Filter:            knownString(series.Filter),
			Measure:           series.Measure.ValueString(),
			Amount:            series.Amount.ValueString(),
			Shift:             knownInt(series.Shift),
			MetricID:          knownString(series.MetricID),
			MetricLabelFilter: unitCostLabelFilter(ctx, series.MetricLabelFilter, diags),
			BudgetID:          knownString(series.BudgetID),
		})
	}
	return &inputs
}

// removeUnconfiguredSeries sends an empty list and an empty formula for the series and formula the
// state holds and the plan no longer configures, which remove them from the report; an update that
// names neither would keep them.
func removeUnconfiguredSeries(ctx context.Context, plan, state types.Object, input *costfluent.CostReportSettingsInput, diags *diag.Diagnostics) {
	if input == nil || plan.IsNull() || plan.IsUnknown() || state.IsNull() || state.IsUnknown() {
		return
	}
	var planned, held CostReportSettingsModel
	diags.Append(plan.As(ctx, &planned, basetypes.ObjectAsOptions{})...)
	diags.Append(state.As(ctx, &held, basetypes.ObjectAsOptions{})...)
	if planned.Series.IsNull() && !held.Series.IsNull() {
		input.Series = &[]costfluent.CostReportSeriesInput{}
	}
	if planned.Formula.IsNull() && !held.Formula.IsNull() {
		none := ""
		input.Formula = &none
	}
}

// costReportSeriesList is the report's series as `series`: null when it has none, as an unset
// attribute reads. A field the configuration leaves unset stays unset where the API reads it as its
// default: a cost measure, no shift, no label filter, the report's amount.
func costReportSeriesList(
	ctx context.Context, client *costfluent.Client, configured types.List, stored []costfluent.CostReportSeries, diags *diag.Diagnostics,
) types.List {
	if len(stored) == 0 {
		return types.ListNull(costReportSeriesType)
	}

	var prior []CostReportSeriesModel
	if !configured.IsNull() && !configured.IsUnknown() {
		diags.Append(configured.ElementsAs(ctx, &prior, false)...)
	}

	models := make([]CostReportSeriesModel, len(stored))
	for i, series := range stored {
		was := CostReportSeriesModel{
			Filter: types.StringNull(), Measure: types.StringNull(), Amount: types.StringNull(), Shift: types.Int64Null(),
			MetricLabelFilter: types.ListNull(types.ObjectType{AttrTypes: costReportUnitCostLabelAttrTypes}),
		}
		if i < len(prior) && prior[i].Letter.ValueString() == series.Letter {
			was = prior[i]
		}

		filter, err := keepConfiguredFilter(ctx, client, was.Filter, series.Filter)
		if err != nil {
			diags.AddError("Failed to compare a cost report series filter", err.Error())
		}
		model := CostReportSeriesModel{
			Letter:            types.StringValue(series.Letter),
			Kind:              types.StringValue(series.Kind),
			Filter:            filter,
			Measure:           types.StringValue(series.Measure),
			Amount:            optionalString(nonEmpty(series.Amount)),
			Shift:             types.Int64Value(int64(series.Shift)),
			MetricID:          types.StringPointerValue(series.MetricID),
			MetricLabelFilter: unitCostLabelList(ctx, was.MetricLabelFilter, series.MetricLabelFilter, diags),
			BudgetID:          types.StringPointerValue(series.BudgetID),
		}
		if was.Measure.IsNull() && (series.Measure == "" || series.Measure == costfluent.MeasureCost) {
			model.Measure = types.StringNull()
		}
		if was.Shift.IsNull() && series.Shift == 0 {
			model.Shift = types.Int64Null()
		}
		models[i] = model
	}

	list, listDiags := types.ListValueFrom(ctx, costReportSeriesType, models)
	diags.Append(listDiags...)
	return list
}

func nonEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

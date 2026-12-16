package resources

import (
	"context"
	"fmt"
	"math/big"
	"regexp"
	"strings"

	"github.com/costfluent/terraform-provider-costfluent/internal/costfluent"
	"github.com/costfluent/terraform-provider-costfluent/internal/validators"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// The API's limits on a delivery's blocks, which ValidateConfig holds a plan to.
const (
	subscriptionMaxBlocks        = 10
	subscriptionMaxChangesBlocks = 3
	subscriptionMinBlockLimit    = 5
	subscriptionMaxBlockLimit    = 50
	subscriptionMaxTextLength    = 1000
	subscriptionMaxTextLines     = 20
	subscriptionMaxChangeLevels  = 3
	subscriptionTopGroupsLimit   = 5
	subscriptionChangesLimit     = 10
	subscriptionDefaultDirection = "both"
	subscriptionDefaultLayout    = "tree"
)

var (
	subscriptionWeekdays     = []string{"monday", "tuesday", "wednesday", "thursday", "friday", "saturday", "sunday"}
	subscriptionWeeksOfMonth = []string{"first", "second", "third", "fourth", "last"}
	subscriptionBlockKinds   = []string{
		costfluent.SubscriptionBlockSummary, costfluent.SubscriptionBlockTopGroups, costfluent.SubscriptionBlockChanges,
		costfluent.SubscriptionBlockAlerts, costfluent.SubscriptionBlockText, costfluent.SubscriptionBlockDivider,
		costfluent.SubscriptionBlockSavings,
	}
	subscriptionDirections     = []string{"both", "increases", "decreases"}
	subscriptionLayouts        = []string{"tree", "table"}
	subscriptionBlockAttrTypes = map[string]attr.Type{
		"kind":            types.StringType,
		"limit":           types.Int64Type,
		"group_by":        types.ListType{ElemType: types.ObjectType{AttrTypes: costReportGroupingAttrTypes}},
		"min_amount":      types.StringType,
		"min_percent":     types.StringType,
		"direction":       types.StringType,
		"layout":          types.StringType,
		"text":            types.StringType,
		"savings_view_id": types.StringType,
	}
)

type CostReportSubscriptionBlockModel struct {
	Kind       types.String `tfsdk:"kind"`
	Limit      types.Int64  `tfsdk:"limit"`
	GroupBy    types.List   `tfsdk:"group_by"`
	MinAmount  types.String `tfsdk:"min_amount"`
	MinPercent types.String `tfsdk:"min_percent"`
	Direction  types.String `tfsdk:"direction"`
	Layout     types.String `tfsdk:"layout"`
	Text       types.String `tfsdk:"text"`
	// SavingsViewID is a savings block's saved savings view.
	SavingsViewID types.String `tfsdk:"savings_view_id"`
}

func subscriptionDaysSchema() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"day_of_week": schema.StringAttribute{
			Optional: true,
			Description: "The weekday a weekly schedule sends on (Monday when omitted), or with week_of_month a " +
				"monthly one: one of " + strings.Join(subscriptionWeekdays, ", ") + ".",
			Validators: []validator.String{stringvalidator.OneOf(subscriptionWeekdays...)},
		},
		"day_of_month": schema.Int64Attribute{
			Optional:    true,
			Description: "The day, 1 to 28, a monthly schedule sends on; the 1st when neither it nor week_of_month is set.",
			Validators:  []validator.Int64{int64validator.Between(1, 28)},
		},
		"week_of_month": schema.StringAttribute{
			Optional: true,
			Description: "The week a monthly schedule sends on day_of_week: one of " +
				strings.Join(subscriptionWeeksOfMonth, ", ") + ". Takes day_of_week and no day_of_month.",
			Validators: []validator.String{stringvalidator.OneOf(subscriptionWeeksOfMonth...)},
		},
	}
}

func subscriptionBlocksSchema() schema.ListNestedAttribute {
	return schema.ListNestedAttribute{
		Optional: true,
		Description: fmt.Sprintf("The delivery's sections in order, at most %d with at most %d of kind changes. "+
			"Omitted, the delivery has its fixed body.", subscriptionMaxBlocks, subscriptionMaxChangesBlocks),
		Validators: []validator.List{listvalidator.SizeBetween(1, subscriptionMaxBlocks)},
		NestedObject: schema.NestedAttributeObject{
			Attributes: map[string]schema.Attribute{
				"kind": schema.StringAttribute{
					Required:    true,
					Description: "One of " + strings.Join(subscriptionBlockKinds, ", ") + ". Each kind takes only its own options.",
					Validators:  []validator.String{stringvalidator.OneOf(subscriptionBlockKinds...)},
				},
				"limit": schema.Int64Attribute{
					Optional: true,
					Description: fmt.Sprintf("Rows a topGroups (default %d) or changes (default %d) block lists, %d to %d.",
						subscriptionTopGroupsLimit, subscriptionChangesLimit, subscriptionMinBlockLimit, subscriptionMaxBlockLimit),
					Validators: []validator.Int64{int64validator.Between(subscriptionMinBlockLimit, subscriptionMaxBlockLimit)},
				},
				"group_by": schema.ListNestedAttribute{
					Optional: true,
					Description: fmt.Sprintf("A changes block's levels, 1 to %d slots shaped as a cost report's group_by.",
						subscriptionMaxChangeLevels),
					Validators: []validator.List{listvalidator.SizeBetween(1, subscriptionMaxChangeLevels)},
					NestedObject: schema.NestedAttributeObject{
						Attributes: map[string]schema.Attribute{
							"dimension": schema.StringAttribute{
								Required:    true,
								Description: "One of " + strings.Join(costfluent.CostGroupDimensions(), ", ") + ".",
								Validators:  []validator.String{stringvalidator.OneOfCaseInsensitive(costfluent.CostGroupDimensions()...)},
							},
							"key": schema.StringAttribute{
								Optional: true,
								Description: "The tag key for Tag, the `id` of a `costfluent_virtual_tag` for VirtualTag, the `id` of a " +
									"`costfluent_allocation_lookup` and one of its column names, joined by a dot, for LookupColumn.",
							},
						},
					},
				},
				"min_amount": schema.StringAttribute{
					Optional:    true,
					Description: "A changes block's smallest movement kept, in the report's presented currency, as a decimal string; 0 when omitted.",
					Validators:  []validator.String{nonNegativeDecimal()},
				},
				"min_percent": schema.StringAttribute{
					Optional:    true,
					Description: "A changes block's smallest movement kept, in percent, as a decimal string; 0 when omitted.",
					Validators:  []validator.String{nonNegativeDecimal()},
				},
				"direction": schema.StringAttribute{
					Optional:    true,
					Description: "Which movements a changes block keeps: one of " + strings.Join(subscriptionDirections, ", ") + "; both when omitted.",
					Validators:  []validator.String{stringvalidator.OneOf(subscriptionDirections...)},
				},
				"layout": schema.StringAttribute{
					Optional:    true,
					Description: "A changes block's nested tree (default) or the table of its deepest rows.",
					Validators:  []validator.String{stringvalidator.OneOf(subscriptionLayouts...)},
				},
				"text": schema.StringAttribute{
					Optional: true,
					Description: fmt.Sprintf("A text block's plain text, at most %d characters and %d lines, with the "+
						"placeholders {report}, {subscription}, {period}, {total}, {change} and {dataThrough}.",
						subscriptionMaxTextLength, subscriptionMaxTextLines),
				},
				"savings_view_id": schema.StringAttribute{
					Optional: true,
					Description: "A savings block's saved savings view of the subscription's workspace, whose open findings " +
						"the delivery lists. Storing one needs a token with `viewSavingsItems` on the workspace.",
					Validators: []validator.String{validators.TokenPrefix("svw_")},
				},
			},
		},
	}
}

// validateSubscriptionDays refuses at plan the days the API refuses for the schedule type.
func validateSubscriptionDays(model CostReportSubscriptionResourceModel, diags *diag.Diagnostics) {
	if model.ScheduleType.IsUnknown() || model.DayOfWeek.IsUnknown() || model.DayOfMonth.IsUnknown() || model.WeekOfMonth.IsUnknown() {
		return
	}
	weekday, day, week := !model.DayOfWeek.IsNull(), !model.DayOfMonth.IsNull(), !model.WeekOfMonth.IsNull()
	refuse := func(attribute, problem string) {
		diags.AddAttributeError(path.Root(attribute), "Invalid schedule day", problem)
	}
	switch model.ScheduleType.ValueString() {
	case "weekly":
		if day {
			refuse("day_of_month", "A weekly schedule takes day_of_week, not day_of_month.")
		}
		if week {
			refuse("week_of_month", "Only a monthly schedule takes week_of_month.")
		}
	case "monthly":
		switch {
		case week && day:
			refuse("day_of_month", "A monthly schedule takes day_of_month or week_of_month, not both.")
		case week && !weekday:
			refuse("day_of_week", "week_of_month needs the day_of_week it sends on.")
		case !week && weekday:
			refuse("week_of_month", "A monthly schedule takes day_of_week only with week_of_month.")
		}
	default:
		for attribute, set := range map[string]bool{"day_of_week": weekday, "day_of_month": day, "week_of_month": week} {
			if set {
				refuse(attribute, fmt.Sprintf("A %s schedule takes no day.", model.ScheduleType.ValueString()))
			}
		}
	}
}

// validateSubscriptionBlocks refuses at plan the blocks the API refuses: an option of another kind,
// a changes block without levels, a text block without text, a savings block without its view, and
// more than three changes blocks.
func validateSubscriptionBlocks(ctx context.Context, list types.List, diags *diag.Diagnostics) {
	if list.IsNull() || list.IsUnknown() {
		return
	}
	var blocks []CostReportSubscriptionBlockModel
	diags.Append(list.ElementsAs(ctx, &blocks, true)...)
	changes := 0
	for i, block := range blocks {
		if block.Kind.IsUnknown() {
			continue
		}
		at := path.Root("blocks").AtListIndex(i)
		kind := block.Kind.ValueString()
		limited := kind == "topGroups" || kind == "changes"
		for attribute, foreign := range map[string]bool{
			"limit":           !limited && !block.Limit.IsNull(),
			"group_by":        kind != "changes" && !block.GroupBy.IsNull(),
			"min_amount":      kind != "changes" && !block.MinAmount.IsNull(),
			"min_percent":     kind != "changes" && !block.MinPercent.IsNull(),
			"direction":       kind != "changes" && !block.Direction.IsNull(),
			"layout":          kind != "changes" && !block.Layout.IsNull(),
			"text":            kind != "text" && !block.Text.IsNull(),
			"savings_view_id": kind != costfluent.SubscriptionBlockSavings && !block.SavingsViewID.IsNull(),
		} {
			if foreign {
				diags.AddAttributeError(at.AtName(attribute), "Invalid block", fmt.Sprintf("A %s block takes no %s.", kind, attribute))
			}
		}
		switch kind {
		case "changes":
			changes++
			if block.GroupBy.IsNull() {
				diags.AddAttributeError(at.AtName("group_by"), "Invalid block", "A changes block groups by at least one dimension.")
			}
		case "text":
			if !block.Text.IsUnknown() {
				validateSubscriptionText(block.Text, at.AtName("text"), diags)
			}
		case costfluent.SubscriptionBlockSavings:
			if block.SavingsViewID.IsNull() {
				diags.AddAttributeError(at.AtName("savings_view_id"), "Invalid block", "A savings block names its saved savings view.")
			}
		}
	}
	if changes > subscriptionMaxChangesBlocks {
		diags.AddAttributeError(path.Root("blocks"), "Invalid blocks",
			fmt.Sprintf("A delivery has at most %d changes blocks.", subscriptionMaxChangesBlocks))
	}
}

// sentWithSavingsBlock is whether a create or update sends a savings block, whose saved view the API
// reads only for a token that may view savings findings: on a create when the plan has one, and on
// an update when the blocks change, which is when it sends them, and still have one. Blocks or a kind
// not known until apply count as one.
func sentWithSavingsBlock(ctx context.Context, req resource.ModifyPlanRequest, creating bool) (bool, diag.Diagnostics) {
	var diags diag.Diagnostics
	var planned, stored types.List
	diags.Append(req.Plan.GetAttribute(ctx, path.Root("blocks"), &planned)...)
	if diags.HasError() || planned.IsNull() {
		return false, diags
	}
	if planned.IsUnknown() {
		return true, diags
	}
	if !creating {
		diags.Append(req.State.GetAttribute(ctx, path.Root("blocks"), &stored)...)
		if diags.HasError() || planned.Equal(stored) {
			return false, diags
		}
	}
	var blocks []CostReportSubscriptionBlockModel
	diags.Append(planned.ElementsAs(ctx, &blocks, true)...)
	for _, block := range blocks {
		if block.Kind.IsUnknown() || block.Kind.ValueString() == costfluent.SubscriptionBlockSavings {
			return true, diags
		}
	}
	return false, diags
}

func validateSubscriptionText(text types.String, at path.Path, diags *diag.Diagnostics) {
	value := strings.ReplaceAll(strings.ReplaceAll(text.ValueString(), "\r\n", "\n"), "\r", "\n")
	switch {
	case text.IsNull() || strings.TrimSpace(value) == "":
		diags.AddAttributeError(at, "Invalid block", "A text block needs its text.")
	case utf16Length(value) > subscriptionMaxTextLength:
		diags.AddAttributeError(at, "Invalid block", fmt.Sprintf("A text block holds at most %d characters.", subscriptionMaxTextLength))
	case strings.Count(value, "\n")+1 > subscriptionMaxTextLines:
		diags.AddAttributeError(at, "Invalid block", fmt.Sprintf("A text block holds at most %d lines.", subscriptionMaxTextLines))
	}
}

// subscriptionBlocksInput is the configured blocks as the API takes them: a block's options left
// out are not sent, so the API fills its defaults.
func subscriptionBlocksInput(ctx context.Context, list types.List) ([]costfluent.CostReportSubscriptionBlock, diag.Diagnostics) {
	var diags diag.Diagnostics
	var blocks []CostReportSubscriptionBlockModel
	diags.Append(list.ElementsAs(ctx, &blocks, false)...)
	sent := make([]costfluent.CostReportSubscriptionBlock, 0, len(blocks))
	for _, block := range blocks {
		input := costfluent.CostReportSubscriptionBlock{
			Kind:          block.Kind.ValueString(),
			Direction:     block.Direction.ValueString(),
			Layout:        block.Layout.ValueString(),
			Text:          block.Text.ValueString(),
			SavingsViewID: block.SavingsViewID.ValueString(),
		}
		if !block.Limit.IsNull() && !block.Limit.IsUnknown() {
			limit := int(block.Limit.ValueInt64())
			input.Limit = &limit
		}
		if value := knownString(block.MinAmount); value != nil {
			amount := costfluent.Decimal(*value)
			input.MinAmount = &amount
		}
		if value := knownString(block.MinPercent); value != nil {
			percent := costfluent.Decimal(*value)
			input.MinPercent = &percent
		}
		if !block.GroupBy.IsNull() && !block.GroupBy.IsUnknown() {
			var slots []CostReportGroupingModel
			diags.Append(block.GroupBy.ElementsAs(ctx, &slots, false)...)
			for _, slot := range slots {
				input.GroupBy = append(input.GroupBy, costfluent.Grouping{Dimension: slot.Dimension.ValueString(), Key: knownString(slot.Key)})
			}
		}
		sent = append(sent, input)
	}
	return sent, diags
}

// subscriptionBlocksList is the API's blocks as the blocks list. An option the configuration left
// out keeps out where the API answers its default, and a decimal keeps its configured spelling where
// the API answers the same number, so a delivery read back plans nothing. Without prior blocks, as
// after an import, every block reads as one that configured none of its options, so an imported
// delivery plans nothing against the configuration that usually leaves its defaults out.
func subscriptionBlocksList(ctx context.Context, prior types.List, blocks []costfluent.CostReportSubscriptionBlock) (types.List, diag.Diagnostics) {
	var diags diag.Diagnostics
	listType := types.ObjectType{AttrTypes: subscriptionBlockAttrTypes}
	if blocks == nil {
		return types.ListNull(listType), diags
	}
	var configured []CostReportSubscriptionBlockModel
	noPrior := prior.IsNull() || prior.IsUnknown()
	if !noPrior {
		diags.Append(prior.ElementsAs(ctx, &configured, false)...)
	}

	models := make([]CostReportSubscriptionBlockModel, len(blocks))
	for i, block := range blocks {
		model := CostReportSubscriptionBlockModel{
			Kind:          types.StringValue(block.Kind),
			Limit:         types.Int64Null(),
			GroupBy:       types.ListNull(types.ObjectType{AttrTypes: costReportGroupingAttrTypes}),
			MinAmount:     types.StringNull(),
			MinPercent:    types.StringNull(),
			Direction:     types.StringNull(),
			Layout:        types.StringNull(),
			Text:          types.StringNull(),
			SavingsViewID: types.StringNull(),
		}
		if block.SavingsViewID != "" {
			model.SavingsViewID = types.StringValue(block.SavingsViewID)
		}
		var was *CostReportSubscriptionBlockModel
		switch {
		case noPrior:
			unconfigured := model
			was = &unconfigured
		case i < len(configured) && configured[i].Kind.ValueString() == block.Kind:
			was = &configured[i]
		}
		// An option the configuration left out stays out where the API answers its default.
		leftOut := func(option func(*CostReportSubscriptionBlockModel) bool, isDefault bool) bool {
			return was != nil && option(was) && isDefault
		}
		if block.Limit != nil && !leftOut(func(m *CostReportSubscriptionBlockModel) bool { return m.Limit.IsNull() }, *block.Limit == defaultBlockLimit(block.Kind)) {
			model.Limit = types.Int64Value(int64(*block.Limit))
		}
		if block.GroupBy != nil {
			var priorGroupBy types.List
			if was != nil {
				priorGroupBy = was.GroupBy
			}
			groupBy, groupDiags := groupingList(ctx, priorGroupBy, block.GroupBy)
			diags.Append(groupDiags...)
			model.GroupBy = groupBy
		}
		model.MinAmount = keptDecimal(was, func(m *CostReportSubscriptionBlockModel) types.String { return m.MinAmount }, block.MinAmount)
		model.MinPercent = keptDecimal(was, func(m *CostReportSubscriptionBlockModel) types.String { return m.MinPercent }, block.MinPercent)
		if block.Direction != "" && !leftOut(func(m *CostReportSubscriptionBlockModel) bool { return m.Direction.IsNull() }, block.Direction == subscriptionDefaultDirection) {
			model.Direction = types.StringValue(block.Direction)
		}
		if block.Layout != "" && !leftOut(func(m *CostReportSubscriptionBlockModel) bool { return m.Layout.IsNull() }, block.Layout == subscriptionDefaultLayout) {
			model.Layout = types.StringValue(block.Layout)
		}
		if block.Text != "" {
			model.Text = types.StringValue(block.Text)
			if was != nil && sameText(was.Text, block.Text) {
				model.Text = was.Text
			}
		}
		models[i] = model
	}

	list, listDiags := types.ListValueFrom(ctx, listType, models)
	diags.Append(listDiags...)
	return list, diags
}

func defaultBlockLimit(kind string) int {
	if kind == "changes" {
		return subscriptionChangesLimit
	}
	return subscriptionTopGroupsLimit
}

// keptDecimal is a block's decimal option for state: the configured spelling where the API answers
// the same number, nothing where the configuration left it out and the API answers zero, its
// default, the number's shortest form where it left out another number, and the API's answer
// otherwise.
func keptDecimal(
	was *CostReportSubscriptionBlockModel, field func(*CostReportSubscriptionBlockModel) types.String, answered *costfluent.Decimal,
) types.String {
	if answered == nil {
		return types.StringNull()
	}
	got, ok := new(big.Rat).SetString(string(*answered))
	if was != nil {
		configured := field(was)
		if configured.IsNull() && ok && got.Sign() == 0 {
			return types.StringNull()
		}
		if want, wantOK := new(big.Rat).SetString(configured.ValueString()); wantOK && ok && want.Cmp(got) == 0 {
			return configured
		}
		if configured.IsNull() {
			return types.StringValue(shortestDecimal(*answered))
		}
	}
	return types.StringValue(string(*answered))
}

// sameText is whether the configured text is the one the API stored, which it keeps with its line
// breaks normalised to \n.
func sameText(configured types.String, stored string) bool {
	if configured.IsNull() || configured.IsUnknown() {
		return false
	}
	normalised := strings.ReplaceAll(strings.ReplaceAll(configured.ValueString(), "\r\n", "\n"), "\r", "\n")
	return normalised == stored
}

// keptDay is a day attribute for state: left out where the configuration left it out and the API
// answers what it fills in for the schedule (Monday on a weekly schedule, the 1st on a monthly one).
func keptDay(configured types.String, answered *string, filled string) types.String {
	if answered == nil || (configured.IsNull() && *answered == filled) {
		return types.StringNull()
	}
	return types.StringValue(*answered)
}

// decimalStringPattern is a non-negative amount as the API takes one: digits and at most eight decimals.
var decimalStringPattern = regexp.MustCompile(`^[0-9]+(\.[0-9]{1,8})?$`)

func nonNegativeDecimal() validator.String {
	return stringvalidator.RegexMatches(decimalStringPattern, "must be a non-negative decimal with at most eight decimals, such as 25 or 12.5")
}

// keptDayOfMonth is day_of_month for state: left out where the configuration left it out and the
// API answers the 1st it fills in for a monthly schedule.
func keptDayOfMonth(configured types.Int64, answered *int) types.Int64 {
	if answered == nil || (configured.IsNull() && *answered == 1) {
		return types.Int64Null()
	}
	return types.Int64Value(int64(*answered))
}

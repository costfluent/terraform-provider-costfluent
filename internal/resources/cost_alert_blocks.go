package resources

import (
	"context"
	"fmt"
	"maps"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// The API's limits on an alert's message blocks, which ValidateConfig holds a plan to.
const (
	costAlertMaxBlocks     = 3
	costAlertMaxBlockLimit = 20
)

// costAlertBlockKinds are the kinds an alert's message takes.
var costAlertBlockKinds = []string{"topGroups", "changes"}

// costAlertBlocksSchema is a delivery's blocks attribute held to what an alert's message takes, so
// both resources state their blocks alike and read them back the same way: two kinds, at most three
// blocks of at most 20 rows, a top groups block grouped by its own slots, and no text.
func costAlertBlocksSchema() schema.ListNestedAttribute {
	blocks := subscriptionBlocksSchema()
	blocks.Description = fmt.Sprintf("The breakdowns the alert's message adds after its figures, in order, at most %d. "+
		"Omitted, the message adds none.", costAlertMaxBlocks)
	blocks.Validators = []validator.List{listvalidator.SizeBetween(1, costAlertMaxBlocks)}

	attributes := maps.Clone(blocks.NestedObject.Attributes)
	attributes["kind"] = schema.StringAttribute{
		Required: true,
		Description: "One of " + strings.Join(costAlertBlockKinds, ", ") +
			". A changes block needs an alert that compares two windows. Each kind takes only its own options.",
		Validators: []validator.String{stringvalidator.OneOf(costAlertBlockKinds...)},
	}
	attributes["limit"] = schema.Int64Attribute{
		Optional: true,
		Description: fmt.Sprintf("Rows the block lists, %d to %d; %d for topGroups and %d for changes when omitted.",
			subscriptionMinBlockLimit, costAlertMaxBlockLimit, subscriptionTopGroupsLimit, subscriptionChangesLimit),
		Validators: []validator.Int64{int64validator.Between(subscriptionMinBlockLimit, costAlertMaxBlockLimit)},
	}
	groupBy, ok := attributes["group_by"].(schema.ListNestedAttribute)
	if ok {
		groupBy.Description = fmt.Sprintf("The block's groupings, 1 to %d slots shaped as a cost report's group_by: "+
			"a topGroups block's rows, a changes block's levels. Required.", subscriptionMaxChangeLevels)
		attributes["group_by"] = groupBy
	}
	attributes["text"] = schema.StringAttribute{
		Optional:    true,
		Description: "Refused: an alert's blocks take no text. Present so a block has a delivery's shape.",
	}
	attributes["savings_view_id"] = schema.StringAttribute{
		Optional:    true,
		Description: "Refused: an alert's blocks list no savings. Present so a block has a delivery's shape.",
	}
	blocks.NestedObject.Attributes = attributes
	return blocks
}

// validateCostAlertBlocks refuses at plan the blocks the API refuses: a block without its
// groupings, an option only a changes block takes on a topGroups block, any text and any savings view.
func validateCostAlertBlocks(ctx context.Context, list types.List, diags *diag.Diagnostics) {
	if list.IsNull() || list.IsUnknown() {
		return
	}
	var blocks []CostReportSubscriptionBlockModel
	diags.Append(list.ElementsAs(ctx, &blocks, true)...)
	for i, block := range blocks {
		if block.Kind.IsUnknown() {
			continue
		}
		at := path.Root("blocks").AtListIndex(i)
		kind := block.Kind.ValueString()
		for attribute, foreign := range map[string]bool{
			"min_amount":      kind != "changes" && !block.MinAmount.IsNull(),
			"min_percent":     kind != "changes" && !block.MinPercent.IsNull(),
			"direction":       kind != "changes" && !block.Direction.IsNull(),
			"layout":          kind != "changes" && !block.Layout.IsNull(),
			"text":            !block.Text.IsNull(),
			"savings_view_id": !block.SavingsViewID.IsNull(),
		} {
			if foreign {
				diags.AddAttributeError(at.AtName(attribute), "Invalid block", fmt.Sprintf("A %s block takes no %s.", kind, attribute))
			}
		}
		if block.GroupBy.IsNull() {
			diags.AddAttributeError(at.AtName("group_by"), "Invalid block", fmt.Sprintf("A %s block groups by at least one dimension.", kind))
		}
	}
}

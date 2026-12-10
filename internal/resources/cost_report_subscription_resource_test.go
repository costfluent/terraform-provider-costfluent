package resources

import (
	"context"
	"testing"

	"github.com/costfluent/terraform-provider-costfluent/internal/costfluent"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// State keeps a configured zone the API stored in its own spelling, and takes the API's id for
// any other zone, an alias's target included, and when nothing was configured.
func TestSameTimeZoneKeepsOnlyASpellingOfTheStoredZone(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name       string
		configured types.String
		returned   string
		want       types.String
	}{
		{"exact", types.StringValue("Europe/Berlin"), "Europe/Berlin", types.StringValue("Europe/Berlin")},
		{"padded", types.StringValue(" Europe/Berlin "), "Europe/Berlin", types.StringValue(" Europe/Berlin ")},
		{"case variant", types.StringValue("europe/berlin"), "Europe/Berlin", types.StringValue("europe/berlin")},
		{"alias stored as itself", types.StringValue("US/Eastern"), "US/Eastern", types.StringValue("US/Eastern")},
		{"alias against its target", types.StringValue("US/Eastern"), "America/New_York", types.StringValue("America/New_York")},
		{"another zone", types.StringValue("Europe/Berlin"), "Europe/Paris", types.StringValue("Europe/Paris")},
		{"unset", types.StringNull(), "UTC", types.StringValue("UTC")},
		{"unknown", types.StringUnknown(), "UTC", types.StringValue("UTC")},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if got := sameTimeZone(c.configured, c.returned); !got.Equal(c.want) {
				t.Errorf("sameTimeZone(%s, %q) = %s, want %s", c.configured, c.returned, got, c.want)
			}
		})
	}
}

// A block read back keeps what the configuration left out where the API answers its default, and
// the configured spelling of a decimal or a text the API stores differently but means the same.
func TestSubscriptionBlocksListKeepsTheConfigurationWhereTheAPIMeansTheSame(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	five, eight, ten := 5, 8, 10
	zero, half, other := costfluent.Decimal("0.00000000"), costfluent.Decimal("12.50000000"), costfluent.Decimal("3.00000000")

	configured, diags := types.ListValueFrom(ctx, types.ObjectType{AttrTypes: subscriptionBlockAttrTypes}, []CostReportSubscriptionBlockModel{
		blockModel("topGroups", func(m *CostReportSubscriptionBlockModel) {}),
		blockModel("topGroups", func(m *CostReportSubscriptionBlockModel) { m.Limit = types.Int64Value(8) }),
		blockModel("changes", func(m *CostReportSubscriptionBlockModel) { m.MinAmount = types.StringValue("12.5") }),
		blockModel("text", func(m *CostReportSubscriptionBlockModel) { m.Text = types.StringValue("one\r\ntwo") }),
	})
	if diags.HasError() {
		t.Fatal(diags)
	}
	answered := []costfluent.CostReportSubscriptionBlock{
		{Kind: "topGroups", Limit: &five},
		{Kind: "topGroups", Limit: &eight},
		{Kind: "changes", Limit: &ten, MinAmount: &half, MinPercent: &zero, Direction: "both", Layout: "tree",
			GroupBy: []costfluent.Grouping{{Dimension: "serviceName"}}},
		{Kind: "text", Text: "one\ntwo"},
		{Kind: "changes", Limit: &five, MinAmount: &other, MinPercent: &zero, Direction: "decreases", Layout: "table",
			GroupBy: []costfluent.Grouping{{Dimension: "serviceName"}}},
	}

	list, diags := subscriptionBlocksList(ctx, configured, answered)
	if diags.HasError() {
		t.Fatal(diags)
	}
	var got []CostReportSubscriptionBlockModel
	if diags := list.ElementsAs(ctx, &got, false); diags.HasError() {
		t.Fatal(diags)
	}
	checks := []struct {
		name string
		ok   bool
	}{
		{"an unconfigured default limit stays out", got[0].Limit.IsNull()},
		{"a configured limit reads back", got[1].Limit.Equal(types.Int64Value(8))},
		{"a configured decimal keeps its spelling", got[2].MinAmount.Equal(types.StringValue("12.5"))},
		{"an unconfigured zero stays out", got[2].MinPercent.IsNull()},
		{"unconfigured defaults stay out", got[2].Limit.IsNull() && got[2].Direction.IsNull() && got[2].Layout.IsNull()},
		{"a text with other line breaks keeps its spelling", got[3].Text.Equal(types.StringValue("one\r\ntwo"))},
		{"a block the configuration lacks reads back whole", got[4].Limit.Equal(types.Int64Value(5)) &&
			got[4].MinAmount.Equal(types.StringValue("3.00000000")) && got[4].MinPercent.Equal(types.StringValue("0.00000000")) &&
			got[4].Direction.Equal(types.StringValue("decreases")) && got[4].Layout.Equal(types.StringValue("table"))},
	}
	for _, c := range checks {
		if !c.ok {
			t.Errorf("%s: %+v", c.name, got)
		}
	}

	if none, _ := subscriptionBlocksList(ctx, configured, nil); !none.IsNull() {
		t.Errorf("no blocks answered = %s, want null", none)
	}
}

// Read without prior blocks, as after an import, takes every option the API answers at its default
// as left out and writes a decimal in its shortest form, the way a configuration spells them.
func TestSubscriptionBlocksListWithoutPriorBlocksReadsAsTheyAreConfigured(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	five, eight, ten := 5, 8, 10
	zero, half, three := costfluent.Decimal("0.00000000"), costfluent.Decimal("25.50000000"), costfluent.Decimal("3.00000000")
	answered := []costfluent.CostReportSubscriptionBlock{
		{Kind: "summary"},
		{Kind: "changes", Limit: &ten, MinAmount: &half, MinPercent: &zero, Direction: "both", Layout: "tree",
			GroupBy: []costfluent.Grouping{{Dimension: "ServiceName"}}},
		{Kind: "topGroups", Limit: &five},
		{Kind: "topGroups", Limit: &eight},
		{Kind: "changes", Limit: &five, MinAmount: &zero, MinPercent: &three, Direction: "decreases", Layout: "table",
			GroupBy: []costfluent.Grouping{{Dimension: "ServiceName"}}},
		{Kind: "text", Text: "Spend for {report}"},
	}

	for _, prior := range []types.List{
		types.ListNull(types.ObjectType{AttrTypes: subscriptionBlockAttrTypes}),
		types.ListUnknown(types.ObjectType{AttrTypes: subscriptionBlockAttrTypes}),
	} {
		list, diags := subscriptionBlocksList(ctx, prior, answered)
		if diags.HasError() {
			t.Fatal(diags)
		}
		var got []CostReportSubscriptionBlockModel
		if diags := list.ElementsAs(ctx, &got, false); diags.HasError() {
			t.Fatal(diags)
		}
		checks := []struct {
			name string
			ok   bool
		}{
			{"a changes block's defaults stay out", got[1].Limit.IsNull() && got[1].MinPercent.IsNull() &&
				got[1].Direction.IsNull() && got[1].Layout.IsNull()},
			{"a decimal reads in its shortest form", got[1].MinAmount.Equal(types.StringValue("25.5"))},
			{"a topGroups block's default limit stays out", got[2].Limit.IsNull()},
			{"another limit reads back", got[3].Limit.Equal(types.Int64Value(8))},
			{"options off their defaults read back", got[4].Limit.Equal(types.Int64Value(5)) && got[4].MinAmount.IsNull() &&
				got[4].MinPercent.Equal(types.StringValue("3")) && got[4].Direction.Equal(types.StringValue("decreases")) &&
				got[4].Layout.Equal(types.StringValue("table"))},
			{"a text reads back", got[5].Text.Equal(types.StringValue("Spend for {report}"))},
		}
		for _, c := range checks {
			if !c.ok {
				t.Errorf("prior %s: %s: %+v", prior, c.name, got)
			}
		}
	}
}

func blockModel(kind string, set func(*CostReportSubscriptionBlockModel)) CostReportSubscriptionBlockModel {
	m := CostReportSubscriptionBlockModel{
		Kind:       types.StringValue(kind),
		Limit:      types.Int64Null(),
		GroupBy:    types.ListNull(types.ObjectType{AttrTypes: costReportGroupingAttrTypes}),
		MinAmount:  types.StringNull(),
		MinPercent: types.StringNull(),
		Direction:  types.StringNull(),
		Layout:     types.StringNull(),
		Text:       types.StringNull(),
	}
	set(&m)
	return m
}

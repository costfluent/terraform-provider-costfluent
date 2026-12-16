package resources_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/costfluent/terraform-provider-costfluent/internal/provider"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// v021CostReportState is a cost report as provider v0.2.1 stored it: group_by a single string.
func v021CostReportState(groupBy any) []byte {
	return v021CostReportStateWith(groupBy, nil)
}

// v021CostReportStateWith is v021CostReportState with the given attributes replaced.
func v021CostReportStateWith(groupBy any, overrides map[string]any) []byte {
	state := map[string]any{
		"id":            "rpt_1",
		"workspace_id":  "wsp_1",
		"title":         "Monthly",
		"folder_id":     nil,
		"chart_type":    "Bar",
		"date_bin":      "Month",
		"date_interval": "Last6Months",
		"start_date":    nil,
		"end_date":      nil,
		"filter":        nil,
		"group_by":      groupBy,
		"settings": map[string]any{
			"amortize": false, "include_credits": true, "include_refunds": true,
			"include_tax": true, "show_forecast": false, "compare_to_last_period": false,
		},
		"created_at": "2026-09-01T00:00:00Z",
		"updated_at": "2026-09-02T00:00:00Z",
	}
	for name, value := range overrides {
		state[name] = value
	}
	raw, err := json.Marshal(state)
	if err != nil {
		panic(err)
	}
	return raw
}

type upgradedSlot struct {
	Dimension string
	Key       *string
}

func upgradeCostReport(t *testing.T, raw []byte) []upgradedSlot {
	t.Helper()
	slots, _, _ := upgradeCostReportState(t, raw)
	return slots
}

func upgradeCostReportState(t *testing.T, raw []byte) ([]upgradedSlot, tfprotov6.ProviderServer, *tfprotov6.UpgradeResourceStateResponse) {
	t.Helper()
	ctx := context.Background()
	server, err := providerserver.NewProtocol6WithError(provider.New("test")())()
	if err != nil {
		t.Fatal(err)
	}

	schemas, err := server.GetProviderSchema(ctx, &tfprotov6.GetProviderSchemaRequest{})
	if err != nil {
		t.Fatal(err)
	}
	schema := schemas.ResourceSchemas["costfluent_cost_report"]
	resp, err := server.UpgradeResourceState(ctx, &tfprotov6.UpgradeResourceStateRequest{
		TypeName: "costfluent_cost_report",
		Version:  0,
		RawState: &tfprotov6.RawState{JSON: raw},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range resp.Diagnostics {
		if d.Severity == tfprotov6.DiagnosticSeverityError {
			t.Fatalf("upgrade failed: %s: %s", d.Summary, d.Detail)
		}
	}

	if schema.Version != 1 {
		t.Fatalf("schema version = %d, want 1", schema.Version)
	}

	objectType := schema.ValueType()
	value, err := resp.UpgradedState.Unmarshal(objectType)
	if err != nil {
		t.Fatal(err)
	}
	var attrs map[string]tftypes.Value
	if err := value.As(&attrs); err != nil {
		t.Fatal(err)
	}
	var title string
	if err := attrs["title"].As(&title); err != nil || title != "Monthly" {
		t.Fatalf("title = %q (%v), want the prior value carried over", title, err)
	}

	var list []tftypes.Value
	if err := attrs["group_by"].As(&list); err != nil {
		t.Fatal(err)
	}
	slots := make([]upgradedSlot, len(list))
	for i, element := range list {
		var fields map[string]tftypes.Value
		if err := element.As(&fields); err != nil {
			t.Fatal(err)
		}
		if err := fields["dimension"].As(&slots[i].Dimension); err != nil {
			t.Fatal(err)
		}
		if err := fields["key"].As(&slots[i].Key); err != nil {
			t.Fatal(err)
		}
	}
	return slots, server, resp
}

func TestCostReportUpgradeState_v0GroupByStringBecomesOneSlot(t *testing.T) {
	t.Parallel()
	slots := upgradeCostReport(t, v021CostReportState("ServiceName"))
	if len(slots) != 1 || slots[0].Dimension != "ServiceName" || slots[0].Key != nil {
		t.Fatalf("group_by = %+v, want [{ServiceName}]", slots)
	}
}

func TestCostReportUpgradeState_v0TagGroupingKeepsItsKey(t *testing.T) {
	t.Parallel()
	slots := upgradeCostReport(t, v021CostReportState("Tag:team"))
	if len(slots) != 1 || slots[0].Dimension != "Tag" || slots[0].Key == nil || *slots[0].Key != "team" {
		t.Fatalf("group_by = %+v, want [{Tag team}]", slots)
	}
}

// v0.2.1 predates the chart axis: the upgrade leaves it null for the next read to fill in.
func TestCostReportUpgradeState_v0LeavesTheChartAxisToTheNextRead(t *testing.T) {
	t.Parallel()
	_, server, upgraded := upgradeCostReportState(t, v021CostReportState("ServiceName"))

	schemas, err := server.GetProviderSchema(context.Background(), &tfprotov6.GetProviderSchemaRequest{})
	if err != nil {
		t.Fatal(err)
	}
	value, err := upgraded.UpgradedState.Unmarshal(schemas.ResourceSchemas["costfluent_cost_report"].ValueType())
	if err != nil {
		t.Fatal(err)
	}
	var attrs map[string]tftypes.Value
	if err := value.As(&attrs); err != nil {
		t.Fatal(err)
	}
	if axis := attrs["chart_axis"]; !axis.IsNull() {
		t.Fatalf("chart_axis = %v, want null", axis)
	}
}

// v0.2.1 predates the comparison mode and the estimates: the upgraded settings carry both null for
// the next read to fill in, beside the flags v0.2.1 stored.
func TestCostReportUpgradeState_v0LeavesTheComparisonModeToTheNextRead(t *testing.T) {
	t.Parallel()
	_, server, upgraded := upgradeCostReportState(t, v021CostReportState("ServiceName"))

	schemas, err := server.GetProviderSchema(context.Background(), &tfprotov6.GetProviderSchemaRequest{})
	if err != nil {
		t.Fatal(err)
	}
	value, err := upgraded.UpgradedState.Unmarshal(schemas.ResourceSchemas["costfluent_cost_report"].ValueType())
	if err != nil {
		t.Fatal(err)
	}
	var attrs, settings map[string]tftypes.Value
	if err := value.As(&attrs); err != nil {
		t.Fatal(err)
	}
	if err := attrs["settings"].As(&settings); err != nil {
		t.Fatal(err)
	}
	mode, ok := settings["comparison_mode"]
	if !ok || !mode.IsNull() {
		t.Fatalf("settings.comparison_mode = %v (present %t), want null", mode, ok)
	}
	if estimates, ok := settings["include_estimates"]; !ok || !estimates.IsNull() {
		t.Fatalf("settings.include_estimates = %v (present %t), want null", estimates, ok)
	}
	for _, key := range []string{"show_change_points", "change_points_ignore_weekends", "series", "formula", "forecast_by_group",
		"unit_cost_target_min", "unit_cost_target_max"} {
		if value, ok := settings[key]; !ok || !value.IsNull() {
			t.Fatalf("settings.%s = %v (present %t), want null", key, value, ok)
		}
	}
	var tax bool
	if err := settings["include_tax"].As(&tax); err != nil || !tax {
		t.Fatalf("settings.include_tax = %t (%v), want v0.2.1's true carried over", tax, err)
	}
}

func TestCostReportUpgradeState_v0GroupByNullBecomesNoSlots(t *testing.T) {
	t.Parallel()
	slots := upgradeCostReport(t, v021CostReportState(nil))
	if len(slots) != 0 {
		t.Fatalf("group_by = %+v, want an empty list for a report v0.2.1 stored without one", slots)
	}
}

// A v0.2.1 configuration that left group_by out, as most did, plans no change once upgraded,
// which is what Terraform does next with the upgraded state.
func TestCostReportUpgradeState_v0DefaultGroupingPlansClean(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	_, server, upgraded := upgradeCostReportState(t, v021CostReportState("ServiceName"))

	schemas, err := server.GetProviderSchema(ctx, &tfprotov6.GetProviderSchemaRequest{})
	if err != nil {
		t.Fatal(err)
	}
	objectType := schemas.ResourceSchemas["costfluent_cost_report"].ValueType().(tftypes.Object)
	prior, err := upgraded.UpgradedState.Unmarshal(objectType)
	if err != nil {
		t.Fatal(err)
	}

	config := map[string]tftypes.Value{}
	for name, attrType := range objectType.AttributeTypes {
		config[name] = tftypes.NewValue(attrType, nil)
	}
	config["workspace_id"] = tftypes.NewValue(tftypes.String, "wsp_1")
	config["title"] = tftypes.NewValue(tftypes.String, "Monthly")
	configValue, err := tfprotov6.NewDynamicValue(objectType, tftypes.NewValue(objectType, config))
	if err != nil {
		t.Fatal(err)
	}

	// Terraform proposes the prior value for every omitted computed attribute.
	plan, err := server.PlanResourceChange(ctx, &tfprotov6.PlanResourceChangeRequest{
		TypeName:         "costfluent_cost_report",
		PriorState:       upgraded.UpgradedState,
		ProposedNewState: upgraded.UpgradedState,
		Config:           &configValue,
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range plan.Diagnostics {
		if d.Severity == tfprotov6.DiagnosticSeverityError {
			t.Fatalf("plan failed: %s: %s", d.Summary, d.Detail)
		}
	}
	planned, err := plan.PlannedState.Unmarshal(objectType)
	if err != nil {
		t.Fatal(err)
	}
	if diffs, err := prior.Diff(planned); err != nil || len(diffs) != 0 {
		t.Fatalf("plan changes the upgraded state: %v %v", diffs, err)
	}
	if len(plan.RequiresReplace) != 0 {
		t.Fatalf("plan replaces the report: %v", plan.RequiresReplace)
	}
}

// Read looks the report up by the upgraded id, and a report it cannot find leaves state, so the
// next apply creates a second one; every other attribute is the customer's report as v0.2.1 last
// saw it, which a lost or swapped copy rewrites on the next apply. Each value is distinct so a
// field copied from the wrong prior one fails too.
func TestCostReportUpgradeState_v0CarriesTheReportOver(t *testing.T) {
	t.Parallel()
	settings := map[string]any{
		"amortize": true, "include_credits": false, "include_refunds": true,
		"include_tax": false, "show_forecast": true, "compare_to_last_period": false,
	}
	_, server, upgraded := upgradeCostReportState(t, v021CostReportStateWith("ServiceName", map[string]any{
		"folder_id":     "fld_1",
		"date_interval": "Custom",
		"start_date":    "2026-01-01",
		"end_date":      "2026-06-30",
		"filter":        "costs.provider = 'aws'",
		"settings":      settings,
	}))

	schemas, err := server.GetProviderSchema(context.Background(), &tfprotov6.GetProviderSchemaRequest{})
	if err != nil {
		t.Fatal(err)
	}
	value, err := upgraded.UpgradedState.Unmarshal(schemas.ResourceSchemas["costfluent_cost_report"].ValueType())
	if err != nil {
		t.Fatal(err)
	}
	var attrs, upgradedSettings map[string]tftypes.Value
	if err := value.As(&attrs); err != nil {
		t.Fatal(err)
	}

	for name, want := range map[string]string{
		"id": "rpt_1", "workspace_id": "wsp_1", "title": "Monthly", "folder_id": "fld_1",
		"chart_type": "Bar", "date_bin": "Month", "date_interval": "Custom",
		"start_date": "2026-01-01", "end_date": "2026-06-30", "filter": "costs.provider = 'aws'",
		"created_at": "2026-09-01T00:00:00Z", "updated_at": "2026-09-02T00:00:00Z",
	} {
		wantString(t, attrs, name, want)
	}

	if err := attrs["settings"].As(&upgradedSettings); err != nil {
		t.Fatal(err)
	}
	for name, want := range settings {
		var got *bool
		if err := upgradedSettings[name].As(&got); err != nil || got == nil || *got != want {
			t.Fatalf("settings.%s = %v (%v), want v0.2.1's %v carried over", name, upgradedSettings[name], err, want)
		}
	}
}

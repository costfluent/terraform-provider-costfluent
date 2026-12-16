package costfluent

import (
	"context"
	"io"
	"net/http"
	"testing"
)

const costAlertJSON = `{"id":"cal_1","name":"Spike","providerIds":["prv_1"],"filter":"service = 'EC2'",
	"thresholdType":"percentageIncrease","thresholdValue":"20.00000000","comparisonPeriod":"previousWeek",
	"minimumAmount":"50.00000000","appIds":[],"evaluationFrequencyMinutes":60,"status":"active","createdAt":"2026-09-01T00:00:00Z"}`

func TestCreateCostAlertReadsItBack(t *testing.T) {
	c, got := testClient(t, stub{200, `{"id":"cal_1","name":"Spike"}`}, stub{200, costAlertJSON})

	period := CostAlertComparePreviousWeek
	floor := Decimal("50")
	alert, err := c.CreateCostAlert(context.Background(), &CreateCostAlertInput{
		Name: "Spike", ThresholdType: CostAlertThresholdPercentageIncrease, ThresholdValue: "20",
		ComparisonPeriod: &period, MinimumAmount: &floor, ProviderIDs: []string{"prv_1"},
	})
	if err != nil {
		t.Fatal(err)
	}
	wantRequest(t, (*got)[0], "POST", "/v1/cost-alerts")
	wantBody(t, (*got)[0], "workspaceId", "ws_default")
	wantBody(t, (*got)[0], "thresholdType", "percentageIncrease")
	wantBody(t, (*got)[0], "minimumAmount", "50")
	wantRequest(t, (*got)[1], "GET", "/v1/cost-alerts/cal_1")
	wantQuery(t, (*got)[1], "workspaceId", "ws_default")
	if alert.ID != "cal_1" || alert.ProviderIDs[0] != "prv_1" || *alert.ComparisonPeriod != "previousWeek" ||
		!alert.MinimumAmount.Equal("50") || alert.EvaluationFrequencyMinutes != 60 {
		t.Fatalf("decoded %+v", alert)
	}
}

// A condition, its grouping and severity go out in the shape the alert reads them back.
func TestCreateCostAlertSendsAGroupedCondition(t *testing.T) {
	c, got := testClient(t, stub{200, `{"id":"cal_1","name":"Any service"}`}, stub{200, costAlertJSON})

	days, shift := 7, 7
	severity := "critical"
	_, err := c.CreateCostAlert(context.Background(), &CreateCostAlertInput{
		Name: "Any service", ThresholdType: CostAlertThresholdCondition, ThresholdValue: "20",
		Condition: &CostAlertCondition{
			RollingDays: &days, Weekdays: []string{"saturday"}, Compare: "shiftDays", ShiftDays: &shift,
			Direction: "rise", By: "percent", Measure: "cost",
		},
		GroupBy:  &Grouping{Dimension: "serviceName"},
		Severity: &severity,
	})
	if err != nil {
		t.Fatal(err)
	}
	body := (*got)[0].Body
	condition, ok := body["condition"].(map[string]any)
	if !ok || condition["rollingDays"] != float64(7) || condition["compare"] != "shiftDays" || condition["measure"] != "cost" {
		t.Fatalf("condition sent as %v", body["condition"])
	}
	if _, ok := condition["toDate"]; ok {
		t.Error("a rolling condition sent toDate")
	}
	if group, ok := body["groupBy"].(map[string]any); !ok || group["dimension"] != "serviceName" {
		t.Fatalf("groupBy sent as %v", body["groupBy"])
	}
	wantBody(t, (*got)[0], "severity", "critical")
	for _, field := range []string{"unitCostMetricId", "unitCostLabelFilter", "unitCostScale"} {
		if _, ok := body[field]; ok {
			t.Errorf("a cost condition sent %s", field)
		}
	}
}

// ClearGroupBy goes out only when set; an update that names no grouping keeps the alert's.
func TestUpdateCostAlertClearsTheGroupingOnlyWhenAsked(t *testing.T) {
	c, got := testClient(t, stub{200, costAlertJSON}, stub{200, costAlertJSON})

	if _, err := c.UpdateCostAlert(context.Background(), "ws_1", "cal_1", &UpdateCostAlertInput{ClearGroupBy: true}); err != nil {
		t.Fatal(err)
	}
	if (*got)[0].Body["clearGroupBy"] != true {
		t.Fatalf("clearGroupBy sent as %v", (*got)[0].Body["clearGroupBy"])
	}

	metric, scale := "bm_1", 1000
	if _, err := c.UpdateCostAlert(context.Background(), "ws_1", "cal_1", &UpdateCostAlertInput{
		UnitCostMetricID: &metric, UnitCostScale: &scale,
		UnitCostLabelFilter: []UnitCostLabelCondition{{Key: "region", Values: []string{"eu"}}},
	}); err != nil {
		t.Fatal(err)
	}
	wantBody(t, (*got)[1], "unitCostMetricId", "bm_1")
	if _, ok := (*got)[1].Body["clearGroupBy"]; ok {
		t.Error("an update that keeps the grouping sent clearGroupBy")
	}
}

func TestUpdateCostAlertReturnsTheAlertItsPutAnswered(t *testing.T) {
	c, got := testClient(t, stub{200, costAlertJSON})

	value := Decimal("30")
	alert, err := c.UpdateCostAlert(context.Background(), "ws_1", "cal_1", &UpdateCostAlertInput{ThresholdValue: &value})
	if err != nil {
		t.Fatal(err)
	}
	if len(*got) != 1 {
		t.Fatalf("sent %d requests, want the PUT alone", len(*got))
	}
	wantRequest(t, (*got)[0], "PUT", "/v1/cost-alerts/cal_1")
	wantQuery(t, (*got)[0], "workspaceId", "ws_1")
	wantBody(t, (*got)[0], "thresholdValue", "30")
	if alert.ID != "cal_1" || alert.ProviderIDs[0] != "prv_1" || alert.EvaluationFrequencyMinutes != 60 {
		t.Fatalf("decoded %+v", alert)
	}
}

// A floor of zero is how an update removes one; leaving MinimumAmount out keeps it.
func TestUpdateCostAlertSendsTheMinimumAmountOnlyWhenSet(t *testing.T) {
	c, got := testClient(t, stub{200, costAlertJSON}, stub{200, costAlertJSON})

	zero := Decimal("0")
	if _, err := c.UpdateCostAlert(context.Background(), "ws_1", "cal_1", &UpdateCostAlertInput{MinimumAmount: &zero}); err != nil {
		t.Fatal(err)
	}
	wantBody(t, (*got)[0], "minimumAmount", "0")

	name := "Renamed"
	if _, err := c.UpdateCostAlert(context.Background(), "ws_1", "cal_1", &UpdateCostAlertInput{Name: &name}); err != nil {
		t.Fatal(err)
	}
	if _, ok := (*got)[1].Body["minimumAmount"]; ok {
		t.Error("an update that leaves the floor alone sent minimumAmount")
	}
}

func TestPauseCostAlert(t *testing.T) {
	c, got := testClient(t, stub{204, ""})

	if err := c.PauseCostAlert(context.Background(), "ws_1", "cal_1"); err != nil {
		t.Fatal(err)
	}
	wantRequest(t, (*got)[0], "POST", "/v1/cost-alerts/cal_1/pause")
	wantQuery(t, (*got)[0], "workspaceId", "ws_1")
}

func TestMarkCostAlertEventExpected(t *testing.T) {
	c, got := testClient(t, stub{200, `{"event":{"id":"alrt_evt_1","status":"acknowledged","triggeredAt":"2026-11-20T07:30:00Z","thresholdValue":"100","actualValue":"150"},"reports":[{"id":"rpt_1","title":"EC2 spend"}]}`})

	marked, err := c.MarkCostAlertEventExpected(context.Background(), "ws_1", "cal_1", "alrt_evt_1", "Load test")
	if err != nil {
		t.Fatal(err)
	}
	wantRequest(t, (*got)[0], "POST", "/v1/cost-alerts/cal_1/events/alrt_evt_1/mark-expected")
	wantQuery(t, (*got)[0], "workspaceId", "ws_1")
	wantBody(t, (*got)[0], "note", "Load test")
	if marked.Event.Status != CostAlertEventAcknowledged || len(marked.Reports) != 1 || marked.Reports[0].Title != "EC2 spend" {
		t.Errorf("marked = %+v", marked)
	}
}

// An empty note is left out, so the server writes its default sentence.
func TestMarkCostAlertEventExpectedWithoutANoteSendsNone(t *testing.T) {
	c, got := testClient(t, stub{200, `{"event":{"id":"alrt_evt_1","status":"acknowledged","triggeredAt":"2026-11-20T07:30:00Z","thresholdValue":"100","actualValue":"150"},"reports":[]}`})

	if _, err := c.MarkCostAlertEventExpected(context.Background(), "ws_1", "cal_1", "alrt_evt_1", ""); err != nil {
		t.Fatal(err)
	}
	if _, ok := (*got)[0].Body["note"]; ok {
		t.Errorf("body = %v, want no note", (*got)[0].Body)
	}
}

// An update leaves the channels and providers alone unless it names them; naming none sends an
// empty list, which removes every channel and watches every provider again.
func TestUpdateCostAlertListsAreSentWhenNamedEvenEmpty(t *testing.T) {
	c, got := testClient(t, stub{200, costAlertJSON}, stub{200, costAlertJSON}, stub{200, costAlertJSON})
	name := "Renamed"
	none := []string{}
	slack, aws := []string{"app_2"}, []string{"prv_2"}

	for _, input := range []*UpdateCostAlertInput{
		{Name: &name},
		{AppIDs: &none, ProviderIDs: &none},
		{AppIDs: &slack, ProviderIDs: &aws},
	} {
		if _, err := c.UpdateCostAlert(context.Background(), "ws_1", "cal_1", input); err != nil {
			t.Fatal(err)
		}
	}

	for _, key := range []string{"appIds", "providerIds"} {
		if value, present := (*got)[0].Body[key]; present {
			t.Errorf("an update naming no %s sent %v", key, value)
		}
		if ids, ok := (*got)[1].Body[key].([]any); !ok || len(ids) != 0 {
			t.Errorf("emptying sent %s = %v, want []", key, (*got)[1].Body[key])
		}
	}
	if ids, ok := (*got)[2].Body["appIds"].([]any); !ok || len(ids) != 1 || ids[0] != "app_2" {
		t.Errorf("replacing sent appIds = %v, want [app_2]", (*got)[2].Body["appIds"])
	}
	if ids, ok := (*got)[2].Body["providerIds"].([]any); !ok || len(ids) != 1 || ids[0] != "prv_2" {
		t.Errorf("replacing sent providerIds = %v, want [prv_2]", (*got)[2].Body["providerIds"])
	}
}

func TestAlertThresholdTypesMatchTheContract(t *testing.T) {
	wantContractValues(t, "AlertThresholdType", []string{
		CostAlertThresholdAbsolute, CostAlertThresholdPercentageIncrease,
		CostAlertThresholdBudgetPercentage, CostAlertThresholdTagCoverageBelow,
		CostAlertThresholdUnitCostAbove, CostAlertThresholdCondition,
		CostAlertThresholdAnomaly,
	})
}

func TestComparisonPeriodsMatchTheContract(t *testing.T) {
	wantContractValues(t, "ComparisonPeriod", []string{
		CostAlertComparePreviousDay, CostAlertComparePreviousWeek,
		CostAlertComparePreviousMonth, CostAlertCompareSameDayLastMonth,
	}, contractOmission{"previousQuarter", "the API refuses it until a release that reads it is on prod"})
}

func TestListCostAlertEventsReadsOnePageOfAnAlertsEvents(t *testing.T) {
	c, got := testClient(t, stub{200, `{"links":{"self":"/v1/cost-alerts/cal_1/events?page=2","next":"/v1/cost-alerts/cal_1/events?page=3"},
		"data":[{"id":"alrt_evt_1","status":"acknowledged","triggeredAt":"2026-10-03T08:00:00Z","thresholdValue":"20.00000000",
		"actualValue":"27.50000000","comparisonValue":"100.00000000","affectedProviderIds":["prv_1"],"acknowledgedByUserId":"usr_1",
		"acknowledgedAt":"2026-10-03T09:00:00Z","resolvedAt":null},
		{"id":"alrt_evt_2","status":"open","triggeredAt":"2026-10-04T08:00:00Z","thresholdValue":"500.00000000",
		"actualValue":"512.00000000","comparisonValue":null,"affectedProviderIds":null,"acknowledgedByUserId":null,
		"acknowledgedAt":null,"resolvedAt":null}]}`})

	events, err := c.ListCostAlertEvents(context.Background(), "ws_1", "cal_1", &PageOptions{Page: 2, Limit: 50})
	if err != nil {
		t.Fatal(err)
	}
	g := (*got)[0]
	wantRequest(t, g, "GET", "/v1/cost-alerts/cal_1/events")
	wantQuery(t, g, "workspaceId", "ws_1")
	wantQuery(t, g, "page", "2")
	wantQuery(t, g, "limit", "50")
	if !events.Links.HasNextPage() || len(events.Data) != 2 {
		t.Fatalf("decoded %+v", events)
	}
	acked, open := events.Data[0], events.Data[1]
	if acked.ID != "alrt_evt_1" || acked.Status != CostAlertEventAcknowledged || acked.ThresholdValue != "20.00000000" ||
		acked.ActualValue != "27.50000000" || acked.ComparisonValue == nil || *acked.ComparisonValue != "100.00000000" ||
		len(acked.AffectedProviderIDs) != 1 || acked.AcknowledgedByUserID == nil || *acked.AcknowledgedByUserID != "usr_1" ||
		acked.AcknowledgedAt == nil || acked.ResolvedAt != nil || acked.TriggeredAt.IsZero() {
		t.Fatalf("decoded acknowledged event %+v", acked)
	}
	if open.Status != CostAlertEventOpen || open.ComparisonValue != nil || open.AffectedProviderIDs != nil ||
		open.AcknowledgedByUserID != nil || open.AcknowledgedAt != nil {
		t.Fatalf("decoded open event %+v", open)
	}
}

func TestListCostAlertEventsFallsBackToTheDefaultWorkspace(t *testing.T) {
	c, got := testClient(t, stub{200, `{"links":{"self":"/v1/cost-alerts/cal_1/events"},"data":[]}`})

	if _, err := c.ListCostAlertEvents(context.Background(), "", "cal_1", nil); err != nil {
		t.Fatal(err)
	}
	g := (*got)[0]
	wantQuery(t, g, "workspaceId", "ws_default")
	for _, key := range []string{"page", "limit"} {
		if v, sent := g.Query[key]; sent {
			t.Errorf("sent %s = %v without being asked", key, v)
		}
	}
}

func TestCostAlertEventStatusesMatchTheContract(t *testing.T) {
	wantContractValues(t, "AlertEventStatus", []string{
		CostAlertEventOpen, CostAlertEventAcknowledged, CostAlertEventResolved,
	})
}

func TestCostAlertConditionValuesMatchTheContract(t *testing.T) {
	wantContractValues(t, "CostAlertCompare", []string{
		CostAlertConditionCompareNone, CostAlertConditionCompareShiftDays,
		CostAlertConditionComparePreviousPeriod, CostAlertConditionCompareFilter,
	})
	wantContractValues(t, "CostAlertDirection", []string{CostAlertDirectionRise, CostAlertDirectionDrop, CostAlertDirectionEither})
	wantContractValues(t, "CostAlertChangeBy", []string{CostAlertChangeByAmount, CostAlertChangeByPercent})
	wantContractValues(t, "CostAlertMeasure", []string{
		CostAlertMeasureCost, CostAlertMeasureUnitCost, CostAlertMeasureGrossMargin, CostAlertMeasureCommitmentCoverage,
	})
}

func TestPreviewCostAlertSendsTheDraftAndReadsTheReplay(t *testing.T) {
	c, got := testClient(t, stub{200, `{"currency":"USD","startDate":"2026-10-16","endDate":"2026-10-18",
		"firingDays":2,"notifications":1,"days":[
		{"date":"2026-10-16","actual":"300.00000000","comparison":"100.00000000","breached":true,"notifies":true,"suppressed":false},
		{"date":"2026-10-17","actual":"500.00000000","comparison":"300.00000000","breached":true,"notifies":false,"suppressed":true},
		{"date":"2026-10-18","actual":null,"comparison":null,"breached":null,"notifies":false,"suppressed":false}]}`})

	period := CostAlertComparePreviousDay
	days := 3
	preview, err := c.PreviewCostAlert(context.Background(), &PreviewCostAlertInput{
		ThresholdType: CostAlertThresholdAbsolute, ThresholdValue: "150", ComparisonPeriod: &period,
		ProviderIDs: []string{"prv_1"}, Days: &days,
	})
	if err != nil {
		t.Fatal(err)
	}
	g := (*got)[0]
	wantRequest(t, g, "POST", "/v1/cost-alerts/preview")
	for key, want := range map[string]any{
		"workspaceId": "ws_default", "thresholdType": "absolute", "thresholdValue": "150",
		"comparisonPeriod": "previousDay", "days": float64(3),
	} {
		wantBody(t, g, key, want)
	}
	for _, key := range []string{"minimumAmount", "filter", "name", "appIds", "savedFilterId"} {
		if v, sent := g.Body[key]; sent {
			t.Errorf("sent %s = %v, which was not set or a preview does not take", key, v)
		}
	}
	if preview.Notifications != 1 || preview.FiringDays != 2 || len(preview.Days) != 3 {
		t.Fatalf("preview = %+v", preview)
	}
	if first := preview.Days[0]; !first.Notifies || first.Actual == nil || *first.Actual != "300.00000000" {
		t.Errorf("first day = %+v, want the crossing at 300", first)
	}
	if !preview.Days[1].Suppressed {
		t.Errorf("second day = %+v, want suppressed", preview.Days[1])
	}
	if gap := preview.Days[2]; gap.Breached != nil || gap.Actual != nil {
		t.Errorf("third day = %+v, want an unmeasured gap, not a zero", gap)
	}
}

func TestPreviewCostAlertSendsTheSavedFilter(t *testing.T) {
	c, got := testClient(t, stub{200, `{"currency":"USD","startDate":"2026-10-16","endDate":"2026-10-18",
		"firingDays":0,"notifications":0,"days":[]}`})

	savedFilter := "flt_ec2"
	if _, err := c.PreviewCostAlert(context.Background(), &PreviewCostAlertInput{
		ThresholdType: CostAlertThresholdAbsolute, ThresholdValue: "150", SavedFilterID: &savedFilter,
	}); err != nil {
		t.Fatal(err)
	}
	wantBody(t, (*got)[0], "savedFilterId", "flt_ec2")
}

func TestCreateCostAlertSendsItsAmount(t *testing.T) {
	c, got := testClient(t, stub{201, `{"id":"cal_1","name":"Contracted"}`}, stub{200, costAlertJSON})

	amount := AmountContracted
	if _, err := c.CreateCostAlert(context.Background(), &CreateCostAlertInput{
		WorkspaceID: "ws_1", Name: "Contracted", ThresholdType: CostAlertThresholdAbsolute, ThresholdValue: "100", Amount: &amount,
	}); err != nil {
		t.Fatal(err)
	}
	wantBody(t, (*got)[0], "amount", "contracted")
}

func TestUpdateCostAlertSendsTheAmountOnlyWhenSet(t *testing.T) {
	c, got := testClient(t, stub{200, costAlertJSON}, stub{200, costAlertJSON})

	amount := AmountEffective
	if _, err := c.UpdateCostAlert(context.Background(), "ws_1", "cal_1", &UpdateCostAlertInput{Amount: &amount}); err != nil {
		t.Fatal(err)
	}
	wantBody(t, (*got)[0], "amount", "effective")

	name := "Renamed"
	if _, err := c.UpdateCostAlert(context.Background(), "ws_1", "cal_1", &UpdateCostAlertInput{Name: &name}); err != nil {
		t.Fatal(err)
	}
	if _, ok := (*got)[1].Body["amount"]; ok {
		t.Error("an update that leaves the amount alone sent amount")
	}
}

func TestPreviewCostAlertSendsTheDraftsAmount(t *testing.T) {
	c, got := testClient(t, stub{200, `{"currency":"USD","startDate":"2026-10-16","endDate":"2026-10-18",
		"firingDays":0,"notifications":0,"days":[]}`})

	amount := AmountList
	if _, err := c.PreviewCostAlert(context.Background(), &PreviewCostAlertInput{
		ThresholdType: CostAlertThresholdAbsolute, ThresholdValue: "150", Amount: &amount,
	}); err != nil {
		t.Fatal(err)
	}
	wantBody(t, (*got)[0], "amount", "list")
}

func TestCreateCostAlertSendsItsBlocksInOrder(t *testing.T) {
	c, got := testClient(t, stub{201, `{"id":"cal_1","name":"With breakdowns"}`}, stub{200, costAlertJSON})

	limit := 10
	if _, err := c.CreateCostAlert(context.Background(), &CreateCostAlertInput{
		WorkspaceID: "ws_1", Name: "With breakdowns", ThresholdType: CostAlertThresholdAbsolute, ThresholdValue: "100",
		Blocks: []CostReportSubscriptionBlock{
			{Kind: "topGroups", Limit: &limit, GroupBy: []Grouping{{Dimension: "serviceName"}}},
			{Kind: "changes", GroupBy: []Grouping{{Dimension: "region"}}},
		},
	}); err != nil {
		t.Fatal(err)
	}
	blocks, ok := (*got)[0].Body["blocks"].([]any)
	if !ok || len(blocks) != 2 {
		t.Fatalf("blocks = %v, want two", (*got)[0].Body["blocks"])
	}
	top := blocks[0].(map[string]any)
	if top["kind"] != "topGroups" || top["limit"] != float64(10) {
		t.Errorf("top groups block = %v", top)
	}
	if changes := blocks[1].(map[string]any); changes["kind"] != "changes" {
		t.Errorf("changes block = %v", changes)
	}
}

func TestUpdateCostAlertKeepsOrClearsItsBlocks(t *testing.T) {
	c, got := testClient(t, stub{200, costAlertJSON}, stub{200, costAlertJSON})

	none := []CostReportSubscriptionBlock{}
	if _, err := c.UpdateCostAlert(context.Background(), "ws_1", "cal_1", &UpdateCostAlertInput{Blocks: &none}); err != nil {
		t.Fatal(err)
	}
	if blocks, ok := (*got)[0].Body["blocks"].([]any); !ok || len(blocks) != 0 {
		t.Errorf("an empty slice sent blocks %v, want []", (*got)[0].Body["blocks"])
	}

	name := "Renamed"
	if _, err := c.UpdateCostAlert(context.Background(), "ws_1", "cal_1", &UpdateCostAlertInput{Name: &name}); err != nil {
		t.Fatal(err)
	}
	if _, ok := (*got)[1].Body["blocks"]; ok {
		t.Error("an update that leaves the blocks alone sent blocks")
	}
}

func TestPreviewCostAlertSendsTheDraftsBlocks(t *testing.T) {
	c, got := testClient(t, stub{200, `{"currency":"USD","startDate":"2026-10-16","endDate":"2026-10-18",
		"firingDays":0,"notifications":0,"days":[]}`})

	if _, err := c.PreviewCostAlert(context.Background(), &PreviewCostAlertInput{
		ThresholdType: CostAlertThresholdAbsolute, ThresholdValue: "150",
		Blocks: []CostReportSubscriptionBlock{{Kind: "topGroups", GroupBy: []Grouping{{Dimension: "serviceName"}}}},
	}); err != nil {
		t.Fatal(err)
	}
	blocks, ok := (*got)[0].Body["blocks"].([]any)
	if !ok || len(blocks) != 1 || blocks[0].(map[string]any)["kind"] != "topGroups" {
		t.Errorf("blocks = %v, want one top groups block", (*got)[0].Body["blocks"])
	}
}

func TestPreviewCostAlertReadsTheProvidersAnAmountLeavesUnstated(t *testing.T) {
	c, _ := testClient(t, stub{200, `{"currency":"USD","startDate":"2026-10-16","endDate":"2026-10-18",
		"firingDays":0,"notifications":0,"days":[],"groupsLeftOut":false,
		"amountUnstated":[{"provider":"azure","cost":"42.50000000"}]}`})

	preview, err := c.PreviewCostAlert(context.Background(), &PreviewCostAlertInput{
		ThresholdType: CostAlertThresholdAbsolute, ThresholdValue: "150",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(preview.AmountUnstated) != 1 || preview.AmountUnstated[0].Provider != "azure" ||
		preview.AmountUnstated[0].Cost == nil || *preview.AmountUnstated[0].Cost != "42.50000000" {
		t.Fatalf("amountUnstated = %+v, want azure's 42.50", preview.AmountUnstated)
	}
}

func TestPreviewCostAlertSendsAUnitCostDraftItsMetricLabelsAndScale(t *testing.T) {
	c, got := testClient(t, stub{200, `{"currency":"EUR","startDate":"2026-10-18","endDate":"2026-10-18",
		"firingDays":1,"notifications":1,"days":[
		{"date":"2026-10-18","actual":"0.00320000","comparison":null,"breached":true,"notifies":true,"suppressed":false}]}`})

	metric := "bmt_requests"
	scale := 1000
	preview, err := c.PreviewCostAlert(context.Background(), &PreviewCostAlertInput{
		ThresholdType: CostAlertThresholdUnitCostAbove, ThresholdValue: "0.002",
		UnitCostMetricID: &metric, UnitCostScale: &scale,
		UnitCostLabelFilter: []UnitCostLabelCondition{{Key: "region", Values: []string{"eu"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	g := (*got)[0]
	wantRequest(t, g, "POST", "/v1/cost-alerts/preview")
	for key, want := range map[string]any{
		"thresholdType": "unitCostAbove", "unitCostMetricId": "bmt_requests", "unitCostScale": float64(1000),
	} {
		wantBody(t, g, key, want)
	}
	labels, ok := g.Body["unitCostLabelFilter"].([]any)
	if !ok || len(labels) != 1 {
		t.Fatalf("unitCostLabelFilter = %v, want one label condition", g.Body["unitCostLabelFilter"])
	}
	if first := preview.Days[0]; first.Actual == nil || *first.Actual != "0.00320000" || first.Comparison != nil {
		t.Errorf("day = %+v, want the per-unit figure and no comparison", first)
	}
}

func TestPreviewCostAlertSendsAGroupedConditionAndReadsEachGroup(t *testing.T) {
	c, got := testClient(t, stub{200, `{"currency":"USD","startDate":"2026-10-18","endDate":"2026-10-18",
		"firingDays":1,"notifications":1,"groupsLeftOut":true,
		"groups":[{"key":"Amazon EC2","label":"Amazon EC2"},{"key":"Amazon S3","label":"Amazon S3"}],
		"days":[{"date":"2026-10-18","actual":"440.00000000","comparison":"350.00000000","breached":true,"notifies":true,"suppressed":false,
		"groups":[{"key":"Amazon EC2","actual":"850.00000000","comparison":"700.00000000","breached":true,"notifies":true},
		{"key":"Amazon S3","actual":null,"comparison":null,"breached":null,"notifies":false}]}]}`})

	rolling, shift := 7, 7
	preview, err := c.PreviewCostAlert(context.Background(), &PreviewCostAlertInput{
		ThresholdType: CostAlertThresholdCondition, ThresholdValue: "20",
		Condition: &CostAlertCondition{RollingDays: &rolling, Compare: "shiftDays", ShiftDays: &shift, Direction: "rise", By: "percent", Measure: "cost"},
		GroupBy:   &Grouping{Dimension: "ServiceName"},
	})
	if err != nil {
		t.Fatal(err)
	}
	g := (*got)[0]
	wantRequest(t, g, "POST", "/v1/cost-alerts/preview")
	condition, _ := g.Body["condition"].(map[string]any)
	if condition["rollingDays"] != float64(7) || condition["compare"] != "shiftDays" || condition["by"] != "percent" {
		t.Errorf("condition = %v, want the rolling week against the week before by percent", g.Body["condition"])
	}
	if groupBy, _ := g.Body["groupBy"].(map[string]any); groupBy["dimension"] != "ServiceName" {
		t.Errorf("groupBy = %v, want ServiceName", g.Body["groupBy"])
	}
	if !preview.GroupsLeftOut || len(preview.Groups) != 2 || preview.Groups[1].Label != "Amazon S3" {
		t.Fatalf("groups = %+v, left out %v", preview.Groups, preview.GroupsLeftOut)
	}
	day := preview.Days[0]
	if len(day.Groups) != 2 || !day.Groups[0].Notifies || day.Groups[1].Breached != nil || day.Groups[1].Actual != nil {
		t.Errorf("day groups = %+v, want EC2 crossing and S3 unmeasured", day.Groups)
	}
}

func TestPreviewCostAlertAsksForADaysMessageAndReadsIt(t *testing.T) {
	c, got := testClient(t, stub{200, `{"currency":"USD","startDate":"2026-10-12","endDate":"2026-10-12",
		"firingDays":1,"notifications":1,"groupsLeftOut":false,
		"days":[{"date":"2026-10-12","actual":"440.00000000","comparison":"350.00000000","breached":true,"notifies":true,"suppressed":false}],
		"message":{"day":"2026-10-12","appKey":"slack","language":"en","subject":"Cost Alert: Any service up",
		"lines":["Threshold crossed: Condition","Groups that crossed:","Amazon S3: USD 440.00 (before USD 350.00)"],
		"linkLabel":"View report","reportPath":"/cost-reports/new?ws=ws_1"}}`})

	name, severity, day, appKey := "Any service up", "critical", "2026-10-12", "slack"
	preview, err := c.PreviewCostAlert(context.Background(), &PreviewCostAlertInput{
		WorkspaceID: "ws_1", ThresholdType: CostAlertThresholdAbsolute, ThresholdValue: "100",
		Name: &name, Severity: &severity, MessageDay: &day, AppKey: &appKey,
	})
	if err != nil {
		t.Fatal(err)
	}
	g := (*got)[0]
	if g.Body["name"] != name || g.Body["severity"] != severity || g.Body["messageDay"] != day || g.Body["appKey"] != appKey {
		t.Errorf("body = %v, want the name, severity, message day and channel kind", g.Body)
	}
	m := preview.Message
	if m == nil || m.Day != day || m.AppKey != "slack" || m.Subject != "Cost Alert: Any service up" || len(m.Lines) != 3 ||
		m.LinkLabel != "View report" || m.ReportPath == nil || *m.ReportPath != "/cost-reports/new?ws=ws_1" {
		t.Fatalf("message = %+v, want the day's Slack message", m)
	}
}

func TestPreviewCostAlertWithNoNotifyingDayHasNoMessageAndSendsNoMessageFields(t *testing.T) {
	c, got := testClient(t, stub{200, `{"currency":"USD","startDate":"2026-10-12","endDate":"2026-10-12",
		"firingDays":0,"notifications":0,"groupsLeftOut":false,"message":null,
		"days":[{"date":"2026-10-12","actual":"10.00000000","breached":false,"notifies":false,"suppressed":false}]}`})

	preview, err := c.PreviewCostAlert(context.Background(), &PreviewCostAlertInput{
		WorkspaceID: "ws_1", ThresholdType: CostAlertThresholdAbsolute, ThresholdValue: "100",
	})
	if err != nil {
		t.Fatal(err)
	}
	if preview.Message != nil {
		t.Errorf("message = %+v, want none", preview.Message)
	}
	for _, field := range []string{"name", "severity", "messageDay", "appKey"} {
		if _, sent := (*got)[0].Body[field]; sent {
			t.Errorf("%s was sent unset", field)
		}
	}
}

func TestListArchivedCostAlertsAsksForTheArchivedOnesAndTheDefaultListDoesNot(t *testing.T) {
	c, got := testClient(t,
		stub{200, `{"links":{"self":"p1"},"data":[{"id":"cal_1","name":"Old","archivedAt":"2026-12-01T10:00:00Z"}]}`},
		stub{200, `{"links":{"self":"p1"},"data":[{"id":"cal_2","name":"Live"}]}`},
	)

	archived, err := c.ListAllArchivedCostAlerts(context.Background(), "ws_1", 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(archived) != 1 || archived[0].ArchivedAt == nil {
		t.Fatalf("archived = %+v, want the one archived alert with its time", archived)
	}
	wantQuery(t, (*got)[0], "archived", "true")

	if _, err := c.ListCostAlerts(context.Background(), "ws_1", nil); err != nil {
		t.Fatal(err)
	}
	if v, sent := (*got)[1].Query["archived"]; sent {
		t.Errorf("the default list sent archived = %v", v)
	}
}

func TestGetCostAlertReadsItsSavedFilter(t *testing.T) {
	c, _ := testClient(t,
		stub{200, `{"id":"cal_1","name":"Scoped","savedFilterId":"sf_1"}`},
		stub{200, `{"id":"cal_2","name":"Unscoped"}`},
	)

	scoped, err := c.GetCostAlert(context.Background(), "ws_1", "cal_1")
	if err != nil {
		t.Fatal(err)
	}
	if scoped.SavedFilterID == nil || *scoped.SavedFilterID != "sf_1" {
		t.Fatalf("decoded saved filter %v, want sf_1", scoped.SavedFilterID)
	}
	unscoped, err := c.GetCostAlert(context.Background(), "ws_1", "cal_2")
	if err != nil {
		t.Fatal(err)
	}
	if unscoped.SavedFilterID != nil {
		t.Fatalf("decoded saved filter %v, want none", *unscoped.SavedFilterID)
	}
}

func TestGetCostAlertReadsAConditionItsGroupingSeverityAndArchive(t *testing.T) {
	c, _ := testClient(t, stub{200, `{"id":"cal_1","name":"Any service up","thresholdType":"condition",` +
		`"condition":{"rollingDays":7,"weekdays":[],"compare":"shiftDays","shiftDays":7,"direction":"rise","by":"percent","measure":"cost"},` +
		`"groupBy":{"dimension":"ServiceName"},"severity":"critical","archivedAt":"2026-11-20T08:00:00Z","amount":"contracted"}`})

	alert, err := c.GetCostAlert(context.Background(), "ws_1", "cal_1")
	if err != nil {
		t.Fatal(err)
	}
	condition := alert.Condition
	if condition == nil || *condition.RollingDays != 7 || condition.Compare != "shiftDays" || *condition.ShiftDays != 7 ||
		condition.Direction != "rise" || condition.By != "percent" || condition.Measure != "cost" || condition.ToDate != nil {
		t.Fatalf("decoded condition %+v", condition)
	}
	if alert.GroupBy == nil || alert.GroupBy.Dimension != "ServiceName" || alert.GroupBy.Key != nil {
		t.Fatalf("decoded grouping %+v", alert.GroupBy)
	}
	if alert.Severity == nil || *alert.Severity != "critical" || alert.ArchivedAt == nil {
		t.Fatalf("decoded severity %v and archive %v", alert.Severity, alert.ArchivedAt)
	}
	if alert.Amount == nil || *alert.Amount != AmountContracted {
		t.Fatalf("decoded amount %v, want %s", alert.Amount, AmountContracted)
	}
}

func TestGetCostAlertWithoutAnAmountReadsNone(t *testing.T) {
	c, _ := testClient(t, stub{200, `{"id":"cal_1","name":"Spend","thresholdType":"absolute"}`})

	alert, err := c.GetCostAlert(context.Background(), "ws_1", "cal_1")
	if err != nil {
		t.Fatal(err)
	}
	if alert.Amount != nil {
		t.Fatalf("decoded amount %q, want none, which reads effective", *alert.Amount)
	}
	if alert.Blocks != nil {
		t.Fatalf("decoded blocks %+v, want none", alert.Blocks)
	}
}

func TestGetCostAlertReadsItsBlocksInOrder(t *testing.T) {
	c, _ := testClient(t, stub{200, `{"id":"cal_1","name":"Spend","thresholdType":"absolute","blocks":[` +
		`{"kind":"topGroups","limit":10,"groupBy":[{"dimension":"serviceName"}]},` +
		`{"kind":"changes","limit":5,"groupBy":[{"dimension":"region"}],"minAmount":"0","minPercent":"0","direction":"increases","layout":"tree"}]}`})

	alert, err := c.GetCostAlert(context.Background(), "ws_1", "cal_1")
	if err != nil {
		t.Fatal(err)
	}
	if len(alert.Blocks) != 2 || alert.Blocks[0].Kind != "topGroups" || alert.Blocks[1].Kind != "changes" {
		t.Fatalf("decoded blocks %+v, want top groups then changes", alert.Blocks)
	}
	if len(alert.Blocks[0].GroupBy) != 1 || alert.Blocks[0].GroupBy[0].Dimension != "serviceName" {
		t.Fatalf("decoded top groups grouping %+v", alert.Blocks[0].GroupBy)
	}
	if alert.Blocks[1].Direction != "increases" || alert.Blocks[1].Layout != "tree" {
		t.Fatalf("decoded changes direction %q and layout %q", alert.Blocks[1].Direction, alert.Blocks[1].Layout)
	}
}

func TestListCostAlertEventsReadsTheGroupThatCrossed(t *testing.T) {
	c, _ := testClient(t, stub{200, `{"data":[{"id":"cae_1","status":"open","groupValue":"Amazon RDS"},{"id":"cae_2","status":"open"}]}`})

	page, err := c.ListCostAlertEvents(context.Background(), "ws_1", "cal_1", nil)
	if err != nil {
		t.Fatal(err)
	}
	if page.Data[0].GroupValue == nil || *page.Data[0].GroupValue != "Amazon RDS" || page.Data[1].GroupValue != nil {
		t.Fatalf("decoded groups %v and %v", page.Data[0].GroupValue, page.Data[1].GroupValue)
	}
}

func TestArchiveAndRestoreCostAlertAnswerTheAlert(t *testing.T) {
	c, got := testClient(t, stub{200, costAlertJSON}, stub{200, costAlertJSON})

	if _, err := c.ArchiveCostAlert(context.Background(), "ws_1", "cal_1"); err != nil {
		t.Fatal(err)
	}
	wantRequest(t, (*got)[0], "POST", "/v1/cost-alerts/cal_1/archive")
	wantQuery(t, (*got)[0], "workspaceId", "ws_1")

	alert, err := c.RestoreCostAlert(context.Background(), "ws_1", "cal_1")
	if err != nil {
		t.Fatal(err)
	}
	wantRequest(t, (*got)[1], "POST", "/v1/cost-alerts/cal_1/restore")
	if alert.ID != "cal_1" {
		t.Fatalf("decoded %+v", alert)
	}
}

// A duplicate is a create: it carries an Idempotency-Key, so a server error is resent with the same
// key, and it reads the copy back.
func TestDuplicateCostAlertIsResentUnderOneKeyAndReadsTheCopyBack(t *testing.T) {
	var keys []string
	c := retryingClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/cost-alerts/cal_1/duplicate":
			if r.URL.Query().Get("workspaceId") != "ws_1" {
				t.Errorf("workspaceId = %q", r.URL.Query().Get("workspaceId"))
			}
			keys = append(keys, r.Header.Get(idempotencyKeyHeader))
			if len(keys) == 1 {
				w.WriteHeader(http.StatusBadGateway)
				_, _ = io.WriteString(w, `{"status":502,"title":"bad gateway"}`)
				return
			}
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, `{"id":"cal_2","name":"Copy of Spike"}`)
		case r.Method == http.MethodGet && r.URL.Path == "/v1/cost-alerts/cal_2":
			_, _ = io.WriteString(w, costAlertJSON)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		}
	})
	recordSleeps(c)

	if _, err := c.DuplicateCostAlert(context.Background(), "ws_1", "cal_1"); err != nil {
		t.Fatal(err)
	}
	if len(keys) != 2 || keys[0] == "" || keys[0] != keys[1] {
		t.Fatalf("Idempotency-Key per attempt = %q, want one key sent twice", keys)
	}
}

func TestSendCostAlertTestReportsAnAlertWithNoChannel(t *testing.T) {
	c, got := testClient(t, stub{409, `{"code":"conflict","title":"Conflict","status":409}`})

	err := c.SendCostAlertTest(context.Background(), "ws_1", "cal_1")
	wantRequest(t, (*got)[0], "POST", "/v1/cost-alerts/cal_1/test")
	if !IsConflict(err) {
		t.Fatalf("err = %v, want a conflict", err)
	}
}

func TestBulkUpdateCostAlertsSendsOneActionForEveryAlert(t *testing.T) {
	c, got := testClient(t, stub{200, `{"updated":2}`})

	severity := "critical"
	updated, err := c.BulkUpdateCostAlerts(context.Background(), &BulkUpdateCostAlertsInput{
		AlertIDs: []string{"cal_1", "cal_2"}, Action: CostAlertBulkSetSeverity, Severity: &severity,
	})
	if err != nil {
		t.Fatal(err)
	}
	wantRequest(t, (*got)[0], "POST", "/v1/cost-alerts/bulk")
	wantBody(t, (*got)[0], "workspaceId", "ws_default")
	wantBody(t, (*got)[0], "action", "setSeverity")
	wantBody(t, (*got)[0], "severity", "critical")
	if _, ok := (*got)[0].Body["appIds"]; ok {
		t.Error("a severity edit sent appIds")
	}
	if updated.Updated != 2 {
		t.Fatalf("updated = %d", updated.Updated)
	}
}

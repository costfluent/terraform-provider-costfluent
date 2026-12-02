package costfluent

import (
	"context"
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
	for _, key := range []string{"minimumAmount", "filter", "name", "appIds"} {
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
		`"groupBy":{"dimension":"ServiceName"},"severity":"critical","archivedAt":"2026-11-20T08:00:00Z"}`})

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

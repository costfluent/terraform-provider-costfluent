package costfluent

import (
	"context"
	"testing"
	"time"
)

func TestCreateBusinessMetricReadsItBack(t *testing.T) {
	c, got := testClient(t,
		stub{201, `{"id":"bmt_1","name":"Customers"}`},
		stub{200, `{"id":"bmt_1","name":"Customers","unit":"customer","labelColumns":["region"],"createdAt":"2026-09-01T00:00:00Z","rollUp":"average","gapFill":"carryForward"}`},
	)

	m, err := c.CreateBusinessMetric(context.Background(), &CreateBusinessMetricInput{
		Name: "Customers", Unit: "customer", LabelColumns: []string{"region"},
	})
	if err != nil {
		t.Fatal(err)
	}
	wantRequest(t, (*got)[0], "POST", "/v1/business-metrics")
	wantBody(t, (*got)[0], "workspaceId", "ws_default")
	wantBody(t, (*got)[0], "unit", "customer")
	wantRequest(t, (*got)[1], "GET", "/v1/business-metrics/bmt_1")
	if m.Unit != "customer" || len(m.LabelColumns) != 1 || m.LabelColumns[0] != "region" ||
		m.RollUp != "average" || m.GapFill != "carryForward" {
		t.Fatalf("decoded %+v", m)
	}
}

func TestUpdateBusinessMetricIsPutWithOnlyWhatChanges(t *testing.T) {
	c, got := testClient(t, stub{200, `{"id":"bmt_1","name":"Orders","unit":"order","labelColumns":[]}`})

	name := "Orders"
	if _, err := c.UpdateBusinessMetric(context.Background(), "ws_1", "bmt_1", &UpdateBusinessMetricInput{Name: &name}); err != nil {
		t.Fatal(err)
	}
	wantRequest(t, (*got)[0], "PUT", "/v1/business-metrics/bmt_1")
	wantQuery(t, (*got)[0], "workspaceId", "ws_1")
	wantBody(t, (*got)[0], "name", "Orders")
	if _, sent := (*got)[0].Body["unit"]; sent {
		t.Fatalf("an unset unit was sent: %v", (*got)[0].Body)
	}
}

func TestCreateBusinessMetricSendsItsRollUpAndGapFillOnlyWhenSet(t *testing.T) {
	c, got := testClient(t,
		stub{201, `{"id":"bmt_1"}`}, stub{200, `{"id":"bmt_1","rollUp":"average","gapFill":"zero"}`},
		stub{201, `{"id":"bmt_2"}`}, stub{200, `{"id":"bmt_2","rollUp":"sum","gapFill":"none"}`},
	)

	if _, err := c.CreateBusinessMetric(context.Background(), &CreateBusinessMetricInput{
		Name: "Users", Unit: "user", RollUp: "average", GapFill: "zero",
	}); err != nil {
		t.Fatal(err)
	}
	wantBody(t, (*got)[0], "rollUp", "average")
	wantBody(t, (*got)[0], "gapFill", "zero")

	if _, err := c.CreateBusinessMetric(context.Background(), &CreateBusinessMetricInput{Name: "Orders", Unit: "order"}); err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"rollUp", "gapFill"} {
		if _, sent := (*got)[2].Body[field]; sent {
			t.Fatalf("an unset %s was sent: %v", field, (*got)[2].Body)
		}
	}
}

func TestUpdateBusinessMetricSendsItsRollUpAndGapFill(t *testing.T) {
	c, got := testClient(t, stub{200, `{"id":"bmt_1","rollUp":"last","gapFill":"carryForward"}`})

	rollUp, gapFill := "last", "carryForward"
	m, err := c.UpdateBusinessMetric(context.Background(), "ws_1", "bmt_1", &UpdateBusinessMetricInput{RollUp: &rollUp, GapFill: &gapFill})
	if err != nil {
		t.Fatal(err)
	}
	wantBody(t, (*got)[0], "rollUp", "last")
	wantBody(t, (*got)[0], "gapFill", "carryForward")
	if _, sent := (*got)[0].Body["name"]; sent {
		t.Fatalf("an unset name was sent: %v", (*got)[0].Body)
	}
	if m.RollUp != "last" || m.GapFill != "carryForward" {
		t.Fatalf("decoded %+v", m)
	}
}

func TestImportBusinessMetricValuesSendsExactAmounts(t *testing.T) {
	c, got := testClient(t, stub{200, `{"created":1,"updated":0,"unchanged":0}`})

	result, err := c.ImportBusinessMetricValues(context.Background(), "ws_1", "bmt_1", []BusinessMetricValue{
		{Date: "2026-09-01", Amount: "120.5", Labels: map[string]string{"region": "eu"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	wantRequest(t, (*got)[0], "POST", "/v1/business-metrics/bmt_1/values")
	values, ok := (*got)[0].Body["values"].([]any)
	if !ok || len(values) != 1 || values[0].(map[string]any)["amount"] != "120.5" {
		t.Fatalf("sent %v", (*got)[0].Body)
	}
	if result.Created != 1 {
		t.Fatalf("decoded %+v", result)
	}
}

func TestImportBusinessMetricValuesIntoABoundMetricIsAConflict(t *testing.T) {
	c, _ := testClient(t, stub{409, `{"type":"about:blank","title":"Conflict","status":409,"code":"conflict","detail":"This metric is filled from its Shop Datadog source. Remove the source to import values.","errors":[{"code":"BusinessMetric.SourceBound","params":{"connection":"Shop Datadog"}}]}`})

	result, err := c.ImportBusinessMetricValues(context.Background(), "ws_1", "bmt_1", []BusinessMetricValue{
		{Date: "2026-09-01", Amount: "1"},
	})
	if !IsConflict(err) {
		t.Fatalf("want a conflict, got %v", err)
	}
	if result != nil {
		t.Fatalf("decoded a result from a refusal: %+v", result)
	}
}

func TestListBusinessMetricValuesNarrowsByDayAndPage(t *testing.T) {
	c, got := testClient(t, stub{200, `{"data":[{"date":"2026-09-01","amount":"3.00000000","labels":{"region":"eu"}}],"links":{}}`})

	page, err := c.ListBusinessMetricValues(context.Background(), "ws_1", "bmt_1", &BusinessMetricValuesOptions{
		PageOptions: PageOptions{Limit: 500}, StartDate: "2026-09-01", EndDate: "2026-09-30",
	})
	if err != nil {
		t.Fatal(err)
	}
	wantRequest(t, (*got)[0], "GET", "/v1/business-metrics/bmt_1/values")
	wantQuery(t, (*got)[0], "startDate", "2026-09-01")
	wantQuery(t, (*got)[0], "endDate", "2026-09-30")
	for _, gone := range []string{"from", "to"} {
		if _, sent := (*got)[0].Query[gone]; sent {
			t.Errorf("sent %s, which the API no longer reads", gone)
		}
	}
	wantQuery(t, (*got)[0], "limit", "500")
	wantQuery(t, (*got)[0], "workspaceId", "ws_1")
	if len(page.Data) != 1 || page.Data[0].Amount != "3.00000000" || page.Data[0].Labels["region"] != "eu" {
		t.Fatalf("decoded %+v", page)
	}
}

func TestListBusinessMetricValuesByTheHourSendsTheGranularityAndDecodesEachHour(t *testing.T) {
	c, got := testClient(t,
		stub{200, `{"data":[{"date":"2026-09-01","hour":"2026-09-01T14:00:00Z","amount":"6.00000000","labels":{}}],"links":{}}`},
		stub{200, `{"data":[],"links":{}}`},
	)

	page, err := c.ListBusinessMetricValues(context.Background(), "ws_1", "bmt_1", &BusinessMetricValuesOptions{
		StartDate: "2026-09-01", Granularity: "hour",
	})
	if err != nil {
		t.Fatal(err)
	}
	wantQuery(t, (*got)[0], "granularity", "hour")
	want := time.Date(2026, 9, 1, 14, 0, 0, 0, time.UTC)
	if len(page.Data) != 1 || page.Data[0].Hour == nil || !page.Data[0].Hour.Equal(want) {
		t.Fatalf("decoded %+v", page)
	}

	if _, err := c.ListBusinessMetricValues(context.Background(), "ws_1", "bmt_1", &BusinessMetricValuesOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, sent := (*got)[1].Query["granularity"]; sent {
		t.Error("sent a granularity the caller left empty; the API lists days without one")
	}
}

func TestBusinessMetricDecodesItsGranularity(t *testing.T) {
	c, _ := testClient(t, stub{200, `{"id":"bmt_1","name":"Requests","unit":"request","labelColumns":[],"granularity":"hour"}`})

	metric, err := c.GetBusinessMetric(context.Background(), "ws_1", "bmt_1")
	if err != nil {
		t.Fatal(err)
	}
	if metric.Granularity != "hour" {
		t.Fatalf("decoded %+v", metric)
	}
}

func TestListAllBusinessMetricsAndDelete(t *testing.T) {
	c, got := testClient(t,
		stub{200, `{"data":[{"id":"bmt_1","name":"Customers","unit":"customer","labelColumns":[]}],"links":{}}`},
		stub{204, ``},
	)

	all, err := c.ListAllBusinessMetrics(context.Background(), "ws_1", 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 1 || all[0].ID != "bmt_1" {
		t.Fatalf("decoded %+v", all)
	}
	if err := c.DeleteBusinessMetric(context.Background(), "ws_1", "bmt_1"); err != nil {
		t.Fatal(err)
	}
	wantRequest(t, (*got)[1], "DELETE", "/v1/business-metrics/bmt_1")
}

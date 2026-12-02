package costfluent

import (
	"context"
	"errors"
	"testing"
)

func TestGetCostChangeReadsEachCurrencysComponents(t *testing.T) {
	c, got := testClient(t, stub{200, `{"workspaceId":"wsp_1","dimension":"account","month":"2026-10",
		"currentStart":"2026-10-01","currentEndExclusive":"2026-11-01","previousStart":"2026-08-31","previousEndExclusive":"2026-10-01",
		"costBasis":"ActualCost","currencies":[{"billingCurrency":"USD","currentTotal":"130.00000000","previousTotal":"100.00000000",
		"totalChange":"30.00000000","residual":"-2.00000000","residualComponentCount":4,"components":[
		{"value":"111111111111","currentCost":"32.00000000","previousCost":"0.00000000","change":"32.00000000","kind":"added",
		 "startDay":"2026-10-12","runRate":{"projectedPeriodCost":"49.60000000","lowerBound":"40.00000000","upperBound":"60.00000000",
		 "observedDays":20,"periodDays":31,"method":"dailyMean"}},
		{"value":"222222222222","currentCost":"98.00000000","previousCost":"100.00000000","change":"-2.00000000","kind":"decreased",
		 "startDay":null,"runRate":null}]}]}`})

	topN := 0
	change, err := c.GetCostChange(context.Background(), "ws_1", "2026-10", &CostChangeOptions{
		Dimension: CostChangeDimensionAccount, TopN: &topN,
	})
	if err != nil {
		t.Fatal(err)
	}
	g := (*got)[0]
	wantRequest(t, g, "GET", "/v1/costs/change")
	wantQuery(t, g, "workspaceId", "ws_1")
	wantQuery(t, g, "month", "2026-10")
	wantQuery(t, g, "dimension", "account")
	// Zero ranks no component and puts the whole change in the residual, so it is sent, not dropped.
	wantQuery(t, g, "topN", "0")
	if change.WorkspaceID != "wsp_1" || change.Dimension != CostChangeDimensionAccount || change.Month != "2026-10" ||
		change.CurrentEndExclusive != "2026-11-01" || change.PreviousStart != "2026-08-31" || change.CostBasis != "ActualCost" ||
		len(change.Currencies) != 1 {
		t.Fatalf("decoded %+v", change)
	}
	usd := change.Currencies[0]
	if usd.BillingCurrency != "USD" || usd.TotalChange != "30.00000000" || usd.Residual != "-2.00000000" ||
		usd.ResidualComponentCount != 4 || len(usd.Components) != 2 {
		t.Fatalf("decoded currency %+v", usd)
	}
	added, decreased := usd.Components[0], usd.Components[1]
	if added.Kind != CostChangeKindAdded || added.StartDay == nil || *added.StartDay != "2026-10-12" || added.RunRate == nil ||
		added.RunRate.ProjectedPeriodCost != "49.60000000" || added.RunRate.ObservedDays != 20 || added.RunRate.Method != "dailyMean" {
		t.Fatalf("decoded added component %+v", added)
	}
	if decreased.Kind != CostChangeKindDecreased || decreased.StartDay != nil || decreased.RunRate != nil || decreased.Change != "-2.00000000" {
		t.Fatalf("decoded decreased component %+v", decreased)
	}
}

// Without options the API's own defaults hold: by service, ten components ranked.
func TestGetCostChangeSendsOnlyTheMonthUnlessToldOtherwise(t *testing.T) {
	c, got := testClient(t, stub{200, `{"workspaceId":"wsp_1","dimension":"service","month":"2026-10","currentStart":"2026-10-01",
		"currentEndExclusive":"2026-11-01","previousStart":"2026-08-31","previousEndExclusive":"2026-10-01","costBasis":"ActualCost","currencies":[]}`})

	if _, err := c.GetCostChange(context.Background(), "", "2026-10", nil); err != nil {
		t.Fatal(err)
	}
	g := (*got)[0]
	wantQuery(t, g, "workspaceId", "ws_default")
	for _, key := range []string{"dimension", "topN"} {
		if v, sent := g.Query[key]; sent {
			t.Errorf("sent %s = %v without being asked", key, v)
		}
	}
}

func TestListCostMoversReadsBothDimensions(t *testing.T) {
	c, got := testClient(t, stub{200, `{"currentStart":"2026-10-01","currentEnd":"2026-10-30","previousStart":"2026-09-01",
		"previousEnd":"2026-09-30","currency":"EUR","services":[{"value":"AmazonEC2","currentCost":"120.00000000",
		"previousCost":"100.00000000","change":"20.00000000","changePercent":20}],
		"accounts":[{"value":"111111111111","currentCost":"15.00000000","previousCost":"0.00000000","change":"15.00000000","changePercent":null}],
		"historyFloor":null,"unconverted":[{"currency":"TWD","amount":"200.00000000"}]}`})

	movers, err := c.ListCostMovers(context.Background(), "ws_1", &CostMoversOptions{
		DateInterval: "custom", StartDate: "2026-10-01", EndDate: "2026-10-30", Limit: 3,
	})
	if err != nil {
		t.Fatal(err)
	}
	g := (*got)[0]
	wantRequest(t, g, "GET", "/v1/costs/change/movers")
	wantQuery(t, g, "workspaceId", "ws_1")
	wantQuery(t, g, "dateInterval", "custom")
	wantQuery(t, g, "startDate", "2026-10-01")
	wantQuery(t, g, "endDate", "2026-10-30")
	wantQuery(t, g, "limit", "3")
	if movers.CurrentEnd != "2026-10-30" || movers.PreviousStart != "2026-09-01" || movers.Currency == nil || *movers.Currency != "EUR" ||
		movers.HistoryFloor != nil || len(movers.Unconverted) != 1 || movers.Unconverted[0].Amount != "200.00000000" {
		t.Fatalf("decoded %+v", movers)
	}
	if len(movers.Services) != 1 || movers.Services[0].Value != "AmazonEC2" || movers.Services[0].Change != "20.00000000" ||
		movers.Services[0].ChangePercent == nil || *movers.Services[0].ChangePercent != 20 {
		t.Fatalf("decoded services %+v", movers.Services)
	}
	// A value with no cost before has no percent, never a zero one.
	if len(movers.Accounts) != 1 || movers.Accounts[0].ChangePercent != nil {
		t.Fatalf("decoded accounts %+v", movers.Accounts)
	}
}

// Without options the API's window and limit hold; conversion off over several currencies names no
// mover and no currency.
func TestListCostMoversWithoutOptionsKeepsTheAPIsWindow(t *testing.T) {
	c, got := testClient(t, stub{200, `{"currentStart":"2026-10-01","currentEnd":"2026-10-30","previousStart":"2026-09-01",
		"previousEnd":"2026-09-30","currency":null,"services":[],"accounts":[],"historyFloor":"2026-09-15","unconverted":[]}`})

	movers, err := c.ListCostMovers(context.Background(), "", nil)
	if err != nil {
		t.Fatal(err)
	}
	g := (*got)[0]
	wantQuery(t, g, "workspaceId", "ws_default")
	for _, key := range []string{"dateInterval", "startDate", "endDate", "limit"} {
		if v, sent := g.Query[key]; sent {
			t.Errorf("sent %s = %v without being asked", key, v)
		}
	}
	if movers.Currency != nil || movers.HistoryFloor == nil || *movers.HistoryFloor != "2026-09-15" {
		t.Fatalf("decoded %+v", movers)
	}
}

func TestCostChangeDimensionsMatchTheContract(t *testing.T) {
	wantContractValues(t, "CostChangeDimension", CostChangeDimensions())
}

func TestCostChangeKindsMatchTheContract(t *testing.T) {
	wantContractValues(t, "CostChangeKind", CostChangeKinds())
}

func TestGetCostChangeTreeSendsTheDefinitionAndDecodesTheNodes(t *testing.T) {
	c, got := testClient(t, stub{200, `{"workspaceId":"ws_1","currentStart":"2026-09-01","currentEnd":"2026-09-30",
		"previousStart":"2026-08-02","previousEnd":"2026-08-31","currency":"EUR","nodes":[
		{"direction":"increases","depth":1,"path":[{"dimension":"ServiceName","value":"Amazon RDS","name":null}],
		 "cost":"400.00000000","previousCost":"100.00000000","change":"300.00000000","changePercent":300},
		{"direction":"increases","depth":2,"path":[{"dimension":"ServiceName","value":"Amazon RDS","name":null},
		 {"dimension":"SubAccount","value":"111111111111","name":"Payments"}],
		 "cost":"400.00000000","previousCost":"0.00000000","change":"400.00000000","changePercent":null}],
		"unconverted":[],"historyFloor":null,"truncated":true}`})
	amortize := false

	tree, err := c.GetCostChangeTree(context.Background(), CostChangeTreeParams{
		WorkspaceID: "ws_1", StartDate: "2026-09-01", EndDate: "2026-09-30", Compare: "samePeriodLastYear",
		Filter: "costs.provider = 'aws'", GroupBy: []string{"serviceName", "subAccount"}, Limit: 20,
		MinAmount: "50", MinPercent: "10", Direction: "increases", Layout: "table", Amortize: &amortize,
	})
	if err != nil {
		t.Fatal(err)
	}
	g := (*got)[0]
	wantRequest(t, g, "GET", "/v1/costs/change-tree")
	wantQuery(t, g, "workspaceId", "ws_1")
	wantQuery(t, g, "startDate", "2026-09-01")
	wantQuery(t, g, "endDate", "2026-09-30")
	wantQuery(t, g, "compare", "samePeriodLastYear")
	wantQuery(t, g, "filter", "costs.provider = 'aws'")
	wantQuery(t, g, "limit", "20")
	wantQuery(t, g, "minAmount", "50")
	wantQuery(t, g, "minPercent", "10")
	wantQuery(t, g, "direction", "increases")
	wantQuery(t, g, "layout", "table")
	wantQuery(t, g, "amortize", "false")
	if slots := g.Query["groupBy"]; len(slots) != 2 || slots[0] != "serviceName" || slots[1] != "subAccount" {
		t.Errorf("groupBy = %v, want both slots in order", slots)
	}
	if tree.CurrentStart != "2026-09-01" || tree.PreviousEnd != "2026-08-31" || tree.Currency == nil || *tree.Currency != "EUR" ||
		!tree.Truncated || len(tree.Nodes) != 2 {
		t.Fatalf("decoded %+v", tree)
	}
	root, child := tree.Nodes[0], tree.Nodes[1]
	if root.Direction != "increases" || root.Depth != 1 || root.Change != "300.00000000" || root.ChangePercent == nil ||
		*root.ChangePercent != 300 || len(root.Path) != 1 || root.Path[0].Value != "Amazon RDS" || root.Path[0].Name != nil {
		t.Fatalf("decoded root %+v", root)
	}
	// A value with no cost before has no percent, never a zero one; a named account carries its name.
	if child.ChangePercent != nil || len(child.Path) != 2 || child.Path[1].Name == nil || *child.Path[1].Name != "Payments" {
		t.Fatalf("decoded child %+v", child)
	}
}

// A saved report is read as saved: only its id, the grouping and the client's default workspace
// are sent, and nothing of a definition.
func TestGetCostChangeTreeOfASavedReportSendsNoDefinition(t *testing.T) {
	c, got := testClient(t, stub{200, `{"workspaceId":"ws_default","currentStart":"2026-09-01","currentEnd":"2026-09-30",
		"previousStart":"2026-08-02","previousEnd":"2026-08-31","currency":null,"nodes":[],"unconverted":[],
		"historyFloor":"2026-06-01","truncated":false}`})

	tree, err := c.GetCostChangeTree(context.Background(), CostChangeTreeParams{CostReportID: "rpt_1", GroupBy: []string{"tag:team"}})
	if err != nil {
		t.Fatal(err)
	}
	g := (*got)[0]
	wantQuery(t, g, "workspaceId", "ws_default")
	wantQuery(t, g, "costReportId", "rpt_1")
	wantQuery(t, g, "groupBy", "tag:team")
	for _, key := range []string{"startDate", "endDate", "compare", "comparisonStartDate", "comparisonEndDate", "filter",
		"limit", "minAmount", "minPercent", "direction", "layout", "includeCredits", "includeRefunds", "includeTax", "amortize"} {
		if v, sent := g.Query[key]; sent {
			t.Errorf("sent %s = %v without being asked", key, v)
		}
	}
	if tree.Currency != nil || tree.HistoryFloor == nil || *tree.HistoryFloor != "2026-06-01" || len(tree.Nodes) != 0 {
		t.Fatalf("decoded %+v", tree)
	}
}

func TestGetCostChangeTreePlanRefusalIsAnAPIError(t *testing.T) {
	c, _ := testClient(t, stub{422, `{"type":"about:blank","title":"Plan upgrade required","status":422,"code":"plan_upgrade_required"}`})

	_, err := c.GetCostChangeTree(context.Background(), CostChangeTreeParams{StartDate: "2026-09-01", EndDate: "2026-09-30", GroupBy: []string{"serviceName"}})

	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.StatusCode != 422 || apiErr.Code != "plan_upgrade_required" {
		t.Fatalf("err = %v, want a 422 APIError plan_upgrade_required", err)
	}
}

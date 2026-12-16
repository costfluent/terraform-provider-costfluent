package costfluent

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestQueryCostData(t *testing.T) {
	c, got := testClient(t, stub{200, `{"links":{"self":"s"},"data":[{"date":"2026-09-01","cost":"12.50000000","listCost":"14.00000000",
		"amortizedCost":"12.50000000","currency":"EUR","dimensions":{"ServiceName":"EC2","Tag:team":"payments"}}],
		"meta":{"startDate":"2026-09-01","endDate":"2026-09-30","granularity":"day","totalRecords":1,
		"totalCost":"12.50000000","currency":"EUR","presentation":{"totalsByCurrency":[{"currency":"EUR","amount":"12.50000000"}]},
		"dataThrough":"2026-09-29","settledThrough":"2026-09-28",
		"billedThrough":[{"providerId":"prv_h","providerName":"Hetzner","providerKey":"custom","billedThrough":"2026-08-31"},
			{"providerId":"prv_i","providerName":"IONOS","providerKey":"ionos","billedThrough":null}],
		"dataVersion":"3f2a9c0d1e4b5a68","includesSampleData":true}}`})

	credits, team := true, "team"
	resp, err := c.QueryCostData(context.Background(), &CostDataQuery{
		CostFilterOptions: CostFilterOptions{
			StartDate: "2026-09-01", EndDate: "2026-09-30",
			CloudAccountIDs: []string{"a", "b"}, IncludeCredits: &credits,
		},
		Granularity: GranularityDay,
		GroupBy:     []Grouping{{Dimension: "ServiceName"}, {Dimension: "Tag", Key: &team}},
	})
	if err != nil {
		t.Fatal(err)
	}
	g := (*got)[0]
	wantRequest(t, g, "GET", "/v1/costs")
	wantQuery(t, g, "startDate", "2026-09-01")
	wantQuery(t, g, "granularity", "day")
	wantQuery(t, g, "workspaceId", "ws_default")
	if gb := g.Query["groupBy"]; len(gb) != 2 || gb[0] != "ServiceName" || gb[1] != "Tag:team" {
		t.Errorf("groupBy %v, want one repeated parameter per slot in order", gb)
	}
	wantQuery(t, g, "includeCredits", "true")
	if len(g.Query["cloudAccountIds"]) != 2 {
		t.Errorf("cloudAccountIds %v", g.Query["cloudAccountIds"])
	}
	if _, sent := g.Query["amortize"]; sent {
		t.Error("sent amortize although it was left to the API default")
	}
	if resp.Data[0].Dimensions["ServiceName"] != "EC2" || resp.Data[0].Dimensions["Tag:team"] != "payments" || !resp.Meta.TotalCost.Equal("12.5") ||
		resp.Meta.Presentation.TotalsByCurrency[0].Amount != "12.50000000" || resp.Data[0].ListCost != "14.00000000" || resp.Meta.Granularity != GranularityDay {
		t.Fatalf("decoded %+v", resp)
	}
	if _, sent := g.Query["measure"]; sent {
		t.Error("sent measure although the query reads cost")
	}
	if _, sent := g.Query["dataVersion"]; sent {
		t.Error("sent dataVersion although the query set none")
	}
	if !resp.Meta.IncludesSampleData {
		t.Error("meta includesSampleData not decoded")
	}
	if resp.Meta.DataVersion != "3f2a9c0d1e4b5a68" {
		t.Errorf("meta dataVersion %q", resp.Meta.DataVersion)
	}
	if resp.Meta.SettledThrough == nil || *resp.Meta.SettledThrough != "2026-09-28" {
		t.Errorf("meta settledThrough %v, want 2026-09-28", resp.Meta.SettledThrough)
	}
	if b := resp.Meta.BilledThrough; len(b) != 2 || b[0].ProviderID != "prv_h" || b[0].ProviderName != "Hetzner" ||
		b[0].ProviderKey != "custom" || b[0].BilledThrough == nil || *b[0].BilledThrough != "2026-08-31" ||
		b[1].ProviderKey != "ionos" || b[1].BilledThrough != nil {
		t.Errorf("meta billedThrough %+v, want Hetzner through 2026-08-31 and IONOS before its first bill", b)
	}
}

func TestQueryCostDataSendsTheDataVersion(t *testing.T) {
	c, got := testClient(t, stub{200, `{"links":{"self":"s"},"data":[],
		"meta":{"startDate":"2026-09-01","endDate":"2026-09-30","granularity":"day","totalRecords":0,
		"totalCost":"0","currency":"EUR","dataVersion":"3f2a9c0d1e4b5a68"}}`})

	_, err := c.QueryCostData(context.Background(), &CostDataQuery{
		CostFilterOptions: CostFilterOptions{StartDate: "2026-09-01", EndDate: "2026-09-30"},
		DataVersion:       "3f2a9c0d1e4b5a68",
		PageOptions:       PageOptions{Page: 2},
	})
	if err != nil {
		t.Fatal(err)
	}
	wantQuery(t, (*got)[0], "dataVersion", "3f2a9c0d1e4b5a68")
}

func TestQueryCostDataWhoseDataChangedIsAConflict(t *testing.T) {
	c, _ := testClient(t, stub{409, `{"status":409,"title":"Conflict","code":"conflict",
		"detail":"The cost data changed since the page whose dataVersion was sent; read the window again from page 1"}`})

	_, err := c.QueryCostData(context.Background(), &CostDataQuery{
		CostFilterOptions: CostFilterOptions{StartDate: "2026-09-01", EndDate: "2026-09-30"},
		DataVersion:       "3f2a9c0d1e4b5a68",
		PageOptions:       PageOptions{Page: 2},
	})
	if !IsConflict(err) {
		t.Fatalf("err %v, want a conflict", err)
	}
}

func TestQueryCostDataByUsage(t *testing.T) {
	c, got := testClient(t, stub{200, `{"links":{"self":"s"},"data":[{"date":"2026-09-01","cost":"12.50000000","listCost":"14.00000000",
		"amortizedCost":"12.50000000","currency":"EUR","dimensions":{"ServiceName":"EC2"},"quantity":730.5,"unit":"Hours"}],
		"meta":{"startDate":"2026-09-01","endDate":"2026-09-30","granularity":"day","measure":"usage","totalRecords":1,
		"totalCost":"12.50000000","currency":"EUR"}}`})

	resp, err := c.QueryCostData(context.Background(), &CostDataQuery{
		CostFilterOptions: CostFilterOptions{StartDate: "2026-09-01", EndDate: "2026-09-30"},
		GroupBy:           []Grouping{{Dimension: "ServiceName"}},
		Measure:           MeasureUsage,
	})
	if err != nil {
		t.Fatal(err)
	}
	wantQuery(t, (*got)[0], "measure", "usage")
	row := resp.Data[0]
	if row.Quantity == nil || *row.Quantity != 730.5 || row.Unit == nil || *row.Unit != "Hours" || resp.Meta.Measure != MeasureUsage {
		t.Fatalf("decoded %+v", resp)
	}
}

func TestQueryCostDataByNormalizedUsage(t *testing.T) {
	c, got := testClient(t, stub{200, `{"links":{"self":"s"},"data":[{"date":"2026-09-01","cost":"0.00000000",
		"currency":"EUR","dimensions":{"MachineFamily":"m5"},"quantity":80,"unit":"normalized units"}],
		"meta":{"startDate":"2026-09-01","endDate":"2026-09-01","granularity":"day","measure":"normalizedUsage","totalRecords":1,
		"currency":"EUR"}}`})

	resp, err := c.QueryCostData(context.Background(), &CostDataQuery{
		CostFilterOptions: CostFilterOptions{StartDate: "2026-09-01", EndDate: "2026-09-01"},
		GroupBy:           []Grouping{{Dimension: "MachineFamily"}},
		Measure:           MeasureNormalizedUsage,
	})
	if err != nil {
		t.Fatal(err)
	}
	wantQuery(t, (*got)[0], "measure", "normalizedUsage")
	row := resp.Data[0]
	if row.Quantity == nil || *row.Quantity != 80 || row.Unit == nil || *row.Unit != "normalized units" ||
		resp.Meta.Measure != MeasureNormalizedUsage {
		t.Fatalf("decoded %+v", resp)
	}
}

func TestGetCostSummary(t *testing.T) {
	c, got := testClient(t, stub{200, `{"totalCost":"100.00000000","currency":"EUR","costChangePercent":-5,
		"topServices":[{"serviceName":"EC2","cost":"60.00000000","percentage":60}],
		"byProvider":[{"providerId":"prv_1","providerName":"AWS","providerKey":"aws","cost":"100.00000000"}],
		"dataThrough":"2026-09-20","settledThrough":"2026-09-19","comparedThrough":"2026-09-19","includesSampleData":true,
		"billedThrough":[{"providerId":"prv_h","providerName":"Hetzner","providerKey":"custom","billedThrough":"2026-08-31"}]}`})

	summary, err := c.GetCostSummary(context.Background(), &CostFilterOptions{StartDate: "2026-09-01", EndDate: "2026-09-30"})
	if err != nil {
		t.Fatal(err)
	}
	wantRequest(t, (*got)[0], "GET", "/v1/costs/summary")
	wantQuery(t, (*got)[0], "endDate", "2026-09-30")
	if !summary.TotalCost.Equal("100") || summary.ByProvider[0].ProviderID != "prv_1" || summary.TopServices[0].Percentage != 60 ||
		summary.DataThrough == nil || *summary.DataThrough != "2026-09-20" || !summary.IncludesSampleData ||
		summary.SettledThrough == nil || *summary.SettledThrough != "2026-09-19" ||
		summary.ComparedThrough == nil || *summary.ComparedThrough != "2026-09-19" ||
		len(summary.BilledThrough) != 1 || summary.BilledThrough[0].BilledThrough == nil || *summary.BilledThrough[0].BilledThrough != "2026-08-31" {
		t.Fatalf("decoded %+v", summary)
	}
}

// A named window is sent alone, as the API takes it, and the response's resolved dates, range and
// zone decode on both reads.
func TestCostReadsByDateIntervalSendItWithoutDatesAndDecodeTheWindow(t *testing.T) {
	c, got := testClient(t,
		stub{200, `{"links":{"self":"s"},"data":[],"meta":{"startDate":"2026-02-01","endDate":"2026-02-28",
			"dateInterval":"lastMonth","timeZone":"Pacific/Auckland","granularity":"day","totalRecords":0,"dataVersion":"3f2a9c0d1e4b5a68"}}`},
		stub{200, `{"startDate":"2026-02-01","endDate":"2026-02-28","dateInterval":"lastMonth","timeZone":"Pacific/Auckland",
			"topServices":[],"byProvider":[]}`})

	window := CostFilterOptions{DateInterval: "lastMonth"}
	data, err := c.QueryCostData(context.Background(), &CostDataQuery{CostFilterOptions: window})
	if err != nil {
		t.Fatal(err)
	}
	summary, err := c.GetCostSummary(context.Background(), &window)
	if err != nil {
		t.Fatal(err)
	}

	for _, g := range *got {
		wantQuery(t, g, "dateInterval", "lastMonth")
		for _, date := range []string{"startDate", "endDate"} {
			if _, sent := g.Query[date]; sent {
				t.Errorf("%s %s sent %s beside dateInterval", g.Method, g.Path, date)
			}
		}
	}
	if m := data.Meta; m.StartDate != "2026-02-01" || m.EndDate != "2026-02-28" || m.DateInterval == nil || *m.DateInterval != "lastMonth" ||
		m.TimeZone != "Pacific/Auckland" {
		t.Errorf("meta %+v", m)
	}
	if summary.StartDate != "2026-02-01" || summary.EndDate != "2026-02-28" || summary.DateInterval == nil ||
		*summary.DateInterval != "lastMonth" || summary.TimeZone != "Pacific/Auckland" {
		t.Errorf("summary %+v", summary)
	}
}

// A read with dates sends no dateInterval, and its answer names none.
func TestCostReadsByDatesSendNoDateInterval(t *testing.T) {
	c, got := testClient(t, stub{200, `{"startDate":"2026-09-01","endDate":"2026-09-30","timeZone":"UTC","topServices":[],"byProvider":[]}`})

	summary, err := c.GetCostSummary(context.Background(), &CostFilterOptions{StartDate: "2026-09-01", EndDate: "2026-09-30"})
	if err != nil {
		t.Fatal(err)
	}
	if _, sent := (*got)[0].Query["dateInterval"]; sent {
		t.Error("sent dateInterval although the window is dates")
	}
	if summary.DateInterval != nil || summary.TimeZone != "UTC" {
		t.Errorf("summary %+v", summary)
	}
}

// Cost data is a bulk read: without a limit the query asks for the API's largest page, so a client
// pages through a window in as few rate-limited calls as it can.
func TestQueryCostDataAsksForTheLargestPageUnlessToldOtherwise(t *testing.T) {
	c, got := testClient(t,
		stub{200, `{"links":{"self":"s"},"data":[],"meta":{}}`},
		stub{200, `{"links":{"self":"s"},"data":[],"meta":{}}`})

	if _, err := c.QueryCostData(context.Background(), &CostDataQuery{CostFilterOptions: CostFilterOptions{StartDate: "2026-09-01", EndDate: "2026-09-30"}}); err != nil {
		t.Fatal(err)
	}
	wantQuery(t, (*got)[0], "limit", "5000")

	if _, err := c.QueryCostData(context.Background(), &CostDataQuery{
		CostFilterOptions: CostFilterOptions{StartDate: "2026-09-01", EndDate: "2026-09-30"},
		PageOptions:       PageOptions{Page: 2, Limit: 50},
	}); err != nil {
		t.Fatal(err)
	}
	wantQuery(t, (*got)[1], "limit", "50")
	wantQuery(t, (*got)[1], "page", "2")
}

// The API sends costChangePercent as null when the previous window was not compared, and currency
// as null when the window mixes currencies. Decoded and written again they must stay null rather
// than read as no change or an empty currency, and a zero change must stay 0.
func TestCostSummaryFiguresTheAPISendsAsNullStayNull(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		want       []string
	}{
		{"not compared, mixed currencies", `"currency":null,"costChange":null,"costChangePercent":null`,
			[]string{`"currency":null`, `"costChangePercent":null`}},
		{"no change", `"currency":"EUR","costChange":"0.00000000","costChangePercent":0`,
			[]string{`"currency":"EUR"`, `"costChangePercent":0`}},
		{"a change", `"currency":"USD","costChange":"-5.00000000","costChangePercent":-5`,
			[]string{`"currency":"USD"`, `"costChangePercent":-5`}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := testClient(t, stub{200, `{"totalCost":"100.00000000",` + tc.body + `}`})
			summary, err := c.GetCostSummary(context.Background(), &CostFilterOptions{StartDate: "2026-09-01", EndDate: "2026-09-30"})
			if err != nil {
				t.Fatal(err)
			}
			out, err := json.Marshal(summary)
			if err != nil {
				t.Fatal(err)
			}
			for _, w := range tc.want {
				if !strings.Contains(string(out), w) {
					t.Errorf("written as %s, want %s", out, w)
				}
			}
		})
	}
}

// With conversion off over several currencies the summary has no currency of its own, so each
// connection entry names its billing currency and a connection billed in two has an entry for each;
// otherwise an entry's currency stays null, decoded and written again.
func TestCostSummaryConnectionsCarryTheirCurrencyWhenMixed(t *testing.T) {
	c, _ := testClient(t,
		stub{200, `{"totalCost":null,"currency":null,"byProvider":[
			{"providerId":"prv_1","providerName":"AWS","providerKey":"aws","currency":"EUR","cost":"300.00000000"},
			{"providerId":"prv_1","providerName":"AWS","providerKey":"aws","currency":"USD","cost":"150.00000000"}]}`},
		stub{200, `{"totalCost":"100.00000000","currency":"EUR","byProvider":[
			{"providerId":"prv_1","providerName":"AWS","providerKey":"aws","currency":null,"cost":"100.00000000"}]}`},
	)
	window := CostFilterOptions{StartDate: "2026-09-01", EndDate: "2026-09-30"}

	mixed, err := c.GetCostSummary(context.Background(), &window)
	if err != nil {
		t.Fatal(err)
	}
	if len(mixed.ByProvider) != 2 {
		t.Fatalf("decoded %d entries, want 2", len(mixed.ByProvider))
	}
	for i, want := range []struct{ currency, cost string }{{"EUR", "300"}, {"USD", "150"}} {
		entry := mixed.ByProvider[i]
		if entry.ProviderID != "prv_1" || entry.Currency == nil || *entry.Currency != want.currency || !entry.Cost.Equal(Decimal(want.cost)) {
			t.Errorf("entry %d decoded %+v, want prv_1 %s %s", i, entry, want.currency, want.cost)
		}
	}

	plain, err := c.GetCostSummary(context.Background(), &window)
	if err != nil {
		t.Fatal(err)
	}
	if plain.ByProvider[0].Currency != nil {
		t.Errorf("entry currency %q, want nil", *plain.ByProvider[0].Currency)
	}
	out, err := json.Marshal(plain.ByProvider[0])
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), `"currency":null`) {
		t.Errorf("written as %s, want \"currency\":null", out)
	}
}

// A page of cost data over several currencies with conversion off has no total and no currency of
// its own; the totals are in presentation.totalsByCurrency. Decoded and written again, as the MCP
// server does, the two must be left out rather than written as an empty amount and currency, and a
// page in one currency keeps both.
func TestCostDataMetaFiguresTheAPISendsAsNullAreLeftOut(t *testing.T) {
	const totals = `"totalsByCurrency":[{"currency":"EUR","amount":"10.00000000"},{"currency":"USD","amount":"15.00000000"}]`
	for _, tc := range []struct {
		name, figures string
		// want maps each of the meta's own keys to the JSON it is written as, "" for left out.
		want map[string]string
	}{
		{"mixed currencies", `"totalCost":null,"currency":null`, map[string]string{"totalCost": "", "currency": ""}},
		{"one currency", `"totalCost":"25.00000000","currency":"USD"`,
			map[string]string{"totalCost": `"25.00000000"`, "currency": `"USD"`}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := testClient(t, stub{200, `{"links":{"self":"s"},"data":[],"meta":{"startDate":"2026-09-01","endDate":"2026-09-30",
				"granularity":"day","totalRecords":0,` + tc.figures + `,"presentation":{` + totals + `},"dataVersion":"v1"}}`})
			resp, err := c.QueryCostData(context.Background(), &CostDataQuery{
				CostFilterOptions: CostFilterOptions{StartDate: "2026-09-01", EndDate: "2026-09-30"},
			})
			if err != nil {
				t.Fatal(err)
			}
			out, err := json.Marshal(resp.Meta)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(out), totals) {
				t.Errorf("written as %s, want %s", out, totals)
			}
			var meta map[string]json.RawMessage
			if err := json.Unmarshal(out, &meta); err != nil {
				t.Fatal(err)
			}
			for key, want := range tc.want {
				if got := string(meta[key]); got != want {
					t.Errorf("%s written as %q, want %q: %s", key, got, want, out)
				}
			}
		})
	}
}

// A read states how its amortized figures placed commitment discounts, on a page of cost data and
// on a summary alike.
func TestCostReadsStateHowCommitmentDiscountsArePlaced(t *testing.T) {
	c, _ := testClient(t,
		stub{200, `{"links":{"self":"s"},"data":[],"meta":{"startDate":"2026-09-01","endDate":"2026-09-30",
			"granularity":"day","totalRecords":0,"totalCost":"0","currency":"USD","commitmentDiscounts":"blended",
			"dataVersion":"3f2a9c0d1e4b5a68"}}`},
		stub{200, `{"totalCost":"100.00000000","currency":"USD","commitmentDiscounts":"asApplied"}`},
	)
	window := CostFilterOptions{StartDate: "2026-09-01", EndDate: "2026-09-30"}

	data, err := c.QueryCostData(context.Background(), &CostDataQuery{CostFilterOptions: window})
	if err != nil {
		t.Fatal(err)
	}
	if data.Meta.CommitmentDiscounts != CommitmentDiscountPlacementBlended {
		t.Errorf("cost data placement %q, want blended", data.Meta.CommitmentDiscounts)
	}

	summary, err := c.GetCostSummary(context.Background(), &window)
	if err != nil {
		t.Fatal(err)
	}
	if summary.CommitmentDiscounts != CommitmentDiscountPlacementAsApplied {
		t.Errorf("summary placement %q, want asApplied", summary.CommitmentDiscounts)
	}
}

// A read states how its figures placed Kubernetes idle capacity, on a page of cost data and on a
// summary alike.
func TestCostReadsStateHowIdleCapacityIsPlaced(t *testing.T) {
	c, _ := testClient(t,
		stub{200, `{"links":{"self":"s"},"data":[],"meta":{"startDate":"2026-09-01","endDate":"2026-09-30",
			"granularity":"day","totalRecords":0,"totalCost":"0","currency":"USD","idleCapacitySpread":"byCluster",
			"dataVersion":"3f2a9c0d1e4b5a68"}}`},
		stub{200, `{"totalCost":"100.00000000","currency":"USD","idleCapacitySpread":"byNode"}`},
	)
	window := CostFilterOptions{StartDate: "2026-09-01", EndDate: "2026-09-30"}

	data, err := c.QueryCostData(context.Background(), &CostDataQuery{CostFilterOptions: window})
	if err != nil {
		t.Fatal(err)
	}
	if data.Meta.IdleCapacitySpread != IdleCapacitySpreadByCluster {
		t.Errorf("cost data spread %q, want byCluster", data.Meta.IdleCapacitySpread)
	}

	summary, err := c.GetCostSummary(context.Background(), &window)
	if err != nil {
		t.Fatal(err)
	}
	if summary.IdleCapacitySpread != IdleCapacitySpreadByNode {
		t.Errorf("summary spread %q, want byNode", summary.IdleCapacitySpread)
	}
}

func TestCommitmentDiscountPlacementsMatchTheContract(t *testing.T) {
	wantContractValues(t, "CommitmentDiscountPlacement", CommitmentDiscountPlacements())
}

func TestMeasuresMatchTheContract(t *testing.T) {
	wantContractValues(t, "CostMeasure", []string{MeasureCost, MeasureUsage, MeasureCount, MeasureNormalizedUsage})
}

func TestGranularitiesMatchTheContract(t *testing.T) {
	wantContractValues(t, "DateBin", []string{
		GranularityDay, GranularityWeek, GranularityMonth, GranularityQuarter, GranularityCumulative, GranularityHour,
	})
}

func TestGetCostForecastReadsEachMonth(t *testing.T) {
	c, got := testClient(t, stub{200, `{"currentMonthActual":"80.00000000","isAvailable":true,"currentMonthForecast":"120.00000000",
		"method":"SeasonalBaseline","currency":"EUR","confidencePercent":80,"generatedAt":"2026-10-15T06:00:00Z",
		"forecast":[{"month":"2026-11","amount":"125.00000000","lowerBound":"110.00000000","upperBound":"140.00000000"}],
		"unconverted":[{"currency":"TWD","amount":"200.00000000"}]}`})

	forecast, err := c.GetCostForecast(context.Background(), "ws_1", &CostForecastOptions{Months: 6})
	if err != nil {
		t.Fatal(err)
	}
	g := (*got)[0]
	wantRequest(t, g, "GET", "/v1/costs/forecast")
	wantQuery(t, g, "workspaceId", "ws_1")
	wantQuery(t, g, "months", "6")
	if !forecast.IsAvailable || forecast.CurrentMonthActual == nil || *forecast.CurrentMonthActual != "80.00000000" ||
		forecast.CurrentMonthForecast == nil || *forecast.CurrentMonthForecast != "120.00000000" ||
		forecast.Method == nil || *forecast.Method != "SeasonalBaseline" || forecast.Currency == nil || *forecast.Currency != "EUR" ||
		forecast.ConfidencePercent == nil || *forecast.ConfidencePercent != 80 || forecast.GeneratedAt == nil ||
		len(forecast.Unconverted) != 1 {
		t.Fatalf("decoded %+v", forecast)
	}
	if len(forecast.Forecast) != 1 || forecast.Forecast[0].Month != "2026-11" || forecast.Forecast[0].Amount != "125.00000000" ||
		forecast.Forecast[0].LowerBound != "110.00000000" || forecast.Forecast[0].UpperBound != "140.00000000" {
		t.Fatalf("decoded months %+v", forecast.Forecast)
	}
}

// With no defensible forecast every projection is null, never a zero, and nil options keep the
// API's three months.
func TestGetCostForecastThatIsNotAvailableProjectsNothing(t *testing.T) {
	c, got := testClient(t, stub{200, `{"currentMonthActual":null,"isAvailable":false,"currentMonthForecast":null,"method":null,
		"currency":null,"confidencePercent":null,"generatedAt":null,"forecast":[],"unconverted":[]}`})

	forecast, err := c.GetCostForecast(context.Background(), "", nil)
	if err != nil {
		t.Fatal(err)
	}
	g := (*got)[0]
	wantQuery(t, g, "workspaceId", "ws_default")
	if v, sent := g.Query["months"]; sent {
		t.Errorf("sent months = %v without being asked", v)
	}
	if forecast.IsAvailable || forecast.CurrentMonthActual != nil || forecast.CurrentMonthForecast != nil ||
		forecast.ConfidencePercent != nil || forecast.GeneratedAt != nil || len(forecast.Forecast) != 0 {
		t.Fatalf("decoded %+v", forecast)
	}
}

func TestListDimensionValuesSendsTheSlotAsCostDataSpellsIt(t *testing.T) {
	c, got := testClient(t, stub{200, `{"workspaceId":"wsp_1","dimension":"Tag:team","currency":"USD",
		"values":[{"value":"platform","name":null,"cost":"90.00000000"},{"value":"data","name":null,"cost":"10.00000000"}],"hasMore":true}`})

	no, yes := false, true
	values, err := c.ListDimensionValues(context.Background(), "ws_1", Grouping{Dimension: "Tag", Key: ptr("team")},
		&DimensionValuesOptions{
			StartDate: "2026-10-01", EndDate: "2026-10-31", Filter: "costs.provider = 'aws'", Search: "pla",
			IncludeCredits: &yes, IncludeRefunds: &yes, IncludeTax: &no, Amortize: &no,
		})
	if err != nil {
		t.Fatal(err)
	}
	g := (*got)[0]
	wantRequest(t, g, "GET", "/v1/costs/dimensions")
	for key, want := range map[string]string{
		"workspaceId": "ws_1", "dimension": "Tag:team", "startDate": "2026-10-01", "endDate": "2026-10-31",
		"filter": "costs.provider = 'aws'", "search": "pla",
		"includeCredits": "true", "includeRefunds": "true", "includeTax": "false", "amortize": "false",
	} {
		wantQuery(t, g, key, want)
	}
	if values.WorkspaceID != "wsp_1" || values.Dimension != "Tag:team" || values.Currency == nil || *values.Currency != "USD" ||
		!values.HasMore || len(values.Values) != 2 || values.Values[0].Value != "platform" || values.Values[0].Name != nil ||
		values.Values[0].Cost == nil || *values.Values[0].Cost != "90.00000000" {
		t.Fatalf("decoded %+v", values)
	}
}

// Only an account carries a name, and with conversion off over several currencies no value carries
// a cost. Nil options send only the slot, so the window is the workspace's last 30 days and the
// money flags the API's defaults.
func TestListDimensionValuesReadsAnAccountsNameAndAMissingCost(t *testing.T) {
	c, got := testClient(t, stub{200, `{"workspaceId":"wsp_1","dimension":"SubAccount","currency":null,
		"values":[{"value":"111111111111","name":"Production","cost":null}],"hasMore":false}`})

	values, err := c.ListDimensionValues(context.Background(), "", Grouping{Dimension: "SubAccount"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	g := (*got)[0]
	wantQuery(t, g, "workspaceId", "ws_default")
	wantQuery(t, g, "dimension", "SubAccount")
	if len(g.Query) != 2 {
		t.Errorf("query %v, want the workspace and the slot alone", g.Query)
	}
	if values.Currency != nil || values.HasMore || len(values.Values) != 1 || values.Values[0].Name == nil ||
		*values.Values[0].Name != "Production" || values.Values[0].Cost != nil {
		t.Fatalf("decoded %+v", values)
	}
}

// An hourly read names each row's UTC hour and the connections whose cost is missing from every hour.
func TestQueryCostDataByTheHourReadsEachHourAndTheConnectionsWithoutHours(t *testing.T) {
	c, got := testClient(t, stub{200, `{"links":{"self":"s"},"data":[{"date":"2026-11-27","hour":"2026-11-27T14:00:00Z",
		"cost":"5.00000000","listCost":"5.00000000","amortizedCost":"5.00000000","currency":"EUR"}],
		"meta":{"startDate":"2026-11-27","endDate":"2026-11-27","granularity":"hour","totalRecords":1,"totalCost":"5.00000000",
		"currency":"EUR","commitmentDiscounts":"asApplied","connectionsWithoutHours":["prv_aws"],"dataVersion":"3f2a9c0d1e4b5a68"}}`})

	resp, err := c.QueryCostData(context.Background(), &CostDataQuery{
		CostFilterOptions: CostFilterOptions{StartDate: "2026-11-27", EndDate: "2026-11-27"},
		Granularity:       GranularityHour,
	})
	if err != nil {
		t.Fatal(err)
	}
	wantQuery(t, (*got)[0], "granularity", "hour")
	if h := resp.Data[0].Hour; h == nil || !h.Equal(time.Date(2026, 11, 27, 14, 0, 0, 0, time.UTC)) {
		t.Errorf("hour %v, want 2026-11-27T14:00:00Z", h)
	}
	if !slices.Equal(resp.Meta.ConnectionsWithoutHours, []string{"prv_aws"}) {
		t.Errorf("connectionsWithoutHours %v, want [prv_aws]", resp.Meta.ConnectionsWithoutHours)
	}
}

func TestQueryCostDataByTheDayHasNoHour(t *testing.T) {
	c, _ := testClient(t, stub{200, `{"links":{"self":"s"},"data":[{"date":"2026-11-27","cost":"5.00000000",
		"listCost":"5.00000000","amortizedCost":"5.00000000","currency":"EUR"}],
		"meta":{"startDate":"2026-11-27","endDate":"2026-11-27","granularity":"day","totalRecords":1,"dataVersion":"3f2a9c0d1e4b5a68"}}`})

	resp, err := c.QueryCostData(context.Background(), &CostDataQuery{
		CostFilterOptions: CostFilterOptions{StartDate: "2026-11-27", EndDate: "2026-11-27"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Data[0].Hour != nil || len(resp.Meta.ConnectionsWithoutHours) != 0 {
		t.Errorf("decoded %+v %+v, want no hour and no connection named", resp.Data[0], resp.Meta)
	}
}

// An amount is sent on both reads as the API names it, and each decodes the amount it summed and
// the providers that state none, a mixed-currency read's without a cost.
func TestCostReadsSendTheAmountAndDecodeWhatItLeavesOut(t *testing.T) {
	c, got := testClient(t,
		stub{200, `{"links":{"self":"s"},"data":[],"meta":{"startDate":"2026-09-01","endDate":"2026-09-30",
			"timeZone":"UTC","granularity":"day","totalRecords":0,"dataVersion":"3f2a9c0d1e4b5a68",
			"amount":"contracted","amountUnstated":[{"provider":"azure","cost":"5.00000000"}]}}`},
		stub{200, `{"startDate":"2026-09-01","endDate":"2026-09-30","timeZone":"UTC","topServices":[],"byProvider":[],
			"amount":"list","amountUnstated":[{"provider":"kubernetes","cost":null}]}`})

	data, err := c.QueryCostData(context.Background(), &CostDataQuery{
		CostFilterOptions: CostFilterOptions{StartDate: "2026-09-01", EndDate: "2026-09-30", Amount: AmountContracted},
	})
	if err != nil {
		t.Fatal(err)
	}
	summary, err := c.GetCostSummary(context.Background(), &CostFilterOptions{
		StartDate: "2026-09-01", EndDate: "2026-09-30", Amount: AmountList,
	})
	if err != nil {
		t.Fatal(err)
	}

	wantQuery(t, (*got)[0], "amount", "contracted")
	wantQuery(t, (*got)[1], "amount", "list")
	if data.Meta.Amount != AmountContracted || len(data.Meta.AmountUnstated) != 1 ||
		data.Meta.AmountUnstated[0].Provider != "azure" || data.Meta.AmountUnstated[0].Cost == nil ||
		!data.Meta.AmountUnstated[0].Cost.Equal("5") {
		t.Fatalf("data meta = %+v", data.Meta)
	}
	if summary.Amount != AmountList || len(summary.AmountUnstated) != 1 || summary.AmountUnstated[0].Cost != nil {
		t.Fatalf("summary = %+v", summary)
	}
}

func TestCostReadsAskForEstimatesAndDecodeThemApart(t *testing.T) {
	c, got := testClient(t,
		stub{200, `{"links":{"self":"s"},"data":[
			{"date":"2026-11-30","cost":"10.00000000","listCost":"10.00000000","amortizedCost":"10.00000000","currency":"EUR","dimensions":{},"estimatedCost":"0"},
			{"date":"2026-12-01","cost":"0","listCost":"0","amortizedCost":"0","currency":"EUR","dimensions":{},"estimatedCost":"3.25000000"}],
			"meta":{"startDate":"2026-11-30","endDate":"2026-12-01","timeZone":"UTC","granularity":"day","totalRecords":2,
			"totalCost":"10.00000000","currency":"EUR","totalEstimatedCost":"3.25000000","dataVersion":"3f2a9c0d1e4b5a68"}}`},
		stub{200, `{"startDate":"2026-11-30","endDate":"2026-12-01","timeZone":"UTC","totalCost":"10.00000000",
			"currency":"EUR","totalEstimatedCost":"3.25000000","topServices":[],"byProvider":[]}`})

	estimates := true
	data, err := c.QueryCostData(context.Background(), &CostDataQuery{
		CostFilterOptions: CostFilterOptions{StartDate: "2026-11-30", EndDate: "2026-12-01", IncludeEstimates: &estimates},
	})
	if err != nil {
		t.Fatal(err)
	}
	summary, err := c.GetCostSummary(context.Background(), &CostFilterOptions{
		StartDate: "2026-11-30", EndDate: "2026-12-01", IncludeEstimates: &estimates,
	})
	if err != nil {
		t.Fatal(err)
	}

	wantQuery(t, (*got)[0], "includeEstimates", "true")
	wantQuery(t, (*got)[1], "includeEstimates", "true")
	billed, estimated := data.Data[0], data.Data[1]
	if billed.EstimatedCost == nil || !billed.EstimatedCost.Equal("0") || !billed.Cost.Equal("10") {
		t.Fatalf("billed row = %+v, want cost 10 and estimate 0", billed)
	}
	if estimated.EstimatedCost == nil || !estimated.EstimatedCost.Equal("3.25") || !estimated.Cost.Equal("0") {
		t.Fatalf("estimated row = %+v, want cost 0 and estimate 3.25", estimated)
	}
	if !data.Meta.TotalCost.Equal("10") || data.Meta.TotalEstimatedCost == nil || !data.Meta.TotalEstimatedCost.Equal("3.25") {
		t.Fatalf("data meta = %+v, want the billed total and the estimate apart", data.Meta)
	}
	if !summary.TotalCost.Equal("10") || summary.TotalEstimatedCost == nil || !summary.TotalEstimatedCost.Equal("3.25") {
		t.Fatalf("summary = %+v, want the billed total and the estimate apart", summary)
	}
}

// Estimates are off unless asked: a read leaving the switch nil sends none and decodes no estimate,
// and one setting it false sends false.
func TestCostReadsWithoutEstimatesSendNoneAndReadNone(t *testing.T) {
	c, got := testClient(t,
		stub{200, `{"links":{"self":"s"},"data":[{"date":"2026-12-01","cost":"10.00000000","listCost":"10.00000000",
			"amortizedCost":"10.00000000","currency":"EUR","dimensions":{}}],
			"meta":{"startDate":"2026-12-01","endDate":"2026-12-01","timeZone":"UTC","granularity":"day","totalRecords":1,
			"totalCost":"10.00000000","currency":"EUR","dataVersion":"3f2a9c0d1e4b5a68"}}`},
		stub{200, `{"startDate":"2026-12-01","endDate":"2026-12-01","timeZone":"UTC","totalCost":"10.00000000"}`})

	data, err := c.QueryCostData(context.Background(), &CostDataQuery{
		CostFilterOptions: CostFilterOptions{StartDate: "2026-12-01", EndDate: "2026-12-01"},
	})
	if err != nil {
		t.Fatal(err)
	}
	off := false
	summary, err := c.GetCostSummary(context.Background(), &CostFilterOptions{
		StartDate: "2026-12-01", EndDate: "2026-12-01", IncludeEstimates: &off,
	})
	if err != nil {
		t.Fatal(err)
	}

	if v, sent := (*got)[0].Query["includeEstimates"]; sent {
		t.Fatalf("sent includeEstimates %v, want none", v)
	}
	wantQuery(t, (*got)[1], "includeEstimates", "false")
	if data.Data[0].EstimatedCost != nil || data.Meta.TotalEstimatedCost != nil || summary.TotalEstimatedCost != nil {
		t.Fatalf("decoded an estimate the API did not send: %+v %+v %+v", data.Data[0], data.Meta, summary)
	}
}

// A read naming no amount sends none, so Amortize alone decides as before.
func TestCostReadsWithoutAnAmountSendNone(t *testing.T) {
	c, got := testClient(t, stub{200, `{"startDate":"2026-09-01","endDate":"2026-09-30","timeZone":"UTC"}`})

	amortize := false
	if _, err := c.GetCostSummary(context.Background(), &CostFilterOptions{
		StartDate: "2026-09-01", EndDate: "2026-09-30", Amortize: &amortize,
	}); err != nil {
		t.Fatal(err)
	}

	wantQuery(t, (*got)[0], "amortize", "false")
	if v, sent := (*got)[0].Query["amount"]; sent {
		t.Fatalf("sent amount %v, want none", v)
	}
}

// A count of a dimension sends it as a grouping slot is spelled, and the answer names it back.
func TestQueryCostDataCountsTheDistinctValuesOfADimension(t *testing.T) {
	c, got := testClient(t, stub{200, `{"links":{"self":"s"},"data":[{"date":"2026-09-01","cost":"0","listCost":"0",
		"amortizedCost":"0","currency":"EUR","dimensions":{"Tag:team":"platform"},"quantity":3}],
		"meta":{"startDate":"2026-09-01","endDate":"2026-09-30","granularity":"day","measure":"count",
		"countOf":{"dimension":"SubAccount","key":null},"totalRecords":1,"dataVersion":"v"}}`},
		stub{200, `{"links":{"self":"s"},"data":[],"meta":{"startDate":"2026-09-01","endDate":"2026-09-30",
		"granularity":"day","measure":"count","totalRecords":0,"dataVersion":"v"}}`})

	resp, err := c.QueryCostData(context.Background(), &CostDataQuery{
		CostFilterOptions: CostFilterOptions{StartDate: "2026-09-01", EndDate: "2026-09-30"},
		GroupBy:           []Grouping{{Dimension: "Tag", Key: ptr("team")}},
		Measure:           MeasureCount,
		CountOf:           &Grouping{Dimension: "SubAccount"},
	})
	if err != nil {
		t.Fatal(err)
	}
	wantQuery(t, (*got)[0], "countOf", "SubAccount")
	if resp.Meta.CountOf == nil || resp.Meta.CountOf.Dimension != "SubAccount" || resp.Meta.CountOf.Key != nil ||
		resp.Data[0].Quantity == nil || *resp.Data[0].Quantity != 3 {
		t.Fatalf("decoded %+v", resp)
	}

	// Resources are counted without one, and the query sends none.
	resp, err = c.QueryCostData(context.Background(), &CostDataQuery{
		CostFilterOptions: CostFilterOptions{StartDate: "2026-09-01", EndDate: "2026-09-30"},
		Measure:           MeasureCount,
	})
	if err != nil {
		t.Fatal(err)
	}
	if v, sent := (*got)[1].Query["countOf"]; sent {
		t.Errorf("countOf sent %v, want none", v)
	}
	if resp.Meta.CountOf != nil {
		t.Errorf("meta.countOf = %+v, want nil", resp.Meta.CountOf)
	}
}

// A tag's key travels with it, as in a grouping slot.
func TestQueryCostDataCountsATagsValues(t *testing.T) {
	c, got := testClient(t, stub{200, `{"links":{"self":"s"},"data":[],"meta":{"startDate":"2026-09-01",
		"endDate":"2026-09-30","granularity":"day","measure":"count","totalRecords":0,"dataVersion":"v"}}`})

	if _, err := c.QueryCostData(context.Background(), &CostDataQuery{
		CostFilterOptions: CostFilterOptions{StartDate: "2026-09-01", EndDate: "2026-09-30"},
		Measure:           MeasureCount,
		CountOf:           &Grouping{Dimension: "Tag", Key: ptr("team")},
	}); err != nil {
		t.Fatal(err)
	}
	wantQuery(t, (*got)[0], "countOf", "Tag:team")
}

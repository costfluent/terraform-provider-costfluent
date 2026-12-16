package costfluent

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestCreateCostReportReadsItBack(t *testing.T) {
	c, got := testClient(t,
		stub{200, `{"id":"rpt_1","title":"Monthly"}`},
		stub{200, `{"id":"rpt_1","title":"Monthly","dateInterval":"thisMonth","chartType":"bar","dateBin":"day",
			"groupBy":[{"dimension":"ServiceName","key":null}],"settings":{"amortize":true}}`},
	)

	report, err := c.CreateCostReport(context.Background(), &CreateCostReportInput{WorkspaceID: "ws_1", Title: "Monthly"})
	if err != nil {
		t.Fatal(err)
	}
	wantRequest(t, (*got)[0], "POST", "/v1/cost-reports")
	wantRequest(t, (*got)[1], "GET", "/v1/cost-reports/rpt_1")
	wantQuery(t, (*got)[1], "workspaceId", "ws_1")
	if _, sent := (*got)[0].Body["groupBy"]; sent {
		t.Error("sent groupBy although it was left to the API default")
	}
	if report.ChartType != "bar" || !report.Settings.Amortize ||
		len(report.GroupBy) != 1 || report.GroupBy[0].Dimension != "ServiceName" || report.GroupBy[0].Key != nil {
		t.Fatalf("decoded %+v", report)
	}
}

func TestCostReportChartAxisIsSentAndRead(t *testing.T) {
	c, got := testClient(t,
		stub{200, `{"id":"rpt_1"}`},
		stub{200, `{"id":"rpt_1","chartType":"bar","chartAxis":"group","groupBy":[]}`},
		stub{200, `{"id":"rpt_1","chartType":"line","chartAxis":"date","groupBy":[]}`},
	)

	created, err := c.CreateCostReport(context.Background(), &CreateCostReportInput{
		WorkspaceID: "ws_1", Title: "Side by side", ChartType: ptr("bar"), ChartAxis: ptr("group"),
	})
	if err != nil {
		t.Fatal(err)
	}
	wantBody(t, (*got)[0], "chartAxis", "group")
	if created.ChartAxis != "group" {
		t.Fatalf("decoded %+v", created)
	}

	updated, err := c.UpdateCostReport(context.Background(), "ws_1", "rpt_1", &UpdateCostReportInput{ChartType: ptr("line")})
	if err != nil {
		t.Fatal(err)
	}
	if _, sent := (*got)[2].Body["chartAxis"]; sent {
		t.Error("sent chartAxis although the update left it out")
	}
	if updated.ChartAxis != "date" {
		t.Fatalf("decoded %+v", updated)
	}
}

func TestCreateCostReportFallsBackToTheDefaultWorkspace(t *testing.T) {
	c, got := testClient(t, stub{200, `{"id":"rpt_1"}`}, stub{200, `{"id":"rpt_1","title":"Monthly"}`})
	input := &CreateCostReportInput{Title: "Monthly"}

	if _, err := c.CreateCostReport(context.Background(), input); err != nil {
		t.Fatal(err)
	}
	wantBody(t, (*got)[0], "workspaceId", "ws_default")
	wantQuery(t, (*got)[1], "workspaceId", "ws_default")
	if input.WorkspaceID != "" {
		t.Errorf("the caller's input was changed to workspace %q", input.WorkspaceID)
	}
}

func TestCreateCostReportSendsGroupingSlots(t *testing.T) {
	cases := map[string]struct {
		groupBy []Grouping
		want    string
	}{
		"ungrouped":  {[]Grouping{}, `[]`},
		"two levels": {[]Grouping{{Dimension: "ServiceName"}, {Dimension: "Tag", Key: ptr("team")}}, `[{"dimension":"ServiceName"},{"dimension":"Tag","key":"team"}]`},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			c, got := testClient(t, stub{200, `{"id":"rpt_1"}`}, stub{200, `{"id":"rpt_1","groupBy":[]}`})
			if _, err := c.CreateCostReport(context.Background(), &CreateCostReportInput{
				WorkspaceID: "ws_1", Title: "Monthly", GroupBy: tc.groupBy,
			}); err != nil {
				t.Fatal(err)
			}
			wantJSON(t, (*got)[0].Body["groupBy"], tc.want)
		})
	}
}

func TestUpdateCostReportGroupBy(t *testing.T) {
	cases := map[string]struct {
		groupBy []Grouping
		sent    bool
	}{
		"nil leaves it alone": {nil, false},
		"empty clears it":     {[]Grouping{}, true},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			c, got := testClient(t, stub{200, `{"id":"rpt_1","groupBy":[]}`})
			if _, err := c.UpdateCostReport(context.Background(), "ws_1", "rpt_1",
				&UpdateCostReportInput{GroupBy: tc.groupBy}); err != nil {
				t.Fatal(err)
			}
			v, sent := (*got)[0].Body["groupBy"]
			if sent != tc.sent {
				t.Fatalf("groupBy sent %v (%v), want sent %v", sent, v, tc.sent)
			}
			if sent {
				wantJSON(t, v, `[]`)
			}
		})
	}
}

func TestUpdateCostReportClearFolder(t *testing.T) {
	for _, clear := range []bool{false, true} {
		t.Run(map[bool]string{false: "false omits it", true: "true sends it"}[clear], func(t *testing.T) {
			c, got := testClient(t, stub{200, `{"id":"rpt_1"}`})
			if _, err := c.UpdateCostReport(context.Background(), "ws_1", "rpt_1",
				&UpdateCostReportInput{ClearFolder: clear}); err != nil {
				t.Fatal(err)
			}
			v, sent := (*got)[0].Body["clearFolder"]
			if sent != clear {
				t.Fatalf("clearFolder sent %v (%v), want sent %v", sent, v, clear)
			}
			if sent {
				wantJSON(t, v, `true`)
			}
			if _, named := (*got)[0].Body["folderId"]; named {
				t.Fatal("folderId sent, want it omitted")
			}
		})
	}
}

func TestGroupingString(t *testing.T) {
	for g, want := range map[Grouping]string{
		{Dimension: "ServiceName"}:                   "ServiceName",
		{Dimension: "Tag", Key: ptr("team")}:         "Tag:team",
		{Dimension: "VirtualTag", Key: ptr("vtg_1")}: "VirtualTag:vtg_1",
		{Dimension: "Region", Key: ptr("")}:          "Region",
	} {
		if got := g.String(); got != want {
			t.Errorf("%+v.String() = %q, want %q", g, got, want)
		}
	}
}

func ptr[T any](v T) *T { return &v }

func wantJSON(t *testing.T, got any, want string) {
	t.Helper()
	raw, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != want {
		t.Errorf("json %s, want %s", raw, want)
	}
}

func TestListCostReportsWalksEveryPage(t *testing.T) {
	c, got := testClient(t,
		stub{200, `{"links":{"self":"s","next":"https://api.test/v1/cost-reports?page=2&limit=100"},"data":[{"id":"rpt_1","title":"One"}]}`},
		stub{200, `{"links":{"self":"s"},"data":[{"id":"rpt_2","title":"Two"}]}`},
	)

	reports, err := c.ListCostReports(context.Background(), "ws_1", nil)
	if err != nil {
		t.Fatal(err)
	}
	wantQuery(t, (*got)[0], "page", "1")
	wantQuery(t, (*got)[0], "limit", "100")
	wantQuery(t, (*got)[1], "page", "2")
	wantQuery(t, (*got)[1], "workspaceId", "ws_1")
	if len(reports) != 2 || reports[1].Title != "Two" {
		t.Fatalf("decoded %+v", reports)
	}
}

func TestListCostReportsSendsTheFolderOnEveryPage(t *testing.T) {
	c, got := testClient(t,
		stub{200, `{"links":{"self":"s","next":"https://api.test/v1/cost-reports?page=2&limit=100"},"data":[{"id":"rpt_1","folderId":"fld_1"}]}`},
		stub{200, `{"links":{"self":"s"},"data":[{"id":"rpt_2","folderId":"fld_1"}]}`},
	)

	reports, err := c.ListCostReports(context.Background(), "ws_1", &ListCostReportsOptions{FolderID: "fld_1"})
	if err != nil {
		t.Fatal(err)
	}
	for i, page := range []string{"1", "2"} {
		wantQuery(t, (*got)[i], "folderId", "fld_1")
		wantQuery(t, (*got)[i], "page", page)
		wantQuery(t, (*got)[i], "workspaceId", "ws_1")
	}
	if len(reports) != 2 {
		t.Fatalf("decoded %+v", reports)
	}
}

func TestListCostReportsWithoutAFolderSendsNone(t *testing.T) {
	for name, opts := range map[string]*ListCostReportsOptions{"nil options": nil, "no folder": {}} {
		t.Run(name, func(t *testing.T) {
			c, got := testClient(t, stub{200, `{"links":{"self":"s"},"data":[]}`})

			if _, err := c.ListCostReports(context.Background(), "ws_1", opts); err != nil {
				t.Fatal(err)
			}
			if v, sent := (*got)[0].Query["folderId"]; sent {
				t.Errorf("sent folderId %v although no folder was asked for", v)
			}
		})
	}
}

func TestListCostReportsPageReadsOnePageAndItsLinks(t *testing.T) {
	for name, opts := range map[string]*ListCostReportsOptions{"every folder": nil, "one folder": {FolderID: "fld_1"}} {
		t.Run(name, func(t *testing.T) {
			c, got := testClient(t,
				stub{200, `{"links":{"self":"s","next":"https://api.test/v1/cost-reports?page=3&limit=100"},"data":[{"id":"rpt_1","title":"One"}]}`},
			)

			resp, err := c.ListCostReportsPage(context.Background(), "ws_1", opts, &PageOptions{Page: 2, Limit: 100})
			if err != nil {
				t.Fatal(err)
			}
			if len(*got) != 1 {
				t.Fatalf("sent %d requests, want one page's", len(*got))
			}
			wantQuery(t, (*got)[0], "workspaceId", "ws_1")
			wantQuery(t, (*got)[0], "page", "2")
			wantQuery(t, (*got)[0], "limit", "100")
			if opts != nil {
				wantQuery(t, (*got)[0], "folderId", "fld_1")
			} else if v, sent := (*got)[0].Query["folderId"]; sent {
				t.Errorf("sent folderId %v although no folder was asked for", v)
			}
			if len(resp.Data) != 1 || resp.Data[0].Title != "One" || resp.Links.Next != "https://api.test/v1/cost-reports?page=3&limit=100" {
				t.Errorf("decoded %+v", resp)
			}
		})
	}
}

func TestCostReportReadsWhetherItIsTheDefault(t *testing.T) {
	c, _ := testClient(t,
		stub{200, `{"id":"rpt_default","isDefault":true}`},
		stub{200, `{"links":{"self":"s"},"data":[{"id":"rpt_default","isDefault":true},{"id":"rpt_2","isDefault":false}]}`},
	)

	report, err := c.GetCostReport(context.Background(), "ws_1", "rpt_default")
	if err != nil {
		t.Fatal(err)
	}
	if !report.IsDefault {
		t.Errorf("GetCostReport decoded %+v, want the default report", report)
	}
	reports, err := c.ListCostReports(context.Background(), "ws_1", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(reports) != 2 || !reports[0].IsDefault || reports[1].IsDefault {
		t.Fatalf("ListCostReports decoded %+v, want only the first to be the default", reports)
	}
}

func TestCostGroupDimensionsMatchTheContract(t *testing.T) {
	wantContractValues(t, "CostGroupDimension", CostGroupDimensions())
}

func TestGetCostReportDataReadsTheReportsNumbers(t *testing.T) {
	c, got := testClient(t, stub{200, `{"summary":{"totalCost":"12.50000000","currency":"USD","measure":"cost","comparedThrough":"2026-10-10","comparedCost":"11.00000000","previousComparedThrough":"2026-09-10"},
		"series":[{"date":"2026-10-01","groups":[{"keys":["AmazonEC2"],"cost":"12.50000000","currency":"USD"}]}],
		"breakdown":[{"keys":["AmazonEC2"],"cost":"12.50000000","percent":100}],
		"startDate":"2026-10-01","endDate":"2026-10-31","dataThrough":"2026-10-12","settledThrough":"2026-10-11","includesSampleData":true,
		"billedThrough":[{"providerId":"prv_h","providerName":"Hetzner","providerKey":"custom","billedThrough":"2026-09-30"}]}`})

	data, err := c.GetCostReportData(context.Background(), "ws_1", "rpt_1")
	if err != nil {
		t.Fatal(err)
	}
	wantRequest(t, (*got)[0], "GET", "/v1/cost-reports/rpt_1/data")
	wantQuery(t, (*got)[0], "workspaceId", "ws_1")
	if data.Summary.TotalCost == nil || *data.Summary.TotalCost != "12.50000000" || len(data.Series) != 1 ||
		len(data.Series[0].Groups) != 1 || data.Breakdown[0].Percent != 100 || data.DataThrough == nil || !data.IncludesSampleData ||
		data.SettledThrough == nil || *data.SettledThrough != "2026-10-11" ||
		len(data.BilledThrough) != 1 || data.BilledThrough[0].ProviderID != "prv_h" ||
		data.BilledThrough[0].BilledThrough == nil || *data.BilledThrough[0].BilledThrough != "2026-09-30" ||
		data.Summary.ComparedThrough == nil || *data.Summary.ComparedThrough != "2026-10-10" ||
		data.Summary.ComparedCost == nil || *data.Summary.ComparedCost != "11.00000000" ||
		data.Summary.PreviousComparedThrough == nil || *data.Summary.PreviousComparedThrough != "2026-09-10" {
		t.Fatalf("decoded %+v", data)
	}
}

func TestGetCostReportSQLReadsTheSQLOrTheReasons(t *testing.T) {
	c, got := testClient(t,
		stub{200, `{"dialect":"bigquery","sql":"SELECT 1 FROM focus_costs","unsupported":[]}`},
		stub{200, `{"dialect":"snowflake","sql":null,"unsupported":[{"setting":"groupBy.segment","reason":"It is Costfluent's own allocation."}]}`})

	written, err := c.GetCostReportSQL(context.Background(), "ws_1", "rpt_1", "bigquery")
	if err != nil {
		t.Fatal(err)
	}
	wantRequest(t, (*got)[0], "GET", "/v1/cost-reports/rpt_1/sql")
	wantQuery(t, (*got)[0], "workspaceId", "ws_1")
	wantQuery(t, (*got)[0], "dialect", "bigquery")
	if written.Dialect != "bigquery" || written.SQL == nil || *written.SQL != "SELECT 1 FROM focus_costs" || len(written.Unsupported) != 0 {
		t.Fatalf("decoded %+v", written)
	}

	refused, err := c.GetCostReportSQL(context.Background(), "ws_1", "rpt_2", "snowflake")
	if err != nil {
		t.Fatal(err)
	}
	if refused.SQL != nil || len(refused.Unsupported) != 1 || refused.Unsupported[0].Setting != "groupBy.segment" {
		t.Fatalf("decoded %+v", refused)
	}
}

func TestGetCostReportDataReadsTheNamesOfItsGroups(t *testing.T) {
	c, _ := testClient(t,
		stub{200, `{"summary":{},"series":[],"breakdown":[{"keys":["i-0abc","222222222222","c-prod-eu"],"cost":"12.50000000","percent":100}],
			"resourceNames":{"i-0abc":"checkout-api"},"accountNames":{"222222222222":"prod-payments"},"clusterNames":{"c-prod-eu":"Production EU"}}`},
		stub{200, `{"summary":{},"series":[],"breakdown":[],"resourceNames":null,"accountNames":null,"clusterNames":null}`})

	data, err := c.GetCostReportData(context.Background(), "ws_1", "rpt_1")
	if err != nil {
		t.Fatal(err)
	}
	if data.ResourceNames["i-0abc"] != "checkout-api" || data.AccountNames["222222222222"] != "prod-payments" ||
		data.ClusterNames["c-prod-eu"] != "Production EU" {
		t.Fatalf("decoded resourceNames %v, accountNames %v, clusterNames %v", data.ResourceNames, data.AccountNames, data.ClusterNames)
	}

	unnamed, err := c.GetCostReportData(context.Background(), "ws_1", "rpt_2")
	if err != nil {
		t.Fatal(err)
	}
	if unnamed.ResourceNames != nil || unnamed.AccountNames != nil || unnamed.ClusterNames != nil {
		t.Fatalf("a report grouped by nothing named decoded names: %+v", unnamed)
	}
}

func TestGetCostReportDataReadsEachGroupsComparison(t *testing.T) {
	c, _ := testClient(t, stub{200, `{"summary":{"previousPeriodCost":"9.00000000","comparedCost":"11.00000000"},"series":[],
		"breakdown":[{"keys":["AmazonEC2"],"cost":"12.50000000","percent":100,"previousCost":"8.00000000","comparedCost":"11.00000000","changePercent":37.5},
		{"keys":[],"isOther":true,"cost":"0.00000000","percent":0,"previousCost":"1.00000000","comparedCost":"0.00000000","changePercent":-100},
		{"keys":["AmazonS3"],"cost":"1.00000000","percent":0}]}`})

	data, err := c.GetCostReportData(context.Background(), "ws_1", "rpt_1")
	if err != nil {
		t.Fatal(err)
	}
	ec2, other, s3 := data.Breakdown[0], data.Breakdown[1], data.Breakdown[2]
	if ec2.PreviousCost == nil || *ec2.PreviousCost != "8.00000000" || ec2.ComparedCost == nil || *ec2.ComparedCost != "11.00000000" ||
		ec2.ChangePercent == nil || *ec2.ChangePercent != 37.5 {
		t.Fatalf("decoded %+v", ec2)
	}
	if !other.IsOther || other.PreviousCost == nil || *other.PreviousCost != "1.00000000" || other.ChangePercent == nil || *other.ChangePercent != -100 {
		t.Fatalf("decoded %+v", other)
	}
	if s3.PreviousCost != nil || s3.ComparedCost != nil || s3.ChangePercent != nil {
		t.Fatalf("a row without a comparison decoded figures: %+v", s3)
	}
}

func TestGetCostReportDataReadsTheUnbilledDayEstimatesBesideTheBilledCost(t *testing.T) {
	c, _ := testClient(t, stub{200, `{"summary":{"totalCost":"5.00000000","totalEstimatedCost":"12.00000000"},
		"series":[{"date":"2026-11-01","groups":[{"keys":["Compute"],"cost":"5.00000000","estimatedCost":"0.00000000"},
		{"keys":["Cloud Servers"],"cost":"0.00000000","estimatedCost":"12.00000000"}]}],
		"breakdown":[{"keys":["Cloud Servers"],"cost":"0.00000000","estimatedCost":"12.00000000","percent":0},
		{"keys":["Compute"],"cost":"5.00000000","estimatedCost":"0.00000000","percent":100}]}`})

	data, err := c.GetCostReportData(context.Background(), "ws_1", "rpt_1")
	if err != nil {
		t.Fatal(err)
	}
	if !data.Summary.TotalCost.Equal("5") || data.Summary.TotalEstimatedCost == nil || !data.Summary.TotalEstimatedCost.Equal("12") {
		t.Fatalf("summary decoded %+v", data.Summary)
	}
	billed, estimated := data.Series[0].Groups[0], data.Series[0].Groups[1]
	if billed.EstimatedCost == nil || !billed.EstimatedCost.Equal("0") || !billed.Cost.Equal("5") {
		t.Fatalf("a billed group decoded %+v", billed)
	}
	if estimated.EstimatedCost == nil || !estimated.EstimatedCost.Equal("12") || !estimated.Cost.Equal("0") {
		t.Fatalf("a group of estimates alone decoded %+v", estimated)
	}
	if row := data.Breakdown[0]; row.EstimatedCost == nil || !row.EstimatedCost.Equal("12") || !row.Cost.Equal("0") {
		t.Fatalf("a breakdown row of estimates alone decoded %+v", row)
	}
}

// includeEstimates is sent only when set, so a read without it is the billed read the API answers
// by default.
func TestGetCostReportDataSendsIncludeEstimatesOnlyWhenSet(t *testing.T) {
	for _, tc := range []struct {
		name string
		opts *CostReportDataOptions
		want string
	}{
		{"nil options", nil, ""},
		{"unset", &CostReportDataOptions{}, ""},
		{"true", &CostReportDataOptions{IncludeEstimates: ptr(true)}, "true"},
		{"false", &CostReportDataOptions{IncludeEstimates: ptr(false)}, "false"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, got := testClient(t, stub{200, `{"summary":{},"series":[],"breakdown":[]}`})

			if _, err := c.GetCostReportDataWithOptions(context.Background(), "ws_1", "rpt_1", tc.opts); err != nil {
				t.Fatal(err)
			}
			wantQuery(t, (*got)[0], "workspaceId", "ws_1")
			if tc.want == "" {
				if v, sent := (*got)[0].Query["includeEstimates"]; sent {
					t.Fatalf("sent includeEstimates %v, want none", v)
				}
				return
			}
			wantQuery(t, (*got)[0], "includeEstimates", tc.want)
		})
	}
}

func TestGetCostReportDataWithoutEstimatesDecodesNone(t *testing.T) {
	c, _ := testClient(t, stub{200, `{"summary":{"totalCost":"5.00000000"},
		"series":[{"date":"2026-11-01","groups":[{"keys":["Compute"],"cost":"5.00000000"}]}],
		"breakdown":[{"keys":["Compute"],"cost":"5.00000000","percent":100}]}`})

	data, err := c.GetCostReportData(context.Background(), "ws_1", "rpt_1")
	if err != nil {
		t.Fatal(err)
	}
	if data.Summary.TotalEstimatedCost != nil || data.Series[0].Groups[0].EstimatedCost != nil || data.Breakdown[0].EstimatedCost != nil {
		t.Fatalf("a report without estimates decoded one: %+v", data)
	}
}

func TestGetCostReportDataReadsEachUsageGroupsUnitPrice(t *testing.T) {
	c, _ := testClient(t, stub{200, `{"summary":{"measure":"usage","currency":"USD"},"series":[],
		"breakdown":[{"keys":["claude-3-5-sonnet","input"],"cost":"20000000.00000000","percent":95,"unit":"Tokens","unitPrice":0.000003},
		{"keys":[],"isOther":true,"cost":"1000000.00000000","percent":5,"unit":"Tokens","unitPrice":0.000000035},
		{"keys":["mixed"],"cost":"5.00000000","percent":0,"unit":"Hours","unitPrice":null}]}`})

	data, err := c.GetCostReportData(context.Background(), "ws_1", "rpt_1")
	if err != nil {
		t.Fatal(err)
	}
	sonnet, other, mixed := data.Breakdown[0], data.Breakdown[1], data.Breakdown[2]
	if sonnet.UnitPrice == nil || *sonnet.UnitPrice != 0.000003 {
		t.Fatalf("decoded %+v", sonnet)
	}
	if other.UnitPrice == nil || *other.UnitPrice != 0.000000035 {
		t.Fatalf("the remainder's price decoded as %+v", other)
	}
	if mixed.UnitPrice != nil {
		t.Fatalf("a group without a price decoded one: %+v", mixed)
	}
}

func TestGetCostReportDataReadsTheUnitCost(t *testing.T) {
	c, _ := testClient(t, stub{200, `{"summary":{},"series":[],"breakdown":[],
		"unitCost":{"metricId":"bmt_1","name":"Customers","unit":"customer","currency":"EUR","average":"2.50000000",
		"metricChangePercent":50,
		"series":[{"date":"2026-09-01","metricAmount":"40.00000000","unitCost":"2.50000000"},{"date":"2026-09-02"}]}}`})

	data, err := c.GetCostReportData(context.Background(), "ws_1", "rpt_1")
	if err != nil {
		t.Fatal(err)
	}
	u := data.UnitCost
	if u == nil || u.MetricID != "bmt_1" || u.Average == nil || *u.Average != "2.50000000" || len(u.Series) != 2 ||
		u.Series[0].UnitCost == nil || *u.Series[0].UnitCost != "2.50000000" || u.Series[1].UnitCost != nil ||
		u.MetricChangePercent == nil || *u.MetricChangePercent != 50 {
		t.Fatalf("decoded %+v", u)
	}
}

func TestGetCostReportDataReadsTheCalculationAndValue(t *testing.T) {
	c, _ := testClient(t, stub{200, `{"summary":{},"series":[],"breakdown":[],
		"unitCost":{"metricId":"bmt_1","name":"Revenue","unit":"EUR","calculation":"grossMargin","scale":1,
		"currency":"EUR","average":"0.40000000",
		"series":[{"date":"2026-09-01","metricAmount":"1000.00000000","value":"0.40000000"},{"date":"2026-09-02","metricAmount":"0.00000000"}]}}`})

	data, err := c.GetCostReportData(context.Background(), "ws_1", "rpt_1")
	if err != nil {
		t.Fatal(err)
	}
	u := data.UnitCost
	if u == nil || u.Calculation != UnitCostGrossMargin || u.Scale != 1 || len(u.Series) != 2 {
		t.Fatalf("decoded %+v", u)
	}
	margin, empty := u.Series[0], u.Series[1]
	if margin.Value == nil || *margin.Value != "0.40000000" || margin.UnitCost != nil {
		t.Fatalf("decoded %+v, want the margin as its value and no unit cost", margin)
	}
	if empty.Value != nil || empty.MetricAmount == nil {
		t.Fatalf("decoded %+v, want no value where the revenue is zero", empty)
	}
}

func TestUnitCostCalculationsMatchTheContract(t *testing.T) {
	wantContractValues(t, "UnitCostCalculation", []string{UnitCostPerUnit, UnitCostGrossMargin, UnitCostMetricValue})
}

// The calculation and scale are sent when set and read back; an update that leaves them out sends
// neither, so the API keeps the report's own.
func TestCostReportUnitCostCalculationIsSentAndRead(t *testing.T) {
	read := `{"id":"rpt_1","title":"Margin","settings":{"unitCostMetricId":"bmt_1",` +
		`"unitCostCalculation":"grossMargin","unitCostScale":1}}`
	c, got := testClient(t,
		stub{201, `{"id":"rpt_1","title":"Margin"}`}, stub{200, read},
		stub{200, `{"id":"rpt_1","title":"Per thousand","settings":{"unitCostMetricId":"bmt_1",` +
			`"unitCostCalculation":"perUnit","unitCostScale":1000}}`},
		stub{200, read})

	metric := "bmt_1"
	report, err := c.CreateCostReport(context.Background(), &CreateCostReportInput{
		Title:    "Margin",
		Settings: &CostReportSettingsInput{UnitCostMetricID: &metric, UnitCostCalculation: UnitCostGrossMargin},
	})
	if err != nil {
		t.Fatal(err)
	}
	created, _ := (*got)[0].Body["settings"].(map[string]any)
	if len(created) != 2 || created["unitCostCalculation"] != "grossMargin" {
		t.Fatalf("create settings = %v, want the metric and the calculation", created)
	}
	if report.Settings.UnitCostCalculation != UnitCostGrossMargin || report.Settings.UnitCostScale != 1 {
		t.Fatalf("decoded %+v", report.Settings)
	}

	scale := 1000
	updated, err := c.UpdateCostReport(context.Background(), "ws_1", "rpt_1", &UpdateCostReportInput{
		Settings: &CostReportSettingsInput{UnitCostMetricID: &metric, UnitCostCalculation: UnitCostPerUnit, UnitCostScale: &scale},
	})
	if err != nil {
		t.Fatal(err)
	}
	sent, _ := (*got)[2].Body["settings"].(map[string]any)
	if sent["unitCostCalculation"] != "perUnit" || sent["unitCostScale"] != float64(1000) {
		t.Fatalf("update settings = %v, want perUnit per thousand", sent)
	}
	if updated.Settings.UnitCostCalculation != UnitCostPerUnit || updated.Settings.UnitCostScale != 1000 {
		t.Fatalf("decoded %+v", updated.Settings)
	}

	if _, err := c.UpdateCostReport(context.Background(), "ws_1", "rpt_1", &UpdateCostReportInput{
		Settings: &CostReportSettingsInput{UnitCostMetricID: &metric},
	}); err != nil {
		t.Fatal(err)
	}
	bare, _ := (*got)[3].Body["settings"].(map[string]any)
	if len(bare) != 1 {
		t.Fatalf("update settings = %v, want only the metric", bare)
	}
}

func TestGetCostReportDataReadsTheForecast(t *testing.T) {
	c, _ := testClient(t,
		stub{200, `{"summary":{"currency":"EUR"},"series":[],"breakdown":[],"forecast":{"series":[
			{"date":"2026-10-23","amount":"10.00000000","lowerBound":"10.00000000","upperBound":"12.50000000"},
			{"date":"2026-10-24","amount":"10.00000000","lowerBound":"7.50000000","upperBound":"12.50000000"}]}}`},
		stub{200, `{"summary":{},"series":[],"breakdown":[]}`})

	data, err := c.GetCostReportData(context.Background(), "ws_1", "rpt_1")
	if err != nil {
		t.Fatal(err)
	}
	f := data.Forecast
	if f == nil || len(f.Series) != 2 {
		t.Fatalf("decoded %+v", f)
	}
	if p := f.Series[1]; p.Date != "2026-10-24" || p.Amount != "10.00000000" || p.LowerBound != "7.50000000" || p.UpperBound != "12.50000000" {
		t.Fatalf("decoded %+v", p)
	}

	without, err := c.GetCostReportData(context.Background(), "ws_1", "rpt_2")
	if err != nil {
		t.Fatal(err)
	}
	if without.Forecast != nil {
		t.Fatalf("decoded %+v from a report without a forecast", without.Forecast)
	}
}

func TestCreateCostReportSendsTheUnitCostMetric(t *testing.T) {
	c, got := testClient(t, stub{201, `{"id":"rpt_1","title":"Per customer"}`}, stub{200, `{"id":"rpt_1","title":"Per customer"}`})

	metric := "bmt_1"
	amortize := true
	if _, err := c.CreateCostReport(context.Background(), &CreateCostReportInput{
		Title: "Per customer", Settings: &CostReportSettingsInput{Amortize: &amortize, UnitCostMetricID: &metric},
	}); err != nil {
		t.Fatal(err)
	}
	settings, ok := (*got)[0].Body["settings"].(map[string]any)
	if !ok || settings["unitCostMetricId"] != "bmt_1" || settings["amortize"] != true {
		t.Fatalf("sent %v", (*got)[0].Body)
	}
}

func TestCostReportLabelFilterIsSentAndRead(t *testing.T) {
	read := `{"id":"rpt_1","title":"Per EU customer","settings":{"unitCostMetricId":"bmt_1",` +
		`"unitCostLabelFilter":[{"key":"region","values":["eu","us"]},{"key":"plan","values":["pro"]}]}}`
	c, got := testClient(t, stub{201, `{"id":"rpt_1","title":"Per EU customer"}`}, stub{200, read})

	metric := "bmt_1"
	report, err := c.CreateCostReport(context.Background(), &CreateCostReportInput{
		Title: "Per EU customer",
		Settings: &CostReportSettingsInput{
			UnitCostMetricID: &metric,
			UnitCostLabelFilter: []UnitCostLabelCondition{
				{Key: "region", Values: []string{"eu", "us"}},
				{Key: "plan", Values: []string{"pro"}},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	settings, _ := (*got)[0].Body["settings"].(map[string]any)
	filter, ok := settings["unitCostLabelFilter"].([]any)
	if !ok || len(filter) != 2 {
		t.Fatalf("sent %v", (*got)[0].Body)
	}
	first, _ := filter[0].(map[string]any)
	values, _ := first["values"].([]any)
	if first["key"] != "region" || len(values) != 2 || values[1] != "us" {
		t.Fatalf("sent %v", filter)
	}

	decoded := report.Settings.UnitCostLabelFilter
	if len(decoded) != 2 || decoded[1].Key != "plan" || len(decoded[1].Values) != 1 || decoded[1].Values[0] != "pro" {
		t.Fatalf("decoded %+v", decoded)
	}
}

func TestCostReportWithoutALabelFilterSendsNone(t *testing.T) {
	c, got := testClient(t, stub{201, `{"id":"rpt_1","title":"Per customer"}`}, stub{200, `{"id":"rpt_1","title":"Per customer"}`})

	metric := "bmt_1"
	if _, err := c.CreateCostReport(context.Background(), &CreateCostReportInput{
		Title: "Per customer", Settings: &CostReportSettingsInput{UnitCostMetricID: &metric},
	}); err != nil {
		t.Fatal(err)
	}
	settings, _ := (*got)[0].Body["settings"].(map[string]any)
	if _, sent := settings["unitCostLabelFilter"]; sent {
		t.Fatalf("sent %v", settings)
	}
}

// A flag the caller leaves nil is not sent, so the API applies the workspace's default on create
// and keeps the report's own on update; a flag set to false is sent as false.
func TestCostReportSettingsSendOnlyTheFlagsSet(t *testing.T) {
	c, got := testClient(t,
		stub{201, `{"id":"rpt_1","title":"Bare"}`}, stub{200, `{"id":"rpt_1","title":"Bare"}`},
		stub{200, `{"id":"rpt_1","title":"Bare"}`})

	tax, credits := true, false
	if _, err := c.CreateCostReport(context.Background(), &CreateCostReportInput{
		Title: "Bare", Settings: &CostReportSettingsInput{IncludeTax: &tax, IncludeCredits: &credits},
	}); err != nil {
		t.Fatal(err)
	}
	created, _ := (*got)[0].Body["settings"].(map[string]any)
	if len(created) != 2 || created["includeTax"] != true || created["includeCredits"] != false {
		t.Fatalf("create settings = %v, want only includeTax and includeCredits", created)
	}

	forecast := true
	if _, err := c.UpdateCostReport(context.Background(), "ws_1", "rpt_1", &UpdateCostReportInput{
		Settings: &CostReportSettingsInput{ShowForecast: &forecast},
	}); err != nil {
		t.Fatal(err)
	}
	updated, _ := (*got)[2].Body["settings"].(map[string]any)
	if len(updated) != 1 || updated["showForecast"] != true {
		t.Fatalf("update settings = %v, want only showForecast", updated)
	}
}

// Estimates are on unless a report turns them off, so false is sent as false and read back; a nil
// flag is left out by TestCostReportSettingsSendOnlyTheFlagsSet.
func TestCostReportEstimatesAreSentAndRead(t *testing.T) {
	c, got := testClient(t,
		stub{201, `{"id":"rpt_1","title":"Billed only"}`},
		stub{200, `{"id":"rpt_1","title":"Billed only","settings":{"includeTax":true,"includeEstimates":false}}`},
		stub{200, `{"id":"rpt_1","title":"Billed only","settings":{"includeTax":true,"includeEstimates":true}}`})

	off := false
	report, err := c.CreateCostReport(context.Background(), &CreateCostReportInput{
		Title: "Billed only", Settings: &CostReportSettingsInput{IncludeEstimates: &off},
	})
	if err != nil {
		t.Fatal(err)
	}
	created, _ := (*got)[0].Body["settings"].(map[string]any)
	if len(created) != 1 || created["includeEstimates"] != false {
		t.Fatalf("create settings = %v, want only includeEstimates false", created)
	}
	if report.Settings.IncludeEstimates {
		t.Fatalf("read settings = %+v, want estimates off", report.Settings)
	}

	on := true
	report, err = c.UpdateCostReport(context.Background(), "ws_1", "rpt_1", &UpdateCostReportInput{
		Settings: &CostReportSettingsInput{IncludeEstimates: &on},
	})
	if err != nil {
		t.Fatal(err)
	}
	if updated, _ := (*got)[2].Body["settings"].(map[string]any); len(updated) != 1 || updated["includeEstimates"] != true {
		t.Fatalf("update settings = %v, want only includeEstimates true", updated)
	}
	if !report.Settings.IncludeEstimates {
		t.Fatalf("read settings = %+v, want estimates on", report.Settings)
	}
}

// The comparison window is read from a report and taken as sent on an update, so a caller sends
// back the window it read; settings without one send no date.
func TestCostReportComparisonWindowIsReadAndSentBack(t *testing.T) {
	read := `{"id":"rpt_1","title":"Versus September","settings":{"includeTax":true,` +
		`"comparisonStartDate":"2026-09-01","comparisonEndDate":"2026-09-30"}}`
	c, got := testClient(t, stub{200, read}, stub{200, read}, stub{200, `{"id":"rpt_1","title":"Bare"}`})

	report, err := c.GetCostReport(context.Background(), "ws_1", "rpt_1")
	if err != nil {
		t.Fatal(err)
	}
	start, end := report.Settings.ComparisonStartDate, report.Settings.ComparisonEndDate
	if start == nil || *start != "2026-09-01" || end == nil || *end != "2026-09-30" {
		t.Fatalf("decoded window %v %v", start, end)
	}

	credits := false
	if _, err := c.UpdateCostReport(context.Background(), "ws_1", "rpt_1", &UpdateCostReportInput{
		Settings: &CostReportSettingsInput{IncludeCredits: &credits, ComparisonStartDate: start, ComparisonEndDate: end},
	}); err != nil {
		t.Fatal(err)
	}
	sent, _ := (*got)[1].Body["settings"].(map[string]any)
	if len(sent) != 3 || sent["includeCredits"] != false ||
		sent["comparisonStartDate"] != "2026-09-01" || sent["comparisonEndDate"] != "2026-09-30" {
		t.Fatalf("update settings = %v, want includeCredits and the window", sent)
	}

	if _, err := c.UpdateCostReport(context.Background(), "ws_1", "rpt_1", &UpdateCostReportInput{
		Settings: &CostReportSettingsInput{IncludeCredits: &credits},
	}); err != nil {
		t.Fatal(err)
	}
	bare, _ := (*got)[2].Body["settings"].(map[string]any)
	if len(bare) != 1 {
		t.Fatalf("update settings = %v, want no window keys", bare)
	}
}

func TestComparisonModesMatchTheContract(t *testing.T) {
	wantContractValues(t, "ComparisonMode", []string{ComparisonModePreviousPeriod, ComparisonModeSamePeriodLastYear})
}

// The comparison mode is sent when set and read back; an update that leaves it out sends no mode,
// so the API keeps the report's own.
func TestCostReportComparisonModeIsSentAndRead(t *testing.T) {
	read := `{"id":"rpt_1","title":"Year on year","settings":{"compareToLastPeriod":true,"comparisonMode":"samePeriodLastYear"}}`
	c, got := testClient(t,
		stub{201, `{"id":"rpt_1","title":"Year on year"}`}, stub{200, read},
		stub{200, read})

	compare := true
	report, err := c.CreateCostReport(context.Background(), &CreateCostReportInput{
		Title: "Year on year",
		Settings: &CostReportSettingsInput{
			CompareToLastPeriod: &compare, ComparisonMode: ComparisonModeSamePeriodLastYear,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	created, _ := (*got)[0].Body["settings"].(map[string]any)
	if len(created) != 2 || created["comparisonMode"] != "samePeriodLastYear" {
		t.Fatalf("create settings = %v, want the switch and the mode", created)
	}
	if report.Settings.ComparisonMode != ComparisonModeSamePeriodLastYear {
		t.Fatalf("decoded %+v", report.Settings)
	}

	tax := true
	if _, err := c.UpdateCostReport(context.Background(), "ws_1", "rpt_1", &UpdateCostReportInput{
		Settings: &CostReportSettingsInput{IncludeTax: &tax},
	}); err != nil {
		t.Fatal(err)
	}
	bare, _ := (*got)[2].Body["settings"].(map[string]any)
	if _, sent := bare["comparisonMode"]; sent || len(bare) != 1 {
		t.Fatalf("update settings = %v, want only includeTax", bare)
	}
}

// A year-ago comparison says so, and a comparison the plan's history floor cut is withheld with
// the floor it hit.
func TestGetCostReportDataReadsTheYearAgoComparisonAndItsFloor(t *testing.T) {
	c, _ := testClient(t,
		stub{200, `{"summary":{},"series":[],"breakdown":[],"comparison":{"startDate":"2025-11-01","endDate":"2025-11-30",
			"samePeriodLastYear":true,"series":[{"date":"2026-11-01","previousDate":"2025-11-01","cost":"4.00000000"}]}}`},
		stub{200, `{"summary":{},"series":[],"breakdown":[],"comparison":null,"comparisonHistoryFloor":"2025-10-04"}`},
		stub{200, `{"summary":{},"series":[],"breakdown":[],"comparison":{"startDate":"2026-10-01","endDate":"2026-10-31",
			"samePeriodLastYear":false,"series":[]}}`})

	yearAgo, err := c.GetCostReportData(context.Background(), "ws_1", "rpt_1")
	if err != nil {
		t.Fatal(err)
	}
	if yearAgo.Comparison == nil || !yearAgo.Comparison.SamePeriodLastYear || yearAgo.Comparison.StartDate != "2025-11-01" ||
		len(yearAgo.Comparison.Series) != 1 || yearAgo.ComparisonHistoryFloor != nil {
		t.Fatalf("decoded %+v", yearAgo)
	}

	cut, err := c.GetCostReportData(context.Background(), "ws_1", "rpt_1")
	if err != nil {
		t.Fatal(err)
	}
	if cut.Comparison != nil || cut.ComparisonHistoryFloor == nil || *cut.ComparisonHistoryFloor != "2025-10-04" {
		t.Fatalf("decoded %+v, want no comparison and its floor", cut)
	}

	previous, err := c.GetCostReportData(context.Background(), "ws_1", "rpt_1")
	if err != nil {
		t.Fatal(err)
	}
	if previous.Comparison == nil || previous.Comparison.SamePeriodLastYear || previous.ComparisonHistoryFloor != nil {
		t.Fatalf("decoded %+v, want the previous period", previous)
	}
}

func TestGetCostReportDataFallsBackToTheDefaultWorkspace(t *testing.T) {
	c, got := testClient(t, stub{200, `{"summary":{},"series":[],"breakdown":[]}`})

	if _, err := c.GetCostReportData(context.Background(), "", "rpt_1"); err != nil {
		t.Fatal(err)
	}
	wantQuery(t, (*got)[0], "workspaceId", "ws_default")
}

// A preview sends the definition a create would save, without a title or a folder, and answers what
// GetCostReportData answers for the saved report.
func TestPreviewCostReportSendsTheDefinitionAndReadsTheData(t *testing.T) {
	c, got := testClient(t, stub{200, `{"summary":{"totalCost":"12.50000000","currency":"USD","measure":"cost"},
		"series":[{"date":"2026-10-01","groups":[{"keys":["AmazonEC2"],"cost":"12.50000000","currency":"USD"}]}],
		"breakdown":[{"keys":["AmazonEC2"],"cost":"12.50000000","percent":100}],
		"startDate":"2026-10-01","endDate":"2026-10-31","dataThrough":"2026-10-12"}`})

	data, err := c.PreviewCostReport(context.Background(), &PreviewCostReportInput{
		DateInterval: ptr("lastMonth"), ChartType: ptr("bar"), DateBin: ptr("day"), Filter: ptr("costs.provider = 'aws'"),
		GroupBy:  []Grouping{{Dimension: "Tag", Key: ptr("team")}},
		Settings: &CostReportSettingsInput{CompareToLastPeriod: ptr(true), ComparisonMode: ComparisonModeSamePeriodLastYear},
	})
	if err != nil {
		t.Fatal(err)
	}
	g := (*got)[0]
	wantRequest(t, g, "POST", "/v1/cost-reports/preview")
	if len(g.Query) != 0 {
		t.Errorf("query %v, want none: the workspace goes in the body", g.Query)
	}
	for key, want := range map[string]any{
		"workspaceId": "ws_default", "dateInterval": "lastMonth", "chartType": "bar", "dateBin": "day",
		"filter": "costs.provider = 'aws'",
	} {
		wantBody(t, g, key, want)
	}
	for _, key := range []string{"title", "folderId", "chartAxis", "startDate", "endDate"} {
		if v, sent := g.Body[key]; sent {
			t.Errorf("sent %s = %v, which a preview does not take or was not set", key, v)
		}
	}
	if groupBy, _ := g.Body["groupBy"].([]any); len(groupBy) != 1 {
		t.Errorf("groupBy = %v, want one slot", g.Body["groupBy"])
	} else if slot, _ := groupBy[0].(map[string]any); slot["dimension"] != "Tag" || slot["key"] != "team" {
		t.Errorf("groupBy = %v", g.Body["groupBy"])
	}
	if settings, _ := g.Body["settings"].(map[string]any); settings["compareToLastPeriod"] != true ||
		settings["comparisonMode"] != ComparisonModeSamePeriodLastYear || len(settings) != 2 {
		t.Errorf("settings = %v", g.Body["settings"])
	}
	if data.Summary.TotalCost == nil || *data.Summary.TotalCost != "12.50000000" || len(data.Series) != 1 ||
		data.Breakdown[0].Percent != 100 || data.DataThrough == nil || *data.DataThrough != "2026-10-12" {
		t.Fatalf("decoded %+v", data)
	}
}

// IncludeEstimates goes in the query, never the definition, and only when set.
func TestPreviewCostReportSendsIncludeEstimatesInTheQueryOnlyWhenSet(t *testing.T) {
	c, got := testClient(t, stub{200, `{"summary":{},"series":[],"breakdown":[]}`},
		stub{200, `{"summary":{},"series":[],"breakdown":[]}`})

	if _, err := c.PreviewCostReport(context.Background(), &PreviewCostReportInput{}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.PreviewCostReport(context.Background(), &PreviewCostReportInput{IncludeEstimates: ptr(true)}); err != nil {
		t.Fatal(err)
	}
	if v, sent := (*got)[0].Query["includeEstimates"]; sent {
		t.Fatalf("sent includeEstimates %v, want none", v)
	}
	wantQuery(t, (*got)[1], "includeEstimates", "true")
	for i, g := range *got {
		if v, sent := g.Body["includeEstimates"]; sent {
			t.Errorf("request %d sent includeEstimates %v in the body, want the query alone", i, v)
		}
	}
}

// GroupBy reads as on a create: nil leaves the API's default grouping, empty asks for one total.
func TestPreviewCostReportGroupBy(t *testing.T) {
	c, got := testClient(t, stub{200, `{"summary":{},"series":[],"breakdown":[]}`}, stub{200, `{"summary":{},"series":[],"breakdown":[]}`})

	for _, groupBy := range [][]Grouping{nil, {}} {
		if _, err := c.PreviewCostReport(context.Background(), &PreviewCostReportInput{WorkspaceID: "ws_1", GroupBy: groupBy}); err != nil {
			t.Fatal(err)
		}
	}
	wantBody(t, (*got)[0], "workspaceId", "ws_1")
	if v, sent := (*got)[0].Body["groupBy"]; sent {
		t.Errorf("nil GroupBy sent %v", v)
	}
	if v, _ := (*got)[1].Body["groupBy"].([]any); v == nil || len(v) != 0 {
		t.Errorf("empty GroupBy sent %v, want []", (*got)[1].Body["groupBy"])
	}
}

// A preview stores nothing, but it is a POST without an Idempotency-Key: the transport resends it
// after a rate limit, which refuses before any endpoint runs, and never after a server error, where
// it cannot tell the preview did not run.
func TestPreviewCostReportIsResentAfterARateLimitOnly(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		want   int32
	}{
		{"rate limited", http.StatusTooManyRequests, 2},
		{"server error", http.StatusBadGateway, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var posts atomic.Int32
			c := retryingClient(t, func(w http.ResponseWriter, r *http.Request) {
				if key := r.Header.Get(idempotencyKeyHeader); key != "" {
					t.Errorf("sent %s %q with a preview", idempotencyKeyHeader, key)
				}
				if posts.Add(1) == 1 {
					w.Header().Set("Content-Type", "application/problem+json")
					w.Header().Set("Retry-After", "1")
					w.WriteHeader(tc.status)
					_, _ = fmt.Fprintf(w, `{"status":%d,"title":"refused"}`, tc.status)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, `{"summary":{},"series":[],"breakdown":[]}`)
			})
			recordSleeps(c)

			_, err := c.PreviewCostReport(context.Background(), &PreviewCostReportInput{WorkspaceID: "ws_1"})
			if tc.status == http.StatusTooManyRequests && err != nil {
				t.Fatalf("err = %v, want the resent preview's answer", err)
			}
			if tc.status == http.StatusBadGateway && !IsServerError(err) {
				t.Fatalf("err = %v, want the server error", err)
			}
			if posts.Load() != tc.want {
				t.Fatalf("POST sent %d times, want %d", posts.Load(), tc.want)
			}
		})
	}
}

func TestGetCostReportReadsItsSavedFilter(t *testing.T) {
	c, _ := testClient(t,
		stub{200, `{"id":"rpt_1","title":"Scoped","savedFilterId":"sf_1"}`},
		stub{200, `{"id":"rpt_2","title":"Unscoped","savedFilterId":null}`},
	)

	scoped, err := c.GetCostReport(context.Background(), "ws_1", "rpt_1")
	if err != nil {
		t.Fatal(err)
	}
	if scoped.SavedFilterID == nil || *scoped.SavedFilterID != "sf_1" {
		t.Fatalf("decoded saved filter %v, want sf_1", scoped.SavedFilterID)
	}
	unscoped, err := c.GetCostReport(context.Background(), "ws_1", "rpt_2")
	if err != nil {
		t.Fatal(err)
	}
	if unscoped.SavedFilterID != nil {
		t.Fatalf("decoded saved filter %v, want none", *unscoped.SavedFilterID)
	}
}

// A preview binned by hour reads each period's hour, the comparison's paired hours and the
// connections without hours.
func TestPreviewCostReportByTheHourReadsTheHours(t *testing.T) {
	c, got := testClient(t, stub{200, `{"summary":{"totalCost":"6.00000000","currency":"USD","measure":"cost"},
		"series":[{"date":"2026-11-27","hour":"2026-11-27T09:00:00Z","groups":[{"keys":[],"cost":"6.00000000"}]}],
		"breakdown":[],"startDate":"2026-11-27","endDate":"2026-11-27",
		"comparison":{"startDate":"2026-11-26","endDate":"2026-11-26","samePeriodLastYear":false,
			"series":[{"date":"2026-11-27","previousDate":"2026-11-26","hour":"2026-11-27T09:00:00Z","previousHour":"2026-11-26T09:00:00Z","cost":"4.00000000"}]},
		"connectionsWithoutHours":["prv_aws"]}`})

	data, err := c.PreviewCostReport(context.Background(), &PreviewCostReportInput{
		DateInterval: ptr("custom"), StartDate: ptr("2026-11-27"), EndDate: ptr("2026-11-27"), DateBin: ptr(GranularityHour),
	})
	if err != nil {
		t.Fatal(err)
	}
	wantBody(t, (*got)[0], "dateBin", "hour")
	nine := time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)
	if h := data.Series[0].Hour; h == nil || !h.Equal(nine) {
		t.Errorf("series hour %v, want %v", h, nine)
	}
	point := data.Comparison.Series[0]
	if point.Hour == nil || !point.Hour.Equal(nine) || point.PreviousHour == nil || !point.PreviousHour.Equal(nine.AddDate(0, 0, -1)) {
		t.Errorf("comparison point %+v, want 09:00 beside the day before's 09:00", point)
	}
	if len(data.ConnectionsWithoutHours) != 1 || data.ConnectionsWithoutHours[0] != "prv_aws" {
		t.Errorf("connectionsWithoutHours %v, want [prv_aws]", data.ConnectionsWithoutHours)
	}
}

func TestListCostReportMonthSnapshotsReadsTheRecordedMonthsAcrossEveryPage(t *testing.T) {
	c, got := testClient(t,
		stub{200, `{"links":{"self":"https://api.test/v1/cost-reports/rpt_1/month-snapshots?page=1","next":"https://api.test/v1/cost-reports/rpt_1/month-snapshots?page=2"},"data":[
		{"month":"2026-11","recordedAt":"2026-12-16T00:50:00Z","total":"1000.00000000","currency":"USD"}]}`},
		stub{200, `{"links":{"self":"https://api.test/v1/cost-reports/rpt_1/month-snapshots?page=2","next":null},"data":[
		{"month":"2026-10","recordedAt":"2026-11-16T00:50:00Z"}]}`})

	list, err := c.ListCostReportMonthSnapshots(context.Background(), "ws_1", "rpt_1")
	if err != nil {
		t.Fatal(err)
	}
	if len(*got) != 2 {
		t.Fatalf("sent %d requests, want one per page", len(*got))
	}
	for i, g := range *got {
		wantRequest(t, g, "GET", "/v1/cost-reports/rpt_1/month-snapshots")
		wantQuery(t, g, "workspaceId", "ws_1")
		wantQuery(t, g, "page", fmt.Sprint(i+1))
	}
	if len(list) != 2 || list[0].Month != "2026-11" || list[0].Total == nil ||
		*list[0].Total != "1000.00000000" || list[1].Month != "2026-10" || list[1].Total != nil ||
		!list[0].RecordedAt.Equal(time.Date(2026, 12, 16, 0, 50, 0, 0, time.UTC)) {
		t.Fatalf("decoded %+v", list)
	}
}

func TestListCostReportMonthSnapshotsPageSendsThePageAsked(t *testing.T) {
	c, got := testClient(t, stub{200, `{"links":{"self":"https://api.test/v1/cost-reports/rpt_1/month-snapshots?page=2&limit=1"},"data":[]}`})

	page, err := c.ListCostReportMonthSnapshotsPage(context.Background(), "ws_1", "rpt_1", &PageOptions{Page: 2, Limit: 1})
	if err != nil {
		t.Fatal(err)
	}
	wantQuery(t, (*got)[0], "page", "2")
	wantQuery(t, (*got)[0], "limit", "1")
	if len(page.Data) != 0 || page.Links.HasNextPage() {
		t.Fatalf("decoded %+v", page)
	}
}

func TestGetCostReportMonthSnapshotReadsTheMonthAndWhatMovedIt(t *testing.T) {
	c, got := testClient(t, stub{200, `{"month":"2026-11","recordedAt":"2026-12-16T00:50:00Z","total":"1000.00000000","currency":"USD",
		"conversionNotes":[],"rows":[{"keys":["Amazon EC2"],"currency":"USD","isOther":false,"cost":"600.00000000"},
		{"keys":[],"isOther":true,"cost":"400.00000000"}],
		"stillReread":[{"providerId":"prv_1","name":"Datadog","reReadThrough":"2026-12-20"}],
		"movedBy":{"restated":[{"providerId":"prv_2","name":"AWS","restatedAt":"2026-12-20T00:00:00Z"}],
		"rules":[{"kind":"VirtualTag","id":"vtag_1","name":"team","changedAt":"2026-12-18T09:00:00Z","deleted":true}],
		"definitionChanged":true}}`})

	snapshot, err := c.GetCostReportMonthSnapshot(context.Background(), "ws_1", "rpt_1", "2026-11")
	if err != nil {
		t.Fatal(err)
	}
	wantRequest(t, (*got)[0], "GET", "/v1/cost-reports/rpt_1/month-snapshots/2026-11")
	wantQuery(t, (*got)[0], "workspaceId", "ws_1")
	if snapshot.Month != "2026-11" || len(snapshot.Rows) != 2 || snapshot.Rows[0].Cost != "600.00000000" || !snapshot.Rows[1].IsOther ||
		len(snapshot.StillReread) != 1 || snapshot.StillReread[0].ReReadThrough != "2026-12-20" ||
		len(snapshot.MovedBy.Restated) != 1 || snapshot.MovedBy.Restated[0].ProviderID != "prv_2" ||
		len(snapshot.MovedBy.Rules) != 1 || !snapshot.MovedBy.Rules[0].Deleted || !snapshot.MovedBy.DefinitionChanged {
		t.Fatalf("decoded %+v", snapshot)
	}
}

func TestGetCostReportMonthSnapshotOfAnUnrecordedMonthIsNotFound(t *testing.T) {
	c, _ := testClient(t, stub{404, `{"status":404,"title":"Not Found","code":"not_found"}`})

	_, err := c.GetCostReportMonthSnapshot(context.Background(), "ws_1", "rpt_1", "2026-10")
	if !IsNotFound(err) {
		t.Fatalf("err = %v, want a not-found error", err)
	}
}

// A report's amount is sent beside any amortize the caller sets, the API taking the amount, and read
// back with the amortize the API derives from it.
func TestCostReportAmountIsSentAndRead(t *testing.T) {
	c, got := testClient(t,
		stub{200, `{"id":"rpt_1","title":"Contracted"}`},
		stub{200, `{"id":"rpt_1","title":"Contracted","dateInterval":"thisMonth","chartType":"bar","dateBin":"day",
			"groupBy":[],"settings":{"amortize":false,"amount":"contracted"}}`},
	)

	amortize := true
	report, err := c.CreateCostReport(context.Background(), &CreateCostReportInput{
		WorkspaceID: "ws_1", Title: "Contracted",
		Settings: &CostReportSettingsInput{Amount: AmountContracted, Amortize: &amortize},
	})
	if err != nil {
		t.Fatal(err)
	}

	settings, ok := (*got)[0].Body["settings"].(map[string]any)
	if !ok || settings["amount"] != "contracted" || settings["amortize"] != true {
		t.Fatalf("settings sent = %v", (*got)[0].Body["settings"])
	}
	if report.Settings.Amount != AmountContracted || report.Settings.Amortize {
		t.Fatalf("decoded %+v", report.Settings)
	}
}

func TestAmountsMatchTheContract(t *testing.T) {
	wantContractValues(t, "CostAmount", Amounts())
}

// A report's data names the providers its list or contracted amount leaves out, a mixed-currency
// read's by name alone.
func TestGetCostReportDataReadsWhatItsAmountLeavesOut(t *testing.T) {
	c, _ := testClient(t, stub{200, `{"summary":{"totalCost":"11.00000000","currency":"EUR"},"series":[],"breakdown":[],
		"amountUnstated":[{"provider":"aws","cost":"5.00000000"},{"provider":"azure","cost":null}]}`})

	data, err := c.GetCostReportData(context.Background(), "ws_1", "rpt_1")
	if err != nil {
		t.Fatal(err)
	}
	if len(data.AmountUnstated) != 2 || data.AmountUnstated[0].Provider != "aws" ||
		data.AmountUnstated[0].Cost == nil || !data.AmountUnstated[0].Cost.Equal("5") || data.AmountUnstated[1].Cost != nil {
		t.Fatalf("amountUnstated = %+v", data.AmountUnstated)
	}
}

// What a count counts is a settings slot: sent as a grouping is, read back on the report and named
// in the data it answers with.
func TestPreviewCostReportCountsADimensionAndNamesIt(t *testing.T) {
	c, got := testClient(t, stub{200, `{"summary":{"totalCost":"4","measure":"count",
		"countOf":{"dimension":"SubAccount","key":null}},"series":[],"breakdown":[],
		"startDate":"2026-10-01","endDate":"2026-10-31"}`})

	data, err := c.PreviewCostReport(context.Background(), &PreviewCostReportInput{
		GroupBy:  []Grouping{{Dimension: "Tag", Key: ptr("team")}},
		Settings: &CostReportSettingsInput{Measure: MeasureCount, CountOf: &Grouping{Dimension: "SubAccount"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	settings, _ := (*got)[0].Body["settings"].(map[string]any)
	wantJSON(t, settings["countOf"], `{"dimension":"SubAccount"}`)
	if data.Summary.CountOf == nil || data.Summary.CountOf.Dimension != "SubAccount" {
		t.Fatalf("summary %+v", data.Summary)
	}
}

func TestCostReportSettingsCountOf(t *testing.T) {
	var counting, resources CostReport
	if err := json.Unmarshal([]byte(`{"id":"rpt_1","settings":{"measure":"count",
		"countOf":{"dimension":"Tag","key":"team"}}}`), &counting); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(`{"id":"rpt_2","settings":{"measure":"count","countOf":null}}`), &resources); err != nil {
		t.Fatal(err)
	}
	if got := counting.Settings.CountOf; got == nil || got.String() != "Tag:team" {
		t.Errorf("countOf = %+v, want Tag:team", got)
	}
	if resources.Settings.CountOf != nil {
		t.Errorf("countOf = %+v, want nil for resources", resources.Settings.CountOf)
	}
	raw, err := json.Marshal(CostReportSettingsInput{Measure: MeasureCount})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "countOf") {
		t.Errorf("settings %s, want countOf left out when nil", raw)
	}
}

func TestChartTypeWaterfallIsAContractChartType(t *testing.T) {
	chartType := loadSpec(t).Components.Schemas["ChartType"]
	if chartType == nil || !slices.Contains(chartType.Enum, ChartTypeWaterfall) {
		t.Fatalf("ChartType enum lacks %q", ChartTypeWaterfall)
	}
}

func TestCreateCostReportSendsAWaterfall(t *testing.T) {
	c, got := testClient(t, stub{200, `{"id":"rpt_1"}`}, stub{200, `{"id":"rpt_1","chartType":"waterfall","groupBy":[]}`})
	report, err := c.CreateCostReport(context.Background(), &CreateCostReportInput{
		WorkspaceID: "ws_1", Title: "Change by service", ChartType: ptr(ChartTypeWaterfall),
	})
	if err != nil {
		t.Fatal(err)
	}
	wantBody(t, (*got)[0], "chartType", "waterfall")
	if report.ChartType != ChartTypeWaterfall {
		t.Errorf("chartType read back as %q", report.ChartType)
	}
}

func TestCostReportWritesSendTheSavedFilter(t *testing.T) {
	ctx := context.Background()

	c, got := testClient(t, stub{201, `{"id":"rpt_1"}`}, stub{200, `{"id":"rpt_1","savedFilterId":"sft_1"}`})
	report, err := c.CreateCostReport(ctx, &CreateCostReportInput{WorkspaceID: "ws_1", Title: "EC2", SavedFilterID: ptr("sft_1")})
	if err != nil {
		t.Fatal(err)
	}
	wantBody(t, (*got)[0], "savedFilterId", "sft_1")
	if report.SavedFilterID == nil || *report.SavedFilterID != "sft_1" {
		t.Fatalf("SavedFilterID = %v, want sft_1", report.SavedFilterID)
	}

	c, got = testClient(t, stub{200, `{"id":"rpt_1"}`})
	if _, err := c.UpdateCostReport(ctx, "ws_1", "rpt_1", &UpdateCostReportInput{ClearSavedFilter: true}); err != nil {
		t.Fatal(err)
	}
	wantBody(t, (*got)[0], "clearSavedFilter", true)
	if _, sent := (*got)[0].Body["savedFilterId"]; sent {
		t.Fatal("savedFilterId sent beside clearSavedFilter, want it omitted")
	}

	c, got = testClient(t, stub{200, `{"id":"rpt_1"}`})
	if _, err := c.UpdateCostReport(ctx, "ws_1", "rpt_1", &UpdateCostReportInput{Title: ptr("Renamed")}); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"savedFilterId", "clearSavedFilter"} {
		if _, sent := (*got)[0].Body[key]; sent {
			t.Errorf("%s sent by an edit that leaves the saved filter alone", key)
		}
	}

	c, got = testClient(t, stub{200, `{"series":[]}`})
	if _, err := c.PreviewCostReport(ctx, &PreviewCostReportInput{WorkspaceID: "ws_1", SavedFilterID: ptr("sft_1")}); err != nil {
		t.Fatal(err)
	}
	wantBody(t, (*got)[0], "savedFilterId", "sft_1")
}

func TestSeriesKindsMatchTheContract(t *testing.T) {
	wantContractValues(t, "ReportSeriesKind", []string{SeriesKindCost, SeriesKindMetric, SeriesKindBudget})
}

// Series and a formula are sent as set and read back; an update that names neither sends neither,
// so the API keeps the report's own, and an empty list is sent to remove every series.
func TestCostReportSeriesAndFormulaAreSentAndRead(t *testing.T) {
	read := `{"id":"rpt_1","title":"Day over day","settings":{"series":[{"letter":"B","kind":"cost",` +
		`"filter":"{\"conditions\":[]}","shift":1},{"letter":"C","kind":"metric","metricId":"bmt_1","shift":0,` +
		`"metricLabelFilter":[{"key":"region","values":["eu"]}]},{"letter":"D","kind":"budget","budgetId":"bdg_1","shift":0}],` +
		`"formula":"(A - B) / C"}}`
	c, got := testClient(t, stub{201, `{"id":"rpt_1","title":"Day over day"}`}, stub{200, read},
		stub{200, read}, stub{200, read}, stub{200, read}, stub{200, read})

	shift, metric, budget, formula := 1, "bmt_1", "bdg_1", "(A - B) / C"
	report, err := c.CreateCostReport(context.Background(), &CreateCostReportInput{
		Title: "Day over day",
		Settings: &CostReportSettingsInput{
			Series: &[]CostReportSeriesInput{
				{Letter: "B", Kind: SeriesKindCost, Shift: &shift},
				{Letter: "C", Kind: SeriesKindMetric, MetricID: &metric},
				{Letter: "D", Kind: SeriesKindBudget, BudgetID: &budget},
			},
			Formula: &formula,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	settings, _ := (*got)[0].Body["settings"].(map[string]any)
	series, ok := settings["series"].([]any)
	if !ok || len(series) != 3 || settings["formula"] != formula {
		t.Fatalf("sent %v", settings)
	}
	first, _ := series[0].(map[string]any)
	second, _ := series[1].(map[string]any)
	third, _ := series[2].(map[string]any)
	if first["letter"] != "B" || first["shift"] != float64(1) || second["metricId"] != "bmt_1" ||
		third["kind"] != SeriesKindBudget || third["budgetId"] != "bdg_1" {
		t.Fatalf("sent %v", series)
	}
	if _, sent := second["budgetId"]; sent {
		t.Fatalf("sent a budget on a metric series: %v", second)
	}
	if _, sent := second["shift"]; sent {
		t.Fatalf("sent a shift the caller left nil: %v", second)
	}

	s := report.Settings
	if len(s.Series) != 3 || s.Series[0].Shift != 1 || s.Series[0].Filter == nil ||
		s.Series[1].MetricID == nil || *s.Series[1].MetricID != "bmt_1" || len(s.Series[1].MetricLabelFilter) != 1 ||
		s.Series[2].BudgetID == nil || *s.Series[2].BudgetID != "bdg_1" ||
		s.Formula == nil || *s.Formula != formula {
		t.Fatalf("decoded %+v", s)
	}

	title := "Renamed"
	if _, err := c.UpdateCostReport(context.Background(), "ws_1", "rpt_1", &UpdateCostReportInput{
		Title: &title, Settings: &CostReportSettingsInput{},
	}); err != nil {
		t.Fatal(err)
	}
	kept, _ := (*got)[len(*got)-1].Body["settings"].(map[string]any)
	if _, sent := kept["series"]; sent {
		t.Fatalf("sent %v, want neither series nor formula on an update that names none", kept)
	}
	if _, sent := kept["formula"]; sent {
		t.Fatalf("sent %v", kept)
	}

	none, empty := []CostReportSeriesInput{}, ""
	if _, err := c.UpdateCostReport(context.Background(), "ws_1", "rpt_1", &UpdateCostReportInput{
		Settings: &CostReportSettingsInput{Series: &none, Formula: &empty},
	}); err != nil {
		t.Fatal(err)
	}
	cleared, _ := (*got)[len(*got)-1].Body["settings"].(map[string]any)
	if list, ok := cleared["series"].([]any); !ok || len(list) != 0 {
		t.Fatalf("sent %v, want an empty series list", cleared)
	}
}

func TestGetCostReportDataReadsTheFormulaAndLetters(t *testing.T) {
	c, _ := testClient(t, stub{200, `{"summary":{},"series":[],"breakdown":[],
		"formula":{"text":"(A - B) / B","unit":"EUR","total":"0.22500000",
			"series":[{"date":"2026-09-02","value":"0.20000000"},{"date":"2026-09-03"}],
			"lines":[{"keys":["Amazon EC2"],"isOther":false,"series":[{"date":"2026-09-02","value":"0.20000000"}]}],
			"groups":[{"keys":["Amazon EC2"],"isOther":false,"total":"0.22500000"}]},
		"letters":[{"letter":"B","kind":"cost","unit":"EUR","total":"22.00000000","shift":1,
			"series":[{"date":"2026-09-02","value":"10.00000000"}]}]}`})

	data, err := c.GetCostReportData(context.Background(), "ws_1", "rpt_1")
	if err != nil {
		t.Fatal(err)
	}
	f := data.Formula
	if f == nil || f.Text != "(A - B) / B" || f.Total == nil || *f.Total != "0.22500000" || len(f.Series) != 2 ||
		f.Series[0].Value == nil || f.Series[1].Value != nil || len(f.Lines) != 1 || f.Lines[0].Keys[0] != "Amazon EC2" ||
		len(f.Groups) != 1 || f.Groups[0].Total == nil {
		t.Fatalf("decoded %+v", f)
	}
	if len(data.Letters) != 1 || data.Letters[0].Shift != 1 || data.Letters[0].Kind != SeriesKindCost ||
		*data.Letters[0].Series[0].Value != "10.00000000" {
		t.Fatalf("decoded %+v", data.Letters)
	}
}

func TestCostReportForecastByGroupIsSentAndReadWithEachGroupsForecast(t *testing.T) {
	read := `{"id":"rpt_1","title":"By service","settings":{"showForecast":true,"forecastByGroup":true}}`
	c, got := testClient(t, stub{201, read}, stub{200, read}, stub{200, read},
		stub{200, `{"summary":{},"series":[],"breakdown":[],
			"forecast":{"series":[{"date":"2026-09-29","amount":"15.00000000","lowerBound":"15.00000000","upperBound":"15.00000000"}]},
			"forecastGroups":[{"keys":["Amazon EC2"],"series":[{"date":"2026-09-29","amount":"10.00000000","lowerBound":"9.00000000","upperBound":"11.00000000"}]}]}`})

	on, show := true, true
	report, err := c.CreateCostReport(context.Background(), &CreateCostReportInput{
		Title:    "By service",
		Settings: &CostReportSettingsInput{ShowForecast: &show, ForecastByGroup: &on},
	})
	if err != nil {
		t.Fatal(err)
	}
	settings, _ := (*got)[0].Body["settings"].(map[string]any)
	if settings["forecastByGroup"] != true {
		t.Fatalf("sent %v", settings)
	}
	if !report.Settings.ForecastByGroup {
		t.Fatalf("decoded %+v", report.Settings)
	}

	if _, err := c.UpdateCostReport(context.Background(), "ws_1", "rpt_1", &UpdateCostReportInput{
		Settings: &CostReportSettingsInput{},
	}); err != nil {
		t.Fatal(err)
	}
	kept, _ := (*got)[len(*got)-1].Body["settings"].(map[string]any)
	if _, sent := kept["forecastByGroup"]; sent {
		t.Fatalf("sent %v, want no forecastByGroup on an update that names none", kept)
	}

	data, err := c.GetCostReportData(context.Background(), "ws_1", "rpt_1")
	if err != nil {
		t.Fatal(err)
	}
	if len(data.ForecastGroups) != 1 || data.ForecastGroups[0].Keys[0] != "Amazon EC2" ||
		len(data.ForecastGroups[0].Series) != 1 || data.ForecastGroups[0].Series[0].Amount != "10.00000000" {
		t.Fatalf("decoded %+v", data.ForecastGroups)
	}
}

func TestCostReportUnitCostTargetIsSentAndReadWithWhereTheAverageSits(t *testing.T) {
	read := `{"id":"rpt_1","title":"Per customer","settings":{"unitCostMetricId":"bm_1","unitCostTargetMin":"1.00000000","unitCostTargetMax":"2.00000000"}}`
	c, got := testClient(t, stub{201, read}, stub{200, read},
		stub{200, `{"summary":{},"series":[],"breakdown":[],
			"unitCost":{"metricId":"bm_1","name":"Customers","unit":"customer","calculation":"perUnit","scale":1,
				"average":"2.50000000","targetMin":"1.00000000","targetMax":"2.00000000","targetState":"above","series":[]}}`})

	metric, low, high := "bm_1", Decimal("1"), Decimal("2")
	report, err := c.CreateCostReport(context.Background(), &CreateCostReportInput{
		Title:    "Per customer",
		Settings: &CostReportSettingsInput{UnitCostMetricID: &metric, UnitCostTargetMin: &low, UnitCostTargetMax: &high},
	})
	if err != nil {
		t.Fatal(err)
	}
	settings, _ := (*got)[0].Body["settings"].(map[string]any)
	if settings["unitCostTargetMin"] != "1" || settings["unitCostTargetMax"] != "2" {
		t.Fatalf("sent %v", settings)
	}
	if report.Settings.UnitCostTargetMin == nil || *report.Settings.UnitCostTargetMin != "1.00000000" ||
		report.Settings.UnitCostTargetMax == nil || *report.Settings.UnitCostTargetMax != "2.00000000" {
		t.Fatalf("decoded %+v", report.Settings)
	}

	data, err := c.GetCostReportData(context.Background(), "ws_1", "rpt_1")
	if err != nil {
		t.Fatal(err)
	}
	unit := data.UnitCost
	if unit == nil || unit.TargetState == nil || *unit.TargetState != UnitCostTargetAbove ||
		unit.TargetMin == nil || *unit.TargetMin != "1.00000000" || unit.TargetMax == nil || *unit.TargetMax != "2.00000000" {
		t.Fatalf("decoded %+v", unit)
	}
}

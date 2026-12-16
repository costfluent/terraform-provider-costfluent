package costfluent

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"sync/atomic"
	"testing"
)

// Coverage reads an inclusive window of days and answers it as it was read: endDate is the last
// day counted, not the day after it.
func TestGetAllocationCoverageReadsAnInclusiveWindow(t *testing.T) {
	c, got := testClient(t, stub{200, `{"startDate":"2026-09-01","endDate":"2026-09-30","costBasis":"AmortizedCost",
		"currencies":[{"billingCurrency":"EUR","totalCost":"100","directCost":"60","sharedCost":"30",
		"undistributedSharedCost":"0","unallocatedCost":"10","unallocatedRecordCount":2,"recordCount":20,
		"coverage":0.9,"segments":[]}]}`})

	coverage, err := c.GetAllocationCoverage(context.Background(), "ws_1", "2026-09-01", "2026-09-30", "AmortizedCost")
	if err != nil {
		t.Fatal(err)
	}
	ex := (*got)[0]
	wantRequest(t, ex, "GET", "/v1/allocation/coverage")
	wantQuery(t, ex, "workspaceId", "ws_1")
	wantQuery(t, ex, "startDate", "2026-09-01")
	wantQuery(t, ex, "endDate", "2026-09-30")
	wantQuery(t, ex, "costBasis", "AmortizedCost")
	for _, gone := range []string{"windowStart", "windowEndExclusive"} {
		if _, sent := ex.Query[gone]; sent {
			t.Errorf("sent %s, which the API no longer reads", gone)
		}
	}
	if coverage.StartDate != "2026-09-01" || coverage.EndDate != "2026-09-30" || coverage.CostBasis != "AmortizedCost" {
		t.Fatalf("decoded window %+v", coverage)
	}
	if len(coverage.Currencies) != 1 || !coverage.Currencies[0].UnallocatedCost.Equal("10") {
		t.Fatalf("decoded currencies %+v", coverage.Currencies)
	}
}

// Each shared pool reads with its method, every share in split order and the residual the last
// share absorbed, all exact.
func TestGetAllocationCoverageReadsThePools(t *testing.T) {
	c, _ := testClient(t, stub{200, `{"startDate":"2026-09-01","endDate":"2026-09-30","costBasis":"ActualCost",
		"currencies":[{"billingCurrency":"EUR","totalCost":"100","directCost":"0","sharedCost":"100",
		"undistributedSharedCost":"0","unallocatedCost":"0","unallocatedRecordCount":0,"recordCount":3,
		"coverage":1,"segments":[],"pools":[{"segmentId":"seg_3","label":"Cluster","method":"even",
		"cost":"100","distributedCost":"100","residual":"0.00000001","recordCount":3,
		"shares":[{"segmentId":"seg_1","share":"33.33333333"},{"segmentId":"seg_2","share":"33.33333333"},
		{"segmentId":"seg_4","share":"33.33333334"}]}]}]}`})

	coverage, err := c.GetAllocationCoverage(context.Background(), "ws_1", "2026-09-01", "2026-09-30", "")
	if err != nil {
		t.Fatal(err)
	}
	pools := coverage.Currencies[0].Pools
	if len(pools) != 1 || pools[0].SegmentID != "seg_3" || pools[0].Label != "Cluster" ||
		pools[0].Method != SegmentSplitEven || pools[0].RecordCount != 3 ||
		pools[0].Cost != "100" || pools[0].DistributedCost != "100" || pools[0].Residual != "0.00000001" {
		t.Fatalf("decoded pools %+v", pools)
	}
	shares := pools[0].Shares
	if len(shares) != 3 || shares[2].SegmentID != "seg_4" || shares[2].Share != "33.33333334" {
		t.Fatalf("decoded shares %+v", shares)
	}
}

// A metric pool reads its undistributed cost by reason and the groups it does not weigh; any
// other pool reads none.
func TestGetAllocationCoverageReadsAMetricPoolsUndistributedBreakdown(t *testing.T) {
	c, _ := testClient(t, stub{200, `{"startDate":"2026-09-01","endDate":"2026-09-30","costBasis":"ActualCost",
		"currencies":[{"billingCurrency":"EUR","totalCost":"60","directCost":"0","sharedCost":"60",
		"undistributedSharedCost":"20","unallocatedCost":"20","unallocatedRecordCount":2,"recordCount":3,
		"coverage":0.66666667,"segments":[],"pools":[{"segmentId":"seg_3","label":"GKE nodes","method":"metric",
		"cost":"60","distributedCost":"40","residual":"0","recordCount":3,
		"shares":[{"segmentId":"seg_1","share":"40"}],
		"undistributed":{"unmappedLabels":"5","noUsage":"13","emptyJoinValue":"2",
		"groupsWithoutUsage":[{"values":["c2","p2"],"cost":"13","beyondCap":false}],
		"groupsBeyondCap":3,"beyondCapShare":0.05}},
		{"segmentId":"seg_4","label":"","method":"proportional","cost":"0","distributedCost":"0","residual":"0",
		"recordCount":0,"shares":[],"undistributed":null}]}]}`})

	coverage, err := c.GetAllocationCoverage(context.Background(), "ws_1", "2026-09-01", "2026-09-30", "")
	if err != nil {
		t.Fatal(err)
	}
	pools := coverage.Currencies[0].Pools
	undistributed := pools[0].Undistributed
	if undistributed == nil || undistributed.UnmappedLabels != "5" || undistributed.NoUsage != "13" ||
		undistributed.EmptyJoinValue != "2" || undistributed.GroupsBeyondCap != 3 || undistributed.BeyondCapShare != 0.05 {
		t.Fatalf("decoded undistributed %+v", undistributed)
	}
	if len(undistributed.GroupsWithoutUsage) != 1 || undistributed.GroupsWithoutUsage[0].Cost != "13" ||
		undistributed.GroupsWithoutUsage[0].BeyondCap || len(undistributed.GroupsWithoutUsage[0].Values) != 2 ||
		undistributed.GroupsWithoutUsage[0].Values[1] != "p2" {
		t.Fatalf("decoded groups without usage %+v", undistributed.GroupsWithoutUsage)
	}
	if pools[1].Undistributed != nil {
		t.Fatalf("a proportional pool decoded a breakdown %+v", pools[1].Undistributed)
	}
}

func TestGetAllocationCoverageDefaultsToActualCost(t *testing.T) {
	c, got := testClient(t, stub{200, `{"startDate":"2026-09-01","endDate":"2026-09-01","costBasis":"ActualCost","currencies":[]}`})

	if _, err := c.GetAllocationCoverage(context.Background(), "ws_1", "2026-09-01", "2026-09-01", ""); err != nil {
		t.Fatal(err)
	}
	wantQuery(t, (*got)[0], "costBasis", "ActualCost")
}

func TestPreviewAllocationRuleSendsTheCandidateAndReadsEachCurrency(t *testing.T) {
	c, got := testClient(t, stub{200, `[{"billingCurrency":"USD","movedCost":"450.00000000","movedRecordCount":10,
		"coverageBefore":0.2,"coverageAfter":0.8,"segmentChanges":[
		{"name":"Platform","costCentre":"CC-1","allocatedBefore":"0","allocatedAfter":"450.00000000","delta":"450.00000000"},
		{"name":"Data","costCentre":"CC-2","allocatedBefore":"150.00000000","allocatedAfter":"0","delta":"-150.00000000"}],
		"matchedCost":"600.00000000","claimedEarlier":[{"ruleId":"alr_1","name":"All compute","cost":"150.00000000"}]}]`})

	priority := 5
	preview, err := c.PreviewAllocationRule(context.Background(), &PreviewAllocationRuleInput{
		StartDate: "2026-03-01", EndDate: "2026-03-31", Filter: "costs.resource_name LIKE 'web-%'",
		SegmentID: "seg_1", Priority: &priority,
	})
	if err != nil {
		t.Fatal(err)
	}
	g := (*got)[0]
	wantRequest(t, g, "POST", "/v1/allocation/rules/preview")
	for key, want := range map[string]any{
		"workspaceId": "ws_default", "startDate": "2026-03-01", "endDate": "2026-03-31",
		"filter": "costs.resource_name LIKE 'web-%'", "segmentId": "seg_1", "priority": float64(5),
	} {
		wantBody(t, g, key, want)
	}
	if len(preview) != 1 || preview[0].BillingCurrency != "USD" || preview[0].MovedCost != "450.00000000" ||
		preview[0].MovedRecordCount != 10 || preview[0].CoverageAfter != 0.8 {
		t.Fatalf("preview = %+v", preview)
	}
	if taken := preview[0].SegmentChanges[1]; taken.Name != "Data" || taken.Delta != "-150.00000000" {
		t.Errorf("second segment = %+v, want Data giving up 150", taken)
	}
	if preview[0].MatchedCost != "600.00000000" || len(preview[0].ClaimedEarlier) != 1 ||
		preview[0].ClaimedEarlier[0].RuleID != "alr_1" || preview[0].ClaimedEarlier[0].Cost != "150.00000000" {
		t.Errorf("overlap = %s %+v, want 600 matched and alr_1 claiming 150", preview[0].MatchedCost, preview[0].ClaimedEarlier)
	}
}

func TestPreviewAllocationRuleLeavesAnUnsetPriorityToTheAPI(t *testing.T) {
	c, got := testClient(t, stub{200, `[]`})

	preview, err := c.PreviewAllocationRule(context.Background(), &PreviewAllocationRuleInput{
		WorkspaceID: "ws_1", StartDate: "2026-03-01", EndDate: "2026-03-31", Filter: "x", SegmentID: "seg_1",
	})
	if err != nil {
		t.Fatal(err)
	}
	wantBody(t, (*got)[0], "workspaceId", "ws_1")
	if v, sent := (*got)[0].Body["priority"]; sent {
		t.Errorf("sent priority %v, want the API's default", v)
	}
	if len(preview) != 0 {
		t.Errorf("preview = %+v, want none: a rule that moves nothing in any currency", preview)
	}
}

func TestTraceCostLineSendsTheLineAndReadsEachBranch(t *testing.T) {
	c, got := testClient(t, stub{200, `{"virtualTags":[
		{"virtualTagId":"vt_1","key":"environment","value":"production","source":"collapsedKey","tagKey":"env","valueMapped":true},
		{"virtualTagId":"vt_2","key":"team","value":"data","source":"rule","ruleIndex":0,"valueMapped":false}],
		"draft":{"virtualTagId":"vt_1","key":"environment","value":"drafted","source":"default","valueMapped":false},
		"allocation":{"ruleId":"alr_1","ruleName":"All compute","segmentId":"seg_1","segmentName":"Compute","segmentShared":true,
			"metricPool":{"group":["c1","p1"],"weighedBy":"2026-03-01","shares":[{"segmentId":"seg_2","share":0.75}],"unmapped":0.25,"reason":null}},
		"candidateClaims":true,
		"lookups":[
		{"lookupId":"alk_1","lookupName":"Owners","column":"team","value":"platform","source":"entry",
			"entryKey":"Amazon EC2","validFrom":"2026-03-01","validUntil":null},
		{"lookupId":"alk_1","lookupName":"Owners","column":"owner","value":"nobody","source":"default",
			"entryKey":null,"validFrom":null,"validUntil":null}]}`})

	trace, err := c.TraceCostLine(context.Background(), &TraceCostLineInput{
		Row: TraceCostLineRow{Provider: ProviderKeyAws, ServiceName: "Amazon EC2", ChargeDate: "2026-03-01",
			Tags: []TraceCostLineTag{{Key: "env", Value: "Prod"}}, UsageUnit: "Hours"},
		DraftVirtualTagID: "vt_1",
		CandidateRule:     &TraceCandidateRule{Filter: "costs.service = 'Amazon EC2'", SegmentID: "seg_2", Priority: 10},
	})
	if err != nil {
		t.Fatal(err)
	}
	g := (*got)[0]
	wantRequest(t, g, "POST", "/v1/allocation/trace")
	wantBody(t, g, "workspaceId", "ws_default")
	wantBody(t, g, "draftVirtualTagId", "vt_1")
	row, _ := g.Body["row"].(map[string]any)
	if row["provider"] != "aws" || row["serviceName"] != "Amazon EC2" || row["chargeDate"] != "2026-03-01" ||
		row["usageUnit"] != "Hours" {
		t.Errorf("row = %v", row)
	}
	if _, sent := row["region"]; sent {
		t.Errorf("sent an empty region: %v", row)
	}
	rule, _ := g.Body["candidateRule"].(map[string]any)
	if rule["segmentId"] != "seg_2" || rule["priority"] != float64(10) {
		t.Errorf("candidateRule = %v", rule)
	}
	if len(trace.VirtualTags) != 2 || trace.VirtualTags[0].TagKey != "env" || !trace.VirtualTags[0].ValueMapped ||
		trace.VirtualTags[1].RuleIndex == nil || *trace.VirtualTags[1].RuleIndex != 0 {
		t.Errorf("virtual tags = %+v", trace.VirtualTags)
	}
	if trace.Draft == nil || trace.Draft.Value != "drafted" || trace.Allocation.RuleID != "alr_1" ||
		trace.CandidateClaims == nil || !*trace.CandidateClaims {
		t.Errorf("trace = %+v", trace)
	}
	wantPool := &TracedMetricPool{Group: []string{"c1", "p1"}, WeighedBy: "2026-03-01",
		Shares: []TracedMetricShare{{SegmentID: "seg_2", Share: 0.75}}, Unmapped: 0.25}
	if !reflect.DeepEqual(trace.Allocation.MetricPool, wantPool) {
		t.Errorf("metric pool = %+v, want %+v", trace.Allocation.MetricPool, wantPool)
	}
	want := []TracedLookupColumn{
		{LookupID: "alk_1", LookupName: "Owners", Column: "team", Value: "platform", Source: "entry",
			EntryKey: "Amazon EC2", ValidFrom: "2026-03-01"},
		{LookupID: "alk_1", LookupName: "Owners", Column: "owner", Value: "nobody", Source: "default"},
	}
	if !reflect.DeepEqual(trace.Lookups, want) {
		t.Errorf("lookups = %+v, want %+v", trace.Lookups, want)
	}
}

func TestTraceCostLineSendsNeitherDraftNorCandidateUnnamed(t *testing.T) {
	c, got := testClient(t, stub{200, `{"virtualTags":[],"allocation":{}}`})

	trace, err := c.TraceCostLine(context.Background(), &TraceCostLineInput{WorkspaceID: "ws_1", Row: TraceCostLineRow{ServiceName: "Amazon S3"}})
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"draftVirtualTagId", "candidateRule"} {
		if v, sent := (*got)[0].Body[key]; sent {
			t.Errorf("sent %s %v, want it left out", key, v)
		}
	}
	if trace.Allocation.RuleID != "" || trace.Allocation.MetricPool != nil || trace.Draft != nil || trace.CandidateClaims != nil {
		t.Errorf("trace = %+v, want no claim, draft or candidate", trace)
	}
}

// A preview stores nothing, but it is a POST without an Idempotency-Key: the transport resends it
// after a rate limit, which refuses before any endpoint runs, and never after a server error, where
// it cannot tell the preview did not run.
func TestAllocationAndVirtualTagPreviewsAreResentAfterARateLimitOnly(t *testing.T) {
	previews := map[string]struct {
		answer string
		call   func(*Client) error
	}{
		"allocation rule": {`[]`, func(c *Client) error {
			_, err := c.PreviewAllocationRule(context.Background(), &PreviewAllocationRuleInput{WorkspaceID: "ws_1"})
			return err
		}},
		"cost line trace": {`{"virtualTags":[],"allocation":{}}`, func(c *Client) error {
			_, err := c.TraceCostLine(context.Background(), &TraceCostLineInput{WorkspaceID: "ws_1"})
			return err
		}},
		"virtual tag": {`{"startDate":"2026-03-01","endDate":"2026-03-31","values":[],"presentation":{}}`, func(c *Client) error {
			_, err := c.PreviewVirtualTag(context.Background(), &PreviewVirtualTagInput{WorkspaceID: "ws_1", Key: "team"})
			return err
		}},
	}
	for name, preview := range previews {
		for _, tc := range []struct {
			name   string
			status int
			want   int32
		}{
			{"rate limited", http.StatusTooManyRequests, 2},
			{"server error", http.StatusBadGateway, 1},
		} {
			t.Run(name+" "+tc.name, func(t *testing.T) {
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
					_, _ = io.WriteString(w, preview.answer)
				})
				recordSleeps(c)

				err := preview.call(c)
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
}

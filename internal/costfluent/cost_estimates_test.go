package costfluent

import (
	"context"
	"io"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
)

const plannedJSON = `"planned":{"monthlyCostBefore":"10.00000000","monthlyCostAfter":"35.12345678",
	"monthlyChange":"25.12345678","unpricedResources":1}`

// An amount goes out as the decimal string it was written as, an unpriced cost and every unset
// optional field are not sent at all, and the workspace falls back to the client's default.
func TestSubmitCostEstimateSendsTheEstimateAndReadsTheCreatedReceipt(t *testing.T) {
	c, got := testClient(t, stub{201, `{"id":"est_aaaaaaaaaaaaaaaaaaaaaa","state":"proposed",` + plannedJSON + `}`})

	receipt, err := c.SubmitCostEstimate(context.Background(), &SubmitCostEstimateInput{
		Repository: "acme/infra", PullRequest: 42, Source: "infracost", SourceVersion: "0.10.41",
		Commit: "0123abc", URL: "https://github.com/acme/infra/pull/42", Currency: "EUR",
		Tag: &CostEstimateTag{Key: "costfluent-estimate", Value: "acme-infra-42"},
		Resources: []CostEstimateResource{
			{Address: "aws_instance.web", Type: "aws_instance", Change: CostEstimateChangeReplace,
				MonthlyCostBefore: ptr[Decimal]("10.00000000"), MonthlyCostAfter: ptr[Decimal]("35.12345678"),
				ResourceIDs: []string{"i-0abc"}},
			{Address: "aws_s3_bucket.logs", Type: "aws_s3_bucket", Change: CostEstimateChangeCreate},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	g := (*got)[0]
	wantRequest(t, g, "POST", "/v1/cost-estimates")
	if len(g.Query) != 0 {
		t.Errorf("query %v, want none: the workspace goes in the body", g.Query)
	}
	for key, want := range map[string]any{
		"workspaceId": "ws_default", "repository": "acme/infra", "pullRequest": float64(42),
		"source": "infracost", "sourceVersion": "0.10.41", "commit": "0123abc",
		"url": "https://github.com/acme/infra/pull/42", "currency": "EUR",
	} {
		wantBody(t, g, key, want)
	}
	if _, sent := g.Body["plan"]; sent {
		t.Errorf("sent plan on a pull request's estimate: %v", g.Body)
	}
	if tag, _ := g.Body["tag"].(map[string]any); tag["key"] != "costfluent-estimate" || tag["value"] != "acme-infra-42" {
		t.Errorf("tag = %v", g.Body["tag"])
	}
	resources, _ := g.Body["resources"].([]any)
	if len(resources) != 2 {
		t.Fatalf("resources = %v, want two", g.Body["resources"])
	}
	priced, _ := resources[0].(map[string]any)
	for key, want := range map[string]any{
		"address": "aws_instance.web", "type": "aws_instance", "change": "replace",
		"monthlyCostBefore": "10.00000000", "monthlyCostAfter": "35.12345678",
	} {
		if priced[key] != want {
			t.Errorf("first resource %s = %#v, want %#v", key, priced[key], want)
		}
	}
	if ids, _ := priced["resourceIds"].([]any); len(ids) != 1 || ids[0] != "i-0abc" {
		t.Errorf("first resource ids = %v", priced["resourceIds"])
	}
	if unpriced, _ := resources[1].(map[string]any); len(unpriced) != 3 {
		t.Errorf("second resource %v, want only address, type and change", unpriced)
	}

	if receipt.ID != "est_aaaaaaaaaaaaaaaaaaaaaa" || receipt.State != CostEstimateStateProposed ||
		!receipt.Created || receipt.Replayed || receipt.AppliedOn != nil || receipt.Planned == nil {
		t.Fatalf("decoded %+v", receipt)
	}
	if p := *receipt.Planned; p.MonthlyCostBefore != "10.00000000" || p.MonthlyCostAfter != "35.12345678" ||
		p.MonthlyChange != "25.12345678" || p.UnpricedResources != 1 {
		t.Fatalf("planned %+v", p)
	}
}

// A later post for the same reference replaces the estimate and answers 200; an API older than
// the receipt's totals answers without planned.
func TestSubmitCostEstimateReadsAReplacedEstimateWithoutTotals(t *testing.T) {
	c, got := testClient(t, stub{200, `{"id":"est_aaaaaaaaaaaaaaaaaaaaaa","state":"proposed"}`})

	receipt, err := c.SubmitCostEstimate(context.Background(), &SubmitCostEstimateInput{
		WorkspaceID: "ws_1", Plan: "nightly", Source: "infracost", Currency: "USD",
		Resources: []CostEstimateResource{{Address: "aws_instance.web", Type: "aws_instance", Change: CostEstimateChangeDelete}},
	})
	if err != nil {
		t.Fatal(err)
	}
	g := (*got)[0]
	wantBody(t, g, "workspaceId", "ws_1")
	wantBody(t, g, "plan", "nightly")
	for _, key := range []string{"repository", "pullRequest", "tag", "url"} {
		if _, sent := g.Body[key]; sent {
			t.Errorf("sent %s on a named plan's estimate: %v", key, g.Body)
		}
	}
	if receipt.Created || receipt.Planned != nil || receipt.State != CostEstimateStateProposed {
		t.Fatalf("decoded %+v, want a replaced estimate without totals", receipt)
	}
}

// A post whose first answer is lost is resent under the same key, and the API's replay of the
// stored estimate is marked, so the caller knows it was stored once.
func TestSubmitCostEstimateMarksAReplayedAnswer(t *testing.T) {
	var posts atomic.Int32
	var mu sync.Mutex
	var keys []string
	c := retryingClient(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		keys = append(keys, r.Header.Get(idempotencyKeyHeader))
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if posts.Add(1) == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.Header().Set(replayedHeader, "true")
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{"id":"est_aaaaaaaaaaaaaaaaaaaaaa","state":"proposed"}`)
	})

	receipt, err := c.SubmitCostEstimate(context.Background(), &SubmitCostEstimateInput{
		WorkspaceID: "ws_1", Plan: "nightly", Source: "infracost", Currency: "USD",
		Resources: []CostEstimateResource{{Address: "a", Type: "t", Change: CostEstimateChangeCreate}},
	})
	if err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if !receipt.Replayed || !receipt.Created || len(keys) != 2 || keys[0] == "" || keys[1] != keys[0] {
		t.Fatalf("receipt %+v after keys %q, want the replay marked and one key on both attempts", receipt, keys)
	}
}

// An estimate whose change was applied takes no new post: the conflict is returned, not retried.
func TestSubmitCostEstimateReturnsAnAppliedEstimateAsAConflict(t *testing.T) {
	var posts atomic.Int32
	c := retryingClient(t, func(w http.ResponseWriter, _ *http.Request) {
		posts.Add(1)
		w.Header().Set("Content-Type", "application/problem+json")
		w.WriteHeader(http.StatusConflict)
		_, _ = io.WriteString(w, `{"title":"Conflict","status":409,"code":"conflict","detail":"The estimate was already applied."}`)
	})

	_, err := c.SubmitCostEstimate(context.Background(), &SubmitCostEstimateInput{
		WorkspaceID: "ws_1", Plan: "nightly", Source: "infracost", Currency: "USD",
		Resources: []CostEstimateResource{{Address: "a", Type: "t", Change: CostEstimateChangeCreate}},
	})
	if !IsConflict(err) || posts.Load() != 1 {
		t.Fatalf("err %v after %d posts, want one conflict", err, posts.Load())
	}
}

func TestSubmitCostEstimateReturnsARefusedEstimateAsABadRequest(t *testing.T) {
	c, _ := testClient(t, stub{400, `{"status":400,"title":"Bad Request","code":"validation_error",
		"detail":"currency must be a currency Costfluent supports."}`})

	_, err := c.SubmitCostEstimate(context.Background(), &SubmitCostEstimateInput{
		Plan: "nightly", Source: "infracost", Currency: "XXX",
		Resources: []CostEstimateResource{{Address: "a", Type: "t", Change: CostEstimateChangeCreate}},
	})
	if !IsBadRequest(err) {
		t.Fatalf("err = %v, want a bad request", err)
	}
}

func TestApplyCostEstimateSendsTheAppliedIdsAndReadsTheReceipt(t *testing.T) {
	c, got := testClient(t, stub{200, `{"id":"est_aaaaaaaaaaaaaaaaaaaaaa","state":"applied","appliedOn":"2026-11-09",` + plannedJSON + `}`})

	receipt, err := c.ApplyCostEstimate(context.Background(), &ApplyCostEstimateInput{
		Repository: "acme/infra", PullRequest: 42,
		Resources: []AppliedResource{{Address: "aws_instance.web", ResourceIDs: []string{"i-0def", "arn:aws:ec2:eu-central-1:1:instance/i-0def"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	g := (*got)[0]
	wantRequest(t, g, "POST", "/v1/cost-estimates/apply")
	wantBody(t, g, "workspaceId", "ws_default")
	wantBody(t, g, "repository", "acme/infra")
	wantBody(t, g, "pullRequest", float64(42))
	resources, _ := g.Body["resources"].([]any)
	applied, _ := resources[0].(map[string]any)
	if ids, _ := applied["resourceIds"].([]any); len(resources) != 1 || applied["address"] != "aws_instance.web" || len(ids) != 2 {
		t.Fatalf("resources = %v", g.Body["resources"])
	}
	if receipt.State != CostEstimateStateApplied || receipt.AppliedOn == nil || *receipt.AppliedOn != "2026-11-09" ||
		receipt.Created || receipt.Planned == nil || receipt.Planned.MonthlyChange != "25.12345678" {
		t.Fatalf("decoded %+v", receipt)
	}
}

// The apply operation declares no Idempotency-Key, so it carries none, and a 5xx is returned
// rather than resent: the client cannot tell whether the apply was recorded.
func TestApplyCostEstimateCarriesNoKeyAndIsNotResentAfterAServerError(t *testing.T) {
	var posts atomic.Int32
	var key atomic.Value
	c := retryingClient(t, func(w http.ResponseWriter, r *http.Request) {
		posts.Add(1)
		key.Store(r.Header.Get(idempotencyKeyHeader))
		w.Header().Set("Content-Type", "application/problem+json")
		w.WriteHeader(http.StatusBadGateway)
		_, _ = io.WriteString(w, `{"title":"Bad Gateway","status":502}`)
	})

	_, err := c.ApplyCostEstimate(context.Background(), &ApplyCostEstimateInput{WorkspaceID: "ws_1", Plan: "nightly"})
	if StatusCode(err) != http.StatusBadGateway || posts.Load() != 1 || key.Load() != "" {
		t.Fatalf("err %v after %d posts with key %q, want one 502 and no key", err, posts.Load(), key.Load())
	}
}

func TestApplyCostEstimateReturnsAnApplyWithOtherIdsAsAConflict(t *testing.T) {
	c, _ := testClient(t, stub{409, `{"title":"Conflict","status":409,"code":"conflict"}`})

	_, err := c.ApplyCostEstimate(context.Background(), &ApplyCostEstimateInput{Plan: "nightly"})
	if !IsConflict(err) {
		t.Fatalf("err = %v, want a conflict", err)
	}
}

func TestCostEstimateChangesMatchTheContract(t *testing.T) {
	wantContractValues(t, "CostEstimateChange", CostEstimateChanges())
}

func TestCostEstimateStatesMatchTheContract(t *testing.T) {
	wantContractValues(t, "CostEstimateState", CostEstimateStates())
}

// A list leaves each estimate's resources out; a pull request's estimate names no plan.
func TestListCostEstimatesSendsItsFiltersAndReadsOnePage(t *testing.T) {
	c, got := testClient(t, stub{200, `{"links":{"self":"/v1/cost-estimates?page=1","next":"/v1/cost-estimates?page=2"},
		"data":[{"id":"est_1","workspaceId":"wsp_1","repository":"acme/infra","pullRequest":42,"plan":null,"source":"infracost",
		"sourceVersion":"0.10.41","commit":"0123abc","url":"https://github.com/acme/infra/pull/42","currency":"EUR",
		"tag":{"key":"costfluent-estimate","value":"acme-infra-42"},"state":"reconciled","appliedOn":"2026-09-01",
		"outcome":"reconciled",` + plannedJSON + `,"actual":{"monthlyCostBefore":"10.00000000","monthlyCostAfter":"40.00000000",
		"monthlyChange":"30.00000000","monthlyVariance":"4.87654322","billingCurrency":"USD","exchangeRate":"0.92000000"},
		"resourceCount":2,"resources":null,"createdAt":"2026-08-30T10:00:00Z","updatedAt":"2026-08-31T10:00:00Z",
		"closedAt":"2026-10-02T00:00:00Z"}]}`})

	estimates, err := c.ListCostEstimates(context.Background(), "ws_1", &ListCostEstimatesOptions{
		State: CostEstimateStateReconciled, Repository: "acme/infra", PullRequest: 42, Plan: "nightly",
		PageOptions: PageOptions{Page: 1, Limit: 10},
	})
	if err != nil {
		t.Fatal(err)
	}
	g := (*got)[0]
	wantRequest(t, g, "GET", "/v1/cost-estimates")
	for key, want := range map[string]string{
		"workspaceId": "ws_1", "state": "reconciled", "repository": "acme/infra", "pullRequest": "42", "plan": "nightly",
		"page": "1", "limit": "10",
	} {
		wantQuery(t, g, key, want)
	}
	if !estimates.Links.HasNextPage() || len(estimates.Data) != 1 {
		t.Fatalf("decoded %+v", estimates)
	}
	e := estimates.Data[0]
	if e.ID != "est_1" || e.WorkspaceID != "wsp_1" || e.Repository == nil || *e.Repository != "acme/infra" ||
		e.PullRequest == nil || *e.PullRequest != 42 || e.Plan != nil || e.Source != "infracost" || e.Currency != "EUR" ||
		e.Tag == nil || e.Tag.Value != "acme-infra-42" || e.State != CostEstimateStateReconciled ||
		e.AppliedOn == nil || *e.AppliedOn != "2026-09-01" || e.Outcome == nil || *e.Outcome != CostEstimateOutcomeReconciled ||
		e.Planned.MonthlyChange != "25.12345678" || e.Planned.UnpricedResources != 1 || e.ResourceCount != 2 ||
		e.Resources != nil || e.UpdatedAt == nil || e.ClosedAt == nil {
		t.Fatalf("decoded %+v", e)
	}
	if e.Actual == nil || e.Actual.MonthlyVariance != "4.87654322" || e.Actual.BillingCurrency == nil ||
		*e.Actual.BillingCurrency != "USD" || e.Actual.ExchangeRate == nil || *e.Actual.ExchangeRate != "0.92000000" {
		t.Fatalf("decoded actual %+v", e.Actual)
	}
}

func TestListCostEstimatesWithoutOptionsSendsOnlyTheWorkspace(t *testing.T) {
	c, got := testClient(t, stub{200, `{"links":{"self":"/v1/cost-estimates"},"data":[]}`})

	if _, err := c.ListCostEstimates(context.Background(), "", nil); err != nil {
		t.Fatal(err)
	}
	g := (*got)[0]
	wantQuery(t, g, "workspaceId", "ws_default")
	if len(g.Query) != 1 {
		t.Errorf("query %v, want the workspace alone", g.Query)
	}
}

// An open estimate has no outcome and no measured figures; each resource carries its planned cost,
// nil when unpriced, and once reconciled whether the reconciliation found it.
func TestGetCostEstimateReadsEachResource(t *testing.T) {
	c, got := testClient(t, stub{200, `{"id":"est_1","workspaceId":"wsp_1","repository":null,"pullRequest":null,"plan":"nightly",
		"source":"infracost","sourceVersion":null,"commit":null,"url":null,"currency":"EUR","tag":null,"state":"applied",
		"appliedOn":"2026-09-01","outcome":null,` + plannedJSON + `,"actual":null,"resourceCount":2,
		"resources":[{"address":"aws_instance.web","type":"aws_instance","change":"replace","monthlyCostBefore":"10.00000000",
		"monthlyCostAfter":"35.12345678","plannedChange":"25.12345678","resourceIds":["i-0abc"],"appliedResourceIds":["i-0def"],
		"match":"matched","actualMonthlyCostBefore":"10.00000000","actualMonthlyCostAfter":"40.00000000","actualChange":"30.00000000"},
		{"address":"aws_s3_bucket.logs","type":"aws_s3_bucket","change":"create","monthlyCostBefore":null,"monthlyCostAfter":null,
		"plannedChange":null,"resourceIds":[],"appliedResourceIds":[],"match":null,"actualMonthlyCostBefore":null,
		"actualMonthlyCostAfter":null,"actualChange":null}],"createdAt":"2026-08-30T10:00:00Z","updatedAt":null,"closedAt":null}`})

	estimate, err := c.GetCostEstimate(context.Background(), "est_1")
	if err != nil {
		t.Fatal(err)
	}
	g := (*got)[0]
	wantRequest(t, g, "GET", "/v1/cost-estimates/est_1")
	// The estimate's id names its workspace; the operation takes none.
	if len(g.Query) != 0 {
		t.Errorf("query %v, want none", g.Query)
	}
	if estimate.Plan == nil || *estimate.Plan != "nightly" || estimate.Repository != nil || estimate.Tag != nil ||
		estimate.Outcome != nil || estimate.Actual != nil || estimate.State != CostEstimateStateApplied || len(estimate.Resources) != 2 {
		t.Fatalf("decoded %+v", estimate)
	}
	web, logs := estimate.Resources[0], estimate.Resources[1]
	if web.Address != "aws_instance.web" || web.Change != CostEstimateChangeReplace || web.PlannedChange == nil ||
		*web.PlannedChange != "25.12345678" || web.AppliedResourceIDs[0] != "i-0def" || web.Match == nil ||
		*web.Match != CostEstimateLineMatched || web.ActualChange == nil || *web.ActualChange != "30.00000000" {
		t.Fatalf("decoded %+v", web)
	}
	if logs.MonthlyCostAfter != nil || logs.PlannedChange != nil || logs.Match != nil || logs.ActualMonthlyCostAfter != nil ||
		len(logs.ResourceIDs) != 0 {
		t.Fatalf("decoded %+v", logs)
	}
}

func TestCostEstimateOutcomesMatchTheContract(t *testing.T) {
	wantContractValues(t, "CostEstimateOutcome", CostEstimateOutcomes())
}

func TestCostEstimateLineMatchesMatchTheContract(t *testing.T) {
	wantContractValues(t, "CostEstimateLineMatch", CostEstimateLineMatches())
}

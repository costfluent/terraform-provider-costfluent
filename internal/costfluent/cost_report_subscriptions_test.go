package costfluent

import (
	"context"
	"errors"
	"io"
	"net/http"
	"sync/atomic"
	"testing"
)

const subscriptionJSON = `{"id":"crs_1","costReportId":"rpt_1","name":"Weekly","scheduleType":"weekly",
	"deliveryHour":9,"timeZone":"Europe/Berlin","appIds":["app_1"],"isActive":true}`

func TestCreateCostReportSubscriptionReadsItBackInItsWorkspace(t *testing.T) {
	c, got := testClient(t, stub{201, `{"id":"crs_1","name":"Weekly"}`}, stub{200, subscriptionJSON})

	sub, err := c.CreateCostReportSubscription(context.Background(), &CreateCostReportSubscriptionInput{
		WorkspaceID: "wsp_1", CostReportID: "rpt_1", Name: "Weekly", ScheduleType: "weekly", AppIDs: []string{"app_1"},
	})
	if err != nil {
		t.Fatal(err)
	}
	wantRequest(t, (*got)[0], "POST", "/v1/cost-report-subscriptions")
	wantBody(t, (*got)[0], "workspaceId", "wsp_1")
	if _, sent := (*got)[0].Body["deliveryHour"]; sent {
		t.Errorf("an unset hour was sent: %v", (*got)[0].Body)
	}
	wantRequest(t, (*got)[1], "GET", "/v1/cost-report-subscriptions/crs_1")
	wantQuery(t, (*got)[1], "workspaceId", "wsp_1")
	if sub.TimeZone != "Europe/Berlin" || sub.AppIDs[0] != "app_1" {
		t.Fatalf("decoded %+v", sub)
	}
}

func TestUpdateCostReportSubscriptionReturnsWhatItsPatchAnswered(t *testing.T) {
	c, got := testClient(t, stub{200, subscriptionJSON})

	hour := 7
	sub, err := c.UpdateCostReportSubscription(context.Background(), "crs_1", &UpdateCostReportSubscriptionInput{
		WorkspaceID: "wsp_1", DeliveryHour: &hour,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(*got) != 1 {
		t.Fatalf("sent %d requests, want the PATCH alone", len(*got))
	}
	wantRequest(t, (*got)[0], "PATCH", "/v1/cost-report-subscriptions/crs_1")
	wantBody(t, (*got)[0], "deliveryHour", float64(7))
	if len((*got)[0].Body) != 2 {
		t.Errorf("unset fields were sent: %v", (*got)[0].Body)
	}
	if sub.ID != "crs_1" || sub.TimeZone != "Europe/Berlin" || sub.AppIDs[0] != "app_1" {
		t.Fatalf("decoded %+v", sub)
	}
}

func TestPausingAndResumingNameTheWorkspace(t *testing.T) {
	c, got := testClient(t, stub{204, ``}, stub{204, ``})

	if err := c.DeactivateCostReportSubscription(context.Background(), "wsp_1", "crs_1"); err != nil {
		t.Fatal(err)
	}
	if err := c.ActivateCostReportSubscription(context.Background(), "wsp_1", "crs_1"); err != nil {
		t.Fatal(err)
	}
	wantRequest(t, (*got)[0], "POST", "/v1/cost-report-subscriptions/crs_1/deactivate")
	wantQuery(t, (*got)[0], "workspaceId", "wsp_1")
	wantRequest(t, (*got)[1], "POST", "/v1/cost-report-subscriptions/crs_1/activate")
}

func TestCreateCostReportSubscriptionSendsItsDaysAndBlocks(t *testing.T) {
	c, got := testClient(t, stub{201, `{"id":"crs_1","name":"Weekly"}`}, stub{200, subscriptionJSON})

	limit := 15
	min := Decimal("50")
	_, err := c.CreateCostReportSubscription(context.Background(), &CreateCostReportSubscriptionInput{
		WorkspaceID: "wsp_1", CostReportID: "rpt_1", Name: "Weekly", ScheduleType: "monthly", AppIDs: []string{"app_1"},
		DayOfWeek: "tuesday", WeekOfMonth: "first",
		Blocks: []CostReportSubscriptionBlock{
			{Kind: SubscriptionBlockSummary},
			{Kind: SubscriptionBlockChanges, Limit: &limit, MinAmount: &min, GroupBy: []Grouping{{Dimension: "serviceName"}}},
			{Kind: SubscriptionBlockSavings, SavingsViewID: "sav_1"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	body := (*got)[0].Body
	wantBody(t, (*got)[0], "dayOfWeek", "tuesday")
	wantBody(t, (*got)[0], "weekOfMonth", "first")
	if _, sent := body["dayOfMonth"]; sent {
		t.Errorf("an unset day of the month was sent: %v", body)
	}
	blocks, _ := body["blocks"].([]any)
	if len(blocks) != 3 {
		t.Fatalf("blocks = %v", body["blocks"])
	}
	if savings := blocks[2].(map[string]any); savings["kind"] != "savings" || savings["savingsViewId"] != "sav_1" || len(savings) != 2 {
		t.Errorf("savings block = %v", savings)
	}
	changes := blocks[1].(map[string]any)
	if changes["kind"] != "changes" || changes["limit"] != float64(15) || changes["minAmount"] != "50" {
		t.Errorf("changes block = %v", changes)
	}
	if summary := blocks[0].(map[string]any); len(summary) != 1 {
		t.Errorf("a summary block carried options: %v", summary)
	}
}

func TestUpdateCostReportSubscriptionClearsBlocksWithAnEmptySlice(t *testing.T) {
	c, got := testClient(t, stub{200, subscriptionJSON}, stub{200, subscriptionJSON})

	none := []CostReportSubscriptionBlock{}
	if _, err := c.UpdateCostReportSubscription(context.Background(), "crs_1", &UpdateCostReportSubscriptionInput{
		WorkspaceID: "wsp_1", Blocks: &none,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.UpdateCostReportSubscription(context.Background(), "crs_1", &UpdateCostReportSubscriptionInput{
		WorkspaceID: "wsp_1",
	}); err != nil {
		t.Fatal(err)
	}
	if blocks, sent := (*got)[0].Body["blocks"]; !sent || len(blocks.([]any)) != 0 {
		t.Errorf("an empty slice must clear the blocks: %v", (*got)[0].Body)
	}
	if _, sent := (*got)[1].Body["blocks"]; sent {
		t.Errorf("nil blocks must keep them: %v", (*got)[1].Body)
	}
}

func TestSendNowReturnsTheRequestAndAConflictIsReported(t *testing.T) {
	c, got := testClient(t,
		stub{202, `{"id":"crs_1","costReportId":"rpt_1","name":"Weekly","scheduleType":"onDemand","deliveryHour":9,
			"timeZone":"UTC","appIds":["app_1"],"isActive":false,"sendRequestedAt":"2026-12-07T10:15:30Z","blocks":[{"kind":"summary"}]}`},
		stub{409, `{"status":409,"title":"Conflict","code":"conflict"}`})

	sub, err := c.SendCostReportSubscriptionNow(context.Background(), "wsp_1", "crs_1")
	if err != nil {
		t.Fatal(err)
	}
	wantRequest(t, (*got)[0], "POST", "/v1/cost-report-subscriptions/crs_1/send")
	wantQuery(t, (*got)[0], "workspaceId", "wsp_1")
	if sub.SendRequestedAt == nil || sub.ScheduleType != "onDemand" || len(sub.Blocks) != 1 || sub.Blocks[0].Kind != SubscriptionBlockSummary {
		t.Fatalf("decoded %+v", sub)
	}

	if _, err := c.SendCostReportSubscriptionNow(context.Background(), "wsp_1", "crs_1"); !IsConflict(err) {
		t.Fatalf("err = %v, want the conflict", err)
	}
}

func TestPreviewSendsTheUnsavedNotificationAndDecodesItsRows(t *testing.T) {
	c, got := testClient(t,
		stub{200, `{"appKey":"slack","language":"en","subject":"Weekly: Cloud spend",
			"figures":{"period":"1 Mar 2026 to 10 Mar 2026","total":"$784.00","change":null,"dataThrough":"10 Mar 2026"},
			"rows":[{"kind":"summary","title":null,"text":""},{"kind":"text","title":null,"text":"Ask in #finops\n…"}],"linkOnly":false}`},
		stub{200, `{"appKey":"email","language":"de","subject":"Weekly: Cloud spend","figures":null,"rows":[],"linkOnly":true}`})

	preview, err := c.PreviewCostReportSubscription(context.Background(), "wsp_1", PreviewCostReportSubscriptionRequest{
		CostReportID: "rpt_1",
		ScheduleType: "weekly",
		AppKey:       "slack",
		Blocks:       []CostReportSubscriptionBlock{{Kind: SubscriptionBlockSummary}, {Kind: SubscriptionBlockText, Text: "Ask in #finops"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	wantRequest(t, (*got)[0], "POST", "/v1/cost-report-subscriptions/preview")
	wantQuery(t, (*got)[0], "workspaceId", "wsp_1")
	body := (*got)[0].Body
	if body["costReportId"] != "rpt_1" || body["appKey"] != "slack" || len(body["blocks"].([]any)) != 2 {
		t.Errorf("sent %v", body)
	}
	if _, sent := body["language"]; sent {
		t.Errorf("an unset language must be left to the API: %v", body)
	}
	if preview.LinkOnly || preview.Figures == nil || *preview.Figures.Total != "$784.00" || preview.Figures.Change != nil {
		t.Fatalf("decoded %+v", preview)
	}
	if len(preview.Rows) != 2 || preview.Rows[0].Kind != "summary" || preview.Rows[0].Title != nil || preview.Rows[1].Text != "Ask in #finops\n…" {
		t.Fatalf("rows %+v", preview.Rows)
	}

	linkOnly, err := c.PreviewCostReportSubscription(context.Background(), "wsp_1", PreviewCostReportSubscriptionRequest{
		CostReportID: "rpt_1", ScheduleType: "daily", Language: "de",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, sent := (*got)[1].Body["blocks"]; sent {
		t.Errorf("nil blocks must preview the fixed body: %v", (*got)[1].Body)
	}
	if !linkOnly.LinkOnly || linkOnly.Figures != nil || len(linkOnly.Rows) != 0 || linkOnly.Language != "de" {
		t.Fatalf("decoded %+v", linkOnly)
	}
}

func TestGetRunAsksForItsChannelAndLanguageAndDecodesWhatItSent(t *testing.T) {
	c, got := testClient(t,
		stub{200, `{"appKey":"slack","language":"en","subject":"Weekly: Cloud spend",
			"figures":{"period":null,"total":"€1,234.50","change":null,"dataThrough":null},
			"rows":[{"kind":"summary","title":null,"text":""}],"linkOnly":false}`},
		stub{200, `{"appKey":"email","language":"en","subject":"Weekly: Cloud spend","figures":null,"rows":[],"linkOnly":true}`},
		stub{404, `{"title":"Not Found","status":404,"code":"not_found"}`})

	run, err := c.GetCostReportSubscriptionRun(context.Background(), "wsp_1", "crs_1", "now-20261207T101530Z", "slack", "de")
	if err != nil {
		t.Fatal(err)
	}
	wantRequest(t, (*got)[0], "GET", "/v1/cost-report-subscriptions/crs_1/runs/now-20261207T101530Z")
	wantQuery(t, (*got)[0], "workspaceId", "wsp_1")
	wantQuery(t, (*got)[0], "appKey", "slack")
	wantQuery(t, (*got)[0], "language", "de")
	if run.LinkOnly || run.Figures == nil || *run.Figures.Total != "€1,234.50" || len(run.Rows) != 1 {
		t.Fatalf("decoded %+v", run)
	}

	linkOnly, err := c.GetCostReportSubscriptionRun(context.Background(), "wsp_1", "crs_1", "20261207T080000Z", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, asked := (*got)[1].Query["appKey"]; asked || len((*got)[1].Query["language"]) > 0 {
		t.Errorf("unset channel and language must be left to the API: %v", (*got)[1].Query)
	}
	if !linkOnly.LinkOnly || linkOnly.Figures != nil || len(linkOnly.Rows) != 0 {
		t.Fatalf("decoded %+v", linkOnly)
	}

	if _, err := c.GetCostReportSubscriptionRun(context.Background(), "wsp_1", "crs_1", "20261206T080000Z", "", ""); !IsNotFound(err) {
		t.Fatalf("err = %v, want not found", err)
	}
}

func TestSendNowPastTheHourlyBudgetIsTheAPIsError(t *testing.T) {
	var posts atomic.Int32
	c := retryingClient(t, func(w http.ResponseWriter, r *http.Request) {
		posts.Add(1)
		w.Header().Set("Content-Type", "application/problem+json")
		w.Header().Set("Retry-After", "3400")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, `{"status":429,"title":"Too many requests","code":"rate_limited"}`)
	})
	recordSleeps(c)

	_, err := c.SendCostReportSubscriptionNow(context.Background(), "wsp_1", "crs_1")
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("err = %v, want the API's 429", err)
	}
	if posts.Load() != 1 {
		t.Fatalf("sent %d times; an hour's wait is the caller's to make", posts.Load())
	}
}

func TestRunsAreListedAndAResendNamesItsRunAndChannels(t *testing.T) {
	c, got := testClient(t,
		stub{200, `{"data":[{"id":"now-20261207T101530Z","at":"2026-12-07T10:15:30Z","requested":true,"destinations":[
			{"appId":"app_1","appName":"Finance","status":"failed","attempts":6,"maxAttempts":6,
			"createdAt":"2026-12-07T10:16:00Z"}]}]}`},
		stub{200, `{"resent":1,"added":1}`},
		stub{200, `{"resent":1,"added":0}`})

	page, err := c.ListCostReportSubscriptionRuns(context.Background(), "wsp_1", "crs_1", &PageOptions{Page: 2, Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	runs := page.Data
	wantRequest(t, (*got)[0], "GET", "/v1/cost-report-subscriptions/crs_1/runs")
	wantQuery(t, (*got)[0], "page", "2")
	wantQuery(t, (*got)[0], "limit", "10")
	if len(runs) != 1 || !runs[0].Requested || runs[0].Destinations[0].Status != "failed" || *runs[0].Destinations[0].AppName != "Finance" {
		t.Fatalf("decoded %+v", runs)
	}

	resent, err := c.ResendCostReportSubscriptionRun(context.Background(), "wsp_1", "crs_1", runs[0].ID, []string{"app_2"})
	if err != nil {
		t.Fatal(err)
	}
	wantRequest(t, (*got)[1], "POST", "/v1/cost-report-subscriptions/crs_1/runs/now-20261207T101530Z/resend")
	wantQuery(t, (*got)[1], "workspaceId", "wsp_1")
	if apps, _ := (*got)[1].Body["appIds"].([]any); len(apps) != 1 || apps[0] != "app_2" {
		t.Errorf("appIds = %v", (*got)[1].Body)
	}
	if resent.Resent != 1 || resent.Added != 1 {
		t.Fatalf("decoded %+v", resent)
	}

	if _, err := c.ResendCostReportSubscriptionRun(context.Background(), "wsp_1", "crs_1", runs[0].ID, nil); err != nil {
		t.Fatal(err)
	}
	if _, sent := (*got)[2].Body["appIds"]; sent {
		t.Errorf("a resend of every failed delivery named channels: %v", (*got)[2].Body)
	}
}

func TestDuplicateAndBulkUpdate(t *testing.T) {
	c, got := testClient(t, stub{201, subscriptionJSON}, stub{200, `{"updated":2}`})

	if _, err := c.DuplicateCostReportSubscription(context.Background(), "wsp_1", "crs_1"); err != nil {
		t.Fatal(err)
	}
	wantRequest(t, (*got)[0], "POST", "/v1/cost-report-subscriptions/crs_1/duplicate")
	wantQuery(t, (*got)[0], "workspaceId", "wsp_1")

	updated, err := c.BulkUpdateCostReportSubscriptions(context.Background(), "wsp_1", []string{"crs_1", "crs_2"}, CostReportSubscriptionBulkPause)
	if err != nil {
		t.Fatal(err)
	}
	wantRequest(t, (*got)[1], "POST", "/v1/cost-report-subscriptions/bulk")
	wantBody(t, (*got)[1], "workspaceId", "wsp_1")
	wantBody(t, (*got)[1], "action", "pause")
	if updated.Updated != 2 {
		t.Fatalf("decoded %+v", updated)
	}
}

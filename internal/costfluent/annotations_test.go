package costfluent

import (
	"context"
	"testing"
	"time"
)

const noteJSON = `{"id":"ann_1","date":"2026-10-20","source":"manual","text":"Reserved instances bought","category":"business",
	"costReportIds":["crp_1","crp_2"],"createdByUserId":"usr_1","createdAt":"2026-10-21T08:00:00Z"}`

const budgetFiringJSON = `{"id":"ann_2","date":"2026-10-22","source":"budgetAlert","costReportIds":["crp_1"],
	"budgetId":"bdg_1","sourceName":"Production","thresholdPercent":80,"thresholdBasis":"forecast",
	"resolvedAt":"2026-10-23T09:30:00Z","resolvedByUserId":"usr_2","createdAt":"2026-10-22T00:05:00Z"}`

func TestListAnnotationsSendsEveryFilter(t *testing.T) {
	c, got := testClient(t, stub{200, `{"links":{"self":"https://api.test/v1/annotations?page=2&limit=10"},"data":[` +
		noteJSON + `,` + budgetFiringJSON + `]}`})

	list, err := c.ListAnnotations(context.Background(), "ws_1", &ListAnnotationsOptions{
		CostReportID: "crp_1", StartDate: "2026-10-01", EndDate: "2026-10-31", IncludeResolved: true,
		PageOptions: PageOptions{Page: 2, Limit: 10},
	})
	if err != nil {
		t.Fatal(err)
	}
	g := (*got)[0]
	wantRequest(t, g, "GET", "/v1/annotations")
	wantQuery(t, g, "workspaceId", "ws_1")
	wantQuery(t, g, "costReportId", "crp_1")
	wantQuery(t, g, "startDate", "2026-10-01")
	wantQuery(t, g, "endDate", "2026-10-31")
	wantQuery(t, g, "includeResolved", "true")
	wantQuery(t, g, "page", "2")
	wantQuery(t, g, "limit", "10")

	if len(list.Data) != 2 {
		t.Fatalf("decoded %d annotations, want 2", len(list.Data))
	}
	note, firing := list.Data[0], list.Data[1]
	if note.Source != "manual" || note.Text == nil || *note.Text != "Reserved instances bought" ||
		note.Category == nil || *note.Category != "business" ||
		len(note.CostReportIDs) != 2 || note.CreatedByUserID == nil || note.ResolvedAt != nil || note.ETag != "" {
		t.Fatalf("decoded the note as %+v", note)
	}
	if firing.Source != "budgetAlert" || firing.Text != nil || firing.Category != nil || firing.BudgetID == nil || *firing.BudgetID != "bdg_1" ||
		firing.SourceName == nil || *firing.SourceName != "Production" ||
		firing.ThresholdPercent == nil || *firing.ThresholdPercent != 80 ||
		firing.ThresholdBasis == nil || *firing.ThresholdBasis != "forecast" ||
		firing.ResolvedAt == nil || firing.ResolvedByUserID == nil {
		t.Fatalf("decoded the budget's firing as %+v", firing)
	}
}

// Unset filters are left out, so the API applies its defaults: open annotations only, every report.
func TestListAnnotationsLeavesUnsetFiltersOut(t *testing.T) {
	c, got := testClient(t,
		stub{200, `{"links":{"self":"https://api.test/v1/annotations"},"data":[]}`},
		stub{200, `{"links":{"self":"https://api.test/v1/annotations"},"data":[]}`},
	)

	if _, err := c.ListAnnotations(context.Background(), "", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := c.ListAnnotations(context.Background(), "", &ListAnnotationsOptions{}); err != nil {
		t.Fatal(err)
	}
	for _, g := range *got {
		wantQuery(t, g, "workspaceId", "ws_default")
		if len(g.Query) != 1 {
			t.Errorf("sent %v; want only the workspace", g.Query)
		}
	}
}

func TestListAnnotationsAcrossEveryPageKeepsTheFilters(t *testing.T) {
	c, got := testClient(t,
		stub{200, `{"links":{"self":"https://api.test/v1/annotations?page=1","next":"https://api.test/v1/annotations?page=2"},"data":[` + noteJSON + `]}`},
		stub{200, `{"links":{"self":"https://api.test/v1/annotations?page=2"},"data":[` + budgetFiringJSON + `]}`},
	)

	all, err := c.ListAllAnnotations(context.Background(), "ws_1", &ListAnnotationsOptions{CostReportID: "crp_1", IncludeResolved: true}, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 2 || len(*got) != 2 || all[1].ID != "ann_2" {
		t.Fatalf("got %d annotations in %d requests", len(all), len(*got))
	}
	for i, g := range *got {
		wantQuery(t, g, "costReportId", "crp_1")
		wantQuery(t, g, "includeResolved", "true")
		wantQuery(t, g, "limit", "1")
		if i == 1 {
			wantQuery(t, g, "page", "2")
		}
	}
}

func TestCreateAnnotationSendsTheNoteToTheDefaultWorkspace(t *testing.T) {
	c, got := testClient(t, stub{201, noteJSON})

	annotation, err := c.CreateAnnotation(context.Background(), &CreateAnnotationInput{
		Date: "2026-10-20", Text: "Reserved instances bought", CostReportIDs: []string{"crp_1", "crp_2"},
	})
	if err != nil {
		t.Fatal(err)
	}
	g := (*got)[0]
	wantRequest(t, g, "POST", "/v1/annotations")
	wantBody(t, g, "workspaceId", "ws_default")
	wantBody(t, g, "date", "2026-10-20")
	wantBody(t, g, "text", "Reserved instances bought")
	if reports, _ := g.Body["costReportIds"].([]any); len(reports) != 2 || reports[0] != "crp_1" || reports[1] != "crp_2" {
		t.Errorf("sent costReportIds %v", g.Body["costReportIds"])
	}
	if len(g.Query) != 0 {
		t.Errorf("sent query %v; a create names its workspace in the body", g.Query)
	}
	if len(*got) != 1 || annotation.ID != "ann_1" || annotation.Date != "2026-10-20" {
		t.Fatalf("decoded %+v after %d requests", annotation, len(*got))
	}
}

func TestCreateAnnotationWithoutAWorkspaceIsRefusedBeforeSending(t *testing.T) {
	c := NewClient(WithBaseURL("https://api.test"), WithAPIKey("key"))

	if _, err := c.CreateAnnotation(context.Background(), &CreateAnnotationInput{
		Date: "2026-10-20", Text: "n", CostReportIDs: []string{"crp_1"},
	}); err == nil {
		t.Fatal("created an annotation without a workspace")
	}
}

func TestCreateAnnotationKeepsTheVersionItWasStoredAt(t *testing.T) {
	c, _ := etagServer(t)

	annotation, err := c.CreateAnnotation(context.Background(), &CreateAnnotationInput{Date: "2026-10-20", Text: "n"})
	if err != nil {
		t.Fatal(err)
	}
	if annotation.ETag != `"9"` {
		t.Fatalf("ETag %q; want \"9\"", annotation.ETag)
	}
}

func TestResolveAnnotationPostsTheActionAndReturnsTheAnnotation(t *testing.T) {
	resolved := `{"id":"ann_1","date":"2026-10-20","source":"manual","text":"n","costReportIds":["crp_1"],
		"resolvedAt":"2026-10-24T12:00:00Z","resolvedByUserId":"usr_1","createdAt":"2026-10-21T08:00:00Z"}`
	c, got := testClient(t, stub{200, resolved}, stub{200, noteJSON})
	ctx := context.Background()

	annotation, err := c.ResolveAnnotation(ctx, "ws_1", "ann_1")
	if err != nil {
		t.Fatal(err)
	}
	reopened, err := c.ReopenAnnotation(ctx, "ws_1", "ann_1")
	if err != nil {
		t.Fatal(err)
	}

	wantRequest(t, (*got)[0], "POST", "/v1/annotations/ann_1/resolve")
	wantRequest(t, (*got)[1], "POST", "/v1/annotations/ann_1/reopen")
	for _, g := range *got {
		wantQuery(t, g, "workspaceId", "ws_1")
		if g.Body != nil {
			t.Errorf("%s %s sent body %v; the action takes none", g.Method, g.Path, g.Body)
		}
	}
	if annotation.ResolvedAt == nil || annotation.ResolvedByUserID == nil || *annotation.ResolvedByUserID != "usr_1" {
		t.Fatalf("decoded the resolved annotation as %+v", annotation)
	}
	if reopened.ResolvedAt != nil {
		t.Fatalf("decoded the reopened annotation as %+v", reopened)
	}
}

// Resolving and reopening are conditional writes like an update: each sends IfMatch and hands back
// the version it produced, for the next write to send.
func TestResolveAnnotationAndReopenSendIfMatchAndKeepTheNewVersion(t *testing.T) {
	actions := map[string]func(c *Client, opts ...RequestOption) (*Annotation, error){
		"resolve": func(c *Client, o ...RequestOption) (*Annotation, error) {
			return c.ResolveAnnotation(context.Background(), "", "ann_1", o...)
		},
		"reopen": func(c *Client, o ...RequestOption) (*Annotation, error) {
			return c.ReopenAnnotation(context.Background(), "", "ann_1", o...)
		},
		"update": func(c *Client, o ...RequestOption) (*Annotation, error) {
			return c.UpdateAnnotation(context.Background(), "", "ann_1", &UpdateAnnotationInput{}, o...)
		},
	}
	for name, action := range actions {
		t.Run(name, func(t *testing.T) {
			c, sent := etagServer(t)

			annotation, err := action(c, IfMatch(`"5"`))
			if err != nil {
				t.Fatal(err)
			}
			if annotation.ETag != `"9"` {
				t.Fatalf("ETag %q; want \"9\"", annotation.ETag)
			}
			if _, err := action(c); err != nil {
				t.Fatal(err)
			}
			if len(*sent) != 2 || (*sent)[0] != `"5"` || (*sent)[1] != "" {
				t.Fatalf("sent If-Match %q; want \"5\", then none without IfMatch", *sent)
			}
		})
	}
}

func TestResolveAnnotationWithAStaleVersionIsAPreconditionFailure(t *testing.T) {
	c, _ := testClient(t, stub{412, `{"status":412,"title":"Precondition Failed","code":"precondition_failed"}`})

	_, err := c.ResolveAnnotation(context.Background(), "ws_1", "ann_1", IfMatch(`"1"`))
	if !IsPreconditionFailed(err) {
		t.Fatalf("got %v, want a precondition failure", err)
	}
}

func TestAnnotationGetUpdateAndDelete(t *testing.T) {
	c, got := testClient(t,
		stub{200, noteJSON},
		stub{200, `{"id":"ann_1","date":"2026-10-21","source":"manual","text":"Moved a day","costReportIds":["crp_2"],
			"createdAt":"2026-10-21T08:00:00Z","updatedAt":"2026-10-24T10:00:00Z"}`},
		stub{204, ""},
	)
	ctx := context.Background()

	annotation, err := c.GetAnnotation(ctx, "ws_1", "ann_1")
	if err != nil {
		t.Fatal(err)
	}
	updated, err := c.UpdateAnnotation(ctx, "ws_1", "ann_1", &UpdateAnnotationInput{
		Date: "2026-10-21", Text: "Moved a day", CostReportIDs: []string{"crp_2"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.DeleteAnnotation(ctx, "ws_1", "ann_1"); err != nil {
		t.Fatal(err)
	}

	wantRequest(t, (*got)[0], "GET", "/v1/annotations/ann_1")
	wantRequest(t, (*got)[1], "PUT", "/v1/annotations/ann_1")
	wantBody(t, (*got)[1], "date", "2026-10-21")
	wantBody(t, (*got)[1], "text", "Moved a day")
	if _, sent := (*got)[1].Body["workspaceId"]; sent {
		t.Error("an update sent workspaceId in the body; it names the workspace in the query")
	}
	wantRequest(t, (*got)[2], "DELETE", "/v1/annotations/ann_1")
	for _, g := range *got {
		wantQuery(t, g, "workspaceId", "ws_1")
	}
	if annotation.Text == nil || *annotation.Text != "Reserved instances bought" {
		t.Fatalf("decoded %+v", annotation)
	}
	if updated.UpdatedAt == nil || len(updated.CostReportIDs) != 1 || updated.CostReportIDs[0] != "crp_2" {
		t.Fatalf("decoded the update as %+v", updated)
	}
}

// A budget's or cost alert's annotation records what fired and is not edited; the API answers 409.
func TestAnnotationUpdateOfAnAlertsFiringIsAConflict(t *testing.T) {
	c, _ := testClient(t, stub{409, `{"status":409,"title":"Conflict","code":"conflict"}`})

	_, err := c.UpdateAnnotation(context.Background(), "ws_1", "ann_2", &UpdateAnnotationInput{
		Date: "2026-10-22", Text: "n", CostReportIDs: []string{"crp_1"},
	})
	if !IsConflict(err) {
		t.Fatalf("got %v, want a conflict", err)
	}
}

const wholeWorkspaceNoteJSON = `{"id":"ann_3","date":"2026-10-21","source":"manual","text":"Deployed api 2.4","costReportIds":[],
	"wholeWorkspace":true,"tags":["release","env:prod"],"url":"https://ci.example.com/runs/42",
	"context":[{"key":"commit","value":"3f2a9c1"}],"occurredAt":"2026-10-20T23:30:00Z",
	"appliesTo":"[{\"field\":\"Provider\",\"operator\":\"In\",\"values\":[\"aws\"]}]","createdAt":"2026-10-21T08:00:00Z"}`

func TestCreateAnnotationSendsAWholeWorkspaceNoteAndDecodesWhatItCarries(t *testing.T) {
	c, got := testClient(t, stub{201, wholeWorkspaceNoteJSON})
	at := time.Date(2026, 10, 20, 23, 30, 0, 0, time.UTC)

	annotation, err := c.CreateAnnotation(context.Background(), &CreateAnnotationInput{
		Text:           "Deployed api 2.4",
		CostReportIDs:  []string{},
		WholeWorkspace: true,
		Tags:           []string{"Release", "env:prod"},
		URL:            "https://ci.example.com/runs/42",
		Context:        []AnnotationContextEntry{{Key: "commit", Value: "3f2a9c1"}},
		OccurredAt:     &at,
		AppliesTo:      `[{"field":"Provider","operator":"In","values":["aws"]}]`,
		Category:       "technical",
	})
	if err != nil {
		t.Fatal(err)
	}
	g := (*got)[0]
	wantBody(t, g, "wholeWorkspace", true)
	wantBody(t, g, "category", "technical")
	wantBody(t, g, "url", "https://ci.example.com/runs/42")
	wantBody(t, g, "occurredAt", "2026-10-20T23:30:00Z")
	if _, sent := g.Body["date"]; sent {
		t.Error("sent an empty date; a note naming its instant leaves the day to the server")
	}
	if tags, _ := g.Body["tags"].([]any); len(tags) != 2 || tags[0] != "Release" {
		t.Errorf("sent tags %v", g.Body["tags"])
	}
	if pairs, _ := g.Body["context"].([]any); len(pairs) != 1 {
		t.Errorf("sent context %v", g.Body["context"])
	}
	if !annotation.WholeWorkspace || len(annotation.Tags) != 2 || annotation.URL == nil ||
		len(annotation.Context) != 1 || annotation.Context[0].Value != "3f2a9c1" ||
		annotation.OccurredAt == nil || !annotation.OccurredAt.Equal(at) || annotation.AppliesTo == nil {
		t.Fatalf("decoded %+v", annotation)
	}
}

func TestCreateAnnotationOnReportsSendsNoneOfTheOptionalFields(t *testing.T) {
	c, got := testClient(t, stub{201, noteJSON})

	if _, err := c.CreateAnnotation(context.Background(), &CreateAnnotationInput{
		Date: "2026-10-20", Text: "n", CostReportIDs: []string{"crp_1"},
	}); err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"wholeWorkspace", "tags", "url", "context", "occurredAt", "appliesTo", "category"} {
		if _, sent := (*got)[0].Body[field]; sent {
			t.Errorf("sent %s on a note that sets none", field)
		}
	}
}

func TestUpdateAnnotationLeavesNilFieldsOutAndSendsEmptyOnesToClearThem(t *testing.T) {
	c, got := testClient(t, stub{200, wholeWorkspaceNoteJSON}, stub{200, wholeWorkspaceNoteJSON})
	ctx := context.Background()

	if _, err := c.UpdateAnnotation(ctx, "ws_1", "ann_3", &UpdateAnnotationInput{
		Date: "2026-10-21", Text: "Deployed api 2.4.1", CostReportIDs: []string{},
	}); err != nil {
		t.Fatal(err)
	}
	empty, none, clear, provider := "", []string{}, []AnnotationContextEntry{}, "provider"
	if _, err := c.UpdateAnnotation(ctx, "ws_1", "ann_3", &UpdateAnnotationInput{
		Text: "Deployed api 2.4.1", CostReportIDs: []string{}, URL: &empty, Tags: &none, Context: &clear,
		Category: &provider,
	}); err != nil {
		t.Fatal(err)
	}

	for _, field := range []string{"wholeWorkspace", "tags", "url", "context", "occurredAt", "appliesTo", "category"} {
		if _, sent := (*got)[0].Body[field]; sent {
			t.Errorf("the first update sent %s; a field left nil keeps the note's", field)
		}
	}
	second := (*got)[1].Body
	if second["url"] != "" {
		t.Errorf("sent url %v; an empty one clears it", second["url"])
	}
	if tags, ok := second["tags"].([]any); !ok || len(tags) != 0 {
		t.Errorf("sent tags %v; an empty list clears them", second["tags"])
	}
	if pairs, ok := second["context"].([]any); !ok || len(pairs) != 0 {
		t.Errorf("sent context %v; an empty list clears it", second["context"])
	}
	if _, sent := second["date"]; sent {
		t.Error("sent an empty date")
	}
	if second["category"] != "provider" {
		t.Errorf("sent category %v", second["category"])
	}
}

func TestListAnnotationsSendsTheSearchRepeatingEachListedValue(t *testing.T) {
	c, got := testClient(t, stub{200, `{"links":{"self":"https://api.test/v1/annotations"},"data":[]}`})

	if _, err := c.ListAnnotations(context.Background(), "ws_1", &ListAnnotationsOptions{
		Text: "graviton", Sources: []string{"manual", "budgetAlert"}, Categories: []string{"business"},
		Tags: []string{"release", "env:prod"},
	}); err != nil {
		t.Fatal(err)
	}
	g := (*got)[0]
	wantQuery(t, g, "text", "graviton")
	wantQuery(t, g, "categories", "business")
	if sources := g.Query["sources"]; len(sources) != 2 || sources[0] != "manual" || sources[1] != "budgetAlert" {
		t.Errorf("sent sources %v", sources)
	}
	if tags := g.Query["tags"]; len(tags) != 2 || tags[1] != "env:prod" {
		t.Errorf("sent tags %v", tags)
	}
}

func TestListChangeEventsSendsTheRangeAndDecodesACommitmentWithoutALink(t *testing.T) {
	c, got := testClient(t, stub{200, `{"links":{"self":"https://api.test/v1/change-events"},"data":[
		{"kind":"deployment","subject":"acme/shop","label":"production","url":"https://github.com/acme/shop/deployments","occurredAt":"2026-10-20T14:30:00Z"},
		{"kind":"commitmentStarted","subject":"Production RIs","label":"ReservedInstance","occurredAt":"2026-10-12T00:00:00Z"}]}`})

	list, err := c.ListChangeEvents(context.Background(), "ws_1", &ListChangeEventsOptions{
		StartDate: "2026-10-01", EndDate: "2026-10-31", PageOptions: PageOptions{Page: 2, Limit: 50},
	})
	if err != nil {
		t.Fatal(err)
	}
	g := (*got)[0]
	wantRequest(t, g, "GET", "/v1/change-events")
	wantQuery(t, g, "workspaceId", "ws_1")
	wantQuery(t, g, "startDate", "2026-10-01")
	wantQuery(t, g, "endDate", "2026-10-31")
	wantQuery(t, g, "page", "2")
	wantQuery(t, g, "limit", "50")
	if len(list.Data) != 2 || list.Data[0].URL == nil || list.Data[1].URL != nil ||
		list.Data[1].Kind != "commitmentStarted" || list.Data[1].Subject != "Production RIs" {
		t.Fatalf("decoded %+v", list.Data)
	}
}

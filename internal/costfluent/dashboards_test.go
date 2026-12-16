package costfluent

import (
	"context"
	"testing"
)

func TestCreateDashboardReadsItBack(t *testing.T) {
	c, got := testClient(t,
		stub{200, `{"id":"dsh_1","title":"Overview"}`},
		stub{200, `{"id":"dsh_1","title":"Overview","isDefault":true,"dateInterval":"thisMonth","dateBin":"day",
			"widgets":[{"id":"wdg_1","type":"chart","title":"Spend","position":{"x":0,"y":0,"w":6,"h":4}}],
			"createdAt":"2026-09-01T00:00:00Z"}`},
	)

	dash, err := c.CreateDashboard(context.Background(), &CreateDashboardInput{Title: "Overview", IsDefault: true})
	if err != nil {
		t.Fatal(err)
	}
	wantRequest(t, (*got)[0], "POST", "/v1/dashboards")
	wantBody(t, (*got)[0], "isDefault", true)
	wantRequest(t, (*got)[1], "GET", "/v1/dashboards/dsh_1")
	if !dash.IsDefault || dash.Widgets[0].Position.W != 6 || dash.DateBin != "day" {
		t.Fatalf("decoded %+v", dash)
	}
}

func TestUpdateDashboardIsPut(t *testing.T) {
	c, got := testClient(t, stub{200, `{"id":"dsh_1","title":"Renamed"}`})

	title := "Renamed"
	if _, err := c.UpdateDashboard(context.Background(), "ws_1", "dsh_1", &UpdateDashboardInput{Title: &title}); err != nil {
		t.Fatal(err)
	}
	wantRequest(t, (*got)[0], "PUT", "/v1/dashboards/dsh_1")
	wantQuery(t, (*got)[0], "workspaceId", "ws_1")
}

func TestCreateDashboardSendsDescriptionTagsAndOwnerAndReadsThemBack(t *testing.T) {
	c, got := testClient(t,
		stub{200, `{"id":"dsh_1","title":"Team spend"}`},
		stub{200, `{"id":"dsh_1","title":"Team spend","description":"What each team spends",
			"tags":["finance","platform"],"ownerId":"usr_1","widgets":[],"createdAt":"2026-09-01T00:00:00Z"}`},
	)

	description, owner := "What each team spends", "usr_1"
	dash, err := c.CreateDashboard(context.Background(), &CreateDashboardInput{
		WorkspaceID: "ws_1", Title: "Team spend", Description: &description,
		Tags: []string{"finance", "platform"}, OwnerID: &owner,
	})
	if err != nil {
		t.Fatal(err)
	}
	wantBody(t, (*got)[0], "description", "What each team spends")
	wantBody(t, (*got)[0], "ownerId", "usr_1")
	if tags, _ := (*got)[0].Body["tags"].([]any); len(tags) != 2 {
		t.Fatalf("tags sent %v", (*got)[0].Body["tags"])
	}
	if dash.Description == nil || *dash.Description != description || len(dash.Tags) != 2 || dash.OwnerID == nil || *dash.OwnerID != owner {
		t.Fatalf("decoded %+v", dash)
	}
}

func TestUpdateDashboardSendsAnEmptyTagListToClearAndOmitsUnsetFields(t *testing.T) {
	c, got := testClient(t, stub{200, `{"id":"dsh_1","title":"Team spend","tags":[]}`})

	empty, cleared := []string{}, ""
	if _, err := c.UpdateDashboard(context.Background(), "ws_1", "dsh_1", &UpdateDashboardInput{Tags: &empty, Description: &cleared}); err != nil {
		t.Fatal(err)
	}
	if tags, sent := (*got)[0].Body["tags"].([]any); !sent || len(tags) != 0 {
		t.Fatalf("tags sent %v", (*got)[0].Body)
	}
	wantBody(t, (*got)[0], "description", "")
	for _, unset := range []string{"title", "ownerId"} {
		if _, sent := (*got)[0].Body[unset]; sent {
			t.Errorf("update sent unset %s: %v", unset, (*got)[0].Body)
		}
	}
}

func TestCreateDashboardSendsTheContextAndReadsItBack(t *testing.T) {
	c, got := testClient(t,
		stub{200, `{"id":"dsh_1","title":"Team spend"}`},
		stub{200, `{"id":"dsh_1","title":"Team spend","tags":[],"widgets":[],"createdAt":"2026-09-01T00:00:00Z",
			"context":{"comparisonMode":"samePeriodLastYear","groupBy":[{"dimension":"ServiceName","key":null},{"dimension":"Tag","key":"team"}],"amount":"billed"}}`},
	)

	comparison, team, amount := "samePeriodLastYear", "team", "billed"
	dash, err := c.CreateDashboard(context.Background(), &CreateDashboardInput{
		WorkspaceID: "ws_1", Title: "Team spend",
		Context: &DashboardContext{ComparisonMode: &comparison, GroupBy: []Grouping{{Dimension: "ServiceName"}, {Dimension: "Tag", Key: &team}}, Amount: &amount},
	})
	if err != nil {
		t.Fatal(err)
	}
	sent, _ := (*got)[0].Body["context"].(map[string]any)
	slots, _ := sent["groupBy"].([]any)
	if sent["comparisonMode"] != "samePeriodLastYear" || len(slots) != 2 || sent["amount"] != "billed" {
		t.Fatalf("create sent %v", (*got)[0].Body)
	}
	if first, _ := slots[0].(map[string]any); first["dimension"] != "ServiceName" || first["key"] != nil {
		t.Errorf("first slot sent %v", slots[0])
	}
	if second, _ := slots[1].(map[string]any); second["dimension"] != "Tag" || second["key"] != "team" {
		t.Errorf("second slot sent %v", slots[1])
	}
	read := dash.Context
	if read.ComparisonMode == nil || *read.ComparisonMode != comparison || len(read.GroupBy) != 2 || read.GroupBy[1].String() != "Tag:team" ||
		read.Amount == nil || *read.Amount != amount {
		t.Fatalf("decoded %+v", read)
	}
}

func TestUpdateDashboardSendsAnEmptyContextToClearAndOmitsAnUnsetOne(t *testing.T) {
	c, got := testClient(t,
		stub{200, `{"id":"dsh_1","title":"Team spend","tags":[],"context":{"comparisonMode":null,"groupBy":[]}}`},
		stub{200, `{"id":"dsh_1","title":"Renamed","tags":[],"context":{"comparisonMode":null,"groupBy":[]}}`},
	)

	dash, err := c.UpdateDashboard(context.Background(), "ws_1", "dsh_1", &UpdateDashboardInput{Context: &DashboardContext{}})
	if err != nil {
		t.Fatal(err)
	}
	if sent, ok := (*got)[0].Body["context"].(map[string]any); !ok || len(sent) != 0 {
		t.Fatalf("update sent %v", (*got)[0].Body)
	}
	if dash.Context.ComparisonMode != nil || len(dash.Context.GroupBy) != 0 {
		t.Fatalf("decoded %+v", dash.Context)
	}

	title := "Renamed"
	if _, err := c.UpdateDashboard(context.Background(), "ws_1", "dsh_1", &UpdateDashboardInput{Title: &title}); err != nil {
		t.Fatal(err)
	}
	if _, sent := (*got)[1].Body["context"]; sent {
		t.Errorf("update sent an unset context: %v", (*got)[1].Body)
	}
}

func TestSetDashboardSavedFilterAttachesAndDetaches(t *testing.T) {
	c, got := testClient(t,
		stub{200, `{"id":"dsh_1","title":"Overview","dateInterval":"thisMonth","dateBin":"day","widgets":[],"savedFilterId":"flt_1"}`},
		stub{200, `{"id":"dsh_1","title":"Overview","dateInterval":"thisMonth","dateBin":"day","widgets":[],"savedFilterId":null}`},
	)

	filter := "flt_1"
	dash, err := c.SetDashboardSavedFilter(context.Background(), "", "dsh_1", &filter)
	if err != nil {
		t.Fatal(err)
	}
	wantRequest(t, (*got)[0], "PUT", "/v1/dashboards/dsh_1/saved-filter")
	wantBody(t, (*got)[0], "workspaceId", "ws_default")
	wantBody(t, (*got)[0], "savedFilterId", "flt_1")
	if len((*got)[0].Query) != 0 {
		t.Errorf("query = %v, want the workspace in the body only", (*got)[0].Query)
	}
	if dash.SavedFilterID == nil || *dash.SavedFilterID != "flt_1" {
		t.Fatalf("dashboard %+v", dash)
	}

	detached, err := c.SetDashboardSavedFilter(context.Background(), "ws_1", "dsh_1", nil)
	if err != nil {
		t.Fatal(err)
	}
	wantBody(t, (*got)[1], "workspaceId", "ws_1")
	if value, sent := (*got)[1].Body["savedFilterId"]; !sent || value != nil {
		t.Fatalf("detach sent %v, want an explicit null savedFilterId", (*got)[1].Body)
	}
	if detached.SavedFilterID != nil {
		t.Fatalf("detached dashboard %+v", detached)
	}
}

func TestSetDashboardDefaultSetsAndClears(t *testing.T) {
	c, got := testClient(t,
		stub{200, `{"id":"dsh_1","title":"Overview","isDefault":true,"dateInterval":"thisMonth","dateBin":"day","widgets":[]}`},
		stub{200, `{"id":"dsh_1","title":"Overview","isDefault":false,"dateInterval":"thisMonth","dateBin":"day","widgets":[]}`},
	)

	dash, err := c.SetDashboardDefault(context.Background(), "", "dsh_1", true)
	if err != nil {
		t.Fatal(err)
	}
	wantRequest(t, (*got)[0], "PUT", "/v1/dashboards/dsh_1/default")
	wantBody(t, (*got)[0], "workspaceId", "ws_default")
	wantBody(t, (*got)[0], "isDefault", true)
	if len((*got)[0].Query) != 0 {
		t.Errorf("query = %v, want the workspace in the body only", (*got)[0].Query)
	}
	if !dash.IsDefault {
		t.Fatalf("dashboard %+v", dash)
	}

	cleared, err := c.SetDashboardDefault(context.Background(), "ws_1", "dsh_1", false)
	if err != nil {
		t.Fatal(err)
	}
	wantBody(t, (*got)[1], "workspaceId", "ws_1")
	if value, sent := (*got)[1].Body["isDefault"]; !sent || value != false {
		t.Fatalf("clear sent %v, want an explicit isDefault false", (*got)[1].Body)
	}
	if cleared.IsDefault {
		t.Fatalf("cleared dashboard %+v", cleared)
	}
}

func TestCreateDashboardWidgetSendsTheReportAndReadsItBack(t *testing.T) {
	c, got := testClient(t,
		stub{201, `{"id":"wdg_1","title":"Spend"}`},
		stub{200, `{"id":"wdg_1","type":"costReport","costReportId":"crp_1","display":"chart","content":null,
			"title":"Spend","position":{"x":0,"y":2,"w":6,"h":4}}`},
	)

	report := "crp_1"
	widget, err := c.CreateDashboardWidget(context.Background(), "", "dsh_1", &CreateDashboardWidgetInput{
		Type:         WidgetTypeCostReport,
		CostReportID: &report,
		Title:        "Spend",
		Position:     WidgetPosition{X: 0, Y: 2, W: 6, H: 4},
	})
	if err != nil {
		t.Fatal(err)
	}
	wantRequest(t, (*got)[0], "POST", "/v1/dashboards/dsh_1/widgets")
	wantQuery(t, (*got)[0], "workspaceId", "ws_default")
	wantBody(t, (*got)[0], "type", "costReport")
	wantBody(t, (*got)[0], "costReportId", "crp_1")
	for _, unset := range []string{"display", "content", "workspaceId"} {
		if _, sent := (*got)[0].Body[unset]; sent {
			t.Errorf("create sent unset %s: %v", unset, (*got)[0].Body)
		}
	}
	if pos, _ := (*got)[0].Body["position"].(map[string]any); pos["y"] != 2.0 || pos["w"] != 6.0 {
		t.Errorf("position sent %v", (*got)[0].Body["position"])
	}
	wantRequest(t, (*got)[1], "GET", "/v1/dashboards/dsh_1/widgets/wdg_1")
	wantQuery(t, (*got)[1], "workspaceId", "ws_default")
	if widget.CostReportID == nil || *widget.CostReportID != "crp_1" || widget.Display == nil ||
		*widget.Display != WidgetDisplayChart || widget.Content != nil || widget.Position.H != 4 {
		t.Fatalf("decoded %+v", widget)
	}
}

func TestGetDashboardReadsABudgetWidgetBesideTheOthers(t *testing.T) {
	c, got := testClient(t, stub{200, `{"id":"dsh_1","title":"Overview","tags":[],"createdAt":"2026-09-01T00:00:00Z",
		"widgets":[
			{"id":"wdg_1","type":"costReport","costReportId":"crp_1","display":"kpi","content":null,"title":"Spend",
				"position":{"x":0,"y":0,"w":6,"h":4},"options":{}},
			{"id":"wdg_2","type":"budget","costReportId":null,"budgetId":"bud_1","display":null,"content":null,"title":"Cloud budget",
				"position":{"x":6,"y":0,"w":6,"h":4},"config":null,"options":{}}]}`})

	dash, err := c.GetDashboard(context.Background(), "ws_1", "dsh_1")
	if err != nil {
		t.Fatal(err)
	}
	wantRequest(t, (*got)[0], "GET", "/v1/dashboards/dsh_1")
	if len(dash.Widgets) != 2 || dash.Widgets[0].Type != WidgetTypeCostReport {
		t.Fatalf("decoded %+v", dash.Widgets)
	}
	budget := dash.Widgets[1]
	if budget.ID != "wdg_2" || budget.Type != WidgetTypeBudget || budget.Title != "Cloud budget" ||
		budget.Position != (WidgetPosition{X: 6, Y: 0, W: 6, H: 4}) ||
		budget.CostReportID != nil || budget.Display != nil || budget.Content != nil ||
		budget.BudgetID == nil || *budget.BudgetID != "bud_1" {
		t.Fatalf("decoded budget widget %+v", budget)
	}
}

func TestCreateDashboardWidgetSendsABudgetAlone(t *testing.T) {
	c, got := testClient(t,
		stub{201, `{"id":"wdg_2","title":"Cloud budget"}`},
		stub{200, `{"id":"wdg_2","type":"budget","costReportId":null,"budgetId":"bud_1","display":null,"content":null,
			"title":"Cloud budget","position":{"x":6,"y":0,"w":6,"h":4}}`},
	)

	budget := "bud_1"
	widget, err := c.CreateDashboardWidget(context.Background(), "ws_1", "dsh_1", &CreateDashboardWidgetInput{
		Type:     WidgetTypeBudget,
		BudgetID: &budget,
		Title:    "Cloud budget",
		Position: WidgetPosition{X: 6, Y: 0, W: 6, H: 4},
	})
	if err != nil {
		t.Fatal(err)
	}
	wantRequest(t, (*got)[0], "POST", "/v1/dashboards/dsh_1/widgets")
	wantBody(t, (*got)[0], "type", "budget")
	wantBody(t, (*got)[0], "budgetId", "bud_1")
	for _, unset := range []string{"costReportId", "display", "content", "options"} {
		if _, sent := (*got)[0].Body[unset]; sent {
			t.Errorf("create sent unset %s: %v", unset, (*got)[0].Body)
		}
	}
	if widget.Type != WidgetTypeBudget || widget.BudgetID == nil || *widget.BudgetID != "bud_1" {
		t.Fatalf("decoded %+v", widget)
	}
}

func TestCreateDashboardWidgetWhoseReadFailsKeepsTheID(t *testing.T) {
	c, _ := testClient(t,
		stub{201, `{"id":"wdg_1","title":"Notes"}`},
		stub{403, `{"title":"Forbidden","status":403,"code":"Forbidden"}`},
	)

	content := "Spend is *up*"
	_, err := c.CreateDashboardWidget(context.Background(), "ws_1", "dsh_1", &CreateDashboardWidgetInput{
		Type: WidgetTypeText, Content: &content, Title: "Notes", Position: WidgetPosition{W: 3, H: 2},
	})
	if id, ok := CreatedID(err); !ok || id != "wdg_1" {
		t.Fatalf("err = %v, want one carrying the created ID", err)
	}
}

func TestUpdateDashboardWidgetSendsOnlyWhatChanged(t *testing.T) {
	c, got := testClient(t, stub{200, `{"id":"wdg_1","type":"text","content":"New words","title":"Notes",
		"position":{"x":1,"y":1,"w":3,"h":2}}`})

	content := "New words"
	widget, err := c.UpdateDashboardWidget(context.Background(), "ws_1", "dsh_1", "wdg_1", &UpdateDashboardWidgetInput{
		Content:  &content,
		Position: &WidgetPosition{X: 1, Y: 1, W: 3, H: 2},
	})
	if err != nil {
		t.Fatal(err)
	}
	wantRequest(t, (*got)[0], "PUT", "/v1/dashboards/dsh_1/widgets/wdg_1")
	wantQuery(t, (*got)[0], "workspaceId", "ws_1")
	wantBody(t, (*got)[0], "content", "New words")
	for _, unset := range []string{"title", "display"} {
		if _, sent := (*got)[0].Body[unset]; sent {
			t.Errorf("update sent unset %s: %v", unset, (*got)[0].Body)
		}
	}
	if widget.Content == nil || *widget.Content != "New words" || widget.Display != nil {
		t.Fatalf("decoded %+v", widget)
	}
}

func TestDashboardWidgetOptionsAreSentAndReadBack(t *testing.T) {
	c, got := testClient(t, stub{200, `{"id":"wdg_1","type":"costReport","title":"Spend",
		"position":{"x":0,"y":0,"w":6,"h":4},"config":{"palette":"muted"},"options":{"palette":"muted"}}`})

	palette := ChartPaletteMuted
	widget, err := c.UpdateDashboardWidget(context.Background(), "ws_1", "dsh_1", "wdg_1", &UpdateDashboardWidgetInput{
		Options: &WidgetOptions{Palette: &palette},
	})
	if err != nil {
		t.Fatal(err)
	}
	options, _ := (*got)[0].Body["options"].(map[string]any)
	if options["palette"] != "muted" {
		t.Fatalf("update sent %v", (*got)[0].Body)
	}
	if _, sent := (*got)[0].Body["title"]; sent {
		t.Errorf("update sent an unset title: %v", (*got)[0].Body)
	}
	if widget.Options.Palette == nil || *widget.Options.Palette != ChartPaletteMuted {
		t.Fatalf("decoded %+v", widget.Options)
	}
}

func TestDashboardWidgetTableOptionsAreSentAndReadBack(t *testing.T) {
	c, got := testClient(t, stub{200, `{"id":"wdg_1","type":"costReport","title":"Spend",
		"position":{"x":0,"y":0,"w":6,"h":4},"config":{},
		"options":{"palette":null,"table":{"view":"period","top":10,"hideEmptyRows":true,"sort":null}}}`})

	view, top, hide := WidgetTableViewPeriod, 10, true
	widget, err := c.UpdateDashboardWidget(context.Background(), "ws_1", "dsh_1", "wdg_1", &UpdateDashboardWidgetInput{
		Options: &WidgetOptions{Table: &WidgetTableOptions{View: &view, Top: &top, HideEmptyRows: &hide}},
	})
	if err != nil {
		t.Fatal(err)
	}
	options, _ := (*got)[0].Body["options"].(map[string]any)
	table, _ := options["table"].(map[string]any)
	if table["view"] != "period" || table["top"] != float64(10) || table["hideEmptyRows"] != true {
		t.Fatalf("update sent %v", (*got)[0].Body)
	}
	for _, unset := range []string{"sort", "direction", "decimals", "showChange"} {
		if _, sent := table[unset]; sent {
			t.Errorf("update sent unset table.%s: %v", unset, table)
		}
	}
	if _, sent := options["palette"]; sent {
		t.Errorf("update sent an unset palette: %v", options)
	}
	read := widget.Options.Table
	if read == nil || read.View == nil || *read.View != WidgetTableViewPeriod || read.Top == nil || *read.Top != 10 || read.Sort != nil {
		t.Fatalf("decoded %+v", widget.Options.Table)
	}
}

func TestDashboardWidgetRangeIsSentAndReadBack(t *testing.T) {
	c, got := testClient(t, stub{200, `{"id":"wdg_1","type":"costReport","title":"Year",
		"position":{"x":0,"y":0,"w":6,"h":4},"config":{},
		"options":{"palette":null,"table":null,"range":{"dateInterval":"last12Months","startDate":null,"endDate":null,"dateBin":"month","comparisonMode":null}}}`})

	interval, bin := "last12Months", "month"
	widget, err := c.UpdateDashboardWidget(context.Background(), "ws_1", "dsh_1", "wdg_1", &UpdateDashboardWidgetInput{
		Options: &WidgetOptions{Range: &WidgetRange{DateInterval: &interval, DateBin: &bin}},
	})
	if err != nil {
		t.Fatal(err)
	}
	options, _ := (*got)[0].Body["options"].(map[string]any)
	sent, _ := options["range"].(map[string]any)
	if sent["dateInterval"] != "last12Months" || sent["dateBin"] != "month" || len(sent) != 2 {
		t.Fatalf("update sent %v", (*got)[0].Body)
	}
	read := widget.Options.Range
	if read == nil || read.DateInterval == nil || *read.DateInterval != "last12Months" || read.ComparisonMode != nil {
		t.Fatalf("decoded %+v", widget.Options.Range)
	}
}

func TestDashboardWidgetUseDashboardGroupingIsSentAndReadBack(t *testing.T) {
	c, got := testClient(t, stub{200, `{"id":"wdg_1","type":"costReport","title":"Spend",
		"position":{"x":0,"y":0,"w":6,"h":4},"config":{},
		"options":{"palette":null,"table":null,"range":null,"useDashboardGrouping":true}}`})

	use := true
	widget, err := c.UpdateDashboardWidget(context.Background(), "ws_1", "dsh_1", "wdg_1", &UpdateDashboardWidgetInput{
		Options: &WidgetOptions{UseDashboardGrouping: &use},
	})
	if err != nil {
		t.Fatal(err)
	}
	options, _ := (*got)[0].Body["options"].(map[string]any)
	if options["useDashboardGrouping"] != true || len(options) != 1 {
		t.Fatalf("update sent %v", (*got)[0].Body)
	}
	if widget.Options.UseDashboardGrouping == nil || !*widget.Options.UseDashboardGrouping {
		t.Fatalf("decoded %+v", widget.Options)
	}
}

func TestDeleteDashboardWidgetAndAMissingOneIsNotFound(t *testing.T) {
	c, got := testClient(t,
		stub{204, ""},
		stub{404, `{"title":"Not Found","status":404,"code":"not_found"}`},
	)

	if err := c.DeleteDashboardWidget(context.Background(), "ws_1", "dsh_1", "wdg_1"); err != nil {
		t.Fatal(err)
	}
	wantRequest(t, (*got)[0], "DELETE", "/v1/dashboards/dsh_1/widgets/wdg_1")
	wantQuery(t, (*got)[0], "workspaceId", "ws_1")

	if _, err := c.GetDashboardWidget(context.Background(), "ws_1", "dsh_1", "wdg_9"); !IsNotFound(err) {
		t.Fatalf("err = %v, want not found", err)
	}
}

func TestWidgetTypesMatchTheContract(t *testing.T) {
	wantContractValues(t, "WidgetType", []string{WidgetTypeCostReport, WidgetTypeText, WidgetTypeBudget})
}

func TestWidgetDisplaysMatchTheContract(t *testing.T) {
	wantContractValues(t, "WidgetDisplay", []string{WidgetDisplayChart, WidgetDisplayTable, WidgetDisplayKPI})
}

func TestListDashboardVersionsReadsThemNewestFirst(t *testing.T) {
	c, got := testClient(t, stub{200, `{"data":[
		{"id":"dshv_2","name":"Before the reorg","authorName":"Ada","savedAt":"2026-11-28T10:00:00Z","title":"Costs","widgetCount":3},
		{"id":"dshv_1","name":null,"authorName":null,"savedAt":"2026-11-27T10:00:00Z","title":"Costs","widgetCount":2}],
		"links":{"next":null}}`})

	page, err := c.ListDashboardVersions(context.Background(), "ws_1", "dsh_1", nil)
	if err != nil {
		t.Fatal(err)
	}
	wantRequest(t, (*got)[0], "GET", "/v1/dashboards/dsh_1/versions")
	wantQuery(t, (*got)[0], "workspaceId", "ws_1")
	if len(page.Data) != 2 || *page.Data[0].Name != "Before the reorg" || page.Data[1].Name != nil ||
		page.Data[1].AuthorName != nil || page.Data[0].WidgetCount != 3 {
		t.Fatalf("decoded %+v", page.Data)
	}
}

func TestRestoreDashboardVersionPostsTheWorkspaceAndReadsWhatWasSkipped(t *testing.T) {
	c, got := testClient(t, stub{200, `{"dashboard":{"id":"dsh_1","title":"Costs","dateInterval":"thisMonth","dateBin":"day",
		"widgets":[{"id":"wdg_1","type":"text","content":"Hi","title":"Note","position":{"x":0,"y":0,"w":6,"h":4}}]},
		"skippedWidgets":["Spend"]}`})

	restored, err := c.RestoreDashboardVersion(context.Background(), "", "dsh_1", "dshv_1")
	if err != nil {
		t.Fatal(err)
	}
	wantRequest(t, (*got)[0], "POST", "/v1/dashboards/dsh_1/versions/dshv_1/restore")
	wantBody(t, (*got)[0], "workspaceId", "ws_default")
	if restored.Dashboard.Widgets[0].Title != "Note" || len(restored.SkippedWidgets) != 1 || restored.SkippedWidgets[0] != "Spend" {
		t.Fatalf("decoded %+v", restored)
	}
}

func TestGetDashboardWidgetDataReadsTheWidgetsNumbers(t *testing.T) {
	c, got := testClient(t,
		stub{200, `{"summary":{"totalCost":"450.00000000","currency":"USD","measure":"cost"},"series":[],"breakdown":[],
			"startDate":"2026-03-01","endDate":"2026-03-31"}`},
		stub{400, `{"title":"Validation Failed","status":400,"code":"validation_failed","errors":[{"name":"widgetId","reason":"Only a report widget has cost data."}]}`})

	data, err := c.GetDashboardWidgetData(context.Background(), "ws_1", "dsh_1", "wdg_1")
	if err != nil {
		t.Fatal(err)
	}
	wantRequest(t, (*got)[0], "GET", "/v1/dashboards/dsh_1/widgets/wdg_1/data")
	wantQuery(t, (*got)[0], "workspaceId", "ws_1")
	if data.Summary.TotalCost == nil || *data.Summary.TotalCost != "450.00000000" || data.StartDate != "2026-03-01" {
		t.Fatalf("decoded %+v", data)
	}

	if _, err := c.GetDashboardWidgetData(context.Background(), "ws_1", "dsh_1", "wdg_note"); !IsBadRequest(err) {
		t.Fatalf("a text widget's data: %v, want a bad request", err)
	}
}

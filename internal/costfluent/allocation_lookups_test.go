package costfluent

import (
	"context"
	"testing"
)

// A create sends the definition and the dated entries as the API takes them, and reads the table
// back with its entries and the filter as the JSON document.
func TestCreateAllocationLookupSendsTheDefinitionAndDatedEntries(t *testing.T) {
	c, got := testClient(t, stub{201, `{"id":"alk_1","name":"Owners","keyField":"ServiceName",
		"columns":[{"name":"team","defaultValue":"unowned","preferTagKey":"team"}],
		"filter":"[{\"field\":\"Provider\",\"operator\":\"In\",\"values\":[\"aws\"]}]","entryCount":2,
		"entries":[{"key":"Amazon EC2","values":["platform"],"validUntil":"2026-11-01"},
		{"key":"Amazon EC2","values":["data"],"validFrom":"2026-11-01"}],"createdAt":"2026-12-10T00:00:00Z"}`})

	team, filter, switchDay := "team", "costs.provider = 'aws'", "2026-11-01"
	lookup, err := c.CreateAllocationLookup(context.Background(), &CreateAllocationLookupInput{
		Name: "Owners", KeyField: "ServiceName", Filter: &filter,
		Columns: []AllocationLookupColumn{{Name: "team", DefaultValue: "unowned", PreferTagKey: &team}},
		Entries: []AllocationLookupEntry{
			{Key: "Amazon EC2", Values: []string{"platform"}, ValidUntil: &switchDay},
			{Key: "Amazon EC2", Values: []string{"data"}, ValidFrom: &switchDay},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	g := (*got)[0]
	wantRequest(t, g, "POST", "/v1/allocation/lookups")
	wantBody(t, g, "workspaceId", "ws_default")
	wantBody(t, g, "keyField", "ServiceName")
	wantBody(t, g, "filter", filter)
	if _, sent := g.Body["keyTagKey"]; sent {
		t.Error("sent an unset keyTagKey")
	}
	entries, _ := g.Body["entries"].([]any)
	if len(entries) != 2 {
		t.Fatalf("sent entries %v", g.Body["entries"])
	}
	if second, _ := entries[1].(map[string]any); second["validFrom"] != switchDay || second["validUntil"] != nil {
		t.Errorf("second entry sent as %v", second)
	}
	columns, _ := g.Body["columns"].([]any)
	if first, _ := columns[0].(map[string]any); len(columns) != 1 || first["preferTagKey"] != "team" {
		t.Errorf("columns sent as %v", g.Body["columns"])
	}
	if lookup.ID != "alk_1" || lookup.EntryCount == nil || *lookup.EntryCount != 2 || len(lookup.Entries) != 2 ||
		lookup.Entries[1].ValidFrom == nil || *lookup.Entries[1].ValidFrom != switchDay ||
		lookup.Columns[0].PreferTagKey == nil || *lookup.Columns[0].PreferTagKey != "team" ||
		lookup.Filter == nil || *lookup.Filter == "" {
		t.Fatalf("decoded %+v", lookup)
	}
}

// An update without entries leaves them out of the body, which keeps them; an empty list is sent,
// which removes them.
func TestUpdateAllocationLookupSendsEntriesOnlyWhenGiven(t *testing.T) {
	body := `{"id":"alk_1","name":"Owners","keyField":"ServiceName","columns":[],"createdAt":"2026-12-10T00:00:00Z"}`
	c, got := testClient(t, stub{200, body}, stub{200, body})
	ctx := context.Background()

	if _, err := c.UpdateAllocationLookup(ctx, "ws_1", "alk_1", &UpdateAllocationLookupInput{Name: "Owners", KeyField: "ServiceName"}); err != nil {
		t.Fatal(err)
	}
	empty := []AllocationLookupEntry{}
	if _, err := c.UpdateAllocationLookup(ctx, "ws_1", "alk_1", &UpdateAllocationLookupInput{Name: "Owners", KeyField: "ServiceName", Entries: &empty}); err != nil {
		t.Fatal(err)
	}

	kept, cleared := (*got)[0], (*got)[1]
	wantRequest(t, kept, "PUT", "/v1/allocation/lookups/alk_1")
	wantQuery(t, kept, "workspaceId", "ws_1")
	if _, sent := kept.Body["entries"]; sent {
		t.Errorf("sent entries %v for an update that keeps them", kept.Body["entries"])
	}
	if columns, ok := kept.Body["columns"].([]any); !ok || len(columns) != 0 {
		t.Errorf("columns sent as %v, want an empty list", kept.Body["columns"])
	}
	if entries, ok := cleared.Body["entries"].([]any); !ok || len(entries) != 0 {
		t.Errorf("entries sent as %v, want an empty list", cleared.Body["entries"])
	}
}

// Replacing entries sends the whole list, an empty one when none is given, and keeps the definition.
func TestReplaceAllocationLookupEntriesSendsTheWholeList(t *testing.T) {
	c, got := testClient(t, stub{200, `{"id":"alk_1","name":"Owners","keyField":"ServiceName","columns":[],"entryCount":0,
		"entries":[],"createdAt":"2026-12-10T00:00:00Z"}`})

	lookup, err := c.ReplaceAllocationLookupEntries(context.Background(), "ws_1", "alk_1", &ReplaceAllocationLookupEntriesInput{})
	if err != nil {
		t.Fatal(err)
	}
	g := (*got)[0]
	wantRequest(t, g, "PUT", "/v1/allocation/lookups/alk_1/entries")
	if entries, ok := g.Body["entries"].([]any); !ok || len(entries) != 0 {
		t.Errorf("entries sent as %v, want an empty list", g.Body["entries"])
	}
	if lookup.EntryCount == nil || *lookup.EntryCount != 0 {
		t.Errorf("decoded entry count %v", lookup.EntryCount)
	}
}

// A listing carries no entries, and its tables read with neither entries nor a count.
func TestListAllocationLookupsReadsDefinitionsAlone(t *testing.T) {
	c, got := testClient(t, stub{200, `{"links":{},"data":[{"id":"alk_1","name":"Owners","keyField":"Tag","keyTagKey":"app",
		"columns":[{"name":"team","defaultValue":"unowned"}],"createdAt":"2026-12-10T00:00:00Z"}]}`})

	lookups, err := c.ListAllocationLookups(context.Background(), "ws_1")
	if err != nil {
		t.Fatal(err)
	}
	wantRequest(t, (*got)[0], "GET", "/v1/allocation/lookups")
	wantQuery(t, (*got)[0], "workspaceId", "ws_1")
	if len(lookups) != 1 || lookups[0].KeyTagKey == nil || *lookups[0].KeyTagKey != "app" ||
		lookups[0].EntryCount != nil || lookups[0].Entries != nil || lookups[0].Columns[0].PreferTagKey != nil {
		t.Fatalf("decoded %+v", lookups)
	}
}

// A create sends the patterns in their order with their dates, and reads them back.
func TestCreateAllocationLookupSendsThePatternsInOrder(t *testing.T) {
	c, got := testClient(t, stub{201, `{"id":"alk_1","name":"Owners","keyField":"SubAccount","columns":[],"entryCount":0,"entries":[],
		"patterns":[{"pattern":"^prod-","values":["platform"],"validUntil":"2026-11-01"},{"pattern":"-data$","values":["data"]}],
		"createdAt":"2026-12-10T00:00:00Z"}`})

	end := "2026-11-01"
	lookup, err := c.CreateAllocationLookup(context.Background(), &CreateAllocationLookupInput{
		Name: "Owners", KeyField: "SubAccount",
		Patterns: []AllocationLookupPattern{
			{Pattern: "^prod-", Values: []string{"platform"}, ValidUntil: &end},
			{Pattern: "-data$", Values: []string{"data"}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	sent, _ := (*got)[0].Body["patterns"].([]any)
	if len(sent) != 2 {
		t.Fatalf("sent patterns %v", (*got)[0].Body["patterns"])
	}
	first, _ := sent[0].(map[string]any)
	if _, from := first["validFrom"]; first["pattern"] != "^prod-" || first["validUntil"] != end || from {
		t.Errorf("first pattern sent as %v", first)
	}
	if len(lookup.Patterns) != 2 || lookup.Patterns[0].Pattern != "^prod-" || lookup.Patterns[0].ValidUntil == nil ||
		*lookup.Patterns[0].ValidUntil != end || lookup.Patterns[1].Values[0] != "data" {
		t.Fatalf("decoded %+v", lookup.Patterns)
	}
}

// An update or an entry replacement without patterns leaves them out of the body, which keeps
// them; an empty list is sent, which clears them.
func TestAllocationLookupWritesSendPatternsOnlyWhenGiven(t *testing.T) {
	ctx := context.Background()
	empty := []AllocationLookupPattern{}
	for name, write := range map[string]func(*Client, *[]AllocationLookupPattern) error{
		"update": func(c *Client, patterns *[]AllocationLookupPattern) error {
			_, err := c.UpdateAllocationLookup(ctx, "ws_1", "alk_1",
				&UpdateAllocationLookupInput{Name: "Owners", KeyField: "ServiceName", Patterns: patterns})
			return err
		},
		"replace entries": func(c *Client, patterns *[]AllocationLookupPattern) error {
			_, err := c.ReplaceAllocationLookupEntries(ctx, "ws_1", "alk_1", &ReplaceAllocationLookupEntriesInput{Patterns: patterns})
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			body := `{"id":"alk_1","name":"Owners","keyField":"ServiceName","columns":[],"createdAt":"2026-12-10T00:00:00Z"}`
			c, got := testClient(t, stub{200, body}, stub{200, body})
			if err := write(c, nil); err != nil {
				t.Fatal(err)
			}
			if err := write(c, &empty); err != nil {
				t.Fatal(err)
			}
			if patterns, sent := (*got)[0].Body["patterns"]; sent {
				t.Errorf("sent patterns %v for a write that keeps them", patterns)
			}
			if patterns, ok := (*got)[1].Body["patterns"].([]any); !ok || len(patterns) != 0 {
				t.Errorf("patterns sent as %v, want an empty list", (*got)[1].Body["patterns"])
			}
		})
	}
}

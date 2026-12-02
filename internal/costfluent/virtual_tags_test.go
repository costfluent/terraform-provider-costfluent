package costfluent

import (
	"context"
	"reflect"
	"testing"
)

const serviceFilter = `[{"field":"ServiceName","operator":"In","values":["Amazon EC2"]}]`

const virtualTagJSON = `{"id":"vtg_1","key":"team","defaultValue":"unowned",
	"collapsedTagKeys":["team","Team"],
	"rules":[{"value":"platform","filter":"[{\"field\":\"ServiceName\",\"operator\":\"In\",\"values\":[\"Amazon EC2\"]}]"}],
	"createdAt":"2026-09-01T00:00:00Z"}`

func TestCreateVirtualTagReadsItBack(t *testing.T) {
	c, got := testClient(t, stub{200, `{"id":"vtg_1","key":"team"}`}, stub{200, virtualTagJSON})

	tag, err := c.CreateVirtualTag(context.Background(), &CreateVirtualTagInput{
		Key:              "team",
		CollapsedTagKeys: []string{"team", "Team"},
		Rules:            []VirtualTagRule{{Value: "platform", Filter: serviceFilter}},
	})
	if err != nil {
		t.Fatal(err)
	}
	wantRequest(t, (*got)[0], "POST", "/v1/virtual-tags")
	wantBody(t, (*got)[0], "key", "team")
	wantRequest(t, (*got)[1], "GET", "/v1/virtual-tags/vtg_1")
	if len(tag.Rules) != 1 || tag.Rules[0].Value != "platform" || tag.Rules[0].Filter != serviceFilter {
		t.Fatalf("decoded rules %+v", tag.Rules)
	}
	if len(tag.CollapsedTagKeys) != 2 || tag.CollapsedTagKeys[1] != "Team" || *tag.DefaultValue != "unowned" {
		t.Fatalf("decoded %+v", tag)
	}
}

func TestUpdateVirtualTagIsPatchWithWorkspaceInBody(t *testing.T) {
	c, got := testClient(t, stub{200, virtualTagJSON})

	value := "none"
	tag, err := c.UpdateVirtualTag(context.Background(), "vtg_1", &UpdateVirtualTagInput{DefaultValue: &value})
	if err != nil {
		t.Fatal(err)
	}
	if len(*got) != 1 {
		t.Fatalf("sent %d requests, want the PATCH alone", len(*got))
	}
	wantRequest(t, (*got)[0], "PATCH", "/v1/virtual-tags/vtg_1")
	wantBody(t, (*got)[0], "workspaceId", "ws_default")
	wantBody(t, (*got)[0], "defaultValue", "none")
	if len(tag.Rules) != 1 || tag.Rules[0].Value != "platform" || *tag.DefaultValue != "unowned" {
		t.Fatalf("decoded %+v", tag)
	}
}

func TestListVirtualTagsScopesToTheWorkspace(t *testing.T) {
	c, got := testClient(t, stub{200, `{"links":{"self":"/v1/virtual-tags"},"data":[]}`})

	if _, err := c.ListVirtualTags(context.Background(), "ws_1", nil); err != nil {
		t.Fatal(err)
	}
	wantQuery(t, (*got)[0], "workspaceId", "ws_1")
}

func TestPreviewVirtualTagSendsTheDraftAndReadsEachValue(t *testing.T) {
	c, got := testClient(t, stub{200, `{"totalCost":"840.00000000","currency":"USD","startDate":"2026-03-01",
		"endDate":"2026-03-31","values":[{"key":"web","cost":"450.00000000"},{"key":"","cost":"300.00000000"},
		{"key":"payments","cost":"90.00000000"}],"historyFloor":null,
		"presentation":{"conversions":[],"unconverted":[],"totalsByCurrency":[]}}`})

	start, end := "2026-03-01", "2026-03-31"
	preview, err := c.PreviewVirtualTag(context.Background(), &PreviewVirtualTagInput{
		Key: "team", CollapsedTagKeys: []string{"team"},
		Rules:     []VirtualTagRule{{Value: "web", Filter: "costs.resource_name LIKE 'web-%'"}},
		StartDate: &start, EndDate: &end,
	})
	if err != nil {
		t.Fatal(err)
	}
	g := (*got)[0]
	wantRequest(t, g, "POST", "/v1/virtual-tags/preview")
	for key, want := range map[string]any{
		"workspaceId": "ws_default", "key": "team", "startDate": start, "endDate": end,
	} {
		wantBody(t, g, key, want)
	}
	for key, want := range map[string]any{
		"collapsedTagKeys": []any{"team"},
		"rules":            []any{map[string]any{"value": "web", "filter": "costs.resource_name LIKE 'web-%'"}},
	} {
		if !reflect.DeepEqual(g.Body[key], want) {
			t.Errorf("body %s = %v, want %v", key, g.Body[key], want)
		}
	}
	for _, key := range []string{"defaultValue", "description"} {
		if v, sent := g.Body[key]; sent {
			t.Errorf("sent %s = %v, which a preview does not take", key, v)
		}
	}
	if preview.TotalCost == nil || *preview.TotalCost != "840.00000000" || preview.Currency == nil || *preview.Currency != "USD" {
		t.Fatalf("preview = %+v", preview)
	}
	if len(preview.Values) != 3 || preview.Values[1].Key != "" || preview.Values[1].Cost != "300.00000000" {
		t.Errorf("values = %+v, want the unmatched cost under the empty value", preview.Values)
	}
	if preview.HistoryFloor != nil {
		t.Errorf("historyFloor = %v, want none", *preview.HistoryFloor)
	}
}

// An unset window is left to the API, which ends it on the workspace's today; nil lists go as
// empty ones, which the API reads as no rule and no collapsed key.
func TestPreviewVirtualTagLeavesAnUnsetWindowToTheAPI(t *testing.T) {
	c, got := testClient(t, stub{200, `{"totalCost":null,"currency":null,"startDate":"2026-03-02","endDate":"2026-03-31",
		"values":[{"key":"web (EUR)","cost":"10"},{"key":"web (USD)","cost":"20"}],
		"presentation":{"totalsByCurrency":[{"currency":"EUR","amount":"10"},{"currency":"USD","amount":"20"}]}}`})

	preview, err := c.PreviewVirtualTag(context.Background(), &PreviewVirtualTagInput{WorkspaceID: "ws_1", Key: "team"})
	if err != nil {
		t.Fatal(err)
	}
	g := (*got)[0]
	wantBody(t, g, "workspaceId", "ws_1")
	for _, key := range []string{"rules", "collapsedTagKeys"} {
		if !reflect.DeepEqual(g.Body[key], []any{}) {
			t.Errorf("body %s = %v, want an empty list", key, g.Body[key])
		}
	}
	for _, key := range []string{"startDate", "endDate"} {
		if v, sent := g.Body[key]; sent {
			t.Errorf("sent %s = %v, want the API's default", key, v)
		}
	}
	if preview.TotalCost != nil || preview.Currency != nil {
		t.Errorf("total = %v %v, want none over mixed currencies", preview.TotalCost, preview.Currency)
	}
	if preview.Presentation == nil || len(preview.Presentation.TotalsByCurrency) != 2 {
		t.Errorf("presentation = %+v, want the totals per currency", preview.Presentation)
	}
}

// A value map goes out as given on create, update and preview, and reads back with the tag; a nil
// map on create or preview goes as an empty one and on update is left out, which keeps it.
func TestVirtualTagValueMapIsSentAndReadBack(t *testing.T) {
	mapped := `{"id":"vtg_1","key":"environment","collapsedTagKeys":["env"],"rules":[],
		"valueMap":[{"spellings":["prod","prd"],"value":"production"}],"createdAt":"2026-09-01T00:00:00Z"}`
	c, got := testClient(t, stub{200, `{"id":"vtg_1","key":"environment"}`}, stub{200, mapped},
		stub{200, mapped}, stub{200, mapped})

	entry := VirtualTagValueMapping{Spellings: []string{"Prod", "PRD"}, Value: "production"}
	tag, err := c.CreateVirtualTag(context.Background(), &CreateVirtualTagInput{
		Key: "environment", CollapsedTagKeys: []string{"env"}, ValueMap: []VirtualTagValueMapping{entry},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []any{map[string]any{"spellings": []any{"Prod", "PRD"}, "value": "production"}}
	if !reflect.DeepEqual((*got)[0].Body["valueMap"], want) {
		t.Errorf("create valueMap = %v, want %v", (*got)[0].Body["valueMap"], want)
	}
	if len(tag.ValueMap) != 1 || tag.ValueMap[0].Value != "production" || tag.ValueMap[0].Spellings[1] != "prd" {
		t.Fatalf("decoded valueMap %+v", tag.ValueMap)
	}

	cleared := []VirtualTagValueMapping{}
	if _, err := c.UpdateVirtualTag(context.Background(), "vtg_1", &UpdateVirtualTagInput{ValueMap: &cleared}); err != nil {
		t.Fatal(err)
	}
	if v, sent := (*got)[2].Body["valueMap"]; !sent || !reflect.DeepEqual(v, []any{}) {
		t.Errorf("update with an empty map sent valueMap = %v (sent %v), want []", v, sent)
	}

	if _, err := c.UpdateVirtualTag(context.Background(), "vtg_1", &UpdateVirtualTagInput{}); err != nil {
		t.Fatal(err)
	}
	if v, sent := (*got)[3].Body["valueMap"]; sent {
		t.Errorf("update without a map sent valueMap = %v, which would replace the stored one", v)
	}
}

// The preview answers each rule's overlap; an index of nil is the collapsed tag keys.
func TestPreviewVirtualTagReadsEachRulesOverlap(t *testing.T) {
	c, got := testClient(t, stub{200, `{"totalCost":"75","currency":"USD","startDate":"2026-03-01",
		"endDate":"2026-03-31","values":[],"rulesCurrency":"USD","rules":[
		{"ruleIndex":0,"matchedCost":"50","claimedCost":"20","claimedEarlier":[{"byRuleIndex":null,"cost":"30"}]},
		{"ruleIndex":1,"matchedCost":"75","claimedCost":"0","claimedEarlier":[{"byRuleIndex":0,"cost":"20"}]}]}`})

	preview, err := c.PreviewVirtualTag(context.Background(), &PreviewVirtualTagInput{Key: "team", CollapsedTagKeys: []string{"team"}})
	if err != nil {
		t.Fatal(err)
	}
	if v := (*got)[0].Body["valueMap"]; !reflect.DeepEqual(v, []any{}) {
		t.Errorf("preview valueMap = %v, want []", v)
	}
	if preview.RulesCurrency == nil || *preview.RulesCurrency != "USD" || len(preview.Rules) != 2 {
		t.Fatalf("preview = %+v", preview)
	}
	if first := preview.Rules[0].ClaimedEarlier[0]; first.ByRuleIndex != nil || first.Cost != "30" {
		t.Errorf("first rule's claim = %+v, want the tag keys' 30", first)
	}
	if second := preview.Rules[1].ClaimedEarlier[0]; second.ByRuleIndex == nil || *second.ByRuleIndex != 0 {
		t.Errorf("second rule's claim = %+v, want rule 0", second)
	}
}

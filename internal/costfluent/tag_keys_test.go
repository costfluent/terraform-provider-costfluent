package costfluent

import (
	"context"
	"testing"
)

// Tag keys are the organization's, so the client's default workspace is not sent.
func TestListTagKeysReadsOnePageOfTheOrganizationsKeys(t *testing.T) {
	c, got := testClient(t, stub{200, `{"links":{"self":"/v1/tag-keys?page=1","next":"/v1/tag-keys?page=2"},
		"data":[{"id":"tag_1","key":"team","providerKeys":["aws","gcp"],"lastSeenAt":"2026-10-20T00:00:00Z",
		"createdAt":"2026-01-02T00:00:00Z","isHidden":false,"isPreferred":true},
		{"id":"tag_2","key":"cost-center","providerKeys":["aws"],"lastSeenAt":null,"createdAt":"2026-01-02T00:00:00Z",
		"isHidden":true,"isPreferred":false}]}`})

	keys, err := c.ListTagKeys(context.Background(), &ListTagKeysOptions{ProviderKey: "aws", PageOptions: PageOptions{Page: 1, Limit: 100}})
	if err != nil {
		t.Fatal(err)
	}
	g := (*got)[0]
	wantRequest(t, g, "GET", "/v1/tag-keys")
	wantQuery(t, g, "providerKey", "aws")
	wantQuery(t, g, "page", "1")
	wantQuery(t, g, "limit", "100")
	if v, sent := g.Query["workspaceId"]; sent {
		t.Errorf("sent workspaceId = %v to an organization read", v)
	}
	if !keys.Links.HasNextPage() || len(keys.Data) != 2 {
		t.Fatalf("decoded %+v", keys)
	}
	team, hidden := keys.Data[0], keys.Data[1]
	if team.ID != "tag_1" || team.Key != "team" || len(team.ProviderKeys) != 2 || team.LastSeenAt == nil ||
		team.CreatedAt.IsZero() || team.IsHidden || !team.IsPreferred {
		t.Fatalf("decoded %+v", team)
	}
	if hidden.LastSeenAt != nil || !hidden.IsHidden || hidden.IsPreferred {
		t.Fatalf("decoded %+v", hidden)
	}
}

func TestListTagKeysWithoutOptionsSendsNoFilter(t *testing.T) {
	c, got := testClient(t, stub{200, `{"links":{"self":"/v1/tag-keys"},"data":[]}`})

	if _, err := c.ListTagKeys(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	if q := (*got)[0].Query; len(q) != 0 {
		t.Errorf("query %v, want none", q)
	}
}

// Only the fields set are sent, so a restriction leaves the menu placement as it is, and the key comes
// back as stored.
func TestUpdateTagKeySendsOnlyTheFieldsSet(t *testing.T) {
	c, got := testClient(t, stub{200, `{"id":"tag_1","key":"env","providerKeys":["aws"],"createdAt":"2026-09-01T00:00:00Z",` +
		`"isHidden":false,"isPreferred":true,"isRestricted":true}`})

	restricted := true
	key, err := c.UpdateTagKey(context.Background(), "tag_1", &UpdateTagKeyInput{IsRestricted: &restricted})
	if err != nil {
		t.Fatal(err)
	}
	wantRequest(t, (*got)[0], "PATCH", "/v1/tag-keys/tag_1")
	if body := (*got)[0].Body; len(body) != 1 || body["isRestricted"] != true {
		t.Fatalf("sent %v, want only isRestricted = true", body)
	}
	if v, sent := (*got)[0].Query["workspaceId"]; sent {
		t.Errorf("sent workspaceId = %v to an organization write", v)
	}
	if !key.IsRestricted || !key.IsPreferred || key.IsHidden {
		t.Fatalf("decoded %+v", key)
	}
}

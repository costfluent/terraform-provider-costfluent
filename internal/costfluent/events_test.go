package costfluent

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestListEventsSendsItsFiltersAndWalksPages(t *testing.T) {
	c, got := testClient(t,
		stub{200, `{"links":{},"data":[{"id":"evt_1","type":"budget_alert","occurredAt":"2026-11-20T12:00:00Z",
			"workspaceId":"wsp_1","connectionId":null,"data":{"budget_id":"bud_1","threshold_percent":80}}]}`},
		stub{200, `{"links":{"next":"/v1/events?page=2&limit=100"},"data":[{"id":"evt_2","type":"provider_health",
			"occurredAt":"2026-11-20T13:00:00Z","connectionId":"prv_1","data":{"connection_id":"prv_1"}}]}`},
		stub{200, `{"links":{},"data":[{"id":"evt_3","type":"audit.event","occurredAt":"2026-11-20T14:00:00Z","data":null}]}`},
	)

	from := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	to := time.Date(2026, 11, 21, 1, 0, 0, 0, time.FixedZone("CET", 60*60))
	page, err := c.ListEvents(context.Background(), &ListEventsOptions{
		PageOptions: PageOptions{Page: 1, Limit: 10},
		Type:        "budget_alert", WorkspaceID: "wsp_1", From: from, To: to,
	})
	if err != nil {
		t.Fatal(err)
	}
	wantRequest(t, (*got)[0], "GET", "/v1/events")
	wantQuery(t, (*got)[0], "type", "budget_alert")
	wantQuery(t, (*got)[0], "workspaceId", "wsp_1")
	wantQuery(t, (*got)[0], "from", "2026-11-01T00:00:00Z")
	wantQuery(t, (*got)[0], "to", "2026-11-21T00:00:00Z")
	wantQuery(t, (*got)[0], "page", "1")
	wantQuery(t, (*got)[0], "limit", "10")

	event := page.Data[0]
	if event.ID != "evt_1" || event.Type != "budget_alert" || event.WorkspaceID == nil || *event.WorkspaceID != "wsp_1" ||
		event.ConnectionID != nil || event.Data["budget_id"] != "bud_1" || event.Data["threshold_percent"] != float64(80) ||
		!event.OccurredAt.Equal(time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)) {
		t.Fatalf("decoded %+v", event)
	}

	all, err := c.ListAllEvents(context.Background(), &ListEventsOptions{Type: "provider_health"}, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 2 || all[0].ConnectionID == nil || *all[0].ConnectionID != "prv_1" || all[1].ID != "evt_3" {
		t.Fatalf("listed %+v", all)
	}
	if all[1].Data != nil {
		t.Fatalf("an unrendered event's data decoded as %v", all[1].Data)
	}
	wantQuery(t, (*got)[1], "type", "provider_health")
	wantQuery(t, (*got)[2], "page", "2")
}

func TestListEventsSendsNoFilterItWasNotGiven(t *testing.T) {
	c, got := testClient(t, stub{200, `{"links":{},"data":[]}`})

	if _, err := c.ListEvents(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	if q := (*got)[0].Query; len(q) != 0 {
		t.Errorf("sent query %v unasked", q)
	}
}

func TestGetEventReadsOneByItsIDAndReportsOneItMayNotReadAsNotFound(t *testing.T) {
	c, got := testClient(t,
		stub{200, `{"id":"evt_1","type":"savings_item_status","occurredAt":"2026-11-20T12:00:00Z","data":{"status":"accepted"}}`},
		stub{404, `{"type":"about:blank","title":"Not Found","status":404,"code":"not_found"}`},
	)

	event, err := c.GetEvent(context.Background(), "evt_1")
	if err != nil {
		t.Fatal(err)
	}
	wantRequest(t, (*got)[0], "GET", "/v1/events/evt_1")
	if event.Type != "savings_item_status" || event.WorkspaceID != nil {
		t.Fatalf("decoded %+v", event)
	}

	_, err = c.GetEvent(context.Background(), "evt_hidden")
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.StatusCode != 404 {
		t.Fatalf("expected a 404 APIError, got %v", err)
	}
}

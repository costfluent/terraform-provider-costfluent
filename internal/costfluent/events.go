package costfluent

import (
	"context"
	"net/http"
	"net/url"
	"time"
)

// Event is one event of the last 30 days, as every webhook delivery of it carries it: its ID is
// a delivery's event_id and its Type the event_type. Data holds the event's own fields as
// encoding/json decodes them, as the webhooks page documents them for its type; it is nil for an
// audit event this release cannot render. WorkspaceID names the workspace the event happened in and ConnectionID the connection a
// connection event reports; each is nil for the others.
type Event struct {
	ID           string         `json:"id"`
	Type         string         `json:"type"`
	OccurredAt   time.Time      `json:"occurredAt"`
	WorkspaceID  *string        `json:"workspaceId,omitempty"`
	ConnectionID *string        `json:"connectionId,omitempty"`
	Data         map[string]any `json:"data,omitempty"`
}

// ListEventsOptions narrows an event listing. An empty field or a zero time sends no filter. From
// and To bound when the event occurred as a half-open interval of instants: an event at From is
// listed, and one at exactly To is not.
type ListEventsOptions struct {
	PageOptions
	Type        string
	WorkspaceID string
	From        time.Time
	To          time.Time
}

func (o *ListEventsOptions) apply(req *http.Request) {
	o.PageOptions.apply(req)
	q := req.URL.Query()
	for key, value := range map[string]string{"type": o.Type, "workspaceId": o.WorkspaceID} {
		if value != "" {
			q.Set(key, value)
		}
	}
	if !o.From.IsZero() {
		q.Set("from", o.From.UTC().Format(time.RFC3339))
	}
	if !o.To.IsZero() {
		q.Set("to", o.To.UTC().Format(time.RFC3339))
	}
	req.URL.RawQuery = q.Encode()
}

// ListEvents returns a page of the events the token may read, newest first, including events no
// webhook received. Each is read as the object it reports: it needs CapabilityViewWorkspace, and a
// connection's, the plan's or the audit log's events need the capability that reads those.
func (c *Client) ListEvents(ctx context.Context, opts *ListEventsOptions) (*ListResponse[Event], error) {
	req, err := c.newRequest(ctx, http.MethodGet, "/v1/events", nil)
	if err != nil {
		return nil, err
	}
	if opts != nil {
		opts.apply(req)
	}

	var resp ListResponse[Event]
	if err := c.do(req, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

// ListAllEvents fetches every page of the events the filters of opts select; its page options are
// ignored.
func (c *Client) ListAllEvents(ctx context.Context, opts *ListEventsOptions, pageSize int) ([]Event, error) {
	filters := ListEventsOptions{}
	if opts != nil {
		filters = *opts
	}
	return listAll(pageSize, func(p *PageOptions) (*ListResponse[Event], error) {
		filters.PageOptions = *p
		return c.ListEvents(ctx, &filters)
	})
}

// GetEvent returns one event by its ID, a webhook delivery's event_id. An event the token may not
// read is not found, as one that does not exist.
func (c *Client) GetEvent(ctx context.Context, id string) (*Event, error) {
	req, err := c.newRequest(ctx, http.MethodGet, "/v1/events/"+url.PathEscape(id), nil)
	if err != nil {
		return nil, err
	}

	var event Event
	if err := c.do(req, &event); err != nil {
		return nil, err
	}
	return &event, nil
}

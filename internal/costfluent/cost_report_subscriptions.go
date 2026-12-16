package costfluent

import (
	"context"
	"net/http"
	"net/url"
	"time"
)

// CostReportSubscription delivers a saved cost report on a schedule to email, Slack or Teams
// apps. ScheduleType is daily, weekdays, weekly, monthly or onDemand, which only a send now
// sends; DeliveryHour is the hour, 0 to 23, on the wall clock of TimeZone. A weekly schedule sends
// on DayOfWeek (Monday when nil); a monthly one on DayOfMonth (the 1st when both are nil) or on the
// WeekOfMonth's DayOfWeek. Blocks nil is the fixed body.
type CostReportSubscription struct {
	ID              string                        `json:"id"`
	CostReportID    string                        `json:"costReportId"`
	Name            string                        `json:"name"`
	ScheduleType    string                        `json:"scheduleType"`
	DeliveryHour    int                           `json:"deliveryHour"`
	TimeZone        string                        `json:"timeZone"`
	AppIDs          []string                      `json:"appIds"`
	IsActive        bool                          `json:"isActive"`
	LastSentAt      *time.Time                    `json:"lastSentAt,omitempty"`
	NextScheduledAt *time.Time                    `json:"nextScheduledAt,omitempty"`
	CreatedAt       time.Time                     `json:"createdAt"`
	UpdatedAt       *time.Time                    `json:"updatedAt,omitempty"`
	DayOfWeek       *string                       `json:"dayOfWeek,omitempty"`
	DayOfMonth      *int                          `json:"dayOfMonth,omitempty"`
	WeekOfMonth     *string                       `json:"weekOfMonth,omitempty"`
	Blocks          []CostReportSubscriptionBlock `json:"blocks,omitempty"`
	// SendRequestedAt is a send now not yet sent; the scheduler sends it within five minutes.
	SendRequestedAt *time.Time `json:"sendRequestedAt,omitempty"`
	// ETag is the stored version this response carried, to send back with IfMatch. Empty from a
	// list, which carries no versions.
	ETag string `json:"-"`
}

func (s *CostReportSubscription) setETag(etag string) { s.ETag = etag }

// The kinds of a delivery's block.
const (
	SubscriptionBlockSummary   = "summary"
	SubscriptionBlockTopGroups = "topGroups"
	SubscriptionBlockChanges   = "changes"
	SubscriptionBlockAlerts    = "alerts"
	SubscriptionBlockText      = "text"
	SubscriptionBlockDivider   = "divider"
	SubscriptionBlockSavings   = "savings"
)

// CostReportSubscriptionBlock is one section of a delivery; each Kind takes only its own options.
// Limit is the rows of a topGroups or changes block, 5 to 50. A changes block groups by one to
// four GroupBy slots and keeps movements past MinAmount (in the report's presented currency) and
// MinPercent; Direction is both, increases or decreases and Layout tree or table. Text is a text
// block's plain text with the placeholders {report}, {subscription}, {period}, {total}, {change}
// and {dataThrough}. SavingsViewID is a savings block's saved savings view, in the subscription's
// workspace; storing one needs a token that may view savings findings.
type CostReportSubscriptionBlock struct {
	Kind       string     `json:"kind"`
	Limit      *int       `json:"limit,omitempty"`
	GroupBy    []Grouping `json:"groupBy,omitempty"`
	MinAmount  *Decimal   `json:"minAmount,omitempty"`
	MinPercent *Decimal   `json:"minPercent,omitempty"`
	Direction  string     `json:"direction,omitempty"`
	Layout     string     `json:"layout,omitempty"`
	Text       string     `json:"text,omitempty"`
	// SavingsViewID stays named after the view is deleted; a delivery then states the deletion.
	SavingsViewID string `json:"savingsViewId,omitempty"`
}

// ListCostReportSubscriptions returns a page of a workspace's report notifications, of one report
// when costReportID is set. An empty workspaceID uses the client's default workspace.
func (c *Client) ListCostReportSubscriptions(
	ctx context.Context, workspaceID, costReportID string, opts *PageOptions,
) (*ListResponse[CostReportSubscription], error) {
	req, err := c.newWorkspaceRequest(ctx, http.MethodGet, "/v1/cost-report-subscriptions", workspaceID, nil)
	if err != nil {
		return nil, err
	}
	if costReportID != "" {
		q := req.URL.Query()
		q.Set("costReportId", costReportID)
		req.URL.RawQuery = q.Encode()
	}
	opts.apply(req)

	var resp ListResponse[CostReportSubscription]
	if err := c.do(req, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

// GetCostReportSubscription returns one report notification of a workspace.
func (c *Client) GetCostReportSubscription(ctx context.Context, workspaceID, id string) (*CostReportSubscription, error) {
	req, err := c.newWorkspaceRequest(ctx, http.MethodGet, subscriptionPath(id), workspaceID, nil)
	if err != nil {
		return nil, err
	}

	var subscription CostReportSubscription
	if err := c.do(req, &subscription); err != nil {
		return nil, err
	}
	return &subscription, nil
}

// CreateCostReportSubscriptionInput schedules a report to email, Slack or Teams apps.
// DeliveryHour defaults to 9 and TimeZone to the workspace's zone; WorkspaceID falls back to the
// client's default workspace.
type CreateCostReportSubscriptionInput struct {
	WorkspaceID  string                        `json:"workspaceId"`
	CostReportID string                        `json:"costReportId"`
	Name         string                        `json:"name"`
	ScheduleType string                        `json:"scheduleType"`
	DeliveryHour *int                          `json:"deliveryHour,omitempty"`
	TimeZone     string                        `json:"timeZone,omitempty"`
	AppIDs       []string                      `json:"appIds"`
	DayOfWeek    string                        `json:"dayOfWeek,omitempty"`
	DayOfMonth   *int                          `json:"dayOfMonth,omitempty"`
	WeekOfMonth  string                        `json:"weekOfMonth,omitempty"`
	Blocks       []CostReportSubscriptionBlock `json:"blocks,omitempty"`
}

// CreateCostReportSubscription creates a report notification and returns it as stored.
func (c *Client) CreateCostReportSubscription(
	ctx context.Context, input *CreateCostReportSubscriptionInput,
) (*CostReportSubscription, error) {
	body := *input
	var err error
	if body.WorkspaceID, err = c.requireWorkspace(body.WorkspaceID); err != nil {
		return nil, err
	}
	req, err := c.newCreateRequest(ctx, "/v1/cost-report-subscriptions", &body)
	if err != nil {
		return nil, err
	}

	var created createdRef
	if err := c.do(req, &created); err != nil {
		return nil, err
	}
	return readCreated(created.ID, func() (*CostReportSubscription, error) {
		return c.GetCostReportSubscription(ctx, body.WorkspaceID, created.ID)
	})
}

// UpdateCostReportSubscriptionInput changes the fields it sets; nil leaves each as it is, and
// AppIDs replaces the destinations. A DayOfMonth replaces a stored WeekOfMonth and the reverse;
// Blocks set to an empty slice goes back to the fixed body. WorkspaceID falls back to the client's
// default workspace.
type UpdateCostReportSubscriptionInput struct {
	WorkspaceID  string                         `json:"workspaceId"`
	Name         *string                        `json:"name,omitempty"`
	ScheduleType *string                        `json:"scheduleType,omitempty"`
	DeliveryHour *int                           `json:"deliveryHour,omitempty"`
	TimeZone     *string                        `json:"timeZone,omitempty"`
	AppIDs       *[]string                      `json:"appIds,omitempty"`
	DayOfWeek    *string                        `json:"dayOfWeek,omitempty"`
	DayOfMonth   *int                           `json:"dayOfMonth,omitempty"`
	WeekOfMonth  *string                        `json:"weekOfMonth,omitempty"`
	Blocks       *[]CostReportSubscriptionBlock `json:"blocks,omitempty"`
}

// UpdateCostReportSubscription changes a report notification and returns it as stored.
func (c *Client) UpdateCostReportSubscription(
	ctx context.Context, id string, input *UpdateCostReportSubscriptionInput, opts ...RequestOption,
) (*CostReportSubscription, error) {
	body := *input
	var err error
	if body.WorkspaceID, err = c.requireWorkspace(body.WorkspaceID); err != nil {
		return nil, err
	}
	req, err := c.newRequest(ctx, http.MethodPatch, subscriptionPath(id), &body)
	if err != nil {
		return nil, err
	}
	applyOptions(req, opts)

	var subscription CostReportSubscription
	if err := c.do(req, &subscription); err != nil {
		return nil, err
	}
	return &subscription, nil
}

// DeleteCostReportSubscription removes a report notification.
func (c *Client) DeleteCostReportSubscription(ctx context.Context, workspaceID, id string, opts ...RequestOption) error {
	return c.subscriptionAction(ctx, http.MethodDelete, workspaceID, id, "", opts...)
}

// ActivateCostReportSubscription resumes a paused report notification. The answer carries no
// subscription, and the version changes: read it again for the ETag a later write sends.
func (c *Client) ActivateCostReportSubscription(ctx context.Context, workspaceID, id string, opts ...RequestOption) error {
	return c.subscriptionAction(ctx, http.MethodPost, workspaceID, id, "/activate", opts...)
}

// DeactivateCostReportSubscription pauses a report notification without deleting it. The answer
// carries no subscription, and the version changes: read it again for the ETag a later write sends.
func (c *Client) DeactivateCostReportSubscription(ctx context.Context, workspaceID, id string, opts ...RequestOption) error {
	return c.subscriptionAction(ctx, http.MethodPost, workspaceID, id, "/deactivate", opts...)
}

// SendCostReportSubscriptionNow asks for one delivery outside the schedule, sent within five
// minutes as a run of its own, and returns the subscription with SendRequestedAt. A send already
// waiting, or a subscription with no channel, answers 409, which IsConflict reports. Sends and
// resends share 10 an hour per organization; the next answers 429.
func (c *Client) SendCostReportSubscriptionNow(ctx context.Context, workspaceID, id string) (*CostReportSubscription, error) {
	req, err := c.newWorkspaceRequest(ctx, http.MethodPost, subscriptionPath(id)+"/send", workspaceID, nil)
	if err != nil {
		return nil, err
	}

	var subscription CostReportSubscription
	if err := c.do(req, &subscription); err != nil {
		return nil, err
	}
	return &subscription, nil
}

// PreviewCostReportSubscriptionRequest is an unsaved report notification and the channel kind it
// is previewed for. AppKey is email (when empty), slack or teams; Language is en (when empty) or de
// for an email, while Slack and Teams post in English. Name defaults to the report's title and
// TimeZone to the workspace's zone; Blocks nil or empty previews the fixed body.
type PreviewCostReportSubscriptionRequest struct {
	CostReportID string                        `json:"costReportId"`
	ScheduleType string                        `json:"scheduleType"`
	AppKey       string                        `json:"appKey,omitempty"`
	Name         string                        `json:"name,omitempty"`
	TimeZone     string                        `json:"timeZone,omitempty"`
	Language     string                        `json:"language,omitempty"`
	Blocks       []CostReportSubscriptionBlock `json:"blocks,omitempty"`
}

// CostReportSubscriptionPreview is what a notification would send to one kind of channel now: its
// rows in order, cut for Slack, with Figures the summary row states. LinkOnly says the report did
// not read, so the delivery would carry its link alone and Rows is empty.
type CostReportSubscriptionPreview struct {
	AppKey   string                                `json:"appKey"`
	Language string                                `json:"language"`
	Subject  string                                `json:"subject"`
	Figures  *CostReportSubscriptionPreviewFigures `json:"figures"`
	Rows     []CostReportSubscriptionPreviewRow    `json:"rows"`
	LinkOnly bool                                  `json:"linkOnly"`
}

// CostReportSubscriptionPreviewFigures are a delivery's headline figures as its channel states
// them; each is nil where there is none.
type CostReportSubscriptionPreviewFigures struct {
	Period      *string `json:"period"`
	Total       *string `json:"total"`
	Change      *string `json:"change"`
	DataThrough *string `json:"dataThrough"`
}

// CostReportSubscriptionPreviewRow is one section of a delivery: Kind is summary, topGroups,
// changes, alerts, text or divider, and Text its lines, a newline between them.
type CostReportSubscriptionPreviewRow struct {
	Kind  string  `json:"kind"`
	Title *string `json:"title"`
	Text  string  `json:"text"`
}

// PreviewCostReportSubscription reads what an unsaved report notification would send now, with
// today's figures. Nothing is saved or sent. An empty workspaceID uses the client's default
// workspace.
func (c *Client) PreviewCostReportSubscription(
	ctx context.Context, workspaceID string, request PreviewCostReportSubscriptionRequest,
) (*CostReportSubscriptionPreview, error) {
	req, err := c.newWorkspaceRequest(ctx, http.MethodPost, "/v1/cost-report-subscriptions/preview", workspaceID, &request)
	if err != nil {
		return nil, err
	}

	var preview CostReportSubscriptionPreview
	if err := c.do(req, &preview); err != nil {
		return nil, err
	}
	return &preview, nil
}

// CostReportSubscriptionRun is one send of a subscription: the occurrence it sent, or a send now
// when Requested, with each channel's delivery. ID is its instant to the second, "now-" before a
// send now's.
type CostReportSubscriptionRun struct {
	ID           string                              `json:"id"`
	At           time.Time                           `json:"at"`
	Requested    bool                                `json:"requested"`
	Destinations []CostReportSubscriptionDestination `json:"destinations"`
}

// CostReportSubscriptionDestination is one channel's delivery of a run. AppID and AppName are nil
// for a channel deleted since; Status is pending, sending, succeeded, failed or skipped.
type CostReportSubscriptionDestination struct {
	AppID         *string    `json:"appId,omitempty"`
	AppName       *string    `json:"appName,omitempty"`
	Status        string     `json:"status"`
	Attempts      int        `json:"attempts"`
	MaxAttempts   int        `json:"maxAttempts"`
	CreatedAt     time.Time  `json:"createdAt"`
	DeliveredAt   *time.Time `json:"deliveredAt,omitempty"`
	NextAttemptAt *time.Time `json:"nextAttemptAt,omitempty"`
}

// ListCostReportSubscriptionRuns returns a page of a subscription's runs of the last 30 days,
// newest first, at most 100 in all.
func (c *Client) ListCostReportSubscriptionRuns(
	ctx context.Context, workspaceID, id string, opts *PageOptions,
) (*ListResponse[CostReportSubscriptionRun], error) {
	req, err := c.newWorkspaceRequest(ctx, http.MethodGet, subscriptionPath(id)+"/runs", workspaceID, nil)
	if err != nil {
		return nil, err
	}
	opts.apply(req)

	var resp ListResponse[CostReportSubscriptionRun]
	if err := c.do(req, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

// CostReportSubscriptionRunResent is what a resend put back: failed deliveries sent again, and
// channels the run had not reached sent its own payload.
type CostReportSubscriptionRunResent struct {
	Resent int `json:"resent"`
	Added  int `json:"added"`
}

// ResendCostReportSubscriptionRun sends a run again: with no appIDs every failed delivery, under
// the key its receiver deduplicates by; with appIDs only those channels, each one's failed delivery
// and the run's own figures to one it never reached. Nothing to resend answers 409, which
// IsConflict reports; it shares send now's hourly budget.
func (c *Client) ResendCostReportSubscriptionRun(
	ctx context.Context, workspaceID, id, runID string, appIDs []string,
) (*CostReportSubscriptionRunResent, error) {
	body := struct {
		AppIDs []string `json:"appIds,omitempty"`
	}{AppIDs: appIDs}
	req, err := c.newWorkspaceRequest(
		ctx, http.MethodPost, subscriptionPath(id)+"/runs/"+url.PathEscape(runID)+"/resend", workspaceID, &body)
	if err != nil {
		return nil, err
	}

	var resent CostReportSubscriptionRunResent
	if err := c.do(req, &resent); err != nil {
		return nil, err
	}
	return &resent, nil
}

// DuplicateCostReportSubscription copies a subscription with its report, schedule, channels and
// blocks, paused and never sent, and returns the copy. A retry of the same call creates nothing
// more: it carries an Idempotency-Key.
func (c *Client) DuplicateCostReportSubscription(ctx context.Context, workspaceID, id string) (*CostReportSubscription, error) {
	req, err := c.newWorkspaceRequest(ctx, http.MethodPost, subscriptionPath(id)+"/duplicate", workspaceID, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set(idempotencyKeyHeader, newIdempotencyKey())

	var subscription CostReportSubscription
	if err := c.do(req, &subscription); err != nil {
		return nil, err
	}
	return &subscription, nil
}

// The one change BulkUpdateCostReportSubscriptions makes to every subscription it names.
const (
	CostReportSubscriptionBulkPause  = "pause"
	CostReportSubscriptionBulkResume = "resume"
	CostReportSubscriptionBulkDelete = "delete"
)

// CostReportSubscriptionsBulkUpdated counts the subscriptions a bulk edit changed; one already as
// asked is not counted.
type CostReportSubscriptionsBulkUpdated struct {
	Updated int `json:"updated"`
}

// BulkUpdateCostReportSubscriptions makes one action to 1 to 100 subscriptions of a workspace, all
// or none. An empty workspaceID uses the client's default workspace.
func (c *Client) BulkUpdateCostReportSubscriptions(
	ctx context.Context, workspaceID string, ids []string, action string,
) (*CostReportSubscriptionsBulkUpdated, error) {
	workspace, err := c.requireWorkspace(workspaceID)
	if err != nil {
		return nil, err
	}
	body := struct {
		WorkspaceID     string   `json:"workspaceId"`
		SubscriptionIDs []string `json:"subscriptionIds"`
		Action          string   `json:"action"`
	}{workspace, ids, action}
	req, err := c.newRequest(ctx, http.MethodPost, "/v1/cost-report-subscriptions/bulk", &body)
	if err != nil {
		return nil, err
	}

	var updated CostReportSubscriptionsBulkUpdated
	if err := c.do(req, &updated); err != nil {
		return nil, err
	}
	return &updated, nil
}

func (c *Client) subscriptionAction(ctx context.Context, method, workspaceID, id, suffix string, opts ...RequestOption) error {
	req, err := c.newWorkspaceRequest(ctx, method, subscriptionPath(id)+suffix, workspaceID, nil)
	if err != nil {
		return err
	}
	applyOptions(req, opts)
	return c.do(req, nil)
}

func subscriptionPath(id string) string { return "/v1/cost-report-subscriptions/" + url.PathEscape(id) }

// GetCostReportSubscriptionRun reads what one run of the last 30 days sent, as the rows the channel
// kind appKey shows (when empty, email if the run reached an email channel, else
// its first channel's kind), with the figures the run carried,
// never today's. Language is en or de for an email (en when empty). LinkOnly says the run sent the
// report's link alone. A run no longer kept is the API's not-found error. An empty workspaceID uses
// the client's default workspace.
func (c *Client) GetCostReportSubscriptionRun(
	ctx context.Context, workspaceID, id, runID, appKey, language string,
) (*CostReportSubscriptionPreview, error) {
	req, err := c.newWorkspaceRequest(ctx, http.MethodGet, subscriptionPath(id)+"/runs/"+url.PathEscape(runID), workspaceID, nil)
	if err != nil {
		return nil, err
	}
	q := req.URL.Query()
	setIf(q, "appKey", appKey)
	setIf(q, "language", language)
	req.URL.RawQuery = q.Encode()

	var run CostReportSubscriptionPreview
	if err := c.do(req, &run); err != nil {
		return nil, err
	}
	return &run, nil
}

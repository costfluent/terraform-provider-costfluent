package costfluent

import (
	"context"
	"net/http"
	"net/url"
	"time"
)

// Cost alert threshold types
const (
	CostAlertThresholdAbsolute           = "absolute"
	CostAlertThresholdPercentageIncrease = "percentageIncrease"
	// CostAlertThresholdBudgetPercentage measures the month-to-date spend, from the 1st of the
	// month through the last settled day, in the alert's currency: the alert fires once it
	// reaches ThresholdValue as an amount. It references no budget; the name is the API's wire
	// value, kept so the configurations that send it keep working.
	CostAlertThresholdBudgetPercentage = "budgetPercentage"
	CostAlertThresholdTagCoverageBelow = "tagCoverageBelow"
	// CostAlertThresholdUnitCostAbove is the cost per unit of a business metric over the seven
	// settled days through the last settled day, above the threshold. The API reads it on every alert
	// and refuses to create or switch to it until the release that writes it.
	CostAlertThresholdUnitCostAbove = "unitCostAbove"
	// CostAlertThresholdCondition is a structured condition: a window, what it is held against, the
	// direction, an amount or a percent, and the measure, in CostAlert.Condition. The API reads it on
	// every alert and refuses to create or switch to it until the release that writes it.
	CostAlertThresholdCondition = "condition"
	// CostAlertThresholdAnomaly scores each value of the alert's GroupBy on the last settled day
	// against its own daily pattern, as anomaly detection scores a service, and fires for each value
	// that stands out; ThresholdValue is the minimum increase over the value's usual daily cost, 0
	// for every one. The API reads it on every alert and refuses to create or switch to it until the
	// release that writes it.
	CostAlertThresholdAnomaly = "anomaly"
)

// Cost alert comparison periods, for a percentageIncrease threshold
const (
	CostAlertComparePreviousDay      = "previousDay"
	CostAlertComparePreviousWeek     = "previousWeek"
	CostAlertComparePreviousMonth    = "previousMonth"
	CostAlertCompareSameDayLastMonth = "sameDayLastMonth"
)

// What a condition's current window is held against (CostAlertCondition.Compare): nothing for a
// level, the window shifted back ShiftDays (rolling only), the previous period (to date only), or a
// second filter over the same window
const (
	CostAlertConditionCompareNone           = "none"
	CostAlertConditionCompareShiftDays      = "shiftDays"
	CostAlertConditionComparePreviousPeriod = "previousPeriod"
	CostAlertConditionCompareFilter         = "filter"
)

// The way a condition fires (CostAlertCondition.Direction); a level takes rise or drop
const (
	CostAlertDirectionRise   = "rise"
	CostAlertDirectionDrop   = "drop"
	CostAlertDirectionEither = "either"
)

// Whether a condition's change is held as an amount or a percent (CostAlertCondition.By); a level is
// held as an amount
const (
	CostAlertChangeByAmount  = "amount"
	CostAlertChangeByPercent = "percent"
)

// What a condition measures (CostAlertCondition.Measure); a unit cost or margin divides by the
// alert's business metric, and commitment coverage is a level
const (
	CostAlertMeasureCost               = "cost"
	CostAlertMeasureUnitCost           = "unitCost"
	CostAlertMeasureGrossMargin        = "grossMargin"
	CostAlertMeasureCommitmentCoverage = "commitmentCoverage"
)

// Cost alert severities, which messages and webhooks carry; an alert that names none reads warning
const (
	CostAlertSeverityInfo     = "info"
	CostAlertSeverityWarning  = "warning"
	CostAlertSeverityCritical = "critical"
)

// CostAlert watches a workspace's cost, narrowed by providers and a filter, against a threshold
// and notifies the linked apps when it is crossed. MinimumAmount, set only on a percentageIncrease
// alert, is the increase in currency the cost must also reach before the alert fires.
type CostAlert struct {
	ID                         string     `json:"id"`
	Name                       string     `json:"name"`
	ProviderIDs                []string   `json:"providerIds,omitempty"`
	Filter                     *string    `json:"filter,omitempty"`
	ThresholdType              string     `json:"thresholdType"`
	ThresholdValue             Decimal    `json:"thresholdValue"`
	ComparisonPeriod           *string    `json:"comparisonPeriod,omitempty"`
	MinimumAmount              Decimal    `json:"minimumAmount,omitempty"`
	AppIDs                     []string   `json:"appIds"`
	EvaluationFrequencyMinutes int        `json:"evaluationFrequencyMinutes"`
	LastEvaluatedAt            *time.Time `json:"lastEvaluatedAt,omitempty"`
	Status                     string     `json:"status"`
	CreatedAt                  time.Time  `json:"createdAt"`
	UpdatedAt                  *time.Time `json:"updatedAt,omitempty"`
	// UnitCostMetricID, UnitCostLabelFilter and UnitCostScale are a unitCostAbove alert's business
	// metric, the label conditions choosing its values, and how many units its figure is for; nil,
	// empty and 1 on every other type.
	UnitCostMetricID    *string                  `json:"unitCostMetricId,omitempty"`
	UnitCostLabelFilter []UnitCostLabelCondition `json:"unitCostLabelFilter,omitempty"`
	UnitCostScale       int                      `json:"unitCostScale,omitempty"`
	// SavedFilterID is the saved filter the alert measures through on top of Filter; nil for none.
	SavedFilterID *string `json:"savedFilterId,omitempty"`
	// Condition is a condition alert's condition; nil on every other type.
	Condition *CostAlertCondition `json:"condition,omitempty"`
	// GroupBy is the grouping a condition is evaluated per group of, each group firing alone; nil
	// for one figure.
	GroupBy *Grouping `json:"groupBy,omitempty"`
	// Severity is info, warning or critical once set; nil reads warning.
	Severity *string `json:"severity,omitempty"`
	// ArchivedAt is when the alert was archived: kept, never evaluated, and out of the default
	// list; nil while it is not.
	ArchivedAt *time.Time `json:"archivedAt,omitempty"`
	// Restricted is true when only the principals its access list names reach it
	// (GetCostAlertAccess).
	Restricted bool `json:"restricted"`
	// Amount is the cost the alert measures, one of the Amount constants; nil reads AmountEffective.
	Amount *string `json:"amount,omitempty"`
	// Blocks are the breakdowns the alert's message adds after its figures, in order: top groups
	// and changes, each over the cost the alert measures. Nil for none.
	Blocks []CostReportSubscriptionBlock `json:"blocks,omitempty"`
	// ETag is the stored version this response carried, to send back with IfMatch. Empty from a
	// list, which carries no versions.
	ETag string `json:"-"`
}

func (a *CostAlert) setETag(etag string) { a.ETag = etag }

// CostAlertCondition is what a condition alert measures and when it fires: a window of
// RollingDays or a period ToDate (week, month or quarter), the counted Weekdays (empty counts
// every day), what it is held against (Compare: none, shiftDays, previousPeriod or filter, with
// ShiftDays or CompareFilter), the Direction (rise, drop or either), whether the threshold is an
// amount or a percent (By), and the Measure (cost, unitCost, grossMargin or commitmentCoverage).
type CostAlertCondition struct {
	RollingDays   *int     `json:"rollingDays,omitempty"`
	ToDate        *string  `json:"toDate,omitempty"`
	Weekdays      []string `json:"weekdays,omitempty"`
	Compare       string   `json:"compare"`
	ShiftDays     *int     `json:"shiftDays,omitempty"`
	CompareFilter *string  `json:"compareFilter,omitempty"`
	Direction     string   `json:"direction"`
	By            string   `json:"by"`
	Measure       string   `json:"measure"`
}

// CostAlertsListResponse is the response for listing cost alerts
type CostAlertsListResponse = ListResponse[CostAlert]

// ListCostAlerts returns paginated cost alerts, leaving out archived ones
func (c *Client) ListCostAlerts(ctx context.Context, workspaceID string, opts *PageOptions) (*CostAlertsListResponse, error) {
	return c.listCostAlerts(ctx, workspaceID, false, opts)
}

// ListArchivedCostAlerts returns one page of the archived cost alerts alone, which ListCostAlerts
// leaves out: kept and restorable, never evaluated
func (c *Client) ListArchivedCostAlerts(ctx context.Context, workspaceID string, opts *PageOptions) (*CostAlertsListResponse, error) {
	return c.listCostAlerts(ctx, workspaceID, true, opts)
}

// ListAllArchivedCostAlerts fetches every archived cost alert across all pages
func (c *Client) ListAllArchivedCostAlerts(ctx context.Context, workspaceID string, pageSize int) ([]CostAlert, error) {
	return listAll(pageSize, func(p *PageOptions) (*ListResponse[CostAlert], error) {
		return c.ListArchivedCostAlerts(ctx, workspaceID, p)
	})
}

func (c *Client) listCostAlerts(ctx context.Context, workspaceID string, archived bool, opts *PageOptions) (*CostAlertsListResponse, error) {
	req, err := c.newWorkspaceRequest(ctx, http.MethodGet, "/v1/cost-alerts", workspaceID, nil)
	if err != nil {
		return nil, err
	}
	if archived {
		q := req.URL.Query()
		q.Set("archived", "true")
		req.URL.RawQuery = q.Encode()
	}
	opts.apply(req)

	var resp CostAlertsListResponse
	if err := c.do(req, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

// ListAllCostAlerts fetches all cost alerts across all pages
func (c *Client) ListAllCostAlerts(ctx context.Context, workspaceID string, pageSize int) ([]CostAlert, error) {
	return listAll(pageSize, func(p *PageOptions) (*ListResponse[CostAlert], error) {
		return c.ListCostAlerts(ctx, workspaceID, p)
	})
}

// GetCostAlert returns a single cost alert by ID
func (c *Client) GetCostAlert(ctx context.Context, workspaceID, id string) (*CostAlert, error) {
	req, err := c.newWorkspaceRequest(ctx, http.MethodGet, "/v1/cost-alerts/"+url.PathEscape(id), workspaceID, nil)
	if err != nil {
		return nil, err
	}

	var alert CostAlert
	if err := c.do(req, &alert); err != nil {
		return nil, err
	}
	return &alert, nil
}

// CreateCostAlertInput for creating a new cost alert. WorkspaceID falls back to the client's
// default workspace.
type CreateCostAlertInput struct {
	WorkspaceID                string   `json:"workspaceId"`
	Name                       string   `json:"name"`
	ThresholdType              string   `json:"thresholdType"`
	ThresholdValue             Decimal  `json:"thresholdValue"`
	ComparisonPeriod           *string  `json:"comparisonPeriod,omitempty"`
	MinimumAmount              *Decimal `json:"minimumAmount,omitempty"`
	ProviderIDs                []string `json:"providerIds,omitempty"`
	Filter                     *string  `json:"filter,omitempty"`
	AppIDs                     []string `json:"appIds,omitempty"`
	EvaluationFrequencyMinutes *int     `json:"evaluationFrequencyMinutes,omitempty"`
	// Condition is a condition alert's condition, required for one and refused on any other type.
	Condition *CostAlertCondition `json:"condition,omitempty"`
	// GroupBy evaluates a condition on cost, without weekdays or a second filter, per group of one
	// grouping, each group firing alone.
	GroupBy *Grouping `json:"groupBy,omitempty"`
	// Severity is info, warning or critical; nil reads warning.
	Severity *string `json:"severity,omitempty"`
	// UnitCostMetricID, UnitCostLabelFilter and UnitCostScale are the business metric a
	// unitCostAbove alert, or a unitCost or grossMargin condition, divides by, the label conditions
	// choosing its values, and how many units the figure is for; required there, refused on any other.
	UnitCostMetricID    *string                  `json:"unitCostMetricId,omitempty"`
	UnitCostLabelFilter []UnitCostLabelCondition `json:"unitCostLabelFilter,omitempty"`
	UnitCostScale       *int                     `json:"unitCostScale,omitempty"`
	// SavedFilterID measures the alert through one of its workspace's saved filters on top of
	// Filter; the API answers 404 for another workspace's.
	SavedFilterID *string `json:"savedFilterId,omitempty"`
	// Amount is the cost the alert measures, one of the Amount constants; nil measures
	// AmountEffective. The API refuses one on tagCoverageBelow, anomaly and a commitmentCoverage
	// condition, which measure no cost.
	Amount *string `json:"amount,omitempty"`
	// Blocks are the breakdowns the alert's message adds after its figures, one to three:
	// topGroups, grouped by its own one to three groupings, and changes, which only an alert
	// comparing two windows takes; each lists 5 to 20 rows. Nil adds none.
	Blocks []CostReportSubscriptionBlock `json:"blocks,omitempty"`
}

// CreateCostAlert creates a new cost alert and returns it as stored
func (c *Client) CreateCostAlert(ctx context.Context, input *CreateCostAlertInput) (*CostAlert, error) {
	body := *input
	var err error
	if body.WorkspaceID, err = c.requireWorkspace(body.WorkspaceID); err != nil {
		return nil, err
	}
	req, err := c.newCreateRequest(ctx, "/v1/cost-alerts", &body)
	if err != nil {
		return nil, err
	}

	var created createdRef
	if err := c.do(req, &created); err != nil {
		return nil, err
	}
	return readCreated(created.ID, func() (*CostAlert, error) {
		return c.GetCostAlert(ctx, body.WorkspaceID, created.ID)
	})
}

// PreviewCostAlertInput is an alert to replay without saving it: CreateCostAlertInput's threshold
// and scope, read as there, so a replay worth keeping is created with the same values. Days is how
// many settled days to replay, 45 when nil and at most 90. WorkspaceID falls back to the client's
// default workspace. A condition alert names its Condition, and GroupBy to replay it per group
// over the largest groups; only a condition on cost is replayed. A unitCostAbove alert names its
// UnitCostMetricID, and UnitCostLabelFilter and UnitCostScale as CreateCostAlertInput takes them.
// Name and Severity are stated in the message; MessageDay picks the notifying day whose message the
// preview carries (the latest when nil) and AppKey the channel kind it is written for (email when nil).
// SavedFilterID reads the replay through a saved filter of the workspace, as a saved alert is read.
// Amount replays the cost the alert would measure, as CreateCostAlertInput takes it, and Blocks
// adds the breakdowns its message would carry, read for the message's day only.
type PreviewCostAlertInput struct {
	WorkspaceID         string                        `json:"workspaceId"`
	ThresholdType       string                        `json:"thresholdType"`
	ThresholdValue      Decimal                       `json:"thresholdValue"`
	ComparisonPeriod    *string                       `json:"comparisonPeriod,omitempty"`
	MinimumAmount       *Decimal                      `json:"minimumAmount,omitempty"`
	ProviderIDs         []string                      `json:"providerIds,omitempty"`
	Filter              *string                       `json:"filter,omitempty"`
	Days                *int                          `json:"days,omitempty"`
	Condition           *CostAlertCondition           `json:"condition,omitempty"`
	GroupBy             *Grouping                     `json:"groupBy,omitempty"`
	UnitCostMetricID    *string                       `json:"unitCostMetricId,omitempty"`
	UnitCostLabelFilter []UnitCostLabelCondition      `json:"unitCostLabelFilter,omitempty"`
	UnitCostScale       *int                          `json:"unitCostScale,omitempty"`
	Name                *string                       `json:"name,omitempty"`
	Severity            *string                       `json:"severity,omitempty"`
	MessageDay          *string                       `json:"messageDay,omitempty"`
	AppKey              *string                       `json:"appKey,omitempty"`
	SavedFilterID       *string                       `json:"savedFilterId,omitempty"`
	Amount              *string                       `json:"amount,omitempty"`
	Blocks              []CostReportSubscriptionBlock `json:"blocks,omitempty"`
}

// CostAlertPreview is the days an unsaved alert would have fired, replayed from today's cost, in
// Currency, the workspace's. FiringDays counts the days over the threshold; Notifications counts the
// crossings, one notification each. A grouped condition lists its replayed Groups, the largest
// first and at most eight; GroupsLeftOut says whether more exist, which a created alert evaluates.
// AmountUnstated, for an alert on AmountList or AmountContracted, names each provider whose rows over
// the replayed days state no such amount, with their effective cost; empty on any other amount.
type CostAlertPreview struct {
	Currency       string                   `json:"currency"`
	StartDate      string                   `json:"startDate"`
	EndDate        string                   `json:"endDate"`
	FiringDays     int                      `json:"firingDays"`
	Notifications  int                      `json:"notifications"`
	Days           []CostAlertPreviewDay    `json:"days"`
	Groups         []CostAlertPreviewGroup  `json:"groups,omitempty"`
	GroupsLeftOut  bool                     `json:"groupsLeftOut"`
	Message        *CostAlertPreviewMessage `json:"message,omitempty"`
	AmountUnstated []ProviderUnstatedCost   `json:"amountUnstated,omitempty"`
}

// CostAlertPreviewMessage is the message a replayed Day would have sent through the channel kind
// AppKey names, built from that day's figures as a firing's is, in Language (en through the Public
// API). Lines is its body, one fact a line; a webhook's are its body's fields. ReportPath is the
// console path its button opens, nil for the Alerts page. Nothing is stored or sent.
type CostAlertPreviewMessage struct {
	Day        string   `json:"day"`
	AppKey     string   `json:"appKey"`
	Language   string   `json:"language"`
	Subject    string   `json:"subject"`
	Lines      []string `json:"lines"`
	LinkLabel  string   `json:"linkLabel"`
	ReportPath *string  `json:"reportPath,omitempty"`
}

// CostAlertPreviewGroup is one replayed group: its Key as the grouping keys it, and the Label a
// reader knows it by.
type CostAlertPreviewGroup struct {
	Key   string `json:"key"`
	Label string `json:"label"`
}

// CostAlertPreviewDay is one replayed evaluation, measured through Date. A nil Breached is a day
// that could not be measured, never a quiet one; Suppressed is a day over the threshold while the
// alert was already triggered. A grouped day's Actual and Comparison are the group its message
// would lead with, and Groups holds each replayed group's day.
type CostAlertPreviewDay struct {
	Date       string                     `json:"date"`
	Actual     *Decimal                   `json:"actual,omitempty"`
	Comparison *Decimal                   `json:"comparison,omitempty"`
	Breached   *bool                      `json:"breached,omitempty"`
	Notifies   bool                       `json:"notifies"`
	Suppressed bool                       `json:"suppressed"`
	Groups     []CostAlertPreviewGroupDay `json:"groups,omitempty"`
}

// CostAlertPreviewGroupDay is one group's replayed day; Notifies is set when the group crossed,
// which the day's one notification names.
type CostAlertPreviewGroupDay struct {
	Key        string   `json:"key"`
	Actual     *Decimal `json:"actual,omitempty"`
	Comparison *Decimal `json:"comparison,omitempty"`
	Breached   *bool    `json:"breached,omitempty"`
	Notifies   bool     `json:"notifies"`
}

// PreviewCostAlert replays an unsaved alert over the last settled days and stores nothing. It
// needs viewCosts; a tagCoverageBelow alert is refused. A preview is a POST without an
// Idempotency-Key, so the client resends it after a rate limit only, never after a server error.
func (c *Client) PreviewCostAlert(ctx context.Context, input *PreviewCostAlertInput) (*CostAlertPreview, error) {
	body := *input
	var err error
	if body.WorkspaceID, err = c.requireWorkspace(body.WorkspaceID); err != nil {
		return nil, err
	}
	req, err := c.newRequest(ctx, http.MethodPost, "/v1/cost-alerts/preview", &body)
	if err != nil {
		return nil, err
	}

	var preview CostAlertPreview
	if err := c.do(req, &preview); err != nil {
		return nil, err
	}
	return &preview, nil
}

// UpdateCostAlertInput for updating a cost alert; unset fields are left as they are. A
// MinimumAmount of zero removes the floor. ProviderIDs and AppIDs replace their lists: nil leaves
// a list, an empty slice empties it, which watches every provider again or removes every channel.
type UpdateCostAlertInput struct {
	Name                       *string   `json:"name,omitempty"`
	ThresholdType              *string   `json:"thresholdType,omitempty"`
	ThresholdValue             *Decimal  `json:"thresholdValue,omitempty"`
	ComparisonPeriod           *string   `json:"comparisonPeriod,omitempty"`
	ClearComparisonPeriod      bool      `json:"clearComparisonPeriod,omitempty"`
	MinimumAmount              *Decimal  `json:"minimumAmount,omitempty"`
	ClearMinimumAmount         bool      `json:"clearMinimumAmount,omitempty"`
	ProviderIDs                *[]string `json:"providerIds,omitempty"`
	Filter                     *string   `json:"filter,omitempty"`
	ClearFilter                bool      `json:"clearFilter,omitempty"`
	AppIDs                     *[]string `json:"appIds,omitempty"`
	EvaluationFrequencyMinutes *int      `json:"evaluationFrequencyMinutes,omitempty"`
	// Condition replaces a condition alert's condition; refused on any other type.
	Condition *CostAlertCondition `json:"condition,omitempty"`
	// GroupBy sets the grouping a condition is evaluated per group of; ClearGroupBy removes it, so
	// the condition is one figure again.
	GroupBy      *Grouping `json:"groupBy,omitempty"`
	ClearGroupBy bool      `json:"clearGroupBy,omitempty"`
	// Severity is info, warning or critical.
	Severity *string `json:"severity,omitempty"`
	// UnitCostMetricID, UnitCostLabelFilter and UnitCostScale change what a unitCost or grossMargin
	// condition divides by; nil leaves each as it is.
	UnitCostMetricID    *string                  `json:"unitCostMetricId,omitempty"`
	UnitCostLabelFilter []UnitCostLabelCondition `json:"unitCostLabelFilter,omitempty"`
	UnitCostScale       *int                     `json:"unitCostScale,omitempty"`
	// SavedFilterID sets the saved filter the alert measures through on top of Filter;
	// ClearSavedFilter removes it, and the API refuses both together.
	SavedFilterID    *string `json:"savedFilterId,omitempty"`
	ClearSavedFilter bool    `json:"clearSavedFilter,omitempty"`
	// Amount changes the cost the alert measures, one of the Amount constants; nil keeps the stored
	// one, and AmountEffective returns it to the default.
	Amount *string `json:"amount,omitempty"`
	// Blocks replaces the message's breakdowns, as CreateCostAlertInput takes them; nil keeps the
	// stored ones, and an empty slice removes them.
	Blocks *[]CostReportSubscriptionBlock `json:"blocks,omitempty"`
}

// UpdateCostAlert updates an existing cost alert and returns it as stored
func (c *Client) UpdateCostAlert(ctx context.Context, workspaceID, id string, input *UpdateCostAlertInput, opts ...RequestOption) (*CostAlert, error) {
	req, err := c.newWorkspaceRequest(ctx, http.MethodPut, "/v1/cost-alerts/"+url.PathEscape(id), workspaceID, input)
	if err != nil {
		return nil, err
	}
	applyOptions(req, opts)

	var alert CostAlert
	if err := c.do(req, &alert); err != nil {
		return nil, err
	}
	return &alert, nil
}

// DeleteCostAlert removes a cost alert
func (c *Client) DeleteCostAlert(ctx context.Context, workspaceID, id string, opts ...RequestOption) error {
	return c.costAlertAction(ctx, http.MethodDelete, workspaceID, id, "", opts...)
}

// PauseCostAlert stops evaluating a cost alert until it is resumed
func (c *Client) PauseCostAlert(ctx context.Context, workspaceID, id string, opts ...RequestOption) error {
	return c.costAlertAction(ctx, http.MethodPost, workspaceID, id, "/pause", opts...)
}

// ResumeCostAlert resumes evaluating a paused cost alert
func (c *Client) ResumeCostAlert(ctx context.Context, workspaceID, id string, opts ...RequestOption) error {
	return c.costAlertAction(ctx, http.MethodPost, workspaceID, id, "/resume", opts...)
}

// ArchiveCostAlert archives a cost alert and returns it as stored: it keeps its history, leaves the
// default list for ListArchivedCostAlerts, and is never evaluated until it is restored.
func (c *Client) ArchiveCostAlert(ctx context.Context, workspaceID, id string, opts ...RequestOption) (*CostAlert, error) {
	return c.costAlertTransition(ctx, workspaceID, id, "/archive", opts...)
}

// RestoreCostAlert brings an archived cost alert back armed, so its next crossing fires, and
// returns it as stored.
func (c *Client) RestoreCostAlert(ctx context.Context, workspaceID, id string, opts ...RequestOption) (*CostAlert, error) {
	return c.costAlertTransition(ctx, workspaceID, id, "/restore", opts...)
}

func (c *Client) costAlertTransition(ctx context.Context, workspaceID, id, suffix string, opts ...RequestOption) (*CostAlert, error) {
	req, err := c.newWorkspaceRequest(ctx, http.MethodPost, "/v1/cost-alerts/"+url.PathEscape(id)+suffix, workspaceID, nil)
	if err != nil {
		return nil, err
	}
	applyOptions(req, opts)

	var alert CostAlert
	if err := c.do(req, &alert); err != nil {
		return nil, err
	}
	return &alert, nil
}

// DuplicateCostAlert creates a paused copy of a cost alert named "Copy of" it, with its threshold,
// scope, condition, grouping, severity and channels and none of its history, and returns the copy.
// A retry of the same call creates nothing more: it carries an Idempotency-Key.
func (c *Client) DuplicateCostAlert(ctx context.Context, workspaceID, id string) (*CostAlert, error) {
	ws, err := c.requireWorkspace(workspaceID)
	if err != nil {
		return nil, err
	}
	req, err := c.newWorkspaceRequest(ctx, http.MethodPost, "/v1/cost-alerts/"+url.PathEscape(id)+"/duplicate", ws, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set(idempotencyKeyHeader, newIdempotencyKey())

	var created createdRef
	if err := c.do(req, &created); err != nil {
		return nil, err
	}
	return readCreated(created.ID, func() (*CostAlert, error) {
		return c.GetCostAlert(ctx, ws, created.ID)
	})
}

// SendCostAlertTest sends the alert's message to its channels now, marked a test, with its current
// figures, recording no firing. An alert with no channel answers 409, which IsConflict reports.
func (c *Client) SendCostAlertTest(ctx context.Context, workspaceID, id string) error {
	return c.costAlertAction(ctx, http.MethodPost, workspaceID, id, "/test")
}

// The one change BulkUpdateCostAlerts makes to every alert it names.
const (
	CostAlertBulkPause       = "pause"
	CostAlertBulkResume      = "resume"
	CostAlertBulkArchive     = "archive"
	CostAlertBulkRestore     = "restore"
	CostAlertBulkSetSeverity = "setSeverity"
	CostAlertBulkSetChannels = "setChannels"
)

// BulkUpdateCostAlertsInput makes one Action to up to 100 alerts of a workspace: Severity goes with
// setSeverity and AppIDs with setChannels, where an empty slice removes every channel. WorkspaceID
// falls back to the client's default workspace.
type BulkUpdateCostAlertsInput struct {
	WorkspaceID string    `json:"workspaceId"`
	AlertIDs    []string  `json:"alertIds"`
	Action      string    `json:"action"`
	Severity    *string   `json:"severity,omitempty"`
	AppIDs      *[]string `json:"appIds,omitempty"`
}

// CostAlertsBulkUpdated counts the alerts a bulk edit changed; one already as asked is not counted.
type CostAlertsBulkUpdated struct {
	Updated int `json:"updated"`
}

// BulkUpdateCostAlerts changes every named alert or none: one the workspace does not hold answers
// 404 and changes nothing.
func (c *Client) BulkUpdateCostAlerts(ctx context.Context, input *BulkUpdateCostAlertsInput) (*CostAlertsBulkUpdated, error) {
	body := *input
	var err error
	if body.WorkspaceID, err = c.requireWorkspace(body.WorkspaceID); err != nil {
		return nil, err
	}
	req, err := c.newRequest(ctx, http.MethodPost, "/v1/cost-alerts/bulk", &body)
	if err != nil {
		return nil, err
	}

	var updated CostAlertsBulkUpdated
	if err := c.do(req, &updated); err != nil {
		return nil, err
	}
	return &updated, nil
}

// CostAlertEventMarkedExpected is a firing marked expected and the reports its note was left on:
// none when no report charts the alert's filter, such as for a tag coverage alert.
type CostAlertEventMarkedExpected struct {
	Event   CostAlertEvent `json:"event"`
	Reports []NotedReport  `json:"reports"`
}

// NotedReport is a saved report a mark-expected note was left on.
type NotedReport struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

// MarkCostAlertEventExpected acknowledges an open firing of a cost alert and leaves a note saying
// it was expected on the reports that chart the alert's filter. An empty note writes a default
// sentence naming the alert. A firing no longer open is refused with a conflict.
func (c *Client) MarkCostAlertEventExpected(
	ctx context.Context, workspaceID, alertID, eventID, note string, opts ...RequestOption,
) (*CostAlertEventMarkedExpected, error) {
	body := struct {
		Note string `json:"note,omitempty"`
	}{Note: note}
	req, err := c.newWorkspaceRequest(ctx, http.MethodPost,
		"/v1/cost-alerts/"+url.PathEscape(alertID)+"/events/"+url.PathEscape(eventID)+"/mark-expected", workspaceID, &body)
	if err != nil {
		return nil, err
	}
	applyOptions(req, opts)

	var marked CostAlertEventMarkedExpected
	if err := c.do(req, &marked); err != nil {
		return nil, err
	}
	return &marked, nil
}

func (c *Client) costAlertAction(ctx context.Context, method, workspaceID, id, suffix string, opts ...RequestOption) error {
	req, err := c.newWorkspaceRequest(ctx, method, "/v1/cost-alerts/"+url.PathEscape(id)+suffix, workspaceID, nil)
	if err != nil {
		return err
	}
	applyOptions(req, opts)
	return c.do(req, nil)
}

// The statuses a cost alert event is in. More values may be added.
const (
	CostAlertEventOpen         = "open"
	CostAlertEventAcknowledged = "acknowledged"
	CostAlertEventResolved     = "resolved"
)

// CostAlertEvent is one time a cost alert fired: the threshold it was held to and the value that
// crossed it, with the value compared against for a percentageIncrease alert. Status is one of the
// CostAlertEvent constants.
type CostAlertEvent struct {
	ID                   string     `json:"id"`
	Status               string     `json:"status"`
	TriggeredAt          time.Time  `json:"triggeredAt"`
	ThresholdValue       Decimal    `json:"thresholdValue"`
	ActualValue          Decimal    `json:"actualValue"`
	ComparisonValue      *Decimal   `json:"comparisonValue,omitempty"`
	AffectedProviderIDs  []string   `json:"affectedProviderIds,omitempty"`
	AcknowledgedByUserID *string    `json:"acknowledgedByUserId,omitempty"`
	AcknowledgedAt       *time.Time `json:"acknowledgedAt,omitempty"`
	ResolvedAt           *time.Time `json:"resolvedAt,omitempty"`
	// GroupValue is the group of a grouped condition that crossed; nil for an alert measured as one
	// figure.
	GroupValue *string `json:"groupValue,omitempty"`
}

// ListCostAlertEvents returns one page of the times a cost alert fired
func (c *Client) ListCostAlertEvents(ctx context.Context, workspaceID, alertID string, opts *PageOptions) (*ListResponse[CostAlertEvent], error) {
	path := "/v1/cost-alerts/" + url.PathEscape(alertID) + "/events"
	req, err := c.newWorkspaceRequest(ctx, http.MethodGet, path, workspaceID, nil)
	if err != nil {
		return nil, err
	}
	opts.apply(req)

	var resp ListResponse[CostAlertEvent]
	if err := c.do(req, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

package costfluent

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// Budget represents a budget: a start date, a cadence of IntervalCount days, weeks, months or
// years, and an amount for each period. Measure says what the amounts count: money in Currency for
// a cost budget, a quantity in UsageUnit for a usage budget.
type Budget struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Amount is the amount every stored period carries, unset when they differ and then left out
	// when written rather than as an empty amount; Periods then holds each period's amount.
	Amount Decimal `json:"amount,omitempty"`
	// Currency is the budget's currency, which a usage budget keeps although nothing it counts is
	// in it.
	Currency string `json:"currency"`
	// Measure is MeasureCost or MeasureUsage, fixed once created. More values may be added.
	Measure string `json:"measure"`
	// UsageUnit is the one usage unit a usage budget counts, such as Tokens, compared exactly with
	// the unit its report's rows carry; nil for a cost budget.
	UsageUnit     *string `json:"usageUnit,omitempty"`
	StartDate     string  `json:"startDate"`
	IntervalCount int     `json:"intervalCount"`
	// IntervalUnit is day, week, month or year; a quarter is three months.
	IntervalUnit string `json:"intervalUnit"`
	// Periods are the stored periods in order from the first. A day after the last one falls in
	// a period carrying the last amount.
	Periods []BudgetPeriod `json:"periods,omitempty"`
	Status  string         `json:"status"`
	// State is onTrack, atRisk, over, notStarted before the start date, or unknown when the
	// spend cannot be measured. More values may be added.
	State string `json:"state"`
	// CurrentPeriod is the period holding the workspace's today, nil before the start date.
	CurrentPeriod *BudgetPeriod `json:"currentPeriod,omitempty"`
	// SegmentID is the allocation segment the budget measures, if any.
	SegmentID *string `json:"segmentId,omitempty"`
	// CostReportID is the saved cost report the budget measures, if any. Exclusive with SegmentID.
	CostReportID *string `json:"costReportId,omitempty"`
	// CostAmount is the cost a workspace or segment cost budget counts, one of the Amount constants,
	// AmountEffective when none was chosen; nil on a budget over a saved cost report, which counts its
	// report's amount, and on a usage budget.
	CostAmount *string `json:"costAmount,omitempty"`
	// AmountUnstated, on a budget counting AmountList or AmountContracted, names each provider whose
	// rows this period state no such amount, with their effective cost, which CurrentSpend leaves out.
	// GetBudget fills it; a list, a create and an update leave it empty.
	AmountUnstated []ProviderUnstatedCost `json:"amountUnstated,omitempty"`
	// CurrentSpend, BudgetedToDate, ProjectedSpend and PercentUsed are unset when the API sends
	// them as null: the spend is not computed, or, for all but CurrentSpend, there is no current
	// period. They are left out when written rather than written as an empty amount or 0, which
	// would read as a measured spend.
	CurrentSpend Decimal `json:"currentSpend,omitempty"`
	// BudgetedToDate is the current period's amount prorated over its days so far.
	BudgetedToDate Decimal `json:"budgetedToDate,omitempty"`
	// ProjectedSpend is the current period's spend by its end at the pace kept so far.
	ProjectedSpend Decimal `json:"projectedSpend,omitempty"`
	// PercentUsed is the spend as a percentage of the current period's whole amount.
	PercentUsed *float64 `json:"percentUsed"`
	// SpendAvailability is computed when CurrentSpend is the answer in the budget's currency, zero
	// included (Unconverted names what it leaves out); unavailable when the budget's scope cannot
	// be measured (its report was deleted, or its segment is gone); outsidePlan when the current
	// period lies wholly before the oldest day the plan keeps cost history for; or noUsage when no
	// row of a usage budget's report carries its unit this period. CurrentSpend means nothing
	// unless it is computed. More values may be added.
	SpendAvailability string `json:"spendAvailability"`
	// Unconverted is the spend in other billing currencies the budget does not count: no rate for
	// its month, or the workspace's conversion is off. CurrentSpend, PercentUsed, ProjectedSpend
	// and State exclude it, so a budget can read onTrack while this spend puts its scope over.
	// Empty unless SpendAvailability is computed.
	Unconverted []CurrencyAmount `json:"unconverted,omitempty"`
	// HistoryFloor is the plan's history floor (YYYY-MM-DD) when the current period started
	// before it: CurrentSpend counts from it, so it is partial, or, with outsidePlan, the whole
	// period lies before it. Nil when the whole period is measured.
	HistoryFloor *string       `json:"historyFloor,omitempty"`
	Alerts       []BudgetAlert `json:"alerts,omitempty"`
	CreatedAt    time.Time     `json:"createdAt"`
	UpdatedAt    *time.Time    `json:"updatedAt,omitempty"`
	// Split is the dimension a cost budget's lines split its cost by; nil for a budget without lines.
	Split *BudgetSplit `json:"split,omitempty"`
	// CarryOn says whether a day after the last stored period falls in a period carrying the last
	// amount on (true), or the budget ends with its last stored period (false).
	CarryOn bool `json:"carryOn"`
	// Lines are the budget's lines by value, each one value of Split. "Everything else" is each
	// period's amount minus its lines; GetBudgetGrid reads each line's spend.
	Lines []BudgetLine `json:"lines,omitempty"`
	// Versions are the named versions of the amounts, oldest first.
	Versions []BudgetVersion `json:"versions,omitempty"`
	// ETag is the stored version this response carried, to send back with IfMatch. Empty from a
	// list, which carries no versions.
	ETag string `json:"-"`
}

func (b *Budget) setETag(etag string) { b.ETag = etag }

// BudgetPeriod is one period of a budget: its first and last day (YYYY-MM-DD), both counted, and
// its amount. As input, the periods are the cadence's own in order from the start date.
type BudgetPeriod struct {
	StartDate string  `json:"startDate"`
	EndDate   string  `json:"endDate"`
	Amount    Decimal `json:"amount"`
}

// BudgetSplit is the cost dimension a budget's lines split its cost by, named as the cost data
// methods name it (serviceName, subAccount, tag, virtualTag); Key is the tag key for tag and the
// virtual tag's ID for virtualTag, nil for every other dimension.
type BudgetSplit struct {
	Dimension string  `json:"dimension"`
	Key       *string `json:"key,omitempty"`
}

// BudgetLine is one line of a budget: one value of its split, with an owning team, the channels its
// spend thresholds notify, and an amount for each stored period.
type BudgetLine struct {
	Value   string             `json:"value"`
	TeamID  *string            `json:"teamId,omitempty"`
	AppIDs  []string           `json:"appIds,omitempty"`
	Amounts []BudgetLineAmount `json:"amounts,omitempty"`
}

// BudgetLineAmount is a line's amount for the stored period starting on PeriodStart (YYYY-MM-DD).
type BudgetLineAmount struct {
	PeriodStart string  `json:"periodStart"`
	Amount      Decimal `json:"amount"`
}

// BudgetLineInput sets a line: one value of the budget's split, at most 50 a budget, with Amount for
// every stored period or Amounts, one for each stored period by the day it starts, exactly one of
// the two. No period's lines may add up to more than its amount. TeamID is the owning team and
// AppIDs the channels the line's spend thresholds notify, both of the organization.
type BudgetLineInput struct {
	Value   string             `json:"value"`
	TeamID  *string            `json:"teamId,omitempty"`
	AppIDs  []string           `json:"appIds,omitempty"`
	Amount  *Decimal           `json:"amount,omitempty"`
	Amounts []BudgetLineAmount `json:"amounts,omitempty"`
}

// BudgetVersion is a named copy of a budget's amounts, its periods' and its lines'. Active says the
// live amounts are this version's, so every amount edit rewrites it.
type BudgetVersion struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Active    bool      `json:"active"`
	CreatedAt time.Time `json:"createdAt"`
}

// The bases a budget alert threshold is held against: BudgetAlertBasisActual the spend so far in
// the period, BudgetAlertBasisForecast the forecast for the period's end, which only a cost budget
// has. More values may be added to what a read returns.
const (
	BudgetAlertBasisActual   = "actual"
	BudgetAlertBasisForecast = "forecast"
)

// BudgetAlert is one threshold on a budget and whether it has fired this period. The API returns a
// budget's spend thresholds lowest first, then its forecast thresholds lowest first.
type BudgetAlert struct {
	ThresholdPercent int `json:"thresholdPercent"`
	// Basis is BudgetAlertBasisActual or BudgetAlertBasisForecast.
	Basis string `json:"basis"`
	// AppIDs are the notification channels this threshold delivers to.
	AppIDs      []string   `json:"appIds,omitempty"`
	IsTriggered bool       `json:"isTriggered"`
	TriggeredAt *time.Time `json:"triggeredAt,omitempty"`
}

// BudgetAlertInput sets a threshold, a whole percent from 1 to 200 of the current period's amount,
// each percent once per basis. Basis is BudgetAlertBasisActual when unset; a forecast threshold
// notifies once a period when the forecast for the period's end reaches it, and a usage budget
// refuses one. AppIDs names the channels this threshold alone delivers to: nil leaves the API's
// rule (on create the budget's AppIDs, on update the threshold's own, or for a new threshold the
// list every held one shares, none when they differ), and an empty slice removes them; the API
// refuses it beside the budget's AppIDs. When several are crossed at once each channel hears once,
// about the highest crossed threshold that names it, the spend threshold at an equal percent.
type BudgetAlertInput struct {
	ThresholdPercent int       `json:"thresholdPercent"`
	Basis            string    `json:"basis,omitempty"`
	AppIDs           *[]string `json:"appIds,omitempty"`
}

// BudgetsListResponse is the response for listing budgets
type BudgetsListResponse = ListResponse[Budget]

// ListBudgets returns paginated budgets, of one workspace when workspaceID or the client's
// default workspace is set, and of the whole organization otherwise
func (c *Client) ListBudgets(ctx context.Context, workspaceID string, opts *PageOptions) (*BudgetsListResponse, error) {
	req, err := c.newRequest(ctx, http.MethodGet, "/v1/budgets", nil)
	if err != nil {
		return nil, err
	}
	if id := c.workspace(workspaceID); id != "" {
		q := req.URL.Query()
		q.Set("workspaceId", id)
		req.URL.RawQuery = q.Encode()
	}
	opts.apply(req)

	var resp BudgetsListResponse
	if err := c.do(req, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

// ListAllBudgets fetches all budgets across all pages
func (c *Client) ListAllBudgets(ctx context.Context, workspaceID string, pageSize int) ([]Budget, error) {
	return listAll(pageSize, func(p *PageOptions) (*ListResponse[Budget], error) {
		return c.ListBudgets(ctx, workspaceID, p)
	})
}

// GetBudget returns a single budget by ID, with the ETag an update can send back
func (c *Client) GetBudget(ctx context.Context, id string) (*Budget, error) {
	req, err := c.newRequest(ctx, http.MethodGet, "/v1/budgets/"+url.PathEscape(id), nil)
	if err != nil {
		return nil, err
	}
	return c.doBudget(req)
}

// doBudget sends a request answered with one budget.
func (c *Client) doBudget(req *http.Request) (*Budget, error) {
	var budget Budget
	if err := c.do(req, &budget); err != nil {
		return nil, err
	}
	return &budget, nil
}

// CreateBudgetInput for creating a new budget. WorkspaceID falls back to the client's default
// workspace; StartDate (YYYY-MM-DD) is today when unset; IntervalCount and IntervalUnit are one
// month when unset. Amount gives every period the same amount and Periods one amount each, exactly
// one of the two. SegmentID scopes the budget to one allocation segment's cost and CostReportID to
// what one saved cost report counts, at most one of the two; AppIDs are the notification channels
// every threshold delivers to. Measure is MeasureCost when unset; a MeasureUsage budget counts
// UsageUnit on CostReportID's rows, needs both and takes no SegmentID, and a cost budget takes no
// UsageUnit. A report holds at most one budget of each measure.
type CreateBudgetInput struct {
	WorkspaceID   string             `json:"workspaceId"`
	Name          string             `json:"name"`
	Currency      string             `json:"currency"`
	Measure       string             `json:"measure,omitempty"`
	UsageUnit     *string            `json:"usageUnit,omitempty"`
	StartDate     *string            `json:"startDate,omitempty"`
	IntervalCount int                `json:"intervalCount,omitempty"`
	IntervalUnit  string             `json:"intervalUnit,omitempty"`
	Amount        *Decimal           `json:"amount,omitempty"`
	Periods       []BudgetPeriod     `json:"periods,omitempty"`
	Alerts        []BudgetAlertInput `json:"alerts,omitempty"`
	SegmentID     *string            `json:"segmentId,omitempty"`
	CostReportID  *string            `json:"costReportId,omitempty"`
	AppIDs        []string           `json:"appIds,omitempty"`
	// Split and Lines split a cost budget into lines; Lines need Split.
	Split *BudgetSplit      `json:"split,omitempty"`
	Lines []BudgetLineInput `json:"lines,omitempty"`
	// CarryOn false ends the budget with its last stored period; nil carries the last amount on.
	CarryOn *bool `json:"carryOn,omitempty"`
	// CostAmount is the cost a workspace or segment cost budget counts, one of the Amount constants,
	// AmountEffective when nil. The API refuses it on a budget over CostReportID and on a usage budget.
	CostAmount *string `json:"costAmount,omitempty"`
}

// CreateBudget creates a new budget
func (c *Client) CreateBudget(ctx context.Context, input *CreateBudgetInput) (*Budget, error) {
	body := *input
	var err error
	if body.WorkspaceID, err = c.requireWorkspace(body.WorkspaceID); err != nil {
		return nil, err
	}
	req, err := c.newCreateRequest(ctx, "/v1/budgets", &body)
	if err != nil {
		return nil, err
	}
	return c.doBudget(req)
}

// UpdateBudgetInput for updating a budget. The start date, cadence, currency and measure are fixed
// at creation. Amount gives every period that amount and Periods replaces them, at most one of the
// two, nil leaving the amounts. AppIDs replaces every threshold's notification channels: nil
// leaves them, an empty slice removes them all, and the API refuses it beside a threshold's own
// BudgetAlertInput.AppIDs. UsageUnit changes a usage budget's unit and keeps its periods'
// amounts; a cost budget refuses it, and a usage budget refuses a segment or ClearCostReport.
// Alerts replaces the thresholds in place, nil leaving them and an empty slice refused: one kept at
// the same percent and basis keeps whether it fired this period and its channels, a new one starts
// armed on the channels every held threshold shares, none when they differ, and one left out is
// removed. The budget keeps its ID and history.
type UpdateBudgetInput struct {
	Name    *string         `json:"name,omitempty"`
	Amount  *Decimal        `json:"amount,omitempty"`
	Periods *[]BudgetPeriod `json:"periods,omitempty"`
	// SegmentID or CostReportID moves the budget onto that scope; ClearSegment or ClearCostReport
	// returns it to the whole workspace. Naming none keeps the scope.
	SegmentID       *string             `json:"segmentId,omitempty"`
	ClearSegment    bool                `json:"clearSegment,omitempty"`
	CostReportID    *string             `json:"costReportId,omitempty"`
	ClearCostReport bool                `json:"clearCostReport,omitempty"`
	AppIDs          *[]string           `json:"appIds,omitempty"`
	UsageUnit       *string             `json:"usageUnit,omitempty"`
	Alerts          *[]BudgetAlertInput `json:"alerts,omitempty"`
	// Split moves the lines onto another dimension, dropping them unless Lines gives new ones; nil
	// leaves it. Lines replaces the lines by value: a kept value keeps whether it fired this period
	// and its amounts in saved versions; nil leaves them. ClearSplit removes the split and every
	// line, and is refused beside either.
	Split      *BudgetSplit       `json:"split,omitempty"`
	Lines      *[]BudgetLineInput `json:"lines,omitempty"`
	ClearSplit bool               `json:"clearSplit,omitempty"`
	// CarryOn sets whether the last amount carries on after the last stored period; nil leaves it.
	CarryOn *bool `json:"carryOn,omitempty"`
	// CostAmount sets the cost a workspace or segment cost budget counts, one of the Amount
	// constants, AmountEffective returning it to the default; nil leaves it. The API refuses it on a
	// budget over a saved cost report and on a usage budget, and clears it when CostReportID moves the
	// budget onto a report.
	CostAmount *string `json:"costAmount,omitempty"`
}

// UpdateBudget updates an existing budget
func (c *Client) UpdateBudget(ctx context.Context, id string, input *UpdateBudgetInput, opts ...RequestOption) (*Budget, error) {
	req, err := c.newRequest(ctx, http.MethodPut, "/v1/budgets/"+url.PathEscape(id), input)
	if err != nil {
		return nil, err
	}
	applyOptions(req, opts)
	return c.doBudget(req)
}

// DeleteBudget removes a budget
func (c *Client) DeleteBudget(ctx context.Context, id string, opts ...RequestOption) error {
	req, err := c.newRequest(ctx, http.MethodDelete, "/v1/budgets/"+url.PathEscape(id), nil)
	if err != nil {
		return err
	}
	applyOptions(req, opts)
	return c.do(req, nil)
}

// The kinds of a budget grid row. More values may be added.
const (
	BudgetGridRowTotal          = "total"
	BudgetGridRowLine           = "line"
	BudgetGridRowEverythingElse = "everythingElse"
)

// BudgetGrid is a cost budget's budget, actual, forecast and delta for its total, each line and
// everything else, period by period.
type BudgetGrid struct {
	BudgetID string `json:"budgetId"`
	Name     string `json:"name"`
	Currency string `json:"currency"`
	// VersionID is the saved version whose amounts the budget column shows; nil for the live ones.
	VersionID *string            `json:"versionId,omitempty"`
	Periods   []BudgetGridPeriod `json:"periods,omitempty"`
	// Rows are the total first, then each line by value, then everything else.
	Rows []BudgetGridRow `json:"rows,omitempty"`
}

// BudgetGridPeriod is one period of a grid, its first and last day (YYYY-MM-DD) both counted.
type BudgetGridPeriod struct {
	StartDate string `json:"startDate"`
	EndDate   string `json:"endDate"`
}

// BudgetGridRow is one row of a grid: Kind is BudgetGridRowTotal, BudgetGridRowLine or
// BudgetGridRowEverythingElse; Value and TeamID are a line's. Cells hold one per period, in order.
type BudgetGridRow struct {
	Kind   string           `json:"kind"`
	Value  *string          `json:"value,omitempty"`
	TeamID *string          `json:"teamId,omitempty"`
	Cells  []BudgetGridCell `json:"cells,omitempty"`
}

// BudgetGridCell is one row's figures for one period. Actual is unset for a period that has not
// started or spend that cannot be measured (SpendAvailability says which); Forecast and its bounds
// are the total row's alone, for the current period and later ones ending within six months; Delta
// is the actual, else the forecast, minus Budget, unset when there is neither.
type BudgetGridCell struct {
	Budget             Decimal `json:"budget"`
	Actual             Decimal `json:"actual,omitempty"`
	Forecast           Decimal `json:"forecast,omitempty"`
	ForecastLowerBound Decimal `json:"forecastLowerBound,omitempty"`
	ForecastUpperBound Decimal `json:"forecastUpperBound,omitempty"`
	Delta              Decimal `json:"delta,omitempty"`
	SpendAvailability  *string `json:"spendAvailability,omitempty"`
}

// BudgetGridOptions picks a grid's window and amounts: StartDate (YYYY-MM-DD) is a day in its first
// period, six periods before the current one when unset; Periods is 1 to 12, 12 when unset;
// VersionID shows a saved version's amounts instead of the live ones.
type BudgetGridOptions struct {
	StartDate string
	Periods   int
	VersionID string
}

// GetBudgetGrid reads a cost budget's grid. A usage budget has none.
func (c *Client) GetBudgetGrid(ctx context.Context, id string, opts *BudgetGridOptions) (*BudgetGrid, error) {
	req, err := c.newRequest(ctx, http.MethodGet, "/v1/budgets/"+url.PathEscape(id)+"/grid", nil)
	if err != nil {
		return nil, err
	}
	if opts != nil {
		q := req.URL.Query()
		setIf(q, "startDate", opts.StartDate)
		if opts.Periods > 0 {
			q.Set("periods", strconv.Itoa(opts.Periods))
		}
		setIf(q, "versionId", opts.VersionID)
		req.URL.RawQuery = q.Encode()
	}

	var grid BudgetGrid
	if err := c.do(req, &grid); err != nil {
		return nil, err
	}
	return &grid, nil
}

// SaveBudgetVersion saves the budget's amounts as they stand as a version named name, 1 to 100
// characters unique within the budget, up to 12 a budget, and returns the budget.
func (c *Client) SaveBudgetVersion(ctx context.Context, id, name string, opts ...RequestOption) (*Budget, error) {
	req, err := c.newRequest(ctx, http.MethodPost, "/v1/budgets/"+url.PathEscape(id)+"/versions", map[string]string{"name": name})
	if err != nil {
		return nil, err
	}
	applyOptions(req, opts)
	return c.doBudget(req)
}

// ActivateBudgetVersion copies a saved version's amounts into the budget, makes it the active one
// and returns the budget. A fired threshold the amounts no longer reach is armed again.
func (c *Client) ActivateBudgetVersion(ctx context.Context, id, versionID string, opts ...RequestOption) (*Budget, error) {
	req, err := c.newRequest(ctx, http.MethodPost,
		"/v1/budgets/"+url.PathEscape(id)+"/versions/"+url.PathEscape(versionID)+"/activate", nil)
	if err != nil {
		return nil, err
	}
	applyOptions(req, opts)
	return c.doBudget(req)
}

// DeleteBudgetVersion deletes a saved version; the budget's amounts stay as they are.
func (c *Client) DeleteBudgetVersion(ctx context.Context, id, versionID string, opts ...RequestOption) error {
	req, err := c.newRequest(ctx, http.MethodDelete,
		"/v1/budgets/"+url.PathEscape(id)+"/versions/"+url.PathEscape(versionID), nil)
	if err != nil {
		return err
	}
	applyOptions(req, opts)
	return c.do(req, nil)
}

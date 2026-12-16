package costfluent

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// CostFilterOptions are the scoping options the cost data and cost summary queries share. The
// window is StartDate and EndDate, calendar days, YYYY-MM-DD, or DateInterval, a range as a saved
// report names it ("lastMonth"), never "custom" and never with a date: the API resolves it on the
// day the workspace's time zone shows, UTC's without a workspace, and answers the dates in
// CostDataMeta and CostSummary. A nil switch keeps the API's default: credits and refunds excluded,
// tax included, amortized cost, no estimates.
type CostFilterOptions struct {
	StartDate    string
	EndDate      string
	DateInterval string

	// WorkspaceID falls back to the client's default workspace, and to the whole organization
	// when neither is set.
	WorkspaceID     string
	CloudAccountIDs []string
	Filter          string
	IncludeCredits  *bool
	IncludeRefunds  *bool
	IncludeTax      *bool
	Amortize        *bool
	// IncludeEstimates true adds the unbilled-day estimates of each source billed by the month: its
	// last billed month's cost per day, carried onto each later day up to yesterday until the next
	// bill replaces them. They are read apart, as CostDataPoint.EstimatedCost and the
	// TotalEstimatedCost of CostDataMeta and CostSummary, and every other figure stays billed. These
	// are not the cost-of-change estimates of SubmitCostEstimate.
	IncludeEstimates *bool
	// Amount, one of the Amount constants, is the cost the read sums and wins over Amortize; empty
	// leaves it to Amortize, effective cost unless that is false.
	Amount string
}

func (c *Client) applyCostFilter(q url.Values, o *CostFilterOptions) {
	setIf(q, "startDate", o.StartDate)
	setIf(q, "endDate", o.EndDate)
	setIf(q, "dateInterval", o.DateInterval)
	setIf(q, "workspaceId", c.workspace(o.WorkspaceID))
	for _, id := range o.CloudAccountIDs {
		q.Add("cloudAccountIds", id)
	}
	setIf(q, "filter", o.Filter)
	setIf(q, "amount", o.Amount)
	for key, v := range map[string]*bool{
		"includeCredits":   o.IncludeCredits,
		"includeRefunds":   o.IncludeRefunds,
		"includeTax":       o.IncludeTax,
		"amortize":         o.Amortize,
		"includeEstimates": o.IncludeEstimates,
	} {
		if v != nil {
			q.Set(key, strconv.FormatBool(*v))
		}
	}
}

// CostDataPageSize is the most rows the API serves on one page of cost data, and the page a query
// without a Limit asks for. Paging reaches CostDataMaxRows (page × limit); a larger read splits its
// date window into shorter ranges.
const (
	CostDataPageSize = 5000
	CostDataMaxRows  = 100_000
)

// The measures a cost data query or a cost report can chart besides cost. MeasureNormalizedUsage is
// AWS EC2 and RDS instance hours weighted by their size's normalization factor, in one unit across
// sizes. A budget's Measure is MeasureCost or MeasureUsage.
const (
	MeasureCost            = "cost"
	MeasureUsage           = "usage"
	MeasureCount           = "count"
	MeasureNormalizedUsage = "normalizedUsage"
)

// The calculations a cost report draws its business metric with. UnitCostPerUnit divides each
// bin's figure in the report's measure, cost or usage, by the metric's amount; UnitCostGrossMargin
// is (revenue - cost) / revenue as a fraction, 0.4 for 40%, on the cost measure and a metric whose
// unit is the costs' currency code; UnitCostMetricValue is the metric's summed amount itself, on
// any measure. More values may be added.
const (
	UnitCostPerUnit     = "perUnit"
	UnitCostGrossMargin = "grossMargin"
	UnitCostMetricValue = "metricValue"
)

// Where a unit cost's Average sits against the report's target band, bounds included. More values
// may be added.
const (
	UnitCostTargetWithin = "within"
	UnitCostTargetAbove  = "above"
	UnitCostTargetBelow  = "below"
)

// The periods a cost data query bins its rows into. GranularityCumulative is daily points that each
// carry the window's running total, so the last is the window's total. GranularityHour is UTC hours,
// each row carrying its Hour, from the connections with HourlyCost on, over at most 31 days within
// the last 62; CostDataMeta.ConnectionsWithoutHours names the others.
const (
	GranularityDay        = "day"
	GranularityWeek       = "week"
	GranularityMonth      = "month"
	GranularityQuarter    = "quarter"
	GranularityCumulative = "cumulative"
	GranularityHour       = "hour"
)

// CommitmentDiscountPlacement is how a cost read's amortized figures place commitment discounts,
// spelled as the Public API sends it: AsApplied on the usage the provider applied each to, Blended
// with each day's AWS Savings Plan and Reserved Instance discount spread evenly across the usage it
// could cover, which a read of a workspace with BlendCommitmentDiscounts on states. Billed figures
// are never spread. A new placement may appear, so a client should tolerate one it does not list.
// TestCommitmentDiscountPlacementsMatchTheContract holds this list to the API's declared values.
type CommitmentDiscountPlacement string

const (
	CommitmentDiscountPlacementAsApplied CommitmentDiscountPlacement = "asApplied"
	CommitmentDiscountPlacementBlended   CommitmentDiscountPlacement = "blended"
)

// CommitmentDiscountPlacements returns every placement the Public API declares, in the contract's
// order.
func CommitmentDiscountPlacements() []CommitmentDiscountPlacement {
	return []CommitmentDiscountPlacement{
		CommitmentDiscountPlacementAsApplied,
		CommitmentDiscountPlacementBlended,
	}
}

// CostDataQuery reads cost over time. Granularity is one of the Granularity constants
// (GranularityDay when empty), and the answer's Meta.Granularity names it the same way. GroupBy
// is up to four slots, outermost first, such as ServiceName then Tag:team; Segment and
// VirtualTag need a workspace. Limit defaults to CostDataPageSize. Measure is
// MeasureUsage to give each row its consumed quantity and unit, one row per unit,
// MeasureNormalizedUsage for its EC2 and RDS instance hours in normalized units, or MeasureCount
// for its distinct resources, or for the distinct values of CountOf, any dimension but Segment, such
// as SubAccount for the accounts each group runs; CountOf is sent only beside MeasureCount, and
// empty reads cost alone. DataVersion is the Meta.DataVersion of an
// earlier page of the same read: with it, a page whose data a sync changed since that page is
// refused with a conflict (IsConflict) rather than read from the changed data, and the read
// starts again from page 1. Empty sends none. A DateInterval is resolved again on every page, so
// a later page of a named range is read with page 1's Meta.StartDate and Meta.EndDate in its
// place: resent, the range moves a day at midnight, and DataVersion does not notice.
type CostDataQuery struct {
	CostFilterOptions
	Granularity string
	GroupBy     []Grouping
	Measure     string
	CountOf     *Grouping
	DataVersion string
	PageOptions
}

// CostDataResponse is one page of cost rows, links to the neighbouring pages, and what the whole
// query adds up to
type CostDataResponse struct {
	Links Links           `json:"links"`
	Data  []CostDataPoint `json:"data"`
	Meta  CostDataMeta    `json:"meta"`
}

// CostDataPoint is the cost of one period, and of one group when the query grouped. Dimensions is
// keyed by the slot as Grouping.String spells it. Quantity is the consumed quantity in Unit for
// MeasureUsage and MeasureNormalizedUsage and the distinct resources for MeasureCount; both are nil
// for cost.
type CostDataPoint struct {
	Date string `json:"date"`
	// Hour is the UTC hour the row starts at, on Date, for GranularityHour; nil otherwise.
	Hour          *time.Time        `json:"hour,omitempty"`
	Cost          Decimal           `json:"cost"`
	ListCost      Decimal           `json:"listCost"`
	AmortizedCost Decimal           `json:"amortizedCost"`
	Currency      string            `json:"currency"`
	Dimensions    map[string]string `json:"dimensions,omitempty"`
	Quantity      *float64          `json:"quantity,omitempty"`
	Unit          *string           `json:"unit,omitempty"`
	// EstimatedCost is the row's unbilled-day estimate, nil unless the query set IncludeEstimates. A
	// row of estimates alone, a day such a source has no bill for yet, reads Cost, ListCost and
	// AmortizedCost 0; a row with nothing estimated, and every row of a usage, count or hourly read,
	// reads 0.
	EstimatedCost *Decimal `json:"estimatedCost,omitempty"`
}

// CostDataMeta describes the query that was answered
type CostDataMeta struct {
	StartDate string `json:"startDate"`
	EndDate   string `json:"endDate"`
	// DateInterval is the range the window was resolved from; nil when the query sent dates.
	DateInterval *string `json:"dateInterval,omitempty"`
	// TimeZone is the IANA zone whose day a DateInterval ends on: the workspace's, or UTC.
	TimeZone    string `json:"timeZone"`
	Granularity string `json:"granularity"`
	Measure     string `json:"measure,omitempty"`
	// CountOf is what a MeasureCount read counted the distinct values of; nil for resources.
	CountOf *Grouping `json:"countOf,omitempty"`
	// Amount is the cost the read sums, one of the Amount constants: the one asked for, else
	// effective or billed cost as Amortize chose.
	Amount string `json:"amount,omitempty"`
	// AmountUnstated, under AmountList or AmountContracted, names each provider whose rows state no
	// such amount, with those rows' effective cost, which the totals leave out; empty otherwise.
	AmountUnstated []ProviderUnstatedCost `json:"amountUnstated,omitempty"`
	TotalRecords   int                    `json:"totalRecords"`
	// TotalCost and Currency are unset when the window mixes currencies without conversion, and
	// left out when written rather than written as an empty total; the totals are then read from
	// Presentation.TotalsByCurrency.
	TotalCost    Decimal               `json:"totalCost,omitempty"`
	Currency     string                `json:"currency,omitempty"`
	Presentation *CurrencyPresentation `json:"presentation,omitempty"`
	// TotalEstimatedCost is the window's unbilled-day estimates, which TotalCost leaves out; nil
	// unless the query set IncludeEstimates.
	TotalEstimatedCost *Decimal `json:"totalEstimatedCost,omitempty"`

	// CommitmentDiscounts is how the amortized figures placed commitment discounts.
	CommitmentDiscounts CommitmentDiscountPlacement `json:"commitmentDiscounts"`
	// IdleCapacitySpread is how the figures placed each Kubernetes cluster's idle capacity: off for
	// its own __idle__ namespace, or the workspace's spread; off for an hourly read.
	IdleCapacitySpread IdleCapacitySpread `json:"idleCapacitySpread"`

	// HistoryFloor is the earliest day the organization's plan lets it read, when the plan
	// limits history.
	HistoryFloor *string `json:"historyFloor,omitempty"`

	// DataThrough is the latest day every connection billed by the day that the read covers has
	// committed data for, the earliest of theirs; nil until any of them has. A later day may still
	// change. A connection billed by the month is in BilledThrough instead.
	DataThrough *string `json:"dataThrough,omitempty"`

	// SettledThrough is the last day whose cost has settled: two UTC days before today, or the day
	// before DataThrough when that lags, but never more than seven days back. A day after it is
	// still arriving and can still change, so it is no drop in spend.
	SettledThrough *string `json:"settledThrough,omitempty"`

	// BilledThrough lists each connection billed by the month that the read covers, with the last
	// day it is billed through; its later days hold no cost yet, which is no drop in spend.
	BilledThrough []BilledThroughConnection `json:"billedThrough,omitempty"`

	// IncludesSampleData is true when the read covers the sample connection a new organization
	// starts with, so part or all of its cost is synthetic sample data, not the organization's own.
	IncludesSampleData bool `json:"includesSampleData"`

	// ConnectionsWithoutHours, for GranularityHour, lists the provider ids of the read's
	// connections with no hourly cost in the window, whose cost is missing from every hour rather
	// than zero; empty for every other granularity.
	ConnectionsWithoutHours []string `json:"connectionsWithoutHours,omitempty"`

	// DataVersion is opaque: two pages carry the same one when no sync changed the data between
	// them. Pass the first page's as CostDataQuery.DataVersion when reading the next, with the
	// first page's StartDate and EndDate in place of a DateInterval.
	DataVersion string `json:"dataVersion"`
}

// ProviderUnstatedCost is a provider whose rows state no list or contracted amount, by provider key
// ("aws"), and those rows' effective cost; Cost is nil when the read mixes currencies without
// conversion.
type ProviderUnstatedCost struct {
	Provider string   `json:"provider"`
	Cost     *Decimal `json:"cost,omitempty"`
}

// CurrencyPresentation explains how figures in more than one currency were brought to one
type CurrencyPresentation struct {
	Conversions      []CurrencyConversion `json:"conversions,omitempty"`
	Unconverted      []CurrencyAmount     `json:"unconverted,omitempty"`
	TotalsByCurrency []CurrencyAmount     `json:"totalsByCurrency,omitempty"`
}

// CurrencyConversion is one source currency converted into the presentation currency
type CurrencyConversion struct {
	SourceCurrency  string  `json:"sourceCurrency"`
	SourceAmount    Decimal `json:"sourceAmount"`
	ConvertedAmount Decimal `json:"convertedAmount"`
	Method          string  `json:"method,omitempty"`
	Source          string  `json:"source"`
	Description     string  `json:"description"`
}

// CurrencyAmount is an amount in one currency
type CurrencyAmount struct {
	Currency string  `json:"currency"`
	Amount   Decimal `json:"amount"`
}

// QueryCostData reads cost over time with optional grouping and filtering
func (c *Client) QueryCostData(ctx context.Context, query *CostDataQuery) (*CostDataResponse, error) {
	req, err := c.newRequest(ctx, http.MethodGet, "/v1/costs", nil)
	if err != nil {
		return nil, err
	}

	q := req.URL.Query()
	c.applyCostFilter(q, &query.CostFilterOptions)
	setIf(q, "granularity", query.Granularity)
	setIf(q, "measure", query.Measure)
	if query.CountOf != nil {
		q.Set("countOf", query.CountOf.String())
	}
	setIf(q, "dataVersion", query.DataVersion)
	for _, g := range query.GroupBy {
		q.Add("groupBy", g.String())
	}
	req.URL.RawQuery = q.Encode()
	page := query.PageOptions
	if page.Limit == 0 {
		page.Limit = CostDataPageSize
	}
	page.apply(req)

	var resp CostDataResponse
	if err := c.do(req, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

// CostSummary is the total cost of a window, its change against the window before, and where it
// went
type CostSummary struct {
	// StartDate, EndDate, DateInterval and TimeZone are the window, as on CostDataMeta.
	StartDate          string  `json:"startDate"`
	EndDate            string  `json:"endDate"`
	DateInterval       *string `json:"dateInterval,omitempty"`
	TimeZone           string  `json:"timeZone"`
	TotalCost          Decimal `json:"totalCost"`
	TotalListCost      Decimal `json:"totalListCost"`
	TotalAmortizedCost Decimal `json:"totalAmortizedCost"`
	// Currency is nil when the window mixes currencies.
	Currency *string `json:"currency"`
	// Amount and AmountUnstated are as on CostDataMeta; TotalCost sums the amount.
	Amount         string                 `json:"amount,omitempty"`
	AmountUnstated []ProviderUnstatedCost `json:"amountUnstated,omitempty"`
	CostChange     Decimal                `json:"costChange"`
	// CostChangePercent is nil, like an unset CostChange, when the previous window was not
	// compared, so it never reads as no change.
	CostChangePercent *float64              `json:"costChangePercent"`
	Presentation      *CurrencyPresentation `json:"presentation,omitempty"`
	// TotalEstimatedCost is as on CostDataMeta.
	TotalEstimatedCost *Decimal `json:"totalEstimatedCost,omitempty"`
	// CommitmentDiscounts is as on CostDataMeta.
	CommitmentDiscounts CommitmentDiscountPlacement `json:"commitmentDiscounts"`
	// IdleCapacitySpread is as on CostDataMeta.
	IdleCapacitySpread IdleCapacitySpread      `json:"idleCapacitySpread"`
	TopServices        []ServiceCostBreakdown  `json:"topServices,omitempty"`
	ByProvider         []ProviderCostBreakdown `json:"byProvider,omitempty"`
	HistoryFloor       *string                 `json:"historyFloor,omitempty"`
	// DataThrough is as on CostDataMeta.
	DataThrough *string `json:"dataThrough,omitempty"`
	// SettledThrough is as on CostDataMeta, the same day the window's daily rows name.
	SettledThrough *string `json:"settledThrough,omitempty"`
	// BilledThrough is as on CostDataMeta.
	BilledThrough []BilledThroughConnection `json:"billedThrough,omitempty"`
	// IncludesSampleData is as on CostDataMeta.
	IncludesSampleData bool `json:"includesSampleData"`
	// ComparedThrough is the settled day CostChange and CostChangePercent compare through when the
	// window runs past it: the window's days through it against as many days from the start of the
	// window before, because the last days are still arriving. Nil when both are compared whole.
	ComparedThrough *string `json:"comparedThrough,omitempty"`
}

// ServiceCostBreakdown is one service's share of the window's total cost; with
// conversion off over several currencies, of the total in its own currency.
type ServiceCostBreakdown struct {
	ServiceName string  `json:"serviceName"`
	Cost        Decimal `json:"cost"`
	Percentage  float64 `json:"percentage"`
}

// BilledThroughConnection is a connection billed by the month that a cost read covers. Its cost
// arrives with each invoice or statement, so the read's DataThrough and SettledThrough do not wait
// for it.
type BilledThroughConnection struct {
	ProviderID   string      `json:"providerId"`
	ProviderName string      `json:"providerName"`
	ProviderKey  ProviderKey `json:"providerKey"`
	// BilledThrough is the last day the connection is billed through, nil before its first bill.
	BilledThrough *string `json:"billedThrough"`
}

// ProviderCostBreakdown is one connection's cost in the window, one entry per currency when the
// window mixes currencies with conversion off
type ProviderCostBreakdown struct {
	ProviderID   string      `json:"providerId"`
	ProviderName string      `json:"providerName"`
	ProviderKey  ProviderKey `json:"providerKey"`
	// Currency is the billing currency when the window mixes currencies with conversion off, which
	// gives a connection billed in several an entry for each; nil otherwise, where CostSummary.Currency
	// is every figure's.
	Currency *string `json:"currency"`
	Cost     Decimal `json:"cost"`
}

// GetCostSummary summarizes cost over a window
func (c *Client) GetCostSummary(ctx context.Context, opts *CostFilterOptions) (*CostSummary, error) {
	req, err := c.newRequest(ctx, http.MethodGet, "/v1/costs/summary", nil)
	if err != nil {
		return nil, err
	}

	q := req.URL.Query()
	c.applyCostFilter(q, opts)
	req.URL.RawQuery = q.Encode()

	var summary CostSummary
	if err := c.do(req, &summary); err != nil {
		return nil, err
	}
	return &summary, nil
}

// CostForecastOptions choose how far a forecast reaches. Months is 1 to 12; zero keeps the API's
// three.
type CostForecastOptions struct {
	Months int
}

// CostForecast is the current month's cost so far and its projection, then each following month's,
// in Currency. With IsAvailable false no defensible forecast exists and every projection is nil,
// never zero. CurrentMonthActual and Currency are nil when conversion is off and the month mixes
// currencies; Unconverted is the current month's spend no rate converts, which the actual and every
// projection leave out. Method names how the projection was made, such as SeasonalBaseline.
type CostForecast struct {
	CurrentMonthActual   *Decimal            `json:"currentMonthActual,omitempty"`
	IsAvailable          bool                `json:"isAvailable"`
	CurrentMonthForecast *Decimal            `json:"currentMonthForecast,omitempty"`
	Method               *string             `json:"method,omitempty"`
	Currency             *string             `json:"currency,omitempty"`
	ConfidencePercent    *float64            `json:"confidencePercent,omitempty"`
	GeneratedAt          *time.Time          `json:"generatedAt,omitempty"`
	Forecast             []CostForecastMonth `json:"forecast"`
	Unconverted          []CurrencyAmount    `json:"unconverted"`
}

// CostForecastMonth is one calendar month's projection, Month as YYYY-MM, with its range.
type CostForecastMonth struct {
	Month      string  `json:"month"`
	Amount     Decimal `json:"amount"`
	LowerBound Decimal `json:"lowerBound"`
	UpperBound Decimal `json:"upperBound"`
}

// GetCostForecast projects the workspace's cost for the current month and the months after it.
func (c *Client) GetCostForecast(ctx context.Context, workspaceID string, opts *CostForecastOptions) (*CostForecast, error) {
	req, err := c.newWorkspaceRequest(ctx, http.MethodGet, "/v1/costs/forecast", workspaceID, nil)
	if err != nil {
		return nil, err
	}

	if opts != nil && opts.Months > 0 {
		q := req.URL.Query()
		q.Set("months", strconv.Itoa(opts.Months))
		req.URL.RawQuery = q.Encode()
	}

	var forecast CostForecast
	if err := c.do(req, &forecast); err != nil {
		return nil, err
	}
	return &forecast, nil
}

// DimensionValuesOptions narrow a dimension's value list. StartDate and EndDate, YYYY-MM-DD, are
// sent together or not at all, which reads the workspace's last 30 days. Filter is CQL or the filter
// JSON document, as on CostFilterOptions; Search keeps the values holding its text in any case, or
// an account whose name does. A nil switch keeps the API's default, as on CostFilterOptions.
type DimensionValuesOptions struct {
	StartDate      string
	EndDate        string
	Filter         string
	Search         string
	IncludeCredits *bool
	IncludeRefunds *bool
	IncludeTax     *bool
	Amortize       *bool
}

// DimensionValues are one dimension's values over a window, ranked by what each cost, largest
// first. Dimension is the slot as a cost data row's Dimensions key it, such as ServiceName or
// Tag:team. Currency is every cost's, and nil, with every cost, when conversion is off over several
// currencies, which ranks the values by name. HasMore says more values match than are listed, which
// a Search reaches.
type DimensionValues struct {
	WorkspaceID string           `json:"workspaceId"`
	Dimension   string           `json:"dimension"`
	Currency    *string          `json:"currency,omitempty"`
	Values      []DimensionValue `json:"values"`
	HasMore     bool             `json:"hasMore"`
}

// DimensionValue is one value as the cost filter matches it. Name is an account's name as its
// connection or the bill names it, nil for every other dimension.
type DimensionValue struct {
	Value string   `json:"value"`
	Name  *string  `json:"name,omitempty"`
	Cost  *Decimal `json:"cost,omitempty"`
}

// ListDimensionValues lists the values of one grouping slot, such as the services or a tag key's
// values, as the console's filter menus list them. A virtual tag or segment slot has no value list
// and is refused.
func (c *Client) ListDimensionValues(ctx context.Context, workspaceID string, dimension Grouping, opts *DimensionValuesOptions) (*DimensionValues, error) {
	req, err := c.newWorkspaceRequest(ctx, http.MethodGet, "/v1/costs/dimensions", workspaceID, nil)
	if err != nil {
		return nil, err
	}

	q := req.URL.Query()
	setIf(q, "dimension", dimension.String())
	if opts != nil {
		setIf(q, "startDate", opts.StartDate)
		setIf(q, "endDate", opts.EndDate)
		setIf(q, "filter", opts.Filter)
		setIf(q, "search", opts.Search)
		for key, v := range map[string]*bool{
			"includeCredits": opts.IncludeCredits,
			"includeRefunds": opts.IncludeRefunds,
			"includeTax":     opts.IncludeTax,
			"amortize":       opts.Amortize,
		} {
			if v != nil {
				q.Set(key, strconv.FormatBool(*v))
			}
		}
	}
	req.URL.RawQuery = q.Encode()

	var values DimensionValues
	if err := c.do(req, &values); err != nil {
		return nil, err
	}
	return &values, nil
}

package costfluent

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// CostReport is a saved cost analysis: one window, up to four grouping slots, one filter and the
// money settings the numbers are computed with.
//
// A CostReportSubscription delivers one of these on a schedule; the report itself is the saved
// definition, not a frozen copy of what it showed.
type CostReport struct {
	ID        string  `json:"id"`
	Title     string  `json:"title"`
	FolderID  *string `json:"folderId,omitempty"`
	ChartType string  `json:"chartType"`
	// ChartAxis is what the chart sets along its horizontal axis: "date", or "group", the report's
	// grouping, which a bar or stacked bar chart of a grouped, non-cumulative report draws.
	ChartAxis    string  `json:"chartAxis"`
	DateBin      string  `json:"dateBin"`
	DateInterval string  `json:"dateInterval"`
	StartDate    *string `json:"startDate,omitempty"`
	EndDate      *string `json:"endDate,omitempty"`

	// Filter is the cost filter as its JSON document, the same one the app puts in its URL.
	// Nil means the report asks for no filter.
	Filter *string `json:"filter,omitempty"`
	// SavedFilterID is the saved filter the report is read through on top of Filter; nil for none.
	SavedFilterID *string `json:"savedFilterId,omitempty"`

	// GroupBy is the slots the report breaks its window down by, outermost first; empty for one
	// total.
	GroupBy []Grouping `json:"groupBy"`

	Settings  CostReportSettings `json:"settings"`
	CreatedAt *time.Time         `json:"createdAt,omitempty"`
	UpdatedAt *time.Time         `json:"updatedAt,omitempty"`
	// IsDefault marks the workspace's default report, All costs: the unfiltered report every
	// workspace is created with, listed first, which cannot be deleted and keeps its title, filter
	// and folder. The Public API only reads it.
	IsDefault bool `json:"isDefault"`
	// Restricted is true when only the principals its access list names reach it
	// (GetCostReportAccess).
	Restricted bool `json:"restricted"`
	// ETag is the stored version this response carried, to send back with IfMatch. Empty from a
	// list, which carries no versions.
	ETag string `json:"-"`
}

func (r *CostReport) setETag(etag string) { r.ETag = etag }

// Grouping is one slot cost is broken down by: one of CostGroupDimensions and, for the keyed ones,
// its key: the tag key for Tag, the virtual tag ID for VirtualTag, and the lookup table's ID and
// column, joined by a dot (alk_....team), for LookupColumn.
type Grouping struct {
	Dimension string  `json:"dimension"`
	Key       *string `json:"key,omitempty"`
}

// CostGroupDimensions returns every dimension cost can be grouped by, as the Public API names
// them, in the contract's order. The API reads them case-insensitively.
func CostGroupDimensions() []string {
	return []string{
		"Provider", "ProviderName", "SubAccount", "ServiceName", "Region", "ResourceName", "ChargeCategory",
		"Tag", "VirtualTag", "Segment", "Cluster", "Namespace", "BillingAccount", "ServiceCategory",
		"ServiceSubcategory", "UsageUnit", "ChargeClass", "Tagged", "ResourceId", "CommitmentStatus",
		"CommitmentType", "PricingCategory", "Sku", "CommitmentId", "Operation", "ChargeDescription",
		"ResourceType", "ProductFamily", "SkuId", "InvoiceId", "InvoiceIssuer", "BillingPeriod", "ResourceGroup",
		"AvailabilityZone", "ChargeFrequency", "Marketplace", "RegionCountry", "Workload", "NodePool",
		"MachineType", "MachineFamily", "LookupColumn",
	}
}

// String is the slot as the cost data query and a row's dimensions spell it: ServiceName, or
// Tag:team when the slot has a key.
func (g Grouping) String() string {
	if g.Key == nil || *g.Key == "" {
		return g.Dimension
	}
	return g.Dimension + ":" + *g.Key
}

// CostReportSettings decide what the report counts. Measure chooses what it charts (MeasureCost,
// MeasureUsage, MeasureNormalizedUsage or MeasureCount; empty keeps the report's own on update and cost on create); every
// other setting changes the money: Amount (one of the Amount constants) is the cost the report sums,
// Amortize is true exactly when that is AmountEffective, and the inclusions are charge-category
// predicates. UnitCostMetricID names a business metric of the
// workspace to chart beside the report in a bin other than Cumulative, drawn as UnitCostCalculation
// says: UnitCostPerUnit (the default) divides the cost or usage measure by the metric's amount,
// UnitCostGrossMargin charts the margin on the cost measure, and UnitCostMetricValue the metric's own
// amount on any measure. UnitCostScale charts a per unit figure per that many units: 1 (the default),
// 100, 1000, 1000000 or 1000000000, other than 1 only beside UnitCostPerUnit. The metric is taken as
// sent, so settings without it chart the measure alone and return the calculation and scale to their
// defaults. UnitCostLabelFilter chooses which of the metric's values count, and is taken as sent the
// same way: empty counts every value. ComparisonStartDate and ComparisonEndDate are the window the
// report is compared against, when one is set. ComparisonMode (one of the ComparisonMode constants)
// is what the report compares with otherwise: the window before its own, or the same days a year
// earlier; the fixed window wins over it on the report's own range, and the mode still decides the
// comparison under a dashboard's range. CountOf is what a MeasureCount report counts the distinct
// values of in each group, such as SubAccount for the accounts each team runs; nil counts resources.
type CostReportSettings struct {
	Amortize            bool                     `json:"amortize"`
	Amount              string                   `json:"amount,omitempty"`
	IncludeCredits      bool                     `json:"includeCredits"`
	IncludeRefunds      bool                     `json:"includeRefunds"`
	IncludeTax          bool                     `json:"includeTax"`
	ShowForecast        bool                     `json:"showForecast"`
	CompareToLastPeriod bool                     `json:"compareToLastPeriod"`
	Measure             string                   `json:"measure,omitempty"`
	CountOf             *Grouping                `json:"countOf,omitempty"`
	UnitCostMetricID    *string                  `json:"unitCostMetricId,omitempty"`
	UnitCostLabelFilter []UnitCostLabelCondition `json:"unitCostLabelFilter,omitempty"`
	UnitCostCalculation string                   `json:"unitCostCalculation,omitempty"`
	UnitCostScale       int                      `json:"unitCostScale,omitempty"`
	ComparisonStartDate *string                  `json:"comparisonStartDate,omitempty"`
	ComparisonEndDate   *string                  `json:"comparisonEndDate,omitempty"`
	ComparisonMode      string                   `json:"comparisonMode,omitempty"`
	// IncludeEstimates is whether the report shows the unbilled-day estimates of each source billed
	// by the month beside its billed cost in the console, its shared links and dashboard widgets.
	// GetCostReportData reads them only when its CostReportDataOptions.IncludeEstimates is true,
	// whatever this says.
	IncludeEstimates bool `json:"includeEstimates"`
	// ShowChangePoints is whether the report marks where its total per period moved to a new level
	// and stayed there, read back as CostReportData.ChangePoints.
	ShowChangePoints bool `json:"showChangePoints"`
	// ChangePointsIgnoreWeekends is whether change points leave Saturdays and Sundays out of a daily
	// report.
	ChangePointsIgnoreWeekends bool `json:"changePointsIgnoreWeekends"`
	// Series are the series B to F the report charts beside its own, A, for Formula to name.
	Series []CostReportSeries `json:"series,omitempty"`
	// Formula is what the report charts over A and its series, such as "(A + B) / C"; nil charts A.
	Formula *string `json:"formula,omitempty"`
	// ForecastByGroup is whether a line chart grouped by at least one dimension forecasts each
	// group it draws beside the total; it needs ShowForecast.
	ForecastByGroup bool `json:"forecastByGroup"`
	// UnitCostTargetMin and UnitCostTargetMax are the unit cost's target band, in the figure's
	// terms: a cost per UnitCostScale units of the metric for UnitCostPerUnit, or a gross margin in
	// percent for UnitCostGrossMargin; nil leaves that side open.
	UnitCostTargetMin *Decimal `json:"unitCostTargetMin,omitempty"`
	UnitCostTargetMax *Decimal `json:"unitCostTargetMax,omitempty"`
}

// The kinds of a cost report's series.
const (
	// SeriesKindCost reads the report's window through a filter, measure and amount of its own,
	// optionally Shift periods back.
	SeriesKindCost = "cost"
	// SeriesKindMetric reads a business metric of the report's workspace, rolled up per period as
	// the metric says.
	SeriesKindMetric = "metric"
	// SeriesKindBudget reads a budget of the report's workspace, spread over the report's periods;
	// not by the hour or cumulatively.
	SeriesKindBudget = "budget"
)

// CostReportSeries is a series a report charts beside its own, named by a Letter from B to F. A
// SeriesKindCost series has a Filter (its JSON document; nil reads every cost of the workspace), a
// Measure, an Amount (empty takes the report's) and a Shift of 0 to 12 periods back; a
// SeriesKindMetric series has a MetricID and the MetricLabelFilter that chooses which of its values
// count; a SeriesKindBudget series has a BudgetID.
type CostReportSeries struct {
	Letter            string                   `json:"letter"`
	Kind              string                   `json:"kind"`
	Filter            *string                  `json:"filter,omitempty"`
	Measure           string                   `json:"measure,omitempty"`
	Amount            string                   `json:"amount,omitempty"`
	Shift             int                      `json:"shift"`
	MetricID          *string                  `json:"metricId,omitempty"`
	MetricLabelFilter []UnitCostLabelCondition `json:"metricLabelFilter,omitempty"`
	BudgetID          *string                  `json:"budgetId,omitempty"`
}

// CostReportSeriesInput is a series a create or update sends, as CostReportSeries reads it: a cost
// series' Filter as its JSON document or CQL text, its Measure and Amount (empty left out), and its
// Shift (nil reads none); a metric series' MetricID and MetricLabelFilter alone; a budget series'
// BudgetID alone.
type CostReportSeriesInput struct {
	Letter            string                   `json:"letter"`
	Kind              string                   `json:"kind"`
	Filter            *string                  `json:"filter,omitempty"`
	Measure           string                   `json:"measure,omitempty"`
	Amount            string                   `json:"amount,omitempty"`
	Shift             *int                     `json:"shift,omitempty"`
	MetricID          *string                  `json:"metricId,omitempty"`
	MetricLabelFilter []UnitCostLabelCondition `json:"metricLabelFilter,omitempty"`
	BudgetID          *string                  `json:"budgetId,omitempty"`
}

// The amounts a cost report or a cost read sums. AmountBilled is the invoice's figure, AmountEffective
// the amortized one with commitment purchases spread over the usage they cover, AmountList the usage
// at the provider's public price and AmountContracted the usage at the negotiated price before
// commitment discounts and credits. List and contracted count only the rows whose source states them;
// a read names the rest in AmountUnstated. More values may be added.
const (
	AmountBilled     = "billed"
	AmountEffective  = "effective"
	AmountList       = "list"
	AmountContracted = "contracted"
)

// Amounts returns every amount the Public API declares, in the contract's order.
func Amounts() []string {
	return []string{AmountBilled, AmountEffective, AmountList, AmountContracted}
}

// The comparison modes a cost report compares with when it has no fixed comparison window.
// ComparisonModePreviousPeriod is the window before the report's own, of the same length;
// ComparisonModeSamePeriodLastYear is the same days a year earlier, by bin: a day one calendar year
// back (Feb 29 to Feb 28), a week 52 weeks back so weekdays pair, a month or quarter 12 months back.
// More values may be added.
const (
	ComparisonModePreviousPeriod     = "previousPeriod"
	ComparisonModeSamePeriodLastYear = "samePeriodLastYear"
)

// ChartTypeWaterfall draws a grouped report's comparison as steps: the comparison window's total,
// each group rising or falling by its change, and the window's total. The API refuses it on a report
// that compares with nothing, neither an earlier period nor a fixed comparison window.
const ChartTypeWaterfall = "waterfall"

// UnitCostLabelCondition is one label column of the unit cost metric and the values of it the unit
// cost counts. A metric value counts when its label in every condition's column is one of that
// condition's values.
type UnitCostLabelCondition struct {
	Key    string   `json:"key"`
	Values []string `json:"values"`
}

// CostReportSettingsInput is the settings a create or update sends. A nil flag is left out: a new
// report takes the workspace's default for it and an update keeps the report's own, so only the
// flags a caller sets are decided by the caller. Measure, UnitCostMetricID and UnitCostLabelFilter
// read as on CostReportSettings. UnitCostCalculation and UnitCostScale do too, and an empty
// calculation or a nil scale is left out like a flag: a new report charts per unit, per 1, and an
// update naming a metric keeps the report's own. ComparisonStartDate and ComparisonEndDate, both
// YYYY-MM-DD, are the window the report is compared against and are taken as sent like the unit
// cost metric: an update whose settings leave them out clears the window, so send back the window
// the report holds. ComparisonMode reads as on CostReportSettings, and an empty one is left out like
// a flag: a new report compares with the previous period and an update keeps the report's own.
// Amount, one of the Amount constants, wins over Amortize; empty is left out like a flag, and then
// Amortize, when set, chooses effective or billed cost, except that an update keeps the report's
// amount for the Amortize that amount reads. CountOf, sent only beside MeasureCount, is what the
// count counts, any dimension but Segment, a Tag or VirtualTag with its key; it is taken as sent like
// the unit cost metric, so settings without it count resources.
type CostReportSettingsInput struct {
	Amortize            *bool                    `json:"amortize,omitempty"`
	Amount              string                   `json:"amount,omitempty"`
	IncludeCredits      *bool                    `json:"includeCredits,omitempty"`
	IncludeRefunds      *bool                    `json:"includeRefunds,omitempty"`
	IncludeTax          *bool                    `json:"includeTax,omitempty"`
	ShowForecast        *bool                    `json:"showForecast,omitempty"`
	CompareToLastPeriod *bool                    `json:"compareToLastPeriod,omitempty"`
	Measure             string                   `json:"measure,omitempty"`
	CountOf             *Grouping                `json:"countOf,omitempty"`
	UnitCostMetricID    *string                  `json:"unitCostMetricId,omitempty"`
	UnitCostLabelFilter []UnitCostLabelCondition `json:"unitCostLabelFilter,omitempty"`
	UnitCostCalculation string                   `json:"unitCostCalculation,omitempty"`
	UnitCostScale       *int                     `json:"unitCostScale,omitempty"`
	ComparisonStartDate *string                  `json:"comparisonStartDate,omitempty"`
	ComparisonEndDate   *string                  `json:"comparisonEndDate,omitempty"`
	ComparisonMode      string                   `json:"comparisonMode,omitempty"`
	IncludeEstimates    *bool                    `json:"includeEstimates,omitempty"`
	// ShowChangePoints and ChangePointsIgnoreWeekends are CostReportSettings' own; nil keeps the
	// report's on an update and takes off on a create. Turning change points off drops ignoring
	// weekends with them.
	ShowChangePoints           *bool `json:"showChangePoints,omitempty"`
	ChangePointsIgnoreWeekends *bool `json:"changePointsIgnoreWeekends,omitempty"`
	// Series and Formula are CostReportSettings' own. Nil keeps the report's on an update: a
	// pointer to an empty list removes every series and an empty formula removes it. A
	// UnitCostMetricID removes a formula the update does not name.
	Series  *[]CostReportSeriesInput `json:"series,omitempty"`
	Formula *string                  `json:"formula,omitempty"`
	// ForecastByGroup is CostReportSettings' own; nil keeps the report's on an update and takes
	// off on a create. True needs ShowForecast, and turning the forecast off drops it.
	ForecastByGroup *bool `json:"forecastByGroup,omitempty"`
	// UnitCostTargetMin and UnitCostTargetMax read as on CostReportSettings and are taken as sent
	// with UnitCostMetricID, like UnitCostLabelFilter: settings naming the metric without a bound
	// leave that side open. A per unit band is never below zero, UnitCostMetricValue takes none, and
	// the maximum is at least the minimum.
	UnitCostTargetMin *Decimal `json:"unitCostTargetMin,omitempty"`
	UnitCostTargetMax *Decimal `json:"unitCostTargetMax,omitempty"`
}

// CreateCostReportInput creates a saved cost report.
type CreateCostReportInput struct {
	WorkspaceID string  `json:"workspaceId"`
	Title       string  `json:"title"`
	FolderID    *string `json:"folderId,omitempty"`
	ChartType   *string `json:"chartType,omitempty"`
	// ChartAxis nil draws by date.
	ChartAxis    *string                  `json:"chartAxis,omitempty"`
	DateBin      *string                  `json:"dateBin,omitempty"`
	DateInterval *string                  `json:"dateInterval,omitempty"`
	StartDate    *string                  `json:"startDate,omitempty"`
	EndDate      *string                  `json:"endDate,omitempty"`
	Filter       *string                  `json:"filter,omitempty"`
	Settings     *CostReportSettingsInput `json:"settings,omitempty"`
	// SavedFilterID reads the report through one of its workspace's saved filters on top of Filter;
	// the API answers 404 for another workspace's.
	SavedFilterID *string `json:"savedFilterId,omitempty"`

	// GroupBy nil leaves the API's default grouping, ServiceName; an empty, non-nil slice asks for
	// one total.
	GroupBy []Grouping `json:"groupBy,omitzero"`
}

// UpdateCostReportInput changes a saved report's definition.
//
// ClearFilter exists because nil is a value here: omitting Filter leaves the saved filter alone,
// while ClearFilter removes it. Without the distinction a filter could be added but never taken
// away. ClearFolder does the same for the folder: a nil FolderID leaves the report where it is,
// ClearFolder takes it out of its folder, and the API refuses both together; SavedFilterID and
// ClearSavedFilter draw the same line for the saved filter the report is read through. GroupBy draws the
// same line with the slice itself: nil leaves the saved grouping alone, and an empty, non-nil
// slice clears it.
type UpdateCostReportInput struct {
	Title       *string `json:"title,omitempty"`
	FolderID    *string `json:"folderId,omitempty"`
	ClearFolder bool    `json:"clearFolder,omitempty"`
	ChartType   *string `json:"chartType,omitempty"`
	// ChartAxis nil keeps the axis while the updated report can draw it; the API draws a report by
	// date once a chart type, grouping or bin it cannot draw replaces it.
	ChartAxis      *string                  `json:"chartAxis,omitempty"`
	DateBin        *string                  `json:"dateBin,omitempty"`
	DateInterval   *string                  `json:"dateInterval,omitempty"`
	StartDate      *string                  `json:"startDate,omitempty"`
	ClearStartDate bool                     `json:"clearStartDate,omitempty"`
	EndDate        *string                  `json:"endDate,omitempty"`
	ClearEndDate   bool                     `json:"clearEndDate,omitempty"`
	Filter         *string                  `json:"filter,omitempty"`
	ClearFilter    bool                     `json:"clearFilter,omitempty"`
	GroupBy        []Grouping               `json:"groupBy,omitzero"`
	Settings       *CostReportSettingsInput `json:"settings,omitempty"`

	SavedFilterID    *string `json:"savedFilterId,omitempty"`
	ClearSavedFilter bool    `json:"clearSavedFilter,omitempty"`
}

// ListCostReportsOptions narrows a cost report listing. An empty FolderID sends no filter.
type ListCostReportsOptions struct {
	// FolderID narrows the listing to one folder's reports, on every page read.
	FolderID string
}

// ListCostReports returns a workspace's saved cost reports, across all pages; nil opts lists every
// folder's.
func (c *Client) ListCostReports(ctx context.Context, workspaceID string, opts *ListCostReportsOptions) ([]CostReport, error) {
	return listAll(maxPageSize, func(p *PageOptions) (*ListResponse[CostReport], error) {
		return c.ListCostReportsPage(ctx, workspaceID, opts, p)
	})
}

// ListCostReportsPage returns one page of a workspace's saved cost reports, with the links naming
// the next; nil opts lists every folder's, and nil page the API's first page at its default size.
func (c *Client) ListCostReportsPage(ctx context.Context, workspaceID string, opts *ListCostReportsOptions, page *PageOptions) (*ListResponse[CostReport], error) {
	req, err := c.newWorkspaceRequest(ctx, http.MethodGet, "/v1/cost-reports", workspaceID, nil)
	if err != nil {
		return nil, err
	}
	if opts != nil {
		q := req.URL.Query()
		setIf(q, "folderId", opts.FolderID)
		req.URL.RawQuery = q.Encode()
	}
	page.apply(req)

	var resp ListResponse[CostReport]
	if err := c.do(req, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

// GetCostReport returns a single saved cost report by ID.
func (c *Client) GetCostReport(ctx context.Context, workspaceID, reportID string) (*CostReport, error) {
	req, err := c.newWorkspaceRequest(ctx, http.MethodGet, "/v1/cost-reports/"+url.PathEscape(reportID), workspaceID, nil)
	if err != nil {
		return nil, err
	}

	var report CostReport
	if err := c.do(req, &report); err != nil {
		return nil, err
	}
	return &report, nil
}

// CostReportData is what a saved report shows for its own window, filter, grouping and settings:
// the total, the series per period and group, and the breakdown of the window by group.
type CostReportData struct {
	Summary      CostReportSummary     `json:"summary"`
	Series       []CostReportPeriod    `json:"series"`
	Breakdown    []CostReportBreakdown `json:"breakdown"`
	StartDate    string                `json:"startDate,omitempty"`
	EndDate      string                `json:"endDate,omitempty"`
	Comparison   *CostReportComparison `json:"comparison,omitempty"`
	HistoryFloor *string               `json:"historyFloor,omitempty"`

	// ComparisonHistoryFloor is the first day the plan's history holds when that floor cut the
	// window the report compares with; Comparison is then nil, never a comparison with zero.
	ComparisonHistoryFloor *string `json:"comparisonHistoryFloor,omitempty"`

	// DataThrough is the latest day every connection billed by the day that the read covers has
	// committed data for, the earliest of theirs, when the API knows it. A later day may still change.
	DataThrough *string `json:"dataThrough,omitempty"`

	// SettledThrough is the last day whose cost has settled, as on CostDataMeta. A bin after it is
	// still arriving and can still change.
	SettledThrough *string `json:"settledThrough,omitempty"`

	// BilledThrough is as on CostDataMeta: each connection billed by the month that the report
	// reads, with the last day it is billed through.
	BilledThrough []BilledThroughConnection `json:"billedThrough,omitempty"`

	// IncludesSampleData is true when the report reads the sample connection a new organization
	// starts with, so part or all of its cost is synthetic sample data.
	IncludesSampleData bool `json:"includesSampleData"`

	// UnitCost is the report's business metric in its unit cost calculation, when it names one.
	UnitCost *CostReportUnitCost `json:"unitCost,omitempty"`

	// Forecast is the report's forecast over the days still arriving or to come, when it shows one.
	Forecast *CostReportForecast `json:"forecast,omitempty"`

	// ForecastGroups is each drawn group's forecast, the remainder none, when the settings forecast
	// each group of a grouped line chart and Forecast is set; each is fitted to its group's own
	// history, so they need not add up to Forecast.
	ForecastGroups []CostReportGroupForecast `json:"forecastGroups,omitempty"`

	// ChangePoints are where the report's total per period moved to a new level and stayed there, at
	// most five by date, when its settings show change points; nil when they are off, empty when the
	// total holds its level.
	ChangePoints []CostReportChangePoint `json:"changePoints,omitempty"`

	// Formula is the report's formula over its series, per period and per group, when it charts one.
	Formula *CostReportFormula `json:"formula,omitempty"`

	// Letters are the report's series beside its own, each read ungrouped and lined up with the
	// report's periods; empty when it names none.
	Letters []CostReportLetter `json:"letters,omitempty"`

	// ResourceNames names each resource id the series and breakdown key, for a report grouped by
	// resourceId; nil for any other grouping. An id whose cost rows name nothing is left out.
	ResourceNames map[string]string `json:"resourceNames,omitempty"`

	// AccountNames names each subAccount and billingAccount id the series and breakdown key: the
	// display name of the one workspace connection carrying a billing account, else the bill's
	// latest name. Nil when no id has one.
	AccountNames map[string]string `json:"accountNames,omitempty"`

	// ClusterNames names each cluster id the series and breakdown key by its connection's display
	// name, for a report grouped by cluster; nil when none has one.
	ClusterNames map[string]string `json:"clusterNames,omitempty"`

	// ConnectionsWithoutHours, for a preview binned by hour, lists the provider ids of the report's
	// connections with no hourly cost in the window, whose cost is missing from every hour rather
	// than zero; empty for every other bin.
	ConnectionsWithoutHours []string `json:"connectionsWithoutHours,omitempty"`
	// AmountUnstated, for a report on AmountList or AmountContracted, names each provider whose rows
	// state no such amount, with those rows' effective cost, which every figure leaves out.
	AmountUnstated []ProviderUnstatedCost `json:"amountUnstated,omitempty"`
}

// CostReportFormula is a report's formula read over its series. A period or group whose figure has
// no reading (a zero divisor, a metric day missing, a series in two currencies or units) has a nil
// Value or Total, never zero. Unit is the figure's unit, a currency code, a metric's unit or a ratio
// of them; Lines and Groups are a grouped report's, keyed as its series and breakdown are; Problem
// says why the formula has no figures, such as a deleted metric.
type CostReportFormula struct {
	Text    string                   `json:"text"`
	Unit    *string                  `json:"unit,omitempty"`
	Total   *Decimal                 `json:"total,omitempty"`
	Series  []CostReportFormulaPoint `json:"series"`
	Lines   []CostReportFormulaLine  `json:"lines"`
	Groups  []CostReportFormulaGroup `json:"groups"`
	Problem *string                  `json:"problem,omitempty"`
}

// CostReportFormulaPoint is a formula's or a series' figure in one period; Hour is the period's UTC
// hour for an hourly report.
type CostReportFormulaPoint struct {
	Date  string     `json:"date,omitempty"`
	Hour  *time.Time `json:"hour,omitempty"`
	Value *Decimal   `json:"value,omitempty"`
}

// CostReportFormulaLine is one group of a grouped report's chart with the formula per period.
type CostReportFormulaLine struct {
	Keys     []string                 `json:"keys"`
	Currency *string                  `json:"currency,omitempty"`
	IsOther  bool                     `json:"isOther"`
	Unit     *string                  `json:"unit,omitempty"`
	Series   []CostReportFormulaPoint `json:"series"`
}

// CostReportFormulaGroup is one breakdown row of a grouped report with the formula over the window.
type CostReportFormulaGroup struct {
	Keys     []string `json:"keys"`
	Currency *string  `json:"currency,omitempty"`
	IsOther  bool     `json:"isOther"`
	Unit     *string  `json:"unit,omitempty"`
	Total    *Decimal `json:"total,omitempty"`
}

// CostReportLetter is one series of a report, read ungrouped and lined up with the report's
// periods, Shift periods later than it was read.
type CostReportLetter struct {
	Letter string                   `json:"letter"`
	Kind   string                   `json:"kind"`
	Unit   *string                  `json:"unit,omitempty"`
	Total  *Decimal                 `json:"total,omitempty"`
	Shift  int                      `json:"shift"`
	Series []CostReportFormulaPoint `json:"series"`
}

// CostReportChangePoint is the first period of a new level of a report's total, with the mean of
// the periods before it and from it. ChangePercent is nil when the level before was zero; Hour is the
// period's UTC hour for an hourly report.
type CostReportChangePoint struct {
	Date          string     `json:"date,omitempty"`
	Hour          *time.Time `json:"hour,omitempty"`
	Before        Decimal    `json:"before"`
	After         Decimal    `json:"after"`
	ChangePercent *Decimal   `json:"changePercent,omitempty"`
}

// CostReportForecast is a report's forecast, period by period, from the first day whose cost is
// still arriving to the end of the window, in the summary's currency. It is nil when the report
// does not show a forecast, measures usage or count, its window ends today or earlier, or no
// forecast can be fitted.
type CostReportForecast struct {
	Series []CostReportForecastPoint `json:"series"`
}

// CostReportGroupForecast is one group's forecast, keyed as the data's series keys the group, in the
// summary's currency.
type CostReportGroupForecast struct {
	Keys   []string                  `json:"keys"`
	Series []CostReportForecastPoint `json:"series"`
}

// CostReportForecastPoint is one period's forecast: its cost so far, with each day still arriving
// or to come counted at the larger of its cost so far and the projection, and that amount's range.
type CostReportForecastPoint struct {
	Date       string  `json:"date,omitempty"`
	Amount     Decimal `json:"amount"`
	LowerBound Decimal `json:"lowerBound"`
	UpperBound Decimal `json:"upperBound"`
}

// CostReportUnitCost is a report's business metric period by period, in the report's Calculation
// (one of the UnitCost constants) and Scale, so it can be read without the report's settings.
// Currency is the costs' currency for UnitCostPerUnit on the cost measure and for
// UnitCostGrossMargin, and nil for every other calculation and measure; it is also nil when the
// costs mix currencies, and then neither of those two has a value in any period. Average is the
// window's figure over the periods that have one: the ratio of the totals per unit, the margin of
// the totals for a gross margin, and nil for UnitCostMetricValue. MetricChangePercent is the
// metric's change over the days the summary's ChangePercent compares, each period rolled up as the
// metric says; nil when the report does not compare or those earlier days hold no or a zero amount.
// TargetMin and TargetMax are the report's target band, nil on an open side, and TargetState (one
// of the UnitCostTarget constants) where Average sits against it; nil without a band or an average.
type CostReportUnitCost struct {
	MetricID            string                    `json:"metricId"`
	Name                string                    `json:"name"`
	Unit                string                    `json:"unit"`
	Calculation         string                    `json:"calculation"`
	Scale               int                       `json:"scale"`
	Currency            *string                   `json:"currency,omitempty"`
	Average             *Decimal                  `json:"average,omitempty"`
	MetricChangePercent *float64                  `json:"metricChangePercent,omitempty"`
	TargetMin           *Decimal                  `json:"targetMin,omitempty"`
	TargetMax           *Decimal                  `json:"targetMax,omitempty"`
	TargetState         *string                   `json:"targetState,omitempty"`
	Series              []CostReportUnitCostPoint `json:"series"`
}

// CostReportUnitCostPoint is one period's metric amount and calculated Value: the cost or usage per
// unit, the margin as a fraction (0.4 for 40%) or the metric's amount. Either is nil where the metric
// has no amount, and the value also where a ratio has no divisor. UnitCost is the same figure for
// UnitCostPerUnit on the cost measure, and nil for every other calculation and measure.
type CostReportUnitCostPoint struct {
	Date         string   `json:"date,omitempty"`
	MetricAmount *Decimal `json:"metricAmount,omitempty"`
	UnitCost     *Decimal `json:"unitCost,omitempty"`
	Value        *Decimal `json:"value,omitempty"`
	// Hour is the UTC hour the period starts at, on Date, for a preview binned by hour; nil otherwise.
	Hour *time.Time `json:"hour,omitempty"`
}

// CostReportSummary is the report's total over its window and its change against the window
// before, in the report's measure.
type CostReportSummary struct {
	TotalCost          *Decimal              `json:"totalCost,omitempty"`
	PreviousPeriodCost *Decimal              `json:"previousPeriodCost,omitempty"`
	ChangePercent      *float64              `json:"changePercent,omitempty"`
	Currency           *string               `json:"currency,omitempty"`
	Presentation       *CurrencyPresentation `json:"presentation,omitempty"`
	Measure            string                `json:"measure,omitempty"`
	// CountOf is what a MeasureCount read counted the distinct values of; nil for resources.
	CountOf      *Grouping      `json:"countOf,omitempty"`
	TotalsByUnit []UnitQuantity `json:"totalsByUnit,omitempty"`
	// ComparedThrough is the settled day PreviousPeriodCost and ChangePercent compare through when
	// the window runs past it, as on CostSummary; nil when both are compared whole.
	ComparedThrough *string `json:"comparedThrough,omitempty"`
	// ComparedCost is the window's total through ComparedThrough, the side ChangePercent compares
	// with PreviousPeriodCost; nil when both are compared whole, where TotalCost is that side.
	ComparedCost *Decimal `json:"comparedCost,omitempty"`
	// PreviousComparedThrough is the last day of the comparison window PreviousPeriodCost covers,
	// as many days from its start as the window has through ComparedThrough; nil when both are
	// compared whole or the window has no settled day yet.
	PreviousComparedThrough *string `json:"previousComparedThrough,omitempty"`
	// TotalEstimatedCost is the window's unbilled-day estimates, every breakdown group's
	// EstimatedCost summed, which TotalCost and every other figure leave out. Nil unless the read
	// set IncludeEstimates, when no source in the window has a day to estimate, when TotalCost is
	// nil, and when, with the workspace's conversion off, an estimate is in a currency other than
	// TotalCost's, since a billing currency is never summed into another's figure.
	TotalEstimatedCost *Decimal `json:"totalEstimatedCost,omitempty"`
}

// UnitQuantity is a usage total in one unit.
type UnitQuantity struct {
	Unit     string  `json:"unit"`
	Quantity float64 `json:"quantity"`
}

// CostReportPeriod is one period of the report's series, split by its groups.
type CostReportPeriod struct {
	Date string `json:"date,omitempty"`
	// Hour is the UTC hour the period starts at, on Date, for a preview binned by hour; nil otherwise.
	Hour   *time.Time        `json:"hour,omitempty"`
	Groups []CostReportGroup `json:"groups"`
}

// CostReportGroup is one group's amount in one period. Keys hold one value per grouping slot,
// outermost first; IsOther marks the group that folds the rest together.
type CostReportGroup struct {
	Keys     []string `json:"keys"`
	Currency *string  `json:"currency,omitempty"`
	IsOther  bool     `json:"isOther,omitempty"`
	// Cost is the group's billed cost; a group of unbilled-day estimates alone reads 0.
	Cost Decimal `json:"cost"`
	// EstimatedCost is the group's unbilled-day estimate, which Cost leaves out: each source billed
	// by the month carries its last billed month's cost per day onto each later day up to yesterday.
	// 0 where nothing is estimated; nil unless the read set IncludeEstimates, and when no source in
	// the window has a day to estimate.
	EstimatedCost *Decimal `json:"estimatedCost,omitempty"`
	Unit          *string  `json:"unit,omitempty"`
}

// CostReportBreakdown is one group's amount over the whole window and its share of the total.
type CostReportBreakdown struct {
	Keys     []string `json:"keys"`
	Currency *string  `json:"currency,omitempty"`
	IsOther  bool     `json:"isOther,omitempty"`
	// Cost is the group's billed cost; a group of unbilled-day estimates alone reads 0.
	Cost Decimal `json:"cost"`
	// EstimatedCost is as on CostReportGroup, over the window; Cost, Percent and every comparison
	// figure leave it out. With it, the groups rank by billed and estimated cost together, so the
	// top groups can differ from a read without it.
	EstimatedCost *Decimal `json:"estimatedCost,omitempty"`
	Percent       float64  `json:"percent"`
	Unit          *string  `json:"unit,omitempty"`
	// PreviousCost is this group's part of the summary's PreviousPeriodCost, over the same days, 0
	// where it had none; the Other row's is every other group's, and an Other row of no cost carries
	// what only the comparison window had. Nil where the summary has no previous cost.
	PreviousCost *Decimal `json:"previousCost,omitempty"`
	// ComparedCost is this group's part of the summary's ComparedCost; nil when the windows are
	// compared whole, where Cost is that side.
	ComparedCost *Decimal `json:"comparedCost,omitempty"`
	// ChangePercent is ComparedCost, or Cost when compared whole, against PreviousCost; nil where
	// PreviousCost is zero or not compared.
	ChangePercent *float64 `json:"changePercent,omitempty"`
	// UnitPrice is a usage report's price of one Unit: the cost of this group's rows over their
	// quantity, in the summary's Currency, to 12 decimals (times 1,000,000 for a price per million
	// tokens). Nil under every other measure, where the group's cost is in more than one currency
	// or not all of it converts, and where it has no positive quantity.
	UnitPrice *float64 `json:"unitPrice,omitempty"`
}

// CostReportComparison is the window the report's own is compared with, day by day, when the report
// compares to the last period: its fixed comparison window, the window before its own, or, when
// SamePeriodLastYear says so, the same days a year earlier.
type CostReportComparison struct {
	StartDate          string                      `json:"startDate,omitempty"`
	EndDate            string                      `json:"endDate,omitempty"`
	Series             []CostReportComparisonPoint `json:"series"`
	SamePeriodLastYear bool                        `json:"samePeriodLastYear"`
}

// CostReportComparisonPoint pairs a day of the window with the day it is compared to.
type CostReportComparisonPoint struct {
	Date         string  `json:"date,omitempty"`
	PreviousDate string  `json:"previousDate,omitempty"`
	Cost         Decimal `json:"cost"`
	// Hour and PreviousHour are the UTC hours paired, for a preview binned by hour; nil otherwise.
	Hour         *time.Time `json:"hour,omitempty"`
	PreviousHour *time.Time `json:"previousHour,omitempty"`
}

// CostReportDataOptions are the options of GetCostReportData; a nil one reads billed cost alone.
type CostReportDataOptions struct {
	// IncludeEstimates true adds the unbilled-day estimates of each source billed by the month: its
	// last billed month's cost per day, carried onto each later day up to yesterday until the next
	// bill replaces them. They are read apart, as each group's EstimatedCost and the summary's
	// TotalEstimatedCost, and every other figure stays billed, but the groups then rank by billed and
	// estimated cost together and the forecast counts the estimates as cost so far. The report's
	// own CostReportSettings.IncludeEstimates does not decide it. Nil or false reads billed alone.
	IncludeEstimates *bool
}

// setIncludeEstimates sends includeEstimates only when it was set.
func setIncludeEstimates(req *http.Request, include *bool) {
	if include == nil {
		return
	}
	q := req.URL.Query()
	q.Set("includeEstimates", strconv.FormatBool(*include))
	req.URL.RawQuery = q.Encode()
}

// GetCostReportData returns the numbers a saved report shows, computed now, billed only.
func (c *Client) GetCostReportData(ctx context.Context, workspaceID, reportID string) (*CostReportData, error) {
	return c.GetCostReportDataWithOptions(ctx, workspaceID, reportID, nil)
}

// GetCostReportDataWithOptions is GetCostReportData with its options; opts may be nil, which reads
// billed only. A method of its own keeps GetCostReportData's published signature.
func (c *Client) GetCostReportDataWithOptions(
	ctx context.Context, workspaceID, reportID string, opts *CostReportDataOptions,
) (*CostReportData, error) {
	path := "/v1/cost-reports/" + url.PathEscape(reportID) + "/data"
	req, err := c.newWorkspaceRequest(ctx, http.MethodGet, path, workspaceID, nil)
	if err != nil {
		return nil, err
	}
	if opts != nil {
		setIncludeEstimates(req, opts.IncludeEstimates)
	}

	var data CostReportData
	if err := c.do(req, &data); err != nil {
		return nil, err
	}
	return &data, nil
}

// CostReportSQLDialects are the engines GetCostReportSQL writes for.
var CostReportSQLDialects = []string{"bigquery", "snowflake", "athena", "duckdb", "clickhouse"}

// CostReportSQL is the SQL behind a saved report over the bucket export's FOCUS columns, reading
// FROM focus_costs, the table to replace with the warehouse table over the export. SQL is nil when
// the report uses a setting the export cannot express; Unsupported names each, with its reason.
type CostReportSQL struct {
	Dialect     string                 `json:"dialect"`
	SQL         *string                `json:"sql"`
	Unsupported []CostReportSQLRefusal `json:"unsupported"`
}

// CostReportSQLRefusal is one report setting the export cannot express, such as groupBy.segment.
type CostReportSQLRefusal struct {
	Setting string `json:"setting"`
	Reason  string `json:"reason"`
}

// GetCostReportSQL returns the SQL behind a saved report in one engine's syntax (see
// CostReportSQLDialects), for the window the report's data read resolves today.
func (c *Client) GetCostReportSQL(ctx context.Context, workspaceID, reportID, dialect string) (*CostReportSQL, error) {
	path := "/v1/cost-reports/" + url.PathEscape(reportID) + "/sql"
	req, err := c.newWorkspaceRequest(ctx, http.MethodGet, path, workspaceID, nil)
	if err != nil {
		return nil, err
	}
	q := req.URL.Query()
	q.Set("dialect", dialect)
	req.URL.RawQuery = q.Encode()

	var sql CostReportSQL
	if err := c.do(req, &sql); err != nil {
		return nil, err
	}
	return &sql, nil
}

// PreviewCostReportInput is a report definition to read without saving it: CreateCostReportInput's
// fields but its title, folder and chart axis, read as there, so a preview worth keeping is saved by
// a create with the same values. WorkspaceID falls back to the client's default workspace.
type PreviewCostReportInput struct {
	WorkspaceID  string                   `json:"workspaceId"`
	ChartType    *string                  `json:"chartType,omitempty"`
	DateBin      *string                  `json:"dateBin,omitempty"`
	DateInterval *string                  `json:"dateInterval,omitempty"`
	StartDate    *string                  `json:"startDate,omitempty"`
	EndDate      *string                  `json:"endDate,omitempty"`
	Filter       *string                  `json:"filter,omitempty"`
	Settings     *CostReportSettingsInput `json:"settings,omitempty"`
	GroupBy      []Grouping               `json:"groupBy,omitzero"`
	// SavedFilterID reads the definition through one of the workspace's saved filters, as a report
	// saved with it is read.
	SavedFilterID *string `json:"savedFilterId,omitempty"`
	// IncludeEstimates is CostReportDataOptions.IncludeEstimates, sent as a query parameter rather
	// than in the definition; Settings.IncludeEstimates does not decide it.
	IncludeEstimates *bool `json:"-"`
}

// PreviewCostReport returns the numbers a report with this definition would show, computed now and
// stored nowhere: what GetCostReportData answers for the report CreateCostReport saves from the same
// fields, and a definition the create refuses is refused the same way. It needs viewCosts, and
// viewCostReports too for a definition that charts a business metric. A preview is a POST without
// an Idempotency-Key, so the client resends it after a rate limit only, never after a server error.
func (c *Client) PreviewCostReport(ctx context.Context, input *PreviewCostReportInput) (*CostReportData, error) {
	body := *input
	var err error
	if body.WorkspaceID, err = c.requireWorkspace(body.WorkspaceID); err != nil {
		return nil, err
	}
	req, err := c.newRequest(ctx, http.MethodPost, "/v1/cost-reports/preview", &body)
	if err != nil {
		return nil, err
	}
	setIncludeEstimates(req, input.IncludeEstimates)

	var data CostReportData
	if err := c.do(req, &data); err != nil {
		return nil, err
	}
	return &data, nil
}

// CreateCostReport creates a saved cost report and returns it as stored.
func (c *Client) CreateCostReport(ctx context.Context, input *CreateCostReportInput) (*CostReport, error) {
	body := *input
	var err error
	if body.WorkspaceID, err = c.requireWorkspace(body.WorkspaceID); err != nil {
		return nil, err
	}
	req, err := c.newCreateRequest(ctx, "/v1/cost-reports", &body)
	if err != nil {
		return nil, err
	}

	var created createdRef
	if err := c.do(req, &created); err != nil {
		return nil, err
	}
	return readCreated(created.ID, func() (*CostReport, error) {
		return c.GetCostReport(ctx, body.WorkspaceID, created.ID)
	})
}

// UpdateCostReport changes a saved cost report's definition.
func (c *Client) UpdateCostReport(
	ctx context.Context, workspaceID, reportID string, input *UpdateCostReportInput, opts ...RequestOption,
) (*CostReport, error) {
	req, err := c.newWorkspaceRequest(ctx, http.MethodPut, "/v1/cost-reports/"+url.PathEscape(reportID), workspaceID, input)
	if err != nil {
		return nil, err
	}
	applyOptions(req, opts)

	var report CostReport
	if err := c.do(req, &report); err != nil {
		return nil, err
	}
	return &report, nil
}

// DeleteCostReport removes a saved cost report.
func (c *Client) DeleteCostReport(ctx context.Context, workspaceID, reportID string, opts ...RequestOption) error {
	req, err := c.newWorkspaceRequest(ctx, http.MethodDelete, "/v1/cost-reports/"+url.PathEscape(reportID), workspaceID, nil)
	if err != nil {
		return err
	}
	applyOptions(req, opts)
	return c.do(req, nil)
}

// CostReportMonthSnapshotSummary is one month a saved report recorded. On its workspace's record
// day (Workspace.RecordDay) each saved report keeps a copy of the previous month; the live figures
// keep following the providers' corrections and the record never changes.
type CostReportMonthSnapshotSummary struct {
	// Month is the month, yyyy-MM.
	Month      string    `json:"month"`
	RecordedAt time.Time `json:"recordedAt"`
	// Total is nil when the report named no single currency for the month.
	Total    *Decimal `json:"total,omitempty"`
	Currency *string  `json:"currency,omitempty"`
}

// CostReportMonthSnapshot is one recorded month: what the report read on the record day, the
// connections whose collector still re-reads it, and what has moved the live month since.
type CostReportMonthSnapshot struct {
	Month           string                       `json:"month"`
	RecordedAt      time.Time                    `json:"recordedAt"`
	Total           *Decimal                     `json:"total,omitempty"`
	Currency        *string                      `json:"currency,omitempty"`
	ConversionNotes []string                     `json:"conversionNotes"`
	Rows            []CostReportMonthSnapshotRow `json:"rows"`
	StillReread     []CostReportMonthStillReread `json:"stillReread"`
	MovedBy         CostReportMonthSnapshotMoves `json:"movedBy"`
}

// CostReportMonthSnapshotRow is one group of the recorded breakdown, or the rest past the report's
// group limit (IsOther, with no keys).
type CostReportMonthSnapshotRow struct {
	Keys     []string `json:"keys"`
	Currency *string  `json:"currency,omitempty"`
	IsOther  bool     `json:"isOther"`
	Cost     Decimal  `json:"cost"`
	Unit     *string  `json:"unit,omitempty"`
}

// CostReportMonthStillReread is a connection whose collector re-reads the month through
// ReReadThrough (yyyy-MM-dd), so the live month may still move by routine until then.
type CostReportMonthStillReread struct {
	ProviderID    string `json:"providerId"`
	Name          string `json:"name"`
	ReReadThrough string `json:"reReadThrough"`
}

// CostReportMonthSnapshotMoves is what changed the live month after it was recorded.
type CostReportMonthSnapshotMoves struct {
	// Restated names the connections whose provider restated the month after the record.
	Restated []CostReportMonthRestatement `json:"restated"`
	// Rules names the allocation rules, segments and virtual tags created, changed or deleted after
	// it; each restates past months when a report is read.
	Rules []CostReportMonthRuleChange `json:"rules"`
	// DefinitionChanged is true when the report's filter, groupings or settings were edited since.
	DefinitionChanged bool `json:"definitionChanged"`
}

// CostReportMonthRestatement is a connection's latest restatement of the month.
type CostReportMonthRestatement struct {
	ProviderID string    `json:"providerId"`
	Name       string    `json:"name"`
	RestatedAt time.Time `json:"restatedAt"`
}

// CostReportMonthRuleChange is a rule's latest change; Kind is AllocationRule, Segment or VirtualTag.
type CostReportMonthRuleChange struct {
	Kind      string    `json:"kind"`
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	ChangedAt time.Time `json:"changedAt"`
	Deleted   bool      `json:"deleted"`
}

// ListCostReportMonthSnapshots lists every month a saved report recorded within the plan's
// history, newest first, walking every page.
func (c *Client) ListCostReportMonthSnapshots(ctx context.Context, workspaceID, reportID string) ([]CostReportMonthSnapshotSummary, error) {
	return listAll(maxPageSize, func(p *PageOptions) (*ListResponse[CostReportMonthSnapshotSummary], error) {
		return c.ListCostReportMonthSnapshotsPage(ctx, workspaceID, reportID, p)
	})
}

// ListCostReportMonthSnapshotsPage returns one page of the months a saved report recorded, newest
// first, with the links naming the next; nil page reads the API's first page at its default size.
func (c *Client) ListCostReportMonthSnapshotsPage(ctx context.Context, workspaceID, reportID string, page *PageOptions) (*ListResponse[CostReportMonthSnapshotSummary], error) {
	req, err := c.newWorkspaceRequest(ctx, http.MethodGet, "/v1/cost-reports/"+url.PathEscape(reportID)+"/month-snapshots", workspaceID, nil)
	if err != nil {
		return nil, err
	}
	page.apply(req)

	var resp ListResponse[CostReportMonthSnapshotSummary]
	if err := c.do(req, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

// GetCostReportMonthSnapshot reads one month (yyyy-MM) a saved report recorded, with what has moved
// the live month since. A month not recorded, or before the plan's history, is a not-found error.
func (c *Client) GetCostReportMonthSnapshot(ctx context.Context, workspaceID, reportID, month string) (*CostReportMonthSnapshot, error) {
	req, err := c.newWorkspaceRequest(ctx, http.MethodGet,
		"/v1/cost-reports/"+url.PathEscape(reportID)+"/month-snapshots/"+url.PathEscape(month), workspaceID, nil)
	if err != nil {
		return nil, err
	}

	var snapshot CostReportMonthSnapshot
	if err := c.do(req, &snapshot); err != nil {
		return nil, err
	}
	return &snapshot, nil
}

package costfluent

import (
	"context"
	"net/http"
	"strconv"
)

// CostChangeDimension is what a cost change is decomposed by, spelled as the Public API sends and
// accepts it. A new dimension may appear, so a client should tolerate one it does not list.
// TestCostChangeDimensionsMatchTheContract holds this list to the API's declared values.
type CostChangeDimension string

const (
	CostChangeDimensionService  CostChangeDimension = "service"
	CostChangeDimensionResource CostChangeDimension = "resource"
	CostChangeDimensionAccount  CostChangeDimension = "account"
	CostChangeDimensionOwner    CostChangeDimension = "owner"
)

// CostChangeDimensions returns every dimension the Public API declares, in the contract's order.
func CostChangeDimensions() []CostChangeDimension {
	return []CostChangeDimension{
		CostChangeDimensionService,
		CostChangeDimensionResource,
		CostChangeDimensionAccount,
		CostChangeDimensionOwner,
	}
}

// CostChangeKind is how one component of a cost change moved, spelled as the Public API sends it.
// A new kind may appear, so a client should tolerate one it does not list.
// TestCostChangeKindsMatchTheContract holds this list to the API's declared values.
type CostChangeKind string

const (
	CostChangeKindAdded     CostChangeKind = "added"
	CostChangeKindRemoved   CostChangeKind = "removed"
	CostChangeKindIncreased CostChangeKind = "increased"
	CostChangeKindDecreased CostChangeKind = "decreased"
	CostChangeKindUnchanged CostChangeKind = "unchanged"
)

// CostChangeKinds returns every kind the Public API declares, in the contract's order.
func CostChangeKinds() []CostChangeKind {
	return []CostChangeKind{
		CostChangeKindAdded,
		CostChangeKindRemoved,
		CostChangeKindIncreased,
		CostChangeKindDecreased,
		CostChangeKindUnchanged,
	}
}

// CostChangeOptions narrow a cost change. An empty Dimension keeps the API's, by service; a nil
// TopN ranks the API's ten components, and zero ranks none, so the whole change is the residual.
type CostChangeOptions struct {
	Dimension CostChangeDimension
	TopN      *int
}

// CostChange is what changed in one calendar month against the same-length period before it,
// decomposed by one dimension and ranked, per billing currency. Every figure is a subtraction the
// reader can redo: a currency's components and its residual add up to its total change. Days are
// YYYY-MM-DD; each period starts on its Start and ends the day before its EndExclusive. CostBasis is
// the cost column compared, such as ActualCost.
type CostChange struct {
	WorkspaceID          string               `json:"workspaceId"`
	Dimension            CostChangeDimension  `json:"dimension"`
	Month                string               `json:"month"`
	CurrentStart         string               `json:"currentStart"`
	CurrentEndExclusive  string               `json:"currentEndExclusive"`
	PreviousStart        string               `json:"previousStart"`
	PreviousEndExclusive string               `json:"previousEndExclusive"`
	CostBasis            string               `json:"costBasis"`
	Currencies           []CostChangeCurrency `json:"currencies"`
}

// CostChangeCurrency is one billing currency's change; its amounts are never converted. Residual is
// the change of the ResidualComponentCount components past the ranked ones.
type CostChangeCurrency struct {
	BillingCurrency        string                `json:"billingCurrency"`
	CurrentTotal           Decimal               `json:"currentTotal"`
	PreviousTotal          Decimal               `json:"previousTotal"`
	TotalChange            Decimal               `json:"totalChange"`
	Residual               Decimal               `json:"residual"`
	ResidualComponentCount int                   `json:"residualComponentCount"`
	Components             []CostChangeComponent `json:"components"`
}

// CostChangeComponent is one ranked service, resource, account id or owner, as the cost filter names
// it. StartDay, the first day with cost in the month, and RunRate are set for an added component
// only.
type CostChangeComponent struct {
	Value        string         `json:"value"`
	CurrentCost  Decimal        `json:"currentCost"`
	PreviousCost Decimal        `json:"previousCost"`
	Change       Decimal        `json:"change"`
	Kind         CostChangeKind `json:"kind"`
	StartDay     *string        `json:"startDay,omitempty"`
	RunRate      *CostRunRate   `json:"runRate,omitempty"`
}

// CostRunRate is what an added component costs over a whole period at the rate it has run. The
// range is the spread of the observed days, not a confidence.
type CostRunRate struct {
	ProjectedPeriodCost Decimal `json:"projectedPeriodCost"`
	LowerBound          Decimal `json:"lowerBound"`
	UpperBound          Decimal `json:"upperBound"`
	ObservedDays        int     `json:"observedDays"`
	PeriodDays          int     `json:"periodDays"`
	Method              string  `json:"method"`
}

// GetCostChange explains one calendar month's cost, month as YYYY-MM in UTC, against the period
// before it. It is part of change investigation: a plan without it is refused with a 422 APIError
// whose Code is plan_upgrade_required.
func (c *Client) GetCostChange(ctx context.Context, workspaceID, month string, opts *CostChangeOptions) (*CostChange, error) {
	req, err := c.newWorkspaceRequest(ctx, http.MethodGet, "/v1/costs/change", workspaceID, nil)
	if err != nil {
		return nil, err
	}

	q := req.URL.Query()
	q.Set("month", month)
	if opts != nil {
		setIf(q, "dimension", string(opts.Dimension))
		if opts.TopN != nil {
			q.Set("topN", strconv.Itoa(*opts.TopN))
		}
	}
	req.URL.RawQuery = q.Encode()

	var change CostChange
	if err := c.do(req, &change); err != nil {
		return nil, err
	}
	return &change, nil
}

// CostMoversOptions choose the window movers are read over. DateInterval names it as a saved report
// does, such as last30Days, the API's default when empty; StartDate and EndDate, YYYY-MM-DD, are
// sent only with "custom", which needs both. Limit is the movers named per dimension; zero keeps the
// API's five.
type CostMoversOptions struct {
	DateInterval string
	StartDate    string
	EndDate      string
	Limit        int
}

// CostMovers are a window's largest cost increases against the same-length window before it, by
// service and by account id, largest first. Both windows are inclusive, YYYY-MM-DD, and end on the
// settled day. Currency is nil when conversion is off and the windows mix currencies, which names no
// mover; Unconverted is the spend no rate converts into it, which moved no mover. HistoryFloor is
// set when the plan's history withheld the comparison and so every mover.
type CostMovers struct {
	CurrentStart  string           `json:"currentStart"`
	CurrentEnd    string           `json:"currentEnd"`
	PreviousStart string           `json:"previousStart"`
	PreviousEnd   string           `json:"previousEnd"`
	Currency      *string          `json:"currency,omitempty"`
	Services      []CostMover      `json:"services"`
	Accounts      []CostMover      `json:"accounts"`
	HistoryFloor  *string          `json:"historyFloor,omitempty"`
	Unconverted   []CurrencyAmount `json:"unconverted"`
}

// CostMover is one service or account id's cost in both windows. ChangePercent is nil when it had
// no cost in the window before, never zero.
type CostMover struct {
	Value         string   `json:"value"`
	CurrentCost   Decimal  `json:"currentCost"`
	PreviousCost  Decimal  `json:"previousCost"`
	Change        Decimal  `json:"change"`
	ChangePercent *float64 `json:"changePercent,omitempty"`
}

// ListCostMovers reads the largest cost increases of a window, as the console's overview shows them.
// It is part of change investigation: a plan without it is refused as GetCostChange is.
func (c *Client) ListCostMovers(ctx context.Context, workspaceID string, opts *CostMoversOptions) (*CostMovers, error) {
	req, err := c.newWorkspaceRequest(ctx, http.MethodGet, "/v1/costs/change/movers", workspaceID, nil)
	if err != nil {
		return nil, err
	}

	if opts != nil {
		q := req.URL.Query()
		setIf(q, "dateInterval", opts.DateInterval)
		setIf(q, "startDate", opts.StartDate)
		setIf(q, "endDate", opts.EndDate)
		if opts.Limit > 0 {
			q.Set("limit", strconv.Itoa(opts.Limit))
		}
		req.URL.RawQuery = q.Encode()
	}

	var movers CostMovers
	if err := c.do(req, &movers); err != nil {
		return nil, err
	}
	return &movers, nil
}

// CostChangeTreeParams choose a change tree's report and options. Name a saved report with
// CostReportID, which is read as saved, so none of the definition's fields (the dates, Compare,
// the comparison dates, Filter and the money switches) is sent beside it; otherwise StartDate and
// EndDate, YYYY-MM-DD, are required. GroupBy holds one to three slots as QueryCostData takes them
// ("serviceName", "tag:team"). Compare is "previousPeriod", the API's default when empty, or
// "samePeriodLastYear"; both comparison dates set a fixed window instead. Limit is 5 to 50, zero
// keeping the API's ten; MinAmount and MinPercent are decimal strings, empty for none. Direction
// is "both" (the default), "increases" or "decreases"; Layout "tree" (the default) or "table".
type CostChangeTreeParams struct {
	// WorkspaceID falls back to the client's default workspace.
	WorkspaceID         string
	CostReportID        string
	StartDate           string
	EndDate             string
	Compare             string
	ComparisonStartDate string
	ComparisonEndDate   string
	Filter              string
	GroupBy             []string
	Limit               int
	MinAmount           Decimal
	MinPercent          Decimal
	Direction           string
	Layout              string
	IncludeCredits      *bool
	IncludeRefunds      *bool
	IncludeTax          *bool
	Amortize            *bool
}

// CostChangeTree is a report's change as risers and fallers: increases then decreases, each in
// preorder, a node followed by its kept children. The current and previous days are inclusive,
// YYYY-MM-DD, matched as the report's change compares them. Currency is nil when conversion is off
// and the windows mix currencies, which names no node; Unconverted is the spend no rate converts
// into it. HistoryFloor is set when the plan's history withheld a period and so every node;
// Truncated when the read reached its 5,000-row cap, so the deepest level can lack a small child.
type CostChangeTree struct {
	WorkspaceID   string               `json:"workspaceId"`
	CurrentStart  string               `json:"currentStart"`
	CurrentEnd    string               `json:"currentEnd"`
	PreviousStart string               `json:"previousStart"`
	PreviousEnd   string               `json:"previousEnd"`
	Currency      *string              `json:"currency,omitempty"`
	Nodes         []CostChangeTreeNode `json:"nodes"`
	Unconverted   []CurrencyAmount     `json:"unconverted"`
	HistoryFloor  *string              `json:"historyFloor,omitempty"`
	Truncated     bool                 `json:"truncated"`
}

// CostChangeTreeNode is one value at one level: Path holds one step per level down to Depth, in
// the grouping's order. ChangePercent is nil when the value had no cost before, never zero.
type CostChangeTreeNode struct {
	Direction     string               `json:"direction"`
	Depth         int                  `json:"depth"`
	Path          []CostChangeTreeStep `json:"path"`
	Cost          Decimal              `json:"cost"`
	PreviousCost  Decimal              `json:"previousCost"`
	Change        Decimal              `json:"change"`
	ChangePercent *float64             `json:"changePercent,omitempty"`
}

// CostChangeTreeStep is a level's slot, keyed as a cost data row's dimensions ("ServiceName",
// "Tag:team"), its value, and what the bill or a connection names the value, where one does.
type CostChangeTreeStep struct {
	Dimension string  `json:"dimension"`
	Value     string  `json:"value"`
	Name      *string `json:"name,omitempty"`
}

// GetCostChangeTree reads a report's change tree, as the console's report page shows it. It is
// part of change investigation: a plan without it is refused as GetCostChange is.
func (c *Client) GetCostChangeTree(ctx context.Context, params CostChangeTreeParams) (*CostChangeTree, error) {
	req, err := c.newWorkspaceRequest(ctx, http.MethodGet, "/v1/costs/change-tree", params.WorkspaceID, nil)
	if err != nil {
		return nil, err
	}

	q := req.URL.Query()
	setIf(q, "costReportId", params.CostReportID)
	setIf(q, "startDate", params.StartDate)
	setIf(q, "endDate", params.EndDate)
	setIf(q, "compare", params.Compare)
	setIf(q, "comparisonStartDate", params.ComparisonStartDate)
	setIf(q, "comparisonEndDate", params.ComparisonEndDate)
	setIf(q, "filter", params.Filter)
	for _, slot := range params.GroupBy {
		q.Add("groupBy", slot)
	}
	if params.Limit > 0 {
		q.Set("limit", strconv.Itoa(params.Limit))
	}
	setIf(q, "minAmount", string(params.MinAmount))
	setIf(q, "minPercent", string(params.MinPercent))
	setIf(q, "direction", params.Direction)
	setIf(q, "layout", params.Layout)
	for key, v := range map[string]*bool{
		"includeCredits": params.IncludeCredits,
		"includeRefunds": params.IncludeRefunds,
		"includeTax":     params.IncludeTax,
		"amortize":       params.Amortize,
	} {
		if v != nil {
			q.Set(key, strconv.FormatBool(*v))
		}
	}
	req.URL.RawQuery = q.Encode()

	var tree CostChangeTree
	if err := c.do(req, &tree); err != nil {
		return nil, err
	}
	return &tree, nil
}

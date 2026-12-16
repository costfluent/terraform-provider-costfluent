package costfluent

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"time"
)

// Segment CRUD lives in segments.go: allocation rules claim cost for segments,
// and there is one allocation vocabulary rather than two names for the same row.

// AllocationRule maps a slice of provider cost to a typed segment.
//
// Filter is the cost filter JSON document, the same form a cost report's filter comes back in. The
// API refuses a rule filter that constrains nothing or reads a virtual tag.
type AllocationRule struct {
	ID          string     `json:"id"`
	Name        string     `json:"name"`
	Priority    int        `json:"priority"`
	Filter      string     `json:"filter"`
	CostKind    string     `json:"costKind"`
	SegmentID   string     `json:"segmentId"`
	SegmentName *string    `json:"segmentName,omitempty"`
	CostCentre  *string    `json:"costCentre,omitempty"`
	IsEnabled   bool       `json:"isEnabled"`
	CreatedAt   time.Time  `json:"createdAt"`
	UpdatedAt   *time.Time `json:"updatedAt,omitempty"`
	// ETag is the stored version a create or an update answered, to send back with IfMatch. Empty
	// from a list, which carries no versions, and there is no single read.
	ETag string `json:"-"`
}

func (r *AllocationRule) setETag(etag string) { r.ETag = etag }

// CreateAllocationRuleInput creates one ordered rule.
type CreateAllocationRuleInput struct {
	WorkspaceID string `json:"workspaceId"`
	Name        string `json:"name"`

	// Priority orders the set; lower wins. Ties break by creation time, so the order is total and
	// stable. Gaps are deliberate — inserting a rule ahead of another needs no renumbering.
	Priority int `json:"priority"`

	// Filter is CQL text, such as costs.service = 'AmazonEC2' AND costs.region = 'eu-central-1',
	// or the cost filter JSON document. The rule always reads back as the JSON document.
	Filter    string `json:"filter"`
	SegmentID string `json:"segmentId"`
	IsEnabled bool   `json:"isEnabled"`
}

// UpdateAllocationRuleInput replaces a rule's definition in one edit.
type UpdateAllocationRuleInput struct {
	Name      string `json:"name"`
	Priority  int    `json:"priority"`
	Filter    string `json:"filter"`
	SegmentID string `json:"segmentId"`
	IsEnabled bool   `json:"isEnabled"`
}

// ReorderAllocationRulesInput applies a whole ordering at once.
//
// Every rule in the workspace, exactly once. A partial ordering would leave the omitted rules at
// whatever priority they had, which is an order nobody declared.
type ReorderAllocationRulesInput struct {
	WorkspaceID string   `json:"workspaceId"`
	RuleIDs     []string `json:"ruleIds"`
}

// ListAllocationRules returns the rule set in compiled precedence order.
//
// The order is the meaning of the set, so this is also the export: a customer keeping their mapping
// in version control gets the same sequence the query engine evaluates.
func (c *Client) ListAllocationRules(ctx context.Context, workspaceID string) ([]AllocationRule, error) {
	return listWorkspace[AllocationRule](c, ctx, "/v1/allocation/rules", workspaceID)
}

// ListAllocationRulesPage returns one page of the rule set in compiled precedence order, with the
// links naming the next.
func (c *Client) ListAllocationRulesPage(ctx context.Context, workspaceID string, page *PageOptions) (*ListResponse[AllocationRule], error) {
	return listWorkspacePage[AllocationRule](c, ctx, "/v1/allocation/rules", workspaceID, page)
}

// CreateAllocationRule creates one rule.
func (c *Client) CreateAllocationRule(
	ctx context.Context, input *CreateAllocationRuleInput,
) (*AllocationRule, error) {
	body := *input
	var err error
	if body.WorkspaceID, err = c.requireWorkspace(body.WorkspaceID); err != nil {
		return nil, err
	}
	req, err := c.newCreateRequest(ctx, "/v1/allocation/rules", &body)
	if err != nil {
		return nil, err
	}

	var rule AllocationRule
	if err := c.do(req, &rule); err != nil {
		return nil, err
	}
	return &rule, nil
}

// UpdateAllocationRule replaces a rule's definition.
func (c *Client) UpdateAllocationRule(
	ctx context.Context, workspaceID, ruleID string, input *UpdateAllocationRuleInput, opts ...RequestOption,
) (*AllocationRule, error) {
	req, err := c.newWorkspaceRequest(ctx, http.MethodPut, "/v1/allocation/rules/"+url.PathEscape(ruleID), workspaceID, input)
	if err != nil {
		return nil, err
	}
	applyOptions(req, opts)

	var rule AllocationRule
	if err := c.do(req, &rule); err != nil {
		return nil, err
	}
	return &rule, nil
}

// ReorderAllocationRules applies a whole ordering in one call.
func (c *Client) ReorderAllocationRules(
	ctx context.Context, input *ReorderAllocationRulesInput,
) ([]AllocationRule, error) {
	body := *input
	var err error
	if body.WorkspaceID, err = c.requireWorkspace(body.WorkspaceID); err != nil {
		return nil, err
	}
	req, err := c.newRequest(ctx, http.MethodPost, "/v1/allocation/rules/order", &body)
	if err != nil {
		return nil, err
	}

	var rules []AllocationRule
	if err := c.do(req, &rules); err != nil {
		return nil, err
	}
	return rules, nil
}

// DeleteAllocationRule removes a rule.
//
// Allocation is evaluated at query time, so this restates every past month immediately — which is
// the point, not a side effect.
func (c *Client) DeleteAllocationRule(ctx context.Context, workspaceID, ruleID string, opts ...RequestOption) error {
	req, err := c.newWorkspaceRequest(ctx, http.MethodDelete, "/v1/allocation/rules/"+url.PathEscape(ruleID), workspaceID, nil)
	if err != nil {
		return err
	}
	applyOptions(req, opts)
	return c.do(req, nil)
}

// AllocationCoverage is how much of a window the rule set claims, per billing currency. StartDate
// and EndDate are the window read, both days included.
type AllocationCoverage struct {
	StartDate  string                       `json:"startDate"`
	EndDate    string                       `json:"endDate"`
	CostBasis  string                       `json:"costBasis"`
	Currencies []AllocationCoverageCurrency `json:"currencies"`
}

// AllocationCoverageCurrency is one currency's allocation. Segments plus unallocated always sum to
// the total: a breakdown that does not conserve its own total is not a breakdown.
type AllocationCoverageCurrency struct {
	BillingCurrency         string  `json:"billingCurrency"`
	TotalCost               Decimal `json:"totalCost"`
	DirectCost              Decimal `json:"directCost"`
	SharedCost              Decimal `json:"sharedCost"`
	UndistributedSharedCost Decimal `json:"undistributedSharedCost"`
	UnallocatedCost         Decimal `json:"unallocatedCost"`
	UnallocatedRecordCount  int64   `json:"unallocatedRecordCount"`
	RecordCount             int64   `json:"recordCount"`

	// Coverage is nil when the window's total is zero. Coverage of nothing is undefined, not 100%.
	Coverage *float64                    `json:"coverage"`
	Segments []AllocationCoverageSegment `json:"segments"`

	// Pools are each shared segment's pool and how it was split, so every share and the rounding
	// residual read exactly.
	Pools []AllocationCoveragePool `json:"pools"`
}

// AllocationCoverageSegment is one segment's share of the window.
type AllocationCoverageSegment struct {
	SegmentID     string  `json:"segmentId"`
	Name          string  `json:"name"`
	CostCentre    string  `json:"costCentre"`
	DirectCost    Decimal `json:"directCost"`
	SharedCost    Decimal `json:"sharedCost"`
	AllocatedCost Decimal `json:"allocatedCost"`
	RecordCount   int64   `json:"recordCount"`
}

// AllocationCoveragePool is one shared segment's pool in one currency, and how it was split.
type AllocationCoveragePool struct {
	SegmentID string `json:"segmentId"`
	// Label is the shared segment's label; empty for the unlabelled one.
	Label string `json:"label"`
	// Method is one of the SegmentSplit constants.
	Method string `json:"method"`
	// Cost is what shared rules put in the pool.
	Cost Decimal `json:"cost"`
	// DistributedCost is what reached segments: Cost, or zero for a proportional pool with no
	// positive direct cost to weigh by, which stays unallocated.
	DistributedCost Decimal `json:"distributedCost"`
	// Residual is what the last share differs from its own exact share rounded to eight places: the
	// rounding the last share absorbs so the pool is conserved.
	Residual    Decimal `json:"residual"`
	RecordCount int64   `json:"recordCount"`
	// Shares are each segment's share, in split order; the last took the residual.
	Shares []AllocationCoverageShare `json:"shares"`
	// Undistributed is why a metric pool's Cost minus DistributedCost reached no segment; nil for
	// every other split method.
	Undistributed *AllocationCoverageUndistributed `json:"undistributed,omitempty"`
}

// AllocationCoverageUndistributed is a metric pool's undistributed cost by reason, the three
// summing to it exactly.
type AllocationCoverageUndistributed struct {
	// UnmappedLabels is usage whose labels no target takes.
	UnmappedLabels Decimal `json:"unmappedLabels"`
	// NoUsage is the rows whose group had no usage within reach, or that the split does not weigh.
	NoUsage Decimal `json:"noUsage"`
	// EmptyJoinValue is the rows with an empty value in a join field.
	EmptyJoinValue Decimal `json:"emptyJoinValue"`
	// GroupsWithoutUsage are the costliest groups with no usage within the window's reach, at most ten.
	GroupsWithoutUsage []AllocationCoverageGroupWithoutUsage `json:"groupsWithoutUsage"`
	// GroupsBeyondCap counts the groups beyond the 50 the split weighs that hold usage.
	GroupsBeyondCap int `json:"groupsBeyondCap"`
	// BeyondCapShare is their share of the metric's usage, 0 to 1.
	BeyondCapShare float64 `json:"beyondCapShare"`
}

// AllocationCoverageGroupWithoutUsage is one group of a joined metric pool with no usage within the
// window's reach.
type AllocationCoverageGroupWithoutUsage struct {
	// Values are its join values, in join key order.
	Values []string `json:"values"`
	// Cost is its pool cost in the window.
	Cost Decimal `json:"cost"`
	// BeyondCap tells whether its usage ranks beyond the 50 groups the split weighs; false when it
	// ranks within them with no usage within reach, or holds none at all.
	BeyondCap bool `json:"beyondCap"`
}

// AllocationCoverageShare is one segment's share of a pool.
type AllocationCoverageShare struct {
	SegmentID string  `json:"segmentId"`
	Share     Decimal `json:"share"`
}

// GetAllocationCoverage reads how much of a window the rule set claims.
//
// Dates are UTC calendar days in YYYY-MM-DD form, and both are included: endDate is the window's
// last day. A window covers at most 366 days. costBasis defaults to ActualCost.
func (c *Client) GetAllocationCoverage(
	ctx context.Context, workspaceID, startDate, endDate, costBasis string,
) (*AllocationCoverage, error) {
	if costBasis == "" {
		costBasis = "ActualCost"
	}

	path := fmt.Sprintf(
		"/v1/allocation/coverage?startDate=%s&endDate=%s&costBasis=%s",
		url.QueryEscape(startDate),
		url.QueryEscape(endDate),
		url.QueryEscape(costBasis))

	req, err := c.newWorkspaceRequest(ctx, http.MethodGet, path, workspaceID, nil)
	if err != nil {
		return nil, err
	}

	var coverage AllocationCoverage
	if err := c.do(req, &coverage); err != nil {
		return nil, err
	}
	return &coverage, nil
}

// PreviewAllocationRuleInput is a candidate rule and the window to try it over. StartDate and
// EndDate are calendar days in YYYY-MM-DD form, both included, at most 366 days apart. Filter is
// CQL text or the cost filter JSON document. Priority places the candidate among the saved rules
// (lower wins); nil takes the API's default, 100. WorkspaceID falls back to the client's default.
type PreviewAllocationRuleInput struct {
	WorkspaceID string `json:"workspaceId"`
	StartDate   string `json:"startDate"`
	EndDate     string `json:"endDate"`
	Filter      string `json:"filter"`
	SegmentID   string `json:"segmentId"`
	Priority    *int   `json:"priority,omitempty"`
}

// AllocationRulePreview is what a candidate rule would move in one billing currency: the cost and
// rows it would claim, coverage before and after, and each segment's allocation before and after,
// which says which segments it takes cost from. MatchedCost is what its filter matches whichever
// rule claims it, and ClaimedEarlier the earlier enabled rules that already claim part of that.
type AllocationRulePreview struct {
	BillingCurrency  string                       `json:"billingCurrency"`
	MovedCost        Decimal                      `json:"movedCost"`
	MovedRecordCount int64                        `json:"movedRecordCount"`
	CoverageBefore   float64                      `json:"coverageBefore"`
	CoverageAfter    float64                      `json:"coverageAfter"`
	SegmentChanges   []AllocationRuleSegmentDelta `json:"segmentChanges"`
	MatchedCost      Decimal                      `json:"matchedCost"`
	ClaimedEarlier   []AllocationRuleClaim        `json:"claimedEarlier"`
}

// AllocationRuleClaim is an earlier rule that claims part of what a candidate matches, and that part.
type AllocationRuleClaim struct {
	RuleID string  `json:"ruleId"`
	Name   string  `json:"name"`
	Cost   Decimal `json:"cost"`
}

// AllocationRuleSegmentDelta is one segment's allocation without and with the candidate rule.
type AllocationRuleSegmentDelta struct {
	Name            string  `json:"name"`
	CostCentre      string  `json:"costCentre"`
	AllocatedBefore Decimal `json:"allocatedBefore"`
	AllocatedAfter  Decimal `json:"allocatedAfter"`
	Delta           Decimal `json:"delta"`
}

// PreviewAllocationRule shows what a rule would move before it exists, one entry per billing
// currency, and saves nothing. It needs viewCostAllocation and viewCosts. A preview is a POST
// without an Idempotency-Key, so the client resends it after a rate limit only, never after a
// server error.
func (c *Client) PreviewAllocationRule(ctx context.Context, input *PreviewAllocationRuleInput) ([]AllocationRulePreview, error) {
	body := *input
	var err error
	if body.WorkspaceID, err = c.requireWorkspace(body.WorkspaceID); err != nil {
		return nil, err
	}
	req, err := c.newRequest(ctx, http.MethodPost, "/v1/allocation/rules/preview", &body)
	if err != nil {
		return nil, err
	}

	var preview []AllocationRulePreview
	if err := c.do(req, &preview); err != nil {
		return nil, err
	}
	return preview, nil
}

// TraceCostLineInput is one cost line typed by hand and what to trace it against. Row holds the
// line's dimensions, each optional. DraftVirtualTagID adds what that tag's saved draft would give,
// and CandidateRule asks whether an unsaved rule would claim the line. WorkspaceID falls back to
// the client's default.
type TraceCostLineInput struct {
	WorkspaceID       string              `json:"workspaceId"`
	Row               TraceCostLineRow    `json:"row"`
	DraftVirtualTagID string              `json:"draftVirtualTagId,omitempty"`
	CandidateRule     *TraceCandidateRule `json:"candidateRule,omitempty"`
}

// TraceCostLineRow is a typed cost line. ChargeDate is a calendar day in YYYY-MM-DD form; Tags is
// at most 50, each key once, and a Kubernetes cluster or namespace is typed in Cluster or
// Namespace, not as a tag. UsageUnit is the unit the line's usage is measured in, which a pool
// split by a usage metric matched on usage unit reads.
type TraceCostLineRow struct {
	Provider        ProviderKey        `json:"provider,omitempty"`
	BillingAccount  string             `json:"billingAccount,omitempty"`
	SubAccount      string             `json:"subAccount,omitempty"`
	ServiceName     string             `json:"serviceName,omitempty"`
	ServiceCategory string             `json:"serviceCategory,omitempty"`
	Region          string             `json:"region,omitempty"`
	ResourceGroup   string             `json:"resourceGroup,omitempty"`
	Cluster         string             `json:"cluster,omitempty"`
	Namespace       string             `json:"namespace,omitempty"`
	ChargeCategory  string             `json:"chargeCategory,omitempty"`
	ChargeDate      string             `json:"chargeDate,omitempty"`
	Tags            []TraceCostLineTag `json:"tags,omitempty"`
	UsageUnit       string             `json:"usageUnit,omitempty"`
}

// TraceCostLineTag is one tag on a typed cost line.
type TraceCostLineTag struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

// TraceCandidateRule is an unsaved allocation rule: its filter, the segment it gives a line to
// and its priority among the saved rules (lower wins).
type TraceCandidateRule struct {
	Filter    string `json:"filter"`
	SegmentID string `json:"segmentId"`
	Priority  int    `json:"priority"`
}

// CostLineTrace is what the workspace's virtual tags, allocation rules and lookup tables make of a
// typed line. Draft is set when a draft was named, and CandidateClaims when a candidate rule was.
type CostLineTrace struct {
	VirtualTags     []TracedVirtualTag   `json:"virtualTags"`
	Draft           *TracedVirtualTag    `json:"draft,omitempty"`
	Allocation      TracedAllocation     `json:"allocation"`
	CandidateClaims *bool                `json:"candidateClaims,omitempty"`
	Lookups         []TracedLookupColumn `json:"lookups"`
}

// TracedLookupColumn is one lookup table column's value for the line, the value a report grouped by
// that column reads, and what gave it: Source is tag (the line's own value of the column's preferred
// tag), entry, pattern or default. EntryKey, ValidFrom and ValidUntil name the table's entry in force
// for the line, else, for pattern, the pattern that applies (EntryKey is its expression), which a
// preferred tag still overrides; each is empty when none applies, and a day is empty when the entry
// or pattern is open on that side.
type TracedLookupColumn struct {
	LookupID   string `json:"lookupId"`
	LookupName string `json:"lookupName"`
	Column     string `json:"column"`
	Value      string `json:"value"`
	Source     string `json:"source"`
	EntryKey   string `json:"entryKey,omitempty"`
	ValidFrom  string `json:"validFrom,omitempty"`
	ValidUntil string `json:"validUntil,omitempty"`
}

// TracedVirtualTag is one virtual tag's value for the line and the branch that gave it: Source is
// collapsedKey (TagKey names the key read), rule (RuleIndex names the rule, from 0) or default.
// ValueMapped says the value map rewrote the value.
type TracedVirtualTag struct {
	VirtualTagID string `json:"virtualTagId"`
	Key          string `json:"key"`
	Value        string `json:"value"`
	Source       string `json:"source"`
	TagKey       string `json:"tagKey,omitempty"`
	RuleIndex    *int   `json:"ruleIndex,omitempty"`
	ValueMapped  bool   `json:"valueMapped"`
}

// TracedAllocation is the saved rule that claims the line and its segment; every field is empty
// when no rule claims it. MetricPool is set when the segment is a shared pool split by a business
// metric.
type TracedAllocation struct {
	RuleID        string            `json:"ruleId,omitempty"`
	RuleName      string            `json:"ruleName,omitempty"`
	SegmentID     string            `json:"segmentId,omitempty"`
	SegmentName   string            `json:"segmentName,omitempty"`
	SegmentShared *bool             `json:"segmentShared,omitempty"`
	MetricPool    *TracedMetricPool `json:"metricPool,omitempty"`
}

// TracedMetricPool is how a pool split by a business metric shares the line on its charge date.
// Group holds the line's values of the split's join keys, in their order, and is empty without join
// keys. WeighedBy is the day whose usage gave the shares, up to 31 days earlier. Shares holds each
// target's share, in the split's target order, and Unmapped the share no target takes. When the
// whole line stays undistributed, Shares is empty, Unmapped is 1 and Reason says why: emptyJoinValue,
// noUsage or beyondCap.
type TracedMetricPool struct {
	Group     []string            `json:"group"`
	WeighedBy string              `json:"weighedBy,omitempty"`
	Shares    []TracedMetricShare `json:"shares"`
	Unmapped  float64             `json:"unmapped"`
	Reason    string              `json:"reason,omitempty"`
}

// TracedMetricShare is one target segment's share of a traced line, 0 to 1.
type TracedMetricShare struct {
	SegmentID string  `json:"segmentId"`
	Share     float64 `json:"share"`
}

// TraceCostLine answers which virtual tag values, allocation rule and lookup column values a typed
// cost line gets, reading no cost and saving nothing. It needs viewCostAllocation, and manageTags too to trace a
// draft, viewCosts too to try a candidate rule. Naming a tag without a saved draft is a 409. Like a preview it is a POST without an Idempotency-Key, so the client resends it
// after a rate limit only.
func (c *Client) TraceCostLine(ctx context.Context, input *TraceCostLineInput) (*CostLineTrace, error) {
	body := *input
	var err error
	if body.WorkspaceID, err = c.requireWorkspace(body.WorkspaceID); err != nil {
		return nil, err
	}
	req, err := c.newRequest(ctx, http.MethodPost, "/v1/allocation/trace", &body)
	if err != nil {
		return nil, err
	}

	var trace CostLineTrace
	if err := c.do(req, &trace); err != nil {
		return nil, err
	}
	return &trace, nil
}

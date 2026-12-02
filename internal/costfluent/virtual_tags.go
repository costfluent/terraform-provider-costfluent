package costfluent

import (
	"context"
	"net/http"
	"net/url"
	"time"
)

// VirtualTagRule assigns Value to every cost row its Filter matches. Filter is the cost filter JSON
// document, the same form a cost report and a cost data query take.
type VirtualTagRule struct {
	Value  string `json:"value"`
	Filter string `json:"filter"`
}

// VirtualTagValueMapping reads each of Spellings, compared without case, as Value, whether a
// collapsed tag key or a rule gave it. A spelling belongs to one entry; the API stores spellings
// lowercased.
type VirtualTagValueMapping struct {
	Spellings []string `json:"spellings"`
	Value     string   `json:"value"`
}

// VirtualTag computes a tag value per cost row at query time: the first collapsed provider tag key
// the row carries, then the first rule whose filter matches, then the default, each read through
// the value map.
type VirtualTag struct {
	ID               string                   `json:"id"`
	Key              string                   `json:"key"`
	Description      *string                  `json:"description,omitempty"`
	DefaultValue     *string                  `json:"defaultValue,omitempty"`
	CollapsedTagKeys []string                 `json:"collapsedTagKeys"`
	Rules            []VirtualTagRule         `json:"rules"`
	ValueMap         []VirtualTagValueMapping `json:"valueMap"`
	CreatedAt        time.Time                `json:"createdAt"`
	UpdatedAt        *time.Time               `json:"updatedAt,omitempty"`
	// ETag is the stored version this response carried, to send back with IfMatch. Empty from a
	// list, which carries no versions.
	ETag string `json:"-"`
}

func (v *VirtualTag) setETag(etag string) { v.ETag = etag }

// VirtualTagsListResponse is the response for listing virtual tags
type VirtualTagsListResponse = ListResponse[VirtualTag]

// ListVirtualTags returns paginated virtual tags
func (c *Client) ListVirtualTags(ctx context.Context, workspaceID string, opts *PageOptions) (*VirtualTagsListResponse, error) {
	req, err := c.newWorkspaceRequest(ctx, http.MethodGet, "/v1/virtual-tags", workspaceID, nil)
	if err != nil {
		return nil, err
	}
	opts.apply(req)

	var resp VirtualTagsListResponse
	if err := c.do(req, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

// ListAllVirtualTags fetches all virtual tags across all pages
func (c *Client) ListAllVirtualTags(ctx context.Context, workspaceID string, pageSize int) ([]VirtualTag, error) {
	return listAll(pageSize, func(p *PageOptions) (*ListResponse[VirtualTag], error) {
		return c.ListVirtualTags(ctx, workspaceID, p)
	})
}

// GetVirtualTag returns a single virtual tag by ID
func (c *Client) GetVirtualTag(ctx context.Context, workspaceID, id string) (*VirtualTag, error) {
	req, err := c.newWorkspaceRequest(ctx, http.MethodGet, "/v1/virtual-tags/"+url.PathEscape(id), workspaceID, nil)
	if err != nil {
		return nil, err
	}

	var tag VirtualTag
	if err := c.do(req, &tag); err != nil {
		return nil, err
	}
	return &tag, nil
}

// CreateVirtualTagInput for creating a new virtual tag. It needs at least one rule or one collapsed
// tag key. WorkspaceID falls back to the client's default workspace.
type CreateVirtualTagInput struct {
	WorkspaceID      string                   `json:"workspaceId"`
	Key              string                   `json:"key"`
	Description      *string                  `json:"description,omitempty"`
	DefaultValue     *string                  `json:"defaultValue,omitempty"`
	CollapsedTagKeys []string                 `json:"collapsedTagKeys"`
	Rules            []VirtualTagRule         `json:"rules"`
	ValueMap         []VirtualTagValueMapping `json:"valueMap"`
}

// CreateVirtualTag creates a new virtual tag and returns it as stored
func (c *Client) CreateVirtualTag(ctx context.Context, input *CreateVirtualTagInput) (*VirtualTag, error) {
	body := *input
	var err error
	if body.WorkspaceID, err = c.requireWorkspace(body.WorkspaceID); err != nil {
		return nil, err
	}
	if body.CollapsedTagKeys == nil {
		body.CollapsedTagKeys = []string{}
	}
	if body.Rules == nil {
		body.Rules = []VirtualTagRule{}
	}
	if body.ValueMap == nil {
		body.ValueMap = []VirtualTagValueMapping{}
	}
	req, err := c.newCreateRequest(ctx, "/v1/virtual-tags", &body)
	if err != nil {
		return nil, err
	}

	var created createdRef
	if err := c.do(req, &created); err != nil {
		return nil, err
	}
	return readCreated(created.ID, func() (*VirtualTag, error) {
		return c.GetVirtualTag(ctx, body.WorkspaceID, created.ID)
	})
}

// UpdateVirtualTagInput for updating a virtual tag. A nil field is left as it is; an empty
// description or default clears it, and a non-nil list replaces the whole list. WorkspaceID falls
// back to the client's default workspace.
type UpdateVirtualTagInput struct {
	WorkspaceID       string            `json:"workspaceId"`
	Key               *string           `json:"key,omitempty"`
	Description       *string           `json:"description,omitempty"`
	ClearDescription  bool              `json:"clearDescription,omitempty"`
	DefaultValue      *string           `json:"defaultValue,omitempty"`
	ClearDefaultValue bool              `json:"clearDefaultValue,omitempty"`
	CollapsedTagKeys  *[]string         `json:"collapsedTagKeys,omitempty"`
	Rules             *[]VirtualTagRule `json:"rules,omitempty"`
	// ValueMap nil keeps the map; a list replaces it, and an empty one removes it.
	ValueMap *[]VirtualTagValueMapping `json:"valueMap,omitempty"`
}

// UpdateVirtualTag updates an existing virtual tag and returns it as stored
func (c *Client) UpdateVirtualTag(ctx context.Context, id string, input *UpdateVirtualTagInput, opts ...RequestOption) (*VirtualTag, error) {
	body := *input
	var err error
	if body.WorkspaceID, err = c.requireWorkspace(body.WorkspaceID); err != nil {
		return nil, err
	}
	req, err := c.newRequest(ctx, http.MethodPatch, "/v1/virtual-tags/"+url.PathEscape(id), &body)
	if err != nil {
		return nil, err
	}
	applyOptions(req, opts)

	var tag VirtualTag
	if err := c.do(req, &tag); err != nil {
		return nil, err
	}
	return &tag, nil
}

// DeleteVirtualTag removes a virtual tag
func (c *Client) DeleteVirtualTag(ctx context.Context, workspaceID, id string, opts ...RequestOption) error {
	req, err := c.newWorkspaceRequest(ctx, http.MethodDelete, "/v1/virtual-tags/"+url.PathEscape(id), workspaceID, nil)
	if err != nil {
		return err
	}
	applyOptions(req, opts)
	return c.do(req, nil)
}

// PreviewVirtualTagInput is an unsaved virtual tag, as CreateVirtualTagInput takes it, and the
// window to preview it over. StartDate and EndDate are calendar days in YYYY-MM-DD form, both
// included; nil EndDate is the workspace's today and nil StartDate the 30th day back from the end.
// WorkspaceID falls back to the client's default workspace.
type PreviewVirtualTagInput struct {
	WorkspaceID      string                   `json:"workspaceId"`
	Key              string                   `json:"key"`
	CollapsedTagKeys []string                 `json:"collapsedTagKeys"`
	Rules            []VirtualTagRule         `json:"rules"`
	ValueMap         []VirtualTagValueMapping `json:"valueMap"`
	StartDate        *string                  `json:"startDate,omitempty"`
	EndDate          *string                  `json:"endDate,omitempty"`
}

// VirtualTagPreview is the window's cost per value the tag would assign, largest first. Cost no
// collapsed key or rule matched is under the empty value. TotalCost and Currency are nil when the
// window mixes currencies with conversion off; each value's key then carries its currency, and
// Presentation the totals per currency.
type VirtualTagPreview struct {
	TotalCost    *Decimal                 `json:"totalCost,omitempty"`
	Currency     *string                  `json:"currency,omitempty"`
	StartDate    string                   `json:"startDate"`
	EndDate      string                   `json:"endDate"`
	Values       []VirtualTagPreviewValue `json:"values"`
	HistoryFloor *string                  `json:"historyFloor,omitempty"`
	Presentation *CurrencyPresentation    `json:"presentation,omitempty"`
	// Rules says per rule, in rule order, what its filter matches, what it gives its value, and
	// which earlier branches give the rest, in RulesCurrency (nil when the window holds no cost).
	Rules         []VirtualTagRuleOverlap `json:"rules"`
	RulesCurrency *string                 `json:"rulesCurrency,omitempty"`
}

// VirtualTagRuleOverlap is one rule's overlap with the branches before it.
type VirtualTagRuleOverlap struct {
	RuleIndex      int                   `json:"ruleIndex"`
	MatchedCost    Decimal               `json:"matchedCost"`
	ClaimedCost    Decimal               `json:"claimedCost"`
	ClaimedEarlier []VirtualTagRuleClaim `json:"claimedEarlier"`
}

// VirtualTagRuleClaim is an earlier branch that gives part of what a rule matches its value:
// ByRuleIndex is the earlier rule, nil for the collapsed tag keys.
type VirtualTagRuleClaim struct {
	ByRuleIndex *int    `json:"byRuleIndex"`
	Cost        Decimal `json:"cost"`
}

// VirtualTagPreviewValue is one value the tag would assign and the cost it would carry.
type VirtualTagPreviewValue struct {
	Key  string  `json:"key"`
	Cost Decimal `json:"cost"`
}

// PreviewVirtualTag groups the workspace's cost by an unsaved virtual tag and saves nothing. The
// definition is validated as CreateVirtualTag would validate it. It needs manageTags and viewCosts.
// A preview is a POST without an Idempotency-Key, so the client resends it after a rate limit only,
// never after a server error.
func (c *Client) PreviewVirtualTag(ctx context.Context, input *PreviewVirtualTagInput) (*VirtualTagPreview, error) {
	body := *input
	var err error
	if body.WorkspaceID, err = c.requireWorkspace(body.WorkspaceID); err != nil {
		return nil, err
	}
	if body.CollapsedTagKeys == nil {
		body.CollapsedTagKeys = []string{}
	}
	if body.Rules == nil {
		body.Rules = []VirtualTagRule{}
	}
	if body.ValueMap == nil {
		body.ValueMap = []VirtualTagValueMapping{}
	}
	req, err := c.newRequest(ctx, http.MethodPost, "/v1/virtual-tags/preview", &body)
	if err != nil {
		return nil, err
	}

	var preview VirtualTagPreview
	if err := c.do(req, &preview); err != nil {
		return nil, err
	}
	return &preview, nil
}

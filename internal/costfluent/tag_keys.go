package costfluent

import (
	"context"
	"net/http"
	"net/url"
	"time"
)

// TagKey is a tag key the organization's cost data carries, and the providers it was seen on.
// IsHidden leaves it out of the console's filter and group-by menus; IsPreferred lists it first
// there and in this list. IsRestricted lets only readers holding manageTagKeys group by, filter on
// and list it; every other reader's cost read through it is refused with 403 tag_key_restricted.
type TagKey struct {
	ID           string     `json:"id"`
	Key          string     `json:"key"`
	ProviderKeys []string   `json:"providerKeys"`
	LastSeenAt   *time.Time `json:"lastSeenAt,omitempty"`
	CreatedAt    time.Time  `json:"createdAt"`
	IsHidden     bool       `json:"isHidden"`
	IsPreferred  bool       `json:"isPreferred"`
	IsRestricted bool       `json:"isRestricted"`
}

// ListTagKeysOptions narrow a tag key listing. An empty ProviderKey lists the keys of every
// provider.
type ListTagKeysOptions struct {
	ProviderKey string
	PageOptions
}

// ListTagKeys returns one page of the organization's tag keys. It needs an organization token with
// viewOrganization.
func (c *Client) ListTagKeys(ctx context.Context, opts *ListTagKeysOptions) (*ListResponse[TagKey], error) {
	req, err := c.newRequest(ctx, http.MethodGet, "/v1/tag-keys", nil)
	if err != nil {
		return nil, err
	}

	if opts != nil {
		q := req.URL.Query()
		setIf(q, "providerKey", opts.ProviderKey)
		req.URL.RawQuery = q.Encode()
		opts.apply(req)
	}

	var resp ListResponse[TagKey]
	if err := c.do(req, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

// UpdateTagKeyInput changes a tag key's settings. A nil field keeps its value. A key is never both
// hidden and preferred: the API refuses that with 400.
type UpdateTagKeyInput struct {
	IsHidden     *bool `json:"isHidden,omitempty"`
	IsPreferred  *bool `json:"isPreferred,omitempty"`
	IsRestricted *bool `json:"isRestricted,omitempty"`
}

// UpdateTagKey changes where a tag key appears in the console's menus and whether it is restricted,
// and returns it as stored. It needs an organization token with manageTagKeys.
func (c *Client) UpdateTagKey(ctx context.Context, id string, input *UpdateTagKeyInput) (*TagKey, error) {
	req, err := c.newRequest(ctx, http.MethodPatch, "/v1/tag-keys/"+url.PathEscape(id), input)
	if err != nil {
		return nil, err
	}

	var key TagKey
	if err := c.do(req, &key); err != nil {
		return nil, err
	}
	return &key, nil
}

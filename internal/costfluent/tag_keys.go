package costfluent

import (
	"context"
	"net/http"
	"time"
)

// TagKey is a tag key the organization's cost data carries, and the providers it was seen on.
// IsHidden leaves it out of the console's filter and group-by menus; IsPreferred lists it first
// there and in this list.
type TagKey struct {
	ID           string     `json:"id"`
	Key          string     `json:"key"`
	ProviderKeys []string   `json:"providerKeys"`
	LastSeenAt   *time.Time `json:"lastSeenAt,omitempty"`
	CreatedAt    time.Time  `json:"createdAt"`
	IsHidden     bool       `json:"isHidden"`
	IsPreferred  bool       `json:"isPreferred"`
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

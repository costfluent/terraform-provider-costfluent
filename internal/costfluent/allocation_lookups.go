package costfluent

import (
	"context"
	"net/http"
	"net/url"
	"time"
)

// AllocationLookup is a lookup table: per key of one cost row field, a value for each of its
// columns, which reports, filters and rules read like any other dimension.
//
// Filter is the cost filter JSON document of the rows the table applies to, empty for every row.
// A listing reads definitions alone, so its EntryCount and Entries are nil.
type AllocationLookup struct {
	ID         string                   `json:"id"`
	Name       string                   `json:"name"`
	KeyField   string                   `json:"keyField"`
	KeyTagKey  *string                  `json:"keyTagKey,omitempty"`
	Columns    []AllocationLookupColumn `json:"columns"`
	Filter     *string                  `json:"filter,omitempty"`
	EntryCount *int                     `json:"entryCount,omitempty"`
	Entries    []AllocationLookupEntry  `json:"entries,omitempty"`
	CreatedAt  time.Time                `json:"createdAt"`
	UpdatedAt  *time.Time               `json:"updatedAt,omitempty"`
	// ETag is the stored version a read or a write answered, to send back with IfMatch. Empty
	// from a list, which carries no versions.
	ETag string `json:"-"`
}

func (l *AllocationLookup) setETag(etag string) { l.ETag = etag }

// AllocationLookupColumn is one column of a table: the value a row without an entry in force
// takes, and the tag key whose non-empty value a row keeps ahead of any entry.
type AllocationLookupColumn struct {
	Name         string  `json:"name"`
	DefaultValue string  `json:"defaultValue"`
	PreferTagKey *string `json:"preferTagKey,omitempty"`
}

// AllocationLookupEntry is one key's values, in the table's column order, in force from ValidFrom
// until the day before ValidUntil. Both are calendar days, 2006-01-02; nil is an open end.
type AllocationLookupEntry struct {
	Key        string   `json:"key"`
	Values     []string `json:"values"`
	ValidFrom  *string  `json:"validFrom,omitempty"`
	ValidUntil *string  `json:"validUntil,omitempty"`
}

// CreateAllocationLookupInput creates a table. KeyField is one of SubAccount, BillingAccount,
// ServiceName, ServiceCategory, Region, ResourceGroup, Cluster, Namespace or Tag; KeyTagKey names
// the tag when it is Tag. Filter is CQL text or the cost filter JSON document reading only the
// provider and the key fields, empty for every row. WorkspaceID falls back to the client's default
// workspace.
type CreateAllocationLookupInput struct {
	WorkspaceID string                   `json:"workspaceId"`
	Name        string                   `json:"name"`
	KeyField    string                   `json:"keyField"`
	KeyTagKey   *string                  `json:"keyTagKey,omitempty"`
	Columns     []AllocationLookupColumn `json:"columns"`
	Filter      *string                  `json:"filter,omitempty"`
	Entries     []AllocationLookupEntry  `json:"entries,omitempty"`
}

// UpdateAllocationLookupInput replaces a table's definition. Entries nil keeps the current
// entries; a non-nil list, empty included, replaces them.
type UpdateAllocationLookupInput struct {
	Name      string                   `json:"name"`
	KeyField  string                   `json:"keyField"`
	KeyTagKey *string                  `json:"keyTagKey,omitempty"`
	Columns   []AllocationLookupColumn `json:"columns"`
	Filter    *string                  `json:"filter,omitempty"`
	Entries   *[]AllocationLookupEntry `json:"entries,omitempty"`
}

// ReplaceAllocationLookupEntriesInput is every entry a table holds after the call; an empty list
// removes them all.
type ReplaceAllocationLookupEntriesInput struct {
	Entries []AllocationLookupEntry `json:"entries"`
}

// ListAllocationLookups returns the workspace's tables by name, each without its entries.
func (c *Client) ListAllocationLookups(ctx context.Context, workspaceID string) ([]AllocationLookup, error) {
	return listWorkspace[AllocationLookup](c, ctx, "/v1/allocation/lookups", workspaceID)
}

// ListAllocationLookupsPage returns one page of the workspace's tables, with the links naming the
// next.
func (c *Client) ListAllocationLookupsPage(ctx context.Context, workspaceID string, page *PageOptions) (*ListResponse[AllocationLookup], error) {
	return listWorkspacePage[AllocationLookup](c, ctx, "/v1/allocation/lookups", workspaceID, page)
}

// GetAllocationLookup returns one table with every entry.
func (c *Client) GetAllocationLookup(ctx context.Context, workspaceID, lookupID string) (*AllocationLookup, error) {
	req, err := c.newWorkspaceRequest(ctx, http.MethodGet, "/v1/allocation/lookups/"+url.PathEscape(lookupID), workspaceID, nil)
	if err != nil {
		return nil, err
	}

	var lookup AllocationLookup
	if err := c.do(req, &lookup); err != nil {
		return nil, err
	}
	return &lookup, nil
}

// CreateAllocationLookup creates a table with its entries.
func (c *Client) CreateAllocationLookup(ctx context.Context, input *CreateAllocationLookupInput) (*AllocationLookup, error) {
	body := *input
	var err error
	if body.WorkspaceID, err = c.requireWorkspace(body.WorkspaceID); err != nil {
		return nil, err
	}
	if body.Columns == nil {
		body.Columns = []AllocationLookupColumn{}
	}
	req, err := c.newCreateRequest(ctx, "/v1/allocation/lookups", &body)
	if err != nil {
		return nil, err
	}

	var lookup AllocationLookup
	if err := c.do(req, &lookup); err != nil {
		return nil, err
	}
	return &lookup, nil
}

// UpdateAllocationLookup replaces a table's definition, and its entries when input carries them.
//
// Lookups are read at query time, so a change restates every past month that reads the table.
func (c *Client) UpdateAllocationLookup(
	ctx context.Context, workspaceID, lookupID string, input *UpdateAllocationLookupInput, opts ...RequestOption,
) (*AllocationLookup, error) {
	body := *input
	if body.Columns == nil {
		body.Columns = []AllocationLookupColumn{}
	}
	req, err := c.newWorkspaceRequest(ctx, http.MethodPut, "/v1/allocation/lookups/"+url.PathEscape(lookupID), workspaceID, &body)
	if err != nil {
		return nil, err
	}
	applyOptions(req, opts)

	var lookup AllocationLookup
	if err := c.do(req, &lookup); err != nil {
		return nil, err
	}
	return &lookup, nil
}

// ReplaceAllocationLookupEntries replaces every entry of a table and keeps its definition; a
// refused entry stores none of them.
func (c *Client) ReplaceAllocationLookupEntries(
	ctx context.Context, workspaceID, lookupID string, input *ReplaceAllocationLookupEntriesInput, opts ...RequestOption,
) (*AllocationLookup, error) {
	body := *input
	if body.Entries == nil {
		body.Entries = []AllocationLookupEntry{}
	}
	req, err := c.newWorkspaceRequest(
		ctx, http.MethodPut, "/v1/allocation/lookups/"+url.PathEscape(lookupID)+"/entries", workspaceID, &body)
	if err != nil {
		return nil, err
	}
	applyOptions(req, opts)

	var lookup AllocationLookup
	if err := c.do(req, &lookup); err != nil {
		return nil, err
	}
	return &lookup, nil
}

// DeleteAllocationLookup removes a table and its entries, restating every past month that read it.
func (c *Client) DeleteAllocationLookup(ctx context.Context, workspaceID, lookupID string, opts ...RequestOption) error {
	req, err := c.newWorkspaceRequest(ctx, http.MethodDelete, "/v1/allocation/lookups/"+url.PathEscape(lookupID), workspaceID, nil)
	if err != nil {
		return err
	}
	applyOptions(req, opts)
	return c.do(req, nil)
}

package costfluent

import (
	"context"
	"net/http"
	"net/url"
)

// ObjectRight is how far an access grant on a restricted dashboard, cost report or cost alert
// reaches, spelled as the Public API sends it. Each right includes the ones before it. A new value
// may appear, so a client should tolerate one it does not list. TestObjectRightsMatchTheContract
// holds this list to the API's declared values.
type ObjectRight string

const (
	ObjectRightCanView   ObjectRight = "canView"
	ObjectRightCanEdit   ObjectRight = "canEdit"
	ObjectRightCanManage ObjectRight = "canManage"
)

// ObjectRights returns every value the Public API declares, in the contract's order.
func ObjectRights() []ObjectRight {
	return []ObjectRight{ObjectRightCanView, ObjectRightCanEdit, ObjectRightCanManage}
}

// ObjectGrantPrincipalType is who an access grant names, spelled as the Public API sends it. A new
// value may appear, so a client should tolerate one it does not list.
// TestObjectGrantPrincipalTypesMatchTheContract holds this list to the API's declared values.
type ObjectGrantPrincipalType string

const (
	ObjectGrantPrincipalUser         ObjectGrantPrincipalType = "user"
	ObjectGrantPrincipalTeam         ObjectGrantPrincipalType = "team"
	ObjectGrantPrincipalOrganization ObjectGrantPrincipalType = "organization"
)

// ObjectGrantPrincipalTypes returns every value the Public API declares, in the contract's order.
func ObjectGrantPrincipalTypes() []ObjectGrantPrincipalType {
	return []ObjectGrantPrincipalType{ObjectGrantPrincipalUser, ObjectGrantPrincipalTeam, ObjectGrantPrincipalOrganization}
}

// ObjectGrantPrincipal is a member (a user ID), a team (a team ID) or the whole organization, which
// carries no ID.
type ObjectGrantPrincipal struct {
	Type ObjectGrantPrincipalType `json:"type"`
	ID   *string                  `json:"id,omitempty"`
}

// ObjectGrant gives one principal a right on a restricted object.
type ObjectGrant struct {
	Principal ObjectGrantPrincipal `json:"principal"`
	Right     ObjectRight          `json:"right"`
}

// ObjectAccess is who reaches a dashboard, cost report or cost alert. An unrestricted object is
// reached by everyone its workspace reaches and lists no grants; a restricted one only by the
// principals its grants name, and by the organization's Owners, Integration Owners and service
// tokens.
type ObjectAccess struct {
	Restricted bool          `json:"restricted"`
	Grants     []ObjectGrant `json:"grants"`
}

// SetObjectAccessInput replaces an object's access list. Restricted false lifts the restriction and
// takes no grants; true restricts it to Grants. A member's token that restricts an object keeps
// Can manage on it whatever Grants say.
type SetObjectAccessInput struct {
	Restricted bool          `json:"restricted"`
	Grants     []ObjectGrant `json:"grants"`
}

// GetDashboardAccess reads who reaches a dashboard. WorkspaceID falls back to the client's default
// workspace.
func (c *Client) GetDashboardAccess(ctx context.Context, workspaceID, id string) (*ObjectAccess, error) {
	return c.getObjectAccess(ctx, "/v1/dashboards/"+url.PathEscape(id)+"/access", workspaceID)
}

// SetDashboardAccess replaces who reaches a dashboard and returns the list as stored.
func (c *Client) SetDashboardAccess(ctx context.Context, workspaceID, id string, input *SetObjectAccessInput) (*ObjectAccess, error) {
	return c.setObjectAccess(ctx, "/v1/dashboards/"+url.PathEscape(id)+"/access", workspaceID, input)
}

// GetCostReportAccess reads who reaches a cost report. WorkspaceID falls back to the client's
// default workspace.
func (c *Client) GetCostReportAccess(ctx context.Context, workspaceID, id string) (*ObjectAccess, error) {
	return c.getObjectAccess(ctx, "/v1/cost-reports/"+url.PathEscape(id)+"/access", workspaceID)
}

// SetCostReportAccess replaces who reaches a cost report and returns the list as stored.
func (c *Client) SetCostReportAccess(ctx context.Context, workspaceID, id string, input *SetObjectAccessInput) (*ObjectAccess, error) {
	return c.setObjectAccess(ctx, "/v1/cost-reports/"+url.PathEscape(id)+"/access", workspaceID, input)
}

// GetCostAlertAccess reads who reaches a cost alert. WorkspaceID falls back to the client's default
// workspace.
func (c *Client) GetCostAlertAccess(ctx context.Context, workspaceID, id string) (*ObjectAccess, error) {
	return c.getObjectAccess(ctx, "/v1/cost-alerts/"+url.PathEscape(id)+"/access", workspaceID)
}

// SetCostAlertAccess replaces who reaches a cost alert and returns the list as stored.
func (c *Client) SetCostAlertAccess(ctx context.Context, workspaceID, id string, input *SetObjectAccessInput) (*ObjectAccess, error) {
	return c.setObjectAccess(ctx, "/v1/cost-alerts/"+url.PathEscape(id)+"/access", workspaceID, input)
}

func (c *Client) getObjectAccess(ctx context.Context, path, workspaceID string) (*ObjectAccess, error) {
	req, err := c.newWorkspaceRequest(ctx, http.MethodGet, path, workspaceID, nil)
	if err != nil {
		return nil, err
	}

	var access ObjectAccess
	if err := c.do(req, &access); err != nil {
		return nil, err
	}
	return &access, nil
}

func (c *Client) setObjectAccess(ctx context.Context, path, workspaceID string, input *SetObjectAccessInput) (*ObjectAccess, error) {
	body := *input
	// The API refuses a missing grants array, so an unrestricted list is sent as an empty one.
	if body.Grants == nil {
		body.Grants = []ObjectGrant{}
	}
	req, err := c.newWorkspaceRequest(ctx, http.MethodPut, path, workspaceID, &body)
	if err != nil {
		return nil, err
	}

	var access ObjectAccess
	if err := c.do(req, &access); err != nil {
		return nil, err
	}
	return &access, nil
}

package costfluent

import (
	"context"
	"testing"
)

func TestObjectRightsMatchTheContract(t *testing.T) {
	wantContractValues(t, "ObjectRight", ObjectRights())
}

func TestObjectGrantPrincipalTypesMatchTheContract(t *testing.T) {
	wantContractValues(t, "ObjectGrantPrincipalType", ObjectGrantPrincipalTypes())
}

// Each kind reads and replaces its access list at its own path, in the named workspace, and the
// list comes back as the API stored it.
func TestObjectAccessIsReadAndReplacedPerKind(t *testing.T) {
	const stored = `{"restricted":true,"grants":[{"principal":{"type":"team","id":"team_1"},"right":"canEdit"},` +
		`{"principal":{"type":"organization"},"right":"canView"}]}`
	team := "team_1"
	input := &SetObjectAccessInput{Restricted: true, Grants: []ObjectGrant{
		{Principal: ObjectGrantPrincipal{Type: ObjectGrantPrincipalTeam, ID: &team}, Right: ObjectRightCanEdit},
		{Principal: ObjectGrantPrincipal{Type: ObjectGrantPrincipalOrganization}, Right: ObjectRightCanView},
	}}

	for _, kind := range []struct {
		path string
		get  func(*Client) (*ObjectAccess, error)
		set  func(*Client) (*ObjectAccess, error)
	}{
		{"/v1/dashboards/dsh_1/access",
			func(c *Client) (*ObjectAccess, error) {
				return c.GetDashboardAccess(context.Background(), "ws_1", "dsh_1")
			},
			func(c *Client) (*ObjectAccess, error) {
				return c.SetDashboardAccess(context.Background(), "ws_1", "dsh_1", input)
			}},
		{"/v1/cost-reports/crp_1/access",
			func(c *Client) (*ObjectAccess, error) {
				return c.GetCostReportAccess(context.Background(), "ws_1", "crp_1")
			},
			func(c *Client) (*ObjectAccess, error) {
				return c.SetCostReportAccess(context.Background(), "ws_1", "crp_1", input)
			}},
		{"/v1/cost-alerts/alr_1/access",
			func(c *Client) (*ObjectAccess, error) {
				return c.GetCostAlertAccess(context.Background(), "ws_1", "alr_1")
			},
			func(c *Client) (*ObjectAccess, error) {
				return c.SetCostAlertAccess(context.Background(), "ws_1", "alr_1", input)
			}},
	} {
		c, got := testClient(t, stub{200, stored}, stub{200, stored})

		read, err := kind.get(c)
		if err != nil {
			t.Fatal(err)
		}
		wantRequest(t, (*got)[0], "GET", kind.path)
		wantQuery(t, (*got)[0], "workspaceId", "ws_1")
		if !read.Restricted || len(read.Grants) != 2 || read.Grants[0].Right != ObjectRightCanEdit ||
			read.Grants[0].Principal.ID == nil || *read.Grants[0].Principal.ID != "team_1" || read.Grants[1].Principal.ID != nil {
			t.Fatalf("%s read %+v", kind.path, read)
		}

		if _, err := kind.set(c); err != nil {
			t.Fatal(err)
		}
		wantRequest(t, (*got)[1], "PUT", kind.path)
		wantQuery(t, (*got)[1], "workspaceId", "ws_1")
		wantBody(t, (*got)[1], "restricted", true)
		grants, _ := (*got)[1].Body["grants"].([]any)
		if len(grants) != 2 {
			t.Fatalf("%s sent grants %v", kind.path, (*got)[1].Body["grants"])
		}
		organization, _ := grants[1].(map[string]any)["principal"].(map[string]any)
		if _, sent := organization["id"]; sent {
			t.Fatalf("%s sent an id for the organization principal: %v", kind.path, organization)
		}
	}
}

// Lifting a restriction with no grants sends an empty array, which the API requires.
func TestSetObjectAccessSendsAnEmptyGrantListToLiftARestriction(t *testing.T) {
	c, got := testClient(t, stub{200, `{"restricted":false,"grants":[]}`})

	access, err := c.SetDashboardAccess(context.Background(), "ws_1", "dsh_1", &SetObjectAccessInput{Restricted: false})
	if err != nil {
		t.Fatal(err)
	}
	if grants, sent := (*got)[0].Body["grants"].([]any); !sent || len(grants) != 0 {
		t.Fatalf("sent %v, want an empty grants array", (*got)[0].Body)
	}
	wantBody(t, (*got)[0], "restricted", false)
	if access.Restricted {
		t.Fatalf("read %+v", access)
	}
}

// A dashboard, report and alert each say whether they are restricted.
func TestObjectsReadWhetherTheyAreRestricted(t *testing.T) {
	c, _ := testClient(t,
		stub{200, `{"id":"dsh_1","title":"Spend","restricted":true,"widgets":[]}`},
		stub{200, `{"id":"crp_1","title":"Spend","restricted":true}`},
		stub{200, `{"id":"alr_1","name":"Daily","restricted":true}`})

	dashboard, err := c.GetDashboard(context.Background(), "ws_1", "dsh_1")
	if err != nil || !dashboard.Restricted {
		t.Fatalf("dashboard %+v, %v", dashboard, err)
	}
	report, err := c.GetCostReport(context.Background(), "ws_1", "crp_1")
	if err != nil || !report.Restricted {
		t.Fatalf("report %+v, %v", report, err)
	}
	alert, err := c.GetCostAlert(context.Background(), "ws_1", "alr_1")
	if err != nil || !alert.Restricted {
		t.Fatalf("alert %+v, %v", alert, err)
	}
}

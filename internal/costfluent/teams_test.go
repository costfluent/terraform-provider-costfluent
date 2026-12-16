package costfluent

import (
	"context"
	"testing"
)

func TestCreateTeamReturnsTheTeamWithoutAReadBack(t *testing.T) {
	c, got := testClient(t, stub{201, `{"id":"team_1","name":"Platform","isSystemTeam":false,"memberCount":0}`})

	team, err := c.CreateTeam(context.Background(), &CreateTeamInput{Name: "Platform"})
	if err != nil {
		t.Fatal(err)
	}
	wantRequest(t, (*got)[0], "POST", "/v1/teams")
	wantBody(t, (*got)[0], "name", "Platform")
	if team.ID != "team_1" || team.Name != "Platform" {
		t.Fatalf("decoded %+v", team)
	}
}

func TestCreateAndUpdateTeamSendDescriptionAndVisibilityOnlyWhenSet(t *testing.T) {
	c, got := testClient(t,
		stub{201, `{"id":"team_1","name":"Payments","description":"Runs checkout","visibility":"members"}`},
		stub{200, `{"id":"team_1","name":"Payments team","description":"Runs checkout","visibility":"members"}`},
		stub{200, `{"id":"team_1","name":"Payments team","description":null,"visibility":"members"}`})
	ctx := context.Background()
	description := "Runs checkout"

	team, err := c.CreateTeam(ctx, &CreateTeamInput{Name: "Payments", Description: &description, Visibility: "members"})
	if err != nil {
		t.Fatal(err)
	}
	wantBody(t, (*got)[0], "description", "Runs checkout")
	wantBody(t, (*got)[0], "visibility", "members")
	if team.Description == nil || *team.Description != "Runs checkout" || team.Visibility != "members" {
		t.Fatalf("decoded %+v", team)
	}

	if _, err := c.UpdateTeam(ctx, "team_1", &UpdateTeamInput{Name: "Payments team"}); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"description", "visibility"} {
		if _, sent := (*got)[1].Body[key]; sent {
			t.Fatalf("an update leaving %s unset sent it, so it would change it: %v", key, (*got)[1].Body)
		}
	}

	empty := ""
	if _, err := c.UpdateTeam(ctx, "team_1", &UpdateTeamInput{Name: "Payments team", Description: &empty}); err != nil {
		t.Fatal(err)
	}
	if sent, ok := (*got)[2].Body["description"]; !ok || sent != "" {
		t.Fatalf("an update clearing the description must send it empty, sent %v", (*got)[2].Body)
	}
}

// A nil channel list keeps the team's and an empty one clears them, so the two must reach the wire
// differently.
func TestUpdateTeamSendsAnomalyChannelsOnlyWhenSetAndAnEmptyListToClear(t *testing.T) {
	c, got := testClient(t,
		stub{200, `{"id":"team_1","name":"Platform"}`},
		stub{200, `{"id":"team_1","name":"Platform"}`},
		stub{200, `{"id":"team_1","name":"Platform"}`})
	ctx := context.Background()

	if _, err := c.UpdateTeam(ctx, "team_1", &UpdateTeamInput{Name: "Platform"}); err != nil {
		t.Fatal(err)
	}
	if _, sent := (*got)[0].Body["anomalyAppIds"]; sent {
		t.Fatalf("an update leaving the channels unset sent them, so it would change them: %v", (*got)[0].Body)
	}

	channels := []string{"app_1"}
	if _, err := c.UpdateTeam(ctx, "team_1", &UpdateTeamInput{Name: "Platform", AnomalyAppIDs: &channels}); err != nil {
		t.Fatal(err)
	}
	if sent, ok := (*got)[1].Body["anomalyAppIds"].([]any); !ok || len(sent) != 1 || sent[0] != "app_1" {
		t.Fatalf("sent %v", (*got)[1].Body)
	}

	none := []string{}
	if _, err := c.UpdateTeam(ctx, "team_1", &UpdateTeamInput{Name: "Platform", AnomalyAppIDs: &none}); err != nil {
		t.Fatal(err)
	}
	if sent, ok := (*got)[2].Body["anomalyAppIds"].([]any); !ok || len(sent) != 0 {
		t.Fatalf("an update clearing the channels must send an empty list, sent %v", (*got)[2].Body)
	}
}

func TestGetTeamDecodesMembersAndAccess(t *testing.T) {
	c, _ := testClient(t, stub{200, `{"id":"team_1","name":"Platform","members":[{"userId":"usr_1","email":"a@b.example",
		"firstName":"A","lastName":"B","role":"editor","isTeamManager":true},{"userId":"usr_2","email":"c@d.example",
		"firstName":"C","lastName":"D","role":"viewer","isTeamManager":false}],"workspaceAccess":[{"workspaceId":"wsp_1","workspaceName":"Prod","accessLevel":"canEdit",
		"defaultSavedFilterId":"flt_1","defaultCostAmount":"billed"}]}`})

	team, err := c.GetTeam(context.Background(), "team_1")
	if err != nil {
		t.Fatal(err)
	}
	if len(team.Members) != 2 || team.Members[0].Role != "editor" || team.WorkspaceAccess[0].AccessLevel != "canEdit" {
		t.Fatalf("decoded %+v", team)
	}
	if !team.Members[0].IsTeamManager || team.Members[1].IsTeamManager {
		t.Fatalf("managers decoded as %+v", team.Members)
	}
	grant := team.WorkspaceAccess[0]
	if grant.DefaultSavedFilterID == nil || *grant.DefaultSavedFilterID != "flt_1" || grant.DefaultCostAmount == nil || *grant.DefaultCostAmount != "billed" {
		t.Fatalf("report defaults decoded as %+v", grant)
	}
}

func TestTeamMemberManagerFlagIsSentOnlyWhenSet(t *testing.T) {
	c, got := testClient(t, stub{204, ``}, stub{204, ``}, stub{204, ``}, stub{204, ``})
	ctx := context.Background()

	if err := c.AddTeamMember(ctx, "team_1", &AddTeamMemberInput{UserID: "usr_1", Role: "viewer", IsTeamManager: true}); err != nil {
		t.Fatal(err)
	}
	if err := c.AddTeamMember(ctx, "team_1", &AddTeamMemberInput{UserID: "usr_2", Role: "viewer"}); err != nil {
		t.Fatal(err)
	}
	revoked := false
	if err := c.UpdateTeamMember(ctx, "team_1", "usr_1", &UpdateTeamMemberInput{Role: "viewer", IsTeamManager: &revoked}); err != nil {
		t.Fatal(err)
	}
	if err := c.UpdateTeamMember(ctx, "team_1", "usr_2", &UpdateTeamMemberInput{Role: "editor"}); err != nil {
		t.Fatal(err)
	}

	wantBody(t, (*got)[0], "isTeamManager", true)
	if _, sent := (*got)[1].Body["isTeamManager"]; sent {
		t.Errorf("a plain add sent isTeamManager: %v", (*got)[1].Body)
	}
	wantBody(t, (*got)[2], "isTeamManager", false)
	if _, sent := (*got)[3].Body["isTeamManager"]; sent {
		t.Errorf("a role change sent isTeamManager, which would change it: %v", (*got)[3].Body)
	}
}

func TestSetTeamReportDefaults(t *testing.T) {
	c, got := testClient(t,
		stub{200, `{"workspaceId":"wsp_1","workspaceName":"Prod","accessLevel":"canView","defaultSavedFilterId":"flt_1","defaultCostAmount":"billed"}`},
		stub{200, `{"workspaceId":"wsp_1","workspaceName":"Prod","accessLevel":"canView","defaultSavedFilterId":null,"defaultCostAmount":null}`},
	)
	ctx := context.Background()

	filter, amount := "flt_1", "billed"
	set, err := c.SetTeamReportDefaults(ctx, "team_1", "wsp_1", &SetTeamReportDefaultsInput{SavedFilterID: &filter, CostAmount: &amount})
	if err != nil {
		t.Fatal(err)
	}
	wantRequest(t, (*got)[0], "PUT", "/v1/teams/team_1/workspaces/wsp_1/report-defaults")
	wantBody(t, (*got)[0], "savedFilterId", "flt_1")
	wantBody(t, (*got)[0], "costAmount", "billed")
	if set.DefaultSavedFilterID == nil || *set.DefaultSavedFilterID != "flt_1" || set.DefaultCostAmount == nil || *set.DefaultCostAmount != "billed" {
		t.Fatalf("decoded %+v", set)
	}

	cleared, err := c.SetTeamReportDefaults(ctx, "team_1", "wsp_1", &SetTeamReportDefaultsInput{})
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"savedFilterId", "costAmount"} {
		if value, sent := (*got)[1].Body[field]; !sent || value != nil {
			t.Fatalf("clear sent %v, want an explicit null %s", (*got)[1].Body, field)
		}
	}
	if cleared.DefaultSavedFilterID != nil || cleared.DefaultCostAmount != nil {
		t.Fatalf("cleared grant %+v", cleared)
	}
}

func TestTeamMembershipAndAccessAddressTheTeamAndTheirTarget(t *testing.T) {
	c, got := testClient(t, stub{204, ``}, stub{204, ``}, stub{204, ``}, stub{204, ``}, stub{204, ``})
	ctx := context.Background()

	if err := c.AddTeamMember(ctx, "team_1", &AddTeamMemberInput{UserID: "usr_1", Role: "viewer"}); err != nil {
		t.Fatal(err)
	}
	if err := c.UpdateTeamMember(ctx, "team_1", "usr_1", &UpdateTeamMemberInput{Role: "editor"}); err != nil {
		t.Fatal(err)
	}
	if err := c.RemoveTeamMember(ctx, "team_1", "usr_1"); err != nil {
		t.Fatal(err)
	}
	if err := c.SetTeamWorkspaceAccess(ctx, "team_1", "wsp_1", &SetTeamWorkspaceAccessInput{AccessLevel: "canView"}); err != nil {
		t.Fatal(err)
	}
	if err := c.RemoveTeamWorkspaceAccess(ctx, "team_1", "wsp_1"); err != nil {
		t.Fatal(err)
	}

	wantRequest(t, (*got)[0], "POST", "/v1/teams/team_1/members")
	wantBody(t, (*got)[0], "userId", "usr_1")
	wantRequest(t, (*got)[1], "PUT", "/v1/teams/team_1/members/usr_1")
	wantBody(t, (*got)[1], "role", "editor")
	wantRequest(t, (*got)[2], "DELETE", "/v1/teams/team_1/members/usr_1")
	wantRequest(t, (*got)[3], "PUT", "/v1/teams/team_1/workspaces/wsp_1")
	wantBody(t, (*got)[3], "accessLevel", "canView")
	wantRequest(t, (*got)[4], "DELETE", "/v1/teams/team_1/workspaces/wsp_1")
}

func TestSetTeamDefaultDashboard(t *testing.T) {
	c, got := testClient(t,
		stub{200, `{"workspaceId":"wsp_1","workspaceName":"Prod","accessLevel":"canView","defaultDashboardId":"dsh_1"}`},
		stub{200, `{"workspaceId":"wsp_1","workspaceName":"Prod","accessLevel":"canView","defaultDashboardId":null}`},
	)
	ctx := context.Background()

	dashboard := "dsh_1"
	set, err := c.SetTeamDefaultDashboard(ctx, "team_1", "wsp_1", &dashboard)
	if err != nil {
		t.Fatal(err)
	}
	wantRequest(t, (*got)[0], "PUT", "/v1/teams/team_1/workspaces/wsp_1/default-dashboard")
	wantBody(t, (*got)[0], "dashboardId", "dsh_1")
	if len((*got)[0].Query) != 0 {
		t.Errorf("query = %v, want none: the team and the workspace are in the path", (*got)[0].Query)
	}
	if set.WorkspaceID != "wsp_1" || set.AccessLevel != "canView" || set.DefaultDashboardID == nil || *set.DefaultDashboardID != "dsh_1" {
		t.Fatalf("decoded %+v", set)
	}

	cleared, err := c.SetTeamDefaultDashboard(ctx, "team_1", "wsp_1", nil)
	if err != nil {
		t.Fatal(err)
	}
	wantRequest(t, (*got)[1], "PUT", "/v1/teams/team_1/workspaces/wsp_1/default-dashboard")
	if value, sent := (*got)[1].Body["dashboardId"]; !sent || value != nil {
		t.Fatalf("clear sent %v, want an explicit null dashboardId", (*got)[1].Body)
	}
	if cleared.DefaultDashboardID != nil {
		t.Fatalf("cleared grant %+v", cleared)
	}
}

func TestTeamWorkspaceAccessListsCarryTheDefaultDashboard(t *testing.T) {
	c, _ := testClient(t,
		stub{200, `{"data":[{"workspaceId":"wsp_1","workspaceName":"Prod","accessLevel":"canEdit","defaultDashboardId":"dsh_1"},
			{"workspaceId":"wsp_2","workspaceName":"Dev","accessLevel":"canView","defaultDashboardId":null}],"links":{}}`},
	)

	grants, err := c.ListAllTeamWorkspaceAccess(context.Background(), "team_1", 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(grants) != 2 || grants[0].DefaultDashboardID == nil || *grants[0].DefaultDashboardID != "dsh_1" || grants[1].DefaultDashboardID != nil {
		t.Fatalf("decoded %+v", grants)
	}
}

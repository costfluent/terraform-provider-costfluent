package resources_test

import (
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/costfluent/terraform-provider-costfluent/internal/costfluent"
	"github.com/costfluent/terraform-provider-costfluent/internal/fakeapi"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const teamWorkspace = "wsp_0000000000000000000002"

// teamAccess is the workspace access the fake holds per team, each grant's default dashboard, and
// the workspaces the token cannot view; Terraform refreshes in parallel.
type teamAccess struct {
	mu       sync.Mutex
	levels   map[string]map[string]string
	defaults map[string]map[string]string
	// reportDefaults is each grant's saved filter and amount, team to workspace, empty for none.
	reportDefaults map[string]map[string][2]string
	// unseen is what GET /v1/workspaces/{id} answers for a workspace outside the token's scope.
	unseen map[string]fakeapi.Response
}

// hide puts workspace outside the token's scope, as a token bounded by a member who is not an Owner
// sees every workspace but that member's: its grants leave the team's listing, and reading the
// workspace answers with answer.
func (a *teamAccess) hide(workspace string, answer fakeapi.Response) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.unseen[workspace] = answer
}

func (a *teamAccess) level(team, workspace string) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.levels[team][workspace]
}

func (a *teamAccess) remove(team, workspace string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	delete(a.levels[team], workspace)
	delete(a.defaults[team], workspace)
	delete(a.reportDefaults[team], workspace)
}

// reportDefault is the grant's saved filter and amount, empty for none.
func (a *teamAccess) reportDefault(team, workspace string) (filter, amount string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	set := a.reportDefaults[team][workspace]
	return set[0], set[1]
}

// setReportDefault is both report defaults as the API or the console sets them; empty clears.
func (a *teamAccess) setReportDefault(team, workspace, filter, amount string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.reportDefaults[team] == nil {
		a.reportDefaults[team] = map[string][2]string{}
	}
	a.reportDefaults[team][workspace] = [2]string{filter, amount}
}

func (a *teamAccess) defaultDashboard(team, workspace string) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.defaults[team][workspace]
}

// setDefault is a default set in the console; an empty dashboard clears it.
func (a *teamAccess) setDefault(team, workspace, dashboard string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.defaults[team] == nil {
		a.defaults[team] = map[string]string{}
	}
	if dashboard == "" {
		delete(a.defaults[team], workspace)
		return
	}
	a.defaults[team][workspace] = dashboard
}

// grantView is a grant as the API answers it, defaultDashboardId null for none. The caller holds mu.
func (a *teamAccess) grantView(team, workspace string) map[string]any {
	var dashboard, filter, amount any
	if id, ok := a.defaults[team][workspace]; ok {
		dashboard = id
	}
	if set := a.reportDefaults[team][workspace]; set[0] != "" {
		filter = set[0]
	}
	if set := a.reportDefaults[team][workspace]; set[1] != "" {
		amount = set[1]
	}
	return map[string]any{"workspaceId": workspace, "workspaceName": "Prod", "accessLevel": a.levels[team][workspace],
		"defaultDashboardId": dashboard, "defaultSavedFilterId": filter, "defaultCostAmount": amount}
}

// teamDescription is a request's description as the API stores it: trimmed, blank for none.
func teamDescription(value any) any {
	if text, ok := value.(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}
	return nil
}

// teamFake serves /v1/teams with TeamResponse on create, list and update, TeamDetailResponse on a
// read, and the workspace access of each team under /v1/teams/{id}/workspaces, with its default
// dashboard, which a level change keeps and removing the grant ends. Like the API, it lists the
// grants only to a token carrying viewWorkspace, and none to one without, and only on the workspaces
// the token can view, which /v1/workspaces/{id} answers for. A team is visible to the
// organization unless created otherwise, and an update omitting description or visibility keeps it,
// a blank description clearing it.
func teamFake(api *fakeapi.Server) *teamAccess {
	access := &teamAccess{levels: map[string]map[string]string{}, defaults: map[string]map[string]string{},
		reportDefaults: map[string]map[string][2]string{}, unseen: map[string]fakeapi.Response{}}
	api.Collection("/v1/teams", fakeapi.Collection{
		IDPrefix:  "team_",
		Versioned: true,
		Create: func(body map[string]any) map[string]any {
			visibility := "organization"
			if v, ok := body["visibility"].(string); ok && v != "" {
				visibility = v
			}
			return map[string]any{"name": body["name"], "description": teamDescription(body["description"]),
				"visibility": visibility, "isSystemTeam": false, "memberCount": 0, "createdAt": "2026-10-01T09:30:00Z",
				"anomalyAppIds": storedAnomalyApps(body["anomalyAppIds"])}
		},
		Apply: func(obj, body map[string]any) {
			obj["name"] = body["name"]
			if description, ok := body["description"]; ok {
				obj["description"] = teamDescription(description)
			}
			if v, ok := body["visibility"].(string); ok && v != "" {
				obj["visibility"] = v
			}
			if apps, ok := body["anomalyAppIds"]; ok {
				obj["anomalyAppIds"] = storedAnomalyApps(apps)
			}
		},
		View: func(obj map[string]any) any {
			detail := map[string]any{"members": []any{}, "workspaceAccess": []any{}}
			for k, v := range obj {
				detail[k] = v
			}
			return detail
		},
	})
	api.Handle("GET /v1/teams/{id}/workspaces", func(r fakeapi.Request) fakeapi.Response {
		if _, ok := api.Get("/v1/teams", r.PathValue("id")); !ok {
			return fakeapi.NotFound()
		}
		access.mu.Lock()
		defer access.mu.Unlock()
		items := []any{}
		if api.Carries(costfluent.CapabilityViewWorkspace) {
			for workspace := range access.levels[r.PathValue("id")] {
				if _, hidden := access.unseen[workspace]; !hidden {
					items = append(items, access.grantView(r.PathValue("id"), workspace))
				}
			}
		}
		return fakeapi.Page(r, "/v1/teams/"+r.PathValue("id")+"/workspaces", items)
	})
	api.Handle("GET /v1/workspaces/{id}", func(r fakeapi.Request) fakeapi.Response {
		if !api.Carries(costfluent.CapabilityViewWorkspace) {
			return fakeapi.MissingCapability(costfluent.CapabilityViewWorkspace)
		}
		access.mu.Lock()
		defer access.mu.Unlock()
		if answer, hidden := access.unseen[r.PathValue("id")]; hidden {
			return answer
		}
		return fakeapi.JSON(map[string]any{"id": r.PathValue("id"), "name": "Prod", "currency": "EUR"})
	})
	api.Handle("PUT /v1/teams/{id}/workspaces/{workspace}", func(r fakeapi.Request) fakeapi.Response {
		if _, ok := api.Get("/v1/teams", r.PathValue("id")); !ok {
			return fakeapi.NotFound()
		}
		access.mu.Lock()
		defer access.mu.Unlock()
		if access.levels[r.PathValue("id")] == nil {
			access.levels[r.PathValue("id")] = map[string]string{}
		}
		access.levels[r.PathValue("id")][r.PathValue("workspace")] = r.Body["accessLevel"].(string)
		return fakeapi.NoContent()
	})
	api.Handle("PUT /v1/teams/{id}/workspaces/{workspace}/default-dashboard", func(r fakeapi.Request) fakeapi.Response {
		team, workspace := r.PathValue("id"), r.PathValue("workspace")
		dashboard, sent := r.Body["dashboardId"]
		if !sent {
			return fakeapi.Problem(http.StatusBadRequest, "Validation", "dashboardId is required, null to clear")
		}
		level := access.level(team, workspace)
		if level == "" {
			return fakeapi.NotFound()
		}
		if dashboard != nil && level == "noAccess" {
			return fakeapi.Problem(http.StatusBadRequest, "Validation", "A team without access to the workspace has no default dashboard there")
		}
		id, _ := dashboard.(string)
		access.setDefault(team, workspace, id)
		access.mu.Lock()
		defer access.mu.Unlock()
		return fakeapi.JSON(access.grantView(team, workspace))
	})
	api.Handle("PUT /v1/teams/{id}/workspaces/{workspace}/report-defaults", func(r fakeapi.Request) fakeapi.Response {
		team, workspace := r.PathValue("id"), r.PathValue("workspace")
		filter, filterSent := r.Body["savedFilterId"]
		amount, amountSent := r.Body["costAmount"]
		if !filterSent || !amountSent {
			return fakeapi.Problem(http.StatusBadRequest, "Validation", "savedFilterId and costAmount are both required, null to clear")
		}
		level := access.level(team, workspace)
		if level == "" {
			return fakeapi.NotFound()
		}
		if (filter != nil || amount != nil) && level == "noAccess" {
			return fakeapi.Problem(http.StatusBadRequest, "Validation", "A team without access to the workspace has no report defaults there")
		}
		filterID, _ := filter.(string)
		amountName, _ := amount.(string)
		access.setReportDefault(team, workspace, filterID, amountName)
		access.mu.Lock()
		defer access.mu.Unlock()
		return fakeapi.JSON(access.grantView(team, workspace))
	})
	api.Handle("DELETE /v1/teams/{id}/workspaces/{workspace}", func(r fakeapi.Request) fakeapi.Response {
		if access.level(r.PathValue("id"), r.PathValue("workspace")) == "" {
			return fakeapi.NotFound()
		}
		access.remove(r.PathValue("id"), r.PathValue("workspace"))
		return fakeapi.NoContent()
	})
	return access
}

func teamConfig(api *fakeapi.Server, name, level string) string {
	config := api.ProviderBlock() + fmt.Sprintf(`
resource "costfluent_team" "t" {
  name = %q
}
`, name)
	if level != "" {
		config += fmt.Sprintf(`
resource "costfluent_team_workspace_access" "a" {
  team_id      = costfluent_team.t.id
  workspace_id = %q
  access_level = %q
}
`, teamWorkspace, level)
	}
	return config
}

func teamOnlyID(t *testing.T, api *fakeapi.Server) string {
	t.Helper()
	ids := api.IDs("/v1/teams")
	if len(ids) != 1 {
		t.Fatalf("teams = %v, want one", ids)
	}
	return ids[0]
}

func TestTeamAndWorkspaceAccessLifecycle(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	access := teamFake(api)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{
				Config: teamConfig(api, "Platform", "canView"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("costfluent_team.t", "name", "Platform"),
					resource.TestCheckResourceAttr("costfluent_team.t", "created_at", "2026-10-01T09:30:00Z"),
					resource.TestMatchResourceAttr("costfluent_team.t", "id", regexp.MustCompile(`^team_.{22}$`)),
					resource.TestCheckResourceAttr("costfluent_team_workspace_access.a", "access_level", "canView"),
					func(*terraform.State) error {
						team := teamOnlyID(t, api)
						if got := access.level(team, teamWorkspace); got != "canView" {
							return fmt.Errorf("access = %v", access.levels)
						}
						return nil
					},
				),
			},
			{
				Config: teamConfig(api, "Platform engineering", "canEdit"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("costfluent_team.t", "name", "Platform engineering"),
					resource.TestCheckResourceAttr("costfluent_team_workspace_access.a", "access_level", "canEdit"),
					func(*terraform.State) error {
						team := teamOnlyID(t, api)
						rename := api.LastRequest(http.MethodPut, "/v1/teams/"+team)
						if rename.Body["name"] != "Platform engineering" {
							return fmt.Errorf("rename body = %s", rename.Raw)
						}
						if access.level(team, teamWorkspace) != "canEdit" {
							return fmt.Errorf("access = %v", access.levels)
						}
						return nil
					},
				),
			},
			{
				ResourceName:      "costfluent_team.t",
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				ResourceName:      "costfluent_team_workspace_access.a",
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: func(*terraform.State) (string, error) {
					return teamOnlyID(t, api) + ":" + teamWorkspace, nil
				},
			},
		},
		CheckDestroy: func(*terraform.State) error {
			if ids := api.IDs("/v1/teams"); len(ids) != 0 {
				return fmt.Errorf("teams left after destroy: %v", ids)
			}
			return nil
		},
	})
}

func TestTeamWorkspaceAccessRemovedOutsideTerraformIsSetAgain(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	access := teamFake(api)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{Config: teamConfig(api, "Platform", "canView")},
			{
				PreConfig:          func() { access.remove(teamOnlyID(t, api), teamWorkspace) },
				Config:             teamConfig(api, "Platform", "canView"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
		},
	})
}

// grantConfig is a grant of level on a team Terraform does not manage, so removing or destroying
// it reaches only the grant and the team outlives it.
func grantConfig(api *fakeapi.Server, team, level string) string {
	return api.ProviderBlock() + fmt.Sprintf(`
resource "costfluent_team_workspace_access" "a" {
  team_id      = %q
  workspace_id = %q
  access_level = %q
}
`, team, teamWorkspace, level)
}

// writes is every request but a read the fake has received, as "METHOD path".
func writes(api *fakeapi.Server) []string {
	var out []string
	for _, r := range api.Requests("", "") {
		if r.Method != http.MethodGet {
			out = append(out, r.Method+" "+r.Path)
		}
	}
	return out
}

// cannotReadGrants matches the refresh refused because the token cannot see a team's grants.
var cannotReadGrants = lacksCapability("Failed to read team workspace access", costfluent.CapabilityViewWorkspace)

// A token without viewWorkspace is listed none of a team's grants, so a grant missing from the list
// is not one removed: the refresh fails naming the capability, writes nothing and keeps the grant.
func TestTeamWorkspaceAccessIsKeptWhenTheTokenCannotViewWorkspaces(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	access := teamFake(api)
	var before int

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{Config: teamConfig(api, "Platform", "canEdit")},
			{
				PreConfig: func() {
					before = len(writes(api))
					api.Me(without(costfluent.CapabilityViewWorkspace))
				},
				Config:      teamConfig(api, "Platform", "canEdit"),
				PlanOnly:    true,
				ExpectError: cannotReadGrants,
			},
			{
				Config:      teamConfig(api, "Platform", "canEdit"),
				ExpectError: cannotReadGrants,
			},
			{
				PreConfig: func() {
					if sent := writes(api)[before:]; len(sent) != 0 {
						t.Errorf("the API received %v although the refresh failed", sent)
					}
					if got := access.level(teamOnlyID(t, api), teamWorkspace); got != "canEdit" {
						t.Errorf("access = %q, want canEdit kept", got)
					}
					api.Me(without())
				},
				Config:   teamConfig(api, "Platform", "canEdit"),
				PlanOnly: true,
			},
		},
	})
}

// Removing or destroying a grant under a token without viewWorkspace fails naming it, rather than
// succeeding without a DELETE while the team keeps its access; with the capability, both revoke.
func TestTeamWorkspaceAccessRemovedUnderATokenWithoutViewWorkspaceIsNotSilentlyKept(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	access := teamFake(api)
	team := api.NextID("team_")
	api.Put("/v1/teams", team, map[string]any{"name": "Platform", "isSystemTeam": false, "memberCount": 0})
	grant := "/v1/teams/" + team + "/workspaces/" + teamWorkspace
	held := func(deletes int, level string) error {
		if sent := len(api.Requests(http.MethodDelete, grant)); sent != deletes {
			return fmt.Errorf("DELETE %s sent %d times, want %d", grant, sent, deletes)
		}
		if got := access.level(team, teamWorkspace); got != level {
			return fmt.Errorf("access = %q, want %q", got, level)
		}
		return nil
	}
	narrow := func() { api.Me(without(costfluent.CapabilityViewWorkspace)) }
	// wide checks the narrow step kept the grant, then goes back to a token carrying viewWorkspace.
	wide := func(deletes int, level string) func() {
		return func() {
			if err := held(deletes, level); err != nil {
				t.Error(err)
			}
			api.Me(without())
		}
	}

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{Config: grantConfig(api, team, "canEdit")},
			{PreConfig: narrow, Config: api.ProviderBlock(), ExpectError: cannotReadGrants},
			{
				PreConfig: wide(0, "canEdit"),
				Config:    api.ProviderBlock(),
				Check:     func(*terraform.State) error { return held(1, "") },
			},
			{Config: grantConfig(api, team, "canView")},
			{PreConfig: narrow, Config: grantConfig(api, team, "canView"), Destroy: true, ExpectError: cannotReadGrants},
			{PreConfig: wide(1, "canView"), Config: grantConfig(api, team, "canView"), PlanOnly: true},
		},
		CheckDestroy: func(*terraform.State) error { return held(2, "") },
	})
}

// outOfScope is what GET /v1/workspaces/{id} answers for an existing workspace outside the token's
// scope; a workspace that is gone answers 404 instead, before the scope is checked.
func outOfScope() fakeapi.Response {
	return fakeapi.Problem(http.StatusForbidden, "forbidden", "The workspace is outside this token's scope")
}

// A token bounded by a member who is not an Owner, or a workspace token, carries viewWorkspace but is
// listed only the grants on the workspaces it can view, so a grant missing from the list on any other
// workspace is not one removed: a refresh keeps it with its level, and removing it from configuration
// and destroying it each send the DELETE. Reading the workspace answers forbidden (403) for such a token.
func TestTeamWorkspaceAccessOnAWorkspaceTheTokenCannotViewIsKept(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	access := teamFake(api)
	team := api.NextID("team_")
	api.Put("/v1/teams", team, map[string]any{"name": "Platform", "isSystemTeam": false, "memberCount": 0})
	grant := "/v1/teams/" + team + "/workspaces/" + teamWorkspace
	held := func(deletes int, level string) error {
		if sent := len(api.Requests(http.MethodDelete, grant)); sent != deletes {
			return fmt.Errorf("DELETE %s sent %d times, want %d", grant, sent, deletes)
		}
		if got := access.level(team, teamWorkspace); got != level {
			return fmt.Errorf("access = %q, want %q", got, level)
		}
		return nil
	}
	kept := func(level string) resource.TestCheckFunc {
		return resource.ComposeAggregateTestCheckFunc(
			resource.TestCheckResourceAttr("costfluent_team_workspace_access.a", "access_level", level),
			func(*terraform.State) error { return held(0, level) },
		)
	}

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{Config: grantConfig(api, team, "canEdit")},
			{
				PreConfig:    func() { access.hide(teamWorkspace, outOfScope()) },
				RefreshState: true,
				Check:        kept("canEdit"),
			},
			{Config: grantConfig(api, team, "canEdit"), PlanOnly: true},
			{Config: api.ProviderBlock(), Check: func(*terraform.State) error { return held(1, "") }},
			{Config: grantConfig(api, team, "canView")},
			{
				RefreshState: true,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("costfluent_team_workspace_access.a", "access_level", "canView"),
					func(*terraform.State) error { return held(1, "canView") },
				),
			},
		},
		CheckDestroy: func(*terraform.State) error { return held(2, "") },
	})
}

// A 404 on the workspace means it is gone, its grants with it, so a grant missing from the listing
// is a removed one under any token, an Owner's included: it leaves state, Terraform would create it
// again, and nothing sends a DELETE for it.
func TestTeamWorkspaceAccessOnADeletedWorkspaceLeavesState(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	access := teamFake(api)
	team := api.NextID("team_")
	api.Put("/v1/teams", team, map[string]any{"name": "Platform", "isSystemTeam": false, "memberCount": 0})
	grant := "/v1/teams/" + team + "/workspaces/" + teamWorkspace
	noDelete := func(*terraform.State) error {
		if sent := len(api.Requests(http.MethodDelete, grant)); sent != 0 {
			return fmt.Errorf("DELETE %s sent %d times, want none", grant, sent)
		}
		return nil
	}

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{Config: grantConfig(api, team, "canEdit")},
			{
				PreConfig: func() {
					access.remove(team, teamWorkspace)
					access.hide(teamWorkspace, fakeapi.NotFound())
				},
				RefreshState:       true,
				ExpectNonEmptyPlan: true,
				Check: resource.ComposeAggregateTestCheckFunc(
					func(s *terraform.State) error {
						if _, ok := s.RootModule().Resources["costfluent_team_workspace_access.a"]; ok {
							return fmt.Errorf("costfluent_team_workspace_access.a is still in state")
						}
						return nil
					},
					noDelete,
				),
			},
			{Config: grantConfig(api, team, "canEdit"), PlanOnly: true, ExpectNonEmptyPlan: true},
		},
		CheckDestroy: noDelete,
	})
}

// A grant whose team is gone leaves state even on a workspace the token cannot view: the team's
// listing answering 404 proves the grant gone with it.
func TestTeamWorkspaceAccessOfADeletedTeamLeavesStateOnAnUnseenWorkspace(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	access := teamFake(api)
	team := api.NextID("team_")
	api.Put("/v1/teams", team, map[string]any{"name": "Platform", "isSystemTeam": false, "memberCount": 0})

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{Config: grantConfig(api, team, "canEdit")},
			{
				PreConfig: func() {
					access.hide(teamWorkspace, outOfScope())
					api.Remove("/v1/teams", team)
				},
				Config:             grantConfig(api, team, "canEdit"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
		},
	})
}

// A grant missing from the listing whose workspace cannot be read for another reason fails the
// refresh rather than guessing either way, and keeps the grant.
func TestTeamWorkspaceAccessFailsWhenItsWorkspaceCannotBeRead(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	access := teamFake(api)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{Config: teamConfig(api, "Platform", "canEdit")},
			{
				PreConfig: func() {
					access.hide(teamWorkspace, fakeapi.Problem(http.StatusBadRequest, "bad_request", "The workspace ID is malformed"))
				},
				Config:      teamConfig(api, "Platform", "canEdit"),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`Failed to read team workspace access`),
			},
			{
				PreConfig: func() {
					if got := access.level(teamOnlyID(t, api), teamWorkspace); got != "canEdit" {
						t.Errorf("access = %q, want canEdit kept", got)
					}
					access.mu.Lock()
					delete(access.unseen, teamWorkspace)
					access.mu.Unlock()
				},
				Config:   teamConfig(api, "Platform", "canEdit"),
				PlanOnly: true,
			},
		},
	})
}

// Importing a grant on a workspace the token cannot view fails naming the workspace, rather than
// importing a grant whose level it cannot read or calling it a non-existent remote object; on a
// workspace that is gone (404) the grant is one, and Terraform says so.
func TestTeamWorkspaceAccessImportOnAWorkspaceTheTokenCannotViewNamesIt(t *testing.T) {
	t.Parallel()
	for name, run := range map[string]struct {
		answer fakeapi.Response
		want   *regexp.Regexp
	}{
		"forbidden": {outOfScope(), regexp.MustCompile(`cannot view workspace\s+` + teamWorkspace)},
		"not found": {fakeapi.NotFound(), regexp.MustCompile(`Cannot import non-existent remote object`)},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			api := fakeapi.New(t)
			access := teamFake(api)

			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: factories,
				Steps: []resource.TestStep{
					{Config: teamConfig(api, "Platform", "canView")},
					{
						PreConfig:    func() { access.hide(teamWorkspace, run.answer) },
						ResourceName: "costfluent_team_workspace_access.a",
						ImportState:  true,
						ImportStateIdFunc: func(*terraform.State) (string, error) {
							return teamOnlyID(t, api) + ":" + teamWorkspace, nil
						},
						ExpectError: run.want,
					},
				},
			})
		})
	}
}

// Importing a grant under a token without viewWorkspace names the capability, rather than calling
// a grant the API holds a non-existent remote object.
func TestTeamWorkspaceAccessImportUnderATokenWithoutViewWorkspaceNamesIt(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	teamFake(api)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{Config: teamConfig(api, "Platform", "canView")},
			{
				PreConfig:    func() { api.Me(without(costfluent.CapabilityViewWorkspace)) },
				ResourceName: "costfluent_team_workspace_access.a",
				ImportState:  true,
				ImportStateIdFunc: func(*terraform.State) (string, error) {
					return teamOnlyID(t, api) + ":" + teamWorkspace, nil
				},
				ExpectError: cannotReadGrants,
			},
			{
				PreConfig: func() { api.Me(without()) },
				Config:    teamConfig(api, "Platform", "canView"),
				PlanOnly:  true,
			},
		},
	})
}

// teamDefaultDashboardConfig is a team granted level on the workspace, with dashboard as its default
// there when not empty.
func teamDefaultDashboardConfig(api *fakeapi.Server, level, dashboard string) string {
	attr := ""
	if dashboard != "" {
		attr = fmt.Sprintf("  default_dashboard_id = %q\n", dashboard)
	}
	return api.ProviderBlock() + fmt.Sprintf(`
resource "costfluent_team" "t" {
  name = "Platform"
}

resource "costfluent_team_workspace_access" "a" {
  team_id      = costfluent_team.t.id
  workspace_id = %q
  access_level = %q
%s}
`, teamWorkspace, level, attr)
}

func TestTeamWorkspaceAccessDefaultDashboard(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	access := teamFake(api)
	const first, second, console = "dsh_0000000000000000000001", "dsh_0000000000000000000002", "dsh_0000000000000000000003"
	grant := func() string { return "/v1/teams/" + teamOnlyID(t, api) + "/workspaces/" + teamWorkspace }

	// sent checks every default-dashboard call so far, by the dashboardId each sent, nil for a clear,
	// and how many times the access level was set.
	sent := func(levelCalls int, dashboards ...any) resource.TestCheckFunc {
		return func(*terraform.State) error {
			if calls := api.Requests(http.MethodPut, grant()); len(calls) != levelCalls {
				return fmt.Errorf("access level set %d times, want %d", len(calls), levelCalls)
			}
			calls := api.Requests(http.MethodPut, grant()+"/default-dashboard")
			if len(calls) != len(dashboards) {
				return fmt.Errorf("default-dashboard called %d times, want %d", len(calls), len(dashboards))
			}
			for i, call := range calls {
				if value, ok := call.Body["dashboardId"]; !ok || value != dashboards[i] {
					return fmt.Errorf("default-dashboard call %d sent %s, want dashboardId %v", i, call.Raw, dashboards[i])
				}
			}
			return nil
		}
	}
	stored := func(level, dashboard string) resource.TestCheckFunc {
		return func(*terraform.State) error {
			team := teamOnlyID(t, api)
			if got := access.level(team, teamWorkspace); got != level {
				return fmt.Errorf("access level = %q, want %q", got, level)
			}
			if got := access.defaultDashboard(team, teamWorkspace); got != dashboard {
				return fmt.Errorf("default dashboard = %q, want %q", got, dashboard)
			}
			return nil
		}
	}

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{
				// The API refuses a default on a noAccess grant, so the plan does, before the grant is written.
				Config:      teamDefaultDashboardConfig(api, "noAccess", first),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`No default dashboard without access`),
			},
			{
				Config: teamDefaultDashboardConfig(api, "canView", first),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("costfluent_team_workspace_access.a", "default_dashboard_id", first),
					sent(1, first),
					stored("canView", first),
				),
			},
			{
				ResourceName:      "costfluent_team_workspace_access.a",
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: func(*terraform.State) (string, error) {
					return teamOnlyID(t, api) + ":" + teamWorkspace, nil
				},
			},
			{
				Config: teamDefaultDashboardConfig(api, "canView", second),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("costfluent_team_workspace_access.a", "default_dashboard_id", second),
					sent(1, first, second),
					stored("canView", second),
				),
			},
			{
				// The access call keeps the default, so a level change sends no default call.
				Config: teamDefaultDashboardConfig(api, "canEdit", second),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("costfluent_team_workspace_access.a", "access_level", "canEdit"),
					resource.TestCheckResourceAttr("costfluent_team_workspace_access.a", "default_dashboard_id", second),
					sent(2, first, second),
					stored("canEdit", second),
				),
			},
			{
				PreConfig:          func() { access.setDefault(teamOnlyID(t, api), teamWorkspace, console) },
				Config:             teamDefaultDashboardConfig(api, "canEdit", second),
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
			{
				Config: teamDefaultDashboardConfig(api, "canEdit", ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr("costfluent_team_workspace_access.a", "default_dashboard_id"),
					sent(2, first, second, nil),
					stored("canEdit", ""),
				),
			},
		},
	})
}

// A grant whose default cannot be set, created or updated, is still recorded with the level
// written and the default it had, so the next apply sets the default rather than losing the grant.
func TestTeamWorkspaceAccessDefaultDashboardFailureKeepsTheGrant(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	access := teamFake(api)
	const missing = "dsh_0000000000000000000009"
	failNext := func() {
		api.FailNext(http.MethodPut, "/v1/teams/"+teamOnlyID(t, api)+"/workspaces/"+teamWorkspace+"/default-dashboard",
			fakeapi.Problem(http.StatusNotFound, "not_found", "Dashboard "+missing+" was not found"))
	}
	written := func(level string) func() {
		return func() {
			team := teamOnlyID(t, api)
			if got := access.level(team, teamWorkspace); got != level {
				t.Fatalf("access level = %q, want the %s written before the default failed", got, level)
			}
			if got := access.defaultDashboard(team, teamWorkspace); got != "" {
				t.Fatalf("default dashboard = %q, want none", got)
			}
		}
	}
	failed := regexp.MustCompile(`Failed to set the team's default dashboard(.|\n)*was not found`)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{Config: teamConfig(api, "Platform", "")},
			{
				PreConfig:   failNext,
				Config:      teamDefaultDashboardConfig(api, "canView", missing),
				ExpectError: failed,
			},
			{
				PreConfig:          written("canView"),
				Config:             teamDefaultDashboardConfig(api, "canView", missing),
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
			{Config: teamDefaultDashboardConfig(api, "canView", "")},
			{
				PreConfig:   failNext,
				Config:      teamDefaultDashboardConfig(api, "canEdit", missing),
				ExpectError: failed,
			},
			{
				PreConfig:          written("canEdit"),
				Config:             teamDefaultDashboardConfig(api, "canEdit", missing),
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
		},
	})
}

func TestTeamDeletedOutsideTerraformIsRecreated(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	teamFake(api)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{Config: teamConfig(api, "Platform", "")},
			{
				PreConfig:          func() { api.Remove("/v1/teams", teamOnlyID(t, api)) },
				Config:             teamConfig(api, "Platform", ""),
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
		},
	})
}

func TestTeamCreateFailureSurfacesTheAPIError(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	teamFake(api)
	api.FailNext(http.MethodPost, "/v1/teams", fakeapi.Problem(http.StatusConflict, "Conflict", "Team 'Platform' already exists"))

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{
				Config:      teamConfig(api, "Platform", ""),
				ExpectError: regexp.MustCompile(`Failed to create team(.|\n)*already exists`),
			},
		},
	})
}

func TestTeamCapabilityRefusalNamesTheCapability(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	teamFake(api)
	teams := func() string { return "/v1/teams" }
	team := func() string { return "/v1/teams/" + teamOnlyID(t, api) }

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{
				PreConfig:   refuseNext(api, http.MethodPost, teams, costfluent.CapabilityCreateTeam),
				Config:      teamConfig(api, "Platform", ""),
				ExpectError: lacksCapability("Failed to create team", costfluent.CapabilityCreateTeam),
			},
			{Config: teamConfig(api, "Platform", "")},
			{
				PreConfig:   refuseNext(api, http.MethodPut, team, costfluent.CapabilityManageTeam),
				Config:      teamConfig(api, "Renamed", ""),
				ExpectError: lacksCapability("Failed to update team", costfluent.CapabilityManageTeam),
			},
			{
				PreConfig:   refuseNext(api, http.MethodDelete, team, costfluent.CapabilityDeleteTeam),
				Config:      teamConfig(api, "Platform", ""),
				Destroy:     true,
				ExpectError: lacksCapability("Failed to delete team", costfluent.CapabilityDeleteTeam),
			},
		},
		CheckDestroy: func(*terraform.State) error {
			if ids := api.IDs("/v1/teams"); len(ids) != 0 {
				return fmt.Errorf("teams left after destroy: %v", ids)
			}
			return nil
		},
	})
}

func TestTeamWorkspaceAccessCapabilityRefusalNamesTheCapability(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	access := teamFake(api)
	grant := func() string { return "/v1/teams/" + teamOnlyID(t, api) + "/workspaces/" + teamWorkspace }

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{Config: teamConfig(api, "Platform", "")},
			{
				PreConfig:   refuseNext(api, http.MethodPut, grant, costfluent.CapabilityManageWorkspaceAccess),
				Config:      teamConfig(api, "Platform", "canView"),
				ExpectError: lacksCapability("Failed to set team workspace access", costfluent.CapabilityManageWorkspaceAccess),
			},
			{Config: teamConfig(api, "Platform", "canView")},
			{
				PreConfig:   refuseNext(api, http.MethodDelete, grant, costfluent.CapabilityManageWorkspaceAccess),
				Config:      teamConfig(api, "Platform", ""),
				ExpectError: lacksCapability("Failed to remove team workspace access", costfluent.CapabilityManageWorkspaceAccess),
			},
		},
		CheckDestroy: func(*terraform.State) error {
			if ids := api.IDs("/v1/teams"); len(ids) != 0 {
				return fmt.Errorf("teams left after destroy: %v", ids)
			}
			access.mu.Lock()
			defer access.mu.Unlock()
			for team, levels := range access.levels {
				if len(levels) != 0 {
					return fmt.Errorf("team %s keeps workspace access after destroy: %v", team, levels)
				}
			}
			return nil
		},
	})
}

func TestTeamWorkspaceAccessRefusesAnUnknownLevelAndABadImportID(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	teamFake(api)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{
				Config:      teamConfig(api, "Platform", "admin"),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`value must be one of`),
			},
			{
				Config:        teamConfig(api, "Platform", "canView"),
				ResourceName:  "costfluent_team_workspace_access.a",
				ImportState:   true,
				ImportStateId: "team_only",
				ExpectError:   regexp.MustCompile(`Invalid import ID`),
			},
		},
	})
}

func TestTeamAPIErrorsBecomeDiagnostics(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	teamFake(api)
	fail := func(method, path, detail string) func() {
		return func() { api.FailNext(method, path, fakeapi.Problem(http.StatusConflict, "Conflict", detail)) }
	}
	team := func() string { return "/v1/teams/" + teamOnlyID(t, api) }

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{Config: teamConfig(api, "Platform", "")},
			{
				PreConfig:   func() { fail(http.MethodPut, team(), "Cannot rename system team")() },
				Config:      teamConfig(api, "Renamed", ""),
				ExpectError: regexp.MustCompile(`Failed to update team(.|\n)*Cannot rename`),
			},
			{
				PreConfig:   func() { fail(http.MethodPut, team()+"/workspaces/"+teamWorkspace, "Workspace is gone")() },
				Config:      teamConfig(api, "Platform", "canView"),
				ExpectError: regexp.MustCompile(`Failed to set team workspace access(.|\n)*Workspace is gone`),
			},
			{Config: teamConfig(api, "Platform", "canView")},
			{
				PreConfig:   func() { fail(http.MethodPut, team()+"/workspaces/"+teamWorkspace, "Workspace is gone")() },
				Config:      teamConfig(api, "Platform", "canEdit"),
				ExpectError: regexp.MustCompile(`Failed to set team workspace access(.|\n)*Workspace is gone`),
			},
			{
				PreConfig:   func() { fail(http.MethodGet, team()+"/workspaces", "Access is being rebuilt")() },
				Config:      teamConfig(api, "Platform", "canView"),
				ExpectError: regexp.MustCompile(`Failed to read team workspace access(.|\n)*being rebuilt`),
			},
			{
				PreConfig:   func() { fail(http.MethodGet, team(), "Team is locked")() },
				Config:      teamConfig(api, "Platform", "canView"),
				ExpectError: regexp.MustCompile(`Failed to read team(.|\n)*Team is locked`),
			},
			{
				PreConfig:   func() { fail(http.MethodDelete, team()+"/workspaces/"+teamWorkspace, "Access is in use")() },
				Config:      teamConfig(api, "Platform", ""),
				ExpectError: regexp.MustCompile(`Failed to remove team workspace access(.|\n)*in use`),
			},
			{Config: teamConfig(api, "Platform", "")},
			{
				PreConfig:   func() { fail(http.MethodDelete, team(), "Cannot delete system team")() },
				Config:      api.ProviderBlock(),
				ExpectError: regexp.MustCompile(`Failed to delete team(.|\n)*Cannot delete`),
			},
		},
	})
}

// teamSettingsConfig is a team with the description and visibility given, each left out of the
// configuration when empty.
func teamSettingsConfig(api *fakeapi.Server, description, visibility string) string {
	attrs := ""
	if description != "" {
		attrs += fmt.Sprintf("  description = %q\n", description)
	}
	if visibility != "" {
		attrs += fmt.Sprintf("  visibility  = %q\n", visibility)
	}
	return api.ProviderBlock() + fmt.Sprintf(`
resource "costfluent_team" "t" {
  name = "Payments"
%s}
`, attrs)
}

// lastTeamWrite is the newest create (POST) or update (PUT) request of the only team.
func lastTeamWrite(t *testing.T, api *fakeapi.Server, method string) fakeapi.Request {
	t.Helper()
	path := "/v1/teams"
	if method == http.MethodPut {
		path += "/" + teamOnlyID(t, api)
	}
	return api.LastRequest(method, path)
}

func TestTeamDescriptionAndVisibility(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	teamFake(api)
	stored := func(field string, want any) resource.TestCheckFunc {
		return func(*terraform.State) error {
			obj, _ := api.Get("/v1/teams", teamOnlyID(t, api))
			if obj[field] != want {
				return fmt.Errorf("stored %s = %v, want %v", field, obj[field], want)
			}
			return nil
		}
	}

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{
				Config: teamSettingsConfig(api, "Owns the card processor", "members"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("costfluent_team.t", "description", "Owns the card processor"),
					resource.TestCheckResourceAttr("costfluent_team.t", "visibility", "members"),
					func(*terraform.State) error {
						create := lastTeamWrite(t, api, http.MethodPost)
						if create.Body["description"] != "Owns the card processor" || create.Body["visibility"] != "members" {
							return fmt.Errorf("create body = %s", create.Raw)
						}
						return nil
					},
					stored("visibility", "members"),
				),
			},
			{
				ResourceName:      "costfluent_team.t",
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				// Removing both attributes clears the description and keeps the visibility.
				Config: teamSettingsConfig(api, "", ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr("costfluent_team.t", "description"),
					resource.TestCheckResourceAttr("costfluent_team.t", "visibility", "members"),
					func(*terraform.State) error {
						update := lastTeamWrite(t, api, http.MethodPut)
						if description, sent := update.Body["description"]; !sent || description != "" {
							return fmt.Errorf("update body = %s, want an empty description", update.Raw)
						}
						return nil
					},
					stored("description", nil),
					stored("visibility", "members"),
				),
			},
			{
				Config: teamSettingsConfig(api, "Runs payments", "organization"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("costfluent_team.t", "description", "Runs payments"),
					resource.TestCheckResourceAttr("costfluent_team.t", "visibility", "organization"),
					stored("description", "Runs payments"),
					stored("visibility", "organization"),
				),
			},
		},
	})
}

func TestTeamWithoutDescriptionOrVisibilitySendsNeitherAndReadsTheDefault(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	teamFake(api)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{{
			Config: teamSettingsConfig(api, "", ""),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckNoResourceAttr("costfluent_team.t", "description"),
				resource.TestCheckResourceAttr("costfluent_team.t", "visibility", "organization"),
				func(*terraform.State) error {
					create := lastTeamWrite(t, api, http.MethodPost)
					for _, field := range []string{"description", "visibility"} {
						if _, sent := create.Body[field]; sent {
							return fmt.Errorf("create body = %s, sent %s", create.Raw, field)
						}
					}
					return nil
				},
			),
		}},
	})
}

// A description set outside Terraform is drift the next apply removes; a visibility changed
// outside it, where the configuration leaves it unset, is the team's to keep.
func TestTeamSettingsChangedOutsideTerraform(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	teamFake(api)
	edit := func(field string, value any) func() {
		return func() {
			api.Update("/v1/teams", teamOnlyID(t, api), func(obj map[string]any) { obj[field] = value })
		}
	}

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{Config: teamSettingsConfig(api, "", "")},
			{
				PreConfig: edit("visibility", "members"),
				Config:    teamSettingsConfig(api, "", ""),
				PlanOnly:  true,
			},
			{
				PreConfig:          edit("description", "Set in the console"),
				Config:             teamSettingsConfig(api, "", ""),
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
			{
				Config: teamSettingsConfig(api, "", ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr("costfluent_team.t", "description"),
					resource.TestCheckResourceAttr("costfluent_team.t", "visibility", "members"),
				),
			},
		},
	})
}

// The API trims a description and stores a blank one as none, so one it would change is refused at
// plan; applied, the state would never match what the API answers.
func TestTeamRefusesADescriptionTheAPIWouldTrim(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	teamFake(api)
	surrounded := regexp.MustCompile(`must not start or end with whitespace`)
	config := func(description string) string {
		return api.ProviderBlock() + `
resource "costfluent_team" "t" {
  name        = "Payments"
  description = ` + description + `
}
`
	}

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{Config: config("<<EOT\nRuns payments\nEOT"), PlanOnly: true, ExpectError: surrounded},
			{Config: config(`"   "`), PlanOnly: true, ExpectError: surrounded},
			{Config: config(`" Runs payments"`), PlanOnly: true, ExpectError: surrounded},
			{Config: config(`"Runs payments\u00a0"`), PlanOnly: true, ExpectError: surrounded},
			{Config: config(`"Runs payments\u2028"`), PlanOnly: true, ExpectError: surrounded},
			// The vertical tab and U+0085 are whitespace to the API but not to Go's \s.
			{Config: config(`"Runs payments\u000b"`), PlanOnly: true, ExpectError: surrounded},
			{Config: config(`"\u0085Runs payments"`), PlanOnly: true, ExpectError: surrounded},
			{
				// A line break inside is the team's to keep.
				Config: config(`"Runs payments\nand refunds"`),
				Check:  resource.TestCheckResourceAttr("costfluent_team.t", "description", "Runs payments\nand refunds"),
			},
			{
				// A heredoc without its last line break is accepted as written.
				Config: config("chomp(<<EOT\nRuns payments\nEOT\n)"),
				Check:  resource.TestCheckResourceAttr("costfluent_team.t", "description", "Runs payments"),
			},
		},
	})
}

func TestTeamRefusesAnEmptyDescriptionAndAnUnknownVisibility(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	teamFake(api)
	tooLong := strings.Repeat("a", 501)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{
				Config: api.ProviderBlock() + `
resource "costfluent_team" "t" {
  name        = "Payments"
  description = ""
}
`,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`must be 1 to 500 characters`),
			},
			{
				Config:      teamSettingsConfig(api, tooLong, ""),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`must be 1 to 500 characters`),
			},
			{
				// The API counts UTF-16 units: an emoji is two, so 251 of them are 502.
				Config:      teamSettingsConfig(api, strings.Repeat("\U0001F4B6", 251), ""),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`must be 1 to 500 characters`),
			},
			{
				Config:      teamSettingsConfig(api, "", "private"),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`value must be one of`),
			},
			{
				// 500 characters the API accepts, 100 of them umlauts, are 600 bytes.
				Config: teamSettingsConfig(api, strings.Repeat("ä", 100)+strings.Repeat("a", 400), ""),
				Check:  resource.TestCheckResourceAttr("costfluent_team.t", "description", strings.Repeat("ä", 100)+strings.Repeat("a", 400)),
			},
			{
				// 250 emoji are the API's 500 units.
				Config: teamSettingsConfig(api, strings.Repeat("\U0001F4B6", 250), ""),
				Check:  resource.TestCheckResourceAttr("costfluent_team.t", "description", strings.Repeat("\U0001F4B6", 250)),
			},
		},
	})
}

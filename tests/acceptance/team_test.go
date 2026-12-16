package acceptance

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/costfluent/terraform-provider-costfluent/internal/costfluent"
	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// testAccUseAdminKey runs the test with COSTFLUENT_ACC_ADMIN_API_KEY, an organization token that
// also administers teams and apps, which the "Read and write" preset in COSTFLUENT_API_KEY does not.
func testAccUseAdminKey(t *testing.T) {
	t.Helper()
	t.Setenv("COSTFLUENT_API_KEY", testAccRequireEnv(t, "COSTFLUENT_ACC_ADMIN_API_KEY", "an organization token that administers teams and apps"))
}

func teamExists(ctx context.Context, c *costfluent.Client, _, id string) (bool, error) {
	_, err := c.GetTeam(ctx, id)
	if costfluent.IsNotFound(err) {
		return false, nil
	}
	return err == nil, err
}

func TestAccTeam_withWorkspaceAccess(t *testing.T) {
	testAccUseAdminKey(t)
	rName := acctest.RandomWithPrefix("tf-acc-test")
	var team trackedObject

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckGone("costfluent_team", teamExists),
		Steps: []resource.TestStep{
			{
				Config: testAccTeamConfig(rName, rName, "canView", "first"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("costfluent_team.test", "name", rName),
					resource.TestCheckResourceAttrSet("costfluent_team.test", "created_at"),
					resource.TestCheckResourceAttr("costfluent_team_workspace_access.test", "access_level", "canView"),
					resource.TestCheckResourceAttrPair("costfluent_team_workspace_access.test", "default_dashboard_id",
						"costfluent_dashboard.first", "id"),
					testAccCheckTeamAccess("costfluent_team.test", "canView", "costfluent_dashboard.first"),
					testAccRemember("costfluent_team.test", &team),
				),
			},
			{
				ResourceName:      "costfluent_team.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				ResourceName:      "costfluent_team_workspace_access.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				Config: testAccTeamConfig(rName, rName+" renamed", "canEdit", "second"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("costfluent_team.test", "name", rName+" renamed"),
					resource.TestCheckResourceAttrPair("costfluent_team_workspace_access.test", "default_dashboard_id",
						"costfluent_dashboard.second", "id"),
					testAccCheckTeamAccess("costfluent_team.test", "canEdit", "costfluent_dashboard.second"),
				),
			},
			{
				Config: testAccTeamConfig(rName, rName+" renamed", "canEdit", ""),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckNoResourceAttr("costfluent_team_workspace_access.test", "default_dashboard_id"),
					testAccCheckTeamAccess("costfluent_team.test", "canEdit", ""),
				),
			},
			{
				Config: testAccWorkspaceFixture(rName),
				Check:  testAccCheckRemoved(&team, teamExists),
			},
		},
	})
}

// A grant's default scope and amount reach the API, survive an import and a level change, and
// removing them from the configuration clears them.
func TestAccTeam_reportDefaults(t *testing.T) {
	testAccUseAdminKey(t)
	rName := acctest.RandomWithPrefix("tf-acc-test")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckGone("costfluent_team", teamExists),
		Steps: []resource.TestStep{
			{
				Config: testAccTeamReportDefaultsConfig(rName, "canView", true, "billed"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair("costfluent_team_workspace_access.test", "default_saved_filter_id",
						"costfluent_saved_filter.scope", "id"),
					resource.TestCheckResourceAttr("costfluent_team_workspace_access.test", "default_cost_amount", "billed"),
					testAccCheckTeamReportDefaults(true, "billed"),
				),
			},
			{
				ResourceName:      "costfluent_team_workspace_access.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				Config: testAccTeamReportDefaultsConfig(rName, "canEdit", true, "contracted"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("costfluent_team_workspace_access.test", "access_level", "canEdit"),
					testAccCheckTeamReportDefaults(true, "contracted"),
				),
			},
			{
				Config: testAccTeamReportDefaultsConfig(rName, "canEdit", false, ""),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckNoResourceAttr("costfluent_team_workspace_access.test", "default_saved_filter_id"),
					resource.TestCheckNoResourceAttr("costfluent_team_workspace_access.test", "default_cost_amount"),
					testAccCheckTeamReportDefaults(false, ""),
				),
			},
		},
	})
}

// testAccTeamReportDefaultsConfig grants the team level on the fixture workspace, with the
// workspace's saved filter as its default scope when scoped, and amount as its default amount when
// not empty.
func testAccTeamReportDefaultsConfig(name, level string, scoped bool, amount string) string {
	attrs := ""
	if scoped {
		attrs += "  default_saved_filter_id = costfluent_saved_filter.scope.id\n"
	}
	if amount != "" {
		attrs += fmt.Sprintf("  default_cost_amount     = %q\n", amount)
	}
	return testAccWorkspaceFixture(name) + fmt.Sprintf(`
resource "costfluent_saved_filter" "scope" {
  workspace_id = costfluent_workspace.fixture.id
  title        = "%[1]s scope"
  filter       = "costs.provider = 'aws'"
}

resource "costfluent_team" "test" {
  name = %[1]q
}

resource "costfluent_team_workspace_access" "test" {
  team_id      = costfluent_team.test.id
  workspace_id = costfluent_workspace.fixture.id
  access_level = %[2]q
%[3]s}
`, name, level, attrs)
}

// testAccCheckTeamReportDefaults reads the team back through the API and finds the fixture
// workspace with the saved filter as its scope when scoped, and amount, or none when empty.
func testAccCheckTeamReportDefaults(scoped bool, amount string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		team := s.RootModule().Resources["costfluent_team.test"].Primary.ID
		workspace := s.RootModule().Resources["costfluent_workspace.fixture"].Primary.ID
		filter := s.RootModule().Resources["costfluent_saved_filter.scope"].Primary.ID
		detail, err := testAccClient().GetTeam(context.Background(), team)
		if err != nil {
			return err
		}
		for _, a := range detail.WorkspaceAccess {
			if a.WorkspaceID != workspace {
				continue
			}
			gotFilter, gotAmount := "", ""
			if a.DefaultSavedFilterID != nil {
				gotFilter = *a.DefaultSavedFilterID
			}
			if a.DefaultCostAmount != nil {
				gotAmount = *a.DefaultCostAmount
			}
			if (gotFilter == filter) != scoped || (!scoped && gotFilter != "") || gotAmount != amount {
				return fmt.Errorf("team %s defaults on %s = %q, %q, want scoped=%v, %q", team, workspace, gotFilter, gotAmount, scoped, amount)
			}
			return nil
		}
		return fmt.Errorf("team %s has no access to %s", team, workspace)
	}
}

// A team's description and visibility reach the API, survive an import, and removing them from the
// configuration clears the description and keeps the visibility, as the API keeps an omitted one.
func TestAccTeam_descriptionAndVisibility(t *testing.T) {
	testAccUseAdminKey(t)
	rName := acctest.RandomWithPrefix("tf-acc-test")

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckGone("costfluent_team", teamExists),
		Steps: []resource.TestStep{
			{
				Config: testAccTeamSettingsConfig(rName, "Owns the card processor", "members"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("costfluent_team.test", "description", "Owns the card processor"),
					resource.TestCheckResourceAttr("costfluent_team.test", "visibility", "members"),
					testAccCheckTeamSettings("costfluent_team.test", "Owns the card processor", "members"),
				),
			},
			{
				ResourceName:      "costfluent_team.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				Config: testAccTeamSettingsConfig(rName, "", ""),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckNoResourceAttr("costfluent_team.test", "description"),
					resource.TestCheckResourceAttr("costfluent_team.test", "visibility", "members"),
					testAccCheckTeamSettings("costfluent_team.test", "", "members"),
				),
			},
			{
				Config: testAccTeamSettingsConfig(rName, "", "organization"),
				Check:  testAccCheckTeamSettings("costfluent_team.test", "", "organization"),
			},
		},
	})
}

// testAccTeamSettingsConfig is a team with the description and visibility given, each left out
// when empty.
func testAccTeamSettingsConfig(name, description, visibility string) string {
	attrs := ""
	if description != "" {
		attrs += fmt.Sprintf("  description = %q\n", description)
	}
	if visibility != "" {
		attrs += fmt.Sprintf("  visibility  = %q\n", visibility)
	}
	return fmt.Sprintf(`
resource "costfluent_team" "test" {
  name = %q
%s}
`, name, attrs)
}

// testAccCheckTeamSettings reads the team back through the API and finds the description, none
// when empty, and the visibility.
func testAccCheckTeamSettings(address, description, visibility string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		detail, err := testAccClient().GetTeam(context.Background(), s.RootModule().Resources[address].Primary.ID)
		if err != nil {
			return err
		}
		got := ""
		if detail.Description != nil {
			got = *detail.Description
		}
		if got != description || detail.Visibility != visibility {
			return fmt.Errorf("team description = %q, visibility = %q; want %q, %q", got, detail.Visibility, description, visibility)
		}
		return nil
	}
}

// The "Read and write" preset leaves team administration out, so the provider refuses a team with
// it at plan, naming the capability, before anything is created.
func TestAccTeam_readAndWriteTokenIsRefused(t *testing.T) {
	rName := acctest.RandomWithPrefix("tf-acc-test")

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckGone("costfluent_team", teamExists),
		Steps: []resource.TestStep{{
			Config: fmt.Sprintf(`
resource "costfluent_team" "test" {
  name = %q
}
`, rName),
			ExpectError: regexp.MustCompile("lacks\\s+`createTeam`"),
		}},
	})
}

// A token whose creator is no longer an Owner holds viewWorkspace but is listed only the grants on
// its creator's workspaces, so a refresh under it must keep a grant on any other workspace rather
// than drop it from state, and the destroy, back under a token that sees everything, must still send
// the DELETE. The fixtures are made through the API, not in the configuration, because the refresh
// under the bounded token reads every resource in state, and a workspace it cannot see would leave
// state and leak.
func TestAccTeam_accessKeptUnderATokenThatCannotViewItsWorkspace(t *testing.T) {
	testAccUseAdminKey(t)
	bounded := testAccRequireEnv(t, "COSTFLUENT_ACC_BOUNDED_API_KEY",
		"a token with viewMembers and viewWorkspace whose creator is an Editor")
	admin := os.Getenv("COSTFLUENT_API_KEY")
	ctx := context.Background()
	rName := acctest.RandomWithPrefix("tf-acc-test")

	// testAccClient reads COSTFLUENT_API_KEY when it is called, so each client is built once, on its key.
	adminClient := testAccClient()
	t.Setenv("COSTFLUENT_API_KEY", bounded)
	boundedClient := testAccClient()
	t.Setenv("COSTFLUENT_API_KEY", admin)

	workspace, err := adminClient.CreateWorkspace(ctx, &costfluent.CreateWorkspaceInput{Name: rName + "-ws", Currency: "EUR"})
	if err != nil {
		t.Fatalf("creating the fixture workspace: %v", err)
	}
	t.Cleanup(func() {
		if err := adminClient.DeleteWorkspace(ctx, workspace.ID); err != nil && !costfluent.IsNotFound(err) {
			t.Errorf("deleting the fixture workspace %s: %v", workspace.ID, err)
		}
	})
	// Visible to the organization: a Members-only team answers the Editor's token 404, which would
	// take the deleted-team path instead.
	team, err := adminClient.CreateTeam(ctx, &costfluent.CreateTeamInput{Name: rName, Visibility: "organization"})
	if err != nil {
		t.Fatalf("creating the fixture team: %v", err)
	}
	t.Cleanup(func() {
		if err := adminClient.DeleteTeam(ctx, team.ID); err != nil && !costfluent.IsNotFound(err) {
			t.Errorf("deleting the fixture team %s: %v", team.ID, err)
		}
	})
	// A new workspace grants Everyone the organization's default level, through which the Editor
	// would see it.
	teams, err := adminClient.ListAllTeams(ctx, 100)
	if err != nil {
		t.Fatalf("listing teams: %v", err)
	}
	everyone := slices.IndexFunc(teams, func(candidate costfluent.Team) bool { return candidate.IsSystemTeam })
	if everyone < 0 {
		t.Fatal("the organization lists no Everyone team")
	}
	if err := adminClient.SetTeamWorkspaceAccess(ctx, teams[everyone].ID, workspace.ID,
		&costfluent.SetTeamWorkspaceAccessInput{AccessLevel: "noAccess"}); err != nil {
		t.Fatalf("taking Everyone's access to the fixture workspace: %v", err)
	}

	// The case passes vacuously unless the bounded token gets the scoped listing on this workspace.
	me, err := boundedClient.GetMe(ctx)
	if err != nil {
		t.Fatalf("reading the bounded token: %v", err)
	}
	if missing := me.Missing(costfluent.CapabilityViewWorkspace, costfluent.CapabilityViewMembers); missing != nil {
		t.Fatalf("the bounded token lacks %v, so it would not get the scoped listing", missing)
	}
	if _, err := boundedClient.GetWorkspace(ctx, workspace.ID); !costfluent.IsForbidden(err) {
		t.Fatalf("the bounded token read the fixture workspace %s with %v, want forbidden (a not found would mean the "+
			"workspace is gone, which takes the removal path)", workspace.ID, err)
	}

	config := fmt.Sprintf(`
resource "costfluent_team_workspace_access" "test" {
  team_id      = %q
  workspace_id = %q
  access_level = "canView"
}
`, team.ID, workspace.ID)
	granted := func(want bool) resource.TestCheckFunc {
		return func(*terraform.State) error {
			detail, err := adminClient.GetTeam(ctx, team.ID)
			if err != nil {
				return err
			}
			got := slices.ContainsFunc(detail.WorkspaceAccess, func(a costfluent.TeamWorkspaceAccess) bool {
				return a.WorkspaceID == workspace.ID && (!want || a.AccessLevel == "canView")
			})
			if got != want {
				return fmt.Errorf("team %s access = %s, want canView on %s: %t",
					team.ID, describeTeamAccess(detail.WorkspaceAccess), workspace.ID, want)
			}
			return nil
		}
	}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             granted(false),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("costfluent_team_workspace_access.test", "access_level", "canView"),
					granted(true),
				),
			},
			{
				PreConfig: func() {
					t.Setenv("COSTFLUENT_API_KEY", bounded)
					listed, err := boundedClient.ListAllTeamWorkspaceAccess(ctx, team.ID, 100)
					if err != nil {
						t.Fatalf("listing the team's access with the bounded token: %v", err)
					}
					if slices.ContainsFunc(listed, func(a costfluent.TeamWorkspaceAccess) bool { return a.WorkspaceID == workspace.ID }) {
						t.Fatalf("the bounded token is listed the grant on %s, so the case would not reach the scoped listing", workspace.ID)
					}
				},
				RefreshState: true,
				Check:        resource.TestCheckResourceAttr("costfluent_team_workspace_access.test", "access_level", "canView"),
			},
			{
				PreConfig: func() { t.Setenv("COSTFLUENT_API_KEY", admin) },
				Config:    config,
				Check:     granted(true),
			},
		},
	})
}

// testAccTeamConfig grants the team level on the fixture workspace, which holds two dashboards, and
// makes the one named by defaultDashboard ("first" or "second") the team's default there, or none
// when it is empty.
func testAccTeamConfig(name, teamName, level, defaultDashboard string) string {
	defaultAttr := ""
	if defaultDashboard != "" {
		defaultAttr = fmt.Sprintf("  default_dashboard_id = costfluent_dashboard.%s.id\n", defaultDashboard)
	}
	return testAccWorkspaceFixture(name) + fmt.Sprintf(`
resource "costfluent_dashboard" "first" {
  workspace_id = costfluent_workspace.fixture.id
  title        = "%[1]s first"
}

resource "costfluent_dashboard" "second" {
  workspace_id = costfluent_workspace.fixture.id
  title        = "%[1]s second"
}

resource "costfluent_team" "test" {
  name = %[2]q
}

resource "costfluent_team_workspace_access" "test" {
  team_id      = costfluent_team.test.id
  workspace_id = costfluent_workspace.fixture.id
  access_level = %[3]q
%[4]s}
`, name, teamName, level, defaultAttr)
}

// testAccCheckTeamAccess reads the team back through the API and finds the fixture workspace at
// level, with the dashboard at dashboardAddress as its default, or none when that is empty.
func testAccCheckTeamAccess(address, level, dashboardAddress string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		team := s.RootModule().Resources[address].Primary.ID
		workspace := s.RootModule().Resources["costfluent_workspace.fixture"].Primary.ID
		var dashboard *string
		if dashboardAddress != "" {
			id := s.RootModule().Resources[dashboardAddress].Primary.ID
			dashboard = &id
		}
		detail, err := testAccClient().GetTeam(context.Background(), team)
		if err != nil {
			return err
		}
		if !slices.ContainsFunc(detail.WorkspaceAccess, func(a costfluent.TeamWorkspaceAccess) bool {
			return a.WorkspaceID == workspace && a.AccessLevel == level &&
				(a.DefaultDashboardID == nil) == (dashboard == nil) && (dashboard == nil || *a.DefaultDashboardID == *dashboard)
		}) {
			return fmt.Errorf("team %s access = %s, want %s on %s with default dashboard %s",
				team, describeTeamAccess(detail.WorkspaceAccess), level, workspace, describeDashboard(dashboard))
		}
		return nil
	}
}

func describeTeamAccess(grants []costfluent.TeamWorkspaceAccess) string {
	described := make([]string, len(grants))
	for i, g := range grants {
		described[i] = fmt.Sprintf("%s at %s with default dashboard %s", g.WorkspaceID, g.AccessLevel, describeDashboard(g.DefaultDashboardID))
	}
	return "[" + strings.Join(described, "; ") + "]"
}

func describeDashboard(id *string) string {
	if id == nil {
		return "none"
	}
	return *id
}

package resources_test

import (
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/costfluent/terraform-provider-costfluent/internal/fakeapi"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// teamReportDefaultsConfig is a team granted level on the workspace, with the saved filter and
// amount its new reports open on there, each left out when empty.
func teamReportDefaultsConfig(api *fakeapi.Server, level, filter, amount string) string {
	var attrs strings.Builder
	if filter != "" {
		fmt.Fprintf(&attrs, "  default_saved_filter_id = %q\n", filter)
	}
	if amount != "" {
		fmt.Fprintf(&attrs, "  default_cost_amount     = %q\n", amount)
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
`, teamWorkspace, level, attrs.String())
}

func TestTeamWorkspaceAccessReportDefaults(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	access := teamFake(api)
	const filter, other = "flt_0000000000000000000001", "flt_0000000000000000000002"
	grant := func() string { return "/v1/teams/" + teamOnlyID(t, api) + "/workspaces/" + teamWorkspace }

	// sent checks every report-defaults call so far, each by the pair it sent, nil for a clear.
	sent := func(pairs ...[2]any) resource.TestCheckFunc {
		return func(*terraform.State) error {
			calls := api.Requests(http.MethodPut, grant()+"/report-defaults")
			if len(calls) != len(pairs) {
				return fmt.Errorf("report-defaults called %d times, want %d", len(calls), len(pairs))
			}
			for i, call := range calls {
				gotFilter, filterSent := call.Body["savedFilterId"]
				gotAmount, amountSent := call.Body["costAmount"]
				if !filterSent || !amountSent || gotFilter != pairs[i][0] || gotAmount != pairs[i][1] {
					return fmt.Errorf("report-defaults call %d sent %s, want %v", i, call.Raw, pairs[i])
				}
			}
			return nil
		}
	}
	stored := func(wantFilter, wantAmount string) resource.TestCheckFunc {
		return func(*terraform.State) error {
			if gotFilter, gotAmount := access.reportDefault(teamOnlyID(t, api), teamWorkspace); gotFilter != wantFilter || gotAmount != wantAmount {
				return fmt.Errorf("report defaults = %q, %q, want %q, %q", gotFilter, gotAmount, wantFilter, wantAmount)
			}
			return nil
		}
	}
	const a = "costfluent_team_workspace_access.a"

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{
				// The API refuses either on a noAccess grant, so the plan does, before the grant is written.
				Config:      teamReportDefaultsConfig(api, "noAccess", filter, ""),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`No report default without access`),
			},
			{
				Config:      teamReportDefaultsConfig(api, "canView", "", "amortized"),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`value must be one of`),
			},
			{
				// A grant without either sends no report-defaults call.
				Config: teamReportDefaultsConfig(api, "canView", "", ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr(a, "default_saved_filter_id"),
					resource.TestCheckNoResourceAttr(a, "default_cost_amount"),
					sent(),
				),
			},
			{
				Config: teamReportDefaultsConfig(api, "canView", filter, "billed"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(a, "default_saved_filter_id", filter),
					resource.TestCheckResourceAttr(a, "default_cost_amount", "billed"),
					sent([2]any{filter, "billed"}),
					stored(filter, "billed"),
				),
			},
			{
				ResourceName:      a,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: func(*terraform.State) (string, error) {
					return teamOnlyID(t, api) + ":" + teamWorkspace, nil
				},
			},
			{
				// The access call keeps both, so a level change sends no report-defaults call.
				Config: teamReportDefaultsConfig(api, "canEdit", filter, "billed"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(a, "access_level", "canEdit"),
					sent([2]any{filter, "billed"}),
					stored(filter, "billed"),
				),
			},
			{
				// Changed in the console: the refresh reads it, and the apply sets both back.
				PreConfig: func() { access.setReportDefault(teamOnlyID(t, api), teamWorkspace, other, "list") },
				Config:    teamReportDefaultsConfig(api, "canEdit", filter, "billed"),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(a, plancheck.ResourceActionUpdate),
				}},
				Check: resource.ComposeAggregateTestCheckFunc(
					sent([2]any{filter, "billed"}, [2]any{filter, "billed"}),
					stored(filter, "billed"),
				),
			},
			{
				// Removing the amount clears it and sends the scope it keeps.
				Config: teamReportDefaultsConfig(api, "canEdit", filter, ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr(a, "default_cost_amount"),
					sent([2]any{filter, "billed"}, [2]any{filter, "billed"}, [2]any{filter, nil}),
					stored(filter, ""),
				),
			},
			{
				Config: teamReportDefaultsConfig(api, "canEdit", "", ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr(a, "default_saved_filter_id"),
					sent([2]any{filter, "billed"}, [2]any{filter, "billed"}, [2]any{filter, nil}, [2]any{nil, nil}),
					stored("", ""),
				),
			},
		},
	})
}

// A refused report-defaults call keeps the grant it was set on, at the level it was written with
// and without the defaults, so the next plan shows them still to set.
func TestTeamWorkspaceAccessReportDefaultsFailureKeepsTheGrant(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	access := teamFake(api)
	const missing = "flt_0000000000000000000009"
	failNext := func() {
		api.FailNext(http.MethodPut, "/v1/teams/"+teamOnlyID(t, api)+"/workspaces/"+teamWorkspace+"/report-defaults",
			fakeapi.Problem(http.StatusNotFound, "not_found", "Saved filter "+missing+" was not found"))
	}
	written := func(level string) func() {
		return func() {
			team := teamOnlyID(t, api)
			if got := access.level(team, teamWorkspace); got != level {
				t.Fatalf("access level = %q, want the %s written before the defaults failed", got, level)
			}
			if filter, amount := access.reportDefault(team, teamWorkspace); filter != "" || amount != "" {
				t.Fatalf("report defaults = %q, %q, want none", filter, amount)
			}
		}
	}
	failed := regexp.MustCompile(`Failed to set the team's report defaults(.|\n)*was not found`)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{Config: teamConfig(api, "Platform", "")},
			{
				PreConfig:   failNext,
				Config:      teamReportDefaultsConfig(api, "canView", missing, "effective"),
				ExpectError: failed,
			},
			{
				PreConfig:          written("canView"),
				Config:             teamReportDefaultsConfig(api, "canView", missing, "effective"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
			{Config: teamReportDefaultsConfig(api, "canView", "", "")},
			{
				PreConfig:   failNext,
				Config:      teamReportDefaultsConfig(api, "canEdit", missing, ""),
				ExpectError: failed,
			},
			{
				PreConfig:          written("canEdit"),
				Config:             teamReportDefaultsConfig(api, "canEdit", missing, ""),
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
		},
	})
}

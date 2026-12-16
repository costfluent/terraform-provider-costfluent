package acceptance

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/costfluent/terraform-provider-costfluent/internal/costfluent"
	"github.com/hashicorp/terraform-plugin-testing/config"
	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// A direct segment names the channels its anomalies go to, imports with them, and clears them when
// the attribute is removed.
func TestAccSegment_anomalyChannels(t *testing.T) {
	appID := testAccRequireEnv(t, "COSTFLUENT_ACC_APP_ID", "the id of an email channel of the acceptance organization")
	rName := acctest.RandomWithPrefix("tf-acc-test")
	config := func(channels string) string {
		return testAccWorkspaceFixture(rName) + fmt.Sprintf(`
resource "costfluent_segment" "test" {
  workspace_id = costfluent_workspace.fixture.id
  team_label   = "Checkout team"
  product      = "Checkout"
  cost_centre  = "CC-1001"
  %s
}
`, channels)
	}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckGone("costfluent_segment", segmentExists),
		Steps: []resource.TestStep{
			{
				Config: config(fmt.Sprintf("anomaly_app_ids = [%q]", appID)),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("costfluent_segment.test", "anomaly_app_ids.#", "1"),
					resource.TestCheckTypeSetElemAttr("costfluent_segment.test", "anomaly_app_ids.*", appID),
				),
			},
			testAccImportPlansNothing("costfluent_segment.test"),
			{
				Config: config(""),
				Check:  resource.TestCheckNoResourceAttr("costfluent_segment.test", "anomaly_app_ids.#"),
			},
		},
	})
}

// A team names the channels an anomaly of its segments goes to, read back through the API.
func TestAccTeam_anomalyChannels(t *testing.T) {
	appID := testAccRequireEnv(t, "COSTFLUENT_ACC_APP_ID", "the id of an email channel of the acceptance organization")
	testAccUseAdminKey(t)
	rName := acctest.RandomWithPrefix("tf-acc-test")
	config := func(channels string) string {
		return fmt.Sprintf(`
resource "costfluent_team" "test" {
  name = %q
  %s
}
`, rName, channels)
	}
	stored := func(want int) resource.TestCheckFunc {
		return func(s *terraform.State) error {
			team, err := testAccClient().GetTeam(context.Background(), s.RootModule().Resources["costfluent_team.test"].Primary.ID)
			if err != nil {
				return err
			}
			if len(team.AnomalyAppIDs) != want {
				return fmt.Errorf("the team's anomaly channels = %v, want %d", team.AnomalyAppIDs, want)
			}
			return nil
		}
	}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckGone("costfluent_team", teamExists),
		Steps: []resource.TestStep{
			{
				Config: config(fmt.Sprintf("anomaly_app_ids = [%q]", appID)),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckTypeSetElemAttr("costfluent_team.test", "anomaly_app_ids.*", appID),
					stored(1),
				),
			},
			{
				ResourceName:      "costfluent_team.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				Config: config(""),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckNoResourceAttr("costfluent_team.test", "anomaly_app_ids.#"),
					stored(0),
				),
			},
		},
	})
}

// laterString is a configuration variable whose value a step sets before it runs: a savings view
// exists only once the workspace fixture does, which the configuration creates.
type laterString struct{ value *string }

func (v laterString) MarshalJSON() ([]byte, error) { return json.Marshal(*v.value) }

// A delivery lists a saved savings view of its workspace in a savings block, imports with it and
// plans nothing.
func TestAccCostReportSubscription_savingsBlock(t *testing.T) {
	appID := testAccRequireEnv(t, "COSTFLUENT_ACC_APP_ID", "the id of an email channel of the acceptance organization")
	rName := acctest.RandomWithPrefix("tf-acc-test")
	var view string
	variables := config.Variables{"savings_view_id": laterString{&view}}
	withView := "variable \"savings_view_id\" {\n  type = string\n}\n" + testAccSubscriptionConfig(rName, appID,
		"blocks = [{ kind = \"summary\" }, { kind = \"savings\", savings_view_id = var.savings_view_id }]")
	imported := testAccImportPlansNothing("costfluent_cost_report_subscription.test")
	imported.Config, imported.ConfigVariables = withView, variables

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckGone("costfluent_cost_report_subscription", subscriptionExists),
		Steps: []resource.TestStep{
			{
				Config: testAccSubscriptionConfig(rName, appID, ""),
				Check: func(s *terraform.State) error {
					created, err := testAccClient().CreateSavingsView(context.Background(), &costfluent.CreateSavingsViewInput{
						WorkspaceID: s.RootModule().Resources["costfluent_workspace.fixture"].Primary.ID, Title: rName, Tab: "toReview",
					})
					if err != nil {
						return fmt.Errorf("creating the savings view: %w", err)
					}
					view = created.ID
					return nil
				},
			},
			{
				Config:          withView,
				ConfigVariables: variables,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("costfluent_cost_report_subscription.test", "blocks.1.kind", "savings"),
					func(s *terraform.State) error {
						got := s.RootModule().Resources["costfluent_cost_report_subscription.test"].Primary.Attributes["blocks.1.savings_view_id"]
						if got != view {
							return fmt.Errorf("blocks.1.savings_view_id = %q, want %q", got, view)
						}
						return nil
					},
				),
			},
			imported,
		},
	})
}

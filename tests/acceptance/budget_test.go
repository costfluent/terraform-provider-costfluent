package acceptance

import (
	"context"
	"fmt"
	"regexp"
	"testing"

	"github.com/costfluent/terraform-provider-costfluent/internal/costfluent"
	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

func TestAccBudget_basic(t *testing.T) {
	rName := acctest.RandomWithPrefix("tf-acc-test")
	var created trackedObject

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckGone("costfluent_budget", budgetExists),
		Steps: []resource.TestStep{
			// Create
			{
				Config: testAccBudgetConfig(rName, 1000),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet("costfluent_budget.test", "id"),
					resource.TestCheckResourceAttr("costfluent_budget.test", "name", rName),
					resource.TestCheckResourceAttr("costfluent_budget.test", "amount", "1000"),
					resource.TestCheckResourceAttr("costfluent_budget.test", "currency", "EUR"),
					resource.TestCheckResourceAttr("costfluent_budget.test", "interval_count", "1"),
					resource.TestCheckResourceAttr("costfluent_budget.test", "interval_unit", "month"),
					resource.TestCheckResourceAttrSet("costfluent_budget.test", "start_date"),
					resource.TestCheckResourceAttrSet("costfluent_budget.test", "state"),
					resource.TestCheckResourceAttrSet("costfluent_budget.test", "spend_availability"),
					// A new workspace has no spend in another currency, and a budget starting today
					// starts after the plan's history floor.
					resource.TestCheckResourceAttrSet("costfluent_budget.test", "unconverted.#"),
					resource.TestCheckResourceAttr("costfluent_budget.test", "unconverted.#", "0"),
					resource.TestCheckNoResourceAttr("costfluent_budget.test", "history_floor"),
					// Omitted alerts are the API's defaults.
					resource.TestCheckResourceAttr("costfluent_budget.test", "alerts.#", "3"),
					resource.TestCheckResourceAttr("costfluent_budget.test", "alerts.0.threshold_percent", "50"),
					resource.TestCheckResourceAttr("costfluent_budget.test", "alerts.2.threshold_percent", "100"),
					testAccRemember("costfluent_budget.test", &created),
				),
			},
			testAccImportPlansNothing("costfluent_budget.test"),
			// Spend is computed on read, so the create response's availability is older than the
			// import's.
			{
				ResourceName:            "costfluent_budget.test",
				ImportState:             true,
				ImportStateIdFunc:       workspaceScopedImportID("costfluent_budget.test"),
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"spend_availability", "state"},
			},
			// Update in place
			{
				Config: testAccBudgetConfig(rName, 2000),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("costfluent_budget.test", "amount", "2000"),
				),
			},
			{
				Config: testAccWorkspaceFixture(rName),
				Check:  testAccCheckRemoved(&created, budgetExists),
			},
		},
	})
}

// A budget with an amount per period on a quarterly cadence reads back its periods as configured,
// imports with nothing to change, and takes new amounts in place.
func TestAccBudget_periods(t *testing.T) {
	rName := acctest.RandomWithPrefix("tf-acc-test")

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckGone("costfluent_budget", budgetExists),
		Steps: []resource.TestStep{
			{
				Config: testAccBudgetConfigWithPeriods(rName, "3000"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckNoResourceAttr("costfluent_budget.test", "amount"),
					resource.TestCheckResourceAttr("costfluent_budget.test", "start_date", "2026-01-01"),
					resource.TestCheckResourceAttr("costfluent_budget.test", "interval_count", "3"),
					resource.TestCheckResourceAttr("costfluent_budget.test", "periods.#", "2"),
					resource.TestCheckResourceAttr("costfluent_budget.test", "periods.0.amount", "3000"),
					resource.TestCheckResourceAttr("costfluent_budget.test", "periods.1.end_date", "2026-06-30"),
				),
			},
			testAccImportPlansNothing("costfluent_budget.test"),
			{
				Config: testAccBudgetConfigWithPeriods(rName, "3500"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("costfluent_budget.test", "periods.0.amount", "3500"),
				),
			},
		},
	})
}

// Thresholds change in place: the same budget takes a forecast threshold and drops a spend one,
// reads them back in the API's order, and imports with nothing to change.
func TestAccBudget_withAlerts(t *testing.T) {
	rName := acctest.RandomWithPrefix("tf-acc-test")
	var id string

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckGone("costfluent_budget", budgetExists),
		Steps: []resource.TestStep{
			{
				Config: testAccBudgetConfigWithAlerts(rName, `
    { threshold_percent = 80 },
    { threshold_percent = 100 },`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet("costfluent_budget.test", "id"),
					resource.TestCheckResourceAttr("costfluent_budget.test", "alerts.#", "2"),
					resource.TestCheckResourceAttr("costfluent_budget.test", "alerts.0.threshold_percent", "80"),
					resource.TestCheckResourceAttr("costfluent_budget.test", "alerts.0.basis", "actual"),
					resource.TestCheckResourceAttr("costfluent_budget.test", "alerts.1.threshold_percent", "100"),
					testAccKeepsID("costfluent_budget.test", &id),
				),
			},
			// Configured alerts are in the order the API returns, so an import changes nothing.
			testAccImportPlansNothing("costfluent_budget.test"),
			{
				Config: testAccBudgetConfigWithAlerts(rName, `
    { threshold_percent = 100 },
    { threshold_percent = 90, basis = "forecast" },`),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction("costfluent_budget.test", plancheck.ResourceActionUpdate),
				}},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("costfluent_budget.test", "alerts.#", "2"),
					resource.TestCheckResourceAttr("costfluent_budget.test", "alerts.0.threshold_percent", "100"),
					resource.TestCheckResourceAttr("costfluent_budget.test", "alerts.0.basis", "actual"),
					resource.TestCheckResourceAttr("costfluent_budget.test", "alerts.1.threshold_percent", "90"),
					resource.TestCheckResourceAttr("costfluent_budget.test", "alerts.1.basis", "forecast"),
					testAccKeepsID("costfluent_budget.test", &id),
				),
			},
			testAccImportPlansNothing("costfluent_budget.test"),
		},
	})
}

// The budget GET is organization-wide, so an import ID naming another workspace is refused by the
// workspace list check rather than imported under the wrong workspace_id.
func TestAccBudget_importRefusesAnotherWorkspace(t *testing.T) {
	rName := acctest.RandomWithPrefix("tf-acc-test")

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckGone("costfluent_budget", budgetExists),
		Steps: []resource.TestStep{
			{
				Config: testAccBudgetConfig(rName, 1000) + fmt.Sprintf(`
resource "costfluent_workspace" "other" {
  name     = %q
  currency = "EUR"
}
`, rName+"-other"),
			},
			{
				ResourceName:    "costfluent_budget.test",
				ImportState:     true,
				ImportStateKind: resource.ImportBlockWithID,
				ImportStateIdFunc: func(s *terraform.State) (string, error) {
					return s.RootModule().Resources["costfluent_workspace.other"].Primary.ID + ":" +
						s.RootModule().Resources["costfluent_budget.test"].Primary.ID, nil
				},
				ExpectError: regexp.MustCompile(`Budget not in workspace`),
			},
		},
	})
}

// The "Read and write" acceptance token cannot create a notification channel, so this takes an
// existing one of the organization the API key belongs to.
func TestAccBudget_channels(t *testing.T) {
	appID := testAccRequireEnv(t, "COSTFLUENT_ACC_APP_ID", "the id of a notification channel of the acceptance organization")
	rName := acctest.RandomWithPrefix("tf-acc-test")

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckGone("costfluent_budget", budgetExists),
		Steps: []resource.TestStep{
			{
				Config: testAccBudgetConfigWithChannels(rName, fmt.Sprintf("app_ids = [%q]", appID)),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("costfluent_budget.test", "app_ids.#", "1"),
					resource.TestCheckResourceAttr("costfluent_budget.test", "app_ids.0", appID),
				),
			},
			testAccImportPlansNothing("costfluent_budget.test"),
			// Removing the channels clears them on the same budget.
			{
				Config: testAccBudgetConfigWithChannels(rName, ""),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckNoResourceAttr("costfluent_budget.test", "app_ids.#"),
				),
			},
		},
	})
}

// A threshold names its own channel and another names none; moving to the budget's channels and
// back changes the same budget in place, and an import reads each threshold's channels back.
func TestAccBudget_alertChannels(t *testing.T) {
	appID := testAccRequireEnv(t, "COSTFLUENT_ACC_APP_ID", "the id of a notification channel of the acceptance organization")
	rName := acctest.RandomWithPrefix("tf-acc-test")
	var id string
	perThreshold := fmt.Sprintf(`alerts = [
    { threshold_percent = 80, app_ids = [%q] },
    { threshold_percent = 100 },
  ]`, appID)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckGone("costfluent_budget", budgetExists),
		Steps: []resource.TestStep{
			{
				Config: testAccBudgetConfigWithChannels(rName, perThreshold),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("costfluent_budget.test", "alerts.0.app_ids.#", "1"),
					resource.TestCheckResourceAttr("costfluent_budget.test", "alerts.0.app_ids.0", appID),
					resource.TestCheckNoResourceAttr("costfluent_budget.test", "alerts.1.app_ids.#"),
					resource.TestCheckNoResourceAttr("costfluent_budget.test", "app_ids.#"),
					testAccKeepsID("costfluent_budget.test", &id),
				),
			},
			testAccImportPlansNothing("costfluent_budget.test"),
			{
				Config: testAccBudgetConfigWithChannels(rName, fmt.Sprintf("app_ids = [%q]", appID)),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction("costfluent_budget.test", plancheck.ResourceActionUpdate),
				}},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("costfluent_budget.test", "app_ids.0", appID),
					resource.TestCheckNoResourceAttr("costfluent_budget.test", "alerts.0.app_ids.#"),
					testAccKeepsID("costfluent_budget.test", &id),
				),
			},
			{
				Config: testAccBudgetConfigWithChannels(rName, perThreshold),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("costfluent_budget.test", "alerts.0.app_ids.0", appID),
					resource.TestCheckNoResourceAttr("costfluent_budget.test", "alerts.1.app_ids.#"),
					testAccKeepsID("costfluent_budget.test", &id),
				),
			},
		},
	})
}

// A budget on a saved report counts what the report counts; pointing it at another report, or at
// none, moves the same budget in place.
func TestAccBudget_onAReport(t *testing.T) {
	rName := acctest.RandomWithPrefix("tf-acc-test")
	var id string

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckGone("costfluent_budget", budgetExists),
		Steps: []resource.TestStep{
			{
				Config: testAccBudgetConfigOnReport(rName, "first"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair("costfluent_budget.test", "cost_report_id", "costfluent_cost_report.first", "id"),
					resource.TestCheckResourceAttr("costfluent_budget.test", "spend_availability", "computed"),
					testAccKeepsID("costfluent_budget.test", &id),
				),
			},
			testAccImportPlansNothing("costfluent_budget.test"),
			{
				Config: testAccBudgetConfigOnReport(rName, "second"),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction("costfluent_budget.test", plancheck.ResourceActionUpdate),
				}},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair("costfluent_budget.test", "cost_report_id", "costfluent_cost_report.second", "id"),
					testAccKeepsID("costfluent_budget.test", &id),
				),
			},
			{
				Config: testAccBudgetConfigOnReport(rName, ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction("costfluent_budget.test", plancheck.ResourceActionUpdate),
				}},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckNoResourceAttr("costfluent_budget.test", "cost_report_id"),
					testAccKeepsID("costfluent_budget.test", &id),
				),
			},
			{Config: testAccBudgetConfigOnReport(rName, ""), PlanOnly: true},
		},
	})
}

// A workspace budget counts effective cost until it chooses another amount, which changes in place
// and imports with nothing to change; a move onto a report clears it, the report's amount counting
// instead, and a move off it takes the amount configured.
func TestAccBudget_costAmount(t *testing.T) {
	rName := acctest.RandomWithPrefix("tf-acc-test")
	var id string
	inPlace := resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
		plancheck.ExpectResourceAction("costfluent_budget.test", plancheck.ResourceActionUpdate),
	}}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckGone("costfluent_budget", budgetExists),
		Steps: []resource.TestStep{
			{
				Config: testAccBudgetConfigCostAmount(rName, false, ""),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("costfluent_budget.test", "cost_amount", "effective"),
					testAccKeepsID("costfluent_budget.test", &id),
				),
			},
			{
				Config:           testAccBudgetConfigCostAmount(rName, false, "contracted"),
				ConfigPlanChecks: inPlace,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("costfluent_budget.test", "cost_amount", "contracted"),
					testAccKeepsID("costfluent_budget.test", &id),
				),
			},
			testAccImportPlansNothing("costfluent_budget.test"),
			{
				Config:           testAccBudgetConfigCostAmount(rName, true, ""),
				ConfigPlanChecks: inPlace,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckNoResourceAttr("costfluent_budget.test", "cost_amount"),
					testAccKeepsID("costfluent_budget.test", &id),
				),
			},
			{Config: testAccBudgetConfigCostAmount(rName, true, ""), PlanOnly: true},
			{
				Config:           testAccBudgetConfigCostAmount(rName, false, "list"),
				ConfigPlanChecks: inPlace,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("costfluent_budget.test", "cost_amount", "list"),
					resource.TestCheckNoResourceAttr("costfluent_budget.test", "cost_report_id"),
					testAccKeepsID("costfluent_budget.test", &id),
				),
			},
			{Config: testAccBudgetConfigCostAmount(rName, false, "list"), PlanOnly: true},
		},
	})
}

func testAccBudgetConfigCostAmount(name string, onReport bool, costAmount string) string {
	attrs := ""
	if onReport {
		attrs += "  cost_report_id = costfluent_cost_report.report.id\n"
	}
	if costAmount != "" {
		attrs += fmt.Sprintf("  cost_amount    = %q\n", costAmount)
	}
	return testAccWorkspaceFixture(name) + fmt.Sprintf(`
resource "costfluent_cost_report" "report" {
  workspace_id = costfluent_workspace.fixture.id
  title        = "%[1]s report"
}

resource "costfluent_budget" "test" {
  workspace_id   = costfluent_workspace.fixture.id
  name           = %[1]q
  amount         = 1000
  currency       = "EUR"
%[2]s}
`, name, attrs)
}

// A usage budget counts one unit on a saved report's rows: it plans, applies and imports with
// nothing to change, keeps the currency every budget carries, and takes a new unit in place.
func TestAccBudget_usage(t *testing.T) {
	rName := acctest.RandomWithPrefix("tf-acc-test")
	var id string

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckGone("costfluent_budget", budgetExists),
		Steps: []resource.TestStep{
			{
				Config: testAccBudgetConfigUsage(rName, "Tokens"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("costfluent_budget.test", "measure", "usage"),
					resource.TestCheckResourceAttr("costfluent_budget.test", "usage_unit", "Tokens"),
					resource.TestCheckResourceAttr("costfluent_budget.test", "amount", "5000000"),
					resource.TestCheckResourceAttr("costfluent_budget.test", "currency", "EUR"),
					resource.TestCheckResourceAttrPair("costfluent_budget.test", "cost_report_id", "costfluent_cost_report.usage", "id"),
					resource.TestCheckResourceAttrSet("costfluent_budget.test", "spend_availability"),
					// A usage budget counts quantities, not a cost amount.
					resource.TestCheckNoResourceAttr("costfluent_budget.test", "cost_amount"),
					testAccKeepsID("costfluent_budget.test", &id),
				),
			},
			testAccImportPlansNothing("costfluent_budget.test"),
			{
				ResourceName:            "costfluent_budget.test",
				ImportState:             true,
				ImportStateIdFunc:       workspaceScopedImportID("costfluent_budget.test"),
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"spend_availability", "state"},
			},
			{
				Config: testAccBudgetConfigUsage(rName, "GPU-Hours"),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction("costfluent_budget.test", plancheck.ResourceActionUpdate),
				}},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("costfluent_budget.test", "usage_unit", "GPU-Hours"),
					resource.TestCheckResourceAttr("costfluent_budget.test", "amount", "5000000"),
					testAccKeepsID("costfluent_budget.test", &id),
				),
			},
			{Config: testAccBudgetConfigUsage(rName, "GPU-Hours"), PlanOnly: true},
		},
	})
}

func testAccBudgetConfigUsage(name, unit string) string {
	return testAccWorkspaceFixture(name) + fmt.Sprintf(`
resource "costfluent_cost_report" "usage" {
  workspace_id = costfluent_workspace.fixture.id
  title        = "%[1]s usage"
}

resource "costfluent_budget" "test" {
  workspace_id   = costfluent_workspace.fixture.id
  name           = %[1]q
  amount         = "5000000"
  currency       = "EUR"
  measure        = "usage"
  usage_unit     = %[2]q
  cost_report_id = costfluent_cost_report.usage.id
}
`, name, unit)
}

// An empty list is not sent, so the API would give the budget its default thresholds.
func TestAccBudget_emptyAlertsRefused(t *testing.T) {
	rName := acctest.RandomWithPrefix("tf-acc-test")

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckGone("costfluent_budget", budgetExists),
		Steps: []resource.TestStep{{
			Config: testAccWorkspaceFixture(rName) + fmt.Sprintf(`
resource "costfluent_budget" "test" {
  workspace_id = costfluent_workspace.fixture.id
  name         = %q
  amount       = 1000
  currency     = "EUR"
  alerts       = []
}
`, rName),
			PlanOnly:    true,
			ExpectError: regexp.MustCompile(`list must contain at least 1 elements`),
		}},
	})
}

// testAccBudgetConfigOnReport is the budget on the report named first or second, or on the whole
// workspace when report is empty.
func testAccBudgetConfigOnReport(name, report string) string {
	onReport := ""
	if report != "" {
		onReport = fmt.Sprintf("  cost_report_id = costfluent_cost_report.%s.id\n", report)
	}
	return testAccWorkspaceFixture(name) + fmt.Sprintf(`
resource "costfluent_cost_report" "first" {
  workspace_id = costfluent_workspace.fixture.id
  title        = "%[1]s first"
}

resource "costfluent_cost_report" "second" {
  workspace_id = costfluent_workspace.fixture.id
  title        = "%[1]s second"
}

resource "costfluent_budget" "test" {
  workspace_id   = costfluent_workspace.fixture.id
  name           = %[1]q
  amount         = 1000
  currency       = "EUR"
%[2]s}
`, name, onReport)
}

func testAccBudgetConfigWithChannels(name, channels string) string {
	return testAccWorkspaceFixture(name) + fmt.Sprintf(`
resource "costfluent_budget" "test" {
  workspace_id = costfluent_workspace.fixture.id
  name         = %q
  amount       = 1000
  currency     = "EUR"
  %s
}
`, name, channels)
}

func testAccBudgetConfig(name string, amount int) string {
	return testAccWorkspaceFixture(name) + fmt.Sprintf(`
resource "costfluent_budget" "test" {
  workspace_id = costfluent_workspace.fixture.id
  name         = %q
  amount       = %d
  currency     = "EUR"
}
`, name, amount)
}

func testAccBudgetConfigWithAlerts(name, alerts string) string {
	return testAccWorkspaceFixture(name) + fmt.Sprintf(`
resource "costfluent_budget" "test" {
  workspace_id = costfluent_workspace.fixture.id
  name         = %q
  amount       = 5000
  currency     = "EUR"

  alerts = [%s
  ]
}
`, name, alerts)
}

func testAccBudgetConfigWithPeriods(name, firstQuarter string) string {
	return testAccWorkspaceFixture(name) + fmt.Sprintf(`
resource "costfluent_budget" "test" {
  workspace_id   = costfluent_workspace.fixture.id
  name           = %q
  currency       = "EUR"
  start_date     = "2026-01-01"
  interval_count = 3
  interval_unit  = "month"
  periods = [
    { start_date = "2026-01-01", end_date = "2026-03-31", amount = %q },
    { start_date = "2026-04-01", end_date = "2026-06-30", amount = "4000" },
  ]
}
`, name, firstQuarter)
}

// budgetExists reads a budget by ID; the read takes no workspace.
var budgetExists = existsByGet(func(c *costfluent.Client, ctx context.Context, _, id string) (*costfluent.Budget, error) {
	return c.GetBudget(ctx, id)
})

// The provider copies the API's rule for a budget amount: above zero, to the cent, at most 16
// integer digits. The smallest and largest amounts it accepts are stored and read back as
// configured, and an amount finer than the cent is refused at plan. If the API's rule narrows
// below the provider's copy, the applies here fail on its refusal.
func TestAccBudget_atTheLimits(t *testing.T) {
	rName := acctest.RandomWithPrefix("tf-acc-test")
	const largest = "9999999999999999.99"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckGone("costfluent_budget", budgetExists),
		Steps: []resource.TestStep{
			{
				Config: testAccBudgetConfigQuarterly(rName, `amount = "0.01"`),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("costfluent_budget.test", "amount", "0.01"),
					testAccCheckBudgetStored("costfluent_budget.test", "0.01"),
				),
			},
			// Not the last step: the post-test destroy plans the last step's configuration, and
			// this one is refused at plan.
			{
				Config:      testAccBudgetConfigQuarterly(rName, `amount = "1250.125"`),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)Invalid amount.*amount\s*=\s*"1250\.125"`),
			},
			{
				Config: testAccBudgetConfigQuarterly(rName, `periods = [
    { start_date = "2026-01-01", end_date = "2026-03-31", amount = "1250.50" },
    { start_date = "2026-04-01", end_date = "2026-06-30", amount = "`+largest+`" },
  ]`),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction("costfluent_budget.test", plancheck.ResourceActionUpdate)},
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("costfluent_budget.test", "periods.0.amount", "1250.50"),
					resource.TestCheckResourceAttr("costfluent_budget.test", "periods.1.amount", largest),
					testAccCheckBudgetStored("costfluent_budget.test", "", "1250.50", largest),
				),
			},
		},
	})
}

// testAccCheckBudgetStored reads the budget back through the API and compares, as numbers, its
// amount (none when amount is "") and its periods' amounts with what was configured, so a value
// the API rounded or cut would fail although the provider keeps the configured string in state.
func testAccCheckBudgetStored(address, amount string, periods ...string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		budget, err := testAccClient().GetBudget(context.Background(), s.RootModule().Resources[address].Primary.ID)
		if err != nil {
			return err
		}
		if amount != "" {
			if err := testAccSameAmount("amount", budget.Amount, amount); err != nil {
				return err
			}
		}
		if len(periods) == 0 {
			return nil
		}
		if len(budget.Periods) != len(periods) {
			return fmt.Errorf("budget holds %d periods, want %d", len(budget.Periods), len(periods))
		}
		for i, want := range periods {
			if err := testAccSameAmount(fmt.Sprintf("period %d", i), budget.Periods[i].Amount, want); err != nil {
				return err
			}
		}
		return nil
	}
}

func testAccSameAmount(what string, got costfluent.Decimal, want string) error {
	gotRat, err := got.Rat()
	if err != nil {
		return fmt.Errorf("%s: %w", what, err)
	}
	wantRat, err := costfluent.Decimal(want).Rat()
	if err != nil {
		return fmt.Errorf("%s: %w", what, err)
	}
	if gotRat.Cmp(wantRat) != 0 {
		return fmt.Errorf("%s stored as %s, want %s", what, got, want)
	}
	return nil
}

func testAccBudgetConfigQuarterly(name, amounts string) string {
	return testAccWorkspaceFixture(name) + fmt.Sprintf(`
resource "costfluent_budget" "test" {
  workspace_id   = costfluent_workspace.fixture.id
  name           = %q
  currency       = "EUR"
  start_date     = "2026-01-01"
  interval_count = 3
  interval_unit  = "month"
  %s
}
`, name, amounts)
}

// A budget split by service reads back its split and lines in the configured order, imports with
// nothing to change when the configuration lists its lines in value order, the order an import
// reads them in, replaces its lines in place and ends when carry_on turns off, and loses its lines
// with its split.
func TestAccBudget_lines(t *testing.T) {
	rName := acctest.RandomWithPrefix("tf-acc-test")
	// An import has no configuration to take the order from, and the API answers lines by value.
	importStep := testAccImportPlansNothing("costfluent_budget.test")
	importStep.Config = testAccBudgetConfigWithChannels(rName, `split = { dimension = "serviceName" }
  lines = [
    { value = "Amazon EC2", amount = "500" },
    { value = "Amazon S3", amount = "200" },
  ]`)

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckGone("costfluent_budget", budgetExists),
		Steps: []resource.TestStep{
			{
				Config: testAccBudgetConfigWithChannels(rName, `split = { dimension = "serviceName" }
  lines = [
    { value = "Amazon S3", amount = "200" },
    { value = "Amazon EC2", amount = "500" },
  ]`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("costfluent_budget.test", "split.dimension", "serviceName"),
					resource.TestCheckResourceAttr("costfluent_budget.test", "lines.#", "2"),
					resource.TestCheckResourceAttr("costfluent_budget.test", "lines.0.value", "Amazon S3"),
					resource.TestCheckResourceAttr("costfluent_budget.test", "lines.1.amount", "500"),
					resource.TestCheckResourceAttr("costfluent_budget.test", "carry_on", "true"),
				),
			},
			importStep,
			{
				Config: testAccBudgetConfigWithChannels(rName, `split = { dimension = "serviceName" }
  carry_on = false
  lines = [{ value = "Amazon EC2", amount = "600" }]`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("costfluent_budget.test", "lines.#", "1"),
					resource.TestCheckResourceAttr("costfluent_budget.test", "lines.0.amount", "600"),
					resource.TestCheckResourceAttr("costfluent_budget.test", "carry_on", "false"),
				),
			},
			{
				Config: testAccBudgetConfigWithChannels(rName, ""),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckNoResourceAttr("costfluent_budget.test", "lines.#"),
					resource.TestCheckNoResourceAttr("costfluent_budget.test", "split.dimension"),
				),
			},
			{
				Config: testAccBudgetConfigWithChannels(rName, `split = { dimension = "serviceName" }
  lines = [{ value = "Amazon EC2", amount = "1001" }]`),
				ExpectError: regexp.MustCompile(`add up to 1001`),
			},
		},
	})
}

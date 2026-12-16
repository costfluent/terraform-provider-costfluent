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

var costAlertExists = existsByGet((*costfluent.Client).GetCostAlert)

func TestAccCostAlert_basic(t *testing.T) {
	rName := acctest.RandomWithPrefix("tf-acc-test")
	var created trackedObject
	defaulted := fmt.Sprintf(`  name              = %q
  threshold_type    = "percentageIncrease"
  threshold_value   = 20
  comparison_period = "previousWeek"
`, rName+" default")
	// The alert in the default workspace stays, so its provider configuration is still there when
	// the post-test destroy needs it.
	removed := testAccDefaultWorkspaceStep(testAccWorkspaceFixture(rName), "costfluent_cost_alert", defaulted)
	removed.Check = resource.ComposeTestCheckFunc(removed.Check, testAccCheckRemoved(&created, costAlertExists))

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckGone("costfluent_cost_alert", costAlertExists),
		Steps: []resource.TestStep{
			{
				Config: testAccCostAlertConfig(rName, 20, false, "50"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet("costfluent_cost_alert.test", "id"),
					resource.TestCheckResourceAttr("costfluent_cost_alert.test", "name", rName),
					resource.TestCheckResourceAttr("costfluent_cost_alert.test", "threshold_type", "percentageIncrease"),
					resource.TestCheckResourceAttr("costfluent_cost_alert.test", "threshold_value", "20"),
					resource.TestCheckResourceAttr("costfluent_cost_alert.test", "comparison_period", "previousWeek"),
					resource.TestCheckResourceAttr("costfluent_cost_alert.test", "minimum_amount", "50"),
					resource.TestCheckResourceAttr("costfluent_cost_alert.test", "evaluation_frequency_minutes", "360"),
					resource.TestCheckResourceAttr("costfluent_cost_alert.test", "is_paused", "false"),
					testAccRemember("costfluent_cost_alert.test", &created),
				),
			},
			{
				ResourceName:      "costfluent_cost_alert.test",
				ImportState:       true,
				ImportStateIdFunc: workspaceScopedImportID("costfluent_cost_alert.test"),
				ImportStateVerify: true,
			},
			// Update the threshold, remove the floor and pause, all in place
			{
				Config: testAccCostAlertConfig(rName, 35, true, ""),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("costfluent_cost_alert.test", "threshold_value", "35"),
					resource.TestCheckNoResourceAttr("costfluent_cost_alert.test", "minimum_amount"),
					resource.TestCheckResourceAttr("costfluent_cost_alert.test", "is_paused", "true"),
				),
			},
			testAccDefaultWorkspaceStep(testAccCostAlertConfig(rName, 35, true, ""), "costfluent_cost_alert", defaulted),
			removed,
		},
	})
}

// testAccCostAlertConfig is the alert with a minimum amount, or with none when floor is empty.
func testAccCostAlertConfig(name string, threshold int, paused bool, floor string) string {
	minimum := ""
	if floor != "" {
		minimum = fmt.Sprintf("  minimum_amount               = %q\n", floor)
	}
	return testAccWorkspaceFixture(name) + fmt.Sprintf(`
resource "costfluent_cost_alert" "test" {
  workspace_id                 = costfluent_workspace.fixture.id
  name                         = %q
  threshold_type               = "percentageIncrease"
  threshold_value              = %d
  comparison_period            = "previousWeek"
  evaluation_frequency_minutes = 360
  is_paused                    = %t
%s}
`, name, threshold, paused, minimum)
}

// Removing the comparison period and the filter clears them on the same alert.
func TestAccCostAlert_clearsInPlace(t *testing.T) {
	rName := acctest.RandomWithPrefix("tf-acc-test")
	var id string
	config := func(extra string) string {
		return testAccWorkspaceFixture(rName) + fmt.Sprintf(`
resource "costfluent_cost_alert" "test" {
  workspace_id    = costfluent_workspace.fixture.id
  name            = %q
  threshold_type  = "percentageIncrease"
  threshold_value = 20
%s}
`, rName, extra)
	}
	withBoth := "  comparison_period = \"previousWeek\"\n  filter            = \"costs.provider = 'aws'\"\n"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckGone("costfluent_cost_alert", costAlertExists),
		Steps: []resource.TestStep{
			{
				Config: config(withBoth),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("costfluent_cost_alert.test", "comparison_period", "previousWeek"),
					testAccKeepsID("costfluent_cost_alert.test", &id),
				),
			},
			{
				Config: config(""),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction("costfluent_cost_alert.test", plancheck.ResourceActionUpdate),
				}},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckNoResourceAttr("costfluent_cost_alert.test", "comparison_period"),
					resource.TestCheckNoResourceAttr("costfluent_cost_alert.test", "filter"),
					testAccKeepsID("costfluent_cost_alert.test", &id),
				),
			},
			{Config: config(""), PlanOnly: true},
		},
	})
}

// The API's command validator refuses a percentageIncrease alert with no comparison period under the
// detail "One or more validation errors occurred", so the diagnostic must carry the field it names.
func TestAccCostAlert_refusalNamesTheField(t *testing.T) {
	rName := acctest.RandomWithPrefix("tf-acc-test")

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckGone("costfluent_cost_alert", costAlertExists),
		Steps: []resource.TestStep{{
			Config: testAccWorkspaceFixture(rName) + fmt.Sprintf(`
resource "costfluent_cost_alert" "test" {
  workspace_id    = costfluent_workspace.fixture.id
  name            = %q
  threshold_type  = "percentageIncrease"
  threshold_value = 20
}
`, rName),
			ExpectError: regexp.MustCompile(`Failed to create cost alert(.|\n)*comparisonPeriod:`),
		}},
	})
}

// An alert's filter round-trips through the real API as a saved filter's does: created as the JSON
// document the API stores, so an import plans nothing, then written as the same filter in CQL, which
// the provider keeps while it means what the API stored. A filter changed outside Terraform reads
// back as the API's document and plans an update, which writes the configured filter back.
func TestAccCostAlert_filter(t *testing.T) {
	rName := acctest.RandomWithPrefix("tf-acc-test")
	var alert trackedObject
	var id string
	config := func(filter string) string {
		return testAccWorkspaceFixture(rName) + fmt.Sprintf(`
resource "costfluent_cost_alert" "test" {
  workspace_id      = costfluent_workspace.fixture.id
  name              = %q
  threshold_type    = "percentageIncrease"
  threshold_value   = 20
  comparison_period = "previousWeek"
  filter            = %s
}
`, rName, filter)
	}
	inPlace := resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
		plancheck.ExpectResourceAction("costfluent_cost_alert.test", plancheck.ResourceActionUpdate),
	}}
	const cql = `"costs.provider = 'aws'"`

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckGone("costfluent_cost_alert", costAlertExists),
		Steps: []resource.TestStep{
			{
				Config: config(testAccCostReportJSONFilter),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("costfluent_cost_alert.test", "filter", testAccAWSFilterDocument),
					testAccRemember("costfluent_cost_alert.test", &alert),
					testAccKeepsID("costfluent_cost_alert.test", &id),
				),
			},
			testAccImportPlansNothing("costfluent_cost_alert.test"),
			{
				Config:           config(cql),
				ConfigPlanChecks: inPlace,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("costfluent_cost_alert.test", "filter", "costs.provider = 'aws'"),
					testAccKeepsID("costfluent_cost_alert.test", &id),
				),
			},
			{
				PreConfig: func() {
					gcp := "costs.provider = 'gcp'"
					if _, err := testAccClient().UpdateCostAlert(context.Background(), alert.workspaceID, alert.id,
						&costfluent.UpdateCostAlertInput{Filter: &gcp}); err != nil {
						t.Fatalf("changing the filter outside Terraform: %v", err)
					}
				},
				Config:           config(cql),
				ConfigPlanChecks: inPlace,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("costfluent_cost_alert.test", "filter", "costs.provider = 'aws'"),
					func(*terraform.State) error {
						stored, err := testAccClient().GetCostAlert(context.Background(), alert.workspaceID, alert.id)
						if err != nil {
							return err
						}
						if stored.Filter == nil || *stored.Filter != testAccAWSFilterDocument {
							return fmt.Errorf("stored filter = %v, want the apply to have written %s back", stored.Filter,
								testAccAWSFilterDocument)
						}
						return nil
					},
				),
			},
		},
	})
}

// A grouped condition alert with a severity round-trips, changes its condition in place, drops its
// grouping in place, and imports as configured.
func TestAccCostAlert_conditionPerGroup(t *testing.T) {
	rName := acctest.RandomWithPrefix("tf-acc-test")
	var id string
	config := func(shift int, grouped bool) string {
		group := ""
		if grouped {
			group = "  group_by = { dimension = \"ServiceName\" }\n"
		}
		return testAccWorkspaceFixture(rName) + fmt.Sprintf(`
resource "costfluent_cost_alert" "test" {
  workspace_id    = costfluent_workspace.fixture.id
  name            = %q
  threshold_type  = "condition"
  threshold_value = 20
  severity        = "critical"
  condition = {
    rolling_days = 7
    compare      = "shiftDays"
    shift_days   = %d
    direction    = "rise"
    by           = "percent"
    measure      = "cost"
  }
%s}
`, rName, shift, group)
	}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckGone("costfluent_cost_alert", costAlertExists),
		Steps: []resource.TestStep{
			{
				Config: config(7, true),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("costfluent_cost_alert.test", "threshold_type", "condition"),
					resource.TestCheckResourceAttr("costfluent_cost_alert.test", "condition.shift_days", "7"),
					resource.TestCheckResourceAttr("costfluent_cost_alert.test", "group_by.dimension", "ServiceName"),
					resource.TestCheckResourceAttr("costfluent_cost_alert.test", "severity", "critical"),
					resource.TestCheckNoResourceAttr("costfluent_cost_alert.test", "archived_at"),
					testAccKeepsID("costfluent_cost_alert.test", &id),
				),
			},
			{
				ResourceName:      "costfluent_cost_alert.test",
				ImportState:       true,
				ImportStateIdFunc: workspaceScopedImportID("costfluent_cost_alert.test"),
				ImportStateVerify: true,
			},
			{
				Config: config(14, false),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction("costfluent_cost_alert.test", plancheck.ResourceActionUpdate)},
				},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("costfluent_cost_alert.test", "condition.shift_days", "14"),
					resource.TestCheckNoResourceAttr("costfluent_cost_alert.test", "group_by.dimension"),
					testAccKeepsID("costfluent_cost_alert.test", &id),
				),
			},
		},
	})
}

// An anomaly alert over each value of a tag is created at a minimum increase of 0, which the API
// takes only from an anomaly alert, imports as configured, and changes its minimum increase and
// grouping in place.
func TestAccCostAlert_anomalyPerValue(t *testing.T) {
	rName := acctest.RandomWithPrefix("tf-acc-test")
	var id string
	config := func(threshold string, grouping string) string {
		return testAccWorkspaceFixture(rName) + fmt.Sprintf(`
resource "costfluent_cost_alert" "test" {
  workspace_id    = costfluent_workspace.fixture.id
  name            = %q
  threshold_type  = "anomaly"
  threshold_value = %s
  group_by        = %s
}
`, rName, threshold, grouping)
	}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckGone("costfluent_cost_alert", costAlertExists),
		Steps: []resource.TestStep{
			{
				Config: config("0", `{ dimension = "Tag", key = "team" }`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("costfluent_cost_alert.test", "threshold_type", "anomaly"),
					resource.TestCheckResourceAttr("costfluent_cost_alert.test", "threshold_value", "0"),
					resource.TestCheckResourceAttr("costfluent_cost_alert.test", "group_by.dimension", "Tag"),
					resource.TestCheckResourceAttr("costfluent_cost_alert.test", "group_by.key", "team"),
					testAccKeepsID("costfluent_cost_alert.test", &id),
				),
			},
			{
				ResourceName:      "costfluent_cost_alert.test",
				ImportState:       true,
				ImportStateIdFunc: workspaceScopedImportID("costfluent_cost_alert.test"),
				ImportStateVerify: true,
			},
			{
				Config: config("25", `{ dimension = "ServiceName" }`),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction("costfluent_cost_alert.test", plancheck.ResourceActionUpdate)},
				},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("costfluent_cost_alert.test", "threshold_value", "25"),
					resource.TestCheckResourceAttr("costfluent_cost_alert.test", "group_by.dimension", "ServiceName"),
					resource.TestCheckNoResourceAttr("costfluent_cost_alert.test", "group_by.key"),
					testAccKeepsID("costfluent_cost_alert.test", &id),
				),
			},
		},
	})
}

// A unit cost alert divides by a business metric of its workspace: created with a label filter and
// a scale, imported as stored, its scale changed in place, and switched to a spend alert, which
// clears the unit cost in place.
func TestAccCostAlert_unitCost(t *testing.T) {
	rName := acctest.RandomWithPrefix("tf-acc-test")
	var id string
	metric := testAccWorkspaceFixture(rName) + fmt.Sprintf(`
resource "costfluent_business_metric" "test" {
  workspace_id  = costfluent_workspace.fixture.id
  name          = %q
  unit          = "request"
  label_columns = ["region"]
}
`, rName)
	unitCost := func(scale int) string {
		return metric + fmt.Sprintf(`
resource "costfluent_cost_alert" "test" {
  workspace_id           = costfluent_workspace.fixture.id
  name                   = %q
  threshold_type         = "unitCostAbove"
  threshold_value        = "0.002"
  unit_cost_metric_id    = costfluent_business_metric.test.id
  unit_cost_label_filter = [{ key = "region", values = ["eu"] }]
  unit_cost_scale        = %d
}
`, rName, scale)
	}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckGone("costfluent_cost_alert", costAlertExists),
		Steps: []resource.TestStep{
			{
				Config: unitCost(1000),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("costfluent_cost_alert.test", "threshold_type", "unitCostAbove"),
					resource.TestCheckResourceAttrPair("costfluent_cost_alert.test", "unit_cost_metric_id", "costfluent_business_metric.test", "id"),
					resource.TestCheckResourceAttr("costfluent_cost_alert.test", "unit_cost_label_filter.0.values.0", "eu"),
					resource.TestCheckResourceAttr("costfluent_cost_alert.test", "unit_cost_scale", "1000"),
					testAccKeepsID("costfluent_cost_alert.test", &id),
				),
			},
			{
				ResourceName:      "costfluent_cost_alert.test",
				ImportState:       true,
				ImportStateIdFunc: workspaceScopedImportID("costfluent_cost_alert.test"),
				ImportStateVerify: true,
			},
			{
				Config: unitCost(1_000_000),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction("costfluent_cost_alert.test", plancheck.ResourceActionUpdate)},
				},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("costfluent_cost_alert.test", "unit_cost_scale", "1000000"),
					testAccKeepsID("costfluent_cost_alert.test", &id),
				),
			},
			{
				Config: metric + fmt.Sprintf(`
resource "costfluent_cost_alert" "test" {
  workspace_id    = costfluent_workspace.fixture.id
  name            = %q
  threshold_type  = "absolute"
  threshold_value = "100"
}
`, rName),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction("costfluent_cost_alert.test", plancheck.ResourceActionUpdate)},
				},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("costfluent_cost_alert.test", "threshold_type", "absolute"),
					resource.TestCheckNoResourceAttr("costfluent_cost_alert.test", "unit_cost_metric_id"),
					resource.TestCheckNoResourceAttr("costfluent_cost_alert.test", "unit_cost_scale"),
					testAccKeepsID("costfluent_cost_alert.test", &id),
				),
			},
		},
	})
}

// An alert's amount round-trips through the real API: created on contracted cost, imported with
// nothing to plan, changed to list in place, and removed back to effective cost. A tag coverage
// alert, which measures no cost, is refused naming amount.
func TestAccCostAlert_amount(t *testing.T) {
	rName := acctest.RandomWithPrefix("tf-acc-test")
	config := func(amount string) string {
		line := ""
		if amount != "" {
			line = fmt.Sprintf("  amount          = %q\n", amount)
		}
		return testAccWorkspaceFixture(rName) + fmt.Sprintf(`
resource "costfluent_cost_alert" "test" {
  workspace_id    = costfluent_workspace.fixture.id
  name            = %q
  threshold_type  = "absolute"
  threshold_value = 500
%s}
`, rName, line)
	}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckGone("costfluent_cost_alert", costAlertExists),
		Steps: []resource.TestStep{
			{
				Config: config("contracted"),
				Check:  resource.TestCheckResourceAttr("costfluent_cost_alert.test", "amount", "contracted"),
			},
			{
				ResourceName:      "costfluent_cost_alert.test",
				ImportState:       true,
				ImportStateIdFunc: workspaceScopedImportID("costfluent_cost_alert.test"),
				ImportStateVerify: true,
			},
			{
				Config: config("list"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction("costfluent_cost_alert.test", plancheck.ResourceActionUpdate)},
				},
				Check: resource.TestCheckResourceAttr("costfluent_cost_alert.test", "amount", "list"),
			},
			{
				Config: config(""),
				Check:  resource.TestCheckNoResourceAttr("costfluent_cost_alert.test", "amount"),
			},
			{Config: config(""), PlanOnly: true},
		},
	})
}

func TestAccCostAlert_amountOnTagCoverageIsRefused(t *testing.T) {
	rName := acctest.RandomWithPrefix("tf-acc-test")

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckGone("costfluent_cost_alert", costAlertExists),
		Steps: []resource.TestStep{{
			Config: testAccWorkspaceFixture(rName) + fmt.Sprintf(`
resource "costfluent_cost_alert" "test" {
  workspace_id    = costfluent_workspace.fixture.id
  name            = %q
  threshold_type  = "tagCoverageBelow"
  threshold_value = 80
  amount          = "contracted"
}
`, rName),
			ExpectError: regexp.MustCompile(`Failed to create cost alert(.|\n)*amount\s+applies\s+only\s+to\s+an\s+alert\s+that\s+measures\s+cost`),
		}},
	})
}

// An alert's breakdowns round-trip through the real API: created with a top groups and a changes
// block, imported with nothing to plan, cut to one block in place and removed. A changes block on a
// tag coverage alert, which compares no two windows, is refused naming the block.
func TestAccCostAlert_blocks(t *testing.T) {
	rName := acctest.RandomWithPrefix("tf-acc-test")
	config := func(blocks string) string {
		return testAccWorkspaceFixture(rName) + fmt.Sprintf(`
resource "costfluent_cost_alert" "test" {
  workspace_id      = costfluent_workspace.fixture.id
  name              = %q
  threshold_type    = "percentageIncrease"
  threshold_value   = 20
  comparison_period = "previousWeek"
%s}
`, rName, blocks)
	}
	both := `  blocks = [
    { kind = "topGroups", limit = 10, group_by = [{ dimension = "ServiceName" }] },
    { kind = "changes", group_by = [{ dimension = "Region" }] },
  ]
`
	one := `  blocks = [{ kind = "topGroups", limit = 10, group_by = [{ dimension = "ServiceName" }] }]
`

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckGone("costfluent_cost_alert", costAlertExists),
		Steps: []resource.TestStep{
			{
				Config: config(both),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("costfluent_cost_alert.test", "blocks.#", "2"),
					resource.TestCheckResourceAttr("costfluent_cost_alert.test", "blocks.0.limit", "10"),
					resource.TestCheckResourceAttr("costfluent_cost_alert.test", "blocks.1.kind", "changes"),
				),
			},
			{Config: config(both), PlanOnly: true},
			{
				ResourceName:      "costfluent_cost_alert.test",
				ImportState:       true,
				ImportStateIdFunc: workspaceScopedImportID("costfluent_cost_alert.test"),
				ImportStateVerify: true,
			},
			{
				Config: config(one),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction("costfluent_cost_alert.test", plancheck.ResourceActionUpdate)},
				},
				Check: resource.TestCheckResourceAttr("costfluent_cost_alert.test", "blocks.#", "1"),
			},
			{
				Config: config(""),
				Check:  resource.TestCheckNoResourceAttr("costfluent_cost_alert.test", "blocks.#"),
			},
			{Config: config(""), PlanOnly: true},
		},
	})
}

func TestAccCostAlert_changesBlockOnTagCoverageIsRefused(t *testing.T) {
	rName := acctest.RandomWithPrefix("tf-acc-test")

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckGone("costfluent_cost_alert", costAlertExists),
		Steps: []resource.TestStep{{
			Config: testAccWorkspaceFixture(rName) + fmt.Sprintf(`
resource "costfluent_cost_alert" "test" {
  workspace_id    = costfluent_workspace.fixture.id
  name            = %q
  threshold_type  = "tagCoverageBelow"
  threshold_value = 80
  blocks          = [{ kind = "changes", group_by = [{ dimension = "ServiceName" }] }]
}
`, rName),
			ExpectError: regexp.MustCompile(`Failed to create cost alert(.|\n)*Changes\s+block\s+needs\s+an\s+alert\s+that\s+compares\s+two\s+windows`),
		}},
	})
}

package acceptance

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/costfluent/terraform-provider-costfluent/internal/costfluent"
	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
)

var allocationLookupExists = existsInList((*costfluent.Client).ListAllocationLookups, func(l costfluent.AllocationLookup) string { return l.ID })

// A table is created with dated entries and its filter as the JSON document the API returns, which
// an import reads back. The update renames it, writes the filter in CQL and leaves the entries out
// of the configuration, which keeps them on the table and out of state.
func TestAccAllocationLookup_lifecycle(t *testing.T) {
	rName := acctest.RandomWithPrefix("tf-acc-test")
	var created trackedObject

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckGone("costfluent_allocation_lookup", allocationLookupExists),
		Steps: []resource.TestStep{
			{
				Config: testAccAllocationLookupConfig(rName, rName, testAccAllocationLookupJSONFilter, testAccAllocationLookupEntries),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet("costfluent_allocation_lookup.test", "id"),
					resource.TestCheckResourceAttr("costfluent_allocation_lookup.test", "name", rName),
					resource.TestCheckResourceAttr("costfluent_allocation_lookup.test", "columns.0.prefer_tag_key", "team"),
					resource.TestCheckResourceAttr("costfluent_allocation_lookup.test", "entries.#", "2"),
					resource.TestCheckResourceAttr("costfluent_allocation_lookup.test", "entries.1.valid_from", "2026-11-01"),
					resource.TestCheckResourceAttr("costfluent_allocation_lookup.test", "entry_count", "2"),
					testAccRemember("costfluent_allocation_lookup.test", &created),
				),
			},
			testAccImportPlansNothing("costfluent_allocation_lookup.test"),
			{
				Config: testAccAllocationLookupConfig(rName, rName+" renamed", fmt.Sprintf("%q", "costs.provider = 'aws'"), ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("costfluent_allocation_lookup.test", plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("costfluent_allocation_lookup.test", "name", rName+" renamed"),
					resource.TestCheckResourceAttr("costfluent_allocation_lookup.test", "filter", "costs.provider = 'aws'"),
					resource.TestCheckNoResourceAttr("costfluent_allocation_lookup.test", "entries.#"),
					resource.TestCheckResourceAttr("costfluent_allocation_lookup.test", "entry_count", "2"),
				),
			},
			{
				Config: testAccWorkspaceFixture(rName),
				Check:  testAccCheckRemoved(&created, allocationLookupExists),
			},
		},
	})
}

// A tag-keyed table whose name and column name the API trims and whose default is empty plans no
// change after apply.
func TestAccAllocationLookup_paddedNamesAndAnEmptyDefault(t *testing.T) {
	rName := acctest.RandomWithPrefix("tf-acc-test")

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckGone("costfluent_allocation_lookup", allocationLookupExists),
		Steps: []resource.TestStep{{
			Config: testAccWorkspaceFixture(rName) + fmt.Sprintf(`
resource "costfluent_allocation_lookup" "test" {
  workspace_id = costfluent_workspace.fixture.id
  name         = "  %s\n"
  key_field    = "Tag"
  key_tag_key  = "environment"
  columns      = [{ name = " team ", default_value = "" }]
  entries      = [{ key = "prod", values = ["platform"] }]
}
`, rName),
			Check: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttr("costfluent_allocation_lookup.test", "key_tag_key", "environment"),
				resource.TestCheckResourceAttr("costfluent_allocation_lookup.test", "columns.0.default_value", ""),
			),
		}},
	})
}

// Patterns are applied in their order and import as applied, one the API refuses fails the apply
// with its words, and leaving them out of the configuration clears them.
func TestAccAllocationLookup_patterns(t *testing.T) {
	rName := acctest.RandomWithPrefix("tf-acc-test")

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckGone("costfluent_allocation_lookup", allocationLookupExists),
		Steps: []resource.TestStep{
			{
				Config: testAccAllocationLookupConfig(rName, rName, testAccAllocationLookupJSONFilter, testAccAllocationLookupEntries+`  patterns = [
    { pattern = "(?i)^amazon rds", values = ["data", "CC-300"], valid_until = "2026-11-01" },
    { pattern = "^Amazon", values = ["platform", "CC-100"] },
  ]
`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("costfluent_allocation_lookup.test", "patterns.#", "2"),
					resource.TestCheckResourceAttr("costfluent_allocation_lookup.test", "patterns.0.pattern", "(?i)^amazon rds"),
					resource.TestCheckResourceAttr("costfluent_allocation_lookup.test", "patterns.0.valid_until", "2026-11-01"),
					resource.TestCheckResourceAttr("costfluent_allocation_lookup.test", "patterns.1.values.0", "platform"),
				),
			},
			testAccImportPlansNothing("costfluent_allocation_lookup.test"),
			{
				// No plan check holds an expression listed twice for the same days, so the API refuses it.
				Config: testAccAllocationLookupConfig(rName, rName, testAccAllocationLookupJSONFilter, testAccAllocationLookupEntries+`  patterns = [
    { pattern = "^Amazon", values = ["platform", "CC-100"] },
    { pattern = "^Amazon", values = ["data", "CC-300"] },
  ]
`),
				ExpectError: regexp.MustCompile(`listed\s+twice`),
			},
			{
				Config: testAccAllocationLookupConfig(rName, rName, testAccAllocationLookupJSONFilter, testAccAllocationLookupEntries),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("costfluent_allocation_lookup.test", plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.TestCheckNoResourceAttr("costfluent_allocation_lookup.test", "patterns.#"),
			},
		},
	})
}

// testAccAllocationLookupJSONFilter is the CQL filter costs.provider = 'aws' as the JSON document the
// API stores it as.
const testAccAllocationLookupJSONFilter = `jsonencode([{ field = "Provider", operator = "In", values = ["aws"] }])`

const testAccAllocationLookupEntries = `  entries = [
    { key = "Amazon EC2", values = ["platform", "CC-100"], valid_until = "2026-11-01" },
    { key = "Amazon EC2", values = ["data", "CC-300"], valid_from = "2026-11-01" },
  ]
`

// testAccAllocationLookupConfig takes the filter as an HCL expression, so a test can pass jsonencode.
func testAccAllocationLookupConfig(name, lookupName, filter, entries string) string {
	return testAccWorkspaceFixture(name) + fmt.Sprintf(`
resource "costfluent_allocation_lookup" "test" {
  workspace_id = costfluent_workspace.fixture.id
  name         = %q
  key_field    = "ServiceName"
  filter       = %s
  columns = [
    { name = "team", default_value = "unowned", prefer_tag_key = "team" },
    { name = "cost_centre", default_value = "none" },
  ]
%s}
`, lookupName, filter, entries)
}

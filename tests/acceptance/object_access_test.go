package acceptance

import (
	"context"
	"fmt"
	"testing"

	"github.com/costfluent/terraform-provider-costfluent/internal/costfluent"
	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// accessIs checks what the API says of the access of the object in object's state, read through get.
func accessIs(
	object string,
	get func(*costfluent.Client, context.Context, string, string) (*costfluent.ObjectAccess, error),
	restricted bool, grants int,
) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[object]
		if !ok {
			return fmt.Errorf("%s not in state", object)
		}
		access, err := get(testAccClient(), context.Background(), rs.Primary.Attributes["workspace_id"], rs.Primary.ID)
		if err != nil {
			return fmt.Errorf("reading the access of %s: %w", object, err)
		}
		if access.Restricted != restricted || len(access.Grants) != grants {
			return fmt.Errorf("%s: restricted %t with %d grants, want %t with %d", object, access.Restricted,
				len(access.Grants), restricted, grants)
		}
		return nil
	}
}

func testAccDashboardAccessConfig(name, grants string) string {
	return testAccWorkspaceFixture(name) + fmt.Sprintf(`
resource "costfluent_dashboard" "test" {
  workspace_id = costfluent_workspace.fixture.id
  title        = %q
}
%s`, name, grants)
}

func dashboardAccessBlock(grants string) string {
	return fmt.Sprintf(`
resource "costfluent_dashboard_access" "test" {
  workspace_id = costfluent_workspace.fixture.id
  object_id    = costfluent_dashboard.test.id
  grants       = [%s]
}
`, grants)
}

// A dashboard restricted to the organization at Can view, imported, raised to Can edit, the
// restriction lifted when the resource goes while the dashboard stays, and then both destroyed.
// Teams and people are granted in the wire tests: the token this suite runs with may not create a
// team, and the admin key that may carries no dashboard capability.
func TestAccDashboardAccess_lifecycle(t *testing.T) {
	rName := acctest.RandomWithPrefix("tf-acc-test")
	const dashboard, access = "costfluent_dashboard.test", "costfluent_dashboard_access.test"
	org := func(right string) string {
		return fmt.Sprintf(`{ principal_type = "organization", right = %q }`, right)
	}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccDashboardAccessConfig(rName, dashboardAccessBlock(org("canView"))),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(access, "id", dashboard, "id"),
					resource.TestCheckTypeSetElemNestedAttrs(access, "grants.*", map[string]string{
						"principal_type": "organization", "right": "canView",
					}),
					accessIs(dashboard, (*costfluent.Client).GetDashboardAccess, true, 1),
				),
			},
			testAccImportPlansNothing(access),
			{
				Config: testAccDashboardAccessConfig(rName, dashboardAccessBlock(org("canEdit"))),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckTypeSetElemNestedAttrs(access, "grants.*", map[string]string{
						"principal_type": "organization", "right": "canEdit",
					}),
					accessIs(dashboard, (*costfluent.Client).GetDashboardAccess, true, 1),
				),
			},
			{
				Config: testAccDashboardAccessConfig(rName, ""),
				Check:  accessIs(dashboard, (*costfluent.Client).GetDashboardAccess, false, 0),
			},
		},
	})
}

// A cost report and a cost alert restricted to the organization's Owners alone, each through its own
// resource, and lifted when they go.
func TestAccReportAndAlertAccess_ownersOnly(t *testing.T) {
	rName := acctest.RandomWithPrefix("tf-acc-test")
	base := testAccCostAlertConfig(rName, 20, false, "") + fmt.Sprintf(`
resource "costfluent_cost_report" "test" {
  workspace_id  = costfluent_workspace.fixture.id
  title         = %q
  date_interval = "last30Days"
}
`, rName)
	restricted := base + `
resource "costfluent_cost_report_access" "test" {
  workspace_id = costfluent_workspace.fixture.id
  object_id    = costfluent_cost_report.test.id
  grants       = []
}

resource "costfluent_cost_alert_access" "test" {
  workspace_id = costfluent_workspace.fixture.id
  object_id    = costfluent_cost_alert.test.id
  grants       = []
}
`

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: restricted,
				Check: resource.ComposeTestCheckFunc(
					accessIs("costfluent_cost_report.test", (*costfluent.Client).GetCostReportAccess, true, 0),
					accessIs("costfluent_cost_alert.test", (*costfluent.Client).GetCostAlertAccess, true, 0),
				),
			},
			testAccImportPlansNothing("costfluent_cost_report_access.test"),
			testAccImportPlansNothing("costfluent_cost_alert_access.test"),
			{
				Config: base,
				Check: resource.ComposeTestCheckFunc(
					accessIs("costfluent_cost_report.test", (*costfluent.Client).GetCostReportAccess, false, 0),
					accessIs("costfluent_cost_alert.test", (*costfluent.Client).GetCostAlertAccess, false, 0),
				),
			},
		},
	})
}

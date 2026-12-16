package resources_test

import (
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/costfluent/terraform-provider-costfluent/internal/costfluent"
	"github.com/costfluent/terraform-provider-costfluent/internal/fakeapi"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const (
	accessWorkspace = "wsp_0000000000000000000003"
	accessDashboard = "dsh_0000000000000000000001"
	accessReport    = "crp_0000000000000000000001"
	accessAlert     = "alrt_0000000000000000000001"
	accessTeam      = "team_0000000000000000000001"
	accessUser      = "usr_0000000000000000000001"
)

// objectAccessFake keeps each object's access list as the API stores it, keyed by its path, and
// answers a GET or PUT on the access of the objects it was given; any other object is not found.
type objectAccessFake struct {
	mu   sync.Mutex
	live map[string]map[string]any
	// actor is the member a token acts for: as the API does, a restriction it applies keeps that
	// member at canManage whatever the grants sent say. Empty is a service token's or an Owner's.
	actor string
}

func newObjectAccessFake(api *fakeapi.Server, paths ...string) *objectAccessFake {
	fake := &objectAccessFake{live: map[string]map[string]any{}}
	for _, p := range paths {
		fake.live[p] = map[string]any{"restricted": false, "grants": []any{}}
	}
	for _, collection := range []string{"dashboards", "cost-reports", "cost-alerts"} {
		pattern := "/v1/" + collection + "/{id}/access"
		api.Handle("GET "+pattern, func(r fakeapi.Request) fakeapi.Response {
			fake.mu.Lock()
			defer fake.mu.Unlock()
			access, ok := fake.live[r.Path]
			if !ok || r.Query.Get("workspaceId") != accessWorkspace {
				return fakeapi.NotFound()
			}
			return fakeapi.JSON(access)
		})
		api.Handle("PUT "+pattern, func(r fakeapi.Request) fakeapi.Response {
			fake.mu.Lock()
			defer fake.mu.Unlock()
			if _, ok := fake.live[r.Path]; !ok || r.Query.Get("workspaceId") != accessWorkspace {
				return fakeapi.NotFound()
			}
			grants, _ := r.Body["grants"].([]any)
			if r.Body["restricted"] == false && len(grants) > 0 {
				return fakeapi.Problem(http.StatusBadRequest, "validation_failed", "An unrestricted object takes no grants.")
			}
			if fake.actor != "" && r.Body["restricted"] == true {
				kept := make([]any, 0, len(grants)+1)
				for _, g := range grants {
					if principal, _ := g.(map[string]any)["principal"].(map[string]any); principal["type"] != "user" || principal["id"] != fake.actor {
						kept = append(kept, g)
					}
				}
				grants = append(kept, map[string]any{"principal": map[string]any{"type": "user", "id": fake.actor}, "right": "canManage"})
			}
			// The API answers the grants in an order of its own, which the set must not mistake for a change.
			sorted := append([]any(nil), grants...)
			sort.Slice(sorted, func(i, j int) bool { return fmt.Sprint(sorted[i]) > fmt.Sprint(sorted[j]) })
			fake.live[r.Path] = map[string]any{"restricted": r.Body["restricted"], "grants": sorted}
			return fakeapi.JSON(fake.live[r.Path])
		})
	}
	return fake
}

func (f *objectAccessFake) restricted(path string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.live[path]["restricted"] == true
}

// lift is a restriction lifted outside Terraform, in the console.
func (f *objectAccessFake) lift(path string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.live[path] = map[string]any{"restricted": false, "grants": []any{}}
}

// objectAccessConfig restricts one object through the access resource of its kind, such as
// "dashboard_access".
func objectAccessConfig(api *fakeapi.Server, kind, objectID, grants string) string {
	return api.ProviderBlock() + fmt.Sprintf(`
resource "costfluent_%s" "a" {
  workspace_id = %q
  object_id    = %q
  grants       = [%s]
}
`, kind, accessWorkspace, objectID, grants)
}

func grant(principalType, principalID, right string) string {
	if principalID == "" {
		return fmt.Sprintf("{ principal_type = %q, right = %q }", principalType, right)
	}
	return fmt.Sprintf("{ principal_type = %q, principal_id = %q, right = %q }", principalType, principalID, right)
}

// sentGrants checks the last PUT to path restricted the object to exactly want, in any order.
func sentGrants(api *fakeapi.Server, path string, want ...string) resource.TestCheckFunc {
	return func(*terraform.State) error {
		last := api.LastRequest(http.MethodPut, path)
		if last.Body["restricted"] != true {
			return fmt.Errorf("last PUT %s sent %s, want restricted", path, last.Raw)
		}
		grants, _ := last.Body["grants"].([]any)
		var got []string
		for _, g := range grants {
			entry, _ := g.(map[string]any)
			principal, _ := entry["principal"].(map[string]any)
			id, _ := principal["id"].(string)
			got = append(got, fmt.Sprintf("%v %s %v", principal["type"], id, entry["right"]))
		}
		sort.Strings(got)
		sort.Strings(want)
		if strings.Join(got, "|") != strings.Join(want, "|") {
			return fmt.Errorf("last PUT %s sent grants %v, want %v", path, got, want)
		}
		return nil
	}
}

func TestObjectAccessRestrictsChangesImportsAndLiftsOnDestroy(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	path := "/v1/dashboards/" + accessDashboard + "/access"
	access := newObjectAccessFake(api, path)
	const a = "costfluent_dashboard_access.a"
	team := grant("team", accessTeam, "canEdit")
	org := grant("organization", "", "canView")

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		CheckDestroy: func(*terraform.State) error {
			last := api.LastRequest(http.MethodPut, path)
			if last.Body["restricted"] != false || access.restricted(path) {
				return fmt.Errorf("destroy sent %s, want the restriction lifted", last.Raw)
			}
			if grants, _ := last.Body["grants"].([]any); grants == nil || len(grants) != 0 {
				return fmt.Errorf("destroy sent %s, want an empty grants array the API requires", last.Raw)
			}
			return nil
		},
		Steps: []resource.TestStep{
			{
				Config: objectAccessConfig(api, "dashboard_access", accessDashboard, team+", "+org),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(a, "id", accessDashboard),
					resource.TestCheckResourceAttr(a, "grants.#", "2"),
					resource.TestCheckTypeSetElemNestedAttrs(a, "grants.*", map[string]string{
						"principal_type": "team", "principal_id": accessTeam, "right": "canEdit",
					}),
					resource.TestCheckTypeSetElemNestedAttrs(a, "grants.*", map[string]string{
						"principal_type": "organization", "right": "canView",
					}),
					sentGrants(api, path, "team "+accessTeam+" canEdit", "organization  canView"),
				),
			},
			{
				// The API's own order of the same grants is no change.
				Config:   objectAccessConfig(api, "dashboard_access", accessDashboard, org+", "+team),
				PlanOnly: true,
			},
			{
				Config: objectAccessConfig(api, "dashboard_access", accessDashboard,
					grant("team", accessTeam, "canManage")+", "+grant("user", accessUser, "canView")),
				Check: sentGrants(api, path, "team "+accessTeam+" canManage", "user "+accessUser+" canView"),
			},
			{
				ResourceName:      a,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateId:     accessWorkspace + ":" + accessDashboard,
			},
			{
				// Restricted to the Owners alone.
				Config: objectAccessConfig(api, "dashboard_access", accessDashboard, ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(a, "grants.#", "0"),
					sentGrants(api, path),
				),
			},
		},
	})
}

// Each kind reaches its own access path, with the workspace it names.
func TestObjectAccessReachesEachKindsOwnPath(t *testing.T) {
	t.Parallel()
	for kind, object := range map[string][2]string{
		"cost_report_access": {accessReport, "/v1/cost-reports/" + accessReport + "/access"},
		"cost_alert_access":  {accessAlert, "/v1/cost-alerts/" + accessAlert + "/access"},
	} {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			api := fakeapi.New(t)
			access := newObjectAccessFake(api, object[1])
			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: factories,
				CheckDestroy: func(*terraform.State) error {
					return boolError(!access.restricted(object[1]), object[1]+" still restricted after destroy")
				},
				Steps: []resource.TestStep{
					{
						Config: objectAccessConfig(api, kind, object[0], grant("team", accessTeam, "canView")),
						Check: resource.ComposeAggregateTestCheckFunc(
							sentGrants(api, object[1], "team "+accessTeam+" canView"),
							func(*terraform.State) error {
								return boolError(access.restricted(object[1]), object[1]+" is not restricted")
							},
						),
					},
					{
						// Changing the grants updates the restriction in place through the same path.
						Config: objectAccessConfig(api, kind, object[0],
							grant("team", accessTeam, "canEdit")+", "+grant("user", accessUser, "canView")),
						ConfigPlanChecks: resource.ConfigPlanChecks{
							PreApply: []plancheck.PlanCheck{
								plancheck.ExpectResourceAction("costfluent_"+kind+".a", plancheck.ResourceActionUpdate),
							},
						},
						Check: sentGrants(api, object[1], "team "+accessTeam+" canEdit", "user "+accessUser+" canView"),
					},
					{
						ResourceName:      "costfluent_" + kind + ".a",
						ImportState:       true,
						ImportStateVerify: true,
						ImportStateId:     accessWorkspace + ":" + object[0],
					},
				},
			})
		})
	}
}

// A restriction lifted in the console, or an object deleted, is a restriction gone: the next plan
// puts it back rather than failing.
func TestObjectAccessPlansARestrictionLiftedOutsideTerraformBack(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	path := "/v1/dashboards/" + accessDashboard + "/access"
	access := newObjectAccessFake(api, path)
	config := objectAccessConfig(api, "dashboard_access", accessDashboard, grant("team", accessTeam, "canView"))

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{Config: config},
			{
				PreConfig:          func() { access.lift(path) },
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
			{
				Config: config,
				Check:  func(*terraform.State) error { return boolError(access.restricted(path), "restriction not put back") },
			},
		},
	})
}

func boolError(ok bool, message string) error {
	if ok {
		return nil
	}
	return fmt.Errorf("%s", message)
}

func TestObjectAccessRefusesWhatTheAPIWouldOnlyAtApply(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	newObjectAccessFake(api)

	var steps []resource.TestStep
	for config, want := range map[string]string{
		objectAccessConfig(api, "dashboard_access", accessReport, ""):                                           `Expected token starting with "dsh_"`,
		objectAccessConfig(api, "cost_alert_access", accessAlert, grant("organization", accessTeam, "canView")): `A grant to the organization names no principal_id`,
		objectAccessConfig(api, "cost_alert_access", accessAlert, grant("user", "", "canView")):                 `A user grant names the user's ID in principal_id`,
		objectAccessConfig(api, "cost_alert_access", accessAlert, grant("user", accessTeam, "canView")):         `A user's ID starts with "usr_"`,
		objectAccessConfig(api, "cost_alert_access", accessAlert, grant("team", accessTeam, "owner")):           `value must be one of`,
	} {
		steps = append(steps, resource.TestStep{Config: config, PlanOnly: true, ExpectError: regexp.MustCompile(regexp.QuoteMeta(want))})
	}
	resource.UnitTest(t, resource.TestCase{ProtoV6ProviderFactories: factories, Steps: steps})
}

// Each kind needs its own capability: a token without manageAlerts is refused a cost alert's
// restriction at plan, and may still restrict a dashboard and lift that restriction again.
func TestObjectAccessPlanNeedsTheCapabilityOfItsKind(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	path := "/v1/dashboards/" + accessDashboard + "/access"
	access := newObjectAccessFake(api, path)
	api.Me(without(costfluent.CapabilityManageAlerts))

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		CheckDestroy: func(*terraform.State) error {
			return boolError(!access.restricted(path), "the dashboard is still restricted after destroy")
		},
		Steps: []resource.TestStep{
			{
				Config:      objectAccessConfig(api, "cost_alert_access", accessAlert, ""),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile("lacks `manageAlerts`"),
			},
			{Config: objectAccessConfig(api, "dashboard_access", accessDashboard, "")},
		},
	})
}

// Restricting a report or a dashboard, or changing who it is shared with, moves its version and
// nothing Terraform manages, as a destroy that lifts the restriction before deleting the object
// does. Its update and its destroy each apply on their one retry, carrying the version the
// restriction left, rather than stopping as changed outside Terraform.
func TestRestrictingAReportOrDashboardDoesNotStopItsUpdateOrDestroy(t *testing.T) {
	t.Parallel()
	for _, r := range versionedResources() {
		if r.kind != "Cost report" && r.kind != "Dashboard" {
			continue
		}
		t.Run(r.kind, func(t *testing.T) {
			t.Parallel()
			api := fakeapi.New(t)
			r.fake(api)
			var id, restrictedTag string
			restrictBefore := func(method string) func() {
				return func() {
					ids := api.IDs(r.path)
					if len(ids) != 1 {
						t.Fatalf("%s = %v, want one", r.path, ids)
					}
					id = ids[0]
					api.BeforeNext(method, r.path+"/"+id, func() {
						api.Update(r.path, id, func(obj map[string]any) { obj["restricted"] = true })
						restrictedTag = api.ETag(r.path, id)
					})
				}
			}
			retried := func(method string) resource.TestCheckFunc {
				return func(*terraform.State) error {
					writes := api.Requests(method, r.path+"/"+id)
					if len(writes) < 2 {
						return fmt.Errorf("sent %d %s, want the refused one and one retry", len(writes), method)
					}
					if got := writes[len(writes)-1].Header.Get("If-Match"); got == "" || got != restrictedTag {
						return fmt.Errorf("retry sent If-Match %q, want the version the restriction left %q", got, restrictedTag)
					}
					return nil
				}
			}

			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: factories,
				Steps: []resource.TestStep{
					{Config: r.config(api, "First")},
					{
						PreConfig: restrictBefore(r.method),
						Config:    r.config(api, "Second"),
						Check: resource.ComposeAggregateTestCheckFunc(
							retried(r.method),
							func(*terraform.State) error {
								obj, _ := api.Get(r.path, id)
								return boolError(obj[r.field] == "Second", fmt.Sprintf("%s = %v, want the update applied", r.field, obj[r.field]))
							},
						),
					},
					{
						PreConfig: restrictBefore(http.MethodDelete),
						Config:    api.ProviderBlock(),
						Check: resource.ComposeAggregateTestCheckFunc(
							retried(http.MethodDelete),
							func(*terraform.State) error {
								return boolError(len(api.IDs(r.path)) == 0, "the destroy left it in place")
							},
						),
					},
				},
			})
		})
	}
}

// A member's token keeps that member able to manage what it restricts, as the API does: a config
// leaving them out, or naming them below canManage, fails with the grant to add rather than an
// inconsistent result, and one naming them at canManage applies and plans no change.
// A create the API answers with a grant the config left out has still restricted the object, so it is
// recorded, tainted, and the destroy that follows lifts the restriction rather than leaving it unmanaged.
func TestObjectAccessByAMembersToken_ACreateThatFails_LeavesTheRestrictionForTheDestroyToLift(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	path := "/v1/dashboards/" + accessDashboard + "/access"
	fake := newObjectAccessFake(api, path)
	fake.actor = accessUser

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		CheckDestroy: func(*terraform.State) error {
			fake.mu.Lock()
			defer fake.mu.Unlock()
			if fake.live[path]["restricted"] != false {
				return fmt.Errorf("the dashboard is still restricted after the destroy: %v", fake.live[path])
			}
			return nil
		},
		Steps: []resource.TestStep{
			{
				Config:      objectAccessConfig(api, "dashboard_access", accessDashboard, grant("team", accessTeam, "canView")),
				ExpectError: regexp.MustCompile(`acts\s+for\s+user\s+` + accessUser),
			},
			{
				// Recorded tainted, the access is replaced once the config names the member.
				Config: objectAccessConfig(api, "dashboard_access", accessDashboard, grant("team", accessTeam, "canView")+", "+grant("user", accessUser, "canManage")),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("costfluent_dashboard_access.a", plancheck.ResourceActionDestroyBeforeCreate),
					},
				},
			},
			{
				// The destroy that follows lifts the restriction (CheckDestroy).
				Config:  objectAccessConfig(api, "dashboard_access", accessDashboard, grant("team", accessTeam, "canView")+", "+grant("user", accessUser, "canManage")),
				Destroy: true,
			},
		},
	})
}

func TestObjectAccessByAMembersToken_SaysToGrantThatMemberCanManage(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	path := "/v1/dashboards/" + accessDashboard + "/access"
	fake := newObjectAccessFake(api, path)
	fake.actor = accessUser
	team := grant("team", accessTeam, "canView")

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{
				Config:      objectAccessConfig(api, "dashboard_access", accessDashboard, team),
				ExpectError: regexp.MustCompile(`acts\s+for\s+user\s+` + accessUser + `(?s:.*)principal_id\s*=\s*"` + accessUser + `",\s*right\s*=\s*"canManage"`),
			},
			{
				Config:      objectAccessConfig(api, "dashboard_access", accessDashboard, team+", "+grant("user", accessUser, "canView")),
				ExpectError: regexp.MustCompile(`acts\s+for\s+user\s+` + accessUser),
			},
			{
				Config: objectAccessConfig(api, "dashboard_access", accessDashboard, team+", "+grant("user", accessUser, "canManage")),
				Check:  sentGrants(api, path, "team "+accessTeam+" canView", "user "+accessUser+" canManage"),
			},
			{
				Config:   objectAccessConfig(api, "dashboard_access", accessDashboard, team+", "+grant("user", accessUser, "canManage")),
				PlanOnly: true,
			},
		},
	})
}

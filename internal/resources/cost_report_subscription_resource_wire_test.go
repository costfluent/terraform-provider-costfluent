package resources_test

import (
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/costfluent/terraform-provider-costfluent/internal/fakeapi"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const (
	subscriptionReport = "crp_0000000000000000000001"
	subscriptionApp    = "app_0000000000000000000001"
)

// subscriptionZones are the zones the fake knows. The API trims a zone and finds it whatever its
// case, storing its own spelling, and an alias such as US/Eastern is its own id there.
var subscriptionZones = []string{"Europe/Berlin", "America/New_York", "US/Eastern"}

func subscriptionZone(v any) any {
	s, ok := v.(string)
	if !ok {
		return v
	}
	for _, zone := range subscriptionZones {
		if strings.EqualFold(zone, strings.TrimSpace(s)) {
			return zone
		}
	}
	return s
}

// subscriptionFake serves /v1/cost-report-subscriptions as the API does: the create answers the
// id, an update is a PATCH naming the workspace in its body and answers the subscription, every
// write is versioned, each app is stored once, and the workspace's zone and 9 o'clock fill what a
// create leaves out.
func subscriptionFake(api *fakeapi.Server) {
	const path = "/v1/cost-report-subscriptions"
	api.Collection(path, fakeapi.Collection{
		IDPrefix:              "crs_",
		Versioned:             true,
		Scope:                 fakeapi.WorkspaceScoped,
		UpdateMethod:          http.MethodPatch,
		UpdateWorkspaceInBody: true,
		Create: func(body map[string]any) map[string]any {
			obj := map[string]any{
				"costReportId": body["costReportId"], "name": body["name"], "scheduleType": body["scheduleType"],
				"deliveryHour": float64(9), "timeZone": "Europe/Berlin", "appIds": distinctApps(body["appIds"]), "isActive": true,
				"createdAt": "2026-10-01T09:30:00Z",
			}
			if hour, ok := body["deliveryHour"]; ok {
				obj["deliveryHour"] = hour
			}
			if zone, ok := body["timeZone"]; ok {
				obj["timeZone"] = subscriptionZone(zone)
			}
			for _, day := range []string{"dayOfWeek", "dayOfMonth", "weekOfMonth"} {
				if v, ok := body[day]; ok {
					obj[day] = v
				}
			}
			if blocks, ok := body["blocks"]; ok {
				obj["blocks"] = storedBlocks(blocks)
			}
			return obj
		},
		Created: fakeapi.IDOnly,
		Apply: func(obj, body map[string]any) {
			for k, v := range body {
				if v != nil && k != "workspaceId" {
					obj[k] = v
				}
			}
			if zone, ok := body["timeZone"]; ok {
				obj["timeZone"] = subscriptionZone(zone)
			}
			if apps, ok := body["appIds"]; ok {
				obj["appIds"] = distinctApps(apps)
			}
			// A day of the month replaces a stored week and its weekday, a week a stored day of the month.
			if _, ok := body["dayOfMonth"]; ok {
				delete(obj, "weekOfMonth")
				if _, weekday := body["dayOfWeek"]; !weekday {
					delete(obj, "dayOfWeek")
				}
			}
			if _, ok := body["weekOfMonth"]; ok {
				delete(obj, "dayOfMonth")
			}
			if blocks, ok := body["blocks"]; ok {
				obj["blocks"] = storedBlocks(blocks)
				if list, _ := blocks.([]any); len(list) == 0 {
					delete(obj, "blocks")
				}
			}
		},
	})
	// Pausing and resuming answer 204 with the new version, and refuse a stale If-Match.
	toggle := func(active bool) fakeapi.Handler {
		return func(r fakeapi.Request) fakeapi.Response {
			id := r.PathValue("id")
			if _, ok := api.Get(path, id); !ok || r.Query.Get("workspaceId") != testWorkspace {
				return fakeapi.NotFound()
			}
			if match := r.Header.Get("If-Match"); match != "" && match != api.ETag(path, id) {
				return fakeapi.Problem(http.StatusPreconditionFailed, "precondition_failed", "The resource changed since it was read")
			}
			api.Update(path, id, func(obj map[string]any) { obj["isActive"] = active })
			resp := fakeapi.NoContent()
			resp.Header = http.Header{"Etag": []string{api.ETag(path, id)}}
			return resp
		}
	}
	api.Handle("POST "+path+"/{id}/activate", toggle(true))
	api.Handle("POST "+path+"/{id}/deactivate", toggle(false))
}

// storedBlocks is a delivery's blocks as the API stores and answers them: every option the kind takes
// filled with its default, and amounts with eight decimals.
func storedBlocks(sent any) any {
	blocks, ok := sent.([]any)
	if !ok {
		return sent
	}
	stored := make([]any, 0, len(blocks))
	for _, b := range blocks {
		block := map[string]any{}
		for k, v := range b.(map[string]any) {
			block[k] = v
		}
		switch block["kind"] {
		case "topGroups":
			if _, ok := block["limit"]; !ok {
				block["limit"] = float64(5)
			}
		case "changes":
			defaults := map[string]any{"limit": float64(10), "direction": "both", "layout": "tree", "minAmount": "0", "minPercent": "0"}
			for k, v := range defaults {
				if _, ok := block[k]; !ok {
					block[k] = v
				}
			}
			for _, k := range []string{"minAmount", "minPercent"} {
				block[k] = eightDecimals(block[k])
			}
		}
		stored = append(stored, block)
	}
	return stored
}

// distinctApps is a list of app IDs as the API stores it: each once, in the order first sent.
func distinctApps(sent any) any {
	apps, ok := sent.([]any)
	if !ok {
		return sent
	}
	stored := []any{}
	for _, app := range apps {
		if !slices.Contains(stored, app) {
			stored = append(stored, app)
		}
	}
	return stored
}

func subscriptionConfig(api *fakeapi.Server, extra string) string {
	return api.ProviderBlock() + fmt.Sprintf(`
resource "costfluent_cost_report_subscription" "s" {
  workspace_id   = %q
  cost_report_id = %q
  name           = "Weekly spend"
  schedule_type  = "weekly"
  app_ids        = [%q]
%s}
`, testWorkspace, subscriptionReport, subscriptionApp, extra)
}

// subscriptionConfigOf is subscriptionConfig on another schedule type.
func subscriptionConfigOf(api *fakeapi.Server, scheduleType, extra string) string {
	return strings.Replace(subscriptionConfig(api, extra), `schedule_type  = "weekly"`, fmt.Sprintf(`schedule_type  = %q`, scheduleType), 1)
}

func subscriptionOnlyID(t *testing.T, api *fakeapi.Server) string {
	t.Helper()
	ids := api.IDs("/v1/cost-report-subscriptions")
	if len(ids) != 1 {
		t.Fatalf("subscriptions = %v, want one", ids)
	}
	return ids[0]
}

func TestCostReportSubscriptionLifecycle(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	subscriptionFake(api)
	const res = "costfluent_cost_report_subscription.s"
	var readTag string

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{
				Config: subscriptionConfig(api, ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(res, "delivery_hour", "9"),
					resource.TestCheckResourceAttr(res, "time_zone", "Europe/Berlin"),
					resource.TestCheckResourceAttr(res, "is_active", "true"),
					resource.TestCheckResourceAttr(res, "app_ids.0", subscriptionApp),
					resource.TestMatchResourceAttr(res, "id", regexp.MustCompile(`^crs_.{22}$`)),
					func(*terraform.State) error {
						create := api.LastRequest(http.MethodPost, "/v1/cost-report-subscriptions")
						if create.Body["workspaceId"] != testWorkspace || create.Body["costReportId"] != subscriptionReport {
							return fmt.Errorf("create body = %s", create.Raw)
						}
						for _, omitted := range []string{"deliveryHour", "timeZone"} {
							if _, sent := create.Body[omitted]; sent {
								return fmt.Errorf("create sent unset %s: %s", omitted, create.Raw)
							}
						}
						return nil
					},
				),
			},
			{
				// The PATCH carries the ETag of the last read, and the pause after it the PATCH's.
				PreConfig: func() { readTag = api.ETag("/v1/cost-report-subscriptions", subscriptionOnlyID(t, api)) },
				Config:    subscriptionConfig(api, "  delivery_hour = 7\n  is_active = false\n"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(res, "delivery_hour", "7"),
					resource.TestCheckResourceAttr(res, "is_active", "false"),
					func(*terraform.State) error {
						id := subscriptionOnlyID(t, api)
						update := api.LastRequest(http.MethodPatch, "/v1/cost-report-subscriptions/"+id)
						if update.Body["workspaceId"] != testWorkspace || update.Body["deliveryHour"] != float64(7) {
							return fmt.Errorf("update body = %s", update.Raw)
						}
						for _, unchanged := range []string{"name", "scheduleType", "appIds", "timeZone"} {
							if _, sent := update.Body[unchanged]; sent {
								return fmt.Errorf("update sent unchanged %s: %s", unchanged, update.Raw)
							}
						}
						if got := update.Header.Get("If-Match"); got == "" || got != readTag {
							return fmt.Errorf("update sent If-Match %q, want the ETag of the last read %q", got, readTag)
						}
						pauses := api.Requests(http.MethodPost, "/v1/cost-report-subscriptions/"+id+"/deactivate")
						if len(pauses) != 1 {
							return fmt.Errorf("the notification was not paused")
						}
						if got := pauses[0].Header.Get("If-Match"); got == "" || got == readTag {
							return fmt.Errorf("pause sent If-Match %q, want the version the update answered", got)
						}
						return nil
					},
				),
			},
			{
				// The pause changed the version; Terraform kept the one it produced, so the next write
				// carries it rather than being refused for Terraform's own change.
				PreConfig: func() { readTag = api.ETag("/v1/cost-report-subscriptions", subscriptionOnlyID(t, api)) },
				Config:    subscriptionConfig(api, "  delivery_hour = 7\n"),
				Check: func(*terraform.State) error {
					id := subscriptionOnlyID(t, api)
					if len(api.Requests(http.MethodPost, "/v1/cost-report-subscriptions/"+id+"/activate")) != 1 {
						return fmt.Errorf("the notification was not resumed")
					}
					if got := api.LastRequest(http.MethodPatch, "/v1/cost-report-subscriptions/"+id).Header.Get("If-Match"); got != readTag {
						return fmt.Errorf("update sent If-Match %q, want the ETag of the version after the pause %q", got, readTag)
					}
					return nil
				},
			},
			{
				ResourceName:      res,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: func(*terraform.State) (string, error) {
					return testWorkspace + ":" + subscriptionOnlyID(t, api), nil
				},
			},
		},
		CheckDestroy: func(*terraform.State) error {
			if ids := api.IDs("/v1/cost-report-subscriptions"); len(ids) != 0 {
				return fmt.Errorf("subscriptions left after destroy: %v", ids)
			}
			return nil
		},
	})
}

// A notification deleted outside Terraform, in the console or with its report, reads as 404, leaves
// the state, and is planned again.
func TestCostReportSubscriptionDeletedOutsideTerraformIsRecreated(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	subscriptionFake(api)
	const path = "/v1/cost-report-subscriptions"

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{Config: subscriptionConfig(api, "")},
			{
				PreConfig: func() { api.Remove(path, subscriptionOnlyID(t, api)) },
				Config:    subscriptionConfig(api, ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("costfluent_cost_report_subscription.s", plancheck.ResourceActionCreate),
					},
				},
				Check: func(*terraform.State) error {
					if creates := api.Requests(http.MethodPost, path); len(creates) != 2 {
						return fmt.Errorf("creates = %d, want the notification created again", len(creates))
					}
					return nil
				},
			},
		},
	})
}

// A destroy that races a deletion in the console reads the notification, then its DELETE answers 404:
// the notification is gone either way, so the destroy succeeds.
func TestCostReportSubscriptionDeleteOfAnAlreadyGoneNotificationSucceeds(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	subscriptionFake(api)
	const path = "/v1/cost-report-subscriptions"
	var item string

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{Config: subscriptionConfig(api, "")},
			{
				PreConfig: func() {
					item = path + "/" + subscriptionOnlyID(t, api)
					api.FailNext(http.MethodDelete, item, fakeapi.NotFound())
				},
				Config: api.ProviderBlock(),
				Check: func(*terraform.State) error {
					if deletes := api.Requests(http.MethodDelete, item); len(deletes) != 1 {
						return fmt.Errorf("deletes = %d, want the one answered 404", len(deletes))
					}
					return nil
				},
			},
		},
	})
}

// The API stores a zone in its own spelling, so state keeps the configured one while it names the
// same zone: a padded or case-variant time_zone neither fails the apply nor plans an update.
func TestCostReportSubscriptionKeepsTheConfiguredSpellingOfItsZone(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	subscriptionFake(api)
	const res = "costfluent_cost_report_subscription.s"
	step := func(configured, stored string) resource.TestStep {
		return resource.TestStep{
			Config: subscriptionConfig(api, fmt.Sprintf("  time_zone = %q\n", configured)),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(res, "time_zone", configured),
				func(*terraform.State) error {
					obj, _ := api.Get("/v1/cost-report-subscriptions", subscriptionOnlyID(t, api))
					if obj["timeZone"] != stored {
						return fmt.Errorf("stored zone = %v, want %s", obj["timeZone"], stored)
					}
					return nil
				},
			),
		}
	}

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			step(" europe/berlin", "Europe/Berlin"),
			step("Europe/Berlin  ", "Europe/Berlin"),
			step("AMERICA/NEW_YORK", "America/New_York"),
			step("US/Eastern", "US/Eastern"),
			step("America/New_York", "America/New_York"),
		},
	})
}

func TestCostReportSubscriptionCreatedPausedIsPausedAfterCreate(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	subscriptionFake(api)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{
				Config: subscriptionConfig(api, "  is_active = false\n"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("costfluent_cost_report_subscription.s", "is_active", "false"),
					func(*terraform.State) error {
						obj, _ := api.Get("/v1/cost-report-subscriptions", subscriptionOnlyID(t, api))
						if obj["isActive"] != false {
							return fmt.Errorf("stored = %v", obj)
						}
						return nil
					},
				),
			},
		},
	})
}

func TestCostReportSubscriptionCreateWhoseReadFailsIsTainted(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	subscriptionFake(api)
	createWhoseReadFailsIsTainted(t, api, "/v1/cost-report-subscriptions", "crs_", "costfluent_cost_report_subscription.s",
		subscriptionConfig(api, ""), "Failed to create report notification")
}

func TestCostReportSubscriptionRefusesAnHourOutsideTheDayAndAnEmptyDestination(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{
				Config:      subscriptionConfig(api, "  delivery_hour = 24\n"),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`between 0 and 23`),
			},
			{
				Config: api.ProviderBlock() + fmt.Sprintf(`
resource "costfluent_cost_report_subscription" "s" {
  workspace_id   = %q
  cost_report_id = %q
  name           = "Weekly spend"
  schedule_type  = "weekly"
  app_ids        = []
}
`, testWorkspace, subscriptionReport),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`at least 1`),
			},
		},
	})
}

// The API stores a repeated app once, so app_ids naming one twice could never apply as configured: a
// plan refuses it, naming the attribute, before any request reaches the API.
func TestCostReportSubscriptionRepeatedAppIsRefusedAtPlan(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	subscriptionFake(api)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{
				Config: api.ProviderBlock() + fmt.Sprintf(`
resource "costfluent_cost_report_subscription" "s" {
  workspace_id   = %q
  cost_report_id = %q
  name           = "Weekly spend"
  schedule_type  = "weekly"
  app_ids        = [%q, "app_0000000000000000000002", %q]
}
`, testWorkspace, subscriptionReport, subscriptionApp, subscriptionApp),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)Duplicate List Value.*app_ids`),
			},
		},
		CheckDestroy: func(*terraform.State) error {
			if sent := api.Requests("", "/v1/cost-report-subscriptions"); len(sent) != 0 {
				return fmt.Errorf("a refused plan reached the API: %v", sent)
			}
			return nil
		},
	})
}

func TestCostReportSubscriptionAPIErrorsBecomeDiagnostics(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	subscriptionFake(api)
	const path = "/v1/cost-report-subscriptions"
	fail := func(method, suffix, detail string) func() {
		return func() {
			api.FailNext(method, path+"/"+subscriptionOnlyID(t, api)+suffix, fakeapi.Problem(http.StatusBadRequest, "Validation", detail))
		}
	}

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{
				PreConfig: func() {
					api.FailNext(http.MethodPost, path, fakeapi.Problem(http.StatusBadRequest, "Validation", "Only email apps receive reports"))
				},
				Config:      subscriptionConfig(api, ""),
				ExpectError: regexp.MustCompile(`Failed to create report notification(.|\n)*Only email apps`),
			},
			{Config: subscriptionConfig(api, "")},
			{
				PreConfig:   fail(http.MethodPatch, "", "Unknown time zone"),
				Config:      subscriptionConfig(api, "  time_zone = \"Mars/Olympus\"\n"),
				ExpectError: regexp.MustCompile(`Failed to update report notification(.|\n)*Unknown time zone`),
			},
			{
				PreConfig:   fail(http.MethodPost, "/deactivate", "Already paused"),
				Config:      subscriptionConfig(api, "  is_active = false\n"),
				ExpectError: regexp.MustCompile(`Failed to pause or resume report notification(.|\n)*Already paused`),
			},
			{
				PreConfig:   fail(http.MethodGet, "", "Reports are not in this plan"),
				Config:      subscriptionConfig(api, ""),
				ExpectError: regexp.MustCompile(`Failed to read report notification(.|\n)*not in this plan`),
			},
			{
				PreConfig:   fail(http.MethodDelete, "", "Delivery in progress"),
				Config:      api.ProviderBlock(),
				ExpectError: regexp.MustCompile(`Failed to delete report notification(.|\n)*in progress`),
			},
		},
	})
}

func TestCostReportSubscriptionPauseFailureAfterCreateIsTainted(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	subscriptionFake(api)
	first := "crs_" + fmt.Sprintf("%022d", 1)
	api.FailNext(http.MethodPost, "/v1/cost-report-subscriptions/"+first+"/deactivate",
		fakeapi.Problem(http.StatusForbidden, "Forbidden", "Pausing needs the editor role"))

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{
				Config:      subscriptionConfig(api, "  is_active = false\n"),
				ExpectError: regexp.MustCompile(`Failed to pause the new report notification(.|\n)*editor role`),
			},
			{
				Config:             subscriptionConfig(api, "  is_active = false\n"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
				Check: func(*terraform.State) error {
					if ids := api.IDs("/v1/cost-report-subscriptions"); len(ids) != 1 {
						return fmt.Errorf("subscriptions = %v", ids)
					}
					return nil
				},
			},
		},
	})
}

const subscriptionBlocksConfig = `  day_of_week = "wednesday"
  blocks = [
    { kind = "summary" },
    { kind = "changes", group_by = [{ dimension = "ServiceName" }, { dimension = "SubAccount" }], min_amount = "25.5" },
    { kind = "text", text = "Spend for {report}" },
  ]
`

// Blocks and a weekday are sent as configured, read back without a diff although the API fills
// each block's defaults and writes amounts with eight decimals, and taking either out of the
// configuration sends what returns the delivery to its default.
func TestCostReportSubscriptionBlocksAndWeekdayRoundTripAndClear(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	subscriptionFake(api)
	const res = "costfluent_cost_report_subscription.s"

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{
				Config: subscriptionConfig(api, subscriptionBlocksConfig),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(res, "day_of_week", "wednesday"),
					resource.TestCheckResourceAttr(res, "blocks.#", "3"),
					resource.TestCheckResourceAttr(res, "blocks.1.min_amount", "25.5"),
					resource.TestCheckNoResourceAttr(res, "blocks.1.limit"),
					resource.TestCheckNoResourceAttr(res, "blocks.1.direction"),
					func(*terraform.State) error {
						create := api.LastRequest(http.MethodPost, "/v1/cost-report-subscriptions")
						blocks, _ := create.Body["blocks"].([]any)
						if create.Body["dayOfWeek"] != "wednesday" || len(blocks) != 3 {
							return fmt.Errorf("create body = %s", create.Raw)
						}
						changes := blocks[1].(map[string]any)
						if changes["minAmount"] != "25.5" || changes["limit"] != nil || len(changes["groupBy"].([]any)) != 2 {
							return fmt.Errorf("changes block = %v", changes)
						}
						if summary := blocks[0].(map[string]any); len(summary) != 1 {
							return fmt.Errorf("a summary block sent options: %v", summary)
						}
						return nil
					},
				),
			},
			{
				Config:           subscriptionConfig(api, subscriptionBlocksConfig),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}},
			},
			{
				// An import has no configuration to read the blocks against, yet plans nothing.
				Config:          subscriptionConfig(api, subscriptionBlocksConfig),
				ResourceName:    res,
				ImportState:     true,
				ImportStateKind: resource.ImportBlockWithID,
				ImportStateIdFunc: func(*terraform.State) (string, error) {
					return testWorkspace + ":" + subscriptionOnlyID(t, api), nil
				},
				ImportPlanChecks: resource.ImportPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}},
			},
			{
				Config: subscriptionConfig(api, ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr(res, "day_of_week"),
					resource.TestCheckNoResourceAttr(res, "blocks"),
					func(*terraform.State) error {
						update := api.LastRequest(http.MethodPatch, "/v1/cost-report-subscriptions/"+subscriptionOnlyID(t, api))
						blocks, sent := update.Body["blocks"].([]any)
						if update.Body["dayOfWeek"] != "monday" || !sent || len(blocks) != 0 {
							return fmt.Errorf("update body = %s, want Monday and no blocks", update.Raw)
						}
						return nil
					},
				),
			},
		},
	})
}

// A savings block is sent with its view, read back without a diff and imported as configured; a
// change elsewhere sends no blocks.
func TestCostReportSubscriptionSavingsBlockRoundTrips(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	subscriptionFake(api)
	const res = "costfluent_cost_report_subscription.s"
	const view = "svw_0000000000000000000001"
	blocks := func(view string) string {
		return fmt.Sprintf("  blocks = [{ kind = \"summary\" }, { kind = \"savings\", savings_view_id = %q }]\n", view)
	}

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{
				Config: subscriptionConfig(api, blocks(view)),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(res, "blocks.1.kind", "savings"),
					resource.TestCheckResourceAttr(res, "blocks.1.savings_view_id", view),
					resource.TestCheckNoResourceAttr(res, "blocks.0.savings_view_id"),
					func(*terraform.State) error {
						create := api.LastRequest(http.MethodPost, "/v1/cost-report-subscriptions")
						sent, _ := create.Body["blocks"].([]any)
						if len(sent) != 2 {
							return fmt.Errorf("create body = %s", create.Raw)
						}
						if savings := sent[1].(map[string]any); savings["kind"] != "savings" || savings["savingsViewId"] != view || len(savings) != 2 {
							return fmt.Errorf("savings block = %v", savings)
						}
						if summary := sent[0].(map[string]any); len(summary) != 1 {
							return fmt.Errorf("a summary block sent options: %v", summary)
						}
						return nil
					},
				),
			},
			{
				Config:           subscriptionConfig(api, blocks(view)),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}},
			},
			{
				Config:          subscriptionConfig(api, blocks(view)),
				ResourceName:    res,
				ImportState:     true,
				ImportStateKind: resource.ImportBlockWithID,
				ImportStateIdFunc: func(*terraform.State) (string, error) {
					return testWorkspace + ":" + subscriptionOnlyID(t, api), nil
				},
				ImportPlanChecks: resource.ImportPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}},
			},
			{
				Config: subscriptionConfig(api, blocks("svw_0000000000000000000002")),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(res, "blocks.1.savings_view_id", "svw_0000000000000000000002"),
					func(*terraform.State) error {
						update := api.LastRequest(http.MethodPatch, "/v1/cost-report-subscriptions/"+subscriptionOnlyID(t, api))
						sent, _ := update.Body["blocks"].([]any)
						if len(sent) != 2 || sent[1].(map[string]any)["savingsViewId"] != "svw_0000000000000000000002" {
							return fmt.Errorf("update body = %s", update.Raw)
						}
						return nil
					},
				),
			},
		},
	})
}

// A monthly schedule moves between the n-th weekday and a day of the month, and back to the 1st
// when neither is configured, in place.
func TestCostReportSubscriptionMonthlyDaysMoveBetweenWeekAndDay(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	subscriptionFake(api)
	const res = "costfluent_cost_report_subscription.s"
	lastUpdate := func() map[string]any {
		return api.LastRequest(http.MethodPatch, "/v1/cost-report-subscriptions/"+subscriptionOnlyID(t, api)).Body
	}

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{
				Config: subscriptionConfigOf(api, "monthly", "  day_of_week = \"tuesday\"\n  week_of_month = \"first\"\n"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(res, "week_of_month", "first"),
					resource.TestCheckResourceAttr(res, "day_of_week", "tuesday"),
				),
			},
			{
				Config: subscriptionConfigOf(api, "monthly", "  day_of_month = 15\n"),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(res, plancheck.ResourceActionUpdate),
				}},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(res, "day_of_month", "15"),
					resource.TestCheckNoResourceAttr(res, "week_of_month"),
					resource.TestCheckNoResourceAttr(res, "day_of_week"),
					func(*terraform.State) error {
						if body := lastUpdate(); body["dayOfMonth"] != float64(15) || body["weekOfMonth"] != nil {
							return fmt.Errorf("update body = %v", body)
						}
						return nil
					},
				),
			},
			{
				Config: subscriptionConfigOf(api, "monthly", ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr(res, "day_of_month"),
					func(*terraform.State) error {
						if body := lastUpdate(); body["dayOfMonth"] != float64(1) {
							return fmt.Errorf("update body = %v, want the 1st", body)
						}
						return nil
					},
				),
			},
			{
				Config: subscriptionConfigOf(api, "onDemand", ""),
				Check:  resource.TestCheckResourceAttr(res, "schedule_type", "onDemand"),
			},
			{
				Config: subscriptionConfigOf(api, "weekdays", ""),
				Check:  resource.TestCheckResourceAttr(res, "schedule_type", "weekdays"),
			},
		},
	})
}

// What the API refuses about days and blocks is refused at plan, naming the attribute, before any
// request reaches the API.
func TestCostReportSubscriptionDaysAndBlocksTheAPIRefusesAreRefusedAtPlan(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	subscriptionFake(api)
	changes := `{ kind = "changes", group_by = [{ dimension = "ServiceName" }] }`
	cases := []struct {
		scheduleType, extra, want string
	}{
		{"weekly", "  week_of_month = \"first\"\n", `Only a monthly schedule takes week_of_month`},
		{"weekly", "  day_of_month = 3\n", `takes day_of_week, not day_of_month`},
		{"monthly", "  week_of_month = \"first\"\n", `needs the day_of_week`},
		{"monthly", "  day_of_week = \"monday\"\n", `only with week_of_month`},
		{"monthly", "  day_of_week = \"monday\"\n  week_of_month = \"last\"\n  day_of_month = 2\n", `not both`},
		{"daily", "  day_of_week = \"monday\"\n", `takes no day`},
		{"monthly", "  day_of_month = 29\n", `between 1 and 28`},
		{"weekly", "  blocks = [{ kind = \"summary\", limit = 5 }]\n", `A summary block takes no limit`},
		{"weekly", "  blocks = [{ kind = \"changes\" }]\n", `groups by at least one dimension`},
		{"weekly", "  blocks = [{ kind = \"text\" }]\n", `needs its text`},
		{"weekly", fmt.Sprintf("  blocks = [{ kind = \"text\", text = %q }]\n", strings.Repeat("x", 1001)), `at most 1000 characters`},
		{"weekly", "  blocks = [" + strings.Repeat(changes+", ", 4) + "]\n", `at most 3 changes blocks`},
		{"weekly", "  blocks = [{ kind = \"savings\" }]\n", `A savings block names its saved savings view`},
		{"weekly", "  blocks = [{ kind = \"text\", text = \"Hi\", savings_view_id = \"svw_0000000000000000000001\" }]\n", `A text block takes no savings_view_id`},
		{"weekly", "  blocks = [{ kind = \"savings\", savings_view_id = \"flt_0000000000000000000001\" }]\n", `svw_`},
		{"weekly", "  blocks = [{ kind = \"savings\", savings_view_id = \"svw_0000000000000000000001\", limit = 5 }]\n", `A savings block takes no limit`},
		{"weekly", "  blocks = [{ kind = \"topGroups\", limit = 51 }]\n", `between 5 and 50`},
		{"weekly", "  blocks = [{ kind = \"changes\", group_by = [{ dimension = \"ServiceName\" }], min_amount = \"-1\" }]\n", `non-negative decimal`},
	}
	for _, c := range cases {
		t.Run(c.want, func(t *testing.T) {
			t.Parallel()
			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: factories,
				Steps: []resource.TestStep{{
					Config:      subscriptionConfigOf(api, c.scheduleType, c.extra),
					PlanOnly:    true,
					ExpectError: regexp.MustCompile(regexp.QuoteMeta(c.want)),
				}},
			})
		})
	}
	if sent := api.Requests("", "/v1/cost-report-subscriptions"); len(sent) != 0 {
		t.Fatalf("a refused plan reached the API: %v", sent)
	}
}

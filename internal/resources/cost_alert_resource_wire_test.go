package resources_test

import (
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/costfluent/terraform-provider-costfluent/internal/costfluent"
	"github.com/costfluent/terraform-provider-costfluent/internal/fakeapi"
	"github.com/costfluent/terraform-provider-costfluent/internal/resources"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const (
	costAlertProvider = "prv_0000000000000000000042"
	costAlertApp      = "app_0000000000000000000007"

	costAlertQuery     = "costs.service = 'Amazon EC2'"
	costAlertStored    = `[{"field":"ServiceName","operator":"In","values":["Amazon EC2"]}]`
	costAlertAWSQuery  = "costs.provider = 'aws'"
	costAlertAWSStored = `[{"field":"Provider","operator":"In","values":["aws"]}]`
)

// costAlertDocuments is how the API stores an alert filter sent as CQL: as its JSON document.
var costAlertDocuments = map[string]string{costAlertQuery: costAlertStored, costAlertAWSQuery: costAlertAWSStored}

// fakeCostAlerts serves /v1/cost-alerts with the CostAlertCreatedResponse and CostAlertResponse
// shapes: an update answers the alert as stored, the filter is stored as its JSON document, and
// pause and resume are actions. It also serves the translate operation.
func fakeCostAlerts(api *fakeapi.Server) {
	const path = "/v1/cost-alerts"
	api.Collection(path, fakeapi.Collection{
		IDPrefix:  "cal_",
		Versioned: true,
		Scope:     fakeapi.WorkspaceScoped,
		Create: func(body map[string]any) map[string]any {
			obj := map[string]any{
				"name":                       body["name"],
				"thresholdType":              body["thresholdType"],
				"thresholdValue":             eightDecimals(body["thresholdValue"]),
				"comparisonPeriod":           body["comparisonPeriod"],
				"minimumAmount":              storedFloor(body["minimumAmount"]),
				"providerIds":                body["providerIds"],
				"filter":                     storedFilter(costAlertDocuments, body["filter"]),
				"appIds":                     body["appIds"],
				"condition":                  storedCondition(body["condition"]),
				"groupBy":                    body["groupBy"],
				"severity":                   body["severity"],
				"evaluationFrequencyMinutes": 60,
				"lastEvaluatedAt":            "2026-10-01T10:00:00Z",
				"status":                     "active",
				"createdAt":                  "2026-10-01T09:00:00Z",
			}
			if m, ok := body["evaluationFrequencyMinutes"]; ok {
				obj["evaluationFrequencyMinutes"] = m
			}
			if savedFilter, ok := body["savedFilterId"]; ok && savedFilter != nil {
				obj["savedFilterId"] = savedFilter
			}
			storeAmount(obj, body)
			if blocks, ok := body["blocks"]; ok && blocks != nil {
				obj["blocks"] = storedBlocks(blocks)
			}
			if obj["appIds"] == nil {
				obj["appIds"] = []any{}
			}
			storeUnitCost(obj, body)
			return obj
		},
		Created: func(obj map[string]any) fakeapi.Response {
			return fakeapi.JSON(map[string]any{"id": obj["id"], "name": obj["name"]})
		},
		Apply: func(obj, body map[string]any) {
			clears := map[string]string{
				"clearComparisonPeriod": "comparisonPeriod", "clearMinimumAmount": "minimumAmount", "clearFilter": "filter",
				"clearGroupBy": "groupBy", "clearSavedFilter": "savedFilterId",
			}
			for k, v := range body {
				if field, isClear := clears[k]; isClear {
					if v == true {
						delete(obj, field)
					}
					continue
				}
				obj[k] = v
			}
			if floor, sent := body["minimumAmount"]; sent {
				obj["minimumAmount"] = storedFloor(floor)
			}
			if filter, sent := body["filter"]; sent && filter != nil {
				obj["filter"] = storedFilter(costAlertDocuments, filter)
			}
			if condition, sent := body["condition"]; sent {
				obj["condition"] = storedCondition(condition)
			}
			storeAmount(obj, body)
			if blocks, sent := body["blocks"]; sent {
				obj["blocks"] = storedBlocks(blocks)
				if list, _ := blocks.([]any); len(list) == 0 {
					delete(obj, "blocks")
				}
			}
			storeUnitCost(obj, obj)
			obj["updatedAt"] = "2026-10-05T11:00:00Z"
		},
	})
	translatedFilters(api, costAlertDocuments)
	for action, status := range map[string]string{"pause": "paused", "resume": "active"} {
		api.Handle("POST "+path+"/{id}/"+action, func(r fakeapi.Request) fakeapi.Response {
			if _, ok := api.Get(path, r.PathValue("id")); !ok {
				return fakeapi.NotFound()
			}
			if match := r.Header.Get("If-Match"); match != "" && match != api.ETag(path, r.PathValue("id")) {
				return fakeapi.Problem(http.StatusPreconditionFailed, "precondition_failed", "The resource changed since it was read")
			}
			api.Update(path, r.PathValue("id"), func(obj map[string]any) { obj["status"] = status })
			return fakeapi.NoContent()
		})
	}
}

// storedCondition is a condition as the API answers it: weekdays always listed, empty for every day,
// and a second filter sent as CQL stored as its JSON document.
func storedCondition(sent any) any {
	condition, ok := sent.(map[string]any)
	if !ok {
		return nil
	}
	stored := map[string]any{}
	for k, v := range condition {
		stored[k] = v
	}
	if stored["weekdays"] == nil {
		stored["weekdays"] = []any{}
	}
	if filter, set := stored["compareFilter"]; set && filter != nil {
		stored["compareFilter"] = storedFilter(costAlertDocuments, filter)
	}
	return stored
}

// storedFloor is the minimum amount as the API keeps it: at eight decimals, and a zero as none.
func storedFloor(sent any) any {
	text, _ := sent.(string)
	if text == "" || costfluent.Decimal(text).Equal("0") {
		return nil
	}
	return eightDecimals(text)
}

// storeAmount keeps a sent amount as the API does: effective is the default, stored as none.
func storeAmount(obj, body map[string]any) {
	amount, sent := body["amount"]
	if !sent {
		return
	}
	if amount == costfluent.AmountEffective || amount == nil {
		delete(obj, "amount")
		return
	}
	obj["amount"] = amount
}

func costAlertOnlyID(t *testing.T, api *fakeapi.Server) string {
	t.Helper()
	ids := api.IDs("/v1/cost-alerts")
	if len(ids) != 1 {
		t.Fatalf("cost alerts = %v, want one", ids)
	}
	return ids[0]
}

// costAlertStoredAs checks the API holds the alert's filter as want.
func costAlertStoredAs(t *testing.T, api *fakeapi.Server, want string) resource.TestCheckFunc {
	return func(*terraform.State) error {
		stored, _ := api.Get("/v1/cost-alerts", costAlertOnlyID(t, api))
		if stored["filter"] != want {
			return fmt.Errorf("stored filter = %v, want %s", stored["filter"], want)
		}
		return nil
	}
}

func costAlertConfig(api *fakeapi.Server, name string, value float64, attrs string) string {
	return api.ProviderBlock() + fmt.Sprintf(`
resource "costfluent_cost_alert" "a" {
  workspace_id    = %q
  name            = %q
  threshold_type  = "percentageIncrease"
  threshold_value = %v
%s}
`, testWorkspace, name, value, attrs)
}

func TestCostAlertLifecycleSendsTheContractShape(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	fakeCostAlerts(api)
	scope := fmt.Sprintf(`  comparison_period = "previousWeek"
  provider_ids      = [%q]
  app_ids           = [%q]
  filter            = %q
`, costAlertProvider, costAlertApp, costAlertQuery)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{
				Config: costAlertConfig(api, "EC2 spike", 20, scope+"  is_paused = true\n"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestMatchResourceAttr("costfluent_cost_alert.a", "id", regexp.MustCompile(`^cal_.{22}$`)),
					resource.TestCheckResourceAttr("costfluent_cost_alert.a", "threshold_value", "20"),
					resource.TestCheckResourceAttr("costfluent_cost_alert.a", "comparison_period", "previousWeek"),
					resource.TestCheckResourceAttr("costfluent_cost_alert.a", "provider_ids.0", costAlertProvider),
					resource.TestCheckResourceAttr("costfluent_cost_alert.a", "app_ids.0", costAlertApp),
					// The API answers with the filter's JSON document; the configured CQL means the same.
					resource.TestCheckResourceAttr("costfluent_cost_alert.a", "filter", costAlertQuery),
					costAlertStoredAs(t, api, costAlertStored),
					resource.TestCheckResourceAttr("costfluent_cost_alert.a", "evaluation_frequency_minutes", "60"),
					resource.TestCheckResourceAttr("costfluent_cost_alert.a", "status", "paused"),
					resource.TestCheckResourceAttr("costfluent_cost_alert.a", "is_paused", "true"),
					resource.TestCheckResourceAttr("costfluent_cost_alert.a", "last_evaluated_at", "2026-10-01T10:00:00Z"),
					resource.TestCheckResourceAttr("costfluent_cost_alert.a", "created_at", "2026-10-01T09:00:00Z"),
					func(*terraform.State) error {
						create := api.LastRequest(http.MethodPost, "/v1/cost-alerts")
						switch {
						case create.Body["workspaceId"] != testWorkspace, create.Body["name"] != "EC2 spike",
							create.Body["thresholdType"] != "percentageIncrease", create.Body["thresholdValue"] != "20",
							create.Body["comparisonPeriod"] != "previousWeek", create.Body["filter"] != costAlertQuery,
							fmt.Sprint(create.Body["providerIds"]) != "["+costAlertProvider+"]",
							fmt.Sprint(create.Body["appIds"]) != "["+costAlertApp+"]":
							return fmt.Errorf("create body = %s", create.Raw)
						}
						if _, sent := create.Body["evaluationFrequencyMinutes"]; sent {
							return fmt.Errorf("create sent an unset evaluationFrequencyMinutes: %s", create.Raw)
						}
						pause := api.LastRequest(http.MethodPost, "/v1/cost-alerts/"+costAlertOnlyID(t, api)+"/pause")
						if pause.Query.Get("workspaceId") != testWorkspace {
							return fmt.Errorf("pause query = %v", pause.Query)
						}
						return nil
					},
				),
			},
			{
				Config: costAlertConfig(api, "EC2 surge", 35, scope+"  evaluation_frequency_minutes = 30\n"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("costfluent_cost_alert.a", "name", "EC2 surge"),
					resource.TestCheckResourceAttr("costfluent_cost_alert.a", "evaluation_frequency_minutes", "30"),
					resource.TestCheckResourceAttr("costfluent_cost_alert.a", "status", "active"),
					resource.TestCheckResourceAttr("costfluent_cost_alert.a", "is_paused", "false"),
					resource.TestCheckResourceAttr("costfluent_cost_alert.a", "updated_at", "2026-10-05T11:00:00Z"),
					func(*terraform.State) error {
						id := costAlertOnlyID(t, api)
						update := api.LastRequest(http.MethodPut, "/v1/cost-alerts/"+id)
						want := map[string]any{"name": "EC2 surge", "thresholdValue": "35", "evaluationFrequencyMinutes": float64(30)}
						if len(update.Body) != len(want) {
							return fmt.Errorf("update body = %s, want only %v", update.Raw, want)
						}
						for k, v := range want {
							if update.Body[k] != v {
								return fmt.Errorf("update %s = %v, want %v", k, update.Body[k], v)
							}
						}
						if update.Query.Get("workspaceId") != testWorkspace {
							return fmt.Errorf("update query = %v", update.Query)
						}
						if n := len(api.Requests(http.MethodPost, "/v1/cost-alerts/"+id+"/resume")); n != 1 {
							return fmt.Errorf("resume sent %d times, want once", n)
						}
						return nil
					},
				),
			},
			{
				ResourceName:      "costfluent_cost_alert.a",
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: func(*terraform.State) (string, error) {
					return testWorkspace + ":" + costAlertOnlyID(t, api), nil
				},
				// An import has no configured CQL to keep, so it reads the filter as the stored JSON.
				ImportStateVerifyIgnore: []string{"filter"},
				ImportStateCheck: func(states []*terraform.InstanceState) error {
					if got := states[0].Attributes["filter"]; got != costAlertStored {
						return fmt.Errorf("imported filter = %q, want the stored JSON", got)
					}
					return nil
				},
			},
		},
		CheckDestroy: func(*terraform.State) error {
			if ids := api.IDs("/v1/cost-alerts"); len(ids) != 0 {
				return fmt.Errorf("cost alerts left after destroy: %v", ids)
			}
			return nil
		},
	})
}

// The floor is sent on create, changed in place, and removed with clearMinimumAmount; a configured
// zero is no floor and no drift.
func TestCostAlertMinimumAmountIsSetChangedAndRemovedInPlace(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	fakeCostAlerts(api)
	period := "  comparison_period = \"previousWeek\"\n"
	var id string

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{
				Config: costAlertConfig(api, "Spike", 20, period+"  minimum_amount = \"50\"\n"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("costfluent_cost_alert.a", "minimum_amount", "50"),
					func(*terraform.State) error {
						id = costAlertOnlyID(t, api)
						if got := api.LastRequest(http.MethodPost, "/v1/cost-alerts").Body["minimumAmount"]; got != "50" {
							return fmt.Errorf("create minimumAmount = %v, want 50", got)
						}
						return nil
					},
				),
			},
			{
				Config: costAlertConfig(api, "Spike", 20, period+"  minimum_amount = \"75.5\"\n"),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction("costfluent_cost_alert.a", plancheck.ResourceActionUpdate),
				}},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("costfluent_cost_alert.a", "minimum_amount", "75.5"),
					func(*terraform.State) error {
						update := api.LastRequest(http.MethodPut, "/v1/cost-alerts/"+id)
						if len(update.Body) != 1 || update.Body["minimumAmount"] != "75.5" {
							return fmt.Errorf("update body = %s, want only minimumAmount 75.5", update.Raw)
						}
						return nil
					},
				),
			},
			{
				Config: costAlertConfig(api, "Spike", 20, period),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction("costfluent_cost_alert.a", plancheck.ResourceActionUpdate),
				}},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr("costfluent_cost_alert.a", "minimum_amount"),
					func(*terraform.State) error {
						update := api.LastRequest(http.MethodPut, "/v1/cost-alerts/"+id)
						if len(update.Body) != 1 || update.Body["clearMinimumAmount"] != true {
							return fmt.Errorf("removal body = %s, want only clearMinimumAmount", update.Raw)
						}
						if obj, _ := api.Get("/v1/cost-alerts", id); obj["minimumAmount"] != nil {
							return fmt.Errorf("stored floor = %v after removal", obj["minimumAmount"])
						}
						return nil
					},
				),
			},
			{
				Config: costAlertConfig(api, "Spike", 20, period+"  minimum_amount = \"0\"\n"),
				Check:  resource.TestCheckResourceAttr("costfluent_cost_alert.a", "minimum_amount", "0"),
			},
			{
				Config:   costAlertConfig(api, "Spike", 20, period+"  minimum_amount = \"0\"\n"),
				PlanOnly: true,
			},
		},
	})
}

// Removing the comparison period or the filter clears it on the same alert, with its clear flag.
func TestCostAlertRemovingTheComparisonPeriodAndFilterClearsThemInPlace(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	fakeCostAlerts(api)
	var id string

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{
				Config: costAlertConfig(api, "EC2 spike", 20, fmt.Sprintf("  comparison_period = \"previousDay\"\n  filter = %q\n", costAlertAWSQuery)),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("costfluent_cost_alert.a", "filter", costAlertAWSQuery),
					func(*terraform.State) error { id = costAlertOnlyID(t, api); return nil },
				),
			},
			{
				Config: costAlertConfig(api, "EC2 spike", 20, ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction("costfluent_cost_alert.a", plancheck.ResourceActionUpdate),
				}},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr("costfluent_cost_alert.a", "comparison_period"),
					resource.TestCheckNoResourceAttr("costfluent_cost_alert.a", "filter"),
					func(*terraform.State) error {
						if got := costAlertOnlyID(t, api); got != id {
							return fmt.Errorf("alert id = %s, want the same %s", got, id)
						}
						update := api.LastRequest(http.MethodPut, "/v1/cost-alerts/"+id)
						if update.Body["clearComparisonPeriod"] != true || update.Body["clearFilter"] != true {
							return fmt.Errorf("update body = %s, want both clear flags", update.Raw)
						}
						for _, absent := range []string{"comparisonPeriod", "filter"} {
							if _, sent := update.Body[absent]; sent {
								return fmt.Errorf("update sent %s beside its clear flag: %s", absent, update.Raw)
							}
						}
						return nil
					},
				),
			},
			{Config: costAlertConfig(api, "EC2 spike", 20, ""), PlanOnly: true},
		},
	})
}

// Changing, emptying or removing provider_ids or app_ids updates the same alert: an empty or
// removed list is sent as [], a list left as it was is not sent at all.
func TestCostAlertListsAreChangedEmptiedAndRemovedInPlace(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	fakeCostAlerts(api)
	const otherProvider, otherApp = "prv_0000000000000000000043", "app_0000000000000000000008"
	lists := func(attrs string) string { return costAlertConfig(api, "Spike", 20, attrs) }
	var id string
	inPlace := resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
		plancheck.ExpectResourceAction("costfluent_cost_alert.a", plancheck.ResourceActionUpdate),
	}}
	sent := func(want string) resource.TestCheckFunc {
		return func(*terraform.State) error {
			if got := costAlertOnlyID(t, api); got != id {
				return fmt.Errorf("alert id = %s, want the same %s", got, id)
			}
			if n := len(api.Requests(http.MethodDelete, "/v1/cost-alerts/"+id)); n != 0 {
				return fmt.Errorf("alert deleted %d times, want an update in place", n)
			}
			if update := api.LastRequest(http.MethodPut, "/v1/cost-alerts/"+id); string(update.Raw) != want {
				return fmt.Errorf("update body = %s, want %s", update.Raw, want)
			}
			return nil
		}
	}

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{
				Config: lists(fmt.Sprintf("  provider_ids = [%q]\n  app_ids = [%q]\n", costAlertProvider, costAlertApp)),
				Check:  func(*terraform.State) error { id = costAlertOnlyID(t, api); return nil },
			},
			{
				Config:           lists(fmt.Sprintf("  provider_ids = [%q]\n  app_ids = [%q]\n", otherProvider, costAlertApp)),
				ConfigPlanChecks: inPlace,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("costfluent_cost_alert.a", "provider_ids.0", otherProvider),
					sent(`{"providerIds":["`+otherProvider+`"]}`),
				),
			},
			{
				Config:           lists(fmt.Sprintf("  provider_ids = [%q]\n  app_ids = []\n", otherProvider)),
				ConfigPlanChecks: inPlace,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("costfluent_cost_alert.a", "app_ids.#", "0"),
					sent(`{"appIds":[]}`),
				),
			},
			{
				Config:           lists(fmt.Sprintf("  app_ids = [%q]\n", otherApp)),
				ConfigPlanChecks: inPlace,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr("costfluent_cost_alert.a", "provider_ids.#"),
					resource.TestCheckResourceAttr("costfluent_cost_alert.a", "app_ids.0", otherApp),
					sent(`{"providerIds":[],"appIds":["`+otherApp+`"]}`),
				),
			},
			{
				Config:           lists(""),
				ConfigPlanChecks: inPlace,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr("costfluent_cost_alert.a", "app_ids.#"),
					sent(`{"appIds":[]}`),
				),
			},
			{Config: lists(""), PlanOnly: true},
		},
	})
}

func TestCostAlertDeletedOutsideTerraformIsRecreated(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	fakeCostAlerts(api)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{Config: costAlertConfig(api, "EC2 spike", 20, "")},
			{
				PreConfig:          func() { api.Remove("/v1/cost-alerts", costAlertOnlyID(t, api)) },
				Config:             costAlertConfig(api, "EC2 spike", 20, ""),
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
		},
	})
}

func TestCostAlertRejectsInvalidConfigurationAtPlan(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)

	for name, tc := range map[string]struct {
		attrs string
		want  string
	}{
		"threshold type outside the enum": {`threshold_type = "relative"`, `value must be one of`},
		"comparison period outside the enum": {`threshold_type = "absolute"
  comparison_period = "lastYear"`, `value must be one of`},
		"evaluation more often than every 15 minutes": {`threshold_type = "absolute"
  evaluation_frequency_minutes = 5`, `must be between 15 and 1440`},
		// An empty filter is no filter to the API, which would answer none and fail the apply as an
		// inconsistent result; leaving filter out is how an alert has none.
		"empty filter": {`threshold_type = "absolute"
  filter = ""`, `string length must be at least 1`},
		"condition alert without a condition": {`threshold_type = "condition"`, `needs a condition`},
		"condition on a spend alert": {`threshold_type = "absolute"
  condition = { rolling_days = 7, compare = "none", direction = "rise", by = "amount", measure = "cost" }`, `Only a cost alert with threshold_type condition takes`},
		"grouping on a spend alert": {`threshold_type = "absolute"
  group_by = { dimension = "ServiceName" }`, `evaluated per\s+group`},
		"an anomaly alert without its grouping": {`threshold_type = "anomaly"`, `needs group_by`},
		"a condition on an anomaly alert": {`threshold_type = "anomaly"
  group_by = { dimension = "ServiceName" }
  condition = { rolling_days = 7, compare = "none", direction = "rise", by = "amount", measure = "cost" }`, `Only a cost alert with threshold_type condition takes`},
		"a unit cost measure before its metric attributes": {`threshold_type = "condition"
  condition = { rolling_days = 7, compare = "shiftDays", shift_days = 7, direction = "rise", by = "percent", measure = "unitCost" }`, `value must be one of`},
		"an unknown weekday": {`threshold_type = "condition"
  condition = { rolling_days = 7, weekdays = ["funday"], compare = "none", direction = "rise", by = "amount", measure = "cost" }`, `value must be one of`},
		"91 rolling days": {`threshold_type = "condition"
  condition = { rolling_days = 91, compare = "none", direction = "rise", by = "amount", measure = "cost" }`, `must be between 1 and 90`},
		"an unknown severity": {`threshold_type = "absolute"
  severity = "urgent"`, `value must be one of`},
		"an unknown amount": {`threshold_type = "absolute"
  amount = "amortized"`, `value must be one of`},
		"a unit cost alert without its metric": {`threshold_type = "unitCostAbove"`, `needs unit_cost_metric_id`},
		"a metric on a spend alert": {`threshold_type = "absolute"
  unit_cost_metric_id = "bmt_requests"`, `Only a cost alert with threshold_type unitCostAbove takes`},
		"a label filter on a spend alert": {`threshold_type = "absolute"
  unit_cost_label_filter = [{ key = "region", values = ["eu"] }]`, `Only a cost alert with threshold_type unitCostAbove takes`},
		"a scale of 7": {`threshold_type = "unitCostAbove"
  unit_cost_metric_id = "bmt_requests"
  unit_cost_scale = 7`, `value must be one of`},
		"a label column twice": {`threshold_type = "unitCostAbove"
  unit_cost_metric_id = "bmt_requests"
  unit_cost_label_filter = [{ key = "region", values = ["eu"] }, { key = "Region", values = ["us"] }]`, `repeats the label column`},
		"a metric that is no metric id": {`threshold_type = "unitCostAbove"
  unit_cost_metric_id = "rpt_1"`, `bmt_`},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: factories,
				Steps: []resource.TestStep{
					{
						Config: api.ProviderBlock() + fmt.Sprintf(`
resource "costfluent_cost_alert" "a" {
  name            = "a"
  threshold_value = 1
  %s
}
`, tc.attrs),
						PlanOnly:    true,
						ExpectError: regexp.MustCompile(tc.want),
					},
				},
			})
		})
	}
}

func TestCostAlertAPIErrorsBecomeDiagnostics(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	fakeCostAlerts(api)
	// As the API's command validator answers: a detail that names nothing, beside the field it refused.
	refused := fakeapi.Problem(http.StatusBadRequest, "validation_failed", "One or more validation errors occurred")
	refused.Body.(map[string]any)["errors"] = []any{map[string]any{
		"name": "comparisonPeriod", "reason": "'comparison Period' must not be empty.",
	}}
	api.FailNext(http.MethodPost, "/v1/cost-alerts", refused)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{
				Config:      costAlertConfig(api, "EC2 spike", 20, ""),
				ExpectError: regexp.MustCompile(`Failed to create cost alert(.|\n)*comparisonPeriod:\s+'comparison\s+Period'\s+must\s+not\s+be\s+empty`),
			},
			{Config: costAlertConfig(api, "EC2 spike", 20, "")},
			{
				PreConfig: func() {
					api.FailNext(http.MethodPut, "/v1/cost-alerts/"+costAlertOnlyID(t, api),
						fakeapi.Problem(http.StatusBadRequest, "Validation", "Unknown app"))
				},
				Config:      costAlertConfig(api, "EC2 surge", 20, ""),
				ExpectError: regexp.MustCompile(`Failed to update cost alert(.|\n)*Unknown app`),
			},
			{
				PreConfig: func() {
					api.FailNext(http.MethodPost, "/v1/cost-alerts/"+costAlertOnlyID(t, api)+"/pause",
						fakeapi.Problem(http.StatusConflict, "Conflict", "Alert is already paused"))
				},
				Config:      costAlertConfig(api, "EC2 spike", 20, "  is_paused = true\n"),
				ExpectError: regexp.MustCompile(`Failed to change cost alert pause state(.|\n)*Alert is already paused`),
			},
			{
				PreConfig: func() {
					api.FailNext(http.MethodGet, "/v1/cost-alerts/"+costAlertOnlyID(t, api),
						fakeapi.Problem(http.StatusForbidden, "Forbidden", "Alerts are not in this plan"))
				},
				Config:      costAlertConfig(api, "EC2 spike", 20, ""),
				ExpectError: regexp.MustCompile(`Failed to read cost alert(.|\n)*Alerts are not in this plan`),
			},
			{
				PreConfig: func() {
					api.FailNext(http.MethodDelete, "/v1/cost-alerts/"+costAlertOnlyID(t, api),
						fakeapi.Problem(http.StatusConflict, "Conflict", "Alert is evaluating"))
				},
				Config:      api.ProviderBlock(),
				ExpectError: regexp.MustCompile(`Failed to delete cost alert(.|\n)*Alert is evaluating`),
			},
		},
	})
}

// The alert exists once the create returns, so a failed pause leaves it in state, tainted: the next
// apply replaces it rather than creating a second alert beside one no configuration manages.
func TestCostAlertPauseFailureAfterCreateIsTainted(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	fakeCostAlerts(api)
	// The fake numbers IDs from 1, so the alert this test creates is the first.
	first := "cal_" + fmt.Sprintf("%022d", 1)
	api.FailNext(http.MethodPost, "/v1/cost-alerts/"+first+"/pause",
		fakeapi.Problem(http.StatusForbidden, "Forbidden", "Pausing needs the editor role"))
	config := costAlertConfig(api, "EC2 spike", 20, "  is_paused = true\n")

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		CheckDestroy: func(*terraform.State) error {
			if ids := api.IDs("/v1/cost-alerts"); len(ids) != 0 {
				return fmt.Errorf("cost alerts left after destroy: %v", ids)
			}
			return nil
		},
		Steps: []resource.TestStep{
			{
				Config:      config,
				ExpectError: regexp.MustCompile(`Failed to pause cost alert(.|\n)*Pausing needs the editor role`),
			},
			{
				Config: config,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("costfluent_cost_alert.a", plancheck.ResourceActionDestroyBeforeCreate),
					},
				},
				Check: func(*terraform.State) error {
					if ids := api.IDs("/v1/cost-alerts"); len(ids) != 1 || ids[0] == first {
						return fmt.Errorf("cost alerts = %v, want only the replacement of %s", ids, first)
					}
					return nil
				},
			},
		},
	})
}

func TestCostAlertCreateWhoseReadFailsIsTainted(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	fakeCostAlerts(api)
	createWhoseReadFailsIsTainted(t, api, "/v1/cost-alerts", "cal_", "costfluent_cost_alert.a",
		costAlertConfig(api, "EC2 spike", 20, ""), "Failed to create cost alert")
}

// An update changing only the scale of the threshold has nothing to send, so the alert is read
// back rather than sent an empty PUT; a pause alone is sent as the pause, carrying the ETag of the
// last read, with no PUT before it.
func TestCostAlertUpdateWithNothingToSendReadsBackAndAPauseCarriesTheVersion(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	fakeCostAlerts(api)
	config := func(threshold, attrs string) string {
		return api.ProviderBlock() + fmt.Sprintf(`
resource "costfluent_cost_alert" "a" {
  workspace_id    = %q
  name            = "Spend"
  threshold_type  = "percentageIncrease"
  threshold_value = %q
%s}
`, testWorkspace, threshold, attrs)
	}
	noPut := func(*terraform.State) error {
		if puts := api.Requests(http.MethodPut, "/v1/cost-alerts/"+costAlertOnlyID(t, api)); len(puts) != 0 {
			return fmt.Errorf("sent %d updates, want none", len(puts))
		}
		return nil
	}
	var readTag string

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{Config: config("10", "")},
			{
				Config: config("10.00", ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction("costfluent_cost_alert.a", plancheck.ResourceActionUpdate)},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					noPut,
					resource.TestCheckResourceAttr("costfluent_cost_alert.a", "threshold_value", "10.00"),
				),
			},
			{
				PreConfig: func() { readTag = api.ETag("/v1/cost-alerts", costAlertOnlyID(t, api)) },
				Config:    config("10.00", "  is_paused = true\n"),
				Check: resource.ComposeAggregateTestCheckFunc(
					noPut,
					resource.TestCheckResourceAttr("costfluent_cost_alert.a", "status", "paused"),
					func(*terraform.State) error {
						pause := api.LastRequest(http.MethodPost, "/v1/cost-alerts/"+costAlertOnlyID(t, api)+"/pause")
						if got := pause.Header.Get("If-Match"); got == "" || got != readTag {
							return fmt.Errorf("pause sent If-Match %q, want the ETag of the last read %q", got, readTag)
						}
						return nil
					},
				),
			},
		},
	})
}

// A filter edited outside Terraform no longer means the configured CQL, so a refresh takes the
// API's document into state and the plan shows an update, which writes the configuration back.
func TestCostAlertFilterChangedOutsideTerraformShowsInStateAndPlansAnUpdate(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	fakeCostAlerts(api)
	config := costAlertConfig(api, "EC2 spike", 20, fmt.Sprintf("  filter = %q\n", costAlertQuery))

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{Config: config},
			{
				PreConfig: func() {
					api.Update("/v1/cost-alerts", costAlertOnlyID(t, api), func(obj map[string]any) {
						obj["filter"] = costAlertAWSStored
					})
				},
				RefreshState:       true,
				Check:              resource.TestCheckResourceAttr("costfluent_cost_alert.a", "filter", costAlertAWSStored),
				ExpectNonEmptyPlan: true,
				RefreshPlanChecks: resource.RefreshPlanChecks{PostRefresh: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction("costfluent_cost_alert.a", plancheck.ResourceActionUpdate),
				}},
			},
			{
				Config: config,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("costfluent_cost_alert.a", "filter", costAlertQuery),
					costAlertStoredAs(t, api, costAlertStored),
					func(*terraform.State) error {
						update := api.LastRequest(http.MethodPut, "/v1/cost-alerts/"+costAlertOnlyID(t, api))
						if string(update.Raw) != `{"filter":"`+costAlertQuery+`"}` {
							return fmt.Errorf("update body = %s, want only the configured filter", update.Raw)
						}
						return nil
					},
				),
			},
		},
	})
}

// A filter written as the JSON document is kept as written while it means the stored one.
func TestCostAlertJSONFilterInAnotherKeyOrderPlansNoChange(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	fakeCostAlerts(api)
	reordered := `[{"values":["Amazon EC2"],"operator":"In","field":"ServiceName"}]`

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{
				Config: costAlertConfig(api, "EC2 spike", 20, fmt.Sprintf("  filter = %q\n", reordered)),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("costfluent_cost_alert.a", "filter", reordered),
					costAlertStoredAs(t, api, costAlertStored),
				),
			},
		},
	})
}

func TestCostAlertCreateWhoseFilterTranslationFailsIsTainted(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	fakeCostAlerts(api)
	createWhoseFilterTranslationFailsIsTainted(t, api, "/v1/cost-alerts", "cal_", "costfluent_cost_alert.a",
		costAlertConfig(api, "EC2 spike", 20, fmt.Sprintf("  filter = %q\n", costAlertQuery)),
		"Failed to compare the cost alert filter")
}

// storeUnitCost answers the unit cost fields as the API does: a unitCostAbove alert's metric, label
// filter and scale, and on any other type no metric, no labels and a scale of one.
func storeUnitCost(obj, from map[string]any) {
	if obj["thresholdType"] != "unitCostAbove" {
		delete(obj, "unitCostMetricId")
		obj["unitCostLabelFilter"] = []any{}
		obj["unitCostScale"] = 1
		return
	}
	obj["unitCostMetricId"] = from["unitCostMetricId"]
	if labels, ok := from["unitCostLabelFilter"]; ok && labels != nil {
		obj["unitCostLabelFilter"] = labels
	} else if _, kept := obj["unitCostLabelFilter"]; !kept {
		obj["unitCostLabelFilter"] = []any{}
	}
	if scale, ok := from["unitCostScale"]; ok && scale != nil {
		obj["unitCostScale"] = scale
	} else if _, kept := obj["unitCostScale"]; !kept {
		obj["unitCostScale"] = 1
	}
}

func costAlertUnitCostConfig(api *fakeapi.Server, threshold, attrs string) string {
	return api.ProviderBlock() + fmt.Sprintf(`
resource "costfluent_cost_alert" "a" {
  workspace_id    = %q
  name            = "Cost per request"
  threshold_type  = %q
  threshold_value = "0.002"
%s}
`, testWorkspace, threshold, attrs)
}

// A unit cost alert sends its metric, label filter and scale as the contract spells them, changes
// one alone in place, and a switch to another type clears them; taking the label filter away from a
// unit cost alert replaces it, since an update cannot send an empty one.
func TestCostAlertUnitCostIsSentChangedAndClearedBySwitchingType(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	fakeCostAlerts(api)
	labelled := `  unit_cost_metric_id    = "bmt_requests"
  unit_cost_label_filter = [{ key = "region", values = ["eu"] }]
  unit_cost_scale        = %d
`

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{
				Config: costAlertUnitCostConfig(api, "unitCostAbove", fmt.Sprintf(labelled, 1000)),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("costfluent_cost_alert.a", "threshold_type", "unitCostAbove"),
					resource.TestCheckResourceAttr("costfluent_cost_alert.a", "unit_cost_metric_id", "bmt_requests"),
					resource.TestCheckResourceAttr("costfluent_cost_alert.a", "unit_cost_label_filter.0.key", "region"),
					resource.TestCheckResourceAttr("costfluent_cost_alert.a", "unit_cost_scale", "1000"),
					func(*terraform.State) error {
						create := api.LastRequest(http.MethodPost, "/v1/cost-alerts")
						labels, _ := create.Body["unitCostLabelFilter"].([]any)
						if create.Body["thresholdType"] != "unitCostAbove" || create.Body["unitCostMetricId"] != "bmt_requests" ||
							create.Body["unitCostScale"] != float64(1000) || len(labels) != 1 {
							return fmt.Errorf("create body = %s", create.Raw)
						}
						return nil
					},
				),
			},
			{
				ResourceName:      "costfluent_cost_alert.a",
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: func(*terraform.State) (string, error) {
					return testWorkspace + ":" + costAlertOnlyID(t, api), nil
				},
			},
			{
				Config: costAlertUnitCostConfig(api, "unitCostAbove", fmt.Sprintf(labelled, 1_000_000)),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction("costfluent_cost_alert.a", plancheck.ResourceActionUpdate)},
				},
				Check: func(*terraform.State) error {
					update := api.LastRequest(http.MethodPut, "/v1/cost-alerts/"+costAlertOnlyID(t, api))
					if update.Body["unitCostScale"] != float64(1_000_000) || len(update.Body) != 1 {
						return fmt.Errorf("update body = %s, want the scale alone", update.Raw)
					}
					return nil
				},
			},
			{
				Config: costAlertUnitCostConfig(api, "unitCostAbove", "  unit_cost_metric_id = \"bmt_requests\"\n  unit_cost_scale = 1000000\n"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction("costfluent_cost_alert.a", plancheck.ResourceActionReplace)},
				},
				Check: resource.TestCheckNoResourceAttr("costfluent_cost_alert.a", "unit_cost_label_filter.#"),
			},
			{
				Config: costAlertUnitCostConfig(api, "absolute", ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction("costfluent_cost_alert.a", plancheck.ResourceActionUpdate)},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("costfluent_cost_alert.a", "threshold_type", "absolute"),
					resource.TestCheckNoResourceAttr("costfluent_cost_alert.a", "unit_cost_metric_id"),
					resource.TestCheckNoResourceAttr("costfluent_cost_alert.a", "unit_cost_scale"),
					func(*terraform.State) error {
						update := api.LastRequest(http.MethodPut, "/v1/cost-alerts/"+costAlertOnlyID(t, api))
						for _, key := range []string{"unitCostMetricId", "unitCostLabelFilter", "unitCostScale"} {
							if _, sent := update.Body[key]; sent {
								return fmt.Errorf("a switch to absolute sent %s: %s", key, update.Raw)
							}
						}
						if update.Body["thresholdType"] != "absolute" {
							return fmt.Errorf("update body = %s, want the new type", update.Raw)
						}
						return nil
					},
				),
			},
		},
	})
}

func costAlertConditionConfig(api *fakeapi.Server, attrs string) string {
	return api.ProviderBlock() + fmt.Sprintf(`
resource "costfluent_cost_alert" "a" {
  workspace_id    = %q
  name            = "Any service up"
  threshold_type  = "condition"
  threshold_value = 20
%s}
`, testWorkspace, attrs)
}

// A condition, its grouping and a severity are sent as the contract spells them, kept in the
// configured spelling, changed in place, and the grouping removed with clearGroupBy.
func TestCostAlertConditionGroupingAndSeverityAreSentAndChangedInPlace(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	fakeCostAlerts(api)
	weekly := `  condition = {
    rolling_days = 7
    compare      = "shiftDays"
    shift_days   = %d
    direction    = "rise"
    by           = "percent"
    measure      = "cost"
  }
`

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{
				Config: costAlertConditionConfig(api, fmt.Sprintf(weekly, 7)+"  group_by = { dimension = \"serviceName\" }\n  severity = \"critical\"\n"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("costfluent_cost_alert.a", "condition.shift_days", "7"),
					resource.TestCheckNoResourceAttr("costfluent_cost_alert.a", "condition.weekdays"),
					resource.TestCheckResourceAttr("costfluent_cost_alert.a", "group_by.dimension", "serviceName"),
					resource.TestCheckResourceAttr("costfluent_cost_alert.a", "severity", "critical"),
					resource.TestCheckNoResourceAttr("costfluent_cost_alert.a", "archived_at"),
					func(*terraform.State) error {
						create := api.LastRequest(http.MethodPost, "/v1/cost-alerts")
						condition, _ := create.Body["condition"].(map[string]any)
						groupBy, _ := create.Body["groupBy"].(map[string]any)
						switch {
						case create.Body["thresholdType"] != "condition", create.Body["severity"] != "critical",
							condition["rollingDays"] != float64(7), condition["compare"] != "shiftDays",
							condition["shiftDays"] != float64(7), condition["by"] != "percent", condition["measure"] != "cost",
							groupBy["dimension"] != "serviceName":
							return fmt.Errorf("create body = %s", create.Raw)
						}
						if _, sent := condition["weekdays"]; sent {
							return fmt.Errorf("create sent unset weekdays: %s", create.Raw)
						}
						return nil
					},
				),
			},
			{
				Config: costAlertConditionConfig(api, fmt.Sprintf(weekly, 14)+"  severity = \"critical\"\n"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("costfluent_cost_alert.a", "condition.shift_days", "14"),
					resource.TestCheckNoResourceAttr("costfluent_cost_alert.a", "group_by.dimension"),
					func(*terraform.State) error {
						update := api.LastRequest(http.MethodPut, "/v1/cost-alerts/"+costAlertOnlyID(t, api))
						condition, _ := update.Body["condition"].(map[string]any)
						if update.Body["clearGroupBy"] != true || condition["shiftDays"] != float64(14) {
							return fmt.Errorf("update body = %s, want the new condition and clearGroupBy", update.Raw)
						}
						for _, key := range []string{"groupBy", "severity", "name", "thresholdValue"} {
							if _, sent := update.Body[key]; sent {
								return fmt.Errorf("update sent unchanged %s: %s", key, update.Raw)
							}
						}
						return nil
					},
				),
			},
			{
				Config: costAlertConditionConfig(api, fmt.Sprintf(weekly, 14)),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("costfluent_cost_alert.a", "severity", "warning"),
					func(*terraform.State) error {
						update := api.LastRequest(http.MethodPut, "/v1/cost-alerts/"+costAlertOnlyID(t, api))
						if update.Body["severity"] != "warning" || len(update.Body) != 1 {
							return fmt.Errorf("update body = %s, want severity back to warning alone", update.Raw)
						}
						return nil
					},
				),
			},
			{
				ResourceName:      "costfluent_cost_alert.a",
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: func(*terraform.State) (string, error) {
					return testWorkspace + ":" + costAlertOnlyID(t, api), nil
				},
				// The API lists a condition's weekdays empty, which an import cannot tell from omitted.
				ImportStateVerifyIgnore: []string{"condition.weekdays", "condition.weekdays.#"},
			},
		},
	})
}

// An anomaly alert is sent with its grouping and a minimum increase of 0, which tells every value
// that stands out, and its minimum increase and grouping change in place.
func TestCostAlertAnomalyIsSentAtZeroAndChangedInPlace(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	fakeCostAlerts(api)
	config := func(threshold string, grouping string) string {
		return api.ProviderBlock() + fmt.Sprintf(`
resource "costfluent_cost_alert" "a" {
  workspace_id    = %q
  name            = "Teams standing out"
  threshold_type  = "anomaly"
  threshold_value = %s
  group_by        = %s
}
`, testWorkspace, threshold, grouping)
	}

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{
				Config: config("0", `{ dimension = "Tag", key = "team" }`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("costfluent_cost_alert.a", "threshold_type", "anomaly"),
					resource.TestCheckResourceAttr("costfluent_cost_alert.a", "threshold_value", "0"),
					resource.TestCheckResourceAttr("costfluent_cost_alert.a", "group_by.key", "team"),
					func(*terraform.State) error {
						create := api.LastRequest(http.MethodPost, "/v1/cost-alerts")
						groupBy, _ := create.Body["groupBy"].(map[string]any)
						if create.Body["thresholdType"] != "anomaly" || create.Body["thresholdValue"] != "0" ||
							groupBy["dimension"] != "Tag" || groupBy["key"] != "team" {
							return fmt.Errorf("create body = %s", create.Raw)
						}
						if _, sent := create.Body["condition"]; sent {
							return fmt.Errorf("create sent a condition: %s", create.Raw)
						}
						return nil
					},
				),
			},
			{
				Config: config("25", `{ dimension = "SubAccount" }`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("costfluent_cost_alert.a", "threshold_value", "25"),
					resource.TestCheckResourceAttr("costfluent_cost_alert.a", "group_by.dimension", "SubAccount"),
					func(*terraform.State) error {
						update := api.LastRequest(http.MethodPut, "/v1/cost-alerts/"+costAlertOnlyID(t, api))
						groupBy, _ := update.Body["groupBy"].(map[string]any)
						if update.Body["thresholdValue"] != "25" || groupBy["dimension"] != "SubAccount" {
							return fmt.Errorf("update body = %s, want the new minimum increase and grouping", update.Raw)
						}
						return nil
					},
				),
			},
		},
	})
}

// A second filter written as CQL, which the API stores as its JSON document, and weekdays in
// another case than the API answers, plan no change once applied.
func TestCostAlertSecondFilterAndWeekdaysAsConfiguredPlanNoChange(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	fakeCostAlerts(api)
	config := costAlertConditionConfig(api, fmt.Sprintf(`  filter = %q
  condition = {
    rolling_days   = 7
    weekdays       = ["Saturday", "Sunday"]
    compare        = "filter"
    compare_filter = %q
    direction      = "rise"
    by             = "amount"
    measure        = "cost"
  }
`, costAlertAWSQuery, costAlertQuery))

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("costfluent_cost_alert.a", "condition.compare_filter", costAlertQuery),
					resource.TestCheckResourceAttr("costfluent_cost_alert.a", "condition.weekdays.0", "Saturday"),
					func(*terraform.State) error {
						stored, _ := api.Get("/v1/cost-alerts", costAlertOnlyID(t, api))
						condition, _ := stored["condition"].(map[string]any)
						if condition["compareFilter"] != costAlertStored {
							return fmt.Errorf("stored second filter = %v, want its JSON document", condition["compareFilter"])
						}
						return nil
					},
				),
			},
			{
				PreConfig: func() {
					api.Update("/v1/cost-alerts", costAlertOnlyID(t, api), func(obj map[string]any) {
						condition, _ := obj["condition"].(map[string]any)
						condition["weekdays"] = []any{"saturday", "sunday"}
					})
				},
				Config:   config,
				PlanOnly: true,
			},
			// Applied, so the destroy carries the version the change outside Terraform made.
			{Config: config},
		},
	})
}

// An alert archived in the app reads its archived_at and plans nothing, and one stored before
// severities reads warning without a change.
func TestCostAlertArchivedOutsideTerraformAndStoredWithoutSeverityPlanNoChange(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	fakeCostAlerts(api)
	config := costAlertConfig(api, "Kept", 20, "  comparison_period = \"previousWeek\"\n")

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{Config: config},
			{
				PreConfig: func() {
					api.Update("/v1/cost-alerts", costAlertOnlyID(t, api), func(obj map[string]any) {
						obj["archivedAt"] = "2026-12-01T10:00:00Z"
						delete(obj, "severity")
					})
				},
				Config:   config,
				PlanOnly: true,
			},
			{
				Config: config,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("costfluent_cost_alert.a", "archived_at", "2026-12-01T10:00:00Z"),
					resource.TestCheckResourceAttr("costfluent_cost_alert.a", "severity", "warning"),
				),
			},
		},
	})
}

// A saved filter is sent on create, left out of an edit that keeps it, and removed in place with
// clearSavedFilter.
func TestCostAlertSavedFilterIsSentKeptAndCleared(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	fakeCostAlerts(api)
	scoped := costAlertConfig(api, "Scoped", 20, "  saved_filter_id = \"flt_ec2\"\n")

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{
				Config: scoped,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("costfluent_cost_alert.a", "saved_filter_id", "flt_ec2"),
					func(*terraform.State) error {
						create := api.LastRequest(http.MethodPost, "/v1/cost-alerts")
						if create.Body["savedFilterId"] != "flt_ec2" {
							return fmt.Errorf("create body = %s", create.Raw)
						}
						return nil
					},
				),
			},
			{Config: scoped, PlanOnly: true},
			{
				Config: costAlertConfig(api, "Scoped, renamed", 20, "  saved_filter_id = \"flt_ec2\"\n"),
				Check: func(*terraform.State) error {
					update := api.LastRequest(http.MethodPut, "/v1/cost-alerts/"+costAlertOnlyID(t, api))
					for _, key := range []string{"savedFilterId", "clearSavedFilter"} {
						if _, sent := update.Body[key]; sent {
							return fmt.Errorf("a rename sent %s: %s", key, update.Raw)
						}
					}
					return nil
				},
			},
			{
				Config: costAlertConfig(api, "Scoped, renamed", 20, ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr("costfluent_cost_alert.a", "saved_filter_id"),
					func(*terraform.State) error {
						update := api.LastRequest(http.MethodPut, "/v1/cost-alerts/"+costAlertOnlyID(t, api))
						if update.Body["clearSavedFilter"] != true {
							return fmt.Errorf("removing saved_filter_id sent %s, want clearSavedFilter", update.Raw)
						}
						return nil
					},
				),
			},
			{Config: costAlertConfig(api, "Scoped, renamed", 20, ""), PlanOnly: true},
		},
	})
}

func TestCostAlertAmountIsSentKeptChangedAndClearedToEffective(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	fakeCostAlerts(api)
	withAmount := func(name, amount string) string {
		attrs := ""
		if amount != "" {
			attrs = fmt.Sprintf("  amount = %q\n", amount)
		}
		return costAlertConfig(api, name, 20, attrs)
	}
	stored := func(want any) resource.TestCheckFunc {
		return func(*terraform.State) error {
			obj, _ := api.Get("/v1/cost-alerts", costAlertOnlyID(t, api))
			if obj["amount"] != want {
				return fmt.Errorf("stored amount = %v, want %v", obj["amount"], want)
			}
			return nil
		}
	}
	lastUpdate := func() map[string]any {
		return api.LastRequest(http.MethodPut, "/v1/cost-alerts/"+costAlertOnlyID(t, api)).Body
	}

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{
				Config: withAmount("Contracted", costfluent.AmountContracted),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("costfluent_cost_alert.a", "amount", "contracted"),
					stored("contracted"),
					func(*terraform.State) error {
						if create := api.LastRequest(http.MethodPost, "/v1/cost-alerts"); create.Body["amount"] != "contracted" {
							return fmt.Errorf("create body = %s", create.Raw)
						}
						return nil
					},
				),
			},
			{Config: withAmount("Contracted", costfluent.AmountContracted), PlanOnly: true},
			{
				Config: withAmount("Contracted, renamed", costfluent.AmountContracted),
				Check: func(*terraform.State) error {
					if _, sent := lastUpdate()["amount"]; sent {
						return fmt.Errorf("a rename sent amount: %v", lastUpdate())
					}
					return nil
				},
			},
			{
				Config: withAmount("Contracted, renamed", costfluent.AmountList),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("costfluent_cost_alert.a", "amount", "list"),
					stored("list"),
				),
			},
			{
				Config: withAmount("Contracted, renamed", ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr("costfluent_cost_alert.a", "amount"),
					stored(nil),
					func(*terraform.State) error {
						if lastUpdate()["amount"] != costfluent.AmountEffective {
							return fmt.Errorf("removing amount sent %v, want effective", lastUpdate())
						}
						return nil
					},
				),
			},
			{Config: withAmount("Contracted, renamed", ""), PlanOnly: true},
			{
				Config: withAmount("Contracted, renamed", costfluent.AmountEffective),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("costfluent_cost_alert.a", "amount", "effective"),
					stored(nil),
				),
			},
			{Config: withAmount("Contracted, renamed", costfluent.AmountEffective), PlanOnly: true},
		},
	})
}

func TestCostAlertAmountChangedOutsideTerraformPlansItBack(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	fakeCostAlerts(api)
	config := costAlertConfig(api, "Spend", 20, "")

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{Config: config},
			{
				PreConfig: func() {
					api.Update("/v1/cost-alerts", costAlertOnlyID(t, api), func(obj map[string]any) { obj["amount"] = "billed" })
				},
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
			{
				Config: config,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr("costfluent_cost_alert.a", "amount"),
					func(*terraform.State) error {
						update := api.LastRequest(http.MethodPut, "/v1/cost-alerts/"+costAlertOnlyID(t, api))
						if update.Body["amount"] != costfluent.AmountEffective {
							return fmt.Errorf("the drift's correction sent %s, want amount effective", update.Raw)
						}
						return nil
					},
				),
			},
		},
	})
}

// costAlertEvaluatedBefore makes Costfluent evaluate the only alert just before the next request
// for method and suffix, as the evaluator does on its schedule: it stamps the evaluation, moves the
// status of an alert that is not paused, and with them the alert's version. It returns the version
// the evaluation leaves.
func costAlertEvaluatedBefore(t *testing.T, api *fakeapi.Server, method, suffix string) *string {
	t.Helper()
	id := costAlertOnlyID(t, api)
	var evaluatedTag string
	api.BeforeNext(method, "/v1/cost-alerts/"+id+suffix, func() {
		api.Update("/v1/cost-alerts", id, func(obj map[string]any) {
			obj["lastEvaluatedAt"] = "2026-10-05T12:00:00Z"
			obj["updatedAt"] = "2026-10-05T12:00:00Z"
			if obj["status"] != "paused" {
				obj["status"] = "triggered"
			}
		})
		evaluatedTag = api.ETag("/v1/cost-alerts", id)
	})
	return &evaluatedTag
}

// An evaluation between Terraform's read and its write moves the alert's version but changes
// nothing Terraform manages, so the update, the pause and the destroy each apply on their one
// retry, which carries the version the evaluation left.
func TestCostAlertUpdateAndDeleteApplyOverABackgroundEvaluation(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	fakeCostAlerts(api)
	var evaluatedTag *string
	var deleted string
	retriedWith := func(method, suffix string) resource.TestCheckFunc {
		return func(*terraform.State) error {
			writes := api.Requests(method, "/v1/cost-alerts/"+costAlertOnlyID(t, api)+suffix)
			if len(writes) != 2 {
				return fmt.Errorf("sent %d %s %s, want the refused one and one retry", len(writes), method, suffix)
			}
			if got := writes[1].Header.Get("If-Match"); got == "" || got != *evaluatedTag {
				return fmt.Errorf("retry sent If-Match %q, want the version the evaluation left %q", got, *evaluatedTag)
			}
			return nil
		}
	}

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{Config: costAlertConfig(api, "Spend", 10, "")},
			{
				PreConfig: func() { evaluatedTag = costAlertEvaluatedBefore(t, api, http.MethodPut, "") },
				Config:    costAlertConfig(api, "Renamed", 10, ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					retriedWith(http.MethodPut, ""),
					resource.TestCheckResourceAttr("costfluent_cost_alert.a", "name", "Renamed"),
					resource.TestCheckResourceAttr("costfluent_cost_alert.a", "status", "triggered"),
				),
			},
			{
				PreConfig: func() { evaluatedTag = costAlertEvaluatedBefore(t, api, http.MethodPost, "/pause") },
				Config:    costAlertConfig(api, "Renamed", 10, "  is_paused = true\n"),
				Check: resource.ComposeAggregateTestCheckFunc(
					retriedWith(http.MethodPost, "/pause"),
					resource.TestCheckResourceAttr("costfluent_cost_alert.a", "status", "paused"),
				),
			},
			{
				// The resume follows an update in one apply, so the alert that update left is what
				// the read after the refusal is held to.
				PreConfig: func() { evaluatedTag = costAlertEvaluatedBefore(t, api, http.MethodPost, "/resume") },
				Config:    costAlertConfig(api, "Renamed again", 10, ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					retriedWith(http.MethodPost, "/resume"),
					resource.TestCheckResourceAttr("costfluent_cost_alert.a", "name", "Renamed again"),
					resource.TestCheckResourceAttr("costfluent_cost_alert.a", "status", "active"),
				),
			},
			{
				PreConfig: func() {
					deleted = costAlertOnlyID(t, api)
					evaluatedTag = costAlertEvaluatedBefore(t, api, http.MethodDelete, "")
				},
				Config: api.ProviderBlock(),
				Check: func(*terraform.State) error {
					if ids := api.IDs("/v1/cost-alerts"); len(ids) != 0 {
						return fmt.Errorf("cost alerts = %v, want the destroy to delete it", ids)
					}
					deletes := api.Requests(http.MethodDelete, "/v1/cost-alerts/"+deleted)
					if len(deletes) != 2 {
						return fmt.Errorf("sent %d deletes, want the refused one and one retry", len(deletes))
					}
					if got := deletes[1].Header.Get("If-Match"); got == "" || got != *evaluatedTag {
						return fmt.Errorf("retry sent If-Match %q, want the version the evaluation left %q", got, *evaluatedTag)
					}
					return nil
				},
			},
		},
	})
}

// An edit to what Terraform manages still stops the apply when an evaluation lands beside it, and
// an evaluation landing again before the retry stops it too: the write is retried once, not looped.
func TestCostAlertChangedOutsideTerraformStillRefusesBesideABackgroundEvaluation(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	fakeCostAlerts(api)
	refused := regexp.MustCompile(`Cost alert changed outside Terraform`)
	editedBefore := func(method, threshold string) func() {
		return func() {
			id := costAlertOnlyID(t, api)
			api.BeforeNext(method, "/v1/cost-alerts/"+id, func() {
				api.Update("/v1/cost-alerts", id, func(obj map[string]any) {
					obj["thresholdValue"] = threshold
					obj["lastEvaluatedAt"] = "2026-10-05T12:00:00Z"
				})
			})
		}
	}
	var puts int
	countPuts := func() int { return len(api.Requests(http.MethodPut, "/v1/cost-alerts/"+costAlertOnlyID(t, api))) }

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{Config: costAlertConfig(api, "Spend", 10, "")},
			{
				PreConfig: func() {
					puts = countPuts()
					editedBefore(http.MethodPut, "25.00000000")()
				},
				Config:      costAlertConfig(api, "Renamed", 10, ""),
				ExpectError: refused,
			},
			{
				PreConfig: func() {
					if sent := countPuts() - puts; sent != 1 {
						t.Errorf("sent %d updates over the edit, want the refused one alone", sent)
					}
					if obj, _ := api.Get("/v1/cost-alerts", costAlertOnlyID(t, api)); obj["name"] != "Spend" || obj["thresholdValue"] != "25.00000000" {
						t.Errorf("alert = %v, want the edit kept and the update not applied", obj)
					}
					puts = countPuts()
					costAlertEvaluatedBefore(t, api, http.MethodPut, "")
					costAlertEvaluatedBefore(t, api, http.MethodPut, "")
				},
				Config:      costAlertConfig(api, "Renamed", 10, ""),
				ExpectError: refused,
			},
			{
				PreConfig: func() {
					if sent := countPuts() - puts; sent != 2 {
						t.Errorf("sent %d updates over two evaluations, want the refused one and one retry", sent)
					}
					editedBefore(http.MethodDelete, "30.00000000")()
				},
				Config:      api.ProviderBlock(),
				ExpectError: refused,
			},
			{
				PreConfig: func() {
					if ids := api.IDs("/v1/cost-alerts"); len(ids) != 1 {
						t.Errorf("cost alerts = %v, want the refused destroy to keep it", ids)
					}
				},
				Config: api.ProviderBlock(),
			},
		},
	})
}

// An alert deleted elsewhere after its destroy was refused as stale is gone when read again, so the
// destroy succeeds rather than retrying or reporting a change.
func TestCostAlertDestroyRefusedAsStaleSucceedsWhenTheAlertIsGone(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	fakeCostAlerts(api)
	var deleted string

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{Config: costAlertConfig(api, "Spend", 10, "")},
			{
				PreConfig: func() {
					deleted = costAlertOnlyID(t, api)
					api.FailNext(http.MethodDelete, "/v1/cost-alerts/"+deleted,
						fakeapi.Problem(http.StatusPreconditionFailed, "precondition_failed", "The resource changed since it was read"))
					api.BeforeNext(http.MethodDelete, "/v1/cost-alerts/"+deleted, func() { api.Remove("/v1/cost-alerts", deleted) })
				},
				Config: api.ProviderBlock(),
				Check: func(*terraform.State) error {
					if deletes := api.Requests(http.MethodDelete, "/v1/cost-alerts/"+deleted); len(deletes) != 1 {
						return fmt.Errorf("sent %d deletes, want the refused one alone", len(deletes))
					}
					return nil
				},
			},
		},
	})
}

// costAlertEvaluationWrites is what an evaluation writes to an alert, attribute by attribute.
var costAlertEvaluationWrites = map[string]func(obj map[string]any){
	"status":            func(obj map[string]any) { obj["status"] = "triggered" },
	"last_evaluated_at": func(obj map[string]any) { obj["lastEvaluatedAt"] = "2026-10-05T12:00:00Z" },
	"updated_at":        func(obj map[string]any) { obj["updatedAt"] = "2026-10-05T12:00:00Z" },
}

// A stale destroy is retried over a change to any one attribute an evaluation writes, and refused
// over a change to any other attribute the API returns, even with a whole evaluation landing beside
// it. Every attribute of the resource must be listed here, so a new one is classified before it
// ships.
func TestCostAlertStaleDestroyIsRetriedOnlyOverWhatAnEvaluationWrites(t *testing.T) {
	t.Parallel()
	edits := map[string]func(obj map[string]any){
		"name":            func(obj map[string]any) { obj["name"] = "Edited elsewhere" },
		"threshold_type":  func(obj map[string]any) { obj["thresholdType"] = costfluent.CostAlertThresholdAbsolute },
		"threshold_value": func(obj map[string]any) { obj["thresholdValue"] = "25.00000000" },
		"comparison_period": func(obj map[string]any) {
			obj["comparisonPeriod"] = map[bool]string{true: "previousWeek", false: "previousMonth"}[obj["comparisonPeriod"] == "previousMonth"]
		},
		"minimum_amount":               func(obj map[string]any) { obj["minimumAmount"] = "5.00000000" },
		"provider_ids":                 func(obj map[string]any) { obj["providerIds"] = []any{costAlertProvider} },
		"filter":                       func(obj map[string]any) { obj["filter"] = costAlertStored },
		"app_ids":                      func(obj map[string]any) { obj["appIds"] = []any{costAlertApp} },
		"evaluation_frequency_minutes": func(obj map[string]any) { obj["evaluationFrequencyMinutes"] = 1440 },
		// Paused is read from the status an evaluation also writes, so a pause must not hide behind it.
		"is_paused":  func(obj map[string]any) { obj["status"] = "paused" },
		"created_at": func(obj map[string]any) { obj["createdAt"] = "2026-09-01T09:00:00Z" },
		"condition": func(obj map[string]any) {
			obj["condition"] = map[string]any{"compare": "previousPeriod", "direction": "increase", "by": "percent", "measure": "total"}
		},
		"group_by":            func(obj map[string]any) { obj["groupBy"] = map[string]any{"dimension": "service"} },
		"severity":            func(obj map[string]any) { obj["severity"] = "critical" },
		"archived_at":         func(obj map[string]any) { obj["archivedAt"] = "2026-10-05T12:00:00Z" },
		"unit_cost_metric_id": func(obj map[string]any) { obj["unitCostMetricId"] = "bm_0000000000000000000005" },
		"unit_cost_label_filter": func(obj map[string]any) {
			obj["unitCostLabelFilter"] = []any{map[string]any{"key": "team", "values": []any{"web"}}}
		},
		"unit_cost_scale": func(obj map[string]any) { obj["unitCostScale"] = 1000 },
		"saved_filter_id": func(obj map[string]any) { obj["savedFilterId"] = "sfl_0000000000000000000003" },
		"amount":          func(obj map[string]any) { obj["amount"] = "list" },
		"blocks": func(obj map[string]any) {
			obj["blocks"] = []any{map[string]any{"kind": "topGroups", "limit": 5, "groupBy": []any{map[string]any{"dimension": "region"}}}}
		},
	}
	// The read again addresses the alert by its workspace and id.
	unread := []string{"id", "workspace_id"}
	requireEveryAttributeListed(t, resources.CostAlertResourceModel{}, edits, costAlertEvaluationWrites, unread)

	refused := regexp.MustCompile(`Cost alert changed outside Terraform`)
	for attribute, edit := range edits {
		t.Run(attribute, func(t *testing.T) {
			t.Parallel()
			api := fakeapi.New(t)
			fakeCostAlerts(api)
			destroyChangedBefore(t, api, "/v1/cost-alerts", costAlertConfig(api, "Spend", 10, ""), func(obj map[string]any) {
				for _, evaluation := range costAlertEvaluationWrites {
					evaluation(obj)
				}
				edit(obj)
			}, refused)
		})
	}
	for attribute, evaluation := range costAlertEvaluationWrites {
		t.Run(attribute, func(t *testing.T) {
			t.Parallel()
			api := fakeapi.New(t)
			fakeCostAlerts(api)
			destroyChangedBefore(t, api, "/v1/cost-alerts", costAlertConfig(api, "Spend", 10, ""), evaluation, nil)
		})
	}
}

func TestCostAlertBlocksAreSentKeptChangedAndRemoved(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	fakeCostAlerts(api)
	period := "  comparison_period = \"previousWeek\"\n"
	withBlocks := func(name, blocks string) string {
		return costAlertConfig(api, name, 20, period+blocks)
	}
	twoBlocks := `  blocks = [
    { kind = "topGroups", group_by = [{ dimension = "serviceName" }] },
    { kind = "changes", limit = 20, group_by = [{ dimension = "region" }], direction = "increases" },
  ]
`
	oneBlock := `  blocks = [{ kind = "topGroups", limit = 10, group_by = [{ dimension = "region" }] }]
`
	stored := func(kinds ...string) resource.TestCheckFunc {
		return func(*terraform.State) error {
			obj, _ := api.Get("/v1/cost-alerts", costAlertOnlyID(t, api))
			blocks, _ := obj["blocks"].([]any)
			if len(blocks) != len(kinds) {
				return fmt.Errorf("stored blocks = %v, want %v", obj["blocks"], kinds)
			}
			for i, kind := range kinds {
				if blocks[i].(map[string]any)["kind"] != kind {
					return fmt.Errorf("stored blocks = %v, want %v", obj["blocks"], kinds)
				}
			}
			return nil
		}
	}

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{
				Config: withBlocks("Spend", twoBlocks),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("costfluent_cost_alert.a", "blocks.#", "2"),
					resource.TestCheckResourceAttr("costfluent_cost_alert.a", "blocks.1.limit", "20"),
					resource.TestCheckNoResourceAttr("costfluent_cost_alert.a", "blocks.0.limit"),
					stored("topGroups", "changes"),
				),
			},
			// The API fills each block's defaults; the configuration that left them out plans nothing.
			{Config: withBlocks("Spend", twoBlocks), PlanOnly: true},
			{
				Config: withBlocks("Spend", oneBlock),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("costfluent_cost_alert.a", "blocks.#", "1"),
					resource.TestCheckResourceAttr("costfluent_cost_alert.a", "blocks.0.limit", "10"),
					stored("topGroups"),
				),
			},
			{
				Config: withBlocks("Spend", ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr("costfluent_cost_alert.a", "blocks.#"),
					stored(),
					func(*terraform.State) error {
						update := api.LastRequest(http.MethodPut, "/v1/cost-alerts/"+costAlertOnlyID(t, api))
						if blocks, ok := update.Body["blocks"].([]any); !ok || len(blocks) != 0 {
							return fmt.Errorf("removing the blocks sent %s, want blocks: []", update.Raw)
						}
						return nil
					},
				),
			},
			{
				Config: withBlocks("Spend, renamed", ""),
				Check: func(*terraform.State) error {
					update := api.LastRequest(http.MethodPut, "/v1/cost-alerts/"+costAlertOnlyID(t, api))
					if _, sent := update.Body["blocks"]; sent {
						return fmt.Errorf("a rename of an alert without blocks sent blocks: %s", update.Raw)
					}
					return nil
				},
			},
		},
	})
}

func TestCostAlertBlocksTheAPIRefusesAreRefusedAtPlan(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	fakeCostAlerts(api)

	for blocks, refusal := range map[string]string{
		`[{ kind = "text", text = "Hello" }]`: `value must be one of`,
		`[{ kind = "topGroups" }]`:            `A topGroups block groups by at least one dimension`,
		`[{ kind = "topGroups", limit = 21, group_by = [{ dimension = "serviceName" }] }]`:                                     `must be between 5 and 20`,
		`[{ kind = "topGroups", direction = "both", group_by = [{ dimension = "serviceName" }] }]`:                             `A topGroups block takes no direction`,
		`[{ kind = "changes", text = "Hi", group_by = [{ dimension = "serviceName" }] }]`:                                      `A changes block takes no text`,
		`[{ kind = "topGroups", savings_view_id = "svw_0000000000000000000001", group_by = [{ dimension = "serviceName" }] }]`: `A topGroups block takes no savings_view_id`,
		`[` + strings.Repeat(`{ kind = "topGroups", group_by = [{ dimension = "serviceName" }] },`, 4) + `]`:                   `at most 3`,
	} {
		resource.UnitTest(t, resource.TestCase{
			ProtoV6ProviderFactories: factories,
			Steps: []resource.TestStep{{
				Config:      costAlertConfig(api, "Spend", 20, "  blocks = "+blocks+"\n"),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(regexp.QuoteMeta(refusal)),
			}},
		})
	}
}

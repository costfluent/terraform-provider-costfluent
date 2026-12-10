package resources_test

import (
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/costfluent/terraform-provider-costfluent/internal/costfluent"
	"github.com/costfluent/terraform-provider-costfluent/internal/fakeapi"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// workspaceStoredSpelling is how the API stores a value it reads in any case: a currency upper
// case, an enum camelCase and a zone under its own id, trimmed. Every other field is stored as sent.
func workspaceStoredSpelling(field string, value any) any {
	s, ok := value.(string)
	if !ok {
		return value
	}
	var spellings []string
	switch field {
	case "currency", "conversionCurrency":
		return strings.ToUpper(s)
	case "conversionMethod":
		spellings = []string{"monthlyAverage", "monthEndRate", "transactionDate"}
	case "dateInterval":
		spellings = []string{"thisMonth", "lastMonth"}
	case "dateBin":
		spellings = []string{"day", "week"}
	case "timeZone":
		s = strings.TrimSpace(s)
		spellings = []string{"UTC", "Europe/Berlin", "Europe/London"}
	}
	for _, stored := range spellings {
		if strings.EqualFold(s, stored) {
			return stored
		}
	}
	return s
}

// fakeWorkspaces serves /v1/workspaces with the WorkspaceCreatedResponse and WorkspaceResponse
// shapes. A new workspace starts on the defaults the API gives it: conversion into its own
// currency by monthly average, automatic syncing on, commitment discounts as applied, UTC unless a
// zone is sent.
func fakeWorkspaces(api *fakeapi.Server) {
	api.Collection("/v1/workspaces", fakeapi.Collection{
		IDPrefix:  "wsp_",
		Versioned: true,
		Create: func(body map[string]any) map[string]any {
			zone, ok := body["timeZone"]
			if !ok {
				zone = "UTC"
			}
			// The API refuses a currency that is not upper case on create; fakeapi.Collection has no
			// hook to refuse a create, and no test here creates with one.
			return map[string]any{
				"timeZone":                       workspaceStoredSpelling("timeZone", zone),
				"name":                           body["name"],
				"currency":                       body["currency"],
				"enableCurrencyConversion":       true,
				"conversionCurrency":             body["currency"],
				"conversionMethod":               "monthlyAverage",
				"enableAutomaticSyncing":         true,
				"blendCommitmentDiscounts":       false,
				"idleCapacitySpread":             "off",
				"anomaliesExcludeMarketplace":    true,
				"anomaliesExcludeCommitmentFees": true,
				"anomalyNotificationThreshold":   "0.00000000",
				"recordDay":                      16,
				"reportDefaults": map[string]any{
					"dateInterval": "thisMonth", "dateBin": "day", "includeCredits": false,
					"includeRefunds": false, "includeTax": true, "amortize": true, "amount": "effective",
					"showForecast": false, "compareToLastPeriod": true, "includeEstimates": true,
				},
				"providerCount": 0,
				"createdAt":     "2026-10-01T09:30:00Z",
			}
		},
		Created: func(obj map[string]any) fakeapi.Response {
			return fakeapi.JSON(map[string]any{"id": obj["id"], "name": obj["name"]})
		},
		Apply: func(obj, body map[string]any) {
			for k, v := range body {
				if v == nil {
					continue
				}
				// The API keeps every part of the defaults a request leaves out.
				if parts, ok := v.(map[string]any); ok && k == "reportDefaults" {
					current, _ := obj[k].(map[string]any)
					for part, value := range parts {
						current[part] = workspaceStoredSpelling(part, value)
					}
					// The amount wins over amortize, which the API answers as true exactly on
					// effective cost; amortize named alone reads billed or effective cost.
					if amount, named := parts["amount"].(string); named {
						current["amortize"] = amount == "effective"
					} else if amortize, named := parts["amortize"].(bool); named && amortize != (current["amount"] == "effective") {
						// The amortize the stored amount reads keeps it, as an older client echoes it back.
						current["amount"] = map[bool]string{true: "effective", false: "billed"}[amortize]
					}
					continue
				}
				obj[k] = workspaceStoredSpelling(k, v)
			}
			obj["updatedAt"] = "2026-10-02T10:00:00Z"
		},
	})
}

func workspaceOnlyID(t *testing.T, api *fakeapi.Server) string {
	t.Helper()
	ids := api.IDs("/v1/workspaces")
	if len(ids) != 1 {
		t.Fatalf("workspaces = %v, want one", ids)
	}
	return ids[0]
}

func workspaceConfig(api *fakeapi.Server, name, attrs string) string {
	return api.ProviderBlock() + fmt.Sprintf(`
resource "costfluent_workspace" "w" {
  name     = %q
  currency = "EUR"
%s}
`, name, attrs)
}

func TestWorkspaceLifecycleSendsTheContractShape(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	fakeWorkspaces(api)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{
				Config: workspaceConfig(api, "Platform", ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestMatchResourceAttr("costfluent_workspace.w", "id", regexp.MustCompile(`^wsp_.{22}$`)),
					resource.TestCheckResourceAttr("costfluent_workspace.w", "name", "Platform"),
					resource.TestCheckResourceAttr("costfluent_workspace.w", "currency", "EUR"),
					resource.TestCheckResourceAttr("costfluent_workspace.w", "enable_currency_conversion", "true"),
					resource.TestCheckResourceAttr("costfluent_workspace.w", "conversion_currency", "EUR"),
					resource.TestCheckResourceAttr("costfluent_workspace.w", "conversion_method", "monthlyAverage"),
					resource.TestCheckResourceAttr("costfluent_workspace.w", "enable_automatic_syncing", "true"),
					resource.TestCheckResourceAttr("costfluent_workspace.w", "blend_commitment_discounts", "false"),
					resource.TestCheckResourceAttr("costfluent_workspace.w", "time_zone", "UTC"),
					resource.TestCheckResourceAttr("costfluent_workspace.w", "record_day", "16"),
					resource.TestCheckResourceAttr("costfluent_workspace.w", "provider_count", "0"),
					resource.TestCheckResourceAttr("costfluent_workspace.w", "created_at", "2026-10-01T09:30:00Z"),
					resource.TestCheckNoResourceAttr("costfluent_workspace.w", "updated_at"),
					func(*terraform.State) error {
						create := api.LastRequest(http.MethodPost, "/v1/workspaces")
						if len(create.Body) != 3 || create.Body["name"] != "Platform" || create.Body["currency"] != "EUR" ||
							create.Body["timeZone"] != "UTC" {
							return fmt.Errorf("create body = %s, want name, currency and the default zone only", create.Raw)
						}
						// The defaults match what the API starts a workspace on, so no settings update follows.
						if puts := api.Requests(http.MethodPut, ""); len(puts) != 0 {
							return fmt.Errorf("create sent %d updates, want none", len(puts))
						}
						return nil
					},
				),
			},
			{
				Config: workspaceConfig(api, "Platform EU", `  enable_automatic_syncing = false
  conversion_currency      = "EUR"
  conversion_method        = "transactionDate"
`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("costfluent_workspace.w", "name", "Platform EU"),
					resource.TestCheckResourceAttr("costfluent_workspace.w", "enable_automatic_syncing", "false"),
					resource.TestCheckResourceAttr("costfluent_workspace.w", "conversion_method", "transactionDate"),
					resource.TestCheckResourceAttr("costfluent_workspace.w", "updated_at", "2026-10-02T10:00:00Z"),
					func(*terraform.State) error {
						update := api.LastRequest(http.MethodPut, "/v1/workspaces/"+workspaceOnlyID(t, api))
						want := map[string]any{"name": "Platform EU", "enableAutomaticSyncing": false, "conversionMethod": "transactionDate"}
						if len(update.Body) != len(want) {
							return fmt.Errorf("update body = %s, want only the changed fields", update.Raw)
						}
						for k, v := range want {
							if update.Body[k] != v {
								return fmt.Errorf("update %s = %v, want %v (body %s)", k, update.Body[k], v, update.Raw)
							}
						}
						return nil
					},
				),
			},
			{
				ResourceName:      "costfluent_workspace.w",
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
		CheckDestroy: func(*terraform.State) error {
			if ids := api.IDs("/v1/workspaces"); len(ids) != 0 {
				return fmt.Errorf("workspaces left after destroy: %v", ids)
			}
			return nil
		},
	})
}

// The API takes only monthlyAverage and transactionDate as a workspace's conversion method, though
// the contract's FxMethod declares monthEndRate too, so the provider refuses anything else at plan,
// on create and on update, and sends nothing for it.
func TestWorkspaceConversionMethodTheAPIRefusesIsRefusedAtPlan(t *testing.T) {
	t.Parallel()
	for _, method := range []string{"monthEndRate", "MONTHENDRATE", "monthlyAvg"} {
		t.Run(method, func(t *testing.T) {
			t.Parallel()
			api := fakeapi.New(t)
			fakeWorkspaces(api)
			refused := regexp.MustCompile(`Attribute conversion_method value must be one of(.|\n)*got: "` + method + `"`)

			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: factories,
				Steps: []resource.TestStep{
					{
						Config:      workspaceConfig(api, "Platform", fmt.Sprintf("  conversion_method = %q\n", method)),
						PlanOnly:    true,
						ExpectError: refused,
					},
					{
						Config: workspaceConfig(api, "Platform", ""),
						Check: func(*terraform.State) error {
							if n := len(api.Requests(http.MethodPost, "/v1/workspaces")); n != 1 {
								return fmt.Errorf("creates = %d, want this step's only: the refused plan sent one", n)
							}
							return nil
						},
					},
					{
						Config:      workspaceConfig(api, "Platform", fmt.Sprintf("  conversion_method = %q\n", method)),
						ExpectError: refused,
					},
					{
						Config:   workspaceConfig(api, "Platform", ""),
						PlanOnly: true,
					},
				},
				CheckDestroy: func(*terraform.State) error {
					if puts := api.Requests(http.MethodPut, ""); len(puts) != 0 {
						return fmt.Errorf("the refused method sent %d updates, want none (first %s)", len(puts), puts[0].Raw)
					}
					return nil
				},
			})
		})
	}
}

// A workspace starts with commitment discounts as applied. A configuration that blends them is
// applied as the create's settings update, turning it off later sends false alone, and the next
// plan is empty.
func TestWorkspaceBlendCommitmentDiscountsIsAppliedAndChangedInPlace(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	fakeWorkspaces(api)
	lastUpdate := func() fakeapi.Request {
		return api.LastRequest(http.MethodPut, "/v1/workspaces/"+workspaceOnlyID(t, api))
	}

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{
				Config: workspaceConfig(api, "Platform", "  blend_commitment_discounts = true\n"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("costfluent_workspace.w", "blend_commitment_discounts", "true"),
					func(*terraform.State) error {
						create := api.LastRequest(http.MethodPost, "/v1/workspaces")
						if _, sent := create.Body["blendCommitmentDiscounts"]; sent {
							return fmt.Errorf("create body = %s, want the blend left to the settings update", create.Raw)
						}
						if update := lastUpdate(); len(update.Body) != 1 || update.Body["blendCommitmentDiscounts"] != true {
							return fmt.Errorf("settings body = %s, want blendCommitmentDiscounts true only", update.Raw)
						}
						return nil
					},
				),
			},
			{
				Config: workspaceConfig(api, "Platform", ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("costfluent_workspace.w", plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("costfluent_workspace.w", "blend_commitment_discounts", "false"),
					func(*terraform.State) error {
						if update := lastUpdate(); len(update.Body) != 1 || update.Body["blendCommitmentDiscounts"] != false {
							return fmt.Errorf("update body = %s, want blendCommitmentDiscounts false only", update.Raw)
						}
						return nil
					},
				),
			},
			{
				Config:   workspaceConfig(api, "Platform", ""),
				PlanOnly: true,
			},
		},
	})
}

// A workspace starts with idle capacity as its own line. A configuration that spreads it is applied
// as the create's settings update, a change to another spread sends that value alone, removing the
// attribute sends off, and the next plan is empty.
func TestWorkspaceIdleCapacitySpreadIsAppliedAndChangedInPlace(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	fakeWorkspaces(api)
	lastUpdate := func() fakeapi.Request {
		return api.LastRequest(http.MethodPut, "/v1/workspaces/"+workspaceOnlyID(t, api))
	}
	sentOnly := func(want string) resource.TestCheckFunc {
		return func(*terraform.State) error {
			if update := lastUpdate(); len(update.Body) != 1 || update.Body["idleCapacitySpread"] != want {
				return fmt.Errorf("update body = %s, want idleCapacitySpread %q only", update.Raw, want)
			}
			return nil
		}
	}

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{
				Config: workspaceConfig(api, "Platform", "  idle_capacity_spread = \"byCluster\"\n"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("costfluent_workspace.w", "idle_capacity_spread", "byCluster"),
					func(*terraform.State) error {
						create := api.LastRequest(http.MethodPost, "/v1/workspaces")
						if _, sent := create.Body["idleCapacitySpread"]; sent {
							return fmt.Errorf("create body = %s, want the spread left to the settings update", create.Raw)
						}
						return nil
					},
					sentOnly("byCluster"),
				),
			},
			{
				Config: workspaceConfig(api, "Platform", "  idle_capacity_spread = \"byNode\"\n"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("costfluent_workspace.w", "idle_capacity_spread", "byNode"),
					sentOnly("byNode"),
				),
			},
			{
				Config: workspaceConfig(api, "Platform", ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("costfluent_workspace.w", "idle_capacity_spread", "off"),
					sentOnly("off"),
				),
			},
			{
				Config:   workspaceConfig(api, "Platform", ""),
				PlanOnly: true,
			},
		},
	})
}

// A spread the API does not take is refused at plan, before any request.
func TestWorkspaceIdleCapacitySpreadRefusesAnUnknownValue(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	fakeWorkspaces(api)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{
				Config:      workspaceConfig(api, "Platform", "  idle_capacity_spread = \"byPod\"\n"),
				ExpectError: regexp.MustCompile(`idle_capacity_spread`),
			},
		},
	})
	if ids := api.IDs("/v1/workspaces"); len(ids) != 0 {
		t.Fatalf("workspaces = %v, want none created", ids)
	}
}

func TestWorkspaceTimeZoneIsSentOnCreateAndChangedInPlace(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	fakeWorkspaces(api)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{
				Config: workspaceConfig(api, "Platform", "  time_zone = \"Europe/Berlin\"\n"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("costfluent_workspace.w", "time_zone", "Europe/Berlin"),
					func(*terraform.State) error {
						create := api.LastRequest(http.MethodPost, "/v1/workspaces")
						if create.Body["timeZone"] != "Europe/Berlin" {
							return fmt.Errorf("create body = %s, want the configured zone", create.Raw)
						}
						return nil
					},
				),
			},
			{
				Config: workspaceConfig(api, "Platform", "  time_zone = \"Europe/London\"\n"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("costfluent_workspace.w", plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("costfluent_workspace.w", "time_zone", "Europe/London"),
					func(*terraform.State) error {
						update := api.LastRequest(http.MethodPut, "/v1/workspaces/"+workspaceOnlyID(t, api))
						if len(update.Body) != 1 || update.Body["timeZone"] != "Europe/London" {
							return fmt.Errorf("update body = %s, want the zone only", update.Raw)
						}
						return nil
					},
				),
			},
		},
	})
}

// The API reads currencies, enums and zones in any case and stores them in its own spelling, so
// state keeps the configured one, on create and on update, while the stored value is the API's.
func TestWorkspaceKeepsTheConfiguredSpellingOfItsEnumsZoneAndCurrencies(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	fakeWorkspaces(api)
	const res = "costfluent_workspace.w"
	type spelling struct{ attr, field, configured, stored string }
	step := func(conversion bool, values ...spelling) resource.TestStep {
		var config strings.Builder
		checks := []resource.TestCheckFunc{}
		defaults := map[string]any{}
		for _, v := range values {
			checks = append(checks, resource.TestCheckResourceAttr(res, v.attr, v.configured))
			if name, ok := strings.CutPrefix(v.attr, "report_defaults."); ok {
				defaults[name] = v.configured
				continue
			}
			fmt.Fprintf(&config, "  %s = %q\n", v.attr, v.configured)
		}
		fmt.Fprintf(&config, "  enable_currency_conversion = %t\n", conversion)
		fmt.Fprintf(&config, "  report_defaults = {\n    date_interval = %q\n    date_bin = %q\n  }\n",
			defaults["date_interval"], defaults["date_bin"])
		checks = append(checks, func(*terraform.State) error {
			obj, _ := api.Get("/v1/workspaces", workspaceOnlyID(t, api))
			reportDefaults, _ := obj["reportDefaults"].(map[string]any)
			for _, v := range values {
				got := obj[v.field]
				if _, ok := strings.CutPrefix(v.attr, "report_defaults."); ok {
					got = reportDefaults[v.field]
				}
				if got != v.stored {
					return fmt.Errorf("stored %s = %v, want %s", v.field, got, v.stored)
				}
			}
			return nil
		})
		return resource.TestStep{
			Config: api.ProviderBlock() + fmt.Sprintf(`
resource "costfluent_workspace" "w" {
  name = "Platform"
%s}
`, config.String()),
			Check: resource.ComposeAggregateTestCheckFunc(checks...),
		}
	}

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			step(true,
				spelling{"currency", "currency", "EUR", "EUR"},
				spelling{"conversion_currency", "conversionCurrency", "gbp", "GBP"},
				spelling{"conversion_method", "conversionMethod", "TransactionDate", "transactionDate"},
				spelling{"time_zone", "timeZone", "europe/berlin", "Europe/Berlin"},
				spelling{"report_defaults.date_interval", "dateInterval", "LastMonth", "lastMonth"},
				spelling{"report_defaults.date_bin", "dateBin", "WEEK", "week"},
			),
			step(false,
				spelling{"currency", "currency", "eur", "EUR"},
				spelling{"conversion_currency", "conversionCurrency", "Gbp", "GBP"},
				spelling{"conversion_method", "conversionMethod", "MONTHLYAVERAGE", "monthlyAverage"},
				spelling{"time_zone", "timeZone", " Europe/London ", "Europe/London"},
				spelling{"report_defaults.date_interval", "dateInterval", "thisMonth", "thisMonth"},
				spelling{"report_defaults.date_bin", "dateBin", "Day", "day"},
			),
		},
	})
}

// Create takes a name, a currency and a zone only, so settings that differ from a new workspace's defaults
// follow as one update in the same apply.
func TestWorkspaceCreateAppliesNonDefaultSettingsAsAnUpdate(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	fakeWorkspaces(api)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{
				Config: workspaceConfig(api, "Platform", `  conversion_currency      = "GBP"
  conversion_method        = "transactionDate"
  enable_automatic_syncing = false
`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("costfluent_workspace.w", "conversion_currency", "GBP"),
					resource.TestCheckResourceAttr("costfluent_workspace.w", "conversion_method", "transactionDate"),
					resource.TestCheckResourceAttr("costfluent_workspace.w", "enable_automatic_syncing", "false"),
					func(*terraform.State) error {
						update := api.LastRequest(http.MethodPut, "/v1/workspaces/"+workspaceOnlyID(t, api))
						want := map[string]any{"conversionCurrency": "GBP", "conversionMethod": "transactionDate", "enableAutomaticSyncing": false}
						if len(update.Body) != len(want) {
							return fmt.Errorf("settings body = %s, want %v", update.Raw, want)
						}
						for k, v := range want {
							if update.Body[k] != v {
								return fmt.Errorf("settings %s = %v, want %v", k, update.Body[k], v)
							}
						}
						return nil
					},
				),
			},
		},
	})
}

// An update that leaves conversion_currency unset must not send it: the API rejects an empty
// conversionCurrency.
func TestWorkspaceUpdateLeavesAnUnsetConversionCurrencyAlone(t *testing.T) {
	t.Parallel()

	api := fakeapi.New(t)
	fakeWorkspaces(api)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{Config: workspaceConfig(api, "Platform", "")},
			{
				Config: workspaceConfig(api, "Platform EU", ""),
				Check: func(*terraform.State) error {
					update := api.LastRequest(http.MethodPut, "/v1/workspaces/"+workspaceOnlyID(t, api))
					if _, sent := update.Body["conversionCurrency"]; sent {
						return fmt.Errorf("rename sent conversionCurrency: %s", update.Raw)
					}
					return nil
				},
			},
			{
				Config: workspaceConfig(api, "Platform EU", "  enable_automatic_syncing = false\n"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("costfluent_workspace.w", "conversion_currency", "EUR"),
					func(*terraform.State) error {
						update := api.LastRequest(http.MethodPut, "/v1/workspaces/"+workspaceOnlyID(t, api))
						if _, sent := update.Body["conversionCurrency"]; sent {
							return fmt.Errorf("settings change sent conversionCurrency: %s", update.Raw)
						}
						return nil
					},
				),
			},
		},
	})
}

func TestWorkspaceDeletedOutsideTerraformIsRecreated(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	fakeWorkspaces(api)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{Config: workspaceConfig(api, "Platform", "")},
			{
				PreConfig:          func() { api.Remove("/v1/workspaces", workspaceOnlyID(t, api)) },
				Config:             workspaceConfig(api, "Platform", ""),
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
		},
	})
}

func TestWorkspaceAPIErrorsBecomeDiagnostics(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	fakeWorkspaces(api)
	api.FailNext(http.MethodPost, "/v1/workspaces",
		fakeapi.Problem(http.StatusBadRequest, "Validation", "Currency must be an ISO 4217 code"))

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{
				Config:      workspaceConfig(api, "Platform", ""),
				ExpectError: regexp.MustCompile(`Failed to create workspace(.|\n)*Currency must be an ISO 4217 code`),
			},
			{Config: workspaceConfig(api, "Platform", "")},
			{
				PreConfig: func() {
					api.FailNext(http.MethodPut, "/v1/workspaces/"+workspaceOnlyID(t, api),
						fakeapi.Problem(http.StatusBadRequest, "Validation",
							"Currency cannot change while conversion is enabled"))
				},
				Config:      workspaceConfig(api, "Platform EU", ""),
				ExpectError: regexp.MustCompile(`Failed to update workspace(.|\n)*Currency cannot change while conversion is enabled`),
			},
			{
				PreConfig: func() {
					api.FailNext(http.MethodGet, "/v1/workspaces/"+workspaceOnlyID(t, api),
						fakeapi.Problem(http.StatusForbidden, "Forbidden", "The token cannot read this workspace"))
				},
				Config:      workspaceConfig(api, "Platform", ""),
				ExpectError: regexp.MustCompile(`Failed to read workspace(.|\n)*The token cannot read this workspace`),
			},
		},
	})
}

func TestWorkspaceSettingsFailureAfterCreateIsReported(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	fakeWorkspaces(api)
	// The fake numbers IDs from 1, so the workspace this test creates is the first.
	api.FailNext(http.MethodPut, "/v1/workspaces/wsp_"+fmt.Sprintf("%022d", 1),
		fakeapi.Problem(http.StatusBadRequest, "Validation", "Unknown conversion method"))

	// The workspace exists once the create returns, so it is in state, tainted, and the destroy
	// at the end removes it rather than leaving an orphan no configuration manages.
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		CheckDestroy: func(*terraform.State) error {
			if ids := api.IDs("/v1/workspaces"); len(ids) != 0 {
				return fmt.Errorf("workspaces left after destroy: %v", ids)
			}
			return nil
		},
		Steps: []resource.TestStep{
			{
				Config:      workspaceConfig(api, "Platform", "  enable_automatic_syncing = false\n"),
				ExpectError: regexp.MustCompile(`Failed to apply workspace settings(.|\n)*Unknown conversion method`),
			},
			{
				Config: workspaceConfig(api, "Platform", "  enable_automatic_syncing = false\n"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("costfluent_workspace.w", plancheck.ResourceActionDestroyBeforeCreate),
					},
				},
			},
		},
	})
}

// createWhoseReadFailsIsTainted applies config, which declares one resource at address, while the
// read after its create is refused. The object exists once the create returns, so its ID is kept
// in state, tainted: the next apply replaces it, deleting the first object rather than leaving it
// behind, and the destroy at the end removes the second.
func createWhoseReadFailsIsTainted(t *testing.T, api *fakeapi.Server, collection, idPrefix, address, config, summary string) {
	t.Helper()
	// The fake numbers IDs from 1, so the object this test creates is the first.
	first := idPrefix + fmt.Sprintf("%022d", 1)
	api.FailNext(http.MethodGet, collection+"/"+first,
		fakeapi.Problem(http.StatusForbidden, "Forbidden", "The token cannot read it"))

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		CheckDestroy: func(*terraform.State) error {
			if ids := api.IDs(collection); len(ids) != 0 {
				return fmt.Errorf("%s left after destroy: %v", collection, ids)
			}
			return nil
		},
		Steps: []resource.TestStep{
			{
				Config:      config,
				ExpectError: regexp.MustCompile(summary + `(.|\n)*The token cannot read it`),
			},
			{
				Config: config,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(address, plancheck.ResourceActionDestroyBeforeCreate),
					},
				},
				Check: func(*terraform.State) error {
					if ids := api.IDs(collection); len(ids) != 1 || ids[0] == first {
						return fmt.Errorf("%s = %v, want only the replacement of %s", collection, ids, first)
					}
					return nil
				},
			},
		},
	})
}

func TestWorkspaceCreateWhoseReadFailsIsTainted(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	fakeWorkspaces(api)
	createWhoseReadFailsIsTainted(t, api, "/v1/workspaces", "wsp_", "costfluent_workspace.w",
		workspaceConfig(api, "Platform", ""), "Failed to create workspace")
}

func TestWorkspaceReportDefaultsSendOnlyWhatTheConfigurationNames(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	fakeWorkspaces(api)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{
				Config: workspaceConfig(api, "Platform", `  report_defaults = {
    date_interval = "lastMonth"
    amortize      = false
  }
`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("costfluent_workspace.w", "report_defaults.date_interval", "lastMonth"),
					resource.TestCheckResourceAttr("costfluent_workspace.w", "report_defaults.amortize", "false"),
					resource.TestCheckResourceAttr("costfluent_workspace.w", "report_defaults.include_tax", "true"),
					resource.TestCheckResourceAttr("costfluent_workspace.w", "report_defaults.date_bin", "day"),
					func(*terraform.State) error {
						update := api.LastRequest(http.MethodPut, "/v1/workspaces/"+workspaceOnlyID(t, api))
						sent, ok := update.Body["reportDefaults"].(map[string]any)
						if !ok || len(sent) != 2 || sent["dateInterval"] != "lastMonth" || sent["amortize"] != false {
							return fmt.Errorf("update body = %s, want the two named defaults only", update.Raw)
						}
						return nil
					},
				),
			},
			{
				Config: workspaceConfig(api, "Platform", `  report_defaults = {
    date_interval = "lastMonth"
    date_bin      = "week"
    amortize      = false
  }
`),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("costfluent_workspace.w", plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("costfluent_workspace.w", "report_defaults.date_bin", "week"),
					func(*terraform.State) error {
						update := api.LastRequest(http.MethodPut, "/v1/workspaces/"+workspaceOnlyID(t, api))
						if len(update.Body) != 1 || update.Body["reportDefaults"] == nil {
							return fmt.Errorf("update body = %s, want the defaults only", update.Raw)
						}
						return nil
					},
				),
			},
		},
	})
}

// Each report default flag travels under its own field both ways. The steps turn the five flags
// away from the API's defaults one at a time, so every pair of them holds different values at some
// step and a flag sent as, or read from, another flag's field shows in the request or in state.
func TestWorkspaceReportDefaultsSendAndReadEachFlagByItsOwnField(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	fakeWorkspaces(api)

	flagsConfig := func(flags string) string {
		return workspaceConfig(api, "Platform", "  report_defaults = {\n"+flags+"  }\n")
	}
	sentDefaults := func(want map[string]any) resource.TestCheckFunc {
		return func(*terraform.State) error {
			update := api.LastRequest(http.MethodPut, "/v1/workspaces/"+workspaceOnlyID(t, api))
			sent, ok := update.Body["reportDefaults"].(map[string]any)
			if !ok || len(sent) != len(want) {
				return fmt.Errorf("update body = %s, want reportDefaults %v", update.Raw, want)
			}
			for field, value := range want {
				if sent[field] != value {
					return fmt.Errorf("update body = %s, want reportDefaults %v", update.Raw, want)
				}
			}
			return nil
		}
	}
	stateFlags := func(credits, refunds, forecast, compare, estimates string) resource.TestCheckFunc {
		return resource.ComposeAggregateTestCheckFunc(
			resource.TestCheckResourceAttr("costfluent_workspace.w", "report_defaults.include_credits", credits),
			resource.TestCheckResourceAttr("costfluent_workspace.w", "report_defaults.include_refunds", refunds),
			resource.TestCheckResourceAttr("costfluent_workspace.w", "report_defaults.show_forecast", forecast),
			resource.TestCheckResourceAttr("costfluent_workspace.w", "report_defaults.compare_to_last_period", compare),
			resource.TestCheckResourceAttr("costfluent_workspace.w", "report_defaults.include_estimates", estimates),
		)
	}
	const (
		credits   = "    include_credits = true\n"
		refunds   = "    include_refunds = true\n"
		forecast  = "    show_forecast = true\n"
		compare   = "    compare_to_last_period = false\n"
		estimates = "    include_estimates = false\n"
	)
	allFlags := flagsConfig(credits + refunds + forecast + compare + estimates)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{
				Config: flagsConfig(credits),
				Check: resource.ComposeAggregateTestCheckFunc(
					sentDefaults(map[string]any{"includeCredits": true}),
					stateFlags("true", "false", "false", "true", "true"),
				),
			},
			{
				Config: flagsConfig(credits + refunds),
				Check: resource.ComposeAggregateTestCheckFunc(
					sentDefaults(map[string]any{"includeCredits": true, "includeRefunds": true}),
					stateFlags("true", "true", "false", "true", "true"),
				),
			},
			{
				Config: flagsConfig(credits + refunds + forecast),
				Check: resource.ComposeAggregateTestCheckFunc(
					sentDefaults(map[string]any{"includeCredits": true, "includeRefunds": true, "showForecast": true}),
					stateFlags("true", "true", "true", "true", "true"),
				),
			},
			{
				Config: flagsConfig(credits + refunds + forecast + compare),
				Check: resource.ComposeAggregateTestCheckFunc(
					sentDefaults(map[string]any{
						"includeCredits": true, "includeRefunds": true, "showForecast": true, "compareToLastPeriod": false,
					}),
					stateFlags("true", "true", "true", "false", "true"),
				),
			},
			{
				Config: allFlags,
				Check: resource.ComposeAggregateTestCheckFunc(
					sentDefaults(map[string]any{
						"includeCredits": true, "includeRefunds": true, "showForecast": true, "compareToLastPeriod": false,
						"includeEstimates": false,
					}),
					stateFlags("true", "true", "true", "false", "false"),
				),
			},
			{
				PreConfig: func() {
					api.Update("/v1/workspaces", workspaceOnlyID(t, api), func(obj map[string]any) {
						obj["reportDefaults"].(map[string]any)["showForecast"] = false
					})
				},
				Config:             allFlags,
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("costfluent_workspace.w", plancheck.ResourceActionUpdate),
					},
				},
			},
			// The apply restores the configured forecast. Without it the post-test destroy, which does
			// not refresh, would send the version from before the edit and be refused with 412.
			{
				Config: allFlags,
				Check: resource.ComposeAggregateTestCheckFunc(
					sentDefaults(map[string]any{
						"includeCredits": true, "includeRefunds": true, "showForecast": true, "compareToLastPeriod": false,
						"includeEstimates": false,
					}),
					stateFlags("true", "true", "true", "false", "false"),
				),
			},
		},
	})
}

// The anomaly settings start on the API's defaults, a configuration that names one is applied as
// the create's settings update, and a change later sends only what changed. A threshold the API
// answers with eight decimals keeps the configuration's spelling, so the plan stays empty.
func TestWorkspaceAnomalySettingsAreAppliedAndChangedInPlace(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	fakeWorkspaces(api)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{
				Config: workspaceConfig(api, "Platform", ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("costfluent_workspace.w", "anomalies_exclude_marketplace", "true"),
					resource.TestCheckResourceAttr("costfluent_workspace.w", "anomalies_exclude_commitment_fees", "true"),
					resource.TestCheckResourceAttr("costfluent_workspace.w", "anomaly_notification_threshold", "0"),
				),
			},
			{
				Config: workspaceConfig(api, "Platform",
					"  anomalies_exclude_marketplace = false\n  anomaly_notification_threshold = \"250\"\n"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("costfluent_workspace.w", plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("costfluent_workspace.w", "anomalies_exclude_marketplace", "false"),
					resource.TestCheckResourceAttr("costfluent_workspace.w", "anomaly_notification_threshold", "250"),
					func(*terraform.State) error {
						update := api.LastRequest(http.MethodPut, "/v1/workspaces/"+workspaceOnlyID(t, api))
						if len(update.Body) != 2 || update.Body["anomaliesExcludeMarketplace"] != false ||
							update.Body["anomalyNotificationThreshold"] != "250" {
							return fmt.Errorf("update body = %s, want the marketplace flag and the threshold only", update.Raw)
						}
						return nil
					},
				),
			},
			{
				Config: workspaceConfig(api, "Platform",
					"  anomalies_exclude_marketplace = false\n  anomaly_notification_threshold = \"250\"\n"),
				PlanOnly: true,
			},
		},
	})
}

func TestWorkspaceCapabilityRefusalNamesTheCapability(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	fakeWorkspaces(api)
	workspaces := func() string { return "/v1/workspaces" }
	workspace := func() string { return "/v1/workspaces/" + workspaceOnlyID(t, api) }

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{
				PreConfig:   refuseNext(api, http.MethodPost, workspaces, costfluent.CapabilityCreateWorkspace),
				Config:      workspaceConfig(api, "Finance", ""),
				ExpectError: lacksCapability("Failed to create workspace", costfluent.CapabilityCreateWorkspace),
			},
			{Config: workspaceConfig(api, "Finance", "")},
			{
				PreConfig:   refuseNext(api, http.MethodPut, workspace, costfluent.CapabilityUpdateWorkspace),
				Config:      workspaceConfig(api, "Finance EU", ""),
				ExpectError: lacksCapability("Failed to update workspace", costfluent.CapabilityUpdateWorkspace),
			},
			{
				PreConfig:   refuseNext(api, http.MethodDelete, workspace, costfluent.CapabilityDeleteWorkspace),
				Config:      workspaceConfig(api, "Finance", ""),
				Destroy:     true,
				ExpectError: lacksCapability("Failed to delete workspace", costfluent.CapabilityDeleteWorkspace),
			},
		},
		CheckDestroy: func(*terraform.State) error {
			if ids := api.IDs("/v1/workspaces"); len(ids) != 0 {
				return fmt.Errorf("workspaces left after destroy: %v", ids)
			}
			return nil
		},
	})
}

// A workspace records on the 16th. A configuration that names another day is applied as the
// create's settings update, leaving it out later sends 16 alone, and the next plan is empty.
func TestWorkspaceRecordDayIsAppliedAndChangedInPlace(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	fakeWorkspaces(api)
	lastUpdate := func() fakeapi.Request {
		return api.LastRequest(http.MethodPut, "/v1/workspaces/"+workspaceOnlyID(t, api))
	}

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{
				Config: workspaceConfig(api, "Platform", "  record_day = 3\n"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("costfluent_workspace.w", "record_day", "3"),
					func(*terraform.State) error {
						create := api.LastRequest(http.MethodPost, "/v1/workspaces")
						if _, sent := create.Body["recordDay"]; sent {
							return fmt.Errorf("create body = %s, want the day left to the settings update", create.Raw)
						}
						if update := lastUpdate(); len(update.Body) != 1 || update.Body["recordDay"] != float64(3) {
							return fmt.Errorf("settings body = %s, want recordDay 3 only", update.Raw)
						}
						return nil
					},
				),
			},
			{
				Config: workspaceConfig(api, "Platform", ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("costfluent_workspace.w", plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("costfluent_workspace.w", "record_day", "16"),
					func(*terraform.State) error {
						if update := lastUpdate(); len(update.Body) != 1 || update.Body["recordDay"] != float64(16) {
							return fmt.Errorf("update body = %s, want recordDay 16 only", update.Raw)
						}
						return nil
					},
				),
			},
			{
				Config:   workspaceConfig(api, "Platform", ""),
				PlanOnly: true,
			},
		},
	})
}

// A day the API refuses is refused at plan, before any request.
func TestWorkspaceRecordDayOutsideOneToTwentyEightIsRefusedAtPlan(t *testing.T) {
	t.Parallel()
	for _, day := range []string{"0", "29"} {
		api := fakeapi.New(t)
		fakeWorkspaces(api)
		resource.UnitTest(t, resource.TestCase{
			ProtoV6ProviderFactories: factories,
			Steps: []resource.TestStep{{
				Config:      workspaceConfig(api, "Platform", "  record_day = "+day+"\n"),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`record_day value must be between 1 and 28`),
			}},
		})
	}
}

// The defaults' amount is sent alone when configured, read back with the amortize it implies and
// planning no drift; naming amortize beside it is refused at plan.
func TestWorkspaceReportDefaultsAmountIsSentAndReadBack(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	fakeWorkspaces(api)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{
				Config:      workspaceConfig(api, "Platform", "  report_defaults = { amount = \"list\", amortize = false }\n"),
				ExpectError: regexp.MustCompile(`Invalid Attribute Combination`),
			},
			{
				Config: workspaceConfig(api, "Platform", "  report_defaults = { amount = \"contracted\" }\n"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("costfluent_workspace.w", "report_defaults.amount", "contracted"),
					resource.TestCheckResourceAttr("costfluent_workspace.w", "report_defaults.amortize", "false"),
					func(*terraform.State) error {
						update := api.LastRequest(http.MethodPut, "/v1/workspaces/"+workspaceOnlyID(t, api))
						sent, ok := update.Body["reportDefaults"].(map[string]any)
						if !ok || len(sent) != 1 || sent["amount"] != "contracted" {
							return fmt.Errorf("update body = %s, want reportDefaults amount only", update.Raw)
						}
						return nil
					},
				),
			},
			{
				Config:   workspaceConfig(api, "Platform", "  report_defaults = { amount = \"contracted\" }\n"),
				PlanOnly: true,
			},
		},
	})
}

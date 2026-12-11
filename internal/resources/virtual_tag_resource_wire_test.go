package resources_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/costfluent/terraform-provider-costfluent/internal/fakeapi"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const (
	virtualTagQuery  = "costs.service = 'Amazon EC2'"
	virtualTagStored = `[{"field":"ServiceName","operator":"In","values":["Amazon EC2"]}]`
)

// virtualTagStoredFilter is how the API stores a rule filter: the CQL it was sent as, as its JSON
// document.
func virtualTagStoredFilter(filter any) any {
	if filter == virtualTagQuery {
		return virtualTagStored
	}
	return filter
}

// virtualTagStoredValueMap is how the API stores a value map (VirtualTagValueMapping.TryCreate): each
// spelling lowercased, and one of two that then match within an entry dropped.
func virtualTagStoredValueMap(valueMap any) []any {
	out := []any{}
	list, _ := valueMap.([]any)
	for _, e := range list {
		entry, _ := e.(map[string]any)
		spellings := []any{}
		raw, _ := entry["spellings"].([]any)
		for _, s := range raw {
			spelling, _ := s.(string)
			if lowered := strings.ToLower(spelling); !slices.Contains(spellings, any(lowered)) {
				spellings = append(spellings, lowered)
			}
		}
		out = append(out, map[string]any{"spellings": spellings, "value": entry["value"]})
	}
	return out
}

func virtualTagStoredRules(rules any) []any {
	out := []any{}
	list, _ := rules.([]any)
	for _, r := range list {
		rule, _ := r.(map[string]any)
		out = append(out, map[string]any{"value": rule["value"], "filter": virtualTagStoredFilter(rule["filter"])})
	}
	return out
}

// virtualTagFake serves /v1/virtual-tags with the VirtualTagCreatedResponse and VirtualTagResponse
// shapes, an update answering the tag as stored as PATCH does, and the translate operation the
// provider uses to tell whether a configured CQL filter means the stored JSON.
func virtualTagFake(api *fakeapi.Server) {
	api.Collection("/v1/virtual-tags", fakeapi.Collection{
		IDPrefix:              "vtag_",
		Versioned:             true,
		Scope:                 fakeapi.WorkspaceScoped,
		UpdateWorkspaceInBody: true,
		UpdateMethod:          http.MethodPatch,
		Create: func(body map[string]any) map[string]any {
			obj := map[string]any{
				"key":              body["key"],
				"collapsedTagKeys": body["collapsedTagKeys"],
				"rules":            virtualTagStoredRules(body["rules"]),
				"valueMap":         virtualTagStoredValueMap(body["valueMap"]),
				"createdAt":        "2026-10-05T07:00:00Z",
			}
			for _, k := range []string{"description", "defaultValue"} {
				if v, ok := body[k]; ok {
					obj[k] = v
				}
			}
			return obj
		},
		Created: func(obj map[string]any) fakeapi.Response {
			return fakeapi.JSON(map[string]any{"id": obj["id"], "key": obj["key"]})
		},
		Apply: func(obj, body map[string]any) {
			for _, k := range []string{"key", "collapsedTagKeys"} {
				if v, ok := body[k]; ok {
					obj[k] = v
				}
			}
			for k, clear := range map[string]string{"description": "clearDescription", "defaultValue": "clearDefaultValue"} {
				if body[clear] == true {
					delete(obj, k)
				}
				if v, ok := body[k]; ok && v == "" {
					delete(obj, k)
				} else if ok {
					obj[k] = v
				}
			}
			if v, ok := body["rules"]; ok {
				obj["rules"] = virtualTagStoredRules(v)
			}
			if v, ok := body["valueMap"]; ok {
				obj["valueMap"] = virtualTagStoredValueMap(v)
			}
			obj["updatedAt"] = "2026-10-06T07:00:00Z"
		},
	})
	api.Handle("GET /v1/cost-filters/translate", func(r fakeapi.Request) fakeapi.Response {
		if r.Query.Get("filter") != virtualTagQuery {
			return fakeapi.Problem(http.StatusBadRequest, "CostFilter.Invalid", "The filter does not parse")
		}
		return fakeapi.JSON(map[string]any{"filter": virtualTagStored, "query": virtualTagQuery})
	})
}

func virtualTagConfig(api *fakeapi.Server, extra string) string {
	return api.ProviderBlock() + fmt.Sprintf(`
resource "costfluent_virtual_tag" "t" {
  workspace_id       = %q
  key                = "team"
  collapsed_tag_keys = ["team", "Team"]
%s
  rule {
    value  = "compute"
    filter = %q
  }
}
`, testWorkspace, extra, virtualTagQuery)
}

func virtualTagOnlyID(t *testing.T, api *fakeapi.Server) string {
	t.Helper()
	ids := api.IDs("/v1/virtual-tags")
	if len(ids) != 1 {
		t.Fatalf("virtual tags = %v, want one", ids)
	}
	return ids[0]
}

func TestVirtualTagLifecycleSendsTheContractShape(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	virtualTagFake(api)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{
				Config: virtualTagConfig(api, "  default_value = \"unassigned\"\n  description = \"Owning team\""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("costfluent_virtual_tag.t", "description", "Owning team"),
					resource.TestCheckResourceAttr("costfluent_virtual_tag.t", "key", "team"),
					resource.TestCheckResourceAttr("costfluent_virtual_tag.t", "default_value", "unassigned"),
					resource.TestCheckResourceAttr("costfluent_virtual_tag.t", "collapsed_tag_keys.#", "2"),
					resource.TestCheckResourceAttr("costfluent_virtual_tag.t", "collapsed_tag_keys.1", "Team"),
					resource.TestCheckResourceAttr("costfluent_virtual_tag.t", "rule.0.value", "compute"),
					// The API stores the JSON; the configured CQL means the same, so it stays.
					resource.TestCheckResourceAttr("costfluent_virtual_tag.t", "rule.0.filter", virtualTagQuery),
					resource.TestCheckResourceAttr("costfluent_virtual_tag.t", "created_at", "2026-10-05T07:00:00Z"),
					resource.TestCheckNoResourceAttr("costfluent_virtual_tag.t", "updated_at"),
					resource.TestMatchResourceAttr("costfluent_virtual_tag.t", "id", regexp.MustCompile(`^vtag_.{22}$`)),
					func(*terraform.State) error {
						create := api.LastRequest(http.MethodPost, "/v1/virtual-tags")
						var body struct {
							WorkspaceID      string              `json:"workspaceId"`
							Key              string              `json:"key"`
							Description      string              `json:"description"`
							DefaultValue     string              `json:"defaultValue"`
							CollapsedTagKeys []string            `json:"collapsedTagKeys"`
							Rules            []map[string]string `json:"rules"`
						}
						if err := json.Unmarshal(create.Raw, &body); err != nil {
							return err
						}
						if body.WorkspaceID != testWorkspace || body.Key != "team" || body.DefaultValue != "unassigned" ||
							body.Description != "Owning team" ||
							fmt.Sprint(body.CollapsedTagKeys) != "[team Team]" || len(body.Rules) != 1 ||
							body.Rules[0]["value"] != "compute" || body.Rules[0]["filter"] != virtualTagQuery {
							return fmt.Errorf("create body = %s", create.Raw)
						}
						read := api.LastRequest(http.MethodGet, "/v1/virtual-tags/"+virtualTagOnlyID(t, api))
						if read.Query.Get("workspaceId") != testWorkspace {
							return fmt.Errorf("read query = %v", read.Query)
						}
						return nil
					},
				),
			},
			{
				// Removing default_value and description sends their clear flags.
				Config: virtualTagConfig(api, ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr("costfluent_virtual_tag.t", "default_value"),
					resource.TestCheckNoResourceAttr("costfluent_virtual_tag.t", "description"),
					resource.TestCheckResourceAttr("costfluent_virtual_tag.t", "updated_at", "2026-10-06T07:00:00Z"),
					func(*terraform.State) error {
						update := api.LastRequest(http.MethodPatch, "/v1/virtual-tags/"+virtualTagOnlyID(t, api))
						if update.Body["workspaceId"] != testWorkspace || update.Body["key"] != "team" ||
							update.Body["clearDefaultValue"] != true || update.Body["clearDescription"] != true {
							return fmt.Errorf("update body = %s", update.Raw)
						}
						for _, absent := range []string{"defaultValue", "description"} {
							if _, sent := update.Body[absent]; sent {
								return fmt.Errorf("update sent %s beside its clear flag: %s", absent, update.Raw)
							}
						}
						// The update replaces the rules and collapsed keys whole.
						if rules, _ := update.Body["rules"].([]any); len(rules) != 1 {
							return fmt.Errorf("update rules = %s", update.Raw)
						}
						if keys, _ := update.Body["collapsedTagKeys"].([]any); len(keys) != 2 {
							return fmt.Errorf("update collapsedTagKeys = %s", update.Raw)
						}
						return nil
					},
				),
			},
			{
				ResourceName:      "costfluent_virtual_tag.t",
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: func(*terraform.State) (string, error) {
					return testWorkspace + ":" + virtualTagOnlyID(t, api), nil
				},
				// An import has no configured CQL to keep, so it reads the filter as the stored JSON.
				ImportStateVerifyIgnore: []string{"rule.0.filter"},
				ImportStateCheck: func(states []*terraform.InstanceState) error {
					if got := states[0].Attributes["rule.0.filter"]; got != virtualTagStored {
						return fmt.Errorf("imported filter = %q, want the stored JSON", got)
					}
					return nil
				},
			},
		},
		CheckDestroy: func(*terraform.State) error {
			if ids := api.IDs("/v1/virtual-tags"); len(ids) != 0 {
				return fmt.Errorf("virtual tags left after destroy: %v", ids)
			}
			return nil
		},
	})
}

// A value map is sent as configured; the API lowercases its spellings, which plans no change, and
// removing the block sends an empty map, which clears the stored one.
func TestVirtualTagValueMapIsSentKeptAsConfiguredAndCleared(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	virtualTagFake(api)
	mapped := virtualTagConfig(api, `  value_map {
    spellings = ["Prod", "prd"]
    value     = "production"
  }`)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{
				Config: mapped,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("costfluent_virtual_tag.t", "value_map.#", "1"),
					resource.TestCheckResourceAttr("costfluent_virtual_tag.t", "value_map.0.spellings.0", "Prod"),
					resource.TestCheckResourceAttr("costfluent_virtual_tag.t", "value_map.0.spellings.1", "prd"),
					resource.TestCheckResourceAttr("costfluent_virtual_tag.t", "value_map.0.value", "production"),
					func(*terraform.State) error {
						create := api.LastRequest(http.MethodPost, "/v1/virtual-tags")
						entries, _ := create.Body["valueMap"].([]any)
						if len(entries) != 1 || fmt.Sprint(entries[0]) != "map[spellings:[Prod prd] value:production]" {
							return fmt.Errorf("create valueMap = %s", create.Raw)
						}
						stored, _ := api.Get("/v1/virtual-tags", virtualTagOnlyID(t, api))
						if fmt.Sprint(stored["valueMap"]) != "[map[spellings:[prod prd] value:production]]" {
							return fmt.Errorf("stored valueMap = %v, want the spellings lowercased", stored["valueMap"])
						}
						return nil
					},
				),
			},
			{Config: mapped, PlanOnly: true},
			{
				Config: virtualTagConfig(api, ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("costfluent_virtual_tag.t", "value_map.#", "0"),
					func(*terraform.State) error {
						update := api.LastRequest(http.MethodPatch, "/v1/virtual-tags/"+virtualTagOnlyID(t, api))
						if v, sent := update.Body["valueMap"]; !sent || fmt.Sprint(v) != "[]" {
							return fmt.Errorf("update valueMap = %s, want []", update.Raw)
						}
						return nil
					},
				),
			},
		},
	})
}

// A virtual tag may read provider tag keys alone, with no rule block. The plan looks for a CQL
// filter among the rules, and a null rule list must read as none rather than as a filter.
func TestVirtualTagWithoutRulesApplies(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	virtualTagFake(api)
	config := api.ProviderBlock() + fmt.Sprintf(`
resource "costfluent_virtual_tag" "t" {
  workspace_id       = %q
  key                = "environment"
  collapsed_tag_keys = ["env", "Env"]
}
`, testWorkspace)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("costfluent_virtual_tag.t", "rule.#", "0"),
					resource.TestCheckResourceAttr("costfluent_virtual_tag.t", "collapsed_tag_keys.#", "2"),
				),
			},
			{Config: config, PlanOnly: true},
		},
	})
}

// A rule may read another virtual tag one level deep: the filter names the read tag's id as its
// tagKey, is sent as configured, and reads back with nothing to plan.
func TestVirtualTagRuleReadingAnotherTagIsSentAndPlansNothing(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	virtualTagFake(api)
	config := api.ProviderBlock() + fmt.Sprintf(`
resource "costfluent_virtual_tag" "environment" {
  workspace_id       = %[1]q
  key                = "environment"
  collapsed_tag_keys = ["env"]
}

resource "costfluent_virtual_tag" "tier" {
  workspace_id = %[1]q
  key          = "tier"

  rule {
    value = "critical"
    filter = jsonencode([{
      field = "VirtualTag", operator = "In", values = ["production"], tagKey = costfluent_virtual_tag.environment.id
    }])
  }
}
`, testWorkspace)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: func(st *terraform.State) error {
					environment := st.RootModule().Resources["costfluent_virtual_tag.environment"].Primary.ID
					create := api.LastRequest(http.MethodPost, "/v1/virtual-tags")
					rules, _ := create.Body["rules"].([]any)
					want := fmt.Sprintf(`[{"field":"VirtualTag","operator":"In","tagKey":%q,"values":["production"]}]`, environment)
					if len(rules) != 1 || rules[0].(map[string]any)["filter"] != want {
						return fmt.Errorf("tier's create = %s, want its rule's filter %s", create.Raw, want)
					}
					return nil
				},
			},
			{Config: config, PlanOnly: true},
		},
	})
}

// The API keeps one of two spellings that match without case, so a value map listing both could only
// fail its apply as an inconsistent result, or be refused there; the plan refuses it instead.
func TestVirtualTagRefusesASpellingTwiceAtPlan(t *testing.T) {
	t.Parallel()
	for name, valueMap := range map[string]string{
		"case only, one entry": `  value_map {
    spellings = ["Prod", "prod"]
    value     = "production"
  }`,
		"case only, two entries": `  value_map {
    spellings = ["prd", "PROD"]
    value     = "production"
  }
  value_map {
    spellings = ["Prod"]
    value     = "prod"
  }`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			api := fakeapi.New(t)
			virtualTagFake(api)

			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: factories,
				Steps: []resource.TestStep{
					{
						Config:      virtualTagConfig(api, valueMap),
						PlanOnly:    true,
						ExpectError: regexp.MustCompile(`Duplicate spelling(.|\n)*are\s+one\s+spelling`),
					},
				},
			})
			if sent := api.Requests("", ""); len(sent) != 0 {
				t.Fatalf("plan sent %s %s, want no request", sent[0].Method, sent[0].Path)
			}
		})
	}
}

func TestVirtualTagDeletedOutsideTerraformIsRecreated(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	virtualTagFake(api)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{Config: virtualTagConfig(api, "")},
			{
				PreConfig:          func() { api.Remove("/v1/virtual-tags", virtualTagOnlyID(t, api)) },
				Config:             virtualTagConfig(api, ""),
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
		},
	})
}

// A rule filter edited outside Terraform no longer means the configured CQL, so the plan shows it.
func TestVirtualTagRuleFilterChangedOutsideTerraformPlansAnUpdate(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	virtualTagFake(api)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{Config: virtualTagConfig(api, "")},
			{
				PreConfig: func() {
					api.Update("/v1/virtual-tags", virtualTagOnlyID(t, api), func(obj map[string]any) {
						obj["rules"] = []any{map[string]any{"value": "compute",
							"filter": `[{"field":"ServiceName","operator":"In","values":["Amazon RDS"]}]`}}
					})
				},
				Config:             virtualTagConfig(api, ""),
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
			// Applied, so the destroy after the test, which does not refresh, deletes the version the
			// edit left rather than being refused for it.
			{Config: virtualTagConfig(api, "")},
		},
	})
}

func TestVirtualTagFilterTranslationFailureSurfacesTheAPIError(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	virtualTagFake(api)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{Config: virtualTagConfig(api, "")},
			{
				PreConfig: func() {
					api.FailNext(http.MethodGet, "/v1/cost-filters/translate",
						fakeapi.Problem(http.StatusBadRequest, "CostFilter.Invalid", "Unknown field costs.servce"))
				},
				Config:      virtualTagConfig(api, ""),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`Failed to compare a virtual tag rule filter(.|\n)*Unknown field costs.servce`),
			},
		},
	})
}

func TestVirtualTagCreateFailureSurfacesTheAPIError(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	virtualTagFake(api)
	api.FailNext(http.MethodPost, "/v1/virtual-tags",
		fakeapi.Problem(http.StatusConflict, "VirtualTag.Duplicate", "A virtual tag with key team already exists"))

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{
				Config:      virtualTagConfig(api, ""),
				ExpectError: regexp.MustCompile(`Failed to create virtual tag(.|\n)*A virtual tag with key team already exists`),
			},
		},
	})
}

func TestVirtualTagCreateWhoseReadFailsIsTainted(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	virtualTagFake(api)
	createWhoseReadFailsIsTainted(t, api, "/v1/virtual-tags", "vtag_", "costfluent_virtual_tag.t",
		virtualTagConfig(api, ""), "Failed to create virtual tag")
}

func TestVirtualTagCreateWhoseFilterTranslationFailsIsTainted(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	virtualTagFake(api)
	createWhoseFilterTranslationFailsIsTainted(t, api, "/v1/virtual-tags", "vtag_", "costfluent_virtual_tag.t",
		virtualTagConfig(api, ""), "Failed to compare a virtual tag rule filter")
}

// The API stores a blank description as none and refuses one over 1,000 characters, counted in UTF-16
// code units, so a plan that let either through would save the tag and then fail the apply as an
// inconsistent result, or fail it on the API's refusal. Both are refused at plan, before any request.
func TestVirtualTagRefusesABlankOrOverlongDescriptionAtPlan(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, description, want string
	}{
		{"empty", "", `must\s+not\s+be\s+blank`},
		{"spaces", "  ", `must\s+not\s+be\s+blank`},
		{"tab and newline", "\t\n", `must\s+not\s+be\s+blank`},
		{"no-break space", " ", `must\s+not\s+be\s+blank`},
		{"ideographic space", "　", `must\s+not\s+be\s+blank`},
		{"vertical tab", "\v", `must\s+not\s+be\s+blank`},
		{"next line", "\u0085", `must\s+not\s+be\s+blank`},
		{"line separator", "\u2028", `must\s+not\s+be\s+blank`},
		{"over the limit", strings.Repeat("x", 1001), `must\s+be\s+1\s+to\s+1000\s+characters\s+\(UTF-16\s+code\s+units\),\s+got:\s+1001`},
		{"astral letters over the limit", strings.Repeat("😀", 501), `must\s+be\s+1\s+to\s+1000\s+characters\s+\(UTF-16\s+code\s+units\),\s+got:\s+1002`},
		{"one astral letter over the limit", strings.Repeat("a", 999) + "😀", `must\s+be\s+1\s+to\s+1000\s+characters\s+\(UTF-16\s+code\s+units\),\s+got:\s+1001`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			api := fakeapi.New(t)
			virtualTagFake(api)
			// HCL has no \v escape, which %q writes for a vertical tab; \u000b is the escape HCL reads.
			quoted := strings.ReplaceAll(fmt.Sprintf("%q", tc.description), `\v`, `\u000b`)

			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: factories,
				Steps: []resource.TestStep{
					{
						Config:      virtualTagConfig(api, "  description = "+quoted+"\n"),
						PlanOnly:    true,
						ExpectError: regexp.MustCompile(`Attribute\s+description\s+` + tc.want),
					},
				},
			})
			if sent := api.Requests("", ""); len(sent) != 0 {
				t.Fatalf("plan sent %s %s, want no request", sent[0].Method, sent[0].Path)
			}
		})
	}
}

// A description the API stores as written plans clean: one at the limit in UTF-16 code units, where a
// two-byte letter counts one and a letter outside the Basic Multilingual Plane two, and one with
// surrounding spaces, which the API keeps.
func TestVirtualTagAcceptsTheDescriptionsTheAPIStores(t *testing.T) {
	t.Parallel()
	for name, description := range map[string]string{
		"ASCII at the limit":                   strings.Repeat("x", 1000),
		"two-byte letters at the limit":        strings.Repeat("é", 1000),
		"one astral letter reaching the limit": strings.Repeat("a", 998) + "😀",
		"surrounding spaces":                   " Owning team ",
		"one character":                        "x",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			api := fakeapi.New(t)
			virtualTagFake(api)

			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: factories,
				Steps: []resource.TestStep{
					{
						Config: virtualTagConfig(api, fmt.Sprintf("  description = %q\n", description)),
						Check:  resource.TestCheckResourceAttr("costfluent_virtual_tag.t", "description", description),
					},
				},
			})
		})
	}
}

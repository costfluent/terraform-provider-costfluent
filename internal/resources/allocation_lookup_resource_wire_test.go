package resources_test

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/costfluent/terraform-provider-costfluent/internal/fakeapi"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const (
	allocationLookupAWSQuery  = "costs.provider = 'aws'"
	allocationLookupAWSStored = `[{"field":"Provider","operator":"In","values":["aws"]}]`
)

// allocationLookupApply stores what a create or an update sends as the API answers it: the name
// and column names trimmed, the CQL filter as its JSON document, and the entries and patterns only
// when the request carries them.
func allocationLookupApply(obj, body map[string]any) {
	for _, k := range []string{"keyField", "keyTagKey"} {
		obj[k] = body[k]
	}
	obj["name"] = strings.TrimSpace(body["name"].(string))
	columns := []any{}
	for _, c := range body["columns"].([]any) {
		column := maps.Clone(c.(map[string]any))
		column["name"] = strings.TrimSpace(column["name"].(string))
		columns = append(columns, column)
	}
	obj["columns"] = columns
	switch filter, _ := body["filter"].(string); filter {
	case "":
		delete(obj, "filter")
	case allocationLookupAWSQuery:
		obj["filter"] = allocationLookupAWSStored
	default:
		obj["filter"] = filter
	}
	if entries, sent := body["entries"]; sent && entries != nil {
		obj["entries"] = entries
	}
	if _, ok := obj["entries"]; !ok {
		obj["entries"] = []any{}
	}
	obj["entryCount"] = len(obj["entries"].([]any))
	if patterns, sent := body["patterns"]; sent && patterns != nil {
		obj["patterns"] = patterns
	}
	if _, ok := obj["patterns"]; !ok {
		obj["patterns"] = []any{}
	}
}

// allocationLookupFake serves /v1/allocation/lookups with the AllocationLookupResponse shape and
// the translate operation the provider uses to tell whether a configured CQL filter means the
// stored JSON.
func allocationLookupFake(api *fakeapi.Server) {
	api.Collection("/v1/allocation/lookups", fakeapi.Collection{
		IDPrefix:  "alk_",
		Versioned: true,
		Scope:     fakeapi.WorkspaceScoped,
		Create: func(body map[string]any) map[string]any {
			obj := map[string]any{"createdAt": "2026-12-10T12:00:00Z"}
			allocationLookupApply(obj, body)
			return obj
		},
		Apply: func(obj, body map[string]any) {
			allocationLookupApply(obj, body)
			obj["updatedAt"] = "2026-12-11T12:00:00Z"
		},
	})
	api.Handle("GET /v1/cost-filters/translate", func(r fakeapi.Request) fakeapi.Response {
		if r.Query.Get("filter") != allocationLookupAWSQuery {
			return fakeapi.Problem(http.StatusBadRequest, "CostFilter.Invalid", "The filter does not parse")
		}
		return fakeapi.JSON(map[string]any{"filter": allocationLookupAWSStored, "query": allocationLookupAWSQuery})
	})
}

const allocationLookupDatedEntries = `  entries = [
    { key = "Amazon EC2", values = ["platform", "CC-100"], valid_until = "2026-11-01" },
    { key = "Amazon EC2", values = ["data", "CC-300"], valid_from = "2026-11-01" },
  ]
`

const allocationLookupPatterns = `  patterns = [
    { pattern = "(?i)^amazon rds", values = ["data", "CC-300"], valid_until = "2026-11-01" },
    { pattern = "^Amazon", values = ["platform", "CC-100"] },
  ]
`

func allocationLookupConfig(api *fakeapi.Server, name, extra string) string {
	return api.ProviderBlock() + fmt.Sprintf(`
resource "costfluent_allocation_lookup" "l" {
  workspace_id = %q
  name         = %q
  key_field    = "ServiceName"
  filter       = %q
  columns = [
    { name = "team", default_value = "unowned", prefer_tag_key = "team" },
    { name = "cost_centre", default_value = "none" },
  ]
%s}
`, testWorkspace, name, allocationLookupAWSQuery, extra)
}

func allocationLookupOnlyID(t *testing.T, api *fakeapi.Server) string {
	t.Helper()
	ids := api.IDs("/v1/allocation/lookups")
	if len(ids) != 1 {
		t.Fatalf("allocation lookups = %v, want one", ids)
	}
	return ids[0]
}

func TestAllocationLookupLifecycleSendsTheContractShape(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	allocationLookupFake(api)
	const r = "costfluent_allocation_lookup.l"

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{
				// The API answers with the filter's JSON document; the configured CQL means the same, so
				// state keeps it and the refresh plan the step runs after apply stays empty.
				Config: allocationLookupConfig(api, "Owners", allocationLookupDatedEntries),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestMatchResourceAttr(r, "id", regexp.MustCompile(`^alk_.{22}$`)),
					resource.TestCheckResourceAttr(r, "filter", allocationLookupAWSQuery),
					resource.TestCheckResourceAttr(r, "columns.0.prefer_tag_key", "team"),
					resource.TestCheckNoResourceAttr(r, "columns.1.prefer_tag_key"),
					resource.TestCheckResourceAttr(r, "entries.#", "2"),
					resource.TestCheckResourceAttr(r, "entries.0.valid_until", "2026-11-01"),
					resource.TestCheckNoResourceAttr(r, "entries.0.valid_from"),
					resource.TestCheckResourceAttr(r, "entries.1.values.0", "data"),
					resource.TestCheckResourceAttr(r, "entry_count", "2"),
					resource.TestCheckResourceAttr(r, "created_at", "2026-12-10T12:00:00Z"),
					resource.TestCheckNoResourceAttr(r, "updated_at"),
					func(*terraform.State) error {
						create := api.LastRequest(http.MethodPost, "/v1/allocation/lookups")
						if create.Body["workspaceId"] != testWorkspace || create.Body["name"] != "Owners" ||
							create.Body["keyField"] != "ServiceName" || create.Body["filter"] != allocationLookupAWSQuery {
							return fmt.Errorf("create body = %s", create.Raw)
						}
						if _, sent := create.Body["keyTagKey"]; sent {
							return fmt.Errorf("create sent an unset keyTagKey: %s", create.Raw)
						}
						var body struct {
							Columns []map[string]any `json:"columns"`
							Entries []map[string]any `json:"entries"`
						}
						if err := json.Unmarshal(create.Raw, &body); err != nil {
							return err
						}
						if len(body.Columns) != 2 || body.Columns[0]["preferTagKey"] != "team" || body.Columns[1]["preferTagKey"] != nil {
							return fmt.Errorf("create columns = %v", body.Columns)
						}
						if len(body.Entries) != 2 || body.Entries[0]["validUntil"] != "2026-11-01" || body.Entries[1]["validFrom"] != "2026-11-01" {
							return fmt.Errorf("create entries = %v", body.Entries)
						}
						return nil
					},
				),
			},
			{
				// Leaving the entries out of the configuration leaves them out of the update, which keeps them.
				Config: allocationLookupConfig(api, "Service owners", ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(r, "name", "Service owners"),
					resource.TestCheckNoResourceAttr(r, "entries.#"),
					resource.TestCheckResourceAttr(r, "entry_count", "2"),
					resource.TestCheckResourceAttr(r, "updated_at", "2026-12-11T12:00:00Z"),
					func(*terraform.State) error {
						update := api.LastRequest(http.MethodPut, "/v1/allocation/lookups/"+allocationLookupOnlyID(t, api))
						if update.Query.Get("workspaceId") != testWorkspace || update.Body["name"] != "Service owners" {
							return fmt.Errorf("update = %v %s", update.Query, update.Raw)
						}
						if _, sent := update.Body["entries"]; sent {
							return fmt.Errorf("update sent entries the configuration leaves out: %s", update.Raw)
						}
						return nil
					},
				),
			},
			{
				// Entries changed outside Terraform stay out of a plan that does not manage them.
				PreConfig: func() {
					api.Update("/v1/allocation/lookups", allocationLookupOnlyID(t, api), func(obj map[string]any) {
						obj["entries"] = []any{map[string]any{"key": "Amazon S3", "values": []any{"data", "CC-300"}}}
						obj["entryCount"] = 1
					})
				},
				Config:             allocationLookupConfig(api, "Service owners", ""),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				// An empty list removes every entry.
				Config: allocationLookupConfig(api, "Service owners", "  entries = []\n"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(r, "entries.#", "0"),
					resource.TestCheckResourceAttr(r, "entry_count", "0"),
					func(*terraform.State) error {
						update := api.LastRequest(http.MethodPut, "/v1/allocation/lookups/"+allocationLookupOnlyID(t, api))
						if entries, ok := update.Body["entries"].([]any); !ok || len(entries) != 0 {
							return fmt.Errorf("update entries = %s", update.Raw)
						}
						return nil
					},
				),
			},
			{
				ResourceName:      r,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: func(*terraform.State) (string, error) {
					return testWorkspace + ":" + allocationLookupOnlyID(t, api), nil
				},
				// An import has no configured CQL to keep, so it reads the filter as the stored JSON.
				ImportStateVerifyIgnore: []string{"filter"},
				ImportStateCheck: func(states []*terraform.InstanceState) error {
					if got := states[0].Attributes["filter"]; got != allocationLookupAWSStored {
						return fmt.Errorf("imported filter = %q, want the stored JSON", got)
					}
					return nil
				},
			},
			{
				ResourceName:  r,
				ImportState:   true,
				ImportStateId: "alk_0000000000000000000001",
				ExpectError:   regexp.MustCompile(`Unexpected import identifier`),
			},
		},
		CheckDestroy: func(*terraform.State) error {
			if ids := api.IDs("/v1/allocation/lookups"); len(ids) != 0 {
				return fmt.Errorf("allocation lookups left after destroy: %v", ids)
			}
			return nil
		},
	})
}

// Managed entries changed outside Terraform show as a change to put back.
func TestAllocationLookupManagedEntriesChangedOutsideTerraformArePlannedBack(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	allocationLookupFake(api)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{Config: allocationLookupConfig(api, "Owners", allocationLookupDatedEntries)},
			{
				PreConfig: func() {
					api.Update("/v1/allocation/lookups", allocationLookupOnlyID(t, api), func(obj map[string]any) {
						obj["entries"] = []any{map[string]any{"key": "Amazon S3", "values": []any{"data", "CC-300"}}}
						obj["entryCount"] = 1
					})
				},
				Config: allocationLookupConfig(api, "Owners", allocationLookupDatedEntries),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("costfluent_allocation_lookup.l", plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.TestCheckResourceAttr("costfluent_allocation_lookup.l", "entries.0.key", "Amazon EC2"),
			},
		},
	})
}

// A name and a column name the API trims, and an empty default value it keeps, plan no change
// after apply.
func TestAllocationLookupPaddedNamesAndAnEmptyDefaultPlanNoChange(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	allocationLookupFake(api)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{{
			Config: api.ProviderBlock() + fmt.Sprintf(`
resource "costfluent_allocation_lookup" "l" {
  workspace_id = %q
  name         = "  Owners\n"
  key_field    = "Tag"
  key_tag_key  = "environment"
  columns      = [{ name = " team ", default_value = "" }]
}
`, testWorkspace),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr("costfluent_allocation_lookup.l", "name", "  Owners\n"),
				resource.TestCheckResourceAttr("costfluent_allocation_lookup.l", "columns.0.name", " team "),
				resource.TestCheckResourceAttr("costfluent_allocation_lookup.l", "columns.0.default_value", ""),
			),
		}},
	})
	sent := api.Requests(http.MethodPost, "/v1/allocation/lookups")
	if len(sent) != 1 {
		t.Fatalf("sent %d creates, want one", len(sent))
	}
	if column := sent[0].Body["columns"].([]any)[0].(map[string]any); column["defaultValue"] != "" {
		t.Fatalf("defaultValue = %v, want the empty value configured", column["defaultValue"])
	}
}

// A tag key on a table not keyed on a tag, a tag table without its key, and an empty preferred
// tag key are refused at plan: the API would drop the first and the last, and refuse the second.
func TestAllocationLookupRefusesTagKeysTheAPIWouldNotStore(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	allocationLookupFake(api)

	config := func(keyed, preferred string) string {
		return api.ProviderBlock() + fmt.Sprintf(`
resource "costfluent_allocation_lookup" "l" {
  workspace_id = %q
  name         = "Owners"
%s
  columns      = [{ name = "team", default_value = "unowned"%s }]
}
`, testWorkspace, keyed, preferred)
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{
				Config:      config("  key_field = \"ServiceName\"\n  key_tag_key = \"environment\"", ""),
				ExpectError: regexp.MustCompile(`key_tag_key`),
			},
			{
				Config:      config("  key_field = \"Tag\"", ""),
				ExpectError: regexp.MustCompile(`key_tag_key`),
			},
			{
				Config:      config("  key_field = \"Tag\"\n  key_tag_key = \" \"", ""),
				ExpectError: regexp.MustCompile(`key_tag_key`),
			},
			{
				Config:      config("  key_field = \"ServiceName\"", ", prefer_tag_key = \"\""),
				ExpectError: regexp.MustCompile(`prefer_tag_key`),
			},
		},
	})
	if n := len(api.Requests(http.MethodPost, "/v1/allocation/lookups")); n != 0 {
		t.Fatalf("sent %d creates for a configuration the provider refuses", n)
	}
}

// The key field and the dates are checked before any request.
func TestAllocationLookupRefusesAnUnknownKeyFieldAndAMalformedDate(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	allocationLookupFake(api)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{
				Config: api.ProviderBlock() + fmt.Sprintf(`
resource "costfluent_allocation_lookup" "l" {
  workspace_id = %q
  name         = "Owners"
  key_field    = "ResourceName"
  columns      = [{ name = "team", default_value = "unowned" }]
}
`, testWorkspace),
				ExpectError: regexp.MustCompile(`key_field`),
			},
			{
				Config:      allocationLookupConfig(api, "Owners", "  entries = [{ key = \"Amazon EC2\", values = [\"a\", \"b\"], valid_from = \"01.11.2026\" }]\n"),
				ExpectError: regexp.MustCompile(`must be a date as YYYY-MM-DD`),
			},
		},
	})
	if n := len(api.Requests(http.MethodPost, "/v1/allocation/lookups")); n != 0 {
		t.Fatalf("sent %d creates for a configuration the provider refuses", n)
	}
}

// Patterns are sent and read in their order with their dates, and plan nothing once applied; a
// table's patterns changed outside Terraform are planned back; and leaving them out of the
// configuration clears them, whether Terraform or another writer set them.
func TestAllocationLookupPatternsAreOrderedAndAlwaysManaged(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	allocationLookupFake(api)
	const r = "costfluent_allocation_lookup.l"
	update := resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(r, plancheck.ResourceActionUpdate)}}
	setOutside := func() {
		api.Update("/v1/allocation/lookups", allocationLookupOnlyID(t, api), func(obj map[string]any) {
			obj["patterns"] = []any{map[string]any{"pattern": "S3$", "values": []any{"data", "CC-300"}}}
		})
	}
	clears := func(*terraform.State) error {
		sent := api.LastRequest(http.MethodPut, "/v1/allocation/lookups/"+allocationLookupOnlyID(t, api))
		if patterns, ok := sent.Body["patterns"].([]any); !ok || len(patterns) != 0 {
			return fmt.Errorf("update patterns = %s, want an empty list", sent.Raw)
		}
		return nil
	}

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{
				Config: allocationLookupConfig(api, "Owners", "  entries = []\n"+allocationLookupPatterns),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(r, "patterns.#", "2"),
					resource.TestCheckResourceAttr(r, "patterns.0.pattern", "(?i)^amazon rds"),
					resource.TestCheckResourceAttr(r, "patterns.0.valid_until", "2026-11-01"),
					resource.TestCheckNoResourceAttr(r, "patterns.0.valid_from"),
					resource.TestCheckResourceAttr(r, "patterns.1.values.1", "CC-100"),
					func(*terraform.State) error {
						create := api.LastRequest(http.MethodPost, "/v1/allocation/lookups")
						patterns, _ := create.Body["patterns"].([]any)
						if len(patterns) != 2 || patterns[0].(map[string]any)["pattern"] != "(?i)^amazon rds" ||
							patterns[0].(map[string]any)["validUntil"] != "2026-11-01" || patterns[1].(map[string]any)["pattern"] != "^Amazon" {
							return fmt.Errorf("create patterns = %s", create.Raw)
						}
						return nil
					},
				),
			},
			{
				ResourceName:      r,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: func(*terraform.State) (string, error) {
					return testWorkspace + ":" + allocationLookupOnlyID(t, api), nil
				},
				// An import has no configured CQL to keep, so it reads the filter as the stored JSON.
				ImportStateVerifyIgnore: []string{"filter"},
			},
			{
				PreConfig:        setOutside,
				Config:           allocationLookupConfig(api, "Owners", allocationLookupPatterns),
				ConfigPlanChecks: update,
				Check:            resource.TestCheckResourceAttr(r, "patterns.0.pattern", "(?i)^amazon rds"),
			},
			{
				Config:           allocationLookupConfig(api, "Owners", ""),
				ConfigPlanChecks: update,
				Check:            resource.ComposeAggregateTestCheckFunc(resource.TestCheckNoResourceAttr(r, "patterns.#"), clears),
			},
			{
				PreConfig:        setOutside,
				Config:           allocationLookupConfig(api, "Owners", ""),
				ConfigPlanChecks: update,
				Check:            resource.ComposeAggregateTestCheckFunc(resource.TestCheckNoResourceAttr(r, "patterns.#"), clears),
			},
			{
				// An empty list is the same table as none, kept as written.
				Config: allocationLookupConfig(api, "Owners", "  patterns = []\n"),
				Check:  resource.ComposeAggregateTestCheckFunc(resource.TestCheckResourceAttr(r, "patterns.#", "0"), clears),
			},
		},
	})
}

// An expression Go's regexp refuses, an empty one and one past the API's length are refused at
// plan; one only the API refuses fails the apply with the API's words, which name its position.
func TestAllocationLookupRefusesPatternsThatDoNotCompile(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	api.Handle("POST /v1/allocation/lookups", func(fakeapi.Request) fakeapi.Response {
		return fakeapi.Problem(http.StatusBadRequest, "validation_error", "Pattern 1 '^refused': the store refused it")
	})
	config := func(pattern string) string {
		return allocationLookupConfig(api, "Owners", fmt.Sprintf("  patterns = [{ pattern = %q, values = [\"data\", \"CC-300\"] }]\n", pattern))
	}

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{Config: config("(?<=a)b"), PlanOnly: true, ExpectError: regexp.MustCompile(`Invalid regular expression`)},
			{Config: config("a{2000}"), PlanOnly: true, ExpectError: regexp.MustCompile(`Invalid regular expression`)},
			{Config: config(""), PlanOnly: true, ExpectError: regexp.MustCompile(`1 to 256\s+characters`)},
			{Config: config(strings.Repeat("a", 257)), PlanOnly: true, ExpectError: regexp.MustCompile(`1 to 256\s+characters`)},
			{Config: config("^refused"), ExpectError: regexp.MustCompile(`Pattern 1 '\^refused'`)},
		},
	})
}

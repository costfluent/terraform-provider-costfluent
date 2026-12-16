package resources_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"regexp"
	"testing"

	"github.com/costfluent/terraform-provider-costfluent/internal/fakeapi"
	"github.com/costfluent/terraform-provider-costfluent/internal/provider"
	"github.com/costfluent/terraform-provider-costfluent/internal/resources"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// stubProviderAPI answers the provider endpoints with the key spelled as the Public API sends it.
func stubProviderAPI(t *testing.T, wireKey string) *httptest.Server {
	t.Helper()
	created := false
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/providers", func(w http.ResponseWriter, _ *http.Request) {
		created = true
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = fmt.Fprintf(w, `{"id":"prv_1","type":"cloud","key":%q,"displayName":"AWS prod"}`, wireKey)
	})
	mux.HandleFunc("GET /v1/providers/prv_1", func(w http.ResponseWriter, _ *http.Request) {
		if !created {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"id":"prv_1","type":"cloud","key":%q,"displayName":"AWS prod","status":"active",
			"syncFrequencyMinutes":1440,"enableAutomaticSyncing":true,"createdAt":"2026-10-04T00:00:00Z"}`, wireKey)
	})
	mux.HandleFunc("DELETE /v1/providers/prv_1", func(w http.ResponseWriter, _ *http.Request) {
		created = false
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("GET /v1/me", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprint(w, `{"organizationId":"org_1","tokenType":"organization","tokenName":"terraform",
			"capabilities":["manageProviders","viewProviders"]}`)
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		w.WriteHeader(http.StatusNotImplemented)
	})
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return server
}

func providerConfig(baseURL, key string) string {
	return fmt.Sprintf(`
provider "costfluent" {
  api_key  = "cf_org_test"
  base_url = %q
}

resource "costfluent_provider" "aws" {
  key         = %q
  display_name = "AWS prod"
  credentials = { role_arn = "arn:aws:iam::123456789012:role/CostfluentBillingRole" }
}
`, baseURL, key)
}

var factories = map[string]func() (tfprotov6.ProviderServer, error){
	"costfluent": func() (tfprotov6.ProviderServer, error) {
		server, err := providerserver.NewProtocol6WithError(provider.New("test")())()
		if err != nil {
			return nil, err
		}
		return taggingServer{server}, nil
	},
}

// The key a configuration writes is the key the API answers, so create, refresh and the next plan
// agree and a RequiresReplace attribute does not churn.
func TestProviderKeyAppliesCleanAgainstTheWireValue(t *testing.T) {
	t.Parallel()
	server := stubProviderAPI(t, "aws")

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{
				Config: providerConfig(server.URL, "aws"),
				Check:  resource.TestCheckResourceAttr("costfluent_provider.aws", "key", "aws"),
			},
			{
				Config:   providerConfig(server.URL, "aws"),
				PlanOnly: true,
			},
		},
	})
}

func TestProviderKeyOutsideTheContractIsRefusedAtPlan(t *testing.T) {
	t.Parallel()
	server := stubProviderAPI(t, "aws")

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{
				Config:      providerConfig(server.URL, "Aws"),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`value must be one of`),
			},
		},
	})
}

// A 404 the API answers with a code other than not_found, as for a path the deployed API does not
// serve when the provider is newer than it, says nothing about the object: a refresh that took it as
// gone would forget a provider that still exists, and a destroy would leave it running unmanaged.
func TestProviderOnARouteTheAPIDoesNotServeIsNeitherForgottenNorDeleted(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	fakeProviders(api)
	unserved := func(method string) func() {
		return func() {
			api.FailNext(method, "/v1/providers/"+providerOnlyID(t, api),
				fakeapi.Problem(http.StatusNotFound, "operation_not_found", "No operation matches this path"))
		}
	}
	config := providerLifecycleConfig(api, providerRoleArn, "")

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{Config: config},
			{
				PreConfig:   unserved(http.MethodGet),
				Config:      config,
				ExpectError: regexp.MustCompile(`Failed to read provider(.|\n)*No operation matches this path`),
			},
			// Still in state and on the API: the next plan is empty.
			{Config: config, PlanOnly: true},
			{
				PreConfig:   unserved(http.MethodDelete),
				Config:      api.ProviderBlock(),
				ExpectError: regexp.MustCompile(`Failed to delete provider(.|\n)*No operation matches this path`),
			},
			{Config: config, PlanOnly: true},
		},
	})
}

// providerSyncedBefore makes Costfluent sync the only provider just before the next request for
// method, as collection does on its schedule: it moves the status and the sync stamps, and with them
// the provider's version. It returns the version the sync leaves.
func providerSyncedBefore(t *testing.T, api *fakeapi.Server, method string) *string {
	t.Helper()
	id := providerOnlyID(t, api)
	var syncedTag string
	api.BeforeNext(method, "/v1/providers/"+id, func() {
		api.Update("/v1/providers", id, func(obj map[string]any) {
			obj["status"] = "error"
			obj["lastSyncAt"] = "2026-10-05T12:00:00Z"
			obj["lastSyncStatus"] = "error"
			obj["nextSyncAt"] = "2026-10-05T13:00:00Z"
			obj["updatedAt"] = "2026-10-05T12:00:00Z"
		})
		syncedTag = api.ETag("/v1/providers", id)
	})
	return &syncedTag
}

// A sync between Terraform's read and its write moves the provider's version but changes nothing
// Terraform manages, so the update and the destroy each apply on their one retry, which carries the
// version the sync left.
func TestProviderUpdateAndDeleteApplyOverABackgroundSync(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	fakeProviders(api)
	var syncedTag *string
	var id string
	retriedWith := func(method string) resource.TestCheckFunc {
		return func(*terraform.State) error {
			writes := api.Requests(method, "/v1/providers/"+id)
			if len(writes) != 2 {
				return fmt.Errorf("sent %d %s, want the refused one and one retry", len(writes), method)
			}
			if got := writes[1].Header.Get("If-Match"); got == "" || got != *syncedTag {
				return fmt.Errorf("retry sent If-Match %q, want the version the sync left %q", got, *syncedTag)
			}
			return nil
		}
	}

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{Config: providerLifecycleConfig(api, providerRoleArn, "")},
			{
				PreConfig: func() {
					id = providerOnlyID(t, api)
					syncedTag = providerSyncedBefore(t, api, http.MethodPut)
				},
				Config: providerLifecycleConfig(api, providerRoleArn, "  description = \"Billing account\"\n"),
				Check: resource.ComposeAggregateTestCheckFunc(
					retriedWith(http.MethodPut),
					resource.TestCheckResourceAttr("costfluent_provider.aws", "description", "Billing account"),
					resource.TestCheckResourceAttr("costfluent_provider.aws", "status", "error"),
					resource.TestCheckResourceAttr("costfluent_provider.aws", "last_sync_at", "2026-10-05T12:00:00Z"),
				),
			},
			{
				PreConfig: func() { syncedTag = providerSyncedBefore(t, api, http.MethodDelete) },
				Config:    api.ProviderBlock(),
				Check: resource.ComposeAggregateTestCheckFunc(
					retriedWith(http.MethodDelete),
					func(*terraform.State) error {
						if ids := api.IDs("/v1/providers"); len(ids) != 0 {
							return fmt.Errorf("providers = %v, want the destroy to delete it", ids)
						}
						return nil
					},
				),
			},
		},
	})
}

// An edit to what Terraform manages still stops the apply when a sync lands beside it, and a sync
// landing again before the retry stops it too: the write is retried once, not looped.
func TestProviderChangedOutsideTerraformStillRefusesBesideABackgroundSync(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	fakeProviders(api)
	refused := regexp.MustCompile(`Provider changed outside Terraform`)
	editedBefore := func(method, displayName string) func() {
		return func() {
			id := providerOnlyID(t, api)
			api.BeforeNext(method, "/v1/providers/"+id, func() {
				api.Update("/v1/providers", id, func(obj map[string]any) {
					obj["displayName"] = displayName
					obj["lastSyncAt"] = "2026-10-05T12:00:00Z"
				})
			})
		}
	}
	described := providerLifecycleConfig(api, providerRoleArn, "  description = \"Billing account\"\n")
	var puts int
	countPuts := func() int { return len(api.Requests(http.MethodPut, "/v1/providers/"+providerOnlyID(t, api))) }

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{Config: providerLifecycleConfig(api, providerRoleArn, "")},
			{
				PreConfig: func() {
					puts = countPuts()
					editedBefore(http.MethodPut, "AWS staging")()
				},
				Config:      described,
				ExpectError: refused,
			},
			{
				PreConfig: func() {
					if sent := countPuts() - puts; sent != 1 {
						t.Errorf("sent %d updates over the edit, want the refused one alone", sent)
					}
					if obj, _ := api.Get("/v1/providers", providerOnlyID(t, api)); obj["displayName"] != "AWS staging" || obj["description"] != nil {
						t.Errorf("provider = %v, want the edit kept and the update not applied", obj)
					}
					puts = countPuts()
					providerSyncedBefore(t, api, http.MethodPut)
					providerSyncedBefore(t, api, http.MethodPut)
				},
				Config:      described,
				ExpectError: refused,
			},
			{
				PreConfig: func() {
					if sent := countPuts() - puts; sent != 2 {
						t.Errorf("sent %d updates over two syncs, want the refused one and one retry", sent)
					}
					editedBefore(http.MethodDelete, "AWS archive")()
				},
				Config:      api.ProviderBlock(),
				ExpectError: refused,
			},
			{
				PreConfig: func() {
					if ids := api.IDs("/v1/providers"); len(ids) != 1 {
						t.Errorf("providers = %v, want the refused destroy to keep it", ids)
					}
				},
				Config: api.ProviderBlock(),
			},
		},
	})
}

// A provider deleted elsewhere after its destroy was refused as stale is gone when read again, so
// the destroy succeeds rather than retrying or reporting a change.
func TestProviderDestroyRefusedAsStaleSucceedsWhenTheProviderIsGone(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	fakeProviders(api)
	var deleted string

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{Config: providerLifecycleConfig(api, providerRoleArn, "")},
			{
				PreConfig: func() {
					deleted = providerOnlyID(t, api)
					api.FailNext(http.MethodDelete, "/v1/providers/"+deleted,
						fakeapi.Problem(http.StatusPreconditionFailed, "precondition_failed", "The resource changed since it was read"))
					api.BeforeNext(http.MethodDelete, "/v1/providers/"+deleted, func() { api.Remove("/v1/providers", deleted) })
				},
				Config: api.ProviderBlock(),
				Check: func(*terraform.State) error {
					if deletes := api.Requests(http.MethodDelete, "/v1/providers/"+deleted); len(deletes) != 1 {
						return fmt.Errorf("sent %d deletes, want the refused one alone", len(deletes))
					}
					return nil
				},
			},
		},
	})
}

// providerSyncWrites is what a sync writes to a provider, attribute by attribute.
var providerSyncWrites = map[string]func(obj map[string]any){
	"status":           func(obj map[string]any) { obj["status"] = "error" },
	"last_sync_at":     func(obj map[string]any) { obj["lastSyncAt"] = "2026-10-05T12:00:00Z" },
	"last_sync_status": func(obj map[string]any) { obj["lastSyncStatus"] = "error" },
	"next_sync_at":     func(obj map[string]any) { obj["nextSyncAt"] = "2026-10-05T13:00:00Z" },
	"updated_at":       func(obj map[string]any) { obj["updatedAt"] = "2026-10-05T12:00:00Z" },
}

// A stale destroy is retried over a change to any one attribute a sync writes, and refused over a
// change to any other attribute the API returns, even with a whole sync landing beside it. Every
// attribute of the resource must be listed here, so a new one is classified before it ships.
func TestProviderStaleDestroyIsRetriedOnlyOverWhatASyncWrites(t *testing.T) {
	t.Parallel()
	edits := map[string]func(obj map[string]any){
		"key":                      func(obj map[string]any) { obj["key"] = "azure" },
		"display_name":             func(obj map[string]any) { obj["displayName"] = "AWS staging" },
		"description":              func(obj map[string]any) { obj["description"] = "Edited elsewhere" },
		"parent_provider_id":       func(obj map[string]any) { obj["parentProviderId"] = "prv_0000000000000000000099" },
		"external_id":              func(obj map[string]any) { obj["externalId"] = "210987654321" },
		"sync_frequency_minutes":   func(obj map[string]any) { obj["syncFrequencyMinutes"] = 4321 },
		"enable_automatic_syncing": func(obj map[string]any) { obj["enableAutomaticSyncing"] = obj["enableAutomaticSyncing"] != true },
		"hourly_cost":              func(obj map[string]any) { obj["hourlyCost"] = obj["hourlyCost"] != true },
		"created_at":               func(obj map[string]any) { obj["createdAt"] = "2026-09-01T05:00:00Z" },
	}
	// The API never returns credentials or settings, and the read again addresses the provider by
	// its id.
	unread := []string{"id", "credentials", "settings"}
	requireEveryAttributeListed(t, resources.ProviderResourceModel{}, edits, providerSyncWrites, unread)

	refused := regexp.MustCompile(`Provider changed outside Terraform`)
	for attribute, edit := range edits {
		t.Run(attribute, func(t *testing.T) {
			t.Parallel()
			api := fakeapi.New(t)
			fakeProviders(api)
			destroyChangedBefore(t, api, "/v1/providers", providerLifecycleConfig(api, providerRoleArn, ""), func(obj map[string]any) {
				for _, sync := range providerSyncWrites {
					sync(obj)
				}
				edit(obj)
			}, refused)
		})
	}
	for attribute, sync := range providerSyncWrites {
		t.Run(attribute, func(t *testing.T) {
			t.Parallel()
			api := fakeapi.New(t)
			fakeProviders(api)
			destroyChangedBefore(t, api, "/v1/providers", providerLifecycleConfig(api, providerRoleArn, ""), sync, nil)
		})
	}
}

// requireEveryAttributeListed fails unless each attribute of model is listed exactly once: in
// edited, in background, or in unread.
func requireEveryAttributeListed[E any](t *testing.T, model any, edited, background map[string]E, unread []string) {
	t.Helper()
	listed := map[string]int{}
	for name := range edited {
		listed[name]++
	}
	for name := range background {
		listed[name]++
	}
	for _, name := range unread {
		listed[name]++
	}
	fields := reflect.TypeOf(model)
	for i := range fields.NumField() {
		name := fields.Field(i).Tag.Get("tfsdk")
		if listed[name] != 1 {
			t.Errorf("attribute %q is listed %d times, want once", name, listed[name])
		}
		delete(listed, name)
	}
	for name := range listed {
		t.Errorf("listed %q is no attribute of %T", name, model)
	}
}

// destroyChangedBefore applies config, holding one object of collection, then destroys it with
// change made to the stored object between Terraform's read and its delete. With refusal set the
// destroy must fail with it after one delete; without, it must apply on its one retry.
func destroyChangedBefore(
	t *testing.T, api *fakeapi.Server, collection, config string, change func(obj map[string]any), refusal *regexp.Regexp,
) {
	t.Helper()
	var id string
	deletes := func() int { return len(api.Requests(http.MethodDelete, collection+"/"+id)) }
	destroy := resource.TestStep{
		PreConfig: func() {
			ids := api.IDs(collection)
			if len(ids) != 1 {
				t.Fatalf("%s holds %v, want one", collection, ids)
			}
			id = ids[0]
			api.BeforeNext(http.MethodDelete, collection+"/"+id, func() { api.Update(collection, id, change) })
		},
		Config:      api.ProviderBlock(),
		ExpectError: refusal,
		Check: func(*terraform.State) error {
			if sent, ids := deletes(), api.IDs(collection); sent != 2 || len(ids) != 0 {
				return fmt.Errorf("sent %d deletes leaving %v, want the refused one and one retry deleting it", sent, ids)
			}
			return nil
		},
	}
	steps := []resource.TestStep{{Config: config}, destroy}
	if refusal != nil {
		steps = append(steps, resource.TestStep{
			PreConfig: func() {
				if sent := deletes(); sent != 1 {
					t.Errorf("sent %d deletes over the change, want the refused one alone", sent)
				}
			},
			Config: api.ProviderBlock(),
		})
	}
	resource.UnitTest(t, resource.TestCase{ProtoV6ProviderFactories: factories, Steps: steps})
}

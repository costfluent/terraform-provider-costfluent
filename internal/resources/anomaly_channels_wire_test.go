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
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const (
	anomalyAppSlack = "app_0000000000000000000011"
	anomalyAppEmail = "app_0000000000000000000012"
)

// storedAnomalyApps is the anomaly channels as the API stores them: each once, none as an empty list.
func storedAnomalyApps(sent any) any {
	if sent == nil {
		return []any{}
	}
	return distinctApps(sent)
}

// anomalyAppsAttr is an anomaly_app_ids line, or none for no apps.
func anomalyAppsAttr(apps ...string) string {
	if apps == nil {
		return ""
	}
	return fmt.Sprintf("  anomaly_app_ids = [%s]\n", `"`+strings.Join(apps, `", "`)+`"`)
}

// sentApps checks the anomalyAppIds a request body carried: want nil is none sent.
func sentApps(request fakeapi.Request, want []string) error {
	sent, ok := request.Body["anomalyAppIds"]
	if want == nil {
		if ok {
			return fmt.Errorf("body = %s, sent anomalyAppIds", request.Raw)
		}
		return nil
	}
	list, _ := sent.([]any)
	got := make([]string, 0, len(list))
	for _, app := range list {
		got = append(got, fmt.Sprint(app))
	}
	slices.Sort(got)
	sorted := slices.Clone(want)
	slices.Sort(sorted)
	if !ok || !slices.Equal(got, sorted) {
		return fmt.Errorf("body = %s, want anomalyAppIds %v", request.Raw, want)
	}
	return nil
}

// storedAppsOf checks the anomaly channels the fake stores for the only object of collection.
func storedAppsOf(t *testing.T, api *fakeapi.Server, collection string, want ...string) resource.TestCheckFunc {
	return func(*terraform.State) error {
		ids := api.IDs(collection)
		if len(ids) != 1 {
			t.Fatalf("%s = %v, want one", collection, ids)
		}
		obj, _ := api.Get(collection, ids[0])
		stored, _ := obj["anomalyAppIds"].([]any)
		if len(stored) != len(want) {
			return fmt.Errorf("stored anomalyAppIds = %v, want %v", obj["anomalyAppIds"], want)
		}
		for _, app := range want {
			if !slices.Contains(stored, any(app)) {
				return fmt.Errorf("stored anomalyAppIds = %v, want %v", stored, want)
			}
		}
		return nil
	}
}

func TestSegmentAnomalyChannelsAreSentChangedAndCleared(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	segmentFake(api)
	update := func() fakeapi.Request {
		return api.LastRequest(http.MethodPut, "/v1/segments/"+segmentOnlyID(t, api))
	}

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{
				Config: segmentConfig(api, "Platform", "Checkout", anomalyAppsAttr(anomalyAppSlack, anomalyAppEmail)),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("costfluent_segment.s", "anomaly_app_ids.#", "2"),
					resource.TestCheckTypeSetElemAttr("costfluent_segment.s", "anomaly_app_ids.*", anomalyAppSlack),
					func(*terraform.State) error {
						return sentApps(api.LastRequest(http.MethodPost, "/v1/segments"), []string{anomalyAppSlack, anomalyAppEmail})
					},
				),
			},
			{
				ResourceName:      "costfluent_segment.s",
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: func(*terraform.State) (string, error) {
					return testWorkspace + ":" + segmentOnlyID(t, api), nil
				},
			},
			{
				// A change elsewhere keeps the stored channels by sending none.
				Config: segmentConfig(api, "Platform", "Payments", anomalyAppsAttr(anomalyAppEmail, anomalyAppSlack)),
				Check: resource.ComposeAggregateTestCheckFunc(
					func(*terraform.State) error { return sentApps(update(), nil) },
					storedAppsOf(t, api, "/v1/segments", anomalyAppSlack, anomalyAppEmail),
				),
			},
			{
				Config: segmentConfig(api, "Platform", "Payments", anomalyAppsAttr(anomalyAppEmail)),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("costfluent_segment.s", "anomaly_app_ids.#", "1"),
					func(*terraform.State) error { return sentApps(update(), []string{anomalyAppEmail}) },
				),
			},
			{
				// A channel added in the console is drift the next apply removes.
				PreConfig: func() {
					api.Update("/v1/segments", segmentOnlyID(t, api), func(obj map[string]any) {
						obj["anomalyAppIds"] = []any{anomalyAppEmail, anomalyAppSlack}
					})
				},
				Config:             segmentConfig(api, "Platform", "Payments", anomalyAppsAttr(anomalyAppEmail)),
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
			{
				// Removing the attribute clears them.
				Config: segmentConfig(api, "Platform", "Payments", ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr("costfluent_segment.s", "anomaly_app_ids.#"),
					func(*terraform.State) error { return sentApps(update(), []string{}) },
					storedAppsOf(t, api, "/v1/segments"),
				),
			},
		},
	})
}

// A shared segment's update otherwise sends only a changed label or split; a changed set of
// channels is sent too.
func TestSharedSegmentAnomalyChannelsChangeAlone(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	segmentFake(api)
	config := func(apps ...string) string {
		return api.ProviderBlock() + fmt.Sprintf(`
resource "costfluent_segment" "s" {
  workspace_id = %q
  is_shared    = true
%s}
`, testWorkspace, anomalyAppsAttr(apps...))
	}

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{Config: config()},
			{
				Config: config(anomalyAppSlack),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("costfluent_segment.s", "anomaly_app_ids.#", "1"),
					func(*terraform.State) error {
						update := api.LastRequest(http.MethodPut, "/v1/segments/"+segmentOnlyID(t, api))
						if _, sent := update.Body["label"]; sent {
							return fmt.Errorf("update body = %s, sent an unchanged label", update.Raw)
						}
						return sentApps(update, []string{anomalyAppSlack})
					},
				),
			},
		},
	})
}

func TestTeamAnomalyChannelsAreSentChangedAndCleared(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	teamFake(api)
	config := func(description string, apps ...string) string {
		return api.ProviderBlock() + fmt.Sprintf(`
resource "costfluent_team" "t" {
  name        = "Payments"
  description = %q
%s}
`, description, anomalyAppsAttr(apps...))
	}

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{
				Config: config("Runs payments", anomalyAppSlack),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("costfluent_team.t", "anomaly_app_ids.#", "1"),
					resource.TestCheckTypeSetElemAttr("costfluent_team.t", "anomaly_app_ids.*", anomalyAppSlack),
					func(*terraform.State) error {
						return sentApps(lastTeamWrite(t, api, http.MethodPost), []string{anomalyAppSlack})
					},
				),
			},
			{
				ResourceName:      "costfluent_team.t",
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				Config: config("Runs card payments", anomalyAppSlack),
				Check: func(*terraform.State) error {
					return sentApps(lastTeamWrite(t, api, http.MethodPut), nil)
				},
			},
			{
				Config: config("Runs card payments", anomalyAppSlack, anomalyAppEmail),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("costfluent_team.t", "anomaly_app_ids.#", "2"),
					func(*terraform.State) error {
						return sentApps(lastTeamWrite(t, api, http.MethodPut), []string{anomalyAppSlack, anomalyAppEmail})
					},
				),
			},
			{
				PreConfig: func() {
					api.Update("/v1/teams", teamOnlyID(t, api), func(obj map[string]any) { obj["anomalyAppIds"] = []any{} })
				},
				Config:             config("Runs card payments", anomalyAppSlack, anomalyAppEmail),
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
			{
				Config: config("Runs card payments"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr("costfluent_team.t", "anomaly_app_ids.#"),
					func(*terraform.State) error { return sentApps(lastTeamWrite(t, api, http.MethodPut), []string{}) },
					storedAppsOf(t, api, "/v1/teams"),
				),
			},
		},
	})
}

// An empty set would read back as no attribute; an ID that is no app's and more channels than the
// API keeps are refused before any request.
func TestAnomalyChannelsTheAPIRefusesAreRefusedAtPlan(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	segmentFake(api)
	teamFake(api)
	many := make([]string, 21)
	for i := range many {
		many[i] = fmt.Sprintf("app_%022d", i+1)
	}
	team := func(attr string) string {
		return api.ProviderBlock() + fmt.Sprintf("resource \"costfluent_team\" \"t\" {\n  name = \"Payments\"\n%s}\n", attr)
	}

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{
				Config:      segmentConfig(api, "Platform", "Checkout", "  anomaly_app_ids = []\n"),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)anomaly_app_ids.*at least 1`),
			},
			{
				Config:      segmentConfig(api, "Platform", "Checkout", anomalyAppsAttr("seg_0000000000000000000001")),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`app_`),
			},
			{
				Config:      team(anomalyAppsAttr(many...)),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)anomaly_app_ids.*at most 20`),
			},
		},
	})
	if writes := len(api.Requests(http.MethodPost, "/v1/segments")) + len(api.Requests(http.MethodPost, "/v1/teams")); writes != 0 {
		t.Fatalf("%d creates sent for a configuration refused at plan", writes)
	}
}

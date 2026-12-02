package datasources_test

import (
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"testing"

	"github.com/costfluent/terraform-provider-costfluent/internal/fakeapi"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

func fakeCostData(api *fakeapi.Server) {
	api.Handle("GET /v1/costs", func(fakeapi.Request) fakeapi.Response {
		return fakeapi.JSON(map[string]any{
			"links": map[string]any{"self": "/v1/costs"},
			"data": []map[string]any{
				{
					"date": "2026-09-01", "cost": "410.25000000", "listCost": "450.00000000", "amortizedCost": "400.10000000", "currency": "EUR",
					"dimensions": map[string]any{"ServiceName": "Amazon EC2", "Tag:team": "platform"},
				},
				{
					"date": "2026-09-01", "cost": "12.50000000", "listCost": "12.50000000", "amortizedCost": "12.50000000", "currency": "EUR",
					"dimensions": map[string]any{"ServiceName": "Amazon S3", "Tag:team": "data"},
				},
			},
			"meta": map[string]any{
				"startDate": "2026-09-01", "endDate": "2026-09-30", "granularity": "monthly",
				"totalRecords": 2, "totalCost": "422.75000000", "currency": "EUR",
			},
		})
	})
}

func TestCostDataDataSourceSendsTheQueryAndMapsRows(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	fakeCostData(api)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{{
			Config: api.ProviderBlock() + fmt.Sprintf(`
data "costfluent_cost_data" "c" {
  workspace_id = %q
  start_date   = "2026-09-01"
  end_date     = "2026-09-30"
  granularity  = "monthly"
  group_by     = ["ServiceName", "Tag:team"]
  filter       = "provider = 'aws'"
  limit        = 50
}
`, testWorkspace),
			Check: resource.ComposeAggregateTestCheckFunc(
				sentQuery(api, "/v1/costs", url.Values{
					"workspaceId": {testWorkspace},
					"startDate":   {"2026-09-01"},
					"endDate":     {"2026-09-30"},
					"granularity": {"monthly"},
					"groupBy":     {"ServiceName", "Tag:team"},
					"filter":      {"provider = 'aws'"},
					"limit":       {"50"},
				}),
				resource.TestCheckResourceAttr("data.costfluent_cost_data.c", "data.#", "2"),
				resource.TestCheckResourceAttr("data.costfluent_cost_data.c", "data.0.date", "2026-09-01"),
				resource.TestCheckResourceAttr("data.costfluent_cost_data.c", "data.0.cost", "410.25000000"),
				resource.TestCheckResourceAttr("data.costfluent_cost_data.c", "data.0.list_cost", "450.00000000"),
				resource.TestCheckResourceAttr("data.costfluent_cost_data.c", "data.0.amortized_cost", "400.10000000"),
				resource.TestCheckResourceAttr("data.costfluent_cost_data.c", "data.0.currency", "EUR"),
				resource.TestCheckResourceAttr("data.costfluent_cost_data.c", "data.0.dimensions.ServiceName", "Amazon EC2"),
				resource.TestCheckResourceAttr("data.costfluent_cost_data.c", "data.0.dimensions.Tag:team", "platform"),
				resource.TestCheckResourceAttr("data.costfluent_cost_data.c", "data.1.dimensions.ServiceName", "Amazon S3"),
				resource.TestCheckResourceAttr("data.costfluent_cost_data.c", "total_cost", "422.75000000"),
				resource.TestCheckResourceAttr("data.costfluent_cost_data.c", "total_records", "2"),
				resource.TestCheckResourceAttr("data.costfluent_cost_data.c", "currency", "EUR"),
			),
		}},
	})
}

// An ungrouped query sends no groupBy and no paging, and the provider's workspace scopes it.
func TestCostDataDataSourceSendsNoUnsetOption(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	fakeCostData(api)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{{
			Config: api.ProviderBlock(fmt.Sprintf("workspace = %q", testWorkspace)) + `
data "costfluent_cost_data" "c" {
  start_date = "2026-09-01"
  end_date   = "2026-09-30"
}
`,
			Check: resource.ComposeAggregateTestCheckFunc(
				// An unset limit asks for the API's largest page of cost rows.
				sentQuery(api, "/v1/costs", url.Values{"workspaceId": {testWorkspace}, "limit": {"5000"}}),
				notSent(api, "/v1/costs", "groupBy", "granularity", "filter", "page", "measure"),
				resource.TestCheckNoResourceAttr("data.costfluent_cost_data.c", "data.0.quantity"),
				resource.TestCheckNoResourceAttr("data.costfluent_cost_data.c", "data.0.unit"),
			),
		}},
	})
}

// A usage query sends its measure, and each row's quantity and unit reach the state.
func TestCostDataDataSourceReadsUsageQuantityAndUnit(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	api.Handle("GET /v1/costs", func(fakeapi.Request) fakeapi.Response {
		return fakeapi.JSON(map[string]any{
			"links": map[string]any{"self": "/v1/costs"},
			"data": []map[string]any{{
				"date": "2026-09-01", "cost": "410.25000000", "listCost": "450.00000000", "amortizedCost": "400.10000000", "currency": "EUR",
				"dimensions": map[string]any{"ServiceName": "Amazon EC2"}, "quantity": 730.5, "unit": "Hours",
			}},
			"meta": map[string]any{
				"startDate": "2026-09-01", "endDate": "2026-09-30", "granularity": "day", "measure": "usage",
				"totalRecords": 1, "totalCost": "410.25000000", "currency": "EUR",
			},
		})
	})

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{{
			Config: api.ProviderBlock(fmt.Sprintf("workspace = %q", testWorkspace)) + `
data "costfluent_cost_data" "c" {
  start_date = "2026-09-01"
  end_date   = "2026-09-30"
  group_by   = ["ServiceName"]
  measure    = "usage"
}
`,
			Check: resource.ComposeAggregateTestCheckFunc(
				sentQuery(api, "/v1/costs", url.Values{"measure": {"usage"}}),
				resource.TestCheckResourceAttr("data.costfluent_cost_data.c", "data.0.quantity", "730.5"),
				resource.TestCheckResourceAttr("data.costfluent_cost_data.c", "data.0.unit", "Hours"),
				resource.TestCheckResourceAttr("data.costfluent_cost_data.c", "data.0.cost", "410.25000000"),
			),
		}},
	})
}

func TestCostDataDataSourceRefusesAnUnknownMeasure(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{{
			Config: api.ProviderBlock() + `
data "costfluent_cost_data" "c" {
  start_date = "2026-09-01"
  end_date   = "2026-09-30"
  measure    = "tokens"
}
`,
			ExpectError: regexp.MustCompile(`value must be one of`),
		}},
	})
}

func TestCostDataDataSourceRefusesMoreThanThreeGroupings(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{{
			Config: api.ProviderBlock() + `
data "costfluent_cost_data" "c" {
  start_date = "2026-09-01"
  end_date   = "2026-09-30"
  group_by   = ["Provider", "ServiceName", "Region", "Tag:team"]
}
`,
			ExpectError: regexp.MustCompile(`list must contain at most 3 elements`),
		}},
	})
}

func TestCostDataDataSourceSurfacesAPIErrors(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	api.Handle("GET /v1/costs", func(fakeapi.Request) fakeapi.Response {
		return fakeapi.Problem(http.StatusBadRequest, "Validation", "Segment grouping needs a workspace")
	})

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{{
			Config: api.ProviderBlock() + `
data "costfluent_cost_data" "c" {
  start_date = "2026-09-01"
  end_date   = "2026-09-30"
  group_by   = ["Segment"]
}
`,
			ExpectError: regexp.MustCompile(`Failed to query cost data(.|\n)*Segment grouping needs a workspace`),
		}},
	})
}

// The API answers each dimension under its canonical name whatever case the slot was sent in, and
// the data source keys every row's dimensions by the slot as the configuration writes it.
func TestCostDataDataSourceKeysDimensionsByTheSlotAsWritten(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name     string
		groupBy  string
		answered map[string]any
		want     map[string]string
		absent   []string
	}{
		{
			name:     "camel case dimension and lower case tag",
			groupBy:  `["serviceName", "tag:team"]`,
			answered: map[string]any{"ServiceName": "Amazon EC2", "Tag:team": "platform"},
			want:     map[string]string{"serviceName": "Amazon EC2", "tag:team": "platform"},
			absent:   []string{"ServiceName", "Tag:team"},
		},
		{
			name:     "lower case virtual tag",
			groupBy:  `["virtualtag:vtag_x"]`,
			answered: map[string]any{"VirtualTag:vtag_x": "production"},
			want:     map[string]string{"virtualtag:vtag_x": "production"},
			absent:   []string{"VirtualTag:vtag_x"},
		},
		{
			name:     "tag key holding a colon and its own case",
			groupBy:  `["tag:aws:createdBy"]`,
			answered: map[string]any{"Tag:aws:createdBy": "alice"},
			want:     map[string]string{"tag:aws:createdBy": "alice"},
			absent:   []string{"Tag:aws:createdBy"},
		},
		{
			name:     "canonical slot",
			groupBy:  `["ServiceName"]`,
			answered: map[string]any{"ServiceName": "Amazon S3"},
			want:     map[string]string{"ServiceName": "Amazon S3"},
		},
		{
			name:     "key no slot names",
			groupBy:  `["serviceName"]`,
			answered: map[string]any{"ServiceName": "Amazon S3", "Region": "eu-central-1"},
			want:     map[string]string{"serviceName": "Amazon S3", "Region": "eu-central-1"},
			absent:   []string{"ServiceName"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			api := fakeapi.New(t)
			api.Handle("GET /v1/costs", func(fakeapi.Request) fakeapi.Response {
				return fakeapi.JSON(map[string]any{
					"links": map[string]any{"self": "/v1/costs"},
					"data": []map[string]any{{
						"date": "2026-09-01", "cost": "1.00000000", "listCost": "1.00000000", "amortizedCost": "1.00000000", "currency": "EUR",
						"dimensions": tc.answered,
					}},
					"meta": map[string]any{
						"startDate": "2026-09-01", "endDate": "2026-09-30", "granularity": "day",
						"totalRecords": 1, "totalCost": "1.00000000", "currency": "EUR",
					},
				})
			})

			checks := []resource.TestCheckFunc{
				resource.TestCheckResourceAttr("data.costfluent_cost_data.c", "data.0.dimensions.%", strconv.Itoa(len(tc.want))),
			}
			for key, value := range tc.want {
				checks = append(checks, resource.TestCheckResourceAttr("data.costfluent_cost_data.c", "data.0.dimensions."+key, value))
			}
			for _, key := range tc.absent {
				checks = append(checks, resource.TestCheckNoResourceAttr("data.costfluent_cost_data.c", "data.0.dimensions."+key))
			}

			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: factories,
				Steps: []resource.TestStep{{
					Config: api.ProviderBlock(fmt.Sprintf("workspace = %q", testWorkspace)) + fmt.Sprintf(`
data "costfluent_cost_data" "c" {
  start_date = "2026-09-01"
  end_date   = "2026-09-30"
  group_by   = %s
}
`, tc.groupBy),
					Check: resource.ComposeAggregateTestCheckFunc(checks...),
				}},
			})
		})
	}
}

// An hourly read carries each row's UTC hour and the connections without hours; a daily row has no
// hour, and a read by any other granularity names no connection.
func TestCostDataDataSourceReadsTheHours(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	api.Handle("GET /v1/costs", func(fakeapi.Request) fakeapi.Response {
		return fakeapi.JSON(map[string]any{
			"links": map[string]any{"self": "/v1/costs"},
			"data": []map[string]any{
				{"date": "2026-11-27", "hour": "2026-11-27T14:00:00Z", "cost": "5.00000000", "listCost": "5.00000000", "amortizedCost": "5.00000000", "currency": "EUR"},
			},
			"meta": map[string]any{
				"startDate": "2026-11-27", "endDate": "2026-11-27", "granularity": "hour",
				"totalRecords": 1, "totalCost": "5.00000000", "currency": "EUR", "connectionsWithoutHours": []string{"prv_aws"},
			},
		})
	})

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{{
			Config: api.ProviderBlock(fmt.Sprintf("workspace = %q", testWorkspace)) + `
data "costfluent_cost_data" "c" {
  start_date  = "2026-11-27"
  end_date    = "2026-11-27"
  granularity = "hour"
}
`,
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr("data.costfluent_cost_data.c", "data.0.hour", "2026-11-27T14:00:00Z"),
				resource.TestCheckResourceAttr("data.costfluent_cost_data.c", "connections_without_hours.#", "1"),
				resource.TestCheckResourceAttr("data.costfluent_cost_data.c", "connections_without_hours.0", "prv_aws"),
			),
		}},
	})
}

func TestCostDataDataSourceDailyRowsHaveNoHour(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	fakeCostData(api)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{{
			Config: api.ProviderBlock(fmt.Sprintf("workspace = %q", testWorkspace)) + `
data "costfluent_cost_data" "c" {
  start_date = "2026-09-01"
  end_date   = "2026-09-30"
}
`,
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckNoResourceAttr("data.costfluent_cost_data.c", "data.0.hour"),
				resource.TestCheckResourceAttr("data.costfluent_cost_data.c", "connections_without_hours.#", "0"),
			),
		}},
	})
}

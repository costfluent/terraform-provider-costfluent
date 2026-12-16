package resources_test

import (
	"fmt"
	"net/http"
	"regexp"
	"sync/atomic"
	"testing"

	"github.com/costfluent/terraform-provider-costfluent/internal/fakeapi"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const (
	azureFederationIssuer   = "https://accounts.google.com"
	azureFederationAudience = "api://AzureADTokenExchange"
	azureFederationSubject  = "104729000000000001"
)

func azureFederationConfig(api *fakeapi.Server) string {
	return api.ProviderBlock() + `
resource "costfluent_azure_federation" "fed" {}
`
}

// The values are provisioned on create and again on every refresh, so a subject Costfluent changed
// by recreating the identity reaches the plan, and the resource is kept on destroy: it belongs to
// the organization, not to this configuration.
func TestAzureFederationIsProvisionedOnEveryRefreshAndKeptOnDestroy(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	var subject atomic.Value
	subject.Store(azureFederationSubject)
	api.Handle("POST /v1/providers/azure/federation", func(fakeapi.Request) fakeapi.Response {
		return fakeapi.JSON(map[string]any{
			"issuer":   azureFederationIssuer,
			"subject":  subject.Load(),
			"audience": azureFederationAudience,
		})
	})
	const fed = "costfluent_azure_federation.fed"

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{
				Config: azureFederationConfig(api),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(fed, "id", azureFederationSubject),
					resource.TestCheckResourceAttr(fed, "issuer", azureFederationIssuer),
					resource.TestCheckResourceAttr(fed, "subject", azureFederationSubject),
					resource.TestCheckResourceAttr(fed, "audience", azureFederationAudience),
				),
			},
			{
				Config:   azureFederationConfig(api),
				PlanOnly: true,
			},
			{
				PreConfig:    func() { subject.Store("104729000000000099") },
				RefreshState: true,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(fed, "subject", "104729000000000099"),
					func(*terraform.State) error {
						if n := len(api.Requests(http.MethodPost, "/v1/providers/azure/federation")); n < 3 {
							return fmt.Errorf("the refreshes sent %d provisioning calls, want one each", n)
						}
						return nil
					},
				),
			},
		},
		CheckDestroy: func(*terraform.State) error {
			if rs := api.Requests(http.MethodDelete, ""); len(rs) != 0 {
				return fmt.Errorf("destroy sent %s %s, want no request", rs[0].Method, rs[0].Path)
			}
			return nil
		},
	})
}

func TestAzureFederationProvisioningFailureSurfacesTheAPIError(t *testing.T) {
	t.Parallel()
	api := fakeapi.New(t)
	api.Handle("POST /v1/providers/azure/federation", func(fakeapi.Request) fakeapi.Response {
		return fakeapi.Problem(http.StatusBadGateway, "Bad Gateway",
			"Connecting Azure with a federated credential is not available in this environment: enter the app's client secret.")
	})

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{
				Config:      azureFederationConfig(api),
				ExpectError: regexp.MustCompile(`Failed to provision the Azure federation(.|\n)*not available in\s+this environment`),
			},
		},
	})
}

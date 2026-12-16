package acceptance

import (
	"os"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// Provisioning creates the organization's identity in the environment's GCP connect project, the
// one an Azure federated credential trusts, so it runs only against a deployment wired to GCP.
func TestAccAzureFederation_basic(t *testing.T) {
	if os.Getenv("COSTFLUENT_ACC_GCP_PROJECT_ID") == "" {
		t.Skip("COSTFLUENT_ACC_GCP_PROJECT_ID must be set")
	}
	const config = `resource "costfluent_azure_federation" "this" {}`
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("costfluent_azure_federation.this", "issuer", "https://accounts.google.com"),
					resource.TestCheckResourceAttr("costfluent_azure_federation.this", "audience", "api://AzureADTokenExchange"),
					resource.TestMatchResourceAttr("costfluent_azure_federation.this", "subject", regexp.MustCompile(`^[0-9]+$`)),
					resource.TestCheckResourceAttrPair(
						"costfluent_azure_federation.this", "id", "costfluent_azure_federation.this", "subject"),
				),
			},
			{
				// The identity is the organization's, so provisioning again names the same subject.
				Config:   config,
				PlanOnly: true,
			},
		},
	})
}

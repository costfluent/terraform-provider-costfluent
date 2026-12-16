# The values a federated credential on your Microsoft Entra app registration names, so the Azure
# costfluent_provider signs in without a client secret. The Azure cost-access module adds the
# credential when its authentication is "federated".
resource "costfluent_azure_federation" "this" {}

resource "costfluent_provider" "azure" {
  key          = "azure"
  display_name = "Azure"
  credentials = {
    tenant         = "00000000-0000-0000-0000-000000000000"
    appId          = "11111111-1111-1111-1111-111111111111"
    authentication = "federated"
  }
}

output "federated_credential_subject" {
  value = costfluent_azure_federation.this.subject
}

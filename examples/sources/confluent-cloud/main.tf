# Confluent Cloud: a service account holding the BillingAdmin role on the organization, a Cloud API
# key it owns, and the connection.
# BillingAdmin is the only role that reads costs, and it can also change the organization's payment
# details and promotion codes: the service account holds no other role, and the key serves Costfluent alone.
# Written against the confluentinc/confluent provider 2.96, its documentation read on 2026-11-27.
# The vendor credential and the connection's credentials land in Terraform state: keep state in an
# encrypted backend with restricted access.
# Creating the connection needs the Owner or Integration owner organization role in Costfluent.
terraform {
  required_providers {
    costfluent = {
      source  = "costfluent/costfluent"
      version = "~> 0.9.0"
    }
    confluent = {
      source  = "confluentinc/confluent"
      version = "~> 2.96"
    }
  }
}

variable "workspace_id" {
  type        = string
  description = "The Costfluent workspace that shows the cost, such as wsp_0000000000000000000001."
}

data "confluent_organization" "this" {}

resource "confluent_service_account" "costfluent" {
  display_name = "costfluent"
  description  = "Reads the organization's costs for Costfluent"
}

resource "confluent_role_binding" "costfluent" {
  principal   = "User:${confluent_service_account.costfluent.id}"
  role_name   = "BillingAdmin"
  crn_pattern = data.confluent_organization.this.resource_name
}

# A Cloud API key, for Cloud resource management: it has no managed_resource, as a cluster key would.
resource "confluent_api_key" "costfluent" {
  display_name = "costfluent"
  description  = "Read by Costfluent for the organization's costs"
  owner {
    id          = confluent_service_account.costfluent.id
    api_version = confluent_service_account.costfluent.api_version
    kind        = confluent_service_account.costfluent.kind
  }

  depends_on = [confluent_role_binding.costfluent]
}

resource "costfluent_provider" "confluent" {
  key          = "confluent"
  display_name = "Confluent Cloud"
  credentials = {
    key_id     = confluent_api_key.costfluent.id
    key_secret = confluent_api_key.costfluent.secret
  }
}

resource "costfluent_workspace_provider" "confluent" {
  workspace_id = var.workspace_id
  provider_id  = costfluent_provider.confluent.id
}

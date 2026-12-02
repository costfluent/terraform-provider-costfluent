# Cloudflare: an account API token holding only Billing Read on the one account, and the connection.
# Written against the cloudflare/cloudflare provider 5.29, its documentation read on 2026-11-27.
# The vendor credential and the connection's credentials land in Terraform state: keep state in an
# encrypted backend with restricted access.
# Creating the connection needs the Owner or Integration owner organization role in Costfluent.
terraform {
  required_providers {
    costfluent = {
      source  = "costfluent/costfluent"
      version = "~> 0.9.0"
    }
    cloudflare = {
      source  = "cloudflare/cloudflare"
      version = "~> 5.29"
    }
  }
}

variable "workspace_id" {
  type        = string
  description = "The Costfluent workspace that shows the cost, such as wsp_0000000000000000000001."
}

variable "account_id" {
  type        = string
  description = "The account ID: 32 characters of digits and the letters a to f."
}

data "cloudflare_account_api_token_permission_groups_list" "billing_read" {
  account_id = var.account_id
  name       = "Billing%20Read"
  scope      = "com.cloudflare.api.account"
}

resource "cloudflare_account_token" "costfluent" {
  account_id = var.account_id
  name       = "Costfluent"
  policies = [{
    effect            = "allow"
    permission_groups = [{ id = one(data.cloudflare_account_api_token_permission_groups_list.billing_read.result).id }]
    resources = jsonencode({
      "com.cloudflare.api.account.${var.account_id}" = "*"
    })
  }]
}

resource "costfluent_provider" "cloudflare" {
  key          = "cloudflare"
  display_name = "Cloudflare"
  credentials = {
    access_token    = cloudflare_account_token.costfluent.value
    organization_id = var.account_id
  }
}

resource "costfluent_workspace_provider" "cloudflare" {
  workspace_id = var.workspace_id
  provider_id  = costfluent_provider.cloudflare.id
}

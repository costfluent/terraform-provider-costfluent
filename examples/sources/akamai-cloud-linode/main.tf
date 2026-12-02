# Akamai Cloud (Linode): a personal access token with Account Read Only and no other scope, and the
# connection. The token belongs to the user Terraform signs in as, who must be able to read the
# account's billing.
# Written against the linode/linode provider 4.10, its documentation read on 2026-11-27.
# The vendor credential and the connection's credentials land in Terraform state: keep state in an
# encrypted backend with restricted access.
# Creating the connection needs the Owner or Integration owner organization role in Costfluent.
terraform {
  required_providers {
    costfluent = {
      source  = "costfluent/costfluent"
      version = "~> 0.9.0"
    }
    linode = {
      source  = "linode/linode"
      version = "~> 4.10"
    }
  }
}

variable "workspace_id" {
  type        = string
  description = "The Costfluent workspace that shows the cost, such as wsp_0000000000000000000001."
}

variable "token_expiry" {
  type        = string
  description = "When the token stops working, in RFC 3339, such as 2027-12-31T00:00:00Z: replace it before then."
}

resource "linode_token" "costfluent" {
  label  = "Costfluent"
  scopes = "account:read_only"
  expiry = var.token_expiry
}

resource "costfluent_provider" "linode" {
  key          = "linode"
  display_name = "Akamai Cloud (Linode)"
  credentials = {
    access_token = linode_token.costfluent.token
  }
}

resource "costfluent_workspace_provider" "linode" {
  workspace_id = var.workspace_id
  provider_id  = costfluent_provider.linode.id
}

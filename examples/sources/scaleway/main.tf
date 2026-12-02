# Scaleway: an IAM application, a policy giving it only the BillingReadOnly permission set on the
# organization, an API key it bears, and the connection.
# Written against the scaleway/scaleway provider 2.93, its documentation read on 2026-11-27.
# The vendor credential and the connection's credentials land in Terraform state: keep state in an
# encrypted backend with restricted access.
# Creating the connection needs the Owner or Integration owner organization role in Costfluent.
terraform {
  required_providers {
    costfluent = {
      source  = "costfluent/costfluent"
      version = "~> 0.9.0"
    }
    scaleway = {
      source  = "scaleway/scaleway"
      version = "~> 2.93"
    }
  }
}

variable "workspace_id" {
  type        = string
  description = "The Costfluent workspace that shows the cost, such as wsp_0000000000000000000001."
}

variable "organization_id" {
  type        = string
  description = "Your Scaleway organization's ID."
}

variable "key_expires_at" {
  type        = string
  default     = null
  description = "When the API key expires, in RFC 3339, if your organization requires one: a key that expires stops the connection."
}

resource "scaleway_iam_application" "costfluent" {
  name            = "Costfluent"
  organization_id = var.organization_id
}

resource "scaleway_iam_policy" "costfluent" {
  name            = "Costfluent billing read"
  organization_id = var.organization_id
  application_id  = scaleway_iam_application.costfluent.id
  rule {
    organization_id      = var.organization_id
    permission_set_names = ["BillingReadOnly"]
  }
}

resource "scaleway_iam_api_key" "costfluent" {
  application_id = scaleway_iam_application.costfluent.id
  description    = "Costfluent"
  expires_at     = var.key_expires_at
}

resource "costfluent_provider" "scaleway" {
  key          = "scaleway"
  display_name = "Scaleway"
  credentials = {
    secret_key      = scaleway_iam_api_key.costfluent.secret_key
    organization_id = var.organization_id
  }

  depends_on = [scaleway_iam_policy.costfluent]
}

resource "costfluent_workspace_provider" "scaleway" {
  workspace_id = var.workspace_id
  provider_id  = costfluent_provider.scaleway.id
}

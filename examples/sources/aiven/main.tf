# Aiven: an application user, a token of it scoped to billing:read for a year, and the connection.
# The View billing permission is granted in the Aiven Console, not here: aiven_organization_permission
# holds every principal's permissions on the organization, so declaring it would replace yours. Apply
# the user first with -target=aiven_organization_application_user.costfluent, give it View billing
# under Admin, Permissions, then apply the rest.
# Written against the aiven/aiven provider 4.67, its documentation read on 2026-11-27.
# The vendor credential and the connection's credentials land in Terraform state: keep state in an
# encrypted backend with restricted access.
# Creating the connection needs the Owner or Integration owner organization role in Costfluent.
terraform {
  required_providers {
    costfluent = {
      source  = "costfluent/costfluent"
      version = "~> 0.9.0"
    }
    aiven = {
      source  = "aiven/aiven"
      version = "~> 4.67"
    }
  }
}

variable "workspace_id" {
  type        = string
  description = "The Costfluent workspace that shows the cost, such as wsp_0000000000000000000001."
}

variable "organization_id" {
  type        = string
  description = "Your Aiven organization's ID, such as org1234abcd."
}

resource "aiven_organization_application_user" "costfluent" {
  organization_id = var.organization_id
  name            = "Costfluent"
}

# The token stops working after max_age_seconds, a year: replace it before then.
resource "aiven_organization_application_user_token" "costfluent" {
  organization_id = var.organization_id
  user_id         = aiven_organization_application_user.costfluent.user_id
  description     = "Costfluent"
  scopes          = ["billing:read"]
  max_age_seconds = 31536000
}

resource "costfluent_provider" "aiven" {
  key          = "aiven"
  display_name = "Aiven"
  credentials = {
    access_token    = aiven_organization_application_user_token.costfluent.full_token
    organization_id = var.organization_id
  }
}

resource "costfluent_workspace_provider" "aiven" {
  workspace_id = var.workspace_id
  provider_id  = costfluent_provider.aiven.id
}

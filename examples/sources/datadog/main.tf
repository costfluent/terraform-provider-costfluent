# Datadog: a role holding only usage_read and billing_read, a service account with that role, an
# application key of it scoped to the same two permissions, an API key, and the connection.
# Written against the DataDog/datadog provider 4.32, its documentation read on 2026-11-27.
# The vendor credential and the connection's credentials land in Terraform state: keep state in an
# encrypted backend with restricted access.
# Creating the connection needs the Owner or Integration owner organization role in Costfluent.
terraform {
  required_providers {
    costfluent = {
      source  = "costfluent/costfluent"
      version = "~> 0.9.0"
    }
    datadog = {
      source  = "DataDog/datadog"
      version = "~> 4.32"
    }
  }
}

variable "workspace_id" {
  type        = string
  description = "The Costfluent workspace that shows the cost, such as wsp_0000000000000000000001."
}

variable "site" {
  type        = string
  description = "The site you sign in at, without app., such as datadoghq.eu."
}

variable "service_account_email" {
  type        = string
  description = "The email address of the service account Costfluent's keys belong to."
}

provider "datadog" {
  api_url = "https://api.${var.site}/"
}

data "datadog_permissions" "all" {}

resource "datadog_role" "costfluent" {
  name = "Costfluent cost read"
  permission {
    id = data.datadog_permissions.all.permissions.usage_read
  }
  permission {
    id = data.datadog_permissions.all.permissions.billing_read
  }
}

resource "datadog_service_account" "costfluent" {
  email = var.service_account_email
  name  = "Costfluent"
  roles = [datadog_role.costfluent.id]
}

# Without scopes an application key may do whatever its owner may.
resource "datadog_service_account_application_key" "costfluent" {
  service_account_id = datadog_service_account.costfluent.id
  name               = "Costfluent"
  scopes             = ["usage_read", "billing_read"]
}

resource "datadog_api_key" "costfluent" {
  name = "Costfluent"
}

resource "costfluent_provider" "datadog" {
  key          = "datadog"
  display_name = "Datadog"
  credentials = {
    api_key = datadog_api_key.costfluent.key
    app_key = datadog_service_account_application_key.costfluent.key
    site    = var.site
  }
}

resource "costfluent_workspace_provider" "datadog" {
  workspace_id = var.workspace_id
  provider_id  = costfluent_provider.datadog.id
}

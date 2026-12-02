# MongoDB Atlas: a service account holding only the Organization Billing Viewer role, its secret,
# and the connection.
# Written against the mongodb/mongodbatlas provider 2.22, its documentation read on 2026-11-27.
# The vendor credential and the connection's credentials land in Terraform state: keep state in an
# encrypted backend with restricted access.
# Creating the connection needs the Owner or Integration owner organization role in Costfluent.
terraform {
  required_providers {
    costfluent = {
      source  = "costfluent/costfluent"
      version = "~> 0.9.0"
    }
    mongodbatlas = {
      source  = "mongodb/mongodbatlas"
      version = "~> 2.22"
    }
  }
}

variable "workspace_id" {
  type        = string
  description = "The Costfluent workspace that shows the cost, such as wsp_0000000000000000000001."
}

variable "organization_id" {
  type        = string
  description = "Your Atlas organization's ID: 24 lowercase hexadecimal digits."
}

variable "secret_expires_after_hours" {
  type        = number
  default     = 8760
  description = "Hours until the secret stops working, within your organization's limits: replace it before then."
}

resource "mongodbatlas_service_account" "costfluent" {
  org_id                 = var.organization_id
  name                   = "Costfluent"
  description            = "Reads the organization's invoices for Costfluent"
  roles                  = ["ORG_BILLING_READ_ONLY"]
  without_initial_secret = true
}

resource "mongodbatlas_service_account_secret" "costfluent" {
  org_id                     = var.organization_id
  client_id                  = mongodbatlas_service_account.costfluent.client_id
  secret_expires_after_hours = var.secret_expires_after_hours
}

resource "costfluent_provider" "mongodb_atlas" {
  key          = "mongoDbAtlas"
  display_name = "MongoDB Atlas"
  credentials = {
    client_id       = mongodbatlas_service_account.costfluent.client_id
    client_secret   = mongodbatlas_service_account_secret.costfluent.secret
    organization_id = var.organization_id
  }
}

resource "costfluent_workspace_provider" "mongodb_atlas" {
  workspace_id = var.workspace_id
  provider_id  = costfluent_provider.mongodb_atlas.id
}

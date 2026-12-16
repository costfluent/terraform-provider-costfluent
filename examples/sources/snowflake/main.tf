# Snowflake: a role, an X-Small warehouse under a monthly resource monitor of 20 credits, the key-pair
# service user COSTFLUENT, the organization's billing and usage viewer application roles, and the
# connection. Apply it in the organization account, as a user holding the ACCOUNTADMIN and
# GLOBALORGADMIN roles.
# Written against the snowflakedb/snowflake provider 2.24, its documentation read on 2026-11-27.
# The vendor credential and the connection's credentials land in Terraform state: keep state in an
# encrypted backend with restricted access.
# Creating the connection needs the Owner or Integration owner organization role in Costfluent.
terraform {
  required_providers {
    costfluent = {
      source  = "costfluent/costfluent"
      version = "~> 0.9.0"
    }
    snowflake = {
      source  = "snowflakedb/snowflake"
      version = "~> 2.24"
    }
    tls = {
      source  = "hashicorp/tls"
      version = "~> 4.4"
    }
  }
}

variable "workspace_id" {
  type        = string
  description = "The Costfluent workspace that shows the cost, such as wsp_0000000000000000000001."
}

variable "organization_name" {
  type        = string
  description = "Your Snowflake organization's name."
}

variable "account_name" {
  type        = string
  description = "The organization account's name."
}

provider "snowflake" {
  organization_name = var.organization_name
  account_name      = var.account_name
  role              = "ACCOUNTADMIN"
}

provider "snowflake" {
  alias             = "globalorgadmin"
  organization_name = var.organization_name
  account_name      = var.account_name
  role              = "GLOBALORGADMIN"
}

# Costfluent needs the private key unencrypted, because it signs a token with it on every sync.
resource "tls_private_key" "costfluent" {
  algorithm = "RSA"
  rsa_bits  = 2048
}

locals {
  public_key_lines = split("\n", trimspace(tls_private_key.costfluent.public_key_pem))
  # Snowflake takes the public key on one line, without its first and last lines.
  public_key = join("", slice(local.public_key_lines, 1, length(local.public_key_lines) - 1))
}

resource "snowflake_account_role" "costfluent" {
  name = "COSTFLUENT_BILLING"
}

# Snowflake resets a monitor's quota monthly unless told otherwise.
resource "snowflake_resource_monitor" "costfluent" {
  name            = "COSTFLUENT_MONITOR"
  credit_quota    = 20
  suspend_trigger = 100
}

resource "snowflake_warehouse" "costfluent" {
  name                = "COSTFLUENT_WH"
  warehouse_size      = "XSMALL"
  auto_suspend        = 60
  auto_resume         = "true"
  initially_suspended = true
  resource_monitor    = snowflake_resource_monitor.costfluent.fully_qualified_name
}

resource "snowflake_grant_privileges_to_account_role" "warehouse" {
  account_role_name = snowflake_account_role.costfluent.name
  privileges        = ["USAGE"]
  on_account_object {
    object_type = "WAREHOUSE"
    object_name = snowflake_warehouse.costfluent.name
  }
}

resource "snowflake_service_user" "costfluent" {
  name              = "COSTFLUENT"
  default_role      = snowflake_account_role.costfluent.name
  default_warehouse = snowflake_warehouse.costfluent.name
  rsa_public_key    = local.public_key
}

resource "snowflake_grant_account_role" "user" {
  role_name = snowflake_account_role.costfluent.name
  user_name = snowflake_service_user.costfluent.name
}

# In an account with ORGADMIN enabled instead of an organization account, grant the database roles
# "SNOWFLAKE"."ORGANIZATION_BILLING_VIEWER" and "SNOWFLAKE"."ORGANIZATION_USAGE_VIEWER" with
# snowflake_grant_database_role as ACCOUNTADMIN.
resource "snowflake_grant_application_role" "billing" {
  provider                 = snowflake.globalorgadmin
  application_role_name    = "\"SNOWFLAKE\".\"ORGANIZATION_BILLING_VIEWER\""
  parent_account_role_name = snowflake_account_role.costfluent.name
}

# Reads WAREHOUSE_METERING_HISTORY, so Costfluent shows warehouse cost per warehouse. Without it the
# connection still works, and each day's warehouse cost stays one line per account.
resource "snowflake_grant_application_role" "usage" {
  provider                 = snowflake.globalorgadmin
  application_role_name    = "\"SNOWFLAKE\".\"ORGANIZATION_USAGE_VIEWER\""
  parent_account_role_name = snowflake_account_role.costfluent.name
}

resource "costfluent_provider" "snowflake" {
  key          = "snowflake"
  display_name = "Snowflake"
  credentials = {
    account     = "${var.organization_name}-${var.account_name}"
    username    = snowflake_service_user.costfluent.name
    private_key = tls_private_key.costfluent.private_key_pem_pkcs8
  }

  depends_on = [
    snowflake_grant_account_role.user,
    snowflake_grant_application_role.billing,
    snowflake_grant_application_role.usage,
    snowflake_grant_privileges_to_account_role.warehouse,
  ]
}

resource "costfluent_workspace_provider" "snowflake" {
  workspace_id = var.workspace_id
  provider_id  = costfluent_provider.snowflake.id
}

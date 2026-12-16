---
page_title: "Connecting SaaS sources"
subcategory: ""
description: |-
  One apply per source that creates its least-privilege read credential in the vendor and the Costfluent connection that uses it.
---

# Connecting SaaS sources

Each example below creates, in one `terraform apply`, the read credential a SaaS source needs in the
vendor, with the least access Costfluent reads it with, then the `costfluent_provider` connection
that uses it and the `costfluent_workspace_provider` that shows its cost in a workspace. Each is a
root of its own: the vendor's provider authenticates as its documentation says, and this provider
with `COSTFLUENT_API_KEY`.

The vendor credential and the connection's credentials land in Terraform state, so keep state in an
encrypted backend with restricted access. A key the vendor has not activated yet can fail the
connection's check once: apply again.

Each source's connect guide on [docs.costfluent.com](https://docs.costfluent.com/connect/billing-interfaces)
says what Costfluent reads and with which access. AWS, Azure and Google Cloud connect through the
`costfluent/cost-access` modules instead, and Kubernetes through the agent's Helm chart.

## Datadog

A role holding only `usage_read` and `billing_read`, a service account with that role, an application key of it scoped to the same two permissions, and an API key. [Connect Datadog](https://docs.costfluent.com/connect/datadog).

```terraform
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
```

## Snowflake

A role, an X-Small warehouse under a monthly resource monitor, the key-pair service user `COSTFLUENT` and the organization's `ORGANIZATION_BILLING_VIEWER` and `ORGANIZATION_USAGE_VIEWER` application roles, the second for cost by warehouse. Apply it in the organization account. [Connect Snowflake](https://docs.costfluent.com/connect/snowflake).

```terraform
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
```

## Cloudflare

An account API token holding only Billing Read on the one account. [Connect Cloudflare](https://docs.costfluent.com/connect/cloudflare).

```terraform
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
```

## Scaleway

An IAM application, a policy giving it only the `BillingReadOnly` permission set on the organization, and an API key it bears. [Connect Scaleway](https://docs.costfluent.com/connect/scaleway).

```terraform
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
```

## Confluent Cloud

A service account holding the BillingAdmin role on the organization and a Cloud API key it owns. BillingAdmin is the only role that reads costs, and it can also change the organization's payment details and promotion codes. [Connect Confluent Cloud](https://docs.costfluent.com/connect/confluent-cloud).

```terraform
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
```

## Aiven

An application user and a token of it scoped to `billing:read`. The View billing permission is granted in the Aiven Console between two applies, as the example's comment says. [Connect Aiven](https://docs.costfluent.com/connect/aiven).

```terraform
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
```

## MongoDB Atlas

A service account holding only the Organization Billing Viewer role, and its secret. [Connect MongoDB Atlas](https://docs.costfluent.com/connect/mongodb-atlas).

```terraform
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
```

## Databricks

A service principal with the Databricks SQL access entitlement alone, its OAuth secret, a serverless 2X-Small SQL warehouse it can use, and read on the system billing tables. [Connect Databricks](https://docs.costfluent.com/connect/databricks).

```terraform
# Databricks: a service principal with the Databricks SQL access entitlement alone, an OAuth secret
# of it for 365 days, a serverless 2X-Small SQL warehouse it can use, read on the system billing
# tables, and the connection. Apply it as a user holding the account admin and metastore admin roles.
# The provider cannot give the secret the sql scope; the principal's entitlement and grants still
# hold it to the warehouse and the billing tables.
# Written against the databricks/databricks provider 1.145, its documentation read on 2026-11-27.
# The vendor credential and the connection's credentials land in Terraform state: keep state in an
# encrypted backend with restricted access.
# Creating the connection needs the Owner or Integration owner organization role in Costfluent.
terraform {
  required_providers {
    costfluent = {
      source  = "costfluent/costfluent"
      version = "~> 0.9.0"
    }
    databricks = {
      source  = "databricks/databricks"
      version = "~> 1.145"
    }
  }
}

variable "workspace_id" {
  type        = string
  description = "The Costfluent workspace that shows the cost, such as wsp_0000000000000000000001."
}

variable "workspace_url" {
  type        = string
  description = "The workspace's address, such as https://<workspace>.cloud.databricks.com."
}

provider "databricks" {
  host = var.workspace_url
}

resource "databricks_service_principal" "costfluent" {
  display_name          = "Costfluent"
  databricks_sql_access = true
}

# The secret stops working after a year: replace it before then.
resource "databricks_service_principal_secret" "costfluent" {
  service_principal_id = databricks_service_principal.costfluent.id
  lifetime             = "31536000s"
}

resource "databricks_sql_endpoint" "costfluent" {
  name                      = "Costfluent"
  cluster_size              = "2X-Small"
  max_num_clusters          = 1
  auto_stop_mins            = 1
  enable_serverless_compute = true
}

resource "databricks_permissions" "warehouse" {
  sql_endpoint_id = databricks_sql_endpoint.costfluent.id
  access_control {
    service_principal_name = databricks_service_principal.costfluent.application_id
    permission_level       = "CAN_USE"
  }
}

# databricks_grant changes only this principal's grants, where databricks_grants would replace
# everyone's on the system catalog.
resource "databricks_grant" "system" {
  catalog    = "system"
  principal  = databricks_service_principal.costfluent.application_id
  privileges = ["USE_CATALOG"]
}

resource "databricks_grant" "billing" {
  schema     = "system.billing"
  principal  = databricks_service_principal.costfluent.application_id
  privileges = ["USE_SCHEMA", "SELECT"]
}

resource "costfluent_provider" "databricks" {
  key          = "databricks"
  display_name = "Databricks"
  credentials = {
    workspace_url = var.workspace_url
    warehouse_id  = databricks_sql_endpoint.costfluent.id
    client_id     = databricks_service_principal.costfluent.application_id
    client_secret = databricks_service_principal_secret.costfluent.secret
  }

  depends_on = [databricks_permissions.warehouse, databricks_grant.system, databricks_grant.billing]
}

resource "costfluent_workspace_provider" "databricks" {
  workspace_id = var.workspace_id
  provider_id  = costfluent_provider.databricks.id
}
```

## Oracle Cloud

A user, a group whose only member it is, the policy that lets the group read Oracle's cost report bucket, and an API signing key. [Connect Oracle Cloud](https://docs.costfluent.com/connect/oracle-cloud).

```terraform
# Oracle Cloud: a user, a group whose only member it is, the two cross-tenancy statements that let
# the group read Oracle's cost report bucket, an API signing key, and the connection.
# Written against the oracle/oci provider 9.15, its documentation read on 2026-11-27.
# The vendor credential and the connection's credentials land in Terraform state: keep state in an
# encrypted backend with restricted access.
# Creating the connection needs the Owner or Integration owner organization role in Costfluent.
terraform {
  required_providers {
    costfluent = {
      source  = "costfluent/costfluent"
      version = "~> 0.9.0"
    }
    oci = {
      source  = "oracle/oci"
      version = "~> 9.15"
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

variable "tenancy_ocid" {
  type        = string
  description = "Your tenancy's OCID, which starts with ocid1.tenancy.oc1.."
}

variable "home_region" {
  type        = string
  description = "Your tenancy's home region identifier, such as eu-frankfurt-1."
}

provider "oci" {
  region = var.home_region
}

resource "oci_identity_user" "costfluent" {
  compartment_id = var.tenancy_ocid
  name           = "costfluent"
  description    = "Reads the tenancy's cost reports for Costfluent"
}

resource "oci_identity_group" "costfluent" {
  compartment_id = var.tenancy_ocid
  name           = "costfluent"
  description    = "Costfluent's user alone"
}

resource "oci_identity_user_group_membership" "costfluent" {
  group_id = oci_identity_group.costfluent.id
  user_id  = oci_identity_user.costfluent.id
}

# Oracle reads cross-tenancy statements only in the root compartment. The OCID is the tenancy holding
# Oracle's report bucket, the same for every customer.
resource "oci_identity_policy" "costfluent" {
  compartment_id = var.tenancy_ocid
  name           = "costfluent-cost-reports"
  description    = "Lets Costfluent's group read the tenancy's cost reports"
  statements = [
    "define tenancy usage-report as ocid1.tenancy.oc1..aaaaaaaaned4fkpkisbwjlr56u7cj63lf3wffbilvqknstgtvzub7vhqkggq",
    "endorse group ${oci_identity_group.costfluent.name} to read objects in tenancy usage-report",
  ]
}

# Costfluent needs the private key without a passphrase, because it signs with it on every collection.
resource "tls_private_key" "costfluent" {
  algorithm = "RSA"
  rsa_bits  = 2048
}

resource "oci_identity_api_key" "costfluent" {
  user_id   = oci_identity_user.costfluent.id
  key_value = tls_private_key.costfluent.public_key_pem
}

resource "costfluent_provider" "oracle" {
  key          = "oracle"
  display_name = "Oracle Cloud"
  credentials = {
    tenancy_ocid = var.tenancy_ocid
    user_ocid    = oci_identity_user.costfluent.id
    fingerprint  = oci_identity_api_key.costfluent.fingerprint
    private_key  = tls_private_key.costfluent.private_key_pem_pkcs8
    region       = var.home_region
  }

  depends_on = [oci_identity_policy.costfluent, oci_identity_user_group_membership.costfluent]
}

resource "costfluent_workspace_provider" "oracle" {
  workspace_id = var.workspace_id
  provider_id  = costfluent_provider.oracle.id
}
```

## Akamai Cloud (Linode)

A personal access token with Account Read Only and no other scope. [Connect Akamai Cloud (Linode)](https://docs.costfluent.com/connect/akamai-cloud-linode).

```terraform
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
```

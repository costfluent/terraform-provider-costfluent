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

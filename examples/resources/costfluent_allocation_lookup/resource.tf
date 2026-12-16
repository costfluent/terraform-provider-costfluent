resource "costfluent_workspace" "production" {
  name     = "Production"
  currency = "USD"
}

# Each AWS service's owning team and cost centre. A row tagged team keeps its own tag; a service
# without an entry reads unowned and none. EC2 moved from the platform team to the data team on
# 1 November, so its cost before that day stays with platform.
resource "costfluent_allocation_lookup" "service_owners" {
  workspace_id = costfluent_workspace.production.id
  name         = "Service owners"
  key_field    = "ServiceName"
  filter       = "costs.provider = 'aws'"

  columns = [
    { name = "team", default_value = "unowned", prefer_tag_key = "team" },
    { name = "cost_centre", default_value = "none" },
  ]

  entries = [
    { key = "Amazon EC2", values = ["platform", "CC-100"], valid_until = "2026-11-01" },
    { key = "Amazon EC2", values = ["data", "CC-300"], valid_from = "2026-11-01" },
    { key = "Amazon S3", values = ["data", "CC-300"] },
  ]
}

# The same table kept as a CSV file with the columns account, team and cost_centre.
resource "costfluent_allocation_lookup" "account_owners" {
  workspace_id = costfluent_workspace.production.id
  name         = "Account owners"
  key_field    = "SubAccount"

  columns = [
    { name = "team", default_value = "unowned" },
    { name = "cost_centre", default_value = "none" },
  ]

  entries = [
    for row in csvdecode(file("${path.module}/account-owners.csv")) :
    { key = row.account, values = [row.team, row.cost_centre] }
  ]
}

# Each Google Cloud project's team, kept as a YAML file: a project the file does not name takes the
# first pattern its ID matches.
locals {
  project_teams = yamldecode(file("${path.module}/project-teams.yaml"))
}

resource "costfluent_allocation_lookup" "project_teams" {
  workspace_id = costfluent_workspace.production.id
  name         = "Project teams"
  key_field    = "SubAccount"
  filter       = "costs.provider = 'gcp'"

  columns = [{ name = "team", default_value = "unowned" }]

  entries = [
    for project, team in local.project_teams.projects :
    { key = project, values = [team] }
  ]

  patterns = [
    for rule in local.project_teams.patterns :
    { pattern = rule.pattern, values = [rule.team] }
  ]
}

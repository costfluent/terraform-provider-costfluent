resource "costfluent_workspace" "production" {
  name     = "Production"
  currency = "USD"
}

resource "costfluent_cost_report" "contractors" {
  workspace_id  = costfluent_workspace.production.id
  title         = "Contractor spend"
  date_interval = "last30Days"
}

# The whole organization may view the report, and only its owners change it
resource "costfluent_cost_report_access" "contractors" {
  workspace_id = costfluent_workspace.production.id
  object_id    = costfluent_cost_report.contractors.id

  grants = [
    {
      principal_type = "organization"
      right          = "canView"
    },
  ]
}

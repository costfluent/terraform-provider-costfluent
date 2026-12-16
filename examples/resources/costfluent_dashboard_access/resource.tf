resource "costfluent_team" "finance" {
  name = "Finance"
}

resource "costfluent_dashboard" "payroll" {
  title = "Payroll costs"
}

# Only the finance team and the organization's owners open the payroll dashboard, and the finance
# team may change it; everyone else in the workspace no longer sees it
resource "costfluent_dashboard_access" "payroll" {
  object_id = costfluent_dashboard.payroll.id

  grants = [
    {
      principal_type = "team"
      principal_id   = costfluent_team.finance.id
      right          = "canEdit"
    },
  ]
}

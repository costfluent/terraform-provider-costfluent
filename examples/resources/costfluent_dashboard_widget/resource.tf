resource "costfluent_workspace" "production" {
  name     = "Production"
  currency = "USD"
}

resource "costfluent_dashboard" "engineering" {
  workspace_id = costfluent_workspace.production.id
  title        = "Engineering Costs"
  group_by     = [{ dimension = "Tag", key = "team" }]
}

resource "costfluent_cost_report" "by_service" {
  workspace_id = costfluent_workspace.production.id
  title        = "Spend by service"
}

# A saved cost report drawn as a chart (the default), a table or a KPI
resource "costfluent_dashboard_widget" "spend" {
  workspace_id   = costfluent_workspace.production.id
  dashboard_id   = costfluent_dashboard.engineering.id
  cost_report_id = costfluent_cost_report.by_service.id
  title          = "Spend by service"
  display        = "chart"
  palette        = "muted"
  # Its own year by month beside a dashboard that shows the last 30 days
  range    = { date_interval = "last12Months", date_bin = "month" }
  position = { x = 0, y = 0, w = 8, h = 4 }
}

# The ten services that grew most, the rest folded into Other, beside last period's cost
resource "costfluent_dashboard_widget" "growth" {
  workspace_id   = costfluent_workspace.production.id
  dashboard_id   = costfluent_dashboard.engineering.id
  cost_report_id = costfluent_cost_report.by_service.id
  title          = "Fastest growing services"
  display        = "table"
  table_options = {
    view               = "group"
    sort               = "change"
    top                = 10
    show_previous_cost = true
    show_change        = true
  }
  # Grouped by the dashboard's group_by in place of the report's
  use_dashboard_grouping = true
  position               = { x = 0, y = 4, w = 8, h = 4 }
}

# Words beside the numbers, rendered as markdown emphasis without HTML
resource "costfluent_dashboard_widget" "notes" {
  workspace_id = costfluent_workspace.production.id
  dashboard_id = costfluent_dashboard.engineering.id
  type         = "text"
  title        = "Notes"
  content      = "Compute is *up* after the migration; storage should fall next month."
  position     = { x = 8, y = 0, w = 4, h = 4 }
}

resource "costfluent_budget" "cloud" {
  workspace_id = costfluent_workspace.production.id
  name         = "Cloud budget"
  amount       = "10000"
  currency     = "USD"
  start_date   = "2026-01-01"
}

# A budget's standing this period: its spend against its amount and where it lands at this pace
resource "costfluent_dashboard_widget" "budget" {
  workspace_id = costfluent_workspace.production.id
  dashboard_id = costfluent_dashboard.engineering.id
  type         = "budget"
  budget_id    = costfluent_budget.cloud.id
  title        = "Cloud budget"
  position     = { x = 8, y = 4, w = 4, h = 4 }
}

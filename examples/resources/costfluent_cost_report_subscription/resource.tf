resource "costfluent_workspace" "production" {
  name     = "Production"
  currency = "USD"
}

resource "costfluent_cost_report" "monthly" {
  workspace_id  = costfluent_workspace.production.id
  title         = "Monthly spend"
  date_interval = "last30Days"
}

resource "costfluent_app" "finance" {
  key    = "email"
  name   = "Finance"
  config = jsonencode({ recipients = "finance@example.com" })
}

# Weekly, at 8 o'clock Berlin time
resource "costfluent_cost_report_subscription" "weekly" {
  workspace_id   = costfluent_workspace.production.id
  cost_report_id = costfluent_cost_report.monthly.id
  name           = "Weekly spend"
  schedule_type  = "weekly"
  delivery_hour  = 8
  time_zone      = "Europe/Berlin"
  app_ids        = [costfluent_app.finance.id]
}

# The first Monday of each month, opening with the figures, then what moved by service and account
resource "costfluent_cost_report_subscription" "monthly_review" {
  workspace_id   = costfluent_workspace.production.id
  cost_report_id = costfluent_cost_report.monthly.id
  name           = "Monthly review"
  schedule_type  = "monthly"
  day_of_week    = "monday"
  week_of_month  = "first"
  app_ids        = [costfluent_app.finance.id]

  blocks = [
    { kind = "summary" },
    {
      kind       = "changes"
      group_by   = [{ dimension = "ServiceName" }, { dimension = "SubAccount" }]
      min_amount = "100"
      direction  = "increases"
    },
    { kind = "text", text = "Questions about {report}? Reply to this message." },
  ]
}

# Every Monday, the open findings of a saved savings view from the Savings page
resource "costfluent_cost_report_subscription" "savings" {
  workspace_id   = costfluent_workspace.production.id
  cost_report_id = costfluent_cost_report.monthly.id
  name           = "Top savings"
  schedule_type  = "weekly"
  app_ids        = [costfluent_app.finance.id]

  blocks = [
    { kind = "savings", savings_view_id = "svw_5d2a8e1c7b3f90a46e1d27" },
  ]
}

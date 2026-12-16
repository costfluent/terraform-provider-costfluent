# The same amount every month from the start date; interval_count and interval_unit default to
# one month.
resource "costfluent_budget" "monthly" {
  name       = "Monthly Cloud Budget"
  amount     = "10000"
  currency   = "EUR"
  start_date = "2026-01-01"

  # The cost the budget counts: billed, effective (the default), list or contracted. Its spend,
  # forecast and thresholds all count it. A budget over a saved cost report counts its report's.
  cost_amount = "billed"

  # Alert thresholds, as percentages of the current period's amount: the actual ones, held against
  # the spend so far, lowest first, then the forecast ones, which notify once a period when the
  # forecast for the period's end reaches them. When several are crossed at once, each channel hears
  # once, about the highest crossed threshold that names it. Changing them updates the budget in
  # place.
  alerts = [
    { threshold_percent = 50 },
    { threshold_percent = 80 },
    { threshold_percent = 100 },
    { threshold_percent = 100, basis = "forecast" },
  ]

  # Notification channels every threshold delivers to, by ID.
  app_ids = ["app_AAAAAAAAAAAAAAAAAAAAAA"]
}

# Each threshold sends to its own channels: the team's Slack hears 50%, finance's email 100%.
# A threshold that names none sends only the in-product notification. Conflicts with app_ids.
resource "costfluent_budget" "routed" {
  name       = "Routed Cloud Budget"
  amount     = "10000"
  currency   = "EUR"
  start_date = "2026-01-01"

  alerts = [
    { threshold_percent = 50, app_ids = ["app_BBBBBBBBBBBBBBBBBBBBBB"] },
    { threshold_percent = 80 },
    { threshold_percent = 100, app_ids = ["app_CCCCCCCCCCCCCCCCCCCCCC"] },
  ]
}

resource "costfluent_segment" "platform" {
  workspace_id = "wsp_abc123"
  team_label   = "Platform"
  product      = "Core API"
  cost_centre  = "CC-1001"
}

# A budget that tracks one allocation segment's cost, a quarter at a time, with an amount for each
# quarter. After the last one, the last amount carries on.
resource "costfluent_budget" "platform" {
  workspace_id   = "wsp_abc123"
  name           = "Platform quarterly"
  currency       = "EUR"
  start_date     = "2026-01-01"
  interval_count = 3
  interval_unit  = "month"
  segment_id     = costfluent_segment.platform.id

  periods = [
    { start_date = "2026-01-01", end_date = "2026-03-31", amount = "25000" },
    { start_date = "2026-04-01", end_date = "2026-06-30", amount = "27500" },
  ]
}

resource "costfluent_cost_report" "production_compute" {
  workspace_id = "wsp_abc123"
  title        = "Production compute"
  filter       = jsonencode([{ field = "ServiceName", operator = "In", values = ["Amazon EC2"] }])
}

# A budget that counts what one saved cost report counts: its filter, virtual tags and money
# settings. A report carries at most one cost budget and one usage budget.
resource "costfluent_budget" "production_compute" {
  workspace_id   = "wsp_abc123"
  name           = "Production compute"
  amount         = "8000"
  currency       = "EUR"
  cost_report_id = costfluent_cost_report.production_compute.id
}

resource "costfluent_cost_report" "ai_spend" {
  workspace_id = "wsp_abc123"
  title        = "AI spend"
}

# A usage budget counts one usage unit on a saved cost report's rows instead of money: five million
# tokens a month. Its amounts are quantities in usage_unit; currency is still required, and nothing
# the budget counts is in it.
resource "costfluent_budget" "ai_tokens" {
  workspace_id   = "wsp_abc123"
  name           = "AI tokens"
  measure        = "usage"
  usage_unit     = "Tokens"
  amount         = "5000000"
  currency       = "EUR"
  cost_report_id = costfluent_cost_report.ai_spend.id
}

resource "costfluent_team" "payments" {
  name = "Payments"
}

# A budget split by service into lines, each with its own amount, owning team and channels.
# "Everything else" is each month's amount minus its lines, so no cost of the workspace escapes it.
# With carry_on false the budget ends after its last stored period.
resource "costfluent_budget" "by_service" {
  workspace_id = "wsp_abc123"
  name         = "Cloud by service"
  amount       = "20000"
  currency     = "EUR"
  start_date   = "2026-01-01"
  carry_on     = false

  split = { dimension = "serviceName" }
  lines = [
    { value = "Amazon EC2", amount = "9000", team_id = costfluent_team.payments.id, app_ids = ["app_AAAAAAAAAAAAAAAAAAAAAA"] },
    { value = "Amazon RDS", amount = "4000" },
  ]
}

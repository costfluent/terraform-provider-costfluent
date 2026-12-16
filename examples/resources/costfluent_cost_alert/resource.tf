# Absolute threshold on one provider's cost
resource "costfluent_cost_alert" "high_spend" {
  name            = "High Daily Spend"
  threshold_type  = "absolute"
  threshold_value = "1000"
  provider_ids    = ["prv_abc123"]
}

# A team's spend on contracted cost, which holds steady when a commitment discount moves
resource "costfluent_cost_alert" "team_contracted" {
  name            = "Platform team contracted spend"
  threshold_type  = "absolute"
  threshold_value = "500"
  filter          = "costs.tags['team'] = 'platform'"
  amount          = "contracted"
}

# Growth against the previous week, narrowed by a filter, evaluated every 6 hours (paused)
resource "costfluent_cost_alert" "ec2_growth" {
  name                         = "EC2 week-over-week growth"
  threshold_type               = "percentageIncrease"
  threshold_value              = "20"
  comparison_period            = "previousWeek"
  filter                       = "costs.service = 'Amazon EC2'"
  evaluation_frequency_minutes = 360
  is_paused                    = true
}

# Week-over-week growth whose message lists the top regions and the services that rose most
resource "costfluent_cost_alert" "growth_with_breakdowns" {
  name              = "Week-over-week growth, broken down"
  threshold_type    = "percentageIncrease"
  threshold_value   = "15"
  comparison_period = "previousWeek"

  blocks = [
    { kind = "topGroups", limit = 5, group_by = [{ dimension = "Region" }] },
    { kind = "changes", group_by = [{ dimension = "ServiceName" }], direction = "increases" },
  ]
}

# Any service up 20 % over a rolling 7 days against the 7 days before, each service alone
resource "costfluent_cost_alert" "any_service_up" {
  name            = "Any service up 20 % week over week"
  threshold_type  = "condition"
  threshold_value = "20"
  severity        = "critical"

  condition = {
    rolling_days = 7
    compare      = "shiftDays"
    shift_days   = 7
    direction    = "rise"
    by           = "percent"
    measure      = "cost"
  }

  group_by = {
    dimension = "ServiceName"
  }
}

# Each team's daily cost against its own usual day, telling every team that stands out
resource "costfluent_cost_alert" "team_stands_out" {
  name            = "A team standing out"
  threshold_type  = "anomaly"
  threshold_value = "0"

  group_by = {
    dimension = "Tag"
    key       = "team"
  }
}

# Cost per 1,000 requests in the EU over the last seven settled days, above 0.002
resource "costfluent_cost_alert" "cost_per_request" {
  name                   = "Cost per 1,000 EU requests"
  threshold_type         = "unitCostAbove"
  threshold_value        = "0.002"
  unit_cost_metric_id    = "bmt_abc123"
  unit_cost_label_filter = [{ key = "region", values = ["eu"] }]
  unit_cost_scale        = 1000
}

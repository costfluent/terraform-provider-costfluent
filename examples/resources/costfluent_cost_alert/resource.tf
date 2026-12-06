# Absolute threshold on one provider's cost
resource "costfluent_cost_alert" "high_spend" {
  name            = "High Daily Spend"
  threshold_type  = "absolute"
  threshold_value = "1000"
  provider_ids    = ["prv_abc123"]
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

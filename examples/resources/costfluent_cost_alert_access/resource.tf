variable "finops_lead_user_id" {
  type        = string
  description = "User ID (usr_) of the member who manages the alert."
}

resource "costfluent_cost_alert" "daily_spend" {
  name            = "Daily spend"
  threshold_type  = "absolute"
  threshold_value = "500"
}

# Only the FinOps lead and the organization's owners see and change the alert
resource "costfluent_cost_alert_access" "daily_spend" {
  object_id = costfluent_cost_alert.daily_spend.id

  grants = [
    {
      principal_type = "user"
      principal_id   = var.finops_lead_user_id
      right          = "canManage"
    },
  ]
}

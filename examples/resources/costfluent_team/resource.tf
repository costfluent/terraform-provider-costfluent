# A team its members are added to in the console; costfluent_team_workspace_access grants it workspaces
resource "costfluent_team" "platform" {
  name        = "Platform"
  description = "Runs the shared Kubernetes clusters"

  # An anomaly whose increase is mostly one of the team's segments also goes here, unless that
  # segment names channels of its own.
  anomaly_app_ids = ["app_7c1e9a4d2b6f08e35a9c41"]
}

# A team its members are added to in the console; costfluent_team_workspace_access grants it workspaces
resource "costfluent_team" "platform" {
  name        = "Platform"
  description = "Runs the shared Kubernetes clusters"
}

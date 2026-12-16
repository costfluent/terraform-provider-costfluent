resource "costfluent_workspace" "production" {
  name     = "Production"
  currency = "USD"
}

# A segment is what an allocation rule claims cost for: a team, a product and a cost centre.
# The matching lives on ordered allocation rules, not here.
resource "costfluent_segment" "checkout_platform" {
  workspace_id = costfluent_workspace.production.id

  # Name the team row when it exists, or a label when it does not — one or the other, never both.
  team_id     = "team_0f8c2d71b4e6a93c5d27e1"
  product     = "Checkout"
  cost_centre = "CC-1001"
}

resource "costfluent_segment" "data_platform" {
  workspace_id = costfluent_workspace.production.id

  team_label  = "Data Platform"
  product     = "Ingestion"
  cost_centre = "CC-1002"

  # An anomaly whose increase is mostly this segment's also goes to these channels.
  anomaly_app_ids = ["app_7c1e9a4d2b6f08e35a9c41"]
}

# The workspace's unlabelled shared-cost bucket. It names no team, product or cost centre: its cost
# is spread across direct segments in proportion to their direct cost.
resource "costfluent_segment" "shared" {
  workspace_id = costfluent_workspace.production.id
  is_shared    = true
}

# A labelled shared pool split by fixed percents, which sum to exactly 100. The last target takes
# the rounding residual, so order matters. method = "even" gives each target the same share and
# takes no percents. Allocation is evaluated at query time, so changing a split restates every past
# month.
resource "costfluent_segment" "cluster" {
  workspace_id = costfluent_workspace.production.id
  is_shared    = true
  label        = "Kubernetes cluster"

  split = {
    method = "percent"
    targets = [
      { segment_id = costfluent_segment.checkout_platform.id, percent = 60 },
      { segment_id = costfluent_segment.data_platform.id, percent = 40 },
    ]
  }
}

# A shared pool split day by day by a business metric's usage. Each value of the metric's
# label_column is a label, and a label goes to the first target whose name or match_values take it,
# compared without case, or whose match_pattern matches it, case as written unless it starts with
# (?i). Usage whose label no target takes leaves its cost unallocated. A metric split names at least one target and no percents.
resource "costfluent_segment" "api_gateway" {
  workspace_id = costfluent_workspace.production.id
  is_shared    = true
  label        = "API gateway"

  split = {
    method       = "metric"
    metric_id    = "bmt_4b1e9c0d7a2f6e3851c09d"
    label_column = "team"
    targets = [
      { segment_id = costfluent_segment.checkout_platform.id, match_values = ["checkout", "payments"] },
      { segment_id = costfluent_segment.data_platform.id, match_pattern = "^data-" },
    ]
  }
}

# A shared cluster split by a usage metric labelled by team, cluster and node pool. join_keys weigh
# each cost row only by the usage of its own cluster and node pool, so a team that ran in one pool
# is charged nothing of another, and label_pattern reads "checkout-eu" as "checkout". A row whose
# group has no usage stays unallocated, and the coverage names that group.
resource "costfluent_segment" "kubernetes" {
  workspace_id = costfluent_workspace.production.id
  is_shared    = true
  label        = "Kubernetes"

  split = {
    method        = "metric"
    metric_id     = "bmt_7c2d5e8f1a4b9c0d3e6f21"
    label_column  = "team"
    label_pattern = "^([a-z]+)-"
    join_keys = [
      { field = "cluster", label_column = "cluster" },
      { field = "nodePool", label_column = "node_pool" },
    ]
    targets = [
      { segment_id = costfluent_segment.checkout_platform.id, match_values = ["checkout"] },
      { segment_id = costfluent_segment.data_platform.id, match_values = ["data"] },
    ]
  }
}

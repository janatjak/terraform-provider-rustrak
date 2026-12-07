# Check the API's health endpoint every minute; open an issue after three
# failed checks in a row.
resource "rustrak_uptime_monitor" "api" {
  project_id       = rustrak_project.api.id
  name             = "API health"
  url              = "https://api.example.com/health"
  interval_seconds = 60
  timeout_ms       = 5000
}

# A check that needs credentials. Headers are write-only: they are sent to
# Rustrak but never stored in state. Bump headers_wo_version after changing
# them.
resource "rustrak_uptime_monitor" "admin" {
  project_id         = rustrak_project.api.id
  name               = "Admin login"
  environment        = "staging"
  url                = "https://admin.staging.example.com/login"
  method             = "HEAD"
  interval_seconds   = 300
  timeout_ms         = 10000
  downtime_threshold = 2
  headers_wo         = { Authorization = "Bearer ${var.monitor_token}" }
  headers_wo_version = 1
}

# Healthy only when the answer is a 200 and its JSON body says so. With an
# assertion, a 2xx status alone is no longer enough.
resource "rustrak_uptime_monitor" "status" {
  project_id       = rustrak_project.api.id
  name             = "API status"
  url              = "https://api.example.com/status"
  interval_seconds = 300
  timeout_ms       = 5000

  assertion = jsonencode({
    root = {
      op = "and"
      children = [
        { op = "status_code_check", value = 200, operator = { cmp = "equals" } },
        {
          op       = "json_path"
          value    = "$.status"
          operator = { cmp = "equals" }
          operand  = { jsonpath_op = "literal", value = "ok" }
        },
      ]
    }
  })
}

variable "monitor_token" {
  type      = string
  sensitive = true
}

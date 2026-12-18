resource "rustrak_project" "api" {
  name     = "API"
  slug     = "api"
  platform = "python-django"

  # Optional settings; leaving one out clears it.
  rate_limit_per_minute = 600
  resolve_age_hours     = 72
  disabled_products     = ["agents"]

  # Keep the client's IP address out of what the project stores.
  scrub_ip_addresses = true

  # Do not open issues for rage clicks found in session replays.
  replay_rage_click_issues = false
}

# Pass the DSN to the application, for example as an environment variable.
output "api_dsn" {
  value = rustrak_project.api.dsn
}

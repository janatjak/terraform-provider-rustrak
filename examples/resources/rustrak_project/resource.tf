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

  # Rustrak filters passwords, tokens and the like by default. Filter these keys
  # too, and keep everything under extra.order. Avoid short names: a value that
  # contains one is filtered as well.
  sensitive_fields = ["birth_number", "id_card_number"]
  safe_fields      = ["extra.order.**"]

  # Rules of your own, in the format of Sentry's relayPiiConfig.
  relay_pii_config = jsonencode({
    rules = {
      order = {
        type      = "pattern"
        pattern   = "ORD-\\d+"
        redaction = { method = "replace", text = "[order]" }
      }
    }
    applications = {
      "$message" = ["order"]
      "$string"  = ["@email:mask"]
    }
  })

  # Do not open issues for rage clicks found in session replays.
  replay_rage_click_issues = false
}

# Pass the DSN to the application, for example as an environment variable.
output "api_dsn" {
  value = rustrak_project.api.dsn
}

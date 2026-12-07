# Open an issue when checkout's 95th percentile stays above half a second
# over five minutes in production.
resource "rustrak_metric_monitor" "checkout" {
  project_id     = rustrak_project.api.id
  name           = "Slow checkout"
  metric_name    = "checkout.duration"
  metric_type    = "distribution"
  metric_unit    = "millisecond"
  aggregate      = "p95"
  environment    = "production"
  window_minutes = 5
  comparison     = "above"
  threshold      = 500
}

# Open an issue when fewer than ten signups arrive in an hour.
resource "rustrak_metric_monitor" "signups" {
  project_id     = rustrak_project.api.id
  name           = "Few signups"
  metric_name    = "signups"
  metric_type    = "counter"
  aggregate      = "sum"
  window_minutes = 60
  comparison     = "below"
  threshold      = 10
}

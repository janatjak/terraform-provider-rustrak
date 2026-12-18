# Notify on new errors in production, by email and in Slack.
resource "rustrak_alert_rule" "api_new_errors" {
  project_id       = rustrak_project.api.id
  name             = "New errors"
  alert_types      = ["new_issue"]
  min_level        = "error"
  environments     = ["production"]
  cooldown_minutes = 30

  channels = [
    {
      channel_id = rustrak_alert_channel.mail.id
      email      = { recipients = ["ops@example.com"] }
    },
    {
      channel_id = rustrak_alert_channel.slack.id
      slack      = { channel = "#api-alerts" }
    },
  ]
}

# Regressions and resolutions go to the on-call webhook with the channel's
# own routing.
resource "rustrak_alert_rule" "api_regressions" {
  project_id  = rustrak_project.api.id
  name        = "Regressions and resolutions"
  alert_types = ["regression", "resolved"]

  channels = [
    { channel_id = rustrak_alert_channel.ops_webhook.id },
  ]
}

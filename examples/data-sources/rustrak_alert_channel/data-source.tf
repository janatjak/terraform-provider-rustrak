# Look up a channel managed elsewhere, for example to use it in alert rules.
data "rustrak_alert_channel" "slack" {
  name = "Slack"
}

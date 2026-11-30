# A signed webhook. Secrets are write-only: they are sent to Rustrak but never
# stored in state. Bump secrets_wo_version after rotating them.
resource "rustrak_alert_channel" "ops_webhook" {
  name = "Ops webhook"

  webhook = {
    url        = "https://ops.example.com/rustrak"
    secret_wo  = var.webhook_secret
    headers_wo = { Authorization = "Bearer ${var.ops_token}" }
  }

  secrets_wo_version = 1
}

# Email through the instance's SMTP settings; recipients are set per alert rule.
resource "rustrak_alert_channel" "mail" {
  name  = "Mail"
  email = {}
}

# Slack with a bot token and a default channel.
resource "rustrak_alert_channel" "slack" {
  name = "Slack"

  slack_bot = {
    token_wo = var.slack_bot_token
    channel  = "#alerts"
  }
}

variable "webhook_secret" {
  type      = string
  sensitive = true
}

variable "ops_token" {
  type      = string
  sensitive = true
}

variable "slack_bot_token" {
  type      = string
  sensitive = true
}

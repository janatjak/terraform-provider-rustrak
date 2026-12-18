terraform {
  required_providers {
    rustrak = {
      source  = "janatjak/rustrak"
      version = "~> 0.3"
    }
  }
}

# Endpoint and token from RUSTRAK_ENDPOINT and RUSTRAK_TOKEN.
provider "rustrak" {}

resource "rustrak_project" "api" {
  name     = "API"
  platform = "python-django"
}

resource "rustrak_alert_channel" "slack" {
  name = "Slack"

  slack_bot = {
    token_wo = var.slack_bot_token
    channel  = "#alerts"
  }
}

resource "rustrak_alert_rule" "api_errors" {
  project_id  = rustrak_project.api.id
  name        = "New errors in production"
  alert_types = ["new_issue"]
  min_level   = "error"

  environments = ["production"]

  channels = [
    { channel_id = rustrak_alert_channel.slack.id },
  ]
}

resource "rustrak_cron_monitor" "nightly_backup" {
  project_id = rustrak_project.api.id
  name       = "Nightly backup"
  crontab    = "0 3 * * *"
  timezone   = "Europe/Prague"
}

resource "rustrak_retention" "this" {
  events_days       = 90
  transactions_days = 30
  logs_days         = 14
}

variable "slack_bot_token" {
  type      = string
  sensitive = true
}

output "api_dsn" {
  value = rustrak_project.api.dsn
}

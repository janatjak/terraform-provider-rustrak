---
page_title: "Getting started with a self-hosted Rustrak"
subcategory: ""
description: |-
  Give the provider an API token, set up projects, alerting, cron monitors and retention, and avoid fighting rustrak.toml.
---

# Getting started with a self-hosted Rustrak

## An API token

The provider talks to the Rustrak API with a token. Three ways to get one:

- **In the dashboard**, under API tokens. Give it only the permissions the configuration needs (see below).
- **On a new instance**, set `RUSTRAK_BOOTSTRAP_TOKEN` on the server to 40 lowercase hex characters, for example from `openssl rand -hex 20`. When the database has no token yet, Rustrak stores that value as an instance token with every permission.
- **In `rustrak.toml`**, the bootstrap file Rustrak applies at every start (`RUSTRAK_CONFIG`), which can declare tokens with fixed values.

Pass the token through the `RUSTRAK_TOKEN` environment variable or an ephemeral value rather than writing it into the configuration.

If the same configuration also deploys the Rustrak server, its URL and token are unknown until that deployment exists. Deploy the server in one configuration and manage its contents in another.

## Permissions

Rustrak grants permissions per resource and action (`<resource>:<action>`). What each part of the provider needs:

| Provider resource | Rustrak permissions |
| --- | --- |
| `rustrak_project` | `projects:create` to create, `project:read`, `project:update` and `project:delete` on the project; `client-keys:read` to see the DSN |
| `rustrak_alert_channel` | `integrations:read`, `integrations:create`, `integrations:update`, `integrations:delete` |
| `rustrak_alert_rule` | `alert-rules:*` on the project; a routing URL other than the channel's own also needs `integrations:update` |
| `rustrak_monitor` | `monitors:*` on the project |
| `rustrak_retention` | `storage:read` and `storage:update` |

## A complete example

```terraform
terraform {
  required_providers {
    rustrak = {
      source  = "janatjak/rustrak"
      version = "~> 0.1"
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
  project_id = rustrak_project.api.id
  name       = "New errors in production"
  alert_type = "new_issue"
  min_level  = "error"

  environments = ["production"]

  channels = [
    { channel_id = rustrak_alert_channel.slack.id },
  ]
}

resource "rustrak_monitor" "nightly_backup" {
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
```

## rustrak.toml and this provider

Rustrak applies `rustrak.toml` at every start. Projects and tokens declared there are put back the way the file says, whatever the provider changed. Manage each object in one place: either in `rustrak.toml` or with this provider, never both.

## Secrets

Alert channel secrets (webhook signing secrets and headers, SMTP passwords, Slack bot tokens) are write-only attributes: they are sent to Rustrak on every create and update but never stored in state, and the provider never reads them back (Rustrak 0.36.1 and later no longer return them at all). Because a change to a secret cannot be detected, change `secrets_wo_version` whenever you rotate one.

The configuration is the only source of the secrets: a secret left out of it is cleared on the next update of the channel. After importing a channel, add its secrets to the configuration before changing anything else about it.

Everything else the provider stores in state is not secret, except that state files also hold your project DSNs. Use [state encryption](https://opentofu.org/docs/language/state/encryption/) if your state is stored where others can read it.

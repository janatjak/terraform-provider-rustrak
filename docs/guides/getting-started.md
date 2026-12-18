---
page_title: "Getting started with a self-hosted Rustrak"
subcategory: ""
description: |-
  Give the provider an API token, set up projects, alerting, cron, uptime and metric monitors, retention and tokens for other tools, and avoid fighting rustrak.toml.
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
| `rustrak_project` | `projects:create` to create, through a token not limited to chosen projects (Rustrak does not add a new project to such a token's list, so the token could never reach it); `project:update` and `project:delete` on the project (seeing it needs no permission); `client-keys:read` to see the DSN and to set `forward_dsn` or `forward_enabled` |
| `rustrak_alert_channel` | `integrations:read`, `integrations:create`, `integrations:update`, `integrations:delete` |
| `rustrak_alert_rule` | `alert-rules:*` on the project; a routing URL other than the channel's own also needs `integrations:update` |
| `rustrak_cron_monitor` | `monitors:*` on the project |
| `rustrak_uptime_monitor` | `uptime:*` on the project |
| `rustrak_metric_monitor` | `monitors:*` and `metrics:read` on the project |
| `rustrak_retention` | `storage:read` and `storage:update` |
| `rustrak_role` | `roles:read`, `roles:create`, `roles:update`, `roles:delete`, plus every permission the role gives or takes away |
| `rustrak_team_member` | `users:create`, `users:read`, `users:update` to change the role and `users:delete`; an `admin` account needs a token with every permission on the whole instance, and a token cannot delete its own user |
| `rustrak_project_member` | `users:read`, and `project-members:update` on the project, plus every permission of the roles it gives or takes away; a token cannot change its own user's roles |
| `rustrak_api_token` | `api-tokens:create`, `api-tokens:read` and `api-tokens:delete`, plus every permission and project the new token gets |

## A complete example

```terraform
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
```

## rustrak.toml and this provider

Rustrak applies `rustrak.toml` at every start. Projects and tokens declared there are put back the way the file says, whatever the provider changed. Manage each object in one place: either in `rustrak.toml` or with this provider, never both.

## API tokens for other tools

`rustrak_api_token` creates tokens for CI jobs and other tools. The token the provider uses creates them, which shapes how they behave:

- A new token never holds more than the provider's token. Permissions, projects and an expiry it leaves out are taken from it.
- Revoking or rotating the provider's token, including a token rotated in `rustrak.toml`, revokes every token it created. The next apply creates new ones, with new values.
- A token created through the bootstrap token belongs to nobody, like the bootstrap token itself, so it cannot invite people.
- Rustrak shows a token's value only when it creates it, so the value is kept in state.

Rustrak cannot change a token: any change to its attributes replaces it. To rotate one on a schedule, derive its expiry from a `time_rotating` resource. When the rotation is due, the new expiry replaces the token:

```terraform
resource "time_rotating" "ci" {
  rotation_days = 90
}

resource "rustrak_api_token" "ci" {
  description = "CI uploads"
  permissions = [{ resource = "source-maps", action = "create" }]

  # Still valid for a week if no apply runs when the rotation is due.
  expires_at = timeadd(time_rotating.ci.rotation_rfc3339, "168h")
}
```

## Secrets

Alert channel secrets (webhook signing secrets and headers, SMTP passwords, Slack bot tokens) are write-only attributes: they are never stored in state, Rustrak never returns them, and the provider never reads them back. They are sent when a channel is created and whenever `secrets_wo_version` changes; every other update leaves the stored secrets as they are, so renaming an imported channel does not touch secrets set in the dashboard.

- To rotate a secret, change its value and `secrets_wo_version`.
- To remove a secret, delete it from the configuration and change `secrets_wo_version`.

Uptime monitor request headers (`headers_wo`) work the same way with `headers_wo_version`. They are also sent when the monitor's URL moves to another scheme, host or port: Rustrak does not carry stored headers to another origin.

To hand a secret to the application that verifies webhook signatures, generate it in the configuration and output its source, not the channel attribute (which is always null in state):

```terraform
resource "random_password" "webhook_secret" {
  length  = 40
  special = false
}

resource "rustrak_alert_channel" "ops" {
  name = "Ops"

  webhook = {
    url       = "https://ops.example.com/rustrak"
    secret_wo = random_password.webhook_secret.result
  }
}

output "webhook_secret" {
  value     = random_password.webhook_secret.result
  sensitive = true
}
```

`random_password` keeps its result in state; that is what makes the output possible.

Everything else the provider stores in state is not secret, except that state files also hold your project DSNs and the Sentry DSNs they forward to (`forward_dsn`), Slack incoming webhook URLs, the values of `rustrak_api_token`, alert rule `extra_headers`, and any token written into a URL's query string. Send credentials in a write-only attribute instead: `headers_wo` for an uptime monitor, `secret_wo` or `headers_wo` for a webhook channel. Use [state encryption](https://opentofu.org/docs/language/state/encryption/) if your state is stored where others can read it.

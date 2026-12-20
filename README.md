# Rustrak provider for OpenTofu and Terraform

Manages a self-hosted [Rustrak](https://github.com/rustrak/rustrak) instance (the Sentry-compatible error tracker) as code.

- **OpenTofu first:** developed and tested primarily with OpenTofu 1.12 or later; Terraform 1.12 or later works too.
- **Rustrak 0.40.2 or later.** The provider checks the server version and warns on older servers.
- Built on [terraform-plugin-framework](https://github.com/hashicorp/terraform-plugin-framework), plugin protocol 6.

| Resource | Data source | Manages |
| --- | --- | --- |
| `rustrak_project` | `rustrak_project` | Projects and their DSNs, rate limits, automatic resolving, disabled products |
| `rustrak_alert_channel` | `rustrak_alert_channel` | Webhook, custom webhook, email and Slack channels, with write-only secrets |
| `rustrak_alert_rule` | | When a project notifies which channels |
| `rustrak_cron_monitor` | | Cron monitors |
| `rustrak_uptime_monitor` | | Uptime monitors: a URL checked on an interval, with write-only request headers |
| `rustrak_metric_monitor` | | Metric monitors: an application metric read over a window against a threshold |
| `rustrak_retention` | | Retention windows and the cleanup schedule |
| `rustrak_role` | `rustrak_role` | Roles: named sets of permissions |
| `rustrak_project_member` | | The roles a person holds on a project |
| `rustrak_api_token` | | API tokens for CI and other tools, created by the provider's token |
| `rustrak_team_member` | `rustrak_team_member` | Accounts of people who sign in through single sign-on, created before their first sign-in; the data source finds a user by email address |
| | `rustrak_team_members` | Every user, for example to import the accounts that already exist |
| | `rustrak_server` | Version of the connected instance |

Start with the [getting started guide](docs/guides/getting-started.md). For people who sign in through an identity provider, see [members who sign in through single sign-on](docs/guides/single-sign-on.md).

> **Status:** before 1.0, a minor version may still change the schema; [`CHANGELOG.md`](CHANGELOG.md) says what changed.

## Usage

```hcl
terraform {
  required_providers {
    rustrak = {
      source  = "janatjak/rustrak"
      version = "~> 0.3"
    }
  }
}

provider "rustrak" {
  endpoint = "https://rustrak.example.com" # or RUSTRAK_ENDPOINT
  # token from RUSTRAK_TOKEN
}

data "rustrak_server" "this" {}
```

The documentation for every resource and data source lives in [`docs/`](docs/) and on the [OpenTofu Registry](https://search.opentofu.org/provider/janatjak/rustrak/latest) and the [Terraform Registry](https://registry.terraform.io/providers/janatjak/rustrak/latest/docs).

## Development

Tool versions are pinned in [`mise.toml`](mise.toml) (Go, golangci-lint, GoReleaser, changie, OpenTofu). Run `mise install` once; prefix commands with `mise x --` if mise is not activated in your shell.

| Command | What it does |
| --- | --- |
| `make build` | Builds the provider. |
| `make lint` | Runs golangci-lint. |
| `make test` | Unit tests (they start the provider through `tofu` too). |
| `make rustrak-up` / `make rustrak-down` | Starts / removes a disposable Rustrak container for acceptance tests (`docker-compose.test.yml`). |
| `make testacc` | Acceptance tests with OpenTofu against that container. `make testacc-terraform` runs them with Terraform. |
| `make generate` | Regenerates the API client and the docs. CI fails when the committed files differ. |
| `make api-pin RUSTRAK_TAG=vX.Y.Z` | Moves to a newer Rustrak API and regenerates the client. |

Run a single test with `go test`, for example:

```sh
make rustrak-up
TF_ACC=1 TF_ACC_TERRAFORM_PATH=$(command -v tofu) TF_ACC_PROVIDER_HOST=registry.opentofu.org \
  TF_ACC_PROVIDER_NAMESPACE=janatjak RUSTRAK_ENDPOINT=http://localhost:18080 \
  RUSTRAK_TOKEN=0123456789abcdef0123456789abcdef01234567 \
  go test -count=1 ./internal/services/server -run TestAccServerDataSource -v
```

### The Rustrak API client

`internal/client/rustrakapi` is generated with [oapi-codegen](https://github.com/oapi-codegen/oapi-codegen) from Rustrak's OpenAPI document. That document is licensed AGPL-3.0-only, so it is **not** part of this repository: [`api/openapi.url`](api/openapi.url) points to it at a pinned Rustrak tag, [`api/openapi.sha256`](api/openapi.sha256) verifies the download, and descriptions and examples are stripped before generation, so the generated code holds only names and types.

### Changelog and releases

Every user-facing change gets an entry: `changie new`. A release is `changie batch <version>`, `changie merge`, a commit, and a pushed `vX.Y.Z` tag; the release workflow builds and signs the artifacts with GoReleaser.

## License

[MPL-2.0](LICENSE).

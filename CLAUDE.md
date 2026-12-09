# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Project

OpenTofu/Terraform provider for [Rustrak](https://github.com/rustrak/rustrak), a self-hosted, Sentry-compatible error tracker. Repository `github.com/janatjak/terraform-provider-rustrak`, registry address `janatjak/rustrak`, license MPL-2.0.

**OpenTofu is the primary target**, Terraform is supported second. Everything in the repository is in English: code, comments, docs, changelog entries and commit messages.

## Hard constraints

- Minimum versions: OpenTofu 1.12, Terraform 1.12, Rustrak 0.38.2. Each Rustrak release adds fields or endpoints the provider uses (0.38 added metrics retention, uptime assertions, an issue type condition and Sentry forwarding, 0.38.2 accounts created ahead of their first SSO sign-in); an older server drops the ones it does not know, so the provider tracks one minimum instead of gating fields by version.
- Use only provider features OpenTofu actually calls: protocol 6, resource identity, write-only attributes, ephemeral resources, provider-defined functions, `MoveResourceState`. **Never** list resources, actions, deferred actions or `provider_meta`: OpenTofu ignores them.
- `terraform-plugin-framework` only. No `terraform-plugin-sdk/v2` (golangci `depguard` blocks it) and no HashiCorp codegen (`terraform-plugin-codegen-*`, tech preview).
- Nested attributes (`webhook = { … }`), not blocks.
- Provider-defined functions must not depend on provider configuration: OpenTofu configures the provider before calling a function, Terraform does not.
- Rustrak's `openapi.json` is AGPL-3.0-only: **never commit it**. It is referenced by a URL pinned to a Rustrak tag (`api/openapi.url`) and verified by checksum (`api/openapi.sha256`); the download location is gitignored.
- `endpoint` is required; there is no default host.

## Commands

`mise.toml` pins Go, golangci-lint, GoReleaser, changie and OpenTofu. When mise is not activated in the shell, prefix commands with `mise x --` (e.g. `mise x -- make test`).

- `make build`, `make lint` (root and `tools/` modules), `make fmt` (gofumpt + gci via `golangci-lint fmt`, `tofu fmt` for examples)
- `make test`: unit tests. Provider-level unit tests (`internal/provider`) start the provider through `tofu` against an `httptest` fake, so a CLI must be on PATH; the Makefile exports `TF_ACC_TERRAFORM_PATH` and friends for OpenTofu.
- `make rustrak-up` / `make rustrak-down`: disposable Rustrak (`docker-compose.test.yml`, port 18080, `RUSTRAK_VERSION` selects the image tag, default `v0.38.2`). The Makefile exports the matching `RUSTRAK_ENDPOINT` and `RUSTRAK_TOKEN`.
- `make testacc` (= `testacc-tofu`) and `make testacc-terraform`: acceptance tests against that container.
- Single test: `make testacc-tofu` passes extra flags poorly; run `go test ./internal/services/<pkg> -run TestAccName -v` with `TF_ACC=1` and the env vars from the Makefile (README shows the full line).
- `make generate`: `api-generate` (download pinned spec, verify checksum, strip prose with `tools/specstrip`, run oapi-codegen) and `docs` (`scripts/docs.sh`: dumps the schema through `tofu providers schema -json` with a dev override, then tfplugindocs). CI fails if the committed output differs.
- `make api-pin RUSTRAK_TAG=vX.Y.Z` moves to a newer Rustrak API; `make api-diff` compares the pinned spec with the latest Rustrak release.
- Generators run from the separate `tools/go.mod` via `go tool -modfile=tools/go.mod …`.

## Architecture

- `internal/client`: hand-written wrapper around the generated `internal/client/rustrakapi` (never edit `*.gen.go`; change `api/oapi-codegen.yaml` and regenerate, adding operation IDs to `include-operation-ids` when a resource needs new endpoints). It owns auth, the User-Agent, the retry policy (`transport.go`: 429 retried for every method, network errors and 502/503/504 never for POST; each attempt has its own 60 s deadline, and there is no `http.Client.Timeout`, which would also cover the waits between attempts) and `Check`/`APIError`/`IsNotFound` for turning responses into errors. PATCH bodies use `nullable.Nullable[T]` to tell "absent" from `null`.
- `internal/provider`: provider schema and `Configure`. Unknown `endpoint`/`token` leave the provider unconfigured instead of failing; `Configure` otherwise calls `/health/version` and warns below `client.MinServerVersion`. Every resource and data source is registered in `Resources`/`DataSources` here.
- `internal/services/<name>`: one package per Rustrak object. Files: `resource.go` (schema, CRUD, import, identity), `data_source.go`, `model.go` (shared `…Attributes` struct embedded in the resource model, `readFrom` for API → state, request builders for state → API), unit tests for the request builders, acceptance tests, and fake-server unit tests for paths a real server cannot be made to take (`rollback_test.go`). `internal/services/project` is the reference implementation for numeric-ID objects, `alertrule` and `cronmonitor` for objects addressed through their project, `retention` for an instance-wide singleton, `apitoken` for an object every change replaces.
- `internal/services/common`: `ClientFromProviderData` and `RequireClient` (call it first in every CRUD method: the client is nil while the provider configuration is unknown), `Append` for reading plan/state/config in one statement (`if !common.Append(&resp.Diagnostics, req.Plan.Get(ctx, &plan)) { return }`), and conversions between framework values and the generated client's `nullable.Nullable` fields.
- `internal/acctest`: provider factories, `PreCheck`, `UsingOpenTofu`, `SkipBelow`/`MinimumCoreVersion`. Acceptance-test objects are named with `acctest.ResourcePrefix`.
- `examples/` and `templates/` feed tfplugindocs; `docs/` is generated and committed.

## Code style

Readable, cleanly structured code is a requirement, not a preference. `make lint` enforces most of it (gofumpt, gci, wsl_v5, whitespace, revive, gocritic, nestif, gocognit); the rest is on you:

- Separate logical blocks with a blank line: setup, each validation, the API call and its error check, building the result, the return. A statement and the `if err != nil` that checks it stay together; the next step starts after a blank line.
- Prefer early returns over `else` and nesting. When a function needs a nested `if` inside a loop inside an `if`, extract a helper with a name that says what it does.
- Keep functions short and single-purpose. CRUD methods read as a sequence of named steps; conversions between API models and state live in their own functions (`modelFromAPI`, `createRequest`, …), not inline.
- Imports in three groups: standard library, third party, this module (`gci` sorts them).
- Doc comments on every exported identifier and on non-obvious unexported ones; comments explain why, not what.
- Name things fully (`field`, `message`, `endpoint`), single letters only for receivers, indices and very short scopes.
- Tests follow the same rules; table tests use named fields when a row has more than a few values.
- Never hand-edit `*.gen.go` and do not lint it.

## Rustrak API behaviour the provider must handle

Verified against the server source (`apps/server/src/models`, `apps/server/src/routes` in rustrak/rustrak, v0.37.0, and the v0.37.0..v0.38.2 diff). The OpenAPI spec alone is not enough for these:

- **Create accepts fewer fields than update.** Project rate limits, `resolve_age`, `disabled_products`, `forward_dsn` and `forward_enabled`, alert rule `is_enabled` and cron monitor `is_muted` are update-only. A request that names `forward_dsn` or `forward_enabled` at all, even as null, needs `client-keys:read`, so the provider sends them only when they change (`project.addForwarding`), and keeps the prior `forward_dsn` when Rustrak hides it. `Create` does POST then PATCH; if the PATCH fails, delete the new object and return the error without saving state (saving state with an error taints it, and `deletion_protection` would then block the replace). A project's POST is always followed by the PATCH or a GET: a token limited to chosen projects may create a project but never reach it (Rustrak does not add it to the token's list), which shows as a 404 there; the provider then reports the project it left behind instead of rolling back.
- **PATCH null semantics differ per field.** Project `rate_limit_per_minute`, `rate_limit_per_hour`, `resolve_age`: absent = unchanged, `null` = cleared. Project `slug` and `platform`: `null` = unchanged, so they cannot be cleared and are optional + computed (the server also auto-assigns `platform` from the first event).
- **Masked secrets.** Alert channel credentials come back in full only with `integrations:update`; otherwise every string is `****`. The Slack bot token is always `xoxb-****`. Never write masked values to state; keep the prior value. Secrets are masked for everyone, so a masked setting that is not a secret (`url`, Slack `method`) is what shows the whole object was masked (`alertchannel.masked`); the resource then keeps state with a warning, and refuses an import.
- **Untyped objects in the spec.** `credentials`, `conditions` and `routing_override` are plain `object`. Their real shapes are in `models/alert.rs`: `WebhookConfig`, `CustomWebhookConfig`, `EmailConfig`, `SlackConfig` (tagged by `method`: `webhook` | `bot_token`), `RuleConditions`, `{Slack,Email,Webhook}RoutingOverride`.
- **Retention is one whole object.** `PUT /api/storage/retention` replaces everything including `plugins`, so do read-modify-write. A `None` day count means keep forever, and so does a window left out of the body: when Rustrak adds a kind of data, a provider that does not send its window resets it on every apply. So the provider reads the settings as a raw JSON object and lays the managed keys over it (`common.MergeObject`, `retention.merged`); the generated types would drop unknown keys.
- **No single-item GET** for roles or team members: read through the list endpoint.
- **Immutable:** alert channel type, cron monitor slug, API tokens (no update endpoint; the token value is returned only on create).
- `dsn` and `sentry_key` are `null` without the `client-keys:read` permission.
- `RUSTRAK_BOOTSTRAP_TOKEN` (40 lowercase hex chars) makes the server create an instance token with every permission when the database has no tokens. Acceptance tests rely on it.
- `rustrak.toml` (`RUSTRAK_CONFIG`) is re-applied at every server start; objects declared there must not also be managed by the provider.
- **Alert channel secrets** (`secret`, `headers` values, `smtp_password`, Slack `token`) are never returned (masked as `****`), and an update that leaves one out keeps the stored value (`keep_secrets` runs before validation, so a Slack bot update without the token is fine). The provider treats them as write-only attributes: sent on create, when `secrets_wo_version` changes and on a Slack method switch (Rustrak does not carry a token across methods); otherwise left out. Channel names are unique (409). A Slack webhook URL must be on `hooks.slack.com`.
- **Alert rules** are always created enabled; an update replaces the conditions whole, so `Update` reads the rule first and lays the managed conditions over the stored ones (conditions a newer Rustrak adds survive); `issue_type` (`{include, value}`, values in `alertrule.issueTypes` from `ISSUE_TYPES` in `models/alert.rs`) is managed; `routing_override` does not say which provider type it is for, so the kind is recognised from its keys.
- **Cron monitors** (`rustrak_cron_monitor`; Rustrak's API calls them monitors): an update keeps any config field left out, so send them all; values outside the ranges are clamped, so validate the ranges client-side. Rules and monitors are addressed by project ID plus rule ID or slug. A check-in carrying `monitor_config` creates a missing monitor and overwrites the config fields it names on an existing one (`upsert_monitor` in `services/monitor.rs`), so a monitor's 409 may mean a job created it.
- **Uptime monitors** (`rustrak_uptime_monitor`, a UUID addressed with its project): created active, so `enabled = false` is a follow-up PUT that deletes the monitor again if it fails. A PUT keeps every field left out, each config field and the headers included, so send all but the headers; a `body` of `""` removes it (null keeps it). Every response masks header values as `****`, so headers are write-only (`headers_wo` + `headers_wo_version`). Rustrak does not carry stored headers to another origin (scheme, host, port) and refuses such an update without them, so moving the URL there sends them again. `name` and `environment` are stored trimmed; the request line, headers and body may take at most 1000 bytes. `assertion` (0.38) is a recursive tree in Sentry's format, so it is a JSON string with a custom type (`uptimemonitor.assertionType`): Rustrak returns it with its own key order and fills in a `json_path`'s `operator`/`operand`, so semantic equality fills those defaults, and state read from Rustrak is stored in `jsonencode`'s form with the defaults removed, so an import shows no change. Left out of a PUT keeps the stored one, so a null assertion is sent as `null`; unknown keys are ignored by Rustrak, so the plan-time validator refuses them.
- **Metric monitors** (`rustrak_metric_monitor`, 0.38, a UUID addressed with its project): create takes every field and a PUT replaces the monitor whole, so optional settings are sent as null; the aggregate must suit the metric type (`metricmonitor.aggregatesOf`, from `MetricAggregate::parse`), checked at plan time; the last value and status change at every evaluation and are not in state. They need `monitors:*` plus `metrics:read`.
- **Retention**: an override replaces the defaults whole (a missing window means forever); `plugins` is not managed and must be carried over on every PUT.
- **Access**: a role assignment is on one project or on every project (`project_id` null). `rustrak_project_member` owns only the per-project ones and reads them from `GET /api/users/{id}/assignments` (`users:read`), not from the project's members list: that list shows a role held both on every project and on the project only as `inherited`, and leaves out roles without a permission on a project. `PUT /api/users/{id}/assignments` replaces everything a user holds, which is why the provider does not use it.
- **Permissions** support only some actions per resource (`common.permissionActions`, from `models/rbac.rs`); Rustrak refuses other combinations with a 400, and `common.PermissionValidator` reports them at plan time. The copy is checked against `GET /api/access/catalog` by an acceptance test, so it fails when the tested Rustrak version changes the catalog; the catalog's plugin part differs per instance and is not copied. Seeing a project needs no permission. Rustrak 0.38's migration gave `metrics:read` to every role holding a `logs` permission, so a managed role with logs access shows `metrics:read` as drift until the configuration lists it.
- **Who can do what**: API tokens are created from a signed-in session or by a token holding `api-tokens:create`; a token created by a token never holds more than its creator, inherits what it leaves out, belongs to the creator's user and is revoked with it. Invitations, which tests use to create users (`acctest.CreateUser`), need a token that belongs to a user (the bootstrap token belongs to nobody). Tests get user-owned tokens, full or restricted, by signing in as the container's owner (`RUSTRAK_ACC_OWNER`, `acctest.OwnerToken`, `acctest.RestrictedToken`).
- **API tokens** (`rustrak_api_token`): the provider's token creates them and becomes their parent; revoking or rotating it revokes them, so `Read` treats a 404 as revoked and the next apply creates a new token. Left-out permissions, projects and expiry are filled in from the parent, so they are optional + computed and the request builder must tell null (leave out) from `[]` (nothing). Only `GET /api/tokens/{id}` returns the prefix, owner and parent, so `Create` reads the token back and revokes it if that fails. `expires_at` comes back in UTC; the provider keeps the configured string when it names the same instant (timetypes' semantic equality compares offsets too). The value is returned only by the POST and lives in state.
- **Invitations are deliberately not a resource.** An invitation is a one-shot action, not an object to keep: it expires after 48 hours, its token creates an account, and once accepted nothing links it to the account or the role it gave, so a resource can neither follow the person nor tell when to stop inviting them. The client keeps `CreateInvitation` and `AcceptInvitation` only for `acctest.CreateUser`. People are managed as members (`rustrak_project_member`).

## Testing with OpenTofu

- Acceptance tests run against a real Rustrak container with `TF_ACC=1`, `TF_ACC_TERRAFORM_PATH` pointing at `tofu`, `TF_ACC_PROVIDER_HOST=registry.opentofu.org` and `TF_ACC_PROVIDER_NAMESPACE=janatjak`.
- `tfversion.SkipBelow` and friends misfire under OpenTofu: `tofu version -json` reports OpenTofu's own version in `terraform_version`. Use the version gates in `internal/acctest` instead.
- Use one provider configuration per test config. Acceptance tests serve the provider in-process, so an aliased second configuration shares the instance, and the framework keeps only the data of the last `Configure`: its token then serves every resource. Create fixtures that need another token through `acctest.Client` or `acctest.OwnerClient` instead.
- OpenTofu shows ephemeral resources as `open` actions in the JSON plan, so terraform-plugin-testing sees a non-empty plan; branch on `acctest.UsingOpenTofu()`.

## Release

- Only GoReleaser creates GitHub releases (draft, upload assets, publish), so the registries never see a release without artifacts and immutable releases stay possible. Do not add release-please.
- Artifacts must include `terraform-provider-rustrak_<version>_manifest.json`; without it the OpenTofu Registry records protocol 5.0. Sign with an RSA GPG key (the Terraform Registry rejects ECC).
- Tags are `vX.Y.Z` and are never moved or re-created: the OpenTofu Registry never removes a published version.
- Changelog entries go through changie (`.changes/`).
- The OpenTofu Registry doc scraper ignores `docs/ephemeral-resources/`; describe ephemeral resources in a guide as well.
- Registry submissions and GPG key uploads are done by a person through the web forms, never by automation.

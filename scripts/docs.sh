#!/usr/bin/env bash
# SPDX-License-Identifier: MPL-2.0
#
# Generates docs/ with tfplugindocs. The provider schema is read through
# OpenTofu (a dev override of the freshly built provider), so neither
# Terraform nor a registry download is needed.
set -euo pipefail

root=$(cd "$(dirname "$0")/.." && pwd)
tofu=${TOFU:-$(command -v tofu)}
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

go build -o "$work/terraform-provider-rustrak" "$root"

cat >"$work/tofurc" <<EOF
provider_installation {
  dev_overrides {
    "registry.opentofu.org/janatjak/rustrak" = "$work"
  }
  direct {}
}
EOF

cat >"$work/main.tf" <<'EOF'
terraform {
  required_providers {
    rustrak = {
      source = "janatjak/rustrak"
    }
  }
}
EOF

(cd "$work" && TF_CLI_CONFIG_FILE="$work/tofurc" "$tofu" providers schema -json >"$work/schema-opentofu.json")

# tfplugindocs only finds a schema keyed "rustrak" or
# "registry.terraform.io/hashicorp/rustrak"; OpenTofu keys it by the full
# registry.opentofu.org address.
jq '.provider_schemas |= with_entries(select(.key | endswith("/janatjak/rustrak")) | .key = "rustrak")' \
	"$work/schema-opentofu.json" >"$work/schema.json"

"$tofu" fmt -recursive "$root/examples"

go tool -modfile="$root/tools/go.mod" tfplugindocs generate \
	--provider-dir "$root" \
	--provider-name rustrak \
	--rendered-provider-name Rustrak \
	--providers-schema "$work/schema.json"

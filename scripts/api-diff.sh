#!/usr/bin/env bash
# SPDX-License-Identifier: MPL-2.0
#
# Compares the pinned (stripped) Rustrak OpenAPI document with the one of the
# latest Rustrak release. Exits 1 when they differ, so a scheduled CI job
# flags API changes before users hit them.
#
# Usage: scripts/api-diff.sh <pinned-stripped.json>
set -euo pipefail

pinned=$1
root=$(cd "$(dirname "$0")/.." && pwd)
cache="$root/.cache"
mkdir -p "$cache"

latest=$(curl -fsSL https://api.github.com/repos/rustrak/rustrak/releases/latest | jq -r .tag_name)
pinned_tag=$(sed -E 's#.*/rustrak/rustrak/([^/]+)/.*#\1#' "$root/api/openapi.url")
echo "Pinned: $pinned_tag, latest release: $latest"

curl -fsSL "https://raw.githubusercontent.com/rustrak/rustrak/$latest/apps/server/openapi.json" -o "$cache/openapi.latest.json"
(cd "$root/tools" && go run ./specstrip "$cache/openapi.latest.json" "$cache/openapi.latest.stripped.json")

if diff -u <(jq -S . "$pinned") <(jq -S . "$cache/openapi.latest.stripped.json") >"$cache/openapi.diff"; then
	echo "The API of $latest matches the pinned $pinned_tag."
	exit 0
fi

echo "The API changed between $pinned_tag and $latest ($(grep -c '^[-+][^-+]' "$cache/openapi.diff") changed lines)."
echo "Full diff: $cache/openapi.diff. Review it, then run: make api-pin RUSTRAK_TAG=$latest"
exit 1

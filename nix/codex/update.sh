#!/usr/bin/env bash
# latest の npm 配布物の dist.integrity を sources.json に書き込む。
set -euo pipefail

sources="$(dirname "$0")/sources.json"
registry=https://registry.npmjs.org
version=$(curl -fsS "$registry/@openai/codex/latest" | jq -er .version)

integrity() {
  curl -fsS "$registry/@openai/codex/$1" | jq -er .dist.integrity
}

hash=$(integrity "$version")
json=$(jq --arg v "$version" --arg h "$hash" '.version = $v | .launcherHash = $h' "$sources")
for system in $(jq -r '.platforms | keys[]' "$sources"); do
  suffix=$(jq -r --arg s "$system" '.platforms[$s].suffix' "$sources")
  hash=$(integrity "$version-$suffix")
  json=$(jq --arg s "$system" --arg h "$hash" '.platforms[$s].hash = $h' <<<"$json")
done

printf '%s\n' "$json" >"$sources.tmp"
mv "$sources.tmp" "$sources"

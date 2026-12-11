#!/usr/bin/env bash
# stable の npm 配布物の dist.integrity を sources.json に書き込む。
set -euo pipefail

sources="$(dirname "$0")/sources.json"
registry=https://registry.npmjs.org
version=$(curl -fsS "$registry/@anthropic-ai/claude-code/stable" | jq -er .version)

integrity() {
  curl -fsS "$registry/$1/$2" | jq -er .dist.integrity
}

json=$(jq --arg v "$version" '.version = $v' "$sources")
for system in $(jq -r '.platforms | keys[]' "$sources"); do
  suffix=$(jq -r --arg s "$system" '.platforms[$s].suffix' "$sources")
  hash=$(integrity "@anthropic-ai/claude-code-$suffix" "$version")
  json=$(jq --arg s "$system" --arg h "$hash" '.platforms[$s].hash = $h' <<<"$json")
done

printf '%s\n' "$json" >"$sources.tmp"
mv "$sources.tmp" "$sources"

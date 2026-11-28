#!/usr/bin/env bash
set -euo pipefail
owners=$(jq -er '.behaviorPackages[]' | tr -d '\r')
mapfile -t packages <<< "$owners"
PG_TEST_DSN= go test -short -count=1 "${packages[@]}"

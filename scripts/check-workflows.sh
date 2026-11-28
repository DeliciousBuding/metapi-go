#!/usr/bin/env bash
set -euo pipefail
shopt -s nullglob
files=(.github/workflows/*.yml .github/workflows/*.yaml)
(( ${#files[@]} )) || { echo 'no workflows to validate' >&2; exit 1; }
exec actionlint -shellcheck= -pyflakes= "${files[@]}"

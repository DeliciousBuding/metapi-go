#!/usr/bin/env bash
set -euo pipefail

# Compile one Go package test binary with -race once (`go test -race -c`) and
# execute its top-level tests across N interleaved processes (`NR % shards`).
# Designed for large packages (e.g. ./handler/proxy, ./handler/admin, ./auth)
# where `t.Setenv` prevents in-process `t.Parallel()` scaling.
#
# Usage:
#   bash scripts/go-race-shards.sh <package> [shards]
#   bash scripts/go-race-shards.sh --help

usage() {
  cat <<'EOF'
Usage: bash scripts/go-race-shards.sh <package> [shards]

Compiles one test binary with `go test -race -c` and runs disjoint top-level
tests in parallel OS processes using interleaved sharding (`NR % shards`).

Environment knobs:
  METAPI_RACE_SHARD_TIMEOUT   Per-shard -test.timeout (default: 10m)
  METAPI_RACE_SHARD_NO_RACE=1 Build without -race (for script self-tests)
  GOFLAGS                     Honored when set by caller (e.g. Windows link flags)
EOF
}

if (( $# == 0 )) || [[ "${1:-}" == "--help" || "${1:-}" == "-h" ]]; then
  usage
  exit 0
fi

if (( $# > 2 )); then
  echo "go-race-shards: expected 1 or 2 arguments (<package> [shards])" >&2
  exit 2
fi

pkg="$1"
shards="${2:-4}"
timeout="${METAPI_RACE_SHARD_TIMEOUT:-10m}"

if [[ ! "$shards" =~ ^[1-9][0-9]*$ ]]; then
  echo "go-race-shards: shards must be a positive integer, got '$shards'" >&2
  exit 2
fi

if [[ -n "${PG_TEST_DSN:-}" && "$shards" -gt 1 ]]; then
  # Each shard is a separate OS process, so packages wired with pgtest.Run(m)
  # isolate into distinct disposable schemas. Warn if caller runs an unwired pkg.
  echo "go-race-shards: PG_TEST_DSN is set; each shard runs in its own OS process." >&2
fi

tmp_dir="$(mktemp -d)"
trap 'rm -rf "$tmp_dir"' EXIT

bin_ext=""
case "$(uname -s 2>/dev/null || echo '')" in
  MINGW*|MSYS*|CYGWIN*) bin_ext=".exe" ;;
esac
test_bin="$tmp_dir/pkg.test${bin_ext}"

build_flags=(-c -o "$test_bin")
if [[ "${METAPI_RACE_SHARD_NO_RACE:-0}" != "1" ]]; then
  build_flags=(-race "${build_flags[@]}")
fi

pkg_dir="$(go list -f '{{.Dir}}' "$pkg")"
if [[ -z "$pkg_dir" || ! -d "$pkg_dir" ]]; then
  echo "go-race-shards: unable to resolve package directory for $pkg" >&2
  exit 1
fi

echo "go-race-shards: compiling $pkg (${build_flags[*]})"
go test "${build_flags[@]}" "$pkg"

if [[ ! -x "$test_bin" ]]; then
  echo "go-race-shards: zero tests discovered in $pkg (refusing vacuous pass: no test binary produced)" >&2
  exit 1
fi

inventory_file="$tmp_dir/tests.txt"
"$test_bin" -test.list '^(Test|Example|Fuzz)' | grep -E '^(Test|Example|Fuzz)[A-Za-z0-9_]*$' | LC_ALL=C sort -u > "$inventory_file" || true

total_tests="$(wc -l < "$inventory_file" | tr -d '[:space:]')"
if (( total_tests == 0 )); then
  echo "go-race-shards: zero tests discovered in $pkg (refusing vacuous pass)" >&2
  exit 1
fi

if (( shards > total_tests )); then
  shards="$total_tests"
fi

echo "go-race-shards: running $total_tests tests across $shards shards (timeout=$timeout)"

pids=()
logs=()
for (( i = 0; i < shards; i++ )); do
  shard_list="$tmp_dir/shard-${i}.txt"
  awk -v s="$shards" -v idx="$i" '(NR - 1) % s == idx { print }' "$inventory_file" > "$shard_list"
  count="$(wc -l < "$shard_list" | tr -d '[:space:]')"
  if (( count == 0 )); then
    continue
  fi
  pattern="^($(paste -sd'|' "$shard_list"))$"
  log_file="$tmp_dir/shard-${i}.log"
  logs+=("$log_file")
  (
    cd "$pkg_dir"
    "$test_bin" -test.count=1 -test.timeout="$timeout" -test.run="$pattern"
  ) >"$log_file" 2>&1 &
  pids+=("$!")
done

failed=0
for idx in "${!pids[@]}"; do
  if ! wait "${pids[$idx]}"; then
    failed=1
    echo "=== go-race-shards: shard ${idx} FAILED ===" >&2
    cat "${logs[$idx]}" >&2
  fi
done

if (( failed != 0 )); then
  exit 1
fi

echo "go-race-shards: PASS ($pkg — $total_tests tests across $shards shards)"

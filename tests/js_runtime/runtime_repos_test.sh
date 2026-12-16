#!/usr/bin/env bash
# The targets that run on a named runtime reach none of its repositories: the
# ts extension's hubs and Node repositories are named only by
# register_toolchains, and toolchain resolution picks them at analysis.

set -euo pipefail

deps="${TEST_SRCDIR}/_main/tests/js_runtime/runtime_users_deps"
[[ -s "${deps}" ]] || { echo "FAIL: missing or empty ${deps}" >&2; exit 1; }
grep -q '//tests/js_runtime:named_test' "${deps}" \
  || { echo "FAIL: the query output does not hold the targets it starts from" >&2; exit 1; }
if grep -E '\+ts\+(marked|node_nvmrc)(_[a-z0-9_]+)?//' "${deps}"; then
  echo "FAIL: a target here depends on a runtime repository (above)" >&2
  exit 1
fi
echo "$(wc -l < "${deps}" | tr -d ' ') targets, none in a runtime repository"

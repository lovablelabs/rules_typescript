#!/usr/bin/env bash
# Starlark rules cannot enumerate their own attributes.

set -euo pipefail

fail() { echo "FAIL: $*" >&2; exit 1; }

RUNFILES="${TEST_SRCDIR:-}"
[[ -n "${RUNFILES}" ]] \
  || fail "TEST_SRCDIR is unset; run this through bazel test"
if [[ -d "${RUNFILES}/_main" ]]; then
  RUNFILES="${RUNFILES}/_main"
fi

FILE="${RUNFILES}/ts/private/ts_binary.bzl"
[[ -f "${FILE}" ]] || fail "missing runfile: ${FILE}"

want="${TEST_TMPDIR}/want"
got="${TEST_TMPDIR}/got"

printf '%s\n' bundle_name bundler data define entry_file entry_point external format node_modules node_version \
  sourcemap > "${want}"

# A dict runs from `_BINARY_ATTRS = {` to the closing brace at column 0; a
# public attribute is a 4-space-indented quoted key at that depth.
sed -n '/^_BINARY_ATTRS = {$/,/^}$/p' "${FILE}" \
  | sed -n 's/^    "\([a-z][a-z_]*\)": attr\..*/\1/p' \
  | LC_ALL=C sort -u > "${got}"

if ! LC_ALL=C diff -u "${want}" "${got}" > "${TEST_TMPDIR}/diff"; then
  echo "ts_binary's public attributes differ from the pinned set" \
    "(-want +got):" >&2
  cat "${TEST_TMPDIR}/diff" >&2
  exit 1
fi
echo "ts_binary has exactly $(wc -l < "${want}" | tr -d ' ') public attributes"

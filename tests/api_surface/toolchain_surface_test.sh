#!/usr/bin/env bash
# ts/toolchain/defs.bzl's exports as an exact list, and the runtime version
# flag and the default runtime's config_setting in ts/toolchain/BUILD.bazel.

set -euo pipefail

fail() { echo "FAIL: $*" >&2; exit 1; }

RUNFILES="${TEST_SRCDIR:-}"
[[ -n "${RUNFILES}" ]] || fail "TEST_SRCDIR is unset; run this through bazel test"
if [[ -d "${RUNFILES}/_main" ]]; then
  RUNFILES="${RUNFILES}/_main"
fi

DEFS="${RUNFILES}/ts/toolchain/defs.bzl"
BUILD="${RUNFILES}/ts/toolchain/BUILD.bazel"
[[ -f "${DEFS}" ]] || fail "missing runfile: ${DEFS}"
[[ -f "${BUILD}" ]] || fail "missing runfile: ${BUILD}"

want="${TEST_TMPDIR}/want"
got="${TEST_TMPDIR}/got"

cat > "${want}" <<'NAMES'
JS_RUNTIME_TOOLCHAIN_TYPE
JS_TOOL_TOOLCHAIN_TYPE
JsRuntimeInfo
LAUNCHER_TOOLCHAIN_TYPE
LauncherInfo
OXC_TOOLCHAIN_TYPE
OxcToolchainInfo
RUNTIME_TOOLS_TOOLCHAIN_TYPE
RuntimeToolsInfo
TOOLS_TOOLCHAIN_TYPE
TSGO_TOOLCHAIN_TYPE
ToolsInfo
TsgoToolchainInfo
get_js_runtime
get_js_tool
get_launcher_toolchain
get_oxc_toolchain
get_runtime_tools
get_tools_toolchain
get_tsgo_toolchain
js_runtime_toolchains
node_runtime_toolchains
ts_runtime_tools
NAMES

sed -n 's/^\([A-Za-z_][A-Za-z0-9_]*\) = .*/\1/p' "${DEFS}" | LC_ALL=C sort > "${got}"

if ! LC_ALL=C diff -u "${want}" "${got}" > "${TEST_TMPDIR}/diff"; then
  echo "ts/toolchain/defs.bzl exports differ from the pinned surface (-want +got):" >&2
  cat "${TEST_TMPDIR}/diff" >&2
  exit 1
fi

# One target block per name: from `<kind>(` to the `)` at column 0.
block() {
  awk -v kind="$1" -v name="$2" '
    $0 == kind "(" { inside = 1; text = "" }
    inside { text = text $0 "\n" }
    inside && $0 == ")" { inside = 0; if (index(text, "name = \"" name "\"")) printf "%s", text }
  ' "${BUILD}"
}

flag="$(block string_flag js_runtime)"
[[ -n "${flag}" ]] || fail "ts/toolchain/BUILD.bazel declares no string_flag js_runtime"
grep -q 'build_setting_default = "",' <<< "${flag}" \
  || fail "js_runtime's default is not \"\" (the default runtime): ${flag}"

setting="$(block config_setting default_js_runtime)"
[[ -n "${setting}" ]] || fail "ts/toolchain/BUILD.bazel declares no config_setting default_js_runtime"
grep -q 'flag_values = {":js_runtime": ""},' <<< "${setting}" \
  || fail "default_js_runtime does not match an empty js_runtime: ${setting}"

echo "ts/toolchain/defs.bzl exports exactly $(wc -l < "${want}" | tr -d ' ') names, and the js_runtime flag defaults to \"\""

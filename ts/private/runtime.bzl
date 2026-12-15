"""JS runtime and JS tool toolchains for rules_typescript.

Node is used in two unrelated roles and they resolve against different
platforms:

  js_runtime_type  the runtime a ts_test / ts_binary program executes on.  It
                   belongs to the TARGET platform and is built for it.
  js_tool_type     node as a build tool (node_modules tree builder, ts_codegen,
                   bundlers).  It runs on the EXEC platform.

They are equal under a plain host build and differ the moment --platforms does.
Both are backed here by Node.js from rules_nodejs; a consumer can register
Deno, Bun, or a wrapper of their own for either role.

A program can run on another runtime than the workspace's default:
`//ts/toolchain:js_runtime` names a registered runtime, the `ts` module
extension's `node_runtime` and `js_runtime` tags declare the js_runtime_type
toolchains that match a name (ts/private/runtime_repos.bzl), and the
`js_runtime` attribute of ts_test and ts_binary sets it on one edge of that
target's program, the one to the runtime.
"""

load("@bazel_skylib//rules:common_settings.bzl", "BuildSettingInfo")
load("//platforms:platforms.bzl", "constraints")

# Label(), not a string: these resolve in this file's repository mapping, so
# they keep working when a consumer gives rules_typescript another repo name.
JS_RUNTIME_TOOLCHAIN_TYPE = Label("//ts/toolchain:js_runtime_type")
JS_TOOL_TOOLCHAIN_TYPE = Label("//ts/toolchain:js_tool_type")

_JS_RUNTIME_FLAG = Label("//ts/toolchain:js_runtime")
_JS_RUNTIME = str(_JS_RUNTIME_FLAG)
_DEFAULT_JS_RUNTIME = Label("//ts/toolchain:default_js_runtime")

JsRuntimeInfo = provider(
    doc = "Information about a JavaScript runtime.",
    fields = {
        "runtime_binary": "File: The runtime executable (node, deno, bun, etc.).",
        "runtime_name": "string: Human-readable name used in diagnostics.",
        "args_prefix": "list of string: Arguments prepended before the entrypoint script.",
    },
)

def _js_runtime_toolchain_impl(ctx):
    binary = ctx.file.runtime_binary
    runtime_info = JsRuntimeInfo(
        runtime_binary = binary,
        runtime_name = ctx.attr.runtime_name,
        args_prefix = ctx.attr.args_prefix,
    )
    toolchain_info = platform_common.ToolchainInfo(
        runtime_info = runtime_info,
        # Standard fields consumed by @toolchain_utils//toolchain:resolved.bzl.
        executable = binary,
        variable = "NODE",
        default = DefaultInfo(
            files = depset([binary]),
            runfiles = ctx.runfiles([binary]),
        ),
    )
    return [toolchain_info]

def _runtime_attrs(cfg):
    return {
        "runtime_binary": attr.label(
            doc = "The runtime executable.",
            mandatory = True,
            allow_single_file = True,
            executable = True,
            cfg = cfg,
        ),
        "runtime_name": attr.string(
            doc = "Human-readable name for diagnostics.",
            mandatory = True,
        ),
        "args_prefix": attr.string_list(
            doc = "Arguments prepended before the entrypoint script.",
            default = [],
        ),
    }

js_runtime_toolchain = rule(
    implementation = _js_runtime_toolchain_impl,
    attrs = _runtime_attrs("target"),
    doc = """Declares a JavaScript runtime that target-platform programs execute on.

The binary is built for the target platform: it is staged into the runfiles of
a ts_test or ts_binary and runs wherever that program runs.
""",
)

js_tool_toolchain = rule(
    implementation = _js_runtime_toolchain_impl,
    attrs = _runtime_attrs("exec"),
    doc = """Declares a JavaScript runtime used as a build tool.

The binary is built for the exec platform: it runs inside build actions on the
machine (or remote executor) performing the build, never on the target.
""",
)

def get_js_runtime(ctx):
    """The target-platform JsRuntimeInfo, or None when none is registered."""
    toolchain = ctx.toolchains[JS_RUNTIME_TOOLCHAIN_TYPE]
    if toolchain:
        return toolchain.runtime_info
    return None

def get_js_tool(ctx):
    """The exec-platform JsRuntimeInfo, or None when none is registered."""
    toolchain = ctx.toolchains[JS_TOOL_TOOLCHAIN_TYPE]
    if toolchain:
        return toolchain.runtime_info
    return None

def _js_runtime_transition_impl(settings, attr):
    # An empty attribute returns the incoming value, so the edge stays in the
    # program's configuration.
    return {_JS_RUNTIME: attr.js_runtime or settings[_JS_RUNTIME]}

# The transition on a program's edge to its runtime, and on that edge alone:
# the program and its deps stay in the incoming configuration.
_js_runtime_transition = transition(
    implementation = _js_runtime_transition_impl,
    inputs = [_JS_RUNTIME],
    outputs = [_JS_RUNTIME],
)

# The runtime name //ts/toolchain:js_runtime holds where the runtime resolved.
_RequestedRuntimeInfo = provider(
    doc = "The value of //ts/toolchain:js_runtime in resolved_js_runtime's configuration.",
    fields = {"name": "string: the runtime name; empty for the default runtime."},
)

def _resolved_js_runtime_impl(ctx):
    providers = [_RequestedRuntimeInfo(name = ctx.attr._js_runtime[BuildSettingInfo].value)]
    runtime = get_js_runtime(ctx)
    if runtime:
        providers += [runtime, DefaultInfo(files = depset([runtime.runtime_binary]))]
    return providers

resolved_js_runtime = rule(
    implementation = _resolved_js_runtime_impl,
    attrs = {"_js_runtime": attr.label(default = _JS_RUNTIME_FLAG)},
    toolchains = [config_common.toolchain_type(JS_RUNTIME_TOOLCHAIN_TYPE, mandatory = False)],
    doc = """The JsRuntimeInfo js_runtime_type resolves to in this configuration.

It carries no JsRuntimeInfo when no toolchain resolved, as get_js_runtime
returns None, and always the runtime name the flag holds there.
""",
)

# The program rules' edge to their runtime. Only the target at its end moves to
# the configuration `js_runtime` names. The runtime binary is a file of the
# runtime's repository, so nothing else builds a second time.
PROGRAM_RUNTIME_ATTRS = {
    "_resolved_js_runtime": attr.label(
        default = Label("//ts/toolchain:resolved_js_runtime"),
        cfg = _js_runtime_transition,
    ),
}

def program_js_runtime(ctx):
    """The runtime of a program with PROGRAM_RUNTIME_ATTRS and `js_runtime`.

    A runtime name no registered toolchain matches is an error, whether the
    program's `js_runtime` attribute names it or the configuration it is built
    in does: the command line, or the edge of a program that named one. Only the
    default, the empty name, may resolve no toolchain, and the launcher then
    runs `node` from PATH.

    Args:
      ctx: The rule context of a ts_test or ts_binary program.

    Returns:
      The JsRuntimeInfo, or None for the default runtime with no toolchain
      registered.
    """
    resolved = ctx.attr._resolved_js_runtime
    if type(resolved) == "list":
        resolved = resolved[0]
    runtime = resolved[JsRuntimeInfo] if JsRuntimeInfo in resolved else None
    name = resolved[_RequestedRuntimeInfo].name
    if not runtime and name:
        fail(("{label} runs on the JavaScript runtime \"{name}\", from its " +
              "js_runtime attribute or //ts/toolchain:js_runtime, and no " +
              "js_runtime_type toolchain for the target platform {platform} " +
              "matches it. Did you declare it in MODULE.bazel with " +
              "ts.node_runtime(name = \"{name}\", ...) or " +
              "ts.js_runtime(name = \"{name}\", ...) of " +
              "use_extension(\"@rules_typescript//ts:extensions.bzl\", \"ts\"), " +
              "with a binary for that platform, and register it with " +
              "register_toolchains(\"@{name}//:all\")?").format(
            label = ctx.label.same_package_label(ctx.attr.public_name),
            name = name,
            platform = ctx.fragments.platform.platform,
        ))
    return runtime

# rules_nodejs names its per-platform repositories "<name>_<platform>" for the
# platform keys we use: "nodejs_<platform>" given node.toolchain(name = "nodejs")
# in MODULE.bazel.
NODE_PLATFORMS = [
    "linux_amd64",
    "linux_arm64",
    "darwin_amd64",
    "darwin_arm64",
    "windows_amd64",
]

def _declare_node_toolchains(name, toolchain_rule, toolchain_type, exec_bound, target_settings = []):
    for platform in NODE_PLATFORMS:
        toolchain_name = "{}_{}".format(name, platform)
        toolchain_rule(
            name = "{}_impl".format(toolchain_name),
            runtime_binary = Label("@nodejs_{}//:node_bin".format(platform)),
            runtime_name = "node",
            # Manual so that a //... build does not download every platform's
            # Node distribution; resolution reaches the selected one directly.
            tags = ["manual"],
        )
        native.toolchain(
            name = toolchain_name,
            toolchain = ":{}_impl".format(toolchain_name),
            toolchain_type = toolchain_type,
            exec_compatible_with = constraints(platform) if exec_bound else [],
            target_compatible_with = [] if exec_bound else constraints(platform),
            target_settings = target_settings,
        )

def declare_node_runtime_toolchains(name):
    """Declares the default target-platform Node.js toolchains, one per platform.

    They match only while //ts/toolchain:js_runtime is empty, so a program
    naming a runtime never resolves one, whatever the registration order.

    Args:
        name: Base name prefix for the generated targets.
    """
    _declare_node_toolchains(
        name = name,
        toolchain_rule = js_runtime_toolchain,
        toolchain_type = JS_RUNTIME_TOOLCHAIN_TYPE,
        exec_bound = False,
        target_settings = [_DEFAULT_JS_RUNTIME],
    )

def declare_node_tool_toolchains(name):
    """Declares the exec-platform Node.js toolchains, one per platform.

    Args:
        name: Base name prefix for the generated targets.
    """
    _declare_node_toolchains(
        name = name,
        toolchain_rule = js_tool_toolchain,
        toolchain_type = JS_TOOL_TOOLCHAIN_TYPE,
        exec_bound = True,
    )

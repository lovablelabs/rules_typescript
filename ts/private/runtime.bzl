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
`//ts/toolchain:js_runtime` names a registered runtime, `js_runtime_toolchains`
and `node_runtime_toolchains` declare the js_runtime_type toolchains that match
a name, and the `js_runtime` attribute of ts_test and ts_binary sets it on one
edge of that target's program, the one to the runtime.
"""

load("//platforms:platforms.bzl", "PLATFORMS", "constraints")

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

def _resolved_js_runtime_impl(ctx):
    runtime = get_js_runtime(ctx)
    if not runtime:
        return []
    return [runtime, DefaultInfo(files = depset([runtime.runtime_binary]))]

resolved_js_runtime = rule(
    implementation = _resolved_js_runtime_impl,
    toolchains = [config_common.toolchain_type(JS_RUNTIME_TOOLCHAIN_TYPE, mandatory = False)],
    doc = """The JsRuntimeInfo js_runtime_type resolves to in this configuration.

It returns nothing when no toolchain resolved, as get_js_runtime returns None.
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

    A name no registered toolchain matches is an error, not a program with no
    runtime.

    Args:
      ctx: The rule context of a ts_test or ts_binary program.

    Returns:
      The JsRuntimeInfo, or None for a program with no js_runtime and no
      registered toolchain.
    """
    resolved = ctx.attr._resolved_js_runtime
    if type(resolved) == "list":
        resolved = resolved[0]
    runtime = resolved[JsRuntimeInfo] if JsRuntimeInfo in resolved else None
    if not runtime and ctx.attr.js_runtime:
        fail(("{label}: js_runtime = \"{name}\", and no js_runtime_type " +
              "toolchain matches it on this platform. Did you declare " +
              "js_runtime_toolchains(runtime = \"{name}\", ...) or " +
              "node_runtime_toolchains(runtime = \"{name}\", ...) from " +
              "@rules_typescript//ts/toolchain:defs.bzl, with a binary for " +
              "this platform, and register its targets with " +
              "register_toolchains in MODULE.bazel?").format(
            label = ctx.label.same_package_label(ctx.attr.public_name),
            name = ctx.attr.js_runtime,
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

def js_runtime_toolchains(name, runtime, binaries, runtime_name = "node", args_prefix = []):
    """Declares the js_runtime_type toolchains of one named runtime.

    One toolchain per platform `binaries` names, each matching only while
    //ts/toolchain:js_runtime equals `runtime`, the name a ts_test or ts_binary
    gives in its `js_runtime` attribute. Register the targets with
    `register_toolchains` in MODULE.bazel.

        # tools/js/BUILD.bazel
        js_runtime_toolchains(
            name = "bun1",
            runtime = "bun1",
            runtime_name = "bun",
            binaries = {
                "linux_amd64": "@bun_linux_x64//:bun",
                "darwin_arm64": "@bun_darwin_aarch64//:bun",
            },
        )

        # MODULE.bazel
        register_toolchains("//tools/js:all")

    Args:
        name: Base name prefix for the generated targets.
        runtime: The value of //ts/toolchain:js_runtime these toolchains match.
            Not empty: empty is the default runtime's.
        binaries: Platform (a key of PLATFORMS in
            @rules_typescript//platforms:platforms.bzl) to the label of the
            runtime executable built for it, as a string, so that it resolves
            in the calling module's repository mapping.
        runtime_name: JsRuntimeInfo.runtime_name: the name diagnostics use.
        args_prefix: JsRuntimeInfo.args_prefix: arguments placed before the
            entry script.
    """
    if not runtime:
        fail("js_runtime_toolchains({}): runtime is empty, which is the default runtime's value. Did you mean runtime = \"<name>\", such as \"node26\" or \"bun1\"?".format(name))
    if not binaries:
        fail("js_runtime_toolchains({}): binaries is empty. Did you mean binaries = {{\"linux_amd64\": \"@<repository>//:<binary>\"}}?".format(name))
    for platform in binaries:
        if platform not in PLATFORMS:
            fail("js_runtime_toolchains({}): binaries names platform \"{}\", which is not one of {}. Did you mean one of those?".format(name, platform, sorted(PLATFORMS.keys())))
    native.config_setting(
        name = name + "_js_runtime",
        flag_values = {_JS_RUNTIME_FLAG: runtime},
    )
    for platform in sorted(binaries.keys()):
        toolchain_name = "{}_{}".format(name, platform)
        js_runtime_toolchain(
            name = "{}_impl".format(toolchain_name),
            runtime_binary = binaries[platform],
            runtime_name = runtime_name,
            args_prefix = args_prefix,
            # Manual so that a //... build does not download every platform's
            # runtime; resolution reaches the selected one directly.
            tags = ["manual"],
        )
        native.toolchain(
            name = toolchain_name,
            toolchain = ":{}_impl".format(toolchain_name),
            toolchain_type = JS_RUNTIME_TOOLCHAIN_TYPE,
            target_compatible_with = constraints(platform),
            target_settings = [":{}_js_runtime".format(name)],
        )

def node_runtime_toolchains(name, runtime, repository_prefix):
    """js_runtime_toolchains over the repositories of a rules_nodejs node.toolchain.

    The binaries are `@<repository_prefix>_<platform>//:node_bin` for each
    platform in NODE_PLATFORMS, the repositories
    `node.toolchain(name = "<repository_prefix>", ...)` writes.

        # tools/js/BUILD.bazel
        node_runtime_toolchains(
            name = "node26",
            runtime = "node26",
            repository_prefix = "node26",
        )

    Args:
        name: Base name prefix for the generated targets.
        runtime: The value of //ts/toolchain:js_runtime these toolchains match.
        repository_prefix: The `name` of the rules_nodejs `node.toolchain` tag.
    """
    js_runtime_toolchains(
        name = name,
        runtime = runtime,
        binaries = {
            platform: "@{}_{}//:node_bin".format(repository_prefix, platform)
            for platform in NODE_PLATFORMS
        },
    )

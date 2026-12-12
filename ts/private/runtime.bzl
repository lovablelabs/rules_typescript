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
`//ts/toolchain:node_version` names the version, `js_runtime_toolchains`
declares the js_runtime_type toolchains that match it, and the `node_version`
attribute of ts_test and ts_binary sets it on one edge of that target's
program, the one to the runtime.
"""

load("//platforms:platforms.bzl", "constraints")

# Label(), not a string: these resolve in this file's repository mapping, so
# they keep working when a consumer gives rules_typescript another repo name.
JS_RUNTIME_TOOLCHAIN_TYPE = Label("//ts/toolchain:js_runtime_type")
JS_TOOL_TOOLCHAIN_TYPE = Label("//ts/toolchain:js_tool_type")

_NODE_VERSION_FLAG = Label("//ts/toolchain:node_version")
_NODE_VERSION = str(_NODE_VERSION_FLAG)
_DEFAULT_NODE_VERSION = Label("//ts/toolchain:default_node_version")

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

def _node_version_transition_impl(settings, attr):
    # An empty attribute returns the incoming value, so the edge stays in the
    # program's configuration.
    return {_NODE_VERSION: attr.node_version or settings[_NODE_VERSION]}

# The transition on a program's edge to its runtime, and on that edge alone:
# the program and its deps stay in the incoming configuration.
_node_version_transition = transition(
    implementation = _node_version_transition_impl,
    inputs = [_NODE_VERSION],
    outputs = [_NODE_VERSION],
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
# the configuration `node_version` names. The runtime binary is a file of the
# Node repository, so nothing else builds a second time.
PROGRAM_RUNTIME_ATTRS = {
    "_js_runtime": attr.label(
        default = Label("//ts/toolchain:resolved_js_runtime"),
        cfg = _node_version_transition,
    ),
}

def program_js_runtime(ctx):
    """The runtime of a program with PROGRAM_RUNTIME_ATTRS and `node_version`.

    A version no registered toolchain matches is an error, not a program with
    no runtime.

    Args:
      ctx: The rule context of a ts_test or ts_binary program.

    Returns:
      The JsRuntimeInfo, or None for a program with no node_version and no
      registered toolchain.
    """
    resolved = ctx.attr._js_runtime
    if type(resolved) == "list":
        resolved = resolved[0]
    runtime = resolved[JsRuntimeInfo] if JsRuntimeInfo in resolved else None
    if not runtime and ctx.attr.node_version:
        fail(("{label}: node_version = \"{version}\", and no js_runtime_type " +
              "toolchain matches it on this platform. Did you declare " +
              "js_runtime_toolchains(node_version = \"{version}\", ...) from " +
              "@rules_typescript//ts/toolchain:defs.bzl and register its " +
              "targets with register_toolchains in MODULE.bazel?").format(
            label = ctx.label.same_package_label(ctx.attr.public_name),
            version = ctx.attr.node_version,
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

def _declare_node_toolchains(name, toolchain_rule, toolchain_type, exec_bound, node_bin, target_settings = []):
    for platform in NODE_PLATFORMS:
        toolchain_name = "{}_{}".format(name, platform)
        toolchain_rule(
            name = "{}_impl".format(toolchain_name),
            runtime_binary = node_bin(platform),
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

def _bundled_node_bin(platform):
    # Label(): the repositories of this module's own node.toolchain(name = "nodejs").
    return Label("@nodejs_{}//:node_bin".format(platform))

def declare_node_runtime_toolchains(name):
    """Declares the default target-platform Node.js toolchains, one per platform.

    They match only while //ts/toolchain:node_version is empty, so a versioned
    program never resolves one, whatever the registration order.

    Args:
        name: Base name prefix for the generated targets.
    """
    _declare_node_toolchains(
        name = name,
        toolchain_rule = js_runtime_toolchain,
        toolchain_type = JS_RUNTIME_TOOLCHAIN_TYPE,
        exec_bound = False,
        node_bin = _bundled_node_bin,
        target_settings = [_DEFAULT_NODE_VERSION],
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
        node_bin = _bundled_node_bin,
    )

def js_runtime_toolchains(name, node_version, repository_prefix):
    """Declares the js_runtime_type toolchains of one Node version, one per platform.

    Each matches only while //ts/toolchain:node_version equals `node_version`,
    the value a ts_test or ts_binary names in its `node_version` attribute.
    The runtime of each is `@<repository_prefix>_<platform>//:node_bin`, the
    repositories of `node.toolchain(name = "<repository_prefix>", ...)` from
    rules_nodejs. Register the targets with `register_toolchains` in MODULE.bazel.

        # BUILD.bazel in //tools/node
        js_runtime_toolchains(
            name = "node26",
            node_version = "26",
            repository_prefix = "node26",
        )

        # MODULE.bazel
        register_toolchains("//tools/node:all")

    Args:
        name: Base name prefix for the generated targets.
        node_version: The value of //ts/toolchain:node_version these toolchains
            match. Not empty: empty is the default runtime's.
        repository_prefix: The `name` of the rules_nodejs `node.toolchain` tag
            whose repositories hold the binaries.
    """
    if not node_version:
        fail("js_runtime_toolchains({}): node_version is empty, which is the default runtime's value. Did you mean node_version = \"<major>\"?".format(name))
    native.config_setting(
        name = name + "_node_version",
        flag_values = {_NODE_VERSION_FLAG: node_version},
    )
    _declare_node_toolchains(
        name = name,
        toolchain_rule = js_runtime_toolchain,
        toolchain_type = JS_RUNTIME_TOOLCHAIN_TYPE,
        exec_bound = False,
        # A string, so the repository name resolves in the calling module's
        # mapping, where its use_repo made the rules_nodejs repositories visible.
        node_bin = lambda platform: "@{}_{}//:node_bin".format(repository_prefix, platform),
        target_settings = [":{}_node_version".format(name)],
    )

"""Executables a launched program spawns, handed to it by environment variable.

A `ts_runtime_tools` target is the toolchain behind
`//ts/toolchain:runtime_tools_type`; every rule that runs the launcher resolves
it, merges the tools' runfiles and sets each variable to its tool's absolute
path. docs/guides/runtime-tools.md.
"""

RUNTIME_TOOLS_TOOLCHAIN_TYPE = Label("//ts/toolchain:runtime_tools_type")

RuntimeToolsInfo = provider(
    doc = "The executables a `ts_runtime_tools` toolchain hands to launched programs.",
    fields = {
        "tool_env": "dict of string -> FilesToRunProvider: per environment variable, the tool its value locates.",
        "runfiles": "runfiles: every tool's executable and runfiles.",
        "packages": "list of string: npm package names; non-empty attaches the tools `tool_packages` does not name only to programs whose npm closure holds one of them.",
        "tool_packages": "dict of string -> list of string: per environment variable, the npm package names that attach its tool in place of `packages`.",
        "tool_runfiles": "dict of string -> runfiles: per environment variable, its tool's executable and runfiles.",
    },
)

_NAME_START = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz_"
_NAME_REST = _NAME_START + "0123456789"

def tool_env_executables(tool_env):
    """Validates a label_keyed_string_dict of executables to environment names.

    Args:
        tool_env: the attribute value, target -> environment variable name.

    Returns:
        dict of environment variable name -> FilesToRunProvider.
    """
    tools = {}
    for target, name in tool_env.items():
        if not name or name[0] not in _NAME_START or any([c not in _NAME_REST for c in name.elems()]):
            fail("tool_env for {} needs an environment variable name, got {}".format(target.label, repr(name)))
        if name in tools:
            fail("tool_env assigns {} to more than one executable".format(name))
        tool = target[DefaultInfo].files_to_run
        if not tool or not tool.executable:
            fail("tool_env target {} must be executable".format(target.label))
        tools[name] = tool
    return tools

def _ts_runtime_tools_impl(ctx):
    tool_env = tool_env_executables(ctx.attr.tool_env)
    unknown = sorted([name for name in ctx.attr.tool_packages if name not in tool_env])
    if unknown:
        fail("tool_packages names {}, which tool_env does not set. Did you mean one of {}?".format(
            ", ".join(unknown),
            ", ".join(sorted(tool_env)),
        ))
    empty = sorted([name for name, packages in ctx.attr.tool_packages.items() if not packages])
    if empty:
        fail("tool_packages for {} is empty; remove it to attach the tool by packages".format(", ".join(empty)))
    tool_runfiles = {
        name: ctx.runfiles(files = [tool_env[name].executable]).merge(target[DefaultInfo].default_runfiles)
        for target, name in ctx.attr.tool_env.items()
    }
    return [platform_common.ToolchainInfo(runtime_tools = RuntimeToolsInfo(
        tool_env = tool_env,
        runfiles = ctx.runfiles().merge_all(tool_runfiles.values()),
        packages = ctx.attr.packages,
        tool_packages = ctx.attr.tool_packages,
        tool_runfiles = tool_runfiles,
    ))]

ts_runtime_tools = rule(
    implementation = _ts_runtime_tools_impl,
    attrs = {
        "tool_env": attr.label_keyed_string_dict(
            doc = "Executable -> environment variable name. The launcher sets the variable to the executable's absolute path.",
            cfg = "target",
            mandatory = True,
        ),
        "packages": attr.string_list(
            doc = "npm package names. When set, only a program whose npm closure holds one of them gets the tools " +
                  "`tool_packages` does not name; the others neither carry the variables nor depend on the tools' files.",
        ),
        "tool_packages": attr.string_list_dict(
            doc = "Environment variable name -> npm package names. A tool named here attaches by its own packages " +
                  "instead of `packages`, so one heavy tool reaches only the programs that spawn it.",
        ),
    },
    doc = """Declares the executables launched programs spawn, as a toolchain of
`@rules_typescript//ts/toolchain:runtime_tools_type`.

    ts_runtime_tools(
        name = "compiler_tools",
        tool_env = {"//tools/compiler": "COMPILER_BINARY"},
        packages = ["@acme/compiler"],
    )

    toolchain(
        name = "compiler_toolchain",
        toolchain = ":compiler_tools",
        toolchain_type = "@rules_typescript//ts/toolchain:runtime_tools_type",
    )

`tool_packages` scopes one tool by its own packages, for a tool only some
programs spawn (docs/guides/runtime-tools.md). The tools are built for the
target platform, as the JS runtime is.
""",
)

def get_runtime_tools(ctx):
    """The resolved RuntimeToolsInfo, or None when none is registered."""
    toolchain = ctx.toolchains[RUNTIME_TOOLS_TOOLCHAIN_TYPE]
    return toolchain.runtime_tools if toolchain else None

def program_runtime_tools(ctx, closure_names):
    """The tools this program gets, or None.

    Args:
        ctx: the rule context; the rule declares the optional runtime tools type.
        closure_names: the npm package names of the program's closure, or a
            function returning them, called only when the toolchain names
            `packages` or `tool_packages`.

    Returns:
        struct(tool_env = {name: FilesToRunProvider}, runfiles), or None.
    """
    tools = get_runtime_tools(ctx)
    if tools == None or not tools.tool_env:
        return None

    # A RuntimeToolsInfo built by another rule may predate the per-tool fields.
    tool_packages = getattr(tools, "tool_packages", None) or {}
    tool_runfiles = getattr(tools, "tool_runfiles", None)
    wants = {name: tool_packages.get(name, tools.packages) for name in tools.tool_env}
    wanted = {package: True for packages in wants.values() for package in packages}
    held = {}
    if wanted:
        names = closure_names() if type(closure_names) == "function" else closure_names
        held = {name: True for name in names if name in wanted}
    selected = {
        name: tool
        for name, tool in tools.tool_env.items()
        if not wants[name] or [package for package in wants[name] if package in held]
    }
    if not selected:
        return None
    if tool_runfiles == None:
        return struct(tool_env = selected, runfiles = tools.runfiles)
    return struct(
        tool_env = selected,
        runfiles = ctx.runfiles().merge_all([tool_runfiles[name] for name in sorted(selected)]),
    )

"""Which launched programs get the runtime tools, and what they get."""

load("@bazel_skylib//lib:unittest.bzl", "analysistest", "asserts")
load("//tests:runnable_actions.bzl", "runnable_action_aspect", "runnable_actions")

_TOOLS = str(Label("//tests/runtime_tools:tools"))

_PROBES = {
    "RT_PROBE_TOOL": "tests/runtime_tools/probe_/probe",
    "RT_SCOPED_TOOL": "tests/runtime_tools/scoped_probe_/scoped_probe",
}

def _with_tools_impl(_settings, _attr):
    return {_TOOLS: "on"}

_with_tools = transition(
    implementation = _with_tools_impl,
    inputs = [],
    outputs = [_TOOLS],
)

def _runtime_tools_test_impl(ctx):
    program = ctx.attr.program
    if type(program) == "list":
        program = program[0]
    program = program[DefaultInfo]
    launcher = program.files_to_run.executable

    # Same basename: the launcher finds its config at the runfiles root by it.
    executable = ctx.actions.declare_file(ctx.label.name + "/" + launcher.basename)
    ctx.actions.symlink(output = executable, target_file = launcher, is_executable = True)
    return [DefaultInfo(
        executable = executable,
        runfiles = ctx.runfiles(files = [executable]).merge(program.default_runfiles),
    )]

runtime_tools_test = rule(
    implementation = _runtime_tools_test_impl,
    test = True,
    attrs = {
        "program": attr.label(
            cfg = _with_tools,
            executable = True,
            mandatory = True,
            doc = "The launched program to run with //tests/runtime_tools:tools set to `on`.",
        ),
        "_allowlist_function_transition": attr.label(
            default = "@bazel_tools//tools/allowlists/function_transition_allowlist",
        ),
    },
    doc = "Runs `program` with this package's runtime tools toolchain resolving for it.",
)

def _launcher_config(env):
    configs = [
        action
        for action in runnable_actions(env)
        if action.mnemonic == "FileWrite" and [f for f in action.outputs.to_list() if f.basename.endswith("_launcher.json")]
    ]
    asserts.equals(env, 1, len(configs), "one launcher config")
    return json.decode(configs[0].content) if configs else {}

def _carried(target):
    paths = {f.short_path: True for f in target[DefaultInfo].default_runfiles.files.to_list()}
    return sorted([name for name, path in _PROBES.items() if path in paths])

def _gets_tools_impl(ctx):
    env = analysistest.begin(ctx)
    config = _launcher_config(env)
    want = sorted(ctx.attr.tools)
    asserts.equals(env, {name: "_main/" + _PROBES[name] for name in want}, config.get("tool_env"), "the launcher config names each attached tool by its runfiles path")
    asserts.equals(env, want, _carried(analysistest.target_under_test(env)), "the program's runfiles hold the attached tools and no other")
    return analysistest.end(env)

def _skips_tools_impl(ctx):
    env = analysistest.begin(ctx)
    config = _launcher_config(env)
    asserts.equals(env, None, config.get("tool_env"), "a program outside `packages` gets no tool_env")
    asserts.equals(env, [], _carried(analysistest.target_under_test(env)), "a program outside `packages` does not depend on the tools")
    return analysistest.end(env)

def _make(impl, attrs = {}):
    return analysistest.make(
        impl,
        attrs = attrs,
        config_settings = {_TOOLS: "on"},
        extra_target_under_test_aspects = [runnable_action_aspect],
    )

gets_tools_test = _make(_gets_tools_impl, {"tools": attr.string_list(mandatory = True, doc = "The variables the program gets.")})

skips_tools_test = _make(_skips_tools_impl)

def _env_collision_impl(ctx):
    env = analysistest.begin(ctx)
    asserts.expect_failure(env, "env sets RT_PROBE_TOOL, which the runtime tools toolchain sets")
    return analysistest.end(env)

env_collision_test = analysistest.make(
    _env_collision_impl,
    expect_failure = True,
    config_settings = {_TOOLS: "on"},
)

def _invalid_name_impl(ctx):
    env = analysistest.begin(ctx)
    asserts.expect_failure(env, "needs an environment variable name, got \"1BAD\"")
    return analysistest.end(env)

invalid_name_test = analysistest.make(_invalid_name_impl, expect_failure = True)

def _unknown_tool_packages_impl(ctx):
    env = analysistest.begin(ctx)
    asserts.expect_failure(env, "tool_packages names RT_TYPO, which tool_env does not set. Did you mean one of RT_PROBE_TOOL?")
    return analysistest.end(env)

unknown_tool_packages_test = analysistest.make(_unknown_tool_packages_impl, expect_failure = True)

def _empty_tool_packages_impl(ctx):
    env = analysistest.begin(ctx)
    asserts.expect_failure(env, "tool_packages for RT_PROBE_TOOL is empty")
    return analysistest.end(env)

empty_tool_packages_test = analysistest.make(_empty_tool_packages_impl, expect_failure = True)

"""Which runtime a ts_binary's launcher config and runfiles name, and which
configuration a program naming a runtime has its deps in."""

load("@bazel_skylib//lib:unittest.bzl", "analysistest", "asserts")
load("//tests:runnable_actions.bzl", "runnable_action_aspect", "runnable_actions")
load("//ts/toolchain:defs.bzl", "JsRuntimeInfo")

_MARKED_NODE = "marked_node"

_ResolvedRuntimeInfo = provider(
    doc = "The JsRuntimeInfo a runnable's program resolved, or None.",
    fields = ["runtime"],
)

def _resolved_runtime_aspect_impl(_target, ctx):
    program = getattr(ctx.rule.attr, "native_program", None)
    if program:
        return [program[_ResolvedRuntimeInfo]]
    resolved = getattr(ctx.rule.attr, "_resolved_js_runtime", None)
    if type(resolved) == "list":
        resolved = resolved[0]
    return [_ResolvedRuntimeInfo(runtime = resolved[JsRuntimeInfo] if resolved and JsRuntimeInfo in resolved else None)]

_resolved_runtime_aspect = aspect(
    implementation = _resolved_runtime_aspect_impl,
    attr_aspects = ["native_program"],
)

def _launcher_runtime(env):
    configs = [
        action
        for action in runnable_actions(env)
        if action.mnemonic == "FileWrite" and [f for f in action.outputs.to_list() if f.basename.endswith("_launcher.json")]
    ]
    asserts.equals(env, 1, len(configs), "one launcher config")
    return json.decode(configs[0].content).get("runtime", "") if configs else ""

def _runfiles_hold_marked(env):
    runfiles = analysistest.target_under_test(env)[DefaultInfo].default_runfiles.files.to_list()
    return [f for f in runfiles if f.short_path.endswith("/" + _MARKED_NODE)] != []

def _resolved_runtime(env):
    # The program behind the runnable resolves its runtime over this edge.
    program = analysistest.target_under_test(env)[_ResolvedRuntimeInfo]
    return program.runtime

def _named_runtime_impl(ctx):
    env = analysistest.begin(ctx)
    runtime = _launcher_runtime(env)
    asserts.true(env, runtime.endswith("/" + _MARKED_NODE), "the launcher runs the marked runtime, got " + runtime)
    asserts.true(env, _runfiles_hold_marked(env), "the runfiles hold the marked runtime")
    resolved = _resolved_runtime(env)
    asserts.equals(env, "marked", resolved.runtime_name if resolved else None, "JsRuntimeInfo.runtime_name")
    asserts.equals(env, ["--title=marked-runtime"], resolved.args_prefix if resolved else None, "JsRuntimeInfo.args_prefix")
    return analysistest.end(env)

def _default_runtime_impl(ctx):
    env = analysistest.begin(ctx)
    runtime = _launcher_runtime(env)
    asserts.true(env, "nodejs_" in runtime and runtime.endswith("/node"), "the launcher runs the default runtime, got " + runtime)
    asserts.false(env, _runfiles_hold_marked(env), "the runfiles hold no marked runtime")
    resolved = _resolved_runtime(env)
    asserts.equals(env, "node", resolved.runtime_name if resolved else None, "JsRuntimeInfo.runtime_name")
    return analysistest.end(env)

named_runtime_test = analysistest.make(
    _named_runtime_impl,
    extra_target_under_test_aspects = [runnable_action_aspect, _resolved_runtime_aspect],
)

default_runtime_test = analysistest.make(
    _default_runtime_impl,
    extra_target_under_test_aspects = [runnable_action_aspect, _resolved_runtime_aspect],
)

def _unregistered_runtime_impl(ctx):
    env = analysistest.begin(ctx)
    asserts.expect_failure(env, "runs on the JavaScript runtime \"unregistered\", from its js_runtime attribute or //ts/toolchain:js_runtime, and no js_runtime_type toolchain for the target platform")
    return analysistest.end(env)

unregistered_runtime_test = analysistest.make(_unregistered_runtime_impl, expect_failure = True)

_FLAG = str(Label("//ts/toolchain:js_runtime"))

# A program without the attribute, built where the flag names a runtime: on the
# command line, or under a program that named one.
unregistered_flag_test = analysistest.make(
    _unregistered_runtime_impl,
    expect_failure = True,
    config_settings = {_FLAG: "unregistered"},
)

flag_runtime_test = analysistest.make(
    _named_runtime_impl,
    extra_target_under_test_aspects = [runnable_action_aspect, _resolved_runtime_aspect],
    config_settings = {_FLAG: "marked"},
)

def _node_runtime_impl(ctx):
    env = analysistest.begin(ctx)
    runtime = _launcher_runtime(env)
    asserts.true(env, "node_nvmrc_" in runtime and runtime.endswith("/node"), "the launcher runs ts.node_runtime's node, got " + runtime)
    resolved = _resolved_runtime(env)
    asserts.equals(env, "node", resolved.runtime_name if resolved else None, "JsRuntimeInfo.runtime_name")
    return analysistest.end(env)

node_runtime_test = analysistest.make(
    _node_runtime_impl,
    extra_target_under_test_aspects = [runnable_action_aspect, _resolved_runtime_aspect],
)

_ConfigurationsInfo = provider(
    doc = "The output directory each target below a runnable was configured with, by label.",
    fields = ["bin_dirs"],
)

_EDGES = ["native_program", "node_modules", "deps", "_resolved_js_runtime"]

def _configurations_impl(target, ctx):
    bin_dirs = {str(target.label): ctx.bin_dir.path}
    for edge in _EDGES:
        deps = getattr(ctx.rule.attr, edge, None)
        if deps == None:
            continue
        for dep in deps if type(deps) == "list" else [deps]:
            if _ConfigurationsInfo in dep:
                bin_dirs.update(dep[_ConfigurationsInfo].bin_dirs)
    return [_ConfigurationsInfo(bin_dirs = bin_dirs)]

# The output directory names the configuration: a transition that changes a
# flag adds a hash of it to the directory.
_configurations_aspect = aspect(
    implementation = _configurations_impl,
    attr_aspects = _EDGES,
)

_RESOLVED = str(Label("//ts/toolchain:resolved_js_runtime"))

def _shared_configuration_impl(ctx):
    env = analysistest.begin(ctx)
    named = analysistest.target_under_test(env)[_ConfigurationsInfo].bin_dirs
    default = ctx.attr.default[_ConfigurationsInfo].bin_dirs
    shared = [label for label in named if label in default and label != _RESOLVED]
    asserts.true(env, len(shared) > 2, "the two tests share their program's deps: " + str(shared))
    for label in shared:
        asserts.equals(env, default[label], named[label], label + " is configured as under the unnamed test")
    asserts.true(env, _RESOLVED in named and _RESOLVED in default, "both programs reach the resolved runtime")
    asserts.true(env, named.get(_RESOLVED) != default.get(_RESOLVED), "the named runtime edge changes configuration")
    return analysistest.end(env)

shared_configuration_test = analysistest.make(
    _shared_configuration_impl,
    attrs = {"default": attr.label(aspects = [_configurations_aspect])},
    extra_target_under_test_aspects = [_configurations_aspect],
)

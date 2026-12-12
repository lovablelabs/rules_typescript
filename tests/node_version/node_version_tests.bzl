"""Which runtime a ts_binary's launcher config and runfiles name, and which
configuration a versioned program's deps are in."""

load("@bazel_skylib//lib:unittest.bzl", "analysistest", "asserts")
load("//tests:runnable_actions.bzl", "runnable_action_aspect", "runnable_actions")

_MARKED_NODE = "bin/marked_node"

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

def _versioned_runtime_impl(ctx):
    env = analysistest.begin(ctx)
    runtime = _launcher_runtime(env)
    asserts.true(env, runtime.endswith("/" + _MARKED_NODE), "the launcher runs the marked runtime, got " + runtime)
    asserts.true(env, _runfiles_hold_marked(env), "the runfiles hold the marked runtime")
    return analysistest.end(env)

def _default_runtime_impl(ctx):
    env = analysistest.begin(ctx)
    runtime = _launcher_runtime(env)
    asserts.true(env, "nodejs_" in runtime and runtime.endswith("/node"), "the launcher runs the default runtime, got " + runtime)
    asserts.false(env, _runfiles_hold_marked(env), "the runfiles hold no marked runtime")
    return analysistest.end(env)

versioned_runtime_test = analysistest.make(
    _versioned_runtime_impl,
    extra_target_under_test_aspects = [runnable_action_aspect],
)

default_runtime_test = analysistest.make(
    _default_runtime_impl,
    extra_target_under_test_aspects = [runnable_action_aspect],
)

def _unregistered_version_impl(ctx):
    env = analysistest.begin(ctx)
    asserts.expect_failure(env, "node_version = \"unregistered\", and no js_runtime_type toolchain matches it")
    return analysistest.end(env)

unregistered_version_test = analysistest.make(_unregistered_version_impl, expect_failure = True)

_ConfigurationsInfo = provider(
    doc = "The output directory each target below a runnable was configured with, by label.",
    fields = ["bin_dirs"],
)

_EDGES = ["native_program", "node_modules", "deps", "_js_runtime"]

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
    versioned = analysistest.target_under_test(env)[_ConfigurationsInfo].bin_dirs
    default = ctx.attr.default[_ConfigurationsInfo].bin_dirs
    shared = [label for label in versioned if label in default and label != _RESOLVED]
    asserts.true(env, len(shared) > 2, "the two tests share their program's deps: " + str(shared))
    for label in shared:
        asserts.equals(env, default[label], versioned[label], label + " is configured as under the unversioned test")
    asserts.true(env, _RESOLVED in versioned and _RESOLVED in default, "both programs reach the resolved runtime")
    asserts.true(env, versioned.get(_RESOLVED) != default.get(_RESOLVED), "the versioned runtime edge changes configuration")
    return analysistest.end(env)

shared_configuration_test = analysistest.make(
    _shared_configuration_impl,
    attrs = {"default": attr.label(aspects = [_configurations_aspect])},
    extra_target_under_test_aspects = [_configurations_aspect],
)

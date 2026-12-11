load("@bazel_skylib//lib:unittest.bzl", "analysistest", "asserts")
load("//ts:defs.bzl", "TsInfo")

def _source_actions_impl(ctx):
    env = analysistest.begin(ctx)
    target = analysistest.target_under_test(env)
    info = target[TsInfo]
    asserts.equals(env, [], info.js.to_list())

    # Without `emit` the program still declares, under <name>.types/, and a
    # dependent type-checks against that rather than against these sources.
    asserts.equals(env, ["library.d.ts"], [f.basename for f in info.declarations.to_list()])
    asserts.equals(env, ["library.types"], [f.dirname.split("/")[-1] for f in info.declarations.to_list()])
    asserts.equals(env, ["library.ts"], [f.basename for f in info.runtime_sources.to_list()])
    mnemonics = [action.mnemonic for action in analysistest.target_actions(env)]
    asserts.true(env, "TsgoCheck" in mnemonics)
    asserts.false(env, "TsEmit" in mnemonics)
    asserts.true(env, "TsgoDeclare" in mnemonics)
    asserts.true(env, len(target[OutputGroupInfo]._validation.to_list()) > 0)
    return analysistest.end(env)

source_actions_test = analysistest.make(_source_actions_impl)

def _sibling_declarations_impl(ctx):
    """Two programs of one package over one src declare distinct .d.ts paths."""
    env = analysistest.begin(ctx)
    emitting = [f.short_path for f in ctx.attr.emitting[TsInfo].declarations.to_list()]
    declaring = [f.short_path for f in analysistest.target_under_test(env)[TsInfo].declarations.to_list()]
    asserts.equals(env, ["tests/source_mode/entry.d.ts"], emitting)
    asserts.equals(env, ["tests/source_mode/commonjs_without_emit_metadata.types/entry.d.ts"], declaring)
    return analysistest.end(env)

sibling_declarations_test = analysistest.make(
    _sibling_declarations_impl,
    attrs = {"emitting": attr.label(mandatory = True, providers = [TsInfo])},
)

def _node_rejects_source_impl(ctx):
    env = analysistest.begin(ctx)
    asserts.expect_failure(env, "requires emitted JavaScript or declarations from")
    asserts.expect_failure(env, "//tests/source_mode/lib:library")
    asserts.expect_failure(env, "Set emit = True")
    return analysistest.end(env)

node_rejects_source_test = analysistest.make(_node_rejects_source_impl, expect_failure = True)

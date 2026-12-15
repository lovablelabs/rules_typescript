"""A ts_compile's declarations are the `declarations` output group and
TsInfo.declarations, never a default output: a leaf runs TsgoCheck alone,
TsgoDeclare runs when a dependent's compile reads the .d.ts."""

load("@bazel_skylib//lib:unittest.bzl", "analysistest", "asserts")
load("//tests:runnable_actions.bzl", "runnable_action_aspect", "runnable_actions")
load("//ts:defs.bzl", "TsInfo")

_PKG = "tests/declarations/"

def _rel(f):
    return f.path[f.path.find(_PKG) + len(_PKG):]

def _action(env, mnemonic, actions = None):
    for action in actions if actions != None else analysistest.target_actions(env):
        if action.mnemonic == mnemonic:
            return action
    return None

def _leaf_declares_on_demand_impl(ctx):
    env = analysistest.begin(ctx)
    target = analysistest.target_under_test(env)
    groups = target[OutputGroupInfo]

    asserts.equals(
        env,
        ["lib.js", "lib.js.map"],
        sorted([_rel(f) for f in target[DefaultInfo].files.to_list()]),
        "the default outputs: the .js and its map, no declaration",
    )
    asserts.equals(
        env,
        ["lib.d.ts"],
        [_rel(f) for f in groups.declarations.to_list()],
        "the declarations output group",
    )
    asserts.equals(
        env,
        ["lib.d.ts"],
        [_rel(f) for f in target[TsInfo].declarations.to_list()],
        "TsInfo.declarations",
    )

    check = _action(env, "TsgoCheck")
    asserts.true(env, check != None, "the leaf runs TsgoCheck")
    if check != None:
        argv = check.argv
        asserts.true(env, "--noEmit" in argv, "the check emits nothing")
        asserts.true(env, "--explainFiles" in argv, "the check lists the edges")
        asserts.equals(
            env,
            1,
            len([a for a in argv if a.startswith("-check=")]),
            "the check reads the ownership manifest",
        )
        asserts.equals(
            env,
            ["lib.tscheck"],
            [_rel(f) for f in check.outputs.to_list()],
            "the check's output is its stamp",
        )
        asserts.true(
            env,
            check.outputs.to_list()[0] in groups._validation.to_list(),
            "the stamp is in _validation",
        )

    declare = _action(env, "TsgoDeclare")
    asserts.true(env, declare != None, "the leaf registers TsgoDeclare")
    if declare != None:
        argv = declare.argv
        asserts.equals(
            env,
            ["lib.d.ts"],
            [_rel(f) for f in declare.outputs.to_list()],
            "the declare's outputs are the declarations",
        )
        asserts.true(env, "emit" in argv and "-declarations_only" in argv, "the declaration action requests the checked tsgo program")
        asserts.equals(env, 1, len([arg for arg in argv if arg.startswith("-tsgo=")]), "one tsgo compiler")
        asserts.equals(env, [], [arg for arg in argv if arg.startswith("-oxc=") or arg == "-declarations"], "no isolated declaration backend")
        out_dirs = [arg for arg in argv if arg.startswith("-out_dir=")]
        asserts.equals(env, 1, len(out_dirs), "one output directory")
        if out_dirs:
            asserts.true(env, out_dirs[0].endswith("/tests/declarations"), "declarations stay in the package output directory")
        asserts.equals(env, ["-root=tests/declarations"], [arg for arg in argv if arg.startswith("-root=")], "single-package source root")
        asserts.true(env, "--explainFiles" not in argv, "no listing")
        asserts.equals(
            env,
            [],
            [a for a in argv if a.startswith(("-check=", "-stamp="))],
            "the declare checks no ownership and writes no stamp",
        )
    return analysistest.end(env)

leaf_declares_on_demand_test = analysistest.make(_leaf_declares_on_demand_impl)

def _check_reads_the_dep_declarations_impl(ctx):
    env = analysistest.begin(ctx)
    dep_dts = ctx.attr.dep[TsInfo].declarations.to_list()
    asserts.equals(
        env,
        ["lib.d.ts"],
        [_rel(f) for f in dep_dts],
        "the dep's declarations",
    )

    for mnemonic in ["TsgoCheck", "TsgoDeclare", "TsConfig", "TsEmit"]:
        action = _action(env, mnemonic)
        asserts.true(env, action != None, "the dependent runs " + mnemonic)
        if action != None:
            inputs = action.inputs.to_list()
            for f in dep_dts:
                asserts.equals(
                    env,
                    mnemonic in ["TsgoCheck", "TsgoDeclare"],
                    f in inputs,
                    "{} dependency content edge for {}".format(mnemonic, _rel(f)),
                )
    return analysistest.end(env)

check_reads_the_dep_declarations_test = analysistest.make(
    _check_reads_the_dep_declarations_impl,
    attrs = {
        "dep": attr.label(
            mandatory = True,
            doc = "The ts_compile the target under test depends on.",
        ),
    },
)

def _compiler_inputs_remain_type_only_impl(ctx):
    env = analysistest.begin(ctx)
    target = analysistest.target_under_test(env)
    actions = runnable_actions(env)
    for extra in ctx.files.compiler_inputs:
        for mnemonic in ["TsConfig", "TsgoCheck"]:
            action = _action(env, mnemonic, actions)
            asserts.true(env, action != None, mnemonic + " exists")
            if action != None:
                asserts.true(env, extra in action.inputs.to_list(), mnemonic + " retains compiler metadata")
                if mnemonic == "TsConfig":
                    asserts.true(env, extra.path not in action.argv, "metadata is not an explicit source root")
        if TsInfo in target:
            declare = _action(env, "TsgoDeclare", actions)
            asserts.true(env, declare != None, "emitted declarations retain compiler inputs")
            if declare != None:
                asserts.true(env, extra in declare.inputs.to_list(), "declaration emit retains compiler metadata")
            info = target[TsInfo]
            for files in [info.data, info.transitive_data, info.js, info.declarations, info.sources]:
                asserts.true(env, extra not in files.to_list(), "compiler metadata acquired a runtime, declaration or source-root role")
        asserts.true(env, extra not in target[DefaultInfo].files.to_list(), "compiler metadata became a default output")
    return analysistest.end(env)

compiler_inputs_remain_type_only_test = analysistest.make(
    _compiler_inputs_remain_type_only_impl,
    attrs = {"compiler_inputs": attr.label_list(allow_files = True)},
    extra_target_under_test_aspects = [runnable_action_aspect],
)

def _dependent_skips_source_implementations_impl(ctx):
    env = analysistest.begin(ctx)
    for mnemonic in ["TsConfig", "TsgoCheck"]:
        action = _action(env, mnemonic)
        asserts.true(env, action != None, "the dependent runs " + mnemonic)
        if action == None:
            continue
        inputs = action.inputs.to_list()

        # A dependency that emits no JavaScript still publishes declarations,
        # so neither action reaches for its sources.
        asserts.false(
            env,
            ctx.file.implementation in inputs,
            "{} input edge to the source dependency's {}".format(mnemonic, ctx.file.implementation.short_path),
        )
        asserts.true(env, ctx.file.scope in inputs, mnemonic + " retains the dependency's package scope")
    check = _action(env, "TsgoCheck")
    if check != None:
        stem = ctx.file.implementation.basename[:-len(".ts")]
        asserts.equals(
            env,
            [stem + ".types/" + stem + ".d.ts"],
            [_rel(f) for f in check.inputs.to_list() if f.basename == stem + ".d.ts"],
            "TsgoCheck reads the dependency's declaration in its place",
        )
    return analysistest.end(env)

dependent_skips_source_implementations_test = analysistest.make(
    _dependent_skips_source_implementations_impl,
    attrs = {
        "implementation": attr.label(allow_single_file = True, mandatory = True),
        "scope": attr.label(allow_single_file = True, mandatory = True),
    },
)

def _sources_writer_publishes_sources_impl(ctx):
    env = analysistest.begin(ctx)
    target = analysistest.target_under_test(env)

    # `sources` writes no declaration, so no declarations-only emit runs.
    asserts.equals(
        env,
        None,
        _action(env, "TsgoDeclare"),
        "a program on the `sources` writer runs no TsgoDeclare",
    )

    # The provider contract promises the group on every ts_compile; it is
    # empty here rather than absent.
    asserts.true(
        env,
        hasattr(target[OutputGroupInfo], "declarations"),
        "the declarations output group is still provided",
    )
    asserts.equals(
        env,
        [],
        target[OutputGroupInfo].declarations.to_list(),
        "and holds nothing",
    )
    asserts.equals(
        env,
        [],
        target[TsInfo].declarations.to_list(),
        "TsInfo publishes no declaration either",
    )
    return analysistest.end(env)

sources_writer_publishes_sources_test = analysistest.make(_sources_writer_publishes_sources_impl)

def _dependent_compiles_source_dep_impl(ctx):
    env = analysistest.begin(ctx)
    check = _action(env, "TsgoCheck")
    asserts.true(env, check != None, "the dependent runs TsgoCheck")
    if check == None:
        return analysistest.end(env)
    inputs = check.inputs.to_list()

    # With the dependency on `sources` the dependent compiles its .ts, which is
    # the pre-#433 shape: no .d.ts exists to read in its place.
    asserts.true(
        env,
        ctx.file.implementation in inputs,
        "TsgoCheck reads the source dependency's {}".format(ctx.file.implementation.short_path),
    )
    stem = ctx.file.implementation.basename[:-len(".ts")]
    asserts.equals(
        env,
        [],
        [_rel(f) for f in inputs if f.basename == stem + ".d.ts"],
        "and no declaration stands in for it",
    )
    return analysistest.end(env)

dependent_compiles_source_dep_test = analysistest.make(
    _dependent_compiles_source_dep_impl,
    attrs = {"implementation": attr.label(allow_single_file = True, mandatory = True)},
)

def _writer_overrides_the_flag_impl(ctx):
    env = analysistest.begin(ctx)

    # The flag says `sources`; the target's own writer says otherwise and wins.
    asserts.true(
        env,
        _action(env, "TsgoDeclare") != None,
        "a target pinned to `tsgo` declares under --//ts:declarations=sources",
    )
    return analysistest.end(env)

writer_overrides_the_flag_test = analysistest.make(
    _writer_overrides_the_flag_impl,
    config_settings = {str(Label("//ts:declarations")): "sources"},
)

def _declaring_over_source_deps_fails_impl(ctx):
    env = analysistest.begin(ctx)
    asserts.expect_failure(env, "publish sources rather than declarations")
    return analysistest.end(env)

declaring_over_source_deps_fails_test = analysistest.make(
    _declaring_over_source_deps_fails_impl,
    expect_failure = True,
    config_settings = {str(Label("//ts:declarations")): "sources"},
)

def _oxc_writer_rejects_js_srcs_impl(ctx):
    env = analysistest.begin(ctx)
    asserts.expect_failure(env, "cannot be combined with the isolated declarations")
    return analysistest.end(env)

oxc_writer_rejects_js_srcs_test = analysistest.make(
    _oxc_writer_rejects_js_srcs_impl,
    expect_failure = True,
)

def _oxc_declares_without_dependencies_impl(ctx):
    env = analysistest.begin(ctx)
    actions = analysistest.target_actions(env)

    asserts.equals(
        env,
        None,
        _action(env, "TsgoDeclare", actions),
        "the oxc writer registers no tsgo declarations-only emit",
    )
    declare = _action(env, "OxcDeclare", actions)
    asserts.true(env, declare != None, "it registers an OxcDeclare instead")
    if declare == None:
        return analysistest.end(env)

    asserts.true(
        env,
        "-isolated_declarations" in declare.argv,
        "the emit runs under isolated declarations",
    )

    # The point of the writer: a declaration is written from the file in front
    # of it, so the emit takes no dependency's declarations and waits for none.
    asserts.equals(
        env,
        [],
        [f.short_path for f in declare.inputs.to_list() if f.short_path.endswith(".d.ts")],
        "and reads no declaration of its own dependencies'",
    )
    asserts.equals(
        env,
        [ctx.attr.declaration],
        [_rel(f) for f in declare.outputs.to_list() if f.extension == "ts"],
        "it writes the declaration",
    )
    asserts.equals(
        env,
        [],
        [f.short_path for f in declare.outputs.to_list() if f.extension == "js"],
        "and no JavaScript",
    )
    return analysistest.end(env)

oxc_declares_without_dependencies_test = analysistest.make(
    _oxc_declares_without_dependencies_impl,
    attrs = {"declaration": attr.string(mandatory = True)},
)

def _oxc_declares_beside_a_whole_program_emit_impl(ctx):
    env = analysistest.begin(ctx)
    actions = analysistest.target_actions(env)

    # The JavaScript needs tsgo's whole program, and tsgo writes a program's
    # declarations with it. The writer the target names still writes them.
    emit = _action(env, "TsEmit", actions)
    asserts.true(env, emit != None, "the program emits its JavaScript")
    if emit != None:
        asserts.true(
            env,
            len([a for a in emit.argv if a.startswith("-tsgo=")]) == 1,
            "with tsgo, as a program that declares a module in CommonJS must",
        )
        asserts.true(
            env,
            "-declarations" not in emit.argv,
            "and writes no declaration there",
        )

    asserts.equals(
        env,
        None,
        _action(env, "TsgoDeclare", actions),
        "no tsgo declarations-only emit either",
    )
    declare = _action(env, "OxcDeclare", actions)
    asserts.true(env, declare != None, "oxc declares beside the emit")
    if declare != None:
        asserts.true(
            env,
            "-isolated_declarations" in declare.argv,
            "under isolated declarations",
        )
        asserts.equals(
            env,
            [ctx.attr.declaration],
            [_rel(f) for f in declare.outputs.to_list() if f.extension == "ts"],
            "and writes the declaration",
        )

    return analysistest.end(env)

oxc_declares_beside_a_whole_program_emit_test = analysistest.make(
    _oxc_declares_beside_a_whole_program_emit_impl,
    attrs = {"declaration": attr.string(mandatory = True)},
)

def _oxc_declares_inside_an_oxc_emit_impl(ctx):
    env = analysistest.begin(ctx)
    actions = analysistest.target_actions(env)

    # The emit is oxc's, so it writes the declarations: one action, not two.
    asserts.equals(
        env,
        None,
        _action(env, "OxcDeclare", actions),
        "the writer registers no declarations-only emit beside the JavaScript",
    )
    asserts.equals(
        env,
        None,
        _action(env, "TsgoDeclare", actions),
        "and no tsgo one",
    )
    emit = _action(env, "TsEmit", actions)
    asserts.true(env, emit != None, "the JavaScript emit runs")
    if emit != None:
        asserts.true(
            env,
            len([a for a in emit.argv if a.startswith("-oxc=")]) == 1,
            "with oxc",
        )
        asserts.true(env, "-declarations" in emit.argv, "and writes the declarations")
        asserts.true(
            env,
            ctx.attr.declaration in [_rel(f) for f in emit.outputs.to_list()],
            "as an output of its own",
        )

    return analysistest.end(env)

oxc_declares_inside_an_oxc_emit_test = analysistest.make(
    _oxc_declares_inside_an_oxc_emit_impl,
    attrs = {"declaration": attr.string(mandatory = True)},
)

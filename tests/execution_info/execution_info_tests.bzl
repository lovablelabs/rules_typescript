"""Analysis-time proof of the tags and exec_properties on the program target that owns a runnable's build actions."""

load("@bazel_skylib//lib:unittest.bzl", "analysistest", "asserts")
load("//tests:runnable_actions.bzl", "runnable_action_aspect", "runnable_action_exec_properties", "runnable_action_tags")

def _program_attrs_test_impl(ctx):
    env = analysistest.begin(ctx)
    asserts.equals(env, ctx.attr.tags_expected, sorted(runnable_action_tags(env)), "the program target's tags")
    asserts.equals(env, ctx.attr.exec_properties_expected, runnable_action_exec_properties(env), "the program target's exec_properties")
    return analysistest.end(env)

program_attrs_test = analysistest.make(
    _program_attrs_test_impl,
    attrs = {
        "exec_properties_expected": attr.string_dict(),
        "tags_expected": attr.string_list(),
    },
    extra_target_under_test_aspects = [runnable_action_aspect],
)

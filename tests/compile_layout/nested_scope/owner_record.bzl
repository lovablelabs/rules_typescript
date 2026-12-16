"""owner_record: a target's own owner record file, for a test to read."""

load("//ts:defs.bzl", "TsInfo")
load("//ts/private:providers.bzl", "label_text")

def _owner_record_impl(ctx):
    label = label_text(ctx.attr.target.label)
    files = [record.record_file for record in ctx.attr.target[TsInfo].owners.to_list() if record.label == label]
    return [DefaultInfo(files = depset(files))]

owner_record = rule(
    implementation = _owner_record_impl,
    attrs = {"target": attr.label(providers = [TsInfo])},
)

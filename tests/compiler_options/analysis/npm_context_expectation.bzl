"""The npm context a vitest test's launcher must derive for a borrowed source, for npm_context_test.go."""

load("//tools/launcher:launcher.bzl", "rlocation_path")
load("//ts:defs.bzl", "TsInfo")
load("//ts/private:providers.bzl", "NodeModulesInfo")

def _npm_context_expectation_impl(ctx):
    owners = ctx.attr.producer[TsInfo].owners.to_list()
    runtime = {original: published for owner in owners for original, published in getattr(owner, "runtime_files", ())}[ctx.file.source]
    importer = ctx.attr.importer[NodeModulesInfo]
    runfiles = ctx.attr.test[DefaultInfo].default_runfiles
    lists = {}
    for file in runfiles.files.to_list():
        for field, suffix in [("owner_records", "_owner_records.txt"), ("live_files", "_live_files.txt")]:
            if file.basename.endswith(suffix):
                lists[field] = rlocation_path(ctx, file)
    out = ctx.actions.declare_file(ctx.label.name + ".json")
    ctx.actions.write(out, json.encode(struct(
        workspace = ctx.workspace_name,
        source = ctx.file.source.short_path,
        module = rlocation_path(ctx, runtime),
        store = rlocation_path(ctx, importer.links["@types/culori"].store.tree),
        consumer_store = rlocation_path(ctx, importer.parent.links["@types/culori"].store.tree),
        owner_records = lists.get("owner_records", ""),
        live_files = lists.get("live_files", ""),
    )))
    return [DefaultInfo(files = depset([out]), runfiles = ctx.runfiles(files = [out]).merge(runfiles))]

npm_context_expectation = rule(
    implementation = _npm_context_expectation_impl,
    doc = "Writes `source`'s execution coordinate, the store its importer binds @types/culori to, and " +
          "`test`'s owner records and live files lists, and carries `test`'s runfiles.",
    attrs = {
        "importer": attr.label(providers = [NodeModulesInfo], mandatory = True),
        "producer": attr.label(providers = [TsInfo], mandatory = True),
        "source": attr.label(allow_single_file = True, mandatory = True),
        "test": attr.label(mandatory = True),
    },
)

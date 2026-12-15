"""The owner record file: an owner record's runtime facts, for consumers that read them at execution.

A consumer that needs every module of its closure, such as a test's npm lookup contexts, reads these
files in an action or at run time instead of walking the closure's records at analysis. A record names
its file in `record_file`; owner_record_files writes one for a record that has none.
"""

load("//tools/launcher:launcher.bzl", "rlocation_path")
load("//ts/private:node_modules.bzl", "owner_npm_lookups")
load("//ts/private:providers.bzl", "is_javascript")

def write_owner_record(ctx, record, file):
    """Writes `record`'s modules, package scopes, links and npm lookups to `file`.

    Asset modules are listed with `asset`: a consumer drops one whose published File another owner
    links, as runtime_mappings does.

    Args:
        ctx: the rule context.
        record: the owner record.
        file: the declared File to write.
    """
    pairs = [(source, runtime, False) for source, runtime in getattr(record, "runtime_files", ())] + [
        (original, published, True)
        for original, _coordinate, published in getattr(record, "asset_files", ())
        if is_javascript(published)
    ]
    scopes = {
        (source, runtime): True
        for source, runtime in list(getattr(record, "runtime_scopes", ())) + list(getattr(record, "runtime_files", ()))
        if source.basename == "package.json"
    }
    bindings = getattr(record, "npm_bindings", ())
    directories, sets = owner_npm_lookups(ctx, bindings, [source for source, _runtime, _asset in pairs])
    content = {
        "label": record.label,
        "modules": [
            {
                "source": source.short_path,
                "source_root": source.owner.workspace_root,
                "source_directory": source.is_directory,
                "runtime": runtime.path,
                "runtime_path": rlocation_path(ctx, runtime),
                "runtime_directory": runtime.is_directory,
                "asset": asset,
            }
            for source, runtime, asset in pairs
        ],
        "scopes": [
            {
                "source": source.short_path,
                "source_root": source.owner.workspace_root,
                "runtime": runtime.path,
                "runtime_path": rlocation_path(ctx, runtime),
            }
            for source, runtime in scopes
        ],
        "links": [
            {"link": link.path, "canonical": canonical.path}
            for link, canonical in getattr(record, "canonical_links", ())
        ],
        "npm_bindings": [
            {"name": package, "link": rlocation_path(ctx, link), "store": rlocation_path(ctx, store)}
            for package, link, store in bindings
        ],
        "npm_directories": directories,
        "npm_binding_sets": sets,
    }
    ctx.actions.write(file, json.encode(content))

def owner_record_files(ctx, owners, directory):
    """The record file of each owner record, written under `directory` for a record that names none.

    Args:
        ctx: the rule context.
        owners: the owner records.
        directory: a directory name unique to the caller within the target.

    Returns:
        The Files, in the order of `owners`.
    """
    files = []
    for i, record in enumerate(owners):
        file = getattr(record, "record_file", None)
        if file == None:
            file = ctx.actions.declare_file("{}.{}/{}.owner.json".format(ctx.label.name, directory, i))
            write_owner_record(ctx, record, file)
        files.append(file)
    return files

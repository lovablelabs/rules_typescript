"""The owner record file: an owner record's runtime facts, for consumers that read them at execution.

A consumer that needs every module of its closure, such as a test's npm lookup contexts, reads these
files in an action or at run time instead of walking the closure's records at analysis.
"""

load("//tools/launcher:launcher.bzl", "rlocation_path")
load("//ts/private:node_modules.bzl", "owner_npm_lookups")
load("//ts/private:providers.bzl", "is_javascript")

def write_owner_record(ctx, record):
    """Writes `record`'s modules, package scopes, links and npm lookups as <target name>.owner.json.

    Asset modules are listed with `asset`: a consumer drops one whose published File another owner
    links, as runtime_mappings does.

    Args:
        ctx: the rule context of the target that built the record.
        record: the owner record.

    Returns:
        The File.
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
    file = ctx.actions.declare_file(ctx.label.name + ".owner.json")
    ctx.actions.write(file, json.encode(content))
    return file

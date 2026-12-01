"""runfiles_visible_paths against the sort by path components it replaced, and the entries validate_runfiles_modules finds above a module."""

load("@bazel_skylib//lib:unittest.bzl", "analysistest", "asserts", "unittest")
load("//tools/launcher:launcher.bzl", "runfiles_visible_paths", "validate_runfiles_modules")

_WORKSPACE = "_main"

def _components(path):
    return path.split("/")

def _sorted_visible(symlinks, files, empty_filenames, root_symlinks):
    paths = {link.path: link.target_file for link in symlinks}
    paths.update({("external/" + file.short_path[3:] if file.short_path.startswith("../") else file.short_path): file for file in files})
    beneath = {}
    current = None
    for path in sorted(paths, key = _components):
        if current != None and path.startswith(current):
            beneath[path] = True
        else:
            current = path + "/"
    visible = {}
    for path, file in paths.items():
        if path not in beneath:
            visible[path[len("external/"):] if path.startswith("external/") else _WORKSPACE + "/" + path] = file
    visible.update({(path[len("external/"):] if path.startswith("external/") else _WORKSPACE + "/" + path): None for path in empty_filenames})
    visible.update({link.path: link.target_file for link in root_symlinks})
    return visible

def _listed(items):
    def to_list():
        return items

    return struct(to_list = to_list)

def _runfiles(symlinks, files, empty_filenames, root_symlinks):
    return struct(
        symlinks = _listed(symlinks),
        files = _listed(files),
        empty_filenames = _listed(empty_filenames),
        root_symlinks = _listed(root_symlinks),
    )

def _file(short_path):
    return struct(short_path = short_path)

def _link(path, target):
    return struct(path = path, target_file = _file(target))

def _runfiles_visible_paths_test(ctx):
    env = unittest.begin(ctx)
    context = struct(workspace_name = _WORKSPACE)

    # The ancestor relations: a directory entry three, four and five directories above a file, over another
    # directory entry and over two files of one directory, siblings that only share a name prefix, a second
    # top-level tree, another repository, a path with no directory, and a link at a file's own path.
    files = [_file(path) for path in [
        "app",
        "app/lib",
        "app/lib/a.js",
        "app/lib/deep/far/down/b.js",
        "app/lib/deep/far/h.js",
        "app/library/c.js",
        "app-lib/i.js",
        "app.js",
        "other/d.js",
        "../dep/pkg",
        "../dep/pkg/e.js",
        "../dep/f.js",
    ]]
    links = [
        _link("app/lib/deep", "generated/deep"),
        _link("other", "generated/other"),
        _link("linked/g.js", "generated/g.js"),
        _link("app/lib/a.js", "generated/a.js"),
    ]
    for chosen in range(1 << len(files)):
        subset = [file for position, file in enumerate(files) if chosen & (1 << position)]
        for symlinks in [[], links, links[:1], links[1:]]:
            runfiles = (symlinks, subset, ["app/lib/__init__.py"], [_link("root.json", "generated/root.json")])
            asserts.equals(
                env,
                _sorted_visible(*runfiles).items(),
                runfiles_visible_paths(context, _runfiles(*runfiles)).items(),
                "files {} with {} symlinks".format(chosen, len(symlinks)),
            )
    return unittest.end(env)

runfiles_visible_paths_test = unittest.make(_runfiles_visible_paths_test)

# A module beneath a runfiles entry has no File of its own. Each case names the entry the check has to find.
_OPAQUE_ENTRIES = {
    # The entry is the first component of the module's path, the last directory the walk up reaches.
    "top_directory": struct(
        visible = ["dep"],
        demanded = ["dep/lib/x.js"],
        names = "at 'dep/lib/x.js' beneath opaque runtime entry 'dep'",
    ),
    # The directory above the entry was found clear for an earlier module.
    "beside_clear_directory": struct(
        visible = ["app/lib/a.js", "app/tree"],
        demanded = ["app/lib/a.js", "app/tree/b.js"],
        names = "at 'app/tree/b.js' beneath opaque runtime entry 'app/tree'",
    ),
}

def _opaque_entry_subject_impl(ctx):
    case = _OPAQUE_ENTRIES[ctx.attr.case]
    files = {path: struct(short_path = path, path = path) for path in case.visible + case.demanded}
    validate_runfiles_modules(
        ctx,
        {path: files[path] for path in case.visible},
        [(path, files[path]) for path in case.demanded],
        "ts_test",
    )
    return []

_opaque_entry_subject = rule(
    implementation = _opaque_entry_subject_impl,
    attrs = {"case": attr.string(values = _OPAQUE_ENTRIES.keys())},
)

def _opaque_entry_test_impl(ctx):
    env = analysistest.begin(ctx)
    asserts.expect_failure(env, _OPAQUE_ENTRIES[ctx.attr.case].names)
    return analysistest.end(env)

_opaque_entry_test = analysistest.make(
    _opaque_entry_test_impl,
    expect_failure = True,
    attrs = {"case": attr.string(values = _OPAQUE_ENTRIES.keys())},
)

def runfiles_paths_test_suite(name):
    unittest.suite(name, runfiles_visible_paths_test)
    for case in _OPAQUE_ENTRIES:
        _opaque_entry_subject(
            name = "{}_{}_subject".format(name, case),
            case = case,
            tags = ["manual"],
        )
        _opaque_entry_test(
            name = "{}_{}_test".format(name, case),
            case = case,
            target_under_test = ":{}_{}_subject".format(name, case),
        )

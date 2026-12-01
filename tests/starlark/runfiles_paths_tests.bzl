"""runfiles_visible_paths against the sort by path components its ancestor lookup replaced."""

load("@bazel_skylib//lib:unittest.bzl", "asserts", "unittest")
load("//tools/launcher:launcher.bzl", "runfiles_visible_paths")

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

def runfiles_paths_test_suite(name):
    unittest.suite(name, runfiles_visible_paths_test)

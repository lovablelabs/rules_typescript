"""The scope index against the linear scan it replaced, and the passes that run once per directory against one run per module."""

load("@bazel_skylib//lib:unittest.bzl", "analysistest", "asserts", "unittest")
load("//ts/private:providers.bzl", "require_runtime_scopes", "runtime_scope_ancestors", "runtime_scope_destinations", "runtime_scope_index")
load("//ts/private/rules:ts_compile.bzl", "runtime_scope_projection", "runtime_scope_renames")

def _linear_destinations(scopes, source, runtime_path):
    source_dir = source.short_path.split("/")[:-1]
    runtime_dir = runtime_path.split("/")[:-1]
    nearest = {}
    depth = -1
    for scope in scopes:
        if source.owner.workspace_root != scope.owner.workspace_root:
            continue
        scope_dir = scope.short_path.split("/")[:-1]
        if source_dir[:len(scope_dir)] != scope_dir:
            continue
        scope_depth = len(scope_dir)
        if scope_depth > depth:
            nearest = {}
            depth = scope_depth
        if scope_depth == depth:
            distance = len(source_dir) - scope_depth
            nearest[scope] = "/".join(runtime_dir[:len(runtime_dir) - distance] + [scope.basename]) if distance <= len(runtime_dir) else None
    return nearest

def _file(short_path, workspace_root = "", path = None):
    return struct(
        short_path = short_path,
        path = path or short_path,
        basename = short_path.rpartition("/")[2],
        owner = struct(workspace_root = workspace_root),
    )

def _runtime_scope_destinations_test(ctx):
    env = unittest.begin(ctx)
    scopes = [
        _file("package.json"),
        _file("app/package.json"),
        _file("app/lib/package.json"),
        _file("app/lib/scope.json"),
        _file("app/library/package.json"),
        _file("app/lib/package.json"),
        _file("../dep/app/package.json", "external/dep"),
        _file("../dep/package.json", "external/dep"),
    ]
    sources = [
        _file("root.ts"),
        _file("app/a.ts"),
        _file("app/lib/b.ts"),
        _file("app/lib/deep/c.ts"),
        _file("app/library/d.ts"),
        _file("app/libx/e.ts"),
        _file("app/lib/package.json"),
        _file("../dep/app/f.ts", "external/dep"),
        _file("../dep/g.ts", "external/dep"),
        _file("../other/h.ts", "external/other"),
    ]
    runtimes = ["bin/x.js", "x.js", "bin/out/app/lib/deep/c.js", "a/b/c/d/e/f.js"]

    # A subset in one directory, or with one scope, is answered without the ancestor walk.
    for subset in [scopes, scopes[1:3], scopes[3:], [scopes[2], scopes[1]], [], scopes[2:4]] + [[scope] for scope in scopes]:
        index = runtime_scope_index(subset)
        for source in sources:
            for runtime in runtimes:
                asserts.equals(
                    env,
                    _linear_destinations(subset, source, runtime).items(),
                    runtime_scope_destinations(index, source, runtime).items(),
                    "{} at {}".format(source.short_path, runtime),
                )
    return unittest.end(env)

runtime_scope_destinations_test = unittest.make(_runtime_scope_destinations_test)

def _per_module_destinations(candidates, module_pairs, preserve_sources, available):
    """The destinations as every module finds them for itself."""
    destinations = {}
    for source, runtime in module_pairs:
        for scope, destination in runtime_scope_destinations(candidates, source, runtime.path).items():
            if preserve_sources and runtime == source and destination not in available:
                logical = "external/" + runtime.short_path[3:] if runtime.short_path.startswith("../") else runtime.short_path
                destination = runtime_scope_destinations(runtime_scope_index([scope]), source, logical).get(scope)
            if destination != None:
                destinations[(scope, destination)] = True
    return destinations

def _per_module_targets(destinations, module_pairs):
    """The targets as every module finds its scopes for itself."""
    index = runtime_scope_index([scope for scope, _destination in destinations])
    targets = {}
    for source, runtime in module_pairs:
        placed = runtime.path
        directory = source.short_path.rpartition("/")[0]
        source_depth = directory.count("/") + 1 if directory else 0
        runtime_dir = placed.split("/")[:-1]
        for depth, scopes in runtime_scope_ancestors(index, source.owner.workspace_root, directory):
            distance = source_depth - depth
            if distance > len(runtime_dir):
                continue
            for scope in scopes:
                destination = "/".join(runtime_dir[:len(runtime_dir) - distance] + [scope.basename])
                if (scope, destination) not in destinations:
                    continue
                source_prefix = scope.short_path[:-len(scope.basename)]
                runtime_prefix = destination[:-len(scope.basename)]
                targets.setdefault((scope, destination), []).append({
                    "source": "./" + source.short_path[len(source_prefix):],
                    "runtime": "./" + placed[len(runtime_prefix):],
                })
    return targets

def _runtime_scope_projection_test(ctx):
    env = unittest.begin(ctx)
    scopes = [
        _file("package.json"),
        _file("app/package.json"),
        _file("app/lib/package.json"),
        _file("../dep/package.json", "external/dep"),
    ]
    authored = _file("app/a.ts")
    generated = _file("app/gen.ts", path = "bin/app/gen.ts")

    # A module published as itself and an emitted one in one pair of directories, one source directory in two
    # runtime directories, two source directories in one runtime directory, and a runtime path with no directory.
    modules = [
        (authored, authored),
        (generated, generated),
        (_file("app/b.ts"), _file("app/b.js", path = "bin/app/b.js")),
        (_file("app/c.ts"), _file("moved/app/c.js", path = "bin/moved/app/c.js")),
        (_file("app/lib/d.ts"), _file("app/d.js", path = "bin/app/d.js")),
        (_file("app/lib/e.ts"), _file("app/lib/e.js", path = "bin/app/lib/e.js")),
        (_file("root.ts"), _file("root.js", path = "bin/root.js")),
        (_file("../dep/f.ts", "external/dep"), _file("../dep/f.js", "external/dep", path = "bin/external/dep/f.js")),
        (_file("app/h.ts"), _file("h.js", path = "h.js")),
    ]
    candidates = runtime_scope_index(scopes)
    compared = 0
    mismatches = []
    for chosen in range(1 << len(modules)):
        subset = [pair for position, pair in enumerate(modules) if chosen & (1 << position)]
        for module_pairs in [subset, reversed(subset)]:
            for preserve_sources in [False, True]:
                for available in [{}, {"bin/app/package.json": scopes[1]}]:
                    destinations, projected = runtime_scope_projection(candidates, module_pairs, preserve_sources, available)
                    expected = _per_module_destinations(candidates, module_pairs, preserve_sources, available)
                    renames = {
                        pair: True
                        for pair, targets in _per_module_targets(expected, module_pairs).items()
                        if [target for target in targets if target["source"] != target["runtime"]]
                    }
                    compared += 1
                    if destinations.items() != expected.items() or runtime_scope_renames(destinations, projected) != renames:
                        mismatches.append(([source.short_path for source, _runtime in module_pairs], preserve_sources, available.keys()))
    asserts.equals(env, [], mismatches[:3], "module sets that project differently, of {}".format(compared))
    return unittest.end(env)

runtime_scope_projection_test = unittest.make(_runtime_scope_projection_test)

_SCOPE = _file("app/package.json")

# (source, runtime path) per module. The second module of each case shares one directory with the first, which
# passes, and fails for the other: a check made once for the first module's directory alone would miss it.
_REQUIRED_SCOPES = {
    # One source directory in two runtime directories, and the scope is published in the first.
    "second_runtime_directory": struct(
        modules = [("app/a.ts", "out/app/a.js"), ("app/b.ts", "moved/app/b.js")],
        runtime_files = {"out/app/package.json": _SCOPE},
        failure = "requires runtime package scope 'app/package.json'",
        names = "at 'moved/app/package.json' for 'moved/app/b.js'",
    ),
    # Two source directories in one runtime directory, and only the first lies under the scope.
    "second_source_directory": struct(
        modules = [("app/c.ts", "out/flat/c.js"), ("lib/d.ts", "out/flat/d.js")],
        runtime_files = {"out/flat/package.json": _SCOPE},
        failure = "has no source package scope but acquires runtime manifest",
        names = "module 'lib/d.ts' has no source package scope but acquires runtime manifest 'out/flat/package.json'",
    ),
}

def _required_scopes_subject_impl(ctx):
    case = _REQUIRED_SCOPES[ctx.attr.case]
    require_runtime_scopes(
        ctx.label,
        None,
        "the test",
        runtime_files = case.runtime_files,
        module_paths = [(_file(source), _file(runtime), runtime) for source, runtime in case.modules],
        owners = [struct(runtime_files = [(_SCOPE, _SCOPE)])],
    )
    return []

_required_scopes_subject = rule(
    implementation = _required_scopes_subject_impl,
    attrs = {"case": attr.string(values = _REQUIRED_SCOPES.keys())},
)

def _required_scopes_test_impl(ctx):
    env = analysistest.begin(ctx)
    case = _REQUIRED_SCOPES[ctx.attr.case]
    asserts.expect_failure(env, case.failure)
    asserts.expect_failure(env, case.names)
    return analysistest.end(env)

_required_scopes_test = analysistest.make(
    _required_scopes_test_impl,
    expect_failure = True,
    attrs = {"case": attr.string(values = _REQUIRED_SCOPES.keys())},
)

def runtime_scope_test_suite(name):
    unittest.suite(name, runtime_scope_destinations_test, runtime_scope_projection_test)
    for case in _REQUIRED_SCOPES:
        _required_scopes_subject(
            name = "{}_{}_subject".format(name, case),
            case = case,
            tags = ["manual"],
        )
        _required_scopes_test(
            name = "{}_{}_test".format(name, case),
            case = case,
            target_under_test = ":{}_{}_subject".format(name, case),
        )

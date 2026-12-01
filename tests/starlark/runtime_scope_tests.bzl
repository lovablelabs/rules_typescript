"""runtime_scope_destinations against the linear scan it replaced, and the modules require_runtime_scopes checks."""

load("@bazel_skylib//lib:unittest.bzl", "analysistest", "asserts", "unittest")
load("//ts/private:providers.bzl", "require_runtime_scopes", "runtime_scope_destinations", "runtime_scope_index")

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

def _file(short_path, workspace_root = ""):
    return struct(
        short_path = short_path,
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
    unittest.suite(name, runtime_scope_destinations_test)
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

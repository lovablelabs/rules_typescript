"""npm_directory_lookup against the walk of npm_directory_bindings from every directory, and the contexts of shared lookups."""

load("@bazel_skylib//lib:unittest.bzl", "asserts", "unittest")
load("//ts/private:node_modules.bzl", "npm_directory_bindings", "npm_directory_lookup", "npm_lookup_index", "runtime_npm_contexts")

# (package name, runfiles path of its link): one of each kind of declared path the walk reads at a directory.
_LINKS = [
    ("react", "_main/node_modules/react"),
    ("react", "_main/app/node_modules/react"),
    ("lodash", "_main/app/lib/node_modules/lodash"),
    ("@s/p", "_main/node_modules/@s/p"),
    ("@s/p", "_main/app/node_modules/@s/p"),
    # A link on a scope path hides the names beneath that scope, from a directory that links nothing itself.
    ("alias", "_main/app/library/node_modules/@s"),
    # A link inside a linked package.
    ("pkg", "_main/app/node_modules/pkg"),
    ("dep", "_main/app/node_modules/pkg/node_modules/dep"),
    # Declared paths that are a node_modules directory and a plain directory.
    ("tree", "_main/app/lib/node_modules"),
    ("plain", "_main/app/lib/deep"),
    # A link named node_modules in a node_modules directory, a link beneath it, and a scoped package of that name.
    ("node_modules", "_main/x/node_modules/node_modules"),
    ("y", "_main/x/node_modules/node_modules/y"),
    ("@x/node_modules", "_main/app/node_modules/@x/node_modules"),
    # Another repository.
    ("react", "dep/node_modules/react"),
]

def _directories():
    """Each link, the places beside and beneath it, and every directory above those."""
    seeds = ["", "node_modules", "_main/src/deep/er", "_main/app/library/sub", "dep/src", "a//b"]
    for _name, link in _LINKS:
        seeds.extend([
            link,
            link + "/lib",
            link + "/node_modules",
            link + "/lib/node_modules/inner",
            link.rpartition("/")[0] + "/other",
        ])
    seen = {}
    for seed in seeds:
        current = seed
        for _ in range(seed.count("/") + 1):
            seen[current] = True
            current = current.rpartition("/")[0]
    return seen.keys()

def _npm_directory_lookup_test(ctx):
    env = unittest.begin(ctx)
    directories = _directories()
    subsets = [[]] + [[one] for one in _LINKS] + [
        [one, other]
        for position, one in enumerate(_LINKS)
        for other in _LINKS[position + 1:]
    ] + [_LINKS]
    compared = 0
    shared = 0
    mismatches = []
    for bindings in subsets:
        index = npm_lookup_index(
            {link: link for _name, link in bindings},
            {name: True for name, _link in bindings},
        )
        stores = {link: "store of " + link for _name, link in bindings}

        # Both orders, so that a directory is answered from one above it and from one beneath it.
        for order in [directories, reversed(directories)]:
            cache = {}
            for directory in order:
                found, key = npm_directory_lookup(0, index, stores, cache, directory)
                expected = {name: (link, stores[link]) for name, link in npm_directory_bindings(index, directory).items()}
                compared += 1
                if key != "0 " + directory:
                    shared += 1
                if found.items() != expected.items():
                    mismatches.append((directory, [link for _name, link in bindings]))
    asserts.equals(env, [], mismatches[:3], "lookups that differ from the walk, of {}".format(compared))
    asserts.true(env, shared * 4 > compared, "{} of {} lookups took the pair of a directory above".format(shared, compared))
    return unittest.end(env)

npm_directory_lookup_test = unittest.make(_npm_directory_lookup_test)

def _file(short_path, is_directory = False):
    basename = short_path.rpartition("/")[2]
    return struct(
        short_path = short_path,
        basename = basename,
        extension = basename.rpartition(".")[2],
        is_directory = is_directory,
        owner = struct(workspace_root = ""),
    )

def _listed(items):
    def to_list():
        return items

    return struct(to_list = to_list)

def _runtime_npm_contexts_test(ctx):
    env = unittest.begin(ctx)
    scope = _file("app/package.json")
    link = _file("node_modules/react")
    store = _file("node_modules/.store/react", is_directory = True)

    # Two modules of one source directory share their lookups, and each takes the manifest of its own runtime directory.
    modules = [
        (_file("app/a.ts"), _file("out/app/a.js")),
        (_file("app/b.ts"), _file("moved/app/b.js")),
    ]
    manifests = [_file("out/app/package.json"), _file("moved/app/package.json")]
    owner = struct(
        runtime_files = tuple(modules),
        runtime_scopes = ((scope, scope),),
        npm_bindings = (("react", link, store),),
    )
    module_paths = {runtime: ("_main/" + runtime.short_path, runtime) for _source, runtime in modules}
    available = {path: runtime for path, runtime in module_paths.values()}
    available.update({"_main/" + manifest.short_path: manifest for manifest in manifests})
    contexts, sets, inputs = runtime_npm_contexts(
        struct(workspace_name = "_main", label = "//:subject"),
        struct(owners = _listed([owner])),
        module_paths,
        available,
    )
    asserts.equals(env, [{"react": "_main/node_modules/.store/react"}], sets)
    asserts.equals(env, [
        {
            "module": "_main/" + runtime.short_path,
            "source": source.short_path,
            "bindings_set": 0,
            "package_scope": {"manifest": "_main/" + manifest.short_path, "bindings_set": 0},
        }
        for (source, runtime), manifest in zip(modules, manifests)
    ], contexts)
    asserts.equals(env, [store] + manifests, inputs)
    return unittest.end(env)

runtime_npm_contexts_test = unittest.make(_runtime_npm_contexts_test)

def npm_lookup_test_suite(name):
    unittest.suite(name, npm_directory_lookup_test, runtime_npm_contexts_test)

"""The repositories of the JavaScript runtimes a module declares by name.

The `ts` module extension's `node_runtime` and `js_runtime` tags each make a
hub repository named after the runtime. The hub holds the config_setting on
//ts/toolchain:js_runtime equal to the name, and one js_runtime_toolchain and
one `toolchain()` per platform the runtime has a binary for, so
`register_toolchains("@<name>//:all")` registers it and nothing lands in the
workspace's own packages. A `node_runtime` also makes `<name>_<platform>`, the
rules_nodejs repository of each platform's Node.

A name is global, since it is a value of one flag: the root module's
declaration of a name wins over another module's, and any other repeat fails.
"""

load("@rules_nodejs//nodejs:repositories.bzl", "nodejs_repositories")
load("//platforms:platforms.bzl", "PLATFORMS", "constraints")
load(":runtime.bzl", "NODE_PLATFORMS")

_HUB_BUILD = """load({runtime_bzl}, "js_runtime_toolchain")

package(default_visibility = ["//visibility:public"])

config_setting(
    name = "js_runtime",
    flag_values = {{{flag}: {name}}},
)
"""

_HUB_PLATFORM = """
js_runtime_toolchain(
    name = "{platform}_runtime",
    args_prefix = {args_prefix},
    runtime_binary = {binary},
    runtime_name = {runtime_name},
    tags = ["manual"],
)

toolchain(
    name = "{platform}",
    target_compatible_with = {constraints},
    target_settings = [":js_runtime"],
    toolchain = ":{platform}_runtime",
    toolchain_type = {toolchain_type},
)
"""

def _js_runtime_hub_impl(rctx):
    content = _HUB_BUILD.format(
        runtime_bzl = repr(str(rctx.attr._runtime_bzl)),
        flag = repr(str(rctx.attr._flag)),
        name = repr(rctx.attr.runtime),
    )
    for platform in sorted(rctx.attr.binaries):
        content += _HUB_PLATFORM.format(
            platform = platform,
            args_prefix = repr(rctx.attr.args_prefix),
            binary = repr(rctx.attr.binaries[platform]),
            runtime_name = repr(rctx.attr.runtime_name),
            constraints = repr(rctx.attr.constraints[platform]),
            toolchain_type = repr(str(rctx.attr._toolchain_type)),
        )
    rctx.file("BUILD.bazel", content)

_js_runtime_hub = repository_rule(
    implementation = _js_runtime_hub_impl,
    attrs = {
        "runtime": attr.string(mandatory = True),
        "runtime_name": attr.string(mandatory = True),
        "args_prefix": attr.string_list(),
        # Platform to a label string the hub's BUILD file names as written.
        "binaries": attr.string_dict(mandatory = True),
        "constraints": attr.string_list_dict(mandatory = True),
        "_runtime_bzl": attr.label(default = Label("//ts/private:runtime.bzl")),
        "_flag": attr.label(default = Label("//ts/toolchain:js_runtime")),
        "_toolchain_type": attr.label(default = Label("//ts/toolchain:js_runtime_type")),
    },
)

def _constraints(platforms):
    return {platform: [str(Label(c)) for c in constraints(platform)] for platform in platforms}

def _node_version(module_ctx, tag):
    version = tag.node_version
    if tag.node_version_from_nvmrc:
        version = module_ctx.read(tag.node_version_from_nvmrc).strip().removeprefix("v")
    parts = version.split(".")
    if len(parts) != 3 or not all([p.isdigit() for p in parts]):
        fail("ts.node_runtime(name = \"{}\"): \"{}\" is not a full Node version. Did you mean node_version = \"<major>.<minor>.<patch>\", such as \"26.15.0\", or an .nvmrc holding one?".format(tag.name, version))
    return version

# The nodejs.org archive of each platform in NODE_PLATFORMS, after
# "node-v<version>-".
_NODE_ARCHIVES = {
    "darwin_amd64": "darwin-x64.tar.gz",
    "darwin_arm64": "darwin-arm64.tar.gz",
    "linux_amd64": "linux-x64.tar.xz",
    "linux_arm64": "linux-arm64.tar.xz",
    "windows_amd64": "win-x64.zip",
}

def _node_release(module_ctx, name, version):
    """The release's archive per platform: [filename, strip_prefix, sha256].

    Read from the release's SHASUMS256.txt on nodejs.org, so any version takes
    the same path, and the archive of every platform in NODE_PLATFORMS must
    be listed. The result is a module extension fact, so JSON values only.
    """
    url = "https://nodejs.org/dist/v{}/SHASUMS256.txt".format(version)
    output = "node-{}-SHASUMS256.txt".format(version)
    if not module_ctx.download(url = url, output = output).success:
        fail("ts.node_runtime(name = \"{}\"): could not download {}. Did you mean a released Node version?".format(name, url))
    sums = {}
    for line in module_ctx.read(output).splitlines():
        sha, _, filename = line.strip().partition("  ")
        if filename:
            sums[filename] = sha
    release = {}
    for platform in NODE_PLATFORMS:
        filename = "node-v{}-{}".format(version, _NODE_ARCHIVES[platform])
        if filename not in sums:
            fail("ts.node_runtime(name = \"{}\"): {} lists no {}, so Node {} has no {} release.".format(name, url, filename, version, platform))
        strip_prefix = filename.removesuffix(".tar.gz").removesuffix(".tar.xz").removesuffix(".zip")
        release[platform] = [filename, strip_prefix, sums[filename]]
    return release

def node_runtime_name_error(name):
    """Why a ts.node_runtime may not take this name, or "".

    Args:
      name: The tag's name.

    Returns:
      The reason, or "" for a name it may take.
    """

    # rules_nodejs 6.7.7 picks Windows file names (node.exe) by "_windows_" in
    # the repository name, whatever its platform attribute says.
    if "_windows_" in name + "_":
        return ("ts.node_runtime(name = \"{}\"): the name holds \"_windows_\", or ends in " +
                "\"_windows\", and rules_nodejs reads that in a repository name as a Windows " +
                "Node: every platform's <name>_<platform> repository would point at " +
                "node.exe. Did you mean a name without it, such as \"{}\"?").format(name, name.replace("_windows", "_win"))
    return ""

def declare_js_runtimes(module_ctx, reserved):
    """Creates the repositories every node_runtime and js_runtime tag declares.

    Args:
      module_ctx: The ts extension's module context.
      reserved: Repository names the extension creates otherwise.

    Returns:
      The module extension facts: each Node version's release, by version, as
      _node_release reads it. A release in module_ctx.facts is not read again.
    """
    chosen = {}
    for mod in module_ctx.modules:
        for kind, tags in [("node_runtime", mod.tags.node_runtime), ("js_runtime", mod.tags.js_runtime)]:
            for tag in tags:
                seen = chosen.get(tag.name)
                if seen and seen.root and not mod.is_root:
                    continue
                if seen:
                    fail("ts.{}(name = \"{}\") in module {} declares a runtime ts.{}() in module {} already declares. A runtime name is global; did you mean another name, or to declare it once in the root module, whose declaration wins?".format(kind, tag.name, mod.name, seen.kind, seen.module))
                if kind == "node_runtime" and node_runtime_name_error(tag.name):
                    fail(node_runtime_name_error(tag.name))
                if tag.name in reserved:
                    fail("ts.{}(name = \"{}\"): the ts extension uses that repository name. Did you mean another name, such as \"node26\"?".format(kind, tag.name))
                chosen[tag.name] = struct(kind = kind, tag = tag, root = mod.is_root, module = mod.name)

    facts = {}
    for name in sorted(chosen):
        entry = chosen[name]
        tag = entry.tag
        if entry.kind == "js_runtime":
            for platform in tag.binaries:
                if platform not in PLATFORMS:
                    fail("ts.js_runtime(name = \"{}\"): binaries names platform \"{}\". Did you mean one of {}?".format(name, platform, sorted(PLATFORMS.keys())))
            if not tag.binaries:
                fail("ts.js_runtime(name = \"{}\"): binaries is empty. Did you mean binaries = {{\"linux_amd64\": \"@<repository>//:<binary>\"}}?".format(name))
            binaries = {platform: str(label) for platform, label in tag.binaries.items()}
            runtime_name = tag.runtime_name
        else:
            version = _node_version(module_ctx, tag)
            release = facts.get(version) or module_ctx.facts.get(version) or _node_release(module_ctx, name, version)
            facts[version] = release
            binaries = {}
            for platform in NODE_PLATFORMS:
                repo = "{}_{}".format(name, platform)
                nodejs_repositories(
                    name = repo,
                    platform = platform,
                    node_version = version,
                    node_repositories = {"{}-{}".format(version, p): archive for p, archive in release.items()},
                )

                # The hub sees its sibling repositories by their names.
                binaries[platform] = "@{}//:node_bin".format(repo)
            runtime_name = "node"
        _js_runtime_hub(
            name = name,
            runtime = name,
            runtime_name = runtime_name,
            args_prefix = tag.args_prefix,
            binaries = binaries,
            constraints = _constraints(binaries.keys()),
        )
    return facts

_NAME_DOC = """The runtime's name: the value of //ts/toolchain:js_runtime and of the
`js_runtime` attribute that selects it, and the name of the hub repository to
`use_repo` and register as `register_toolchains("@<name>//:all")`."""

node_runtime_tag = tag_class(
    attrs = {
        "name": attr.string(mandatory = True, doc = _NAME_DOC),
        "node_version": attr.string(doc = "The full Node version, such as \"26.15.0\"."),
        "node_version_from_nvmrc": attr.label(
            allow_single_file = True,
            doc = "An .nvmrc holding the full Node version; it wins over node_version.",
        ),
        "args_prefix": attr.string_list(doc = "Arguments placed before the entry script."),
    },
    doc = """A Node runtime by name, from the nodejs.org release of one version.

The release is fetched with rules_nodejs for every platform rules_typescript
supports. Its hashes are read once from the release's SHASUMS256.txt on
nodejs.org and kept as a fact in MODULE.bazel.lock, so a later evaluation of
the extension reads them from there.

    ts = use_extension("@rules_typescript//ts:extensions.bzl", "ts")
    ts.node_runtime(name = "node26", node_version_from_nvmrc = "//infra:.nvmrc")
    use_repo(ts, "node26")
    register_toolchains("@node26//:all")
""",
)

js_runtime_tag = tag_class(
    attrs = {
        "name": attr.string(mandatory = True, doc = _NAME_DOC),
        "binaries": attr.string_keyed_label_dict(
            allow_files = True,
            doc = "Platform (a key of PLATFORMS in //platforms:platforms.bzl) to the runtime executable for it.",
        ),
        "runtime_name": attr.string(default = "node", doc = "JsRuntimeInfo.runtime_name: the name diagnostics use."),
        "args_prefix": attr.string_list(doc = "Arguments placed before the entry script."),
    },
    doc = """Any runtime by name, from an executable per platform the module fetches.

    http_archive(name = "bun_linux_x64", build_file_content = 'exports_files(["bun"])', ...)
    ts.js_runtime(
        name = "bun1",
        runtime_name = "bun",
        binaries = {"linux_amd64": "@bun_linux_x64//:bun"},
    )
    use_repo(ts, "bun1")
    register_toolchains("@bun1//:all")
""",
)

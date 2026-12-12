"""`marked_<platform>` repositories in the layout rules_nodejs writes.

Each holds `node_bin`, a copy of the default runtime's node for that platform
under the basename marked_node. A copy, not a symlink, so the real path a
program reads from inside the process keeps the name.
"""

_BUILD = """load("{copy_file}", "copy_file")

copy_file(
    name = "node_bin",
    src = "{node_bin}",
    out = "bin/marked_node",
    allow_symlink = False,
    is_executable = True,
    visibility = ["//visibility:public"],
)
"""

def _marked_node_impl(rctx):
    rctx.file("BUILD.bazel", _BUILD.format(
        # Canonical labels: the repository has no mapping of its own.
        copy_file = str(Label("@bazel_skylib//rules:copy_file.bzl")),
        node_bin = str(Label("@nodejs_{}//:node_bin".format(rctx.attr.platform))),
    ))

marked_node = repository_rule(
    implementation = _marked_node_impl,
    attrs = {"platform": attr.string(mandatory = True)},
)

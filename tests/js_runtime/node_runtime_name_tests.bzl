"""Which names ts.node_runtime refuses: the extension fails with this reason."""

load("@bazel_skylib//lib:unittest.bzl", "asserts", "unittest")
load("//ts/private:runtime_repos.bzl", "node_runtime_name_error")

def _node_runtime_name_impl(ctx):
    env = unittest.begin(ctx)
    for name in ["node26", "node_win", "windows", "windowsnode", "node_windowsx"]:
        asserts.equals(env, "", node_runtime_name_error(name), name + " is a name ts.node_runtime takes")
    for name in ["node_windows_26", "my_windows", "_windows_"]:
        error = node_runtime_name_error(name)
        asserts.true(env, "rules_nodejs reads that in a repository name as a Windows" in error, name + " is refused, got: " + error)
    return unittest.end(env)

node_runtime_name_test = unittest.make(_node_runtime_name_impl)

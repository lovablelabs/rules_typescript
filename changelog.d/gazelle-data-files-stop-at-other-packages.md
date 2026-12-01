### Fixed

- **Gazelle no longer lists another Bazel package's files as a package's
  `srcs`.** A package's `srcs` take every regular file under its directory that
  no deeper TypeScript package owns, so a Go `go_binary` in a subdirectory had
  its `.go`, `go.mod` and `go.sum` files written into the TypeScript package
  above it as `cmd/tool/main.go`, and an empty `BUILD.bazel` beside `.bzl`
  files had them written as `bzl/defs.bzl`. Bazel refuses those labels: they
  reach into a subpackage. A directory whose BUILD file has no rules on disk, or
  holds a rule other than those a run withdraws from a directory that is no
  package (its `ts_compile`, `ts_test`, `ts_dev_server`, `ts_config` and config
  `filegroup`s, under any kind map), is a Bazel package of its own, so neither
  it nor anything below it adds files to the package above.

### Added

- **A `ts_test` or `ts_binary` can run on another Node than the rest of the
  build.** `//ts/toolchain:node_version` is the version a program's runtime
  should be, empty for the default. `js_runtime_toolchains(name, node_version,
  repository_prefix)` from `@rules_typescript//ts/toolchain:defs.bzl` declares
  the `js_runtime_type` toolchains of one version over a second rules_nodejs
  `node.toolchain`, and `node_version` on `ts_test` and `ts_binary` sets the
  flag on the program's edge to its runtime, so toolchain resolution selects
  them there. The default runtime toolchains match only an empty
  `node_version`. The target and its deps stay in their configuration: only
  the runtime is resolved in another.
  docs/rules/providers.md § Versioned Runtimes has the registration.

### Added

- **A `ts_test` or `ts_binary` can run on another JavaScript runtime than the
  rest of the build: Node of another version, Bun or Deno.**
  `//ts/toolchain:js_runtime` names the runtime a program runs on, empty for
  the default. `js_runtime_toolchains(name, runtime, binaries, runtime_name,
  args_prefix)` from `@rules_typescript//ts/toolchain:defs.bzl` declares the
  `js_runtime_type` toolchains of one named runtime from a binary per
  platform, and `node_runtime_toolchains(name, runtime, repository_prefix)`
  does it over a second rules_nodejs `node.toolchain`. `js_runtime` on
  `ts_test` and `ts_binary` sets the flag on the program's edge to its
  runtime, so toolchain resolution selects them there. The default runtime
  toolchains match only an empty `js_runtime`. The target and its deps stay
  in their configuration: only the runtime is resolved in another. The
  shipped test runners still assume Node. docs/rules/providers.md § Named
  Runtimes has the registration.

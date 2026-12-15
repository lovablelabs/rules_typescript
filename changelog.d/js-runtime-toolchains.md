### Added

- **A `ts_test` or `ts_binary` can run on another JavaScript runtime than the
  rest of the build: Node of another version, Bun or Deno.**
  `//ts/toolchain:js_runtime` names the runtime a program runs on, empty for
  the default. The `ts` module extension declares a runtime by name:
  `ts.node_runtime(name, node_version | node_version_from_nvmrc)` fetches a
  Node release with rules_nodejs, and `ts.js_runtime(name, binaries,
  runtime_name, args_prefix)` takes an executable per platform, for Bun or
  Deno. Each makes a hub repository `@<name>` to register with
  `register_toolchains("@<name>//:all")`. `js_runtime` on `ts_test` and
  `ts_binary` sets the flag on the program's edge to its runtime, so
  toolchain resolution selects it there. A name no toolchain matches fails
  analysis, whether the attribute or the flag names it. The default runtime
  toolchains match only an empty `js_runtime`. The target and its deps stay
  in their configuration: only the runtime is resolved in another. The
  shipped test runners still assume Node. docs/rules/providers.md § Named
  Runtimes has the registration.
- **`# gazelle:ts_js_runtime <name>` sets `js_runtime` for a tree.** Gazelle
  writes it on every `ts_test` and `ts_binary` in the directory and below; a
  subdirectory overrides it, and an empty value resets the tree to the default
  runtime. Gazelle owns `js_runtime` on both kinds where it runs: without a
  directive it removes the value unless `# keep` holds it.

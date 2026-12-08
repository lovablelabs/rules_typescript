### Breaking — lint

- **`TsLint` now rejects linters that modify their inputs.** `lint_action` passes `-verify-copies`, so a `ts.lint()` configuration whose `args` or plugins rewrite linted sources, configs, or data files (for example `--fix`) now fails with `validation changed input <file>; configure the tool in check-only mode`. Remove `--fix`-style flags from `ts.lint(args = ...)` so validation stays check-only.

### Fixed

- **`TsLint` stages linted sources and the discovered tsconfig as regular files inside the program root.** Previously `tsaction` symlinked `-source` files and `bazel-out/` back into the exec root, so realpath-following linters such as `oxlint`'s `import/no-cycle` resolved relative and `tsconfig.json` `paths` imports to exec-root paths distinct from the linted entry paths and missed dependency cycles. `lint_action` now passes `srcs` (both source-tree and generated) via `-copy` with `-verify-copies`, and `discoverProgramConfig` copies the generated `<name>.tsconfig.json` into real directories inside the program root (avoiding self-referential links to the program root) so `extends` and `paths` stay inside the program root.

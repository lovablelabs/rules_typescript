### Breaking — lint

- **`TsLint` now rejects linters that modify their inputs.** `lint_action` passes `-verify-copies`, so a `ts.lint()` configuration whose `args` or plugins rewrite linted sources, configs, or data files (for example `--fix`) now fails with `validation changed input <file>; configure the tool in check-only mode`. Remove `--fix`-style flags from `ts.lint(args = ...)` so validation stays check-only.

### Changed

- **A runnable's hidden `__native_program` target is always `manual`, and a
  test's `test.`-prefixed exec properties no longer reach it.** The program
  owns the check, lint, format and emit actions of a `ts_test`, `ts_binary`
  or `npm_bin`. The two targets now act as one Bazel target would:
  - The program is `manual`, so `//...`, `--build_tag_filters` and tag
    queries see only the public target, and the program builds as that
    target's dependency. Its validations still run through the public
    target's `_validation` output group. Before, `//...` with
    `--build_tag_filters` could match a program and not its test.
  - The program gets the runnable's tags, as every action of a single Bazel
    target does, and its `exec_properties` without `test.` keys. So a key
    such as `test.EstimatedComputeUnits` reaches the test action only, as on
    any Bazel test. Before, the program rule, which is no test rule and has no
    `test` exec group, rejected it, and analysis failed. Any other
    exec-group key still reaches the program, where Bazel checks it.
  - A legacy macro cannot read the keys of a `select()`, so an
    `exec_properties` given as a `select()` reaches the program whole, as
    before, and cannot hold a `test.` key.

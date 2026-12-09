### Changed

- **Analysis of `ts_test` and `ts_compile` over a large closure spends about
  a third less Starlark CPU and allocates 40% less memory.** The package-scope
  checks, the runfiles admission and the npm lookups walked the directories of
  every module of the closure, once per target. Their answers depend on a
  module's source and runtime directories, not on the file, so each now runs
  once per directory or pair of directories: the scopes a module reaches in
  `ts_compile`, and in `ts_test` the required scopes, the ancestor scope
  links, the staged-scope comparison, the opaque-entry check and the npm
  lookup contexts. `ts_binary` shares the required scopes, the opaque-entry
  check and the npm contexts, and `ts_dev_server` the npm lookups. A directory
  that adds nothing to an npm lookup shares the bindings map and the key of
  the directory above it, a scope index with a single scope directory answers
  by prefix, the runfiles paths hidden beneath another entry are found per
  directory without a sort, and the runfiles path of an ordinary File is built
  once instead of up to four times. In the Lovable monorepo (801 `ts_compile`
  and 244 `ts_test` programs, 1.17 million module pairs in the tests'
  closures), one analysis of all of them drops from 360 to 216 CPU-seconds of
  Starlark in one back-to-back pair of runs and from 351 to 238 in another,
  and from 121 to 71 GiB of allocation. Actions, arguments, written files and
  runfiles are unchanged.

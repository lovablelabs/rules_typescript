### Changed

- **Analysis of `ts_test` and `ts_compile` no longer lists every module of the
  closure for npm lookups and package-scope targets.** A vitest `ts_test`
  lists its owner record files and its live runtime Files, and its launcher
  derives the test's npm lookup contexts from them when the test starts,
  where analysis wrote them into the launcher config. The package-scope checks
  of `TsgoCheck`, `TsEmit` and `TsScopeCheck`, and a staged scope's
  `TsManifest`, read the compile's module pairs from a list that expands at
  execution, where their command lines carried one target per module, and a
  compile finds the mappings a dependency record holds only when its layout
  links dependency modules. `node` and `node_test` tests keep deriving their
  contexts at analysis for their native view. In the Lovable monorepo, one
  analysis of `//web/...` drops from 247 to 185 CPU-seconds of Starlark in one
  back-to-back pair of runs and from 257 to 189 in another. Across the
  monorepo, every vitest test derives the same npm contexts (1,153,865 over
  210 tests), and every package-scope check and staged manifest gets the same
  targets (2,369,711 over 707). A vitest test whose closure binds one npm link
  to two stores now fails when it starts instead of at analysis.

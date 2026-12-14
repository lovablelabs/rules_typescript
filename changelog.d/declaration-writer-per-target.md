### Added

- **`--//ts:declarations` takes `sources`, and `ts_compile` and `ts_test` take
  a `declaration_writer` attribute naming the writer for one target.**
  A `tsgo` declarations-only emit reads its dependencies' declarations, so the
  emits of a closure serialise to its depth; on a deep first-party graph that
  depth is the critical path. `sources` writes no declaration and publishes the
  program's sources instead, which is what the ruleset did before every program
  declared: a dependent compiles them, and no emit waits on another. A program
  that emits JavaScript still declares under `sources`, because its dependents
  resolve the emitted `.js` through the `.d.ts` beside it.
  `declaration_writer` names the writer for a single target whatever the flag
  says, so a repository moves off `sources` one target at a time rather than
  all at once. A declaring program needs its dependencies to declare: one whose
  dependency publishes sources now fails analysis naming that dependency,
  rather than reporting `TS6059` against the dependency's file.
  The default is unchanged.

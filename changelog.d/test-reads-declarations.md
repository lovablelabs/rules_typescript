### Breaking — ts_test

- **A test's program is its own `srcs`.** `ts_test` built its program with
  `package_program = True`, which joined the sources of every dep whose
  `tsconfig` was the test's -- in practice the compile beside it in the
  package. Each such source was then checked twice, once in the compile's
  program and once in the test's, and the test's `TsgoCheck` grew with the
  package rather than with the test. The test now reads that compile's
  declarations, as it already read every other dep's.

  A library's declaration emit now runs for its test. `TsgoDeclare` ran only
  where something read a target's `.d.ts`, so a library whose one dependent was
  its own test never ran it; the test reads those declarations now, and the
  emit runs under `--noEmitOnError`. Declaration diagnostics the check never
  reports -- TS4023, TS4058, TS4060, TS2742 -- therefore fail the build of a
  library that previously passed. Annotate the export the inference lands on.

  A test that type-checked against a source rather than a declaration can see
  the difference where the two disagree. The declaration of an unannotated
  JavaScript module is the common case: `export function f(a, b, c)` in a
  `.mjs` accepts `f(x, y)` from a program holding the source, and its emitted
  `.d.mts` writes all three parameters as required `any`, so the same call is
  TS2554. Annotate the JavaScript -- `@param {number} [c]` -- or give the
  parameter a default. A test that reached a module its `deps` do not name,
  and found it among the joined sources, now needs the edge.

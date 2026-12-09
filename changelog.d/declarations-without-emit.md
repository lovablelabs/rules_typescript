### Breaking — ts_compile

- **`emit = False` now publishes declarations, not sources.** `compile_program`
  reduced its `declarations` argument with `emit`, so a target that emitted no
  JavaScript wrote no `.d.ts` and handed its dependents its sources instead.
  Each dependent's program then held the transitive source closure, and every
  one of those sources was re-checked in every program that reached it. `emit`
  now governs JavaScript alone: every program writes its `.d.ts`, and a
  dependent type-checks against those.

  A program that publishes declarations has to be able to write its public
  types into one. An export whose inferred type names a library's internal
  module fails the emit with TS2883, TS4023, TS4058 or TS4060; export the
  interface the inference lands on, or annotate the value. The new
  `declarations` attribute is the escape where no annotation can name the type:
  `declarations = False` keeps the target publishing its sources. It is
  contagious upward -- a source-publishing dep puts sources outside its
  dependents' `rootDir` -- so use it only where the annotation is impossible.

  `ts_proto_library` and `ts_proto_closure` set it: the target type-checks the
  sources it just generated, while the library a dependent reads compiles their
  committed copies, and with `out_dir = "."` both would write the same `.d.ts`.

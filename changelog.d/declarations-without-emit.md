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
  interface the inference lands on, or annotate the value.

  Without `emit` the declarations go under `<name>.types/` rather than beside
  the sources, because nothing pins them to a `.js` of their own and two
  programs of one package can compile the same module path -- a generated tree
  and its committed copy. A dependent reads them through the module path, so
  only a rule reaching for the output path by hand sees the move.

  A JavaScript src whose `.d.mts` companion a dep publishes -- a `ts_codegen`
  writing it beside the `.mjs` -- gets no declaration of this program's: the
  companion holds that module path already.

  The written tsconfig excludes the directories tsaction lays a program root
  in, `<name>.program`, `.emit`, `.declare` and `.lint`. A root holds the
  action's inputs and links the output tree whole, the write path of an emit's
  `--outDir`, and the root is itself under that tree -- so a chain whose
  `include` names the directory above took those staged inputs a second time,
  at a path no `--rootDir` covered. Only an emit sets a `--rootDir` narrow
  enough to notice, which no `emit = False` target ran before.

  **One program now takes one owner per module.** A program that reached one
  module through two `ts_compile` targets over the same source, one with
  `emit = True` and one without, built before: the emitting one published a
  `.d.ts` and the other published its `.ts`, two coordinates. Both publish a
  declaration now, and a program that reaches both fails -- at analysis with
  "separate the conflicting source owners" where its layout moved, and
  otherwise at `tsaction` with "has distinct publications". Point such a
  dependent at one of the two owners; which one no longer changes what it
  type-checks against. `tests/dev_server`'s generated sources took the module
  `lib/index` from `:source_lib` while `//tests/dev_server:dev_app` took it
  from `:lib`, and they now share `:lib`.

### Fixed

- **A program that publishes declarations writes its manifest as built.** The
  as-built `package.json` was written only for a program that emitted
  JavaScript or whose layout moved; every other one published the authored
  file, whose `exports` and `imports` still name `.ts`. A consumer holding only
  that program's declarations cannot resolve a `.ts` target -- TypeScript
  resolves one to that exact file and never falls back to a `.d.ts` -- so an
  import of the package by name or through a `#` subpath failed with TS2307.

  The manifest is now written whenever the program declares, and its `types`
  conditions name the declarations. A program that emits no JavaScript leaves
  its runtime targets at the sources they already name, and adds no `type`
  the authored file does not declare: `manifest` takes `-emitted_js` for the
  rewrites that belong to an emit.

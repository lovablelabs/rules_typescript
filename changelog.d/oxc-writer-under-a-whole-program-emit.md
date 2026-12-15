### Fixed — ts_compile

- **`declaration_writer = "oxc"` now reaches a program whose JavaScript emit
  runs tsgo's whole program.** A program whose `module` is one tsgo emits --
  `commonjs` or a `node*` kind, whose per-file format oxc does not resolve --
  needs tsgo for the JavaScript, and tsgo writes a program's declarations
  alongside it, so the target's writer was accepted and silently ignored. oxc now declares beside that emit, in `OxcDeclare`, rather
  than tsgo inside it.

  Such a program gains one action and its declarations stop reading its
  dependencies'. It is also checked under `isolatedDeclarations` for the first
  time, so an export whose type a declaration cannot name without inferring it
  now fails; annotate it, or name the tsgo writer.

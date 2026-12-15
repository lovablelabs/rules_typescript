### Fixed — ts_compile

- **`declaration_writer = "oxc"` now reaches a program whose JavaScript emit
  runs tsgo's whole program.** A program that declares a module and emits it as
  anything but ES modules needs tsgo for the JavaScript, and tsgo writes a
  program's declarations alongside it, so the target's writer was accepted and
  silently ignored. oxc now declares beside that emit, in `OxcDeclare`, rather
  than tsgo inside it.

  Such a program gains one action and its declarations stop reading its
  dependencies'. It is also checked under `isolatedDeclarations` for the first
  time, so an export whose type a declaration cannot name without inferring it
  now fails; annotate it, or name the tsgo writer.

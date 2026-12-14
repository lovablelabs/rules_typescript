### Added

- **`declaration_writer = "oxc"` writes a program's declarations whether or not
  it emits JavaScript.** oxc wrote them inside the JavaScript emit, so a
  program without `emit` -- the default -- could name the oxc writer and still
  get tsgo's, which reads the whole program and so its dependencies'
  declarations. Declaration emission is now its own action, `OxcDeclare`, that
  takes the program's own sources and nothing else: a closure's declarations
  are written at once rather than up its depth. A JavaScript src keeps tsgo,
  since isolated declarations cannot be set beside `allowJs` (TS5053). The
  declarations-only emit tsgo runs keeps the `TsgoDeclare` mnemonic, so a
  failure and a profile say which tool ran.

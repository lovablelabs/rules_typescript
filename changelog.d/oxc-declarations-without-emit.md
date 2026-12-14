### Breaking — ts_compile

- **`--//ts:declarations=oxc` now reaches a program that emits no JavaScript,
  which is the `emit = False` default.** oxc wrote declarations only inside the
  JavaScript emit, so a non-emitting program under that flag silently got
  tsgo's writer instead. It now gets oxc's, in a declarations-only emit of its
  own, `OxcDeclare`, whose inputs are the program's own sources: a closure's
  declarations are written at once rather than up its depth, which is the point
  of the writer.

  A repository already building with `--//ts:declarations=oxc` sees those
  programs checked under `isolatedDeclarations` for the first time, so an
  export whose type a declaration cannot name without inferring it now fails
  where tsgo inferred it before. Annotate those exports, or set
  `declaration_writer = "tsgo"` on the target to keep the previous writer.

  A JavaScript src cannot be combined with isolated declarations (`TS5053`), so
  a program that has one and names the oxc writer now fails analysis naming the
  `.js` files, where the writer silently changed to tsgo before.

  `--modify_execution_info`, `--strategy` and anything else keyed on the
  `TsgoDeclare` mnemonic needs `OxcDeclare` alongside it: the declarations-only
  emit now says which tool runs it.

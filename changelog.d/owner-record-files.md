### Added

- **An owner record names its `<name>.owner.json` in `record_file`.**
  `ts_compile`, a `ts_test`'s program and `ts_codegen` write each record's
  modules, package scopes, canonical links and npm lookups to that file, for a
  consumer that reads them at execution. A consumer writes the file itself for
  a record without one, so a custom `TsInfo` producer needs no edit.

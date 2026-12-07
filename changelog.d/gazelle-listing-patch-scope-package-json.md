### Changed

- **A rewrite of an importer's `package.json` that leaves its name, type and
  self-referenced exports alone no longer lists the program again.** tsgo
  reads the nearest `package.json` above an importing file when it resolves a
  bare specifier, so a version bump or a new `exports` entry in a workspace
  package staled every program with a source in that package, and the patch
  sent each one back to tsgo. Listing entries now record each such file's
  `name`, `type` and a digest of its `exports`, and the patch keeps a bare
  specifier's resolution when those still match: `exports` counts only for a
  specifier under the package's own name. Relative, `#` and `paths`-mapped
  specifiers, and a `package.json` that does not scope the importer, resolve
  again as before. The patch state version moves to 8 and the listing cache
  format to 5: the first run after the upgrade lists every program once more.

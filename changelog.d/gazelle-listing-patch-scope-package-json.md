### Changed

- **A rewrite of an importer's `package.json` that leaves its name, type and
  entry fields alone no longer lists the program again.** tsgo reads the
  nearest `package.json` above an importing file when it resolves a bare
  specifier, so a version bump or a script change in a workspace package
  staled every program with a source in that package, and the patch sent each
  one back to tsgo. Listing entries now record each such file's `name`, `type`
  and a digest of its `exports`, `imports`, `main`, `types`, `typings` and
  `typesVersions`, and the patch keeps a bare specifier's resolution when all
  of them still match. Any change to an entry field resolves again, because
  another program may import the package through a `node_modules` symlink,
  a read its listing does not record. Facts read from a `package.json`
  rewritten during the run are not recorded. `#` and `paths`-mapped
  specifiers, and a `package.json` that does not scope the importer, resolve
  again as before. The patch state version moves to 8 and the listing cache
  format to 5: the first run after the upgrade lists every program once more.

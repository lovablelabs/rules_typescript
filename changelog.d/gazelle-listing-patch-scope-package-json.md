### Changed

- **A rewrite of a `package.json` that leaves what tsgo resolves through it
  alone no longer lists the program again.** tsgo reads the nearest
  `package.json` above an importing file, and the `package.json` of each
  package an import names, so a version bump or a script change in a
  workspace package staled every program with a source in that package or an
  import of it, and the patch sent each one back to tsgo. A probe under
  `node_modules` that a symlink leads to a first-party file, such as a
  workspace package's `package.json`, is now recorded as a read of the
  importer at its real path; before, the listing recorded no read of it, and
  an `exports` edit there could leave an importer's edge stale. Listing
  entries record each found `package.json`'s `name`, `type` and a digest of
  its `exports`, `imports`, `main`, `types`, `typings` and `typesVersions`.
  For the `package.json` that scopes the importer, the patch keeps a
  resolution when the name and type match, and for an import of the
  package's own name, the digest too. For a package an import reaches through
  `node_modules`, it keeps the resolution when every one of those fields
  matches. In both digests, `exports` is narrowed to the subpath the import
  asks for: the subpath's own key, or every pattern and folder key when it
  has none. Adding or renaming another export patches.
  Facts read from a `package.json` rewritten after the run took its stat line
  are not recorded. `#` and `paths`-mapped specifiers and directory imports
  resolve again as before. The patch state version moves to 10 and the
  listing cache format to 5: the first run after the upgrade lists every
  program once more.

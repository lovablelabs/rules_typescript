### Changed

- **A lockfile change lists again only the programs whose packages moved.**
  A listing now reads the `node_modules` entries its resolution looked at,
  each package link and each lookup that found nothing, in place of pnpm's
  install markers. pnpm 11's global virtual store names a package directory
  by a hash of its whole dependency graph, so a link that still points where
  it did stands for every file under it. A listing whose entries are not all
  absent, links into that store or links to first-party directories, or whose
  config extends a package, still reads the install markers.

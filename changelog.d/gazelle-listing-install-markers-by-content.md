### Changed

- **A `pnpm install` that changes nothing no longer lists every program
  again.** The listing cache keeps no probe under `node_modules`, so it
  treats pnpm's install markers, `node_modules/.modules.yaml` and
  `node_modules/.pnpm/lock.yaml`, as the sign that a package moved, and it
  compared their stat. pnpm rewrites both files on every install, even when
  nothing changed, so a no-op install staled every listing. The markers are
  now compared by content: a same-bytes rewrite keeps every listing, and an
  install that changes either file stales them as before. The first run after
  the upgrade lists every program once more.

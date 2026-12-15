### Fixed

- **A lockfile that pnpm 12 writes for a project that pins pnpm is read
  correctly.** pnpm 12 opens such a lockfile with a `---` document that locks
  pnpm itself, with its own `importers:`, `packages:` and `snapshots:`. The npm
  extension, the `ts.tsgo(pnpm_lock = ...)` reader and Gazelle now read only
  the last document.

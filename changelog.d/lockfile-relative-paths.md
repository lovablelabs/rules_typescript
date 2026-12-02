### Added

- **`npm.translate_lock(lockfile_relative_paths = True)` reads a lockfile
  pnpm wrote for a workspace rooted beside it.** pnpm writes importer keys
  and `link:` targets against the lockfile's own directory, so a lockfile in
  `apps/mobile` links a repo package as `link:../../packages/shared`. Read
  against the workspace root, that path climbs out of it and the link was
  dropped with no error. With the attribute set, importer keys and links are
  resolved from the lockfile's package. The default keeps reading them
  against the workspace root, which is the same for a lockfile at the root.

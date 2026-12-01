### Added

- **`-ts_evict_parses` frees in-process parses as the walk leaves them.** The
  in-process listings keep every file they parse until the walk ends: about
  3.7 GB of a large workspace's cold run. With the flag, a file's parse is
  dropped once the walk has left the smallest directory that holds the file
  and the project of every listing that read it, and no listing of a project
  there is queued or running. A pnpm store file is scoped to every project
  whose lockfile importer reaches its package. A later reader parses the file
  again, so listings and BUILD files are unchanged. Off by default.

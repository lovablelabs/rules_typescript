### Added

- **`-ts_drop_parses` frees in-process parses as the walk leaves them.** The
  in-process listings keep every file they parse until the walk ends. With the
  flag, a file's parse is dropped once the walk has left the smallest
  directory that holds the file and the project of every listing that read
  it, and no listing of a project there is queued or running. A pnpm store
  file is scoped to every project whose lockfile importer reaches its
  package. A later reader parses the file again, so listings and BUILD files
  are unchanged. The flag is off by default until it lowers the peak RSS of
  a cold full Gazelle run over a large workspace, the "Maximum resident set
  size" that `/usr/bin/time -v gazelle` prints with and without the flag.
  Then dropping turns on by default and the flag is removed.

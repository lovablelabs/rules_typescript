### Changed

- **`-ts_parallel` decodes cached listings ahead of the walk on scoped runs
  too.** A scoped run, such as the pre-push hook's over the packages a change
  touches, still configures most of the repository and takes most of the
  cached listings, but only a full run decoded them on the predecode workers.
  Every run with `-ts_listing_cache` now predecodes the keys the last full run
  took; only a full run rewrites that list. A scoped run over a large module
  with a warm cache went from 34 s to 15 s.

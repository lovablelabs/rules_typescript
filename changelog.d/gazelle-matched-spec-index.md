### Changed

- **Gazelle lists a projection that roots many files in linear time.** tsgo's
  `--explainFiles` names, for every root, the `files` entry or `include` spec
  that matched it, and it normalised every `files` entry again for every root:
  quadratic in a projection's roots. The in-process typescript-go release is
  patched (`release-matched-spec-index.patch`) to index the specs once per
  config. Each projection of a 58k-file program took 60–128 s and now takes
  about 8 s; listings are unchanged.

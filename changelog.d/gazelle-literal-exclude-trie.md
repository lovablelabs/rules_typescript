### Changed

- **A listing that excludes thousands of generated outputs no longer matches
  every path against each exclude.** Compiler discovery excludes each generated
  output literally, and tsgo's include expansion tried every pattern on every
  file and directory. The in-process typescript-go release is patched
  (`release-literal-exclude-trie.patch`) to look up case-sensitive excludes
  without wildcards in a trie of path components. One such listing took 97 s
  and now takes 16 s; listings are unchanged.

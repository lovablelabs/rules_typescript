### Added

- **`CLAUDE.md` and `REVIEW.md`, the two files Claude Code Review reads.**
  The review reads a repository's rules from `CLAUDE.md` and its review
  instructions from `REVIEW.md`. This repository had neither: its rules are in
  `AGENTS.md`. `CLAUDE.md` imports `AGENTS.md`, so the rules stay in one file.
  `REVIEW.md` adds no rule. It says which findings count as Important, names
  the three things every pull request is checked for (a test that asserts, a
  changelog fragment, the page under `docs/`), and keeps a review off what CI
  already fails on, lockfiles and the sources of fixtures that are wrong on
  purpose.

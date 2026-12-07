### Added

- **`CLAUDE.md` and `REVIEW.md`, the two files Claude Code Review reads.**
  The review reads a repository's rules from `CLAUDE.md` and its review
  instructions from `REVIEW.md`. This repository had neither: its rules are in
  `AGENTS.md`. `CLAUDE.md` imports `AGENTS.md`, so the rules stay in one file.
  `REVIEW.md` adds no rule. It makes a break of a rule in `AGENTS.md`
  Important and a remark on naming a Nit at most, names the three things every
  pull request is checked for (a test that asserts, a changelog fragment, the
  page under `docs/`), and keeps a review off what `ci.yml` already fails on
  and off fixture sources that are wrong on purpose.

# Review instructions

`AGENTS.md` holds this repository's rules, and `CLAUDE.md` imports it. This
file says how a review weighs them and what it leaves alone. It adds no rule.

## Severity

A review's own judgement of severity stands, with two changes:

- A break of a rule under "Rules" or "Anti-Patterns" in `AGENTS.md` is
  Important. These are build rules, and a mistake in them surfaces in a
  consumer's build, far from the change.
- A remark on naming or on a comment's wording, and a suggestion to
  restructure code that is correct, are Nit at most.

## Always check

- New behaviour has a test that asserts it, and no test is deleted or tagged
  `manual` for the change to pass.
- The pull request adds a fragment to `changelog.d/`. The one exception is a
  dependency bump that changes nothing for a consumer. A breaking change's
  fragment is under `### Breaking — <area>` and states the edit a consumer has
  to make, and a bump that raises a compatibility floor is a breaking change.
- A change to a rule attribute, a provider or a Gazelle directive updates its
  page under `docs/` in the same pull request.

## Do not report

- What `.github/workflows/ci.yml` already fails a pull request on:
  `buildifier` and `gofmt` formatting, `go vet`, the docs build, and the
  checks it runs from `tools/ci/`.
- A fixture source under `tests/` that is wrong on purpose, so that a rule
  fails on it. Report one only when the test over it does not expect the
  failure.

## Evidence

A finding about behaviour cites the `file:line` it rests on. A name or a
comment is not evidence of what the code does.

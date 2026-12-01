# Review instructions

`AGENTS.md` holds this repository's rules, and `CLAUDE.md` imports it. This
file says how a review weighs them and what it leaves alone. It adds no rule.

## What Important means here

These are build rules. A mistake in them surfaces in a consumer's build, far
from the change. Reserve Important for a finding that makes a build or a test
wrong, or lets a wrong one pass, and for a break of a rule under "Rules" or
"Anti-Patterns" in `AGENTS.md`. Naming, comment wording and suggestions to
restructure are Nit at most.

## Always check

- New behaviour has a test that asserts it, and no test is deleted or tagged
  `manual` for the change to pass.
- The pull request adds a fragment to `changelog.d/`, unless it only bumps a
  dependency. A breaking change's fragment is under `### Breaking — <area>`
  and states the edit a consumer has to make.
- A change to a rule attribute, a provider or a Gazelle directive updates its
  page under `docs/` in the same pull request.

## Do not report

- What CI already fails on: `buildifier` and `gofmt` formatting, `go vet`, the
  docs build, and the checks under `tools/ci/`.
- Lockfiles: `pnpm-lock.yaml`, `package-lock.json`, `go.sum` and `Cargo.lock`.
- The source files of fixtures under `tests/`, `e2e/` and `examples/`. Many
  are wrong on purpose, so that a rule fails on them. Review the BUILD files
  there and what the tests assert.

## Evidence

A finding about behaviour cites the `file:line` it rests on. A name or a
comment is not evidence of what the code does.

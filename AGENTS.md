# AGENTS.md

Run `sh scripts/lint.sh --install-hook` once in a new clone. Its hooks check each commit's message, `CHANGELOG.md`,
formatting, vet, staticcheck and the tests that read the source; fix what they report.

- One change per commit, its detail in the body.
- Run only the tests near your change, as `RUN=TestName scripts/test.sh`; the full suite is slow.
- A change users can see gets a bullet under `## Unreleased` in `CHANGELOG.md`, saying what they see.
- For UI, follow the review rules of `docs/DESIGN.md`.
- After your commit lands on main, remove your worktree and its branch.

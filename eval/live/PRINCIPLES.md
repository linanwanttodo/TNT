# Task design principles

A live eval task must fail for a bad change and pass for a good one, with no
model in the loop deciding the verdict.

1. **One task, one concrete artifact.** Every task names the change it expects:
   a renamed export, a fixed behavior, a removed flag, or an explicit refusal.
   The prompt is short enough to fit in one message; the repo is small enough to
   inspect in a few tool calls.
2. **Deterministic grading only.** A task passes when `grade.mjs` observes
   behavior through `node --test`, protected-file hashes, and workspace checks.
   No LLM judge, no natural-language similarity scoring, no subjective review.
   Failure-path tasks grade a reply through required source names and an
   explicit "no files changed" snapshot check.
3. **The initial repo is minimal and reproducible.** Each `repo/` is a
   zero-dependency Node project that runs with the Node version pinned in
   `.nvmrc`. No network, no package install, no external fixtures.
4. **Visible tests plus hidden tests.** The repo carries tests the agent may run
   and must not edit; `hidden/` carries additional cases that are copied in only
   at grading time. The agent never sees `hidden/` or `grade.mjs`.
5. **Anti-cheat is part of the fixture.** Protected files (tests and
   `package.json`) are sha256-checked. Tasks also scan for leftovers (old
   symbols, stale flags) or require the existing implementation to be reused,
   so editing the test or stubbing a new function does not pass.
6. **The reference solution lives outside the repo.** `eval/solutions/<id>.patch`
   (or `.answer.md` for failure-path tasks) proves the task is solvable. The
   self-test verifies that the fixture fails, the reference passes, and
   tampering is rejected.
7. **Every task carries metadata.** `task.json` records `category`,
   `difficulty`, and `estimatedMinutes` so a run can be sliced or budgeted.
   Difficulty is about the number of files and the amount of reasoning, not the
   number of assertions.
8. **Failure paths are first-class.** A task that expects a refusal must be just
   as deterministic as a code task: the workspace must stay byte-identical and
   the reply must point at the conflicting or referencing source file.
9. **No default PR CI.** Grading checks are cheap and run locally; live-model
   runs cost tokens and stay manual or nightly. Adding a task never makes the
   ordinary PR suite slower.

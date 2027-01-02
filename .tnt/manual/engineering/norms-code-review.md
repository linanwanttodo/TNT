---
title: "Code Review, Commit/PR Flow, and ADRs"
domain: engineering
tags: [code-review, pull-request, git-workflow, commits, branching, adr, documentation, codeowners]
symptoms:
  - "PR sits unreviewed for days"
  - "reviewer rubber-stamps a 2000-line pull request"
  - "merge conflicts every day on a long-lived feature branch"
  - "commit history unreadable, cannot revert one change"
  - "rejected ... non-fast-forward / fatal: not possible to fast-forward, aborting"
  - "force-push overwrote a teammate's commits"
  - "no one remembers why this service uses Kafka"
  - "docs and ADRs missing or outdated"
risk: medium
---

# Code Review, Commit/PR Flow, and ADRs

## When to use

Use this page when changes take too long to land, reviews are superficial or hostile, branches live for weeks, history cannot be reverted cleanly, or decisions keep getting re-litigated because nobody wrote them down. It covers the everyday path from a branch to a merged, documented change: small commits, short-lived branches, review norms, merge strategy, and Architecture Decision Records (ADRs). Commands use Git 2.30+ and GitHub CLI (`gh`) 2.x; the Git parts apply unchanged on GitLab, Gitea, and local-only repositories.

## 30-second triage

1. Measure the open PRs and their size: `gh pr list --state open --limit 20 --json number,title,additions,deletions,isDraft,createdAt`. A healthy queue has mostly PRs under ~400 changed lines and fewer than 2 business days old.
2. Check the current branch against its base: `git fetch origin && git log --oneline origin/main..HEAD`. More than ~10 commits or a branch older than 2-3 days is a warning sign.
3. Check whether required checks and reviews are enforced: `gh pr checks --required` and `gh pr view --json reviewDecision,mergeable,mergeStateStatus`. Expected healthy output is `pass` checks and `reviewDecision: APPROVED`.
4. Check decision records: `ls docs/adr 2>/dev/null || echo "no ADR directory"`. If major choices have no record, archaeology will cost time later.
5. Decide the branch: unreadable PR -> Safe default; bad merge already on main -> Stop the bleeding; missing decision context -> ADR section under Safe default.

## Stop the bleeding

- **Pause risky merges without blocking all work.** Turn off auto-merge on the affected PR with `gh pr merge --disable-auto`, or ask the team to hold merges while branch protection is tightened. Do not rewrite shared history to "clean up" main.
- **If a bad change reached main**, revert it forward instead of rewriting history:

  ```bash
  git switch main && git pull --ff-only
  git revert <bad-commit-sha>
  ```
  For a merge commit, keep the mainline parent: `git revert -m 1 <merge-sha>`. Expected output: a new commit titled `Revert "..."`. Open a revert PR if main is protected.
- **If someone force-pushed over a shared branch**, recover from the pusher's local reflog before anyone fetches or garbage-collects:

  ```bash
  git reflog show --date=iso <branch>
  git format-patch -o /tmp/recovered <old-sha>..<new-sha>
  ```
  **DANGER:** restoring a shared branch needs a force-push. Announce it first, save a backup (`git bundle create /tmp/branch-backup.bundle <branch>`), then push the recovered commit with a lease: `git push --force-with-lease origin <recovered-sha>:refs/heads/<branch>`.
- **Stop the oversized-PR bleeding**: convert the PR to draft (`gh pr ready <number> --undo` where your plan supports it, or the UI), ask the author to land the first independent slice, and move the rest to follow-up PRs. Do not review 2,000 lines line-by-line; review the design first.
- **Never run `git reset --hard`, `git push --force`, or `git clean -fd` on shared branches without a backup bundle and explicit team agreement.**

## Root cause and investigation

**Oversized or stale PRs.** Review quality drops sharply as diff size grows; defects hide in large diffs. Confirm with `gh pr view <number> --json additions,deletions,changedFiles,files` and inspect which files dominate: generated files, lockfiles, and vendored code should be split or excluded via `.gitattributes` (`linguist-generated=true` only affects UI; splitting is what makes review real).

**Long-lived branches.** Check divergence: `git rev-list --left-right --count origin/main...HEAD` prints `behind  ahead`. Dozens of commits behind means daily rebases and conflicts. Inspect recent merges: `git log --merges --oneline -20`; frequent large merge commits are a sign of batch integration.

**Commit history that cannot be reverted.** Run `git log --oneline --graph -20`. A single commit mixing refactor, feature, and formatting cannot be reverted or bisected safely. `git range-diff origin/main...old-head origin/main...HEAD` compares two versions of a rebased branch and shows exactly what changed during review.

**Missing ownership and review routing.** Check `cat .github/CODEOWNERS` (or `CODEOWNERS`, `docs/CODEOWNERS`). If no owner exists for critical paths, reviews stall or land unreviewed. Confirm routing on a live PR with `gh pr view <number> --json reviewRequests`.

**Decisions without context.** When a design choice looks strange, find the original change and discussion:

```bash
git log -S 'kafka' --oneline --all -- '*.go' | head -20
git blame -L 40,60 -- internal/config/config.go
gh pr list --state merged --search "kafka" --limit 10
```
Expected: the introducing commit, its PR, and review comments. If the rationale is only in a chat thread, write an ADR now and link it from the PR.

## Solutions

### Safe default

**Keep PRs small and single-purpose.** Target roughly 200-400 changed lines excluding generated code. Split by refactor-then-behavior: first PR renames/moves with no behavior change, second PR changes behavior. Stack dependent PRs with base branches (`gh pr create --base feat/part-1 --head feat/part-2`) or land sequentially behind a feature flag.

**Short-lived branches with readable commits.** Branch from an up-to-date main, rebase daily, and use Conventional Commits so tooling and humans can scan history:

```text
feat(api): add keyset pagination to /v1/events

BREAKING CHANGE: the `page` query parameter is removed; use `after`.
Refs: #123
```

Types: `feat`, `fix`, `docs`, `style`, `refactor`, `perf`, `test`, `build`, `ci`, `chore`, `revert`. Use `git commit --fixup=<sha>` during review and clean up with `git rebase -i --autosquash origin/main`. Update your branch with `git fetch origin && git rebase origin/main`; push with `git push --force-with-lease` (never bare `--force`). Expected rebase output: `Successfully rebased and updated refs/heads/<branch>.`

**Review norms that scale.**
- Author opens a draft PR early for design feedback; fills a short description: problem, approach, risk, rollback, test evidence, screenshots for UI. A reusable body skeleton:

  ```markdown
  ## Problem
  ## Approach (and alternatives rejected)
  ## Risk and rollback
  ## How it was tested
  Refs: #123
  ```

- Reviewer's first response within one business day. Review in passes: design/contract first, then correctness and edge cases, then security/data handling, then naming/tests. Use severity labels in comments: `blocking:`, `question:`, `suggestion:`, `nit:`, `praise:`. State whether a comment blocks approval.
- Author-side checklist before requesting review: diff is small and scoped; tests fail before and pass after the fix; no debug prints, secrets, or unrelated formatting; error paths and empty states handled; migration/rollback noted; docs or ADR updated when behavior or decisions change.
- Reviewer-side checklist: does this change match the stated problem? Are trust boundaries validated (input, authz, file paths, SQL/shell)? Are failures observable and bounded (timeouts, retries, partial failure)? Do tests assert behavior rather than implementation? Is anything unneeded that could be deleted?
- Approval means "I understand this and accept the risk", not "I skimmed it". Require at least one approval from `CODEOWNERS` for sensitive paths; do not self-merge without checks. Use `gh pr review <number> --approve -b "LGTM: verified migration and rollback"` or `--request-changes -b "blocking: ..."`.
- Automate what machines do better: formatting, lint, type checks, unit tests, secret scan, dependency review. Humans review logic, boundaries, failure modes, and test quality.

**Merge strategy.** Default to squash merge on a fast-moving main (`gh pr merge --squash --delete-branch`), with the PR title as a Conventional Commit. Use merge queues when several PRs compete for the same required checks. Protect main with required checks, required review, stale-approval dismissal, and no force-push. Expected merge output: `✓ Squashed and merged pull request #<n>`.

**Ownership routing.** A minimal `.github/CODEOWNERS` (last matching pattern wins; keep it short):

```text
*                       @org/core-team
/internal/auth/         @org/security-team
/deploy/                @org/platform-team
```

Platform notes: on Windows set `git config --global core.autocrlf input` and add a `.gitattributes` such as `* text=auto eol=lf` so line-ending churn does not pollute diffs; on case-insensitive macOS/Windows filesystems, `git mv Foo.go foo.go` needs a two-step rename (`git mv Foo.go tmp && git mv tmp foo.go`) or `core.ignorecase=false` awareness. `gh` works identically on Linux, macOS, and Windows (PowerShell quoting differs: use single quotes around JSON fields).

**Documentation and ADRs.** Keep docs next to code and review them in the same PR. For consequential decisions (new dependency, datastore, protocol, architecture boundary, security model), write an ADR in `docs/adr/NNNN-kebab-title.md` using a short Nygard-style format:

```markdown
# 7. Use Postgres advisory locks for migration coordination
Status: Accepted (2027-01-15)
Context: two replicas can start the migration job at once...
Decision: acquire pg_advisory_lock(<id>) before running migrations...
Consequences: requires a single database; lock timeouts must be alerted...
```

Statuses: `Proposed`, `Accepted`, `Rejected`, `Superseded by ADR-NNNN`, `Deprecated`. Never edit the meaning of an accepted ADR; supersede it with a new one and link both directions. Link the ADR from the PR and from the code or config it governs. Keep README, runbooks, and API docs tested or generated where possible so they do not drift.

**Documentation quality bar.**
- README answers: what is this, how to run it locally, how to test it, how to deploy it, where to get help. A new teammate should reach a running service without reading source code.
- Runbooks live next to the alerts that link them (`docs/runbooks/<service>.md`) and contain copy-pasteable checks, mitigations, and escalation contacts; update the runbook in the same PR that changes a procedure.
- API and config docs are generated from the source of truth (OpenAPI/proto/schema) or checked by a test, so examples cannot silently rot.
- Every doc has an owner (CODEOWNERS or a header line) and is reviewed like code; delete or archive obsolete pages instead of leaving contradictory instructions.
- Changes that alter user-visible behavior, configuration, or operations update docs in the same PR; reviewers treat missing docs on such changes as `blocking:`.
- Add a link check or docs build to CI if the repo has many Markdown pages, and verify relative links in the PR before merging.

### Alternatives and trade-offs

- **Trunk-based development** (small daily merges, feature flags) gives the fastest feedback and fewest conflicts; it requires strong automated tests and flag hygiene. **GitHub flow** (short feature branches + PR + main) is the default above and fits most teams. **GitFlow / release trains** (long-lived `develop` and `release/*`) suit shipped software with multiple supported versions and manual QA gates, but they multiply merge conflicts and delay feedback. Pick one and write it down.
- **Merge queue** costs CI capacity and adds latency but prevents "semantically conflicting" PRs from breaking main. Use it when main breaks weekly; skip it for tiny teams with low merge volume.
- **Merge commits vs rebase-merge vs squash.** Merge commits preserve branch topology and signed commits; squash keeps main linear and revertible per PR; rebase-merge keeps individual commits but rewrites SHAs. Choose squash for most product code, merge commits when individual commits matter (e.g., large open-source contributions), and never mix styles arbitrarily.
- **Synchronous or pair review** (pairing, mobbing) catches design issues earlier and spreads knowledge; it does not scale across time zones. Use it for risky or unfamiliar changes, and written PR review for routine ones.
- **RFC or design doc** before coding is better than an ADR alone for large, cross-team changes needing broad input; an ADR records the decision afterward. Keep RFCs time-boxed and link the resulting ADR.

## Verify the fix

```bash
gh pr view <number> --json additions,deletions,changedFiles,reviewDecision,mergeStateStatus,isDraft
gh pr checks <number> --required
git log --oneline --graph -15
git status --short --branch
git range-diff origin/main...HEAD@{1} origin/main...HEAD 2>/dev/null | head -40
```

Passing looks like: diff within budget, required checks `pass`, `reviewDecision` `APPROVED` where required, a linear readable history on main, no untracked junk, and every non-obvious decision linked to an ADR or issue. For the ADR check: `rg -l "Status: Accepted" docs/adr | wc -l` increases when decisions are made, and PR descriptions reference them.

## Rollback and aftercare

- Revert a merged PR with `git revert <sha>` (or `-m 1` for merge commits) and open a revert PR; do not rewrite main.
- If a squash-merged PR must be re-applied, revert the revert (`git revert <revert-sha>`) after fixing the cause.
- **DANGER:** restoring a branch that was force-pushed over requires a coordinated force-push from a backup bundle; verify the recovered tree with `git diff <old-sha> <recovered-sha>` first.
- After a review failure (bug escaped, decision reversed), add the missing check to CI or CODEOWNERS, and record the lesson in the ADR or postmortem instead of blaming a reviewer.
- Keep ADRs forever; mark obsolete ones `Superseded` rather than deleting them, so future readers can follow the chain.

## Common mistakes

- Asking for "one more look" on a 3,000-line PR and calling it review; splitting after approval is cheaper than reviewing a monolith.
- Force-pushing a shared branch without `--force-with-lease`, a backup, or a warning; teammates lose commits and review threads detach.
- Using `blocking:` comments as a substitute for a clear `--request-changes` review; authors cannot tell whether they may merge.
- Bikeshedding names and formatting that a formatter or linter should own.
- Squashing away useful commit messages or merging unrelated changes into one commit, making `git bisect` and `git revert` useless.
- Writing ADRs after the fact as justification, or letting them rot unlinked from code and PRs.
- Treating approval as a rubber stamp while CI is optional; required checks plus required review is the minimum gate.
- Rewriting `main` history to "undo" a merge instead of reverting forward.

## Official documentation

- [OWASP Top Ten](https://owasp.org/www-project-top-ten/) — security risk categories and mitigation guidance.
- [Semantic Versioning](https://semver.org/) — official SemVer specification.
- [Conventional Commits](https://www.conventionalcommits.org/en/v1.0.0/) — commit message convention and tooling interoperability.
- [RFC 2119](https://www.rfc-editor.org/rfc/rfc2119) — normative requirement keywords used in specifications.

## Related pages

- [Testing Strategy and Flaky Test Triage](./norms-testing-flaky-tests.md)
- [CI/CD, SemVer Releases, and Supply-Chain Hygiene](./norms-ci-cd-release.md)
- [Observability, Incident Response, and Postmortems](./norms-observability-incident.md)
- [Refactoring, Legacy Code, and Technical Debt](./theory-refactoring-legacy-debt.md)
- [Architecture, Design Patterns, and Build-vs-Buy](./theory-architecture-patterns.md)
- [Coupling, Cohesion, Boundaries, and Complexity](./theory-coupling-cohesion.md)
- [Engineering Manual Index](./INDEX.md)

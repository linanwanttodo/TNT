---
title: "Cherry-Pick, Bisect, Blame, and History Archaeology"
domain: git
tags: [cherry-pick, backport, bisect, blame, pickaxe, log, regression, archaeology, blame-ignore-revs]
symptoms:
  - "how do I backport a fix to a release branch"
  - "error: could not apply <sha>... during cherry-pick"
  - "The previous cherry-pick is now empty"
  - "which commit introduced this regression"
  - "git bisect run script exit code"
  - "git blame shows the formatting commit instead of the real author"
  - "find the commit that added or removed a string"
  - "git log -S vs -G"
  - "who changed this line and when"
  - "first bad commit"
risk: medium
---

# Cherry-Pick, Bisect, Blame, and History Archaeology

## When to use

You need to copy a specific fix onto another branch (for example a release branch), find the exact commit that introduced a regression with binary search, or trace who changed a line and why using blame, `log -L`, and pickaxe searches. These tools answer different questions: cherry-pick *moves a change*, bisect *locates a culprit commit*, and blame/pickaxe *explain the history of code*.

## 30-second triage

1. **Cherry-pick**: `git status -sb` (target branch and clean tree), `git log --oneline -1 <sha>` (confirm the source commit), `git branch --show-current`. Then `git switch <target-branch>` and `git cherry-pick -x <sha>`.
2. **Bisect**: you need one known-bad ref (often `HEAD`) and one known-good ref (tag, release, or commit). The working tree must be clean (`git status -sb`). Start with `git bisect start <bad> <good>` and run the test for each checkout.
3. **Blame / pickaxe**: start narrow. `git blame -L <start>,<end> -- <file>` for current line attribution, `git log -L <start>,<end>:<file>` for the evolution of a range, and `git log -S'<string>' --oneline --all -- <path>` to find when a string appeared or disappeared.
4. Decide: port a fix → cherry-pick; unknown breaking commit → bisect; understand a line or search for a change → blame/pickaxe.

## Stop the bleeding

- **Cherry-pick conflict**: abort with `git cherry-pick --abort` to return to the pre-pick state, or resolve the files, `git add <files>`, and `git cherry-pick --continue`. Never commit conflict markers. If a cherry-pick already committed and is wrong: `git reset --keep HEAD~1` (unpushed) or `git revert HEAD` (pushed).
- **Bisect safety**: never start on a dirty tree; `git stash push -u -m "before bisect"` or commit first. Bisect checks out detached commits, so save your branch name. If you get lost, `git bisect reset` returns to the branch and commit you started from; `git bisect reset <commit>` returns to a specific commit.
- **Wrong bisect answer**: `git bisect log > /tmp/bisect.log` saves the session, edit out the mistaken line, then `git bisect reset && git bisect replay /tmp/bisect.log`.
- **`git bisect run` script errors**: exit code 0 means good, 1–127 (except 125) means bad, 125 means skip, and any other code (including 255 from `exit -1` or 128+ from shell signals) aborts the bisect. Build failures that are unrelated to the bug should `|| exit 125`, not fail the test. A flaky test gives a wrong culprit: rerun or replace it with a deterministic check.
- **Blame**: uncommitted edits are not attributed; commit or use `git blame HEAD -- <file>`. Do not rewrite shared history to "clean up" blame; use ignore-revs files and `--ignore-rev` instead.
- **Backports**: do not rewrite a release branch or cherry-pick a merge commit blindly; cherry-pick individual commits and verify with tests.

## Root cause and investigation

**Cherry-pick** computes the diff a commit introduced relative to its parent and applies it on top of `HEAD` as a new commit. The author is preserved, the committer becomes you, the date is now, and the SHA changes. Useful flags:

- `-x` appends `(cherry picked from commit <sha>)` to the message for traceability.
- `-n` / `--no-commit` stages changes without committing, so you can adapt them manually.
- `-e` edits the message; `-s` adds a `Signed-off-by` trailer.
- `A..B` picks a range (exclusive of `A`, inclusive of `B`); `A^..B` includes `A`.
- `-m 1` picks a merge commit relative to parent 1; without it Git refuses with `error: commit <sha> is a merge but no -m option was given.` Prefer picking the individual commits instead.
- `--allow-empty` keeps a commit that became empty; `--skip` skips the current commit during a conflicted sequence.

A pick that becomes empty prints `The previous cherry-pick is now empty, possibly due to conflict resolution.` — usually the change is already present on the target branch. Run `git cherry-pick --skip` to move on, or `git commit --allow-empty` if you intentionally want an empty commit. Use `git cherry -v origin/main release/1.2` to see which commits on the release branch have equivalent patches upstream (prefix `+` means no equivalent, `-` means already present).

**Bisect** performs a binary search between a good and a bad commit, checking out the midpoint each round:

```sh
git bisect start
git bisect bad                 # current HEAD is broken
git bisect good v1.4.0         # this tag was known to work
```

Output looks like `Bisecting: 12 revisions left to test after this (roughly 4 steps)`. After testing, run `git bisect good` or `git bisect bad`; when finished Git prints `<sha> is the first bad commit` followed by the commit summary. Then `git bisect reset`.

- `git bisect start <bad> <good>` sets both endpoints in one command.
- `git bisect skip` marks the current commit untestable; skipping commits adjacent to the culprit makes the result approximate.
- `git bisect terms` shows the current terms; custom terms work for non-bug searches, e.g. `git bisect start --term-old fast --term-new slow`.
- `--first-parent` follows only the first parent across merges, which is usually what you want on a merge-heavy main branch so you blame the merged PR rather than a side-branch commit.
- `--no-checkout` updates `BISECT_HEAD` instead of the working tree, useful for bare repositories or out-of-tree builds.
- `git bisect visualize` shows the remaining range (falls back to `git log` without a GUI).

`git bisect run <cmd>` automates the loop. Exit 0 = good, 1–127 except 125 = bad, 125 = skip, anything else aborts. Example script:

```sh
#!/bin/sh
# /tmp/bisect-test.sh
make -s || exit 125                    # untestable build, skip this commit
./run-tests.sh --case=bug-123 >/dev/null 2>&1
```

```sh
chmod +x /tmp/bisect-test.sh
git bisect start <bad> <good>
git bisect run /tmp/bisect-test.sh
git bisect reset
```

**Blame** attributes each line to the last commit that modified it:

```sh
git blame -L 42,60 -- src/parser.go
git blame -L :parseRequest -- src/parser.go      # range by function name
git blame -C -C -w -- src/parser.go              # detect moved/copied lines across files, ignore whitespace
git blame --ignore-rev <bulk-format-sha> -- src/parser.go
```

Blame tells you the last touch, not necessarily the original author: reformatting, renames, and file moves overwrite attribution. Use `-C -C` to follow copied lines, `-w` to ignore whitespace-only edits, and ignore-revs for bulk mechanical commits. Record those commits in a committed `.git-blame-ignore-revs` file (one SHA per line, `#` comments allowed) and configure:

```sh
git config blame.ignoreRevsFile .git-blame-ignore-revs
```

Hosting platforms such as GitHub also honor `.git-blame-ignore-revs` in their web blame view. Only list mechanical, non-functional commits (formatting, mass renames, generated-code updates); merge commits are not handled by `--ignore-rev`, so list the individual non-merge commits instead.

**Pickaxe and history search** find the commit that introduced or removed content:

```sh
git log -S'oldFunctionName' --oneline --all -- src/     # commits changing the count of the string
git log -G'featureFlag|toggle' --oneline --since=2026-01-01 -- src/   # commits whose diff matches regex
git log -p -S'oldFunctionName' -- src/                  # show full diffs of matching commits
git log --follow --oneline -- src/parser.go             # follow a single file across renames
git log --all --full-history -- '**/.env'               # find commits touching a path on any branch
git log -L 42,60:src/parser.go                          # evolution of a line range over time
git log --grep='ticket-123' --oneline                   # search commit messages
```

`-S` is exact-string (or regex with `--pickaxe-regex`) count changes: it catches additions and deletions of the string. `-G` matches commits whose patch text matches the regex, even when the count does not change. If `-S` finds nothing, drop the path filter or add `--all` — the string may have been added under a different path or on another branch.

## Solutions

### Safe default

**Backport a fix to a release branch:**

```sh
git fetch origin
git switch -c backport/fix-123 origin/release/1.2
git cherry-pick -x <sha>
# If conflicts: edit files, git add <files>, git cherry-pick --continue
git push -u origin backport/fix-123
```

For a range of commits, oldest to newest: `git cherry-pick -x <oldest>^..<newest>`. Check the result with `git log --oneline -5` and `git show -s --format=%B HEAD` (contains the cherry-pick trailer). When the change needs adaptation (different surrounding code, missing dependency), use `git cherry-pick -n <sha>`, adjust the files, stage, and commit with a message that references the original SHA and the reason for the difference.

**Find the first bad commit automatically:**

```sh
git status -sb                      # must be clean
git bisect start <bad-ref> <good-ref>
git bisect run /tmp/bisect-test.sh
git bisect reset
```

Or interactively when no script exists:

```sh
git bisect start
git bisect bad
git bisect good <good-ref>
# build and test, then:
git bisect good        # or: git bisect bad / git bisect skip
git bisect reset
```

After Git reports the first bad commit, inspect it with `git show <sha>` and confirm by checking out its parent (`git switch --detach <sha>^`) and reproducing the good behavior.

**Trace a line or a string:**

```sh
git blame -L 120,140 -- src/handler.go
git log -L 120,140:src/handler.go --oneline
git log -S'legacyTimeout' --oneline --all -- src/
git log -G'timeout.*30' --oneline --all -- src/
```

Combine with `git show <sha> -- <file>` to see the actual change and `git log --oneline <sha>^..<sha>` for context. To see all commits between the introducing commit and now that touched the same lines, `git log -L` is usually more direct than repeated blame.

**Adopt `.git-blame-ignore-revs`:**

```sh
git log --format='%H %s' --grep='^style:' -i > .git-blame-ignore-revs
# Review the file: keep only mechanical commits, remove functional ones.
git add .git-blame-ignore-revs
git commit -m "Add .git-blame-ignore-revs for formatting commits"
git config blame.ignoreRevsFile .git-blame-ignore-revs
git blame --ignore-revs-file .git-blame-ignore-revs src/handler.go
```

### Alternatives and trade-offs

- **Cherry-pick vs merge vs rebase for backports**: cherry-pick copies only selected commits and creates new SHAs (duplicate patches exist on both branches; future cross-merges may conflict). Merging main into a release branch brings everything, which is usually too much. `git rebase --onto release/1.2 <old-base> <topic>` replays an entire branch; `git format-patch` + `git am` moves patches by email or across repositories; `git apply` applies a raw diff without commit metadata.
- **`-x` traceability vs clean messages**: `-x` adds the source SHA, which helps audits and future conflict resolution; some projects strip it to keep messages short. `-s` adds a DCO signoff when the project requires it.
- **Manual bisect vs `git bisect run`**: manual works when testing is interactive; `git bisect run` is reproducible and faster for scripted tests, but only as good as its exit codes and build environment. Flaky tests, generated files left in the working tree, or tests depending on external services can produce a wrong result.
- **`--first-parent` bisect vs full graph**: on merge-heavy histories, full-graph bisect may land on side-branch commits; `--first-parent` finds the merge/PR on main that introduced the regression. Use full graph when the side branch itself is suspect.
- **Bisect alternatives**: when builds are too slow or tests flaky, narrow the range with `git log -S`/`git log -G`, `git log --since`/`--until`, or test release tags. `git bisect skip` trades precision for progress.
- **Blame vs `log -L` vs pickaxe**: blame answers "which commit last touched this line"; `log -L` answers "how did this range evolve"; `-S`/`-G` answer "which commit added or removed this text anywhere". Use `-C -C` blame when code moved, and ignore-revs when formatting hides the real author.
- **Compare a backport with the original**: `git range-diff main..<original> release/1.2..<backport>` shows how the cherry-picked patch differs from the source, which is much more informative than diffing raw commits.
- **`git worktree` for investigation**: you can run a bisect or inspect an old version in a separate worktree without disturbing your main checkout; note that `git bisect` itself operates on the repository's shared refs and working tree, so use a separate clone for a parallel bisect.

## Verify the fix

- **Cherry-pick**: `git log --oneline -3` shows the new commit; `git show -s --format=%B HEAD` includes `(cherry picked from commit <sha>)` when `-x` was used; compare patch IDs with `git show <sha> | git patch-id` versus `git show HEAD | git patch-id`, or run `git range-diff`; the target branch's tests pass and `git status` is clean.
- **Bisect**: the reported first bad commit reproduces the failure, and its parent passes (check out both and run the test); `git bisect reset` leaves you back on your original branch (`git status -sb`), and `git for-each-ref refs/bisect` is empty.
- **Blame/pickaxe**: `git blame --ignore-revs-file .git-blame-ignore-revs -L <range> -- <file>` shows the functional commit and author you expect; `git log -S'<string>' --oneline --all` returns the introducing commit; `git show <sha> -- <file>` confirms the change matches what you were looking for.

## Rollback and aftercare

- Undo a cherry-pick before committing: `git cherry-pick --abort`. After committing: `git reset --keep HEAD~1` (unpushed) or `git revert HEAD` (pushed); if it landed on the wrong branch, move it with `git branch`/`reset` as described in [undo-recovery](./undo-recovery.md).
- Bisect cleanup: always `git bisect reset`; if the run script left untracked build files, inspect `git status` and preview `git clean -nd` before removing them (**DANGER**: `git clean -fd` permanently deletes untracked files); restore stashed work with `git stash pop`; remove temporary scripts from `/tmp` or add them to the repository's tooling.
- Blame configuration: keep `.git-blame-ignore-revs` committed so teammates and hosting platforms benefit; if a functional commit was added by mistake, remove its SHA and commit the correction.
- Aftercare: add a regression test for the bug found by bisect; link the backport PR to the original PR/issue and note any differences; check `git cherry -v` before future backports to avoid duplicates; consider `git config --global blame.ignoreRevsFile` only per repository, since the file lives in the repository.

## Common mistakes

- Cherry-picking a merge commit without `-m`, or picking a range in the wrong order (`A..B` excludes `A`; use `A^..B` to include it).
- Resolving cherry-pick conflicts by copying one side wholesale, or committing leftover conflict markers.
- Forgetting to push the cherry-picked commit or picking onto the wrong target branch.
- Running `git bisect` on a dirty working tree, or forgetting `git bisect reset` and leaving the repository on a detached `HEAD`.
- Writing a `git bisect run` script that returns a test framework's "skipped" code (often 2 or 77) as if it were bad, or lets a build failure abort the bisect instead of exiting 125.
- Trusting a bisect result from a flaky test without reproducing it at the reported commit and its parent.
- Blaming a formatting or rename commit and missing the real author because `-C` and ignore-revs were not used.
- Ignoring functional commits in `.git-blame-ignore-revs` to hide authorship, or expecting `--ignore-rev` to ignore merge commits.
- Using `git log -S` with a path filter that hides the commit where the string was added under a different filename; use `--all` and `--follow` when needed.
- Rewriting a shared release branch instead of cherry-picking or reverting.

## Official documentation

- [Git Reference](https://git-scm.com/docs) — official command reference and manual pages.
- [Pro Git book](https://git-scm.com/book/en/v2) — official book covering Git workflows and recovery.
- [GitHub authentication docs](https://docs.github.com/en/authentication) — SSH keys, tokens and credential setup for GitHub remotes.

## Related pages

- [Undo and Recovery: Reset, Revert, Reflog, Stash, and Lost Commits](./undo-recovery.md)
- [Rebase vs Merge, Interactive Rebase, and Commit Hygiene](./rebase-vs-merge.md)
- [Merge Conflicts, Aborting Merges, and Undoing Bad Merges](./merge-conflicts.md)
- [History Rewrite, Force-Push Safety, and Leaked Secrets](./history-rewrite.md)

---
title: "Rebase vs Merge, Interactive Rebase, and Commit Hygiene"
domain: git
tags: [rebase, merge, interactive-rebase, squash, fixup, autosquash, update-refs, commit-hygiene, commit-message, range-diff]
symptoms:
  - "how do I squash commits before opening a PR"
  - "rebase vs merge which one should I use"
  - "error: cannot rebase: You have unstaged changes."
  - "CONFLICT during rebase and git status shows HEAD (no branch)"
  - "how do I edit an older commit message or add a file to an earlier commit"
  - "hint: You have divergent branches and need to specify how to reconcile them."
  - "commit --fixup / autosquash not reordering"
  - "writing good commit messages and atomic commits"
risk: medium
---

# Rebase vs Merge, Interactive Rebase, and Commit Hygiene

## When to use

You are deciding how to integrate a branch (merge commit, fast-forward, rebase, or squash merge), cleaning up a feature branch before review, editing or squashing earlier local commits, or trying to make commits small, reviewable, and easy to revert. The goal is linear, readable history on private branches, merge commits only where they carry meaning, and commit messages that explain *why* a change exists.

## 30-second triage

1. `git status -sb` — check the current branch, upstream, and whether the tree is clean. Rebase refuses to start with uncommitted changes (`error: cannot rebase: You have unstaged changes.` or `error: cannot rebase: Your index contains uncommitted changes.`).
2. See exactly which commits you are about to rewrite:
   ```sh
   git fetch origin
   git log --oneline --graph --decorate origin/main..HEAD
   git diff --stat origin/main...HEAD
   ```
   `origin/main..HEAD` lists commits on your branch not on main; `origin/main...HEAD` (three dots) shows the net changes on your branch since the merge base.
3. Decide:
   - Branch already pushed and shared with others, or contains merge commits from teammates → do not rewrite; merge or revert instead.
   - Private branch / PR branch you own → interactive rebase to clean up, then `git push --force-with-lease` (see [history-rewrite](./history-rewrite.md)).
   - Syncing with main before merging → rebase your branch onto `origin/main`, or merge main into your branch if the team prefers merge commits.
   - Last commit only needs a message or file fix → `git commit --amend` (no rebase needed).

## Stop the bleeding

- Before rewriting, record the original tip:
  ```sh
  git branch "backup/$(date +%Y%m%d-%H%M%S)"
  git rev-parse HEAD
  ```
  The backup branch keeps the pre-rewrite commits reachable even if the rebase result is wrong.
- Mid-rebase with ugly conflicts: `git rebase --abort` returns to the pre-rebase state. It works at any conflict stop before the rebase finishes.
- To skip the current commit during a rebase: `git rebase --skip` (drops that commit's changes; use rarely and verify afterwards).
- Finished rebase produced the wrong result: `git reset --hard backup/<timestamp>` or `git reset --hard ORIG_HEAD` (**DANGER**: discards uncommitted changes; commit or stash first). Old commits are also in `git reflog`.
- Never "fix" a rewritten branch with plain `git push --force`; use `git push --force-with-lease origin <branch>` and only on a branch nobody else is building on.
- Dirty tree: either stash manually (`git stash push -u -m "before rebase"`) or let Git do it with `git rebase --autostash origin/main`; do not bypass the check.
- Interrupted `git pull` with divergent branches: read the hint (`hint: You have divergent branches and need to specify how to reconcile them.`), then choose `git pull --ff-only`, `git pull --rebase`, or `git pull --no-rebase` explicitly instead of guessing.

## Root cause and investigation

Merge and rebase integrate the same changes with different history:

- **Merge** (`git merge main`) creates a merge commit with two parents. Existing commit SHAs are preserved, so it is safe for shared branches and preserves signed commits and exact review history. The graph becomes non-linear.
- **Rebase** (`git rebase main`) replays each commit of your branch onto a new base. Every replayed commit gets a new SHA. The result is a linear history that is easy to read with `git log`, `git blame`, and `git bisect`, but it rewrites history: anyone who pulled the old commits must re-sync, and signatures are dropped unless commits are re-signed.

The golden rule: rebase local or personal branches; do not rebase commits that other people have pulled, built on, or signed unless the whole team agrees and coordinates (see [history-rewrite](./history-rewrite.md)).

Why `git pull` complains: modern Git (2.27+) refuses to guess when your branch and its upstream have diverged. The full hint lists the three options:

```sh
git config pull.rebase false   # merge
git config pull.rebase true    # rebase
git config pull.ff only        # fast-forward only
```

Pick one per repository or globally. `pull.ff only` is the safest default because it fails instead of silently creating a merge commit; run `git pull --rebase` explicitly when you want your local commits replayed on top.

Check what a rewrite would do before running it:

```sh
git log --oneline origin/main..HEAD          # commits that will be replayed
git show <sha>                               # inspect a commit
git log --stat origin/main..HEAD             # files touched by each commit
git diff origin/main...HEAD                  # net diff of the branch
```

For commit hygiene, inspect your series as a reviewer would: `git log --format='%h %s' origin/main..HEAD`. A good series has atomic commits (each one logical change that builds and passes tests), an imperative subject line of about 50 characters (`Add retry to webhook delivery`, not `fixed stuff`), a blank line, and a body wrapped near 72 characters explaining why the change is needed and what it affects. Trailers go at the end (`Signed-off-by:`, `Co-authored-by:`, `Fixes: #123`, `Refs: PROJ-42`). If the project uses Conventional Commits (`feat(api): ...`, `fix: ...`), follow it. Never commit secrets, generated artifacts, or unrelated formatting churn in the same commit as logic changes.

## Solutions

### Safe default

**Sync a private branch with main without touching main's history:**

```sh
git switch main
git pull --ff-only
git switch feature/x
git rebase main
```

Or in one step without switching:

```sh
git fetch origin
git rebase origin/main
```

Resolve conflicts commit by commit, then `git add <file>` and `git rebase --continue`. When the rebase finishes, update the PR branch with `git push --force-with-lease origin feature/x`.

**Interactive rebase to clean up a series:**

```sh
git rebase -i origin/main
```

The editor opens a todo list, oldest commit first, one line per commit:

```text
pick 1a2b3c4 Add config loader
pick 5d6e7f8 fix typo
pick 9a0b1c2 Add retry loop
pick 3d4e5f6 wip tests
```

Commands you will use most:

- `pick` (or `p`) — keep the commit as is.
- `reword` (or `r`) — keep changes, edit the message.
- `edit` (or `e`) — stop at that commit so you can amend files or split it; finish with `git commit --amend` and `git rebase --continue`.
- `squash` (or `s`) — combine into the previous commit and edit the combined message.
- `fixup` (or `f`) — combine into the previous commit and discard this commit's message.
- `drop` (or `d`) — remove the commit entirely.
- `break` (or `b`) — pause here to inspect or run commands; resume with `--continue`.
- `exec` (or `x`) — run a shell command after the commit; `git rebase -i --exec 'go test ./...' origin/main` runs tests on every commit.

Reorder by moving lines, save, and close the editor. During a stopped rebase, `git rebase --edit-todo` reopens the remaining todo list, and `git rebase --abort` cancels everything. For scripted use, `GIT_SEQUENCE_EDITOR=: git rebase -i --autosquash origin/main` accepts the generated todo list without an editor.

**Autosquash fixup workflow (fix an earlier commit without manual todo editing):**

```sh
git add path/to/fixed-file
git commit --fixup=<target-sha>          # creates "fixup! <target subject>"
git rebase -i --autosquash origin/main   # Git moves fixup! right after its target
```

Variants: `git commit --fixup=amend:<sha>` folds changes in and lets you edit the target message; `git commit --fixup=reword:<sha>` only edits the message; `git commit --squash=<sha>` folds changes in and combines both messages. Set `git config --global rebase.autoSquash true` so plain `git rebase -i` autosquashes.

**Amend only the latest commit** (unpushed):

```sh
git add forgotten.txt
git commit --amend --no-edit
git commit --amend -m "New message"
```

**Update stacked branches while rebasing (Git 2.38+):**

```sh
git rebase --update-refs main
```

When another local branch points at a commit being rewritten, `--update-refs` moves that branch too, so stacked branches stay consistent. Enable by default with `git config --global rebase.updateRefs true`; check `git branch -vv` afterwards because any branch pointing into the rewritten range moves.

**Move a sub-range of commits onto a different base (`--onto`):**

```sh
git rebase --onto main old-base feature
```

This replays `old-base..feature` onto `main`, leaving `old-base` where it was. Use `git log --oneline main..feature` to confirm the result. `git rebase --root` rewrites from the first commit; `git rebase --keep-base` keeps the original merge base while editing.

**Merge integration when the team uses merge commits:**

```sh
git switch main
git merge --no-ff feature/x -m "Merge feature/x: webhook retries"
```

`--no-ff` records a merge commit even when a fast-forward is possible, preserving the branch boundary in history; omit it to allow fast-forward when linear.

**Verify a rewrite before force-pushing:**

```sh
git range-diff origin/main..backup/feature origin/main..feature
git diff backup/feature feature      # net difference (when base did not change)
```

`git range-diff` matches old commits to new commits and shows only the patch changes introduced by the rewrite. Expect every old commit paired with its rewritten version and no unexpected `!` differences.

### Alternatives and trade-offs

- **Merge instead of rebase**: preserves SHAs, signatures, and exact history; safer for long-lived shared branches and audit trails; no force-push needed. Cost: busier graph and merge commits in `git log`/`git bisect` (use `git bisect --first-parent` or `git log --first-parent`). Choose merge for release branches and branches with multiple contributors.
- **Rebase instead of merge**: linear history, clean `git log`/`git blame`, simpler `git bisect`, no merge commits. Cost: rewrites SHAs, requires `--force-with-lease`, invalidates review comment anchors and CI runs tied to old SHAs, drops commit signatures unless re-signed (`git rebase -S` or `commit.gpgsign true`), and conflicts may need resolving more than once.
- **Platform squash merge**: turns a noisy PR into one commit on main. Great for WIP-heavy branches; loses individual commit granularity and messages (the PR title/body becomes the commit). GitHub's "Rebase and merge" preserves individual commits but creates new commits whose signatures are not verified (see [remotes-auth](./remotes-auth.md)).
- **`git pull --rebase` vs `--no-rebase`**: configure per repository to match team convention. `pull.ff only` refuses divergence; `pull.rebase true` replays local commits; `pull.rebase false` merges. `rebase.autoStash true` avoids dirty-tree failures on pull.
- **`git rebase --rebase-merges`**: preserves merge commits and branch topology while rebasing a branch that contains merges. More powerful but conflict resolution across merge commits is error-prone; for a shared branch, prefer merging main in instead.
- **`git rebase --autostash`**: stashes and re-applies uncommitted changes automatically. Convenient, but if the pop conflicts after the rebase you resolve it like a stash conflict; manual stash gives more control.
- **`git history` (Git 2.54+, experimental)**: `git history reword <commit>`, `git history split <commit>`, `git history fixup <commit>` (2.55+), `git history drop <commit>` (2.56+) rewrite targeted commits without touching the working tree or index, updating descendant branches. It aborts on conflicts and does not support histories containing merge commits; useful for quick one-off fixes, not a replacement for `rebase -i`.
- **`git cherry-pick` vs rebase**: cherry-pick copies selected commits to another branch (backports); rebase moves a whole series onto a new base. See [cherry-pick-bisect-blame](./cherry-pick-bisect-blame.md).

## Verify the fix

- `git status -sb` shows the expected branch and `[ahead N]` (not `behind`, not diverged) relative to its upstream after the force-push.
- `git log --oneline --graph --decorate origin/main..HEAD` shows the intended commits in order with clean messages.
- `git range-diff origin/main..backup/feature origin/main..HEAD` pairs every old commit with a new one and shows no unintended patch differences.
- `git diff origin/main...HEAD` matches the net change you expect; the project's tests and linters pass on the final commit and, ideally, per commit via `--exec`.
- No backup refs left behind after verification (`git branch -vv | grep backup`), and the remote PR shows the new commit list.

## Rollback and aftercare

- Abort during a rebase: `git rebase --abort`. After a finished rebase: `git reset --hard backup/<timestamp>` or `git reset --hard ORIG_HEAD` (**DANGER** if the tree is dirty), or find the old tip in `git reflog`.
- Undo a push of rewritten history: you cannot "un-force-push" safely if others fetched; restore by force-pushing the backup branch only if coordinated (`git push --force-with-lease origin backup/<timestamp>:feature/x`, **DANGER** for collaborators). See [history-rewrite](./history-rewrite.md).
- Delete the backup branch after merge: `git branch -D backup/<timestamp>`; delete merged topic branches (`git branch --merged` shows candidates).
- Recommended configuration:
  ```sh
  git config --global pull.ff only
  git config --global rebase.autoSquash true
  git config --global rebase.autoStash true
  git config --global merge.conflictStyle zdiff3
  git config --global rerere.enabled true
  ```
  Add `rebase.updateRefs true` only if you work with stacked branches.
- If commits were signed before the rewrite, re-sign them: enable `commit.gpgsign true` and run `git rebase -S origin/main`, or configure signing per [remotes-auth](./remotes-auth.md).

## Common mistakes

- Rebasing a shared branch that teammates have pulled, then force-pushing over their work.
- Deleting or mis-editing `pick` lines in the todo list, dropping commits unintentionally; recover with `git reflog` or the backup branch.
- Forgetting that todo lines are applied top-to-bottom (oldest first) and putting a `squash` before the commit it should merge into.
- Resolving rebase conflicts with `--ours`/`--theirs` without remembering the inversion (`--theirs` keeps your commit while rebasing).
- Using plain `git push --force` after a rewrite instead of `--force-with-lease`, overwriting a teammate's push.
- Running `git pull` with no strategy configured and blindly accepting whatever happens (merge commit vs error).
- Amending or rewriting commits that are already merged into `main`.
- Writing commit messages like `wip`, `fix`, `update` with no explanation, bundling unrelated refactors, or committing generated files and secrets.
- Using `--update-refs` without realizing stacked branches moved; check `git branch -vv` after.
- Treating `git rebase -i` as safe on commits already pushed to a shared branch.

## Official documentation

- [Git Reference](https://git-scm.com/docs) — official command reference and manual pages.
- [Pro Git book](https://git-scm.com/book/en/v2) — official book covering Git workflows and recovery.
- [GitHub authentication docs](https://docs.github.com/en/authentication) — SSH keys, tokens and credential setup for GitHub remotes.

## Related pages

- [Merge Conflicts, Aborting Merges, and Undoing Bad Merges](./merge-conflicts.md)
- [Undo and Recovery: Reset, Revert, Reflog, Stash, and Lost Commits](./undo-recovery.md)
- [History Rewrite, Force-Push Safety, and Leaked Secrets](./history-rewrite.md)
- [Branches, Remotes, Push/Pull, Authentication, and Commit Signing](./remotes-auth.md)
- [Cherry-Pick, Bisect, Blame, and History Archaeology](./cherry-pick-bisect-blame.md)

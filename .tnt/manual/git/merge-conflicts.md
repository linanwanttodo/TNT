---
title: "Merge Conflicts, Aborting Merges, and Undoing Bad Merges"
domain: git
tags: [merge, conflict, merge-conflict, ours, theirs, rerere, merge-abort, bad-merge, ort, unrelated-histories]
symptoms:
  - "CONFLICT (content): Merge conflict in <file>"
  - "Automatic merge failed; fix conflicts and then commit the result."
  - "error: could not apply <sha>..."
  - "fatal: refusing to merge unrelated histories"
  - "error: commit <sha> is a merge but no -m option was given."
  - "how to accept ours or theirs during merge or rebase"
  - "merged the wrong branch and need to undo the merge"
  - "You have not concluded your merge (MERGE_HEAD exists)"
  - "Unmerged paths appear in git status"
  - "conflict markers left in file"
risk: medium
---

# Merge Conflicts, Aborting Merges, and Undoing Bad Merges

## When to use

`git merge`, `git pull`, `git rebase`, `git cherry-pick`, or `git revert` stopped with conflicts, or a merge was committed with the wrong content or on the wrong branch and needs to be undone. You will learn how to read conflict state, resolve or abort cleanly, take one side without confusion, and reverse a bad merge on both private and shared branches.

## 30-second triage

1. `git status -sb` and `git status` — shows the operation in progress and the conflicted paths. Short codes tell you the conflict type:
   - `UU` both modified; `AA` both added; `DD` both deleted.
   - `AU` added by us; `UA` added by them; `DU` deleted by us; `UD` deleted by them.
2. `git ls-files -u` — lists unmerged entries with stage numbers: stage 1 = common base, stage 2 = ours (`HEAD`), stage 3 = theirs (incoming). `git diff --name-only --diff-filter=U` gives just the paths.
3. Decide:
   - Resolve in place (safe default) and finish the operation.
   - Abort and return to the pre-operation state (`git merge --abort`, `git rebase --abort`, `git cherry-pick --abort`, `git revert --abort`).
   - The merge is already committed: reset locally if unpushed, or `git revert -m 1` if pushed.

## Stop the bleeding

- Do not commit while conflict markers remain, and do not blindly run `git add -A`. Check before staging:
  ```sh
  git diff --name-only --diff-filter=U
  git diff --check
  ```
  `git diff --check` reports leftover conflict markers and whitespace errors in the combined diff. On Git 2.56+, `git add --resolved` stages only unmerged paths and refuses to stage any file that still contains conflict markers.
- Abort cleanly to return to the exact pre-merge state:
  ```sh
  git merge --abort          # merge or pull conflict
  git rebase --abort         # rebase conflict
  git cherry-pick --abort    # cherry-pick conflict
  git revert --abort         # revert conflict
  ```
  If `git merge --abort` fails because of local changes, try `git reset --merge ORIG_HEAD`; as a last resort `git reset --hard ORIG_HEAD` (**DANGER**: discards uncommitted changes, inspect `git status` first).
- Bad merge already committed, not pushed: `git reset --keep ORIG_HEAD` (or `git reset --hard ORIG_HEAD`, **DANGER** if dirty) returns the branch to the pre-merge commit. Verify with `git log --oneline --graph -5` before continuing.
- Bad merge already pushed or on a shared branch: do not rewrite shared history. Revert the merge commit:
  ```sh
  git revert -m 1 <merge-sha>
  ```
  **DANGER** only if you instead force-push; `revert` is safe. `-m 1` selects the first parent (the branch that was checked out when you merged). Omitting it fails with `error: commit <sha> is a merge but no -m option was given.`
- If conflict markers were already committed: fix the files in a follow-up commit, or if unpushed, amend the merge commit (`git add <files> && git commit --amend --no-edit`); if pushed, make a normal fix commit.
- Never delete `.git/MERGE_HEAD` or hand-edit files under `.git` to "escape" a merge; use `--abort` or `reset --merge`.

## Root cause and investigation

A conflict happens when the two sides changed the same region differently, one side deleted or renamed a file the other modified, both added the same path, file modes differ, or binary content changed on both sides. Line-ending churn and unrelated histories are frequent false alarms.

Conflict markers in a working file look like this:

```text
<<<<<<< HEAD
current branch content (ours)
=======
incoming branch content (theirs)
>>>>>>> feature/login
```

Set `git config --global merge.conflictStyle zdiff3` to add a `||||||| <base>` section showing the original content; seeing the common ancestor usually makes the intended merge obvious. Regenerate markers with the base for one file via `git checkout --conflict=diff3 -- <file>` (or `--conflict=zdiff3`).

The most important trap is that "ours" and "theirs" are defined relative to `HEAD`, not to your branch's name:

- During `git merge` / `git pull` (merge): ours = the branch you are on (`HEAD`), theirs = the branch being merged in.
- During `git rebase`: `HEAD` is the new base being replayed onto, so ours = the upstream/base, and theirs = **your** commit currently being replayed. `git checkout --theirs <file>` keeps your own change while rebasing; `git checkout --ours <file>` keeps the upstream version. `git restore --ours` / `--theirs` follow the same stage 2 / stage 3 mapping.
- During `git cherry-pick`: ours = the target branch (`HEAD`), theirs = the picked commit.
- During `git revert`: ours = the current branch, theirs = the incoming side of the inverse patch (typically the reverted commit's parent content). When unsure, inspect `git show :2:<file>` and `git show :3:<file>`.

Inspect the three versions directly:

```sh
git show :1:path/to/file   # base
git show :2:path/to/file   # ours
git show :3:path/to/file   # theirs
git log --oneline --left-right --merge -- path/to/file   # commits from each side touching the file
git diff --cc -- path/to/file                            # combined diff of conflicts
```

For add/delete conflicts, pick the outcome explicitly: `git rm <file>` accepts the deletion, `git add <file>` keeps the file. For rename/rename conflicts, check `git status` for both paths and keep or delete each.

`fatal: refusing to merge unrelated histories` means the two branches share no common ancestor, common after `git init` plus adding a remote, merging an orphan branch (`gh-pages`), or merging unrelated repositories. If you intentionally need both histories, `git merge --allow-unrelated-histories <branch>`. If the local repository was initialized in the wrong directory, do not force the merge; clone the remote or reset onto `origin/main` instead.

Preview conflicts without touching the working tree (Git 2.38+):

```sh
git merge-tree --write-tree main feature/x
```

It prints the resulting tree ID, and on conflict prints the conflicted paths and exits non-zero; your working tree and index stay unchanged.

## Solutions

### Safe default

1. Inspect the conflict list and the three versions:
   ```sh
   git status
   git diff --name-only --diff-filter=U
   git ls-files -u
   git log --merge --oneline -- path/to/file
   ```
2. Edit each conflicted file to the intended final content, combining both sides where needed, and delete every marker (`<<<<<<<`, `=======`, `>>>>>>>`, and `|||||||` if `diff3` is enabled). Use `git mergetool` (`git mergetool --tool-help` lists available tools) or your editor's three-way merge view if that is easier.
3. Build or run the relevant tests before committing when practical.
4. Stage only the resolved paths:
   ```sh
   git add path/to/resolved-file
   git rm path/to/deleted-file        # when the resolution is deletion
   ```
   On Git 2.56+, `git add --resolved` stages all unmerged paths and aborts if any still contain markers.
5. Finish the operation:
   ```sh
   git commit                         # for a merge; the prepared merge message is used
   git rebase --continue              # for a rebase
   git cherry-pick --continue         # for a cherry-pick
   git revert --continue              # for a revert
   ```
6. Verify (see below), then push.

To take one side for a whole file during a **merge**:

```sh
git checkout --ours path/to/file     # keep current branch version
git checkout --theirs path/to/file   # take incoming branch version
git add path/to/file
```

During a **rebase**, remember the inversion: `--theirs` keeps your replayed commit, `--ours` takes the upstream base. `git restore --ours <file>` and `git restore --theirs <file>` are the modern equivalents of `git checkout --ours/--theirs`.

Enable conflict-resolution reuse when the same conflict recurs across merges or rebases:

```sh
git config --global rerere.enabled true
git rerere status            # paths rr-cache is tracking
git rerere diff              # what the recorded resolution looks like
git rerere remaining         # conflicts still unresolved
git rerere forget path/to/file   # discard a bad recorded resolution
```

`rerere` records resolutions in `.git/rr-cache` and re-applies them automatically; always review auto-resolved files before committing because a resolution recorded in a different context can be wrong.

### Alternatives and trade-offs

- **`-X ours` / `-X theirs`** on `git merge -X ours feature/x` auto-resolve textual conflicts in favor of one side while still merging non-conflicting changes. Convenient, but silently drops the other side's conflicting lines; review the result. This is not the same as `-s ours`.
- **`git merge -s ours feature/x`** records a merge commit but keeps **your entire tree**, discarding every change from the other branch. **DANGER**: only use it to mark a branch as merged when its changes were already applied elsewhere; `-X ours` is almost always what people actually want.
- **Strategy options for noisy conflicts**: `-X ignore-space-change`, `-X ignore-all-space`, or `-X renormalize` for whitespace/line-ending conflicts; `-X patience` or `-X histogram` can produce more readable diffs; `-X find-renames=<n>` adjusts rename detection. Fix root causes (line endings via `.gitattributes`, see [repo-hygiene-lfs](./repo-hygiene-lfs.md)) rather than relying on these every time.
- **Abort and reintegrate differently**: if a rebase conflict is messy, `git rebase --abort`, then either merge instead or squash locally. If a merge conflict is messy, abort, rebase your branch onto the target (`git rebase target`), and merge fast-forward.
- **Squash merge**: `git merge --squash feature/x` stages all changes as one uncommitted set (no merge commit). Conflicts are resolved the same way; because no merge parent is recorded, future merges of the same branch repeat the conflicts.
- **`--no-commit --no-ff`**: `git merge --no-commit --no-ff feature/x` stops before committing even on a clean merge so you can inspect the result before committing.
- **Undoing a pushed merge**: `git revert -m 1 <merge-sha>` is the safe default. Rewriting a shared branch (`git reset --hard ORIG_HEAD` + `git push --force-with-lease`) is only acceptable with team coordination; see [history-rewrite](./history-rewrite.md). Reverting a merge leaves the merged commits in history: to restore those changes later, revert the revert or cherry-pick the original commits.
- **Binary conflicts**: Git cannot merge binary files; choose a side (`--ours`/`--theirs`) or regenerate the binary, then `git add`. Avoid committing build outputs and lockfiles that change on every build.
- **Submodule conflicts**: the conflict is a gitlink (commit SHA) choice. Decide the intended submodule commit, run `git submodule update -- path` or check out the chosen commit inside the submodule, then `git add path`; inspect with `git diff --submodule=log`.
- **`git merge-tree --write-tree`** (2.38+): preview whether a merge conflicts without touching your checkout; useful in scripts and CI.

## Verify the fix

- `git status` shows no `Unmerged paths` and no operation in progress.
- `git diff --check` prints nothing; searching the previously conflicted files for markers returns nothing:
  ```sh
  git grep -n -E '^(<<<<<<<|=======|>>>>>>>)' -- path/to/file1 path/to/file2
  ```
  Expected: no output (and exit status 1).
- `git log --oneline --graph -5` shows the merge commit with two parents; `git rev-list --parents -n 1 HEAD` prints three SHAs (commit plus two parents).
- `git merge-base --is-ancestor feature/x HEAD` exits 0 when the branch is fully merged.
- After a revert: `git show --stat HEAD` shows the inverse change, and the reverted behavior or file is gone from `HEAD`.
- Run the project's tests or build on the merge result before pushing.

## Rollback and aftercare

- Before committing: `git merge --abort` (or the matching `--abort`) restores the pre-merge state. After committing but before pushing: `git reset --keep ORIG_HEAD` (or `--hard`, **DANGER**).
- After pushing: `git revert -m 1 <merge-sha>`; note that `ORIG_HEAD` is overwritten by later operations, so do not rely on it hours later.
- If abort leaves stale state (rare): `git status` shows the operation; `git merge --abort` again or `git reset --merge`. Do not delete files in `.git` by hand.
- Clean up temporary backup branches (`git branch -D backup/...`), enable `rerere.enabled` and `merge.conflictStyle=zdiff3`, and consider `git config --global pull.ff only` so `git pull` fails instead of creating an unexpected merge commit.
- Prevention: merge or rebase frequently to keep branches small; commit or stash local edits before merging; keep formatting and line-ending changes in separate commits; add normalization commits to `.git-blame-ignore-revs`.

## Common mistakes

- Using `--ours` or `--theirs` without remembering that they are reversed during a rebase (and `--theirs` keeps your own commit while rebasing).
- Running `git merge -s ours` when you meant `-X ours`: `-s ours` throws away the entire other branch's changes.
- Staging everything with `git add -A` and committing leftover conflict markers.
- Deleting `.git/MERGE_HEAD` or editing `.git` state to escape a conflict instead of aborting.
- Reverting a merge without `-m 1` and hitting `error: commit ... is a merge but no -m option was given.`
- Force-pushing a shared branch to undo a bad merge instead of `git revert -m 1`.
- Resolving a conflict by copying one whole file and silently losing legitimate edits from the other side.
- Using `--allow-unrelated-histories` to paper over a repository initialized in the wrong directory, duplicating the whole history.
- Committing after resolving only some paths, or forgetting to `git add` a resolved file and wondering why `git commit` refuses.

## Official documentation

- [Git Reference](https://git-scm.com/docs) — official command reference and manual pages.
- [Pro Git book](https://git-scm.com/book/en/v2) — official book covering Git workflows and recovery.
- [GitHub authentication docs](https://docs.github.com/en/authentication) — SSH keys, tokens and credential setup for GitHub remotes.

## Related pages

- [Undo and Recovery: Reset, Revert, Reflog, Stash, and Lost Commits](./undo-recovery.md)
- [Rebase vs Merge, Interactive Rebase, and Commit Hygiene](./rebase-vs-merge.md)
- [History Rewrite, Force-Push Safety, and Leaked Secrets](./history-rewrite.md)
- [Cherry-Pick, Bisect, Blame, and History Archaeology](./cherry-pick-bisect-blame.md)

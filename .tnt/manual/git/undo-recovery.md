---
title: "Undo and Recovery: Reset, Revert, Reflog, Stash, and Lost Commits"
domain: git
tags: [undo, reset, revert, reflog, stash, recovery, lost-commit, deleted-branch, accidental-commit]
symptoms:
  - "accidentally committed to the wrong branch"
  - "deleted a branch before merging it"
  - "git reset --hard lost my work"
  - "fatal: ambiguous argument 'HEAD~5': unknown revision or path not in the working tree"
  - "git reflog shows the commit but no branch points to it"
  - "stash pop conflicted and I think my stash is gone"
  - "how do I undo the last commit without losing changes"
  - "committed a file by mistake and need to remove it from the commit"
risk: high
---

# Undo and Recovery: Reset, Revert, Reflog, Stash, and Lost Commits

## When to use

You committed on the wrong branch, need to undo or amend a commit, deleted a branch, lost commits after a reset, rebase, or amend, or want to park uncommitted work with `git stash`. Git rarely destroys committed data immediately: old commits remain in the object database and in reflogs for weeks, so most mistakes are recoverable if you stop before garbage collection prunes them. This page covers Git 2.23+ (`git switch` and `git restore`); on older versions the `git checkout` equivalents still work.

## 30-second triage

1. `git status -sb` — shows the current branch, upstream state, staged/unstaged/untracked files, and any in-progress operation (`You are in the middle of a merge`, `rebase in progress`, and so on). Note whether the working tree is clean.
2. `git log --oneline --graph --decorate -10` and `git reflog -n 20` — confirm what `HEAD` points to now and every recent movement of `HEAD` with its reason (`commit`, `amend`, `reset: moving to`, `checkout: moving from`, `rebase`, `merge`).
3. Decide which case you are in:
   - Uncommitted edits you want to keep or discard → `git stash` or `git restore` below.
   - Commit exists only locally → `reset` or `commit --amend` (local rewrite).
   - Commit already pushed or shared → `git revert` (never rewrite shared history).
   - Commit or branch missing → `git reflog` / `git fsck`, then recreate the ref.

## Stop the bleeding

- Stop mutating the repository. Do **not** run `git gc --prune=now`, `git reflog expire --expire=now --all`, `git clean -fdx`, or re-clone over the repository. **DANGER**: `gc --prune=now` and `reflog expire --expire=now` delete unreachable commits immediately and remove the recovery path; `git clean -fdx` permanently deletes untracked and ignored files that Git never stored.
- Create a safety branch before any history surgery:
  ```sh
  git branch "backup/$(date +%Y%m%d-%H%M%S)"
  ```
  It points at the current `HEAD`. Confirm with `git branch -vv | grep backup`. Even if a later reset moves your working branch, the backup keeps the old commit reachable.
- Accidental commit on the wrong branch, not pushed: copy it to the right branch, then rewind the wrong branch.
  ```sh
  git status                     # make sure you know what is uncommitted
  git branch work/topic          # save the commit on a new branch
  git switch main                # the branch that should not have it
  git reset --keep HEAD~1        # refuses to overwrite uncommitted edits
  git switch work/topic
  ```
  Use `git reset --hard HEAD~1` instead of `--keep` only when the working tree is clean; **DANGER**: `--hard` discards uncommitted changes.
- Accidental commit already pushed to a shared branch: do not force-push. Undo it with `git revert <sha>`, which adds a new inverse commit without rewriting history. Reset plus force-push is only for your own unshared branch (see [history-rewrite](./history-rewrite.md)).
- Committed a secret or password: stop pushing, rotate or revoke the secret first, then follow [history-rewrite](./history-rewrite.md).
- Deleted branch: recover the tip SHA from `git reflog -n 40` (look for the last `commit:` entry or `checkout: moving from <branch>`) or from `git fsck --full --no-reflogs --unreachable | grep commit`, then run `git branch <branch> <sha>`.

## Root cause and investigation

Git commits are immutable snapshots. Branches are movable pointers to commits, `HEAD` points to a branch (or directly to a commit), and the reflog is an append-only log of pointer movements under `.git/logs/`. A commit becomes unreachable when no ref or reflog entry points to it; it is only physically deleted when `git gc` prunes unreachable objects. Defaults keep reachable reflog entries for 90 days and unreachable objects for 30 days (`gc.reflogExpire` and `gc.reflogExpireUnreachable`), so "lost" work usually still exists.

Inspect the reflog first:

```sh
git reflog -n 20
```

Expected output looks like this (each line is `<sha> HEAD@{n}: <action>: <detail>`):

```text
2c945cb HEAD@{0}: checkout: moving from unmerged to main
0bf5b72 HEAD@{1}: commit: not merged
2c945cb HEAD@{2}: checkout: moving from main to unmerged
2c945cb HEAD@{3}: commit (amend): seed
```

Interpretation: `HEAD@{1}` is the state one operation ago. Look for the entry just before the bad reset, amend, rebase, or branch deletion, or for a `commit:` entry that no branch contains now. `git reflog show <branch>` shows one branch's log, and `git reflog show origin/main` shows the remote-tracking log.

If the reflog no longer contains the commit, search unreachable objects (read-only):

```sh
git fsck --full --no-reflogs --unreachable | grep commit
```

Lines look like `unreachable commit 0bf5b72...` or `dangling commit 0bf5b72...`. Identify candidates with `git show --stat <sha>` and `git log --oneline -5 <sha>`, then restore with `git branch recovered-branch <sha>`. `git fsck --lost-found` additionally writes dangling objects into `.git/lost-found/`.

For stashes, run `git stash list`:

```text
stash@{0}: On main: wip: parser rewrite
stash@{1}: WIP on feature/x: 1a2b3c4 checkpoint
```

A stash entry is a commit kept alive by the `refs/stash` reflog. `git stash pop` removes the entry only when applying succeeds cleanly; on conflict the entry stays. After `git stash drop` or `git stash clear`, the commit becomes unreachable and can be found with `git fsck --no-reflogs --unreachable | grep commit`, then re-applied with `git stash apply <sha>`.

Check for in-progress operations with `git status`; abort commands are `git merge --abort`, `git rebase --abort`, `git cherry-pick --abort`, and `git revert --abort`. Many operations also record the previous tip in `ORIG_HEAD`: `git rev-parse ORIG_HEAD` shows it, and `git reset --hard ORIG_HEAD` undoes the last merge, rebase, or reset (**DANGER** on a dirty tree). `ORIG_HEAD` is overwritten by later operations.

Usual root causes: wrong branch checked out; `reset --hard` with uncommitted edits; `git branch -D` before verifying the merge; `rebase` or `commit --amend` replacing commits; `stash pop` conflict followed by `drop`; `git clean -fd` on untracked files; switching branches while local edits conflict with the target branch.

## Solutions

### Safe default

1. **Undo the last commit, keep the changes.** Pick the mode that matches what you want:
   ```sh
   git reset --soft HEAD~1    # commit undone, changes stay staged
   git reset HEAD~1           # commit undone, changes stay in working tree (mixed)
   git reset --hard HEAD~1    # DANGER: commit and all changes discarded
   ```
   After `--soft`, `git status` shows the changes staged; switch to the right branch and commit. Use `--hard` only when `git status` is clean or you truly want to lose the edits.
2. **Fix the last commit message or add a forgotten file** (unpushed only):
   ```sh
   git add forgotten.txt
   git commit --amend --no-edit            # keep message
   git commit --amend -m "Correct message"
   ```
   Amending creates a new SHA. If the commit is already pushed, see [history-rewrite](./history-rewrite.md) before pushing; never amend a commit others have pulled.
3. **Undo a pushed or shared commit with `revert`**:
   ```sh
   git revert <sha>           # creates a new commit that reverses <sha>
   git revert -n <sha>        # stage the reversal without committing
   git revert --continue      # after resolving conflicts: git add <files>, then continue
   git revert --abort         # cancel and restore the pre-revert state
   ```
   To revert a merge commit, pass the mainline parent: `git revert -m 1 <merge-sha>`, where parent 1 is the branch that was checked out when the merge was made. Reverting a merge does not erase the merged commits; re-merging the old branch later will not bring the reverted changes back, but you must revert the revert (`git revert <revert-sha>`) to restore them intentionally.
4. **Restore files or unstage changes**:
   ```sh
   git restore path/to/file                    # discard working-tree edits (DANGER: edits lost)
   git restore --staged path/to/file           # unstage, keep working-tree edits
   git restore --source=HEAD~1 path/to/file    # copy an older version into the working tree
   git restore -p path/to/file                 # choose hunks interactively
   ```
   On older Git: `git checkout -- file`, `git reset HEAD file`, `git show HEAD~1:file > file`.
5. **Recover a deleted branch or lost commit**:
   ```sh
   git reflog -n 30
   git branch recovered-branch <sha>
   git switch recovered-branch
   ```
   If the reflog has no entry:
   ```sh
   git fsck --full --no-reflogs --unreachable | grep commit
   git show --stat <sha>                 # identify the commit
   git branch recovered-branch <sha>
   ```
   To move the current branch onto a lost commit instead: `git reset --hard <sha>` (**DANGER**: discards uncommitted changes; stash first).
6. **Stash and restore uncommitted work**:
   ```sh
   git stash push -m "wip: parser rewrite"
   git stash push -u -m "wip incl untracked"   # include untracked files
   git stash push --staged -m "only staged"    # Git 2.35+
   git stash list
   git stash show -p stash@{0}
   git stash apply stash@{0}    # apply and keep the entry (safer)
   git stash pop stash@{0}      # apply and drop only on clean success
   git stash branch fix-wip stash@{0}   # create branch at stash base and apply
   git stash drop stash@{0}
   ```
   If `pop` reports `CONFLICT`, the stash entry is still listed; resolve the files, `git add` them, commit, then `git stash drop`.
7. **Undo a finished reset, rebase, or merge**: check `git reflog -n 5`, then `git reset --hard HEAD@{1}` or `git reset --hard ORIG_HEAD` (**DANGER** on a dirty tree). Safer: `git switch -c rescue <old-sha>` keeps the current state intact while you inspect the old one.

### Alternatives and trade-offs

- **Reset modes**: `--soft` moves only the branch; `--mixed` (default) moves the branch and resets the index; `--hard` also overwrites the working tree and destroys uncommitted edits (**DANGER**); `--keep` behaves like `--hard` for files that differ between commits but refuses if uncommitted changes would be overwritten; `--merge` updates files that differ and keeps unrelated local edits (used by `merge --abort`).
- **`revert` vs `reset`**: revert preserves shared history and is safe after a push; reset rewrites local history and requires a force-push if already pushed, breaking other clones. When in doubt on a shared branch, revert.
- **Stash vs WIP commit**: stash is quick but easy to forget and can conflict on `pop`. A WIP commit on a temporary branch (`git switch -c wip/topic && git commit -am "wip"`) survives branch switches, rebases, and machine restarts, and can be pushed as a backup. Use stash for short interruptions.
- **`git restore` vs `git checkout`**: `restore` separates `--staged` from working-tree changes; `git checkout -- .` silently wipes every edit in the working tree.
- **`git cherry-pick <sha>`**: copies a commit onto the current branch without moving the original branch; useful when the same fix belongs on two branches.
- **Remote branches deleted on the host**: local `origin/<branch>` reflog may still hold the tip (`git reflog show origin/<branch>`). Otherwise check the host's pull request page, a teammate's clone (`git bundle` or push a new branch), or ask the host administrator; a server may allow `git fetch origin <sha>` only if configured to accept reachable SHA-1s.
- **Untracked files**: files that were never `git add`ed are unknown to Git. `git clean -fd`, a hard reset of untracked files, or deleting the directory cannot be undone by Git; look in editor local history, filesystem snapshots, or backups. Always run `git clean -nd` first to preview.
- **Git 2.51+ stash export/import**: `git stash export --print` and `git stash import <commit>` move stash entries between clones when a normal stash is not enough.

## Verify the fix

- `git status -sb` shows the expected branch and a clean or intentionally dirty tree, with no `Unmerged paths` or in-progress operation.
- `git log --oneline --graph --decorate -5` shows the commits you expect; `git branch --contains <sha>` lists the branch that now holds a recovered commit.
- After undoing a commit: `git show --stat HEAD` shows the previous commit, and `git diff HEAD~1 HEAD` contains only the intended changes; run the project's tests.
- After reverting: `git show --stat HEAD` shows the inverse change, the bug or file is gone from `HEAD`, and `git status` is clean.
- After stash recovery: `git stash list` has no unexpected leftovers and `git stash show -p stash@{0}` matches the parked work.
- `git fsck --full` (read-only) reports no `error:` or `missing` lines; `git reflog -n 10` records your recovery steps.

## Rollback and aftercare

- Any local rewrite (`reset`, `amend`, `rebase`) leaves the old tip in the reflog: undo with `git reset --hard HEAD@{1}` or create a rescue branch at the old SHA. Stash first if the tree is dirty.
- Hard resets of uncommitted edits and `git clean` of untracked files are outside Git's recovery; restore from backups or editor history.
- Delete temporary safety branches once verified: `git branch -D backup/<timestamp>`. Drop unneeded stashes with `git stash drop stash@{n}`; `git stash clear` drops all entries (**DANGER**).
- Recovered branch: re-push it (`git push -u origin <branch>`) and restore tracking with `git branch --set-upstream-to=origin/<branch>`; check `git branch -vv`.
- Prevention: create a topic branch before committing (`git switch -c`), check `git status` before destructive commands, stash with `-u -m` before switching, preview `git clean -ndx` before cleaning, never amend or force-push shared branches, keep default reflog retention, and take a `git bundle create ../backup.bundle --all` or mirror clone before risky history operations.

## Common mistakes

- Panicking and running `git gc --prune=now`, `git reflog expire --expire=now --all`, or re-cloning: this destroys the unreachable commits you are trying to recover.
- Running `git reset --hard` on a dirty working tree without stashing or backing up; uncommitted edits are gone.
- Amending or force-pushing a shared branch to "undo" a pushed commit instead of using `git revert`.
- Using `git checkout -- .` to undo one file: it discards every uncommitted edit in the repository.
- Assuming a conflicted `git stash pop` deleted the stash; the entry remains until you `drop` or `clear` it.
- Deleting a branch with `git branch -D` without checking `git branch --merged`; `-d` refuses unmerged branches for a reason.
- Expecting `git revert` of a merge to remove the merged commits permanently, or forgetting `-m 1`.
- Assuming Git can recover files that were never added; it cannot.
- Running `git clean -fdx` to "tidy up": it removes ignored files such as `.env`, local databases, and build caches without recovery.

## Official documentation

- [Git Reference](https://git-scm.com/docs) — official command reference and manual pages.
- [Pro Git book](https://git-scm.com/book/en/v2) — official book covering Git workflows and recovery.
- [GitHub authentication docs](https://docs.github.com/en/authentication) — SSH keys, tokens and credential setup for GitHub remotes.

## Related pages

- [Merge Conflicts and Bad Merges](./merge-conflicts.md)
- [Rebase vs Merge, Interactive Rebase, and Commit Hygiene](./rebase-vs-merge.md)
- [History Rewrite, Force-Push Safety, and Leaked Secrets](./history-rewrite.md)
- [Cherry-Pick, Bisect, Blame, and History Archaeology](./cherry-pick-bisect-blame.md)

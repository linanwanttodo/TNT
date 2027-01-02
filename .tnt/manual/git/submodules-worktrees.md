---
title: "Submodules and Worktrees"
domain: git
tags: [submodule, worktree, gitmodules, gitlink, parallel-checkout, deinit, detached-head, prune, repair]
symptoms:
  - "fatal: No url found for submodule path '...' in .gitmodules"
  - "error: Server does not allow request for unadvertised object"
  - "submodule is in detached HEAD / how do I update a submodule to latest"
  - "fatal: 'main' is already checked out at ..."
  - "fatal: 'feat' is already used by worktree at ..."
  - "how do I remove a submodule completely"
  - "fatal: '<path>' is a missing but already registered worktree"
  - "fatal: not a git repository: .../.git/modules/..."
  - "worktree remove refuses because the worktree is dirty or has submodules"
  - "fatal: transport 'file' not allowed"
risk: medium
---

# Submodules and Worktrees

## When to use

A repository includes another repository as a submodule and you need to initialize it, update it, commit inside it, or remove it cleanly. Or you need more than one branch checked out at the same time — a hotfix while a feature branch keeps its build, a PR review in a separate directory, or long builds that cannot be interrupted. Worktrees give you extra checkouts of the same repository without cloning; submodules pin an exact commit of another repository inside yours.

## 30-second triage

1. **Submodules**:
   ```sh
   git submodule status --recursive
   git config --file .gitmodules --get-regexp 'submodule\..*\.(path|url|branch)'
   git ls-files --stage | grep '^160000'      # gitlink entries in the index
   ```
   In `git submodule status`, a leading `-` means not initialized, `+` means the checked-out commit differs from the commit recorded in the parent, a space means it matches, and `U` means merge conflicts in the submodule.
2. **Worktrees**:
   ```sh
   git worktree list
   git branch -vv
   git status -sb
   ```
   `git worktree list` shows every checkout, its current commit, branch, and whether it is locked or prunable.
3. Decide:
   - Missing submodule content → `git submodule update --init --recursive`.
   - Submodule on the wrong commit or detached unexpectedly → understand gitlink vs branch (below).
   - URL or fetch failure → `git submodule sync --recursive`, check published commits.
   - Removing a submodule → `deinit`, `git rm`, clean `.git/modules`.
   - Branch already checked out elsewhere → work in that worktree, free the branch, or use `--detach` for inspection.

## Stop the bleeding

- **Submodule changes are separate commits.** Before updating or removing a submodule, check its state with `git -C path/to/sub status -sb`; commit or stash inside the submodule first. The parent repository does not track uncommitted changes inside a submodule.
- **DANGER**: `git submodule foreach --recursive 'git reset --hard && git clean -fd'` and `git submodule update --force` discard uncommitted work in submodules. Run `git submodule foreach --recursive 'git status --short'` first.
- Do not delete `.git/modules` or `.git/worktrees` by hand while things are broken; fix the cause and rerun `git submodule update --init --recursive`, `git submodule sync --recursive`, `git worktree prune`, or `git worktree repair`.
- **DANGER**: `git worktree remove --force` and `git worktree add --force` bypass safety checks. `remove --force` discards uncommitted files in that worktree; `add --force` checks out a branch that is already checked out elsewhere, causing two working trees to race on one branch. Run `git -C <worktree> status` before removing. Do not `rm -rf` a worktree directory manually: the branch stays marked as checked out and metadata under `.git/worktrees/` becomes stale; use `git worktree remove <path>`, or `git worktree prune` if the directory is already gone.
- **Submodule push ordering**: always push the submodule commit to its remote **before** pushing the parent commit that points to it. Pushing the parent first breaks everyone else's `git submodule update` with `Server does not allow request for unadvertised object`.
- Worktrees and submodules together: Git's documentation still describes multiple checkout as experimental with incomplete submodule support and does **not** recommend multiple checkouts of a superproject that contains submodules. If you must, keep submodules out of linked worktrees or test carefully on your Git version.

## Root cause and investigation

**Submodules.** The parent repository stores a *gitlink* at the submodule path: a tree entry with mode `160000` pointing to one exact commit SHA. The tracked `.gitmodules` file stores metadata (path, URL, optional branch) and is versioned like any other file. `git submodule init` copies URLs from `.gitmodules` into the parent's `.git/config`; `git submodule sync` re-copies them after `.gitmodules` changes. Since Git 1.7.8+, the submodule's Git directory lives in `.git/modules/<name>` of the parent, and the submodule working directory contains a `.git` file pointing to it.

Because the parent records a commit, not a branch, `git submodule update` checks out that commit in detached `HEAD`. That is normal. Problems come from forgetting this model:

- Committing inside a submodule while detached creates commits that no branch points to. If you push the parent without pushing those commits from a branch, others cannot fetch them and see `error: Server does not allow request for unadvertised object <sha>`.
- `git pull` in the parent updates the recorded gitlink, but does not automatically update the submodule working tree unless you run `git submodule update --init --recursive` or use `--recurse-submodules` / `submodule.recurse`.
- `fatal: No url found for submodule path 'x' in .gitmodules` — the index has a gitlink at `x` but `.gitmodules` has no matching entry (merged from a branch that removed it, copied tree, or partial checkout). Add the entry (`git config -f .gitmodules submodule.<name>.path <path>` and `.url <url>`, then commit) or remove the unused gitlink (`git rm --cached <path>`).
- `fatal: transport 'file' not allowed` / `fatal: clone of ... failed` — modern Git blocks `file://` submodule clones by default. Only for local test fixtures, allow it per command: `git -c protocol.file.allow=always submodule update --init --recursive`.
- `fatal: not a git repository: .../.git/modules/<name>` — `.git/modules` was deleted or the submodule directory was copied without its gitdir. Deinit and re-init the submodule, or run `git submodule absorbgitdirs` if an old-style embedded `.git` directory exists.

Useful inspection commands:

```sh
git submodule status --recursive
git diff --submodule=log                       # human-readable submodule commit changes
git config --global diff.submodule log         # default to log view
git -C path/to/sub log --oneline -5            # history inside the submodule
```

`git config --global submodule.recurse true` makes many commands (`checkout`, `switch`, `pull`, `fetch`) recurse into submodules. It is convenient but can be slow or surprising; scripts should pass explicit flags.

**Worktrees.** A linked worktree is an extra working tree attached to the same repository. It shares objects, refs, remotes, and most config with the main worktree, while keeping its own `HEAD`, index, and per-worktree files under `.git/worktrees/<name>`. The worktree directory contains a `.git` file pointing back to that metadata. A branch can be checked out in only one worktree at a time (unless forced), and the main worktree cannot be removed.

Typical errors:

- `fatal: 'main' is already checked out at '/path/to/repo'` when switching, or `fatal: 'feat' is already used by worktree at '/path/to/wt'` when adding — the branch is active in another worktree. Find it with `git worktree list`.
- `fatal: '<path>' is a missing but already registered worktree` — the directory was deleted without `git worktree remove`; clean up with `git worktree prune` (preview with `git worktree prune -n -v`).
- `fatal: '<path>' is a main working tree` — you tried to remove the main checkout; only linked worktrees can be removed.
- `worktree remove` refuses an unclean worktree or one containing submodules — inspect with `git -C <path> status`, then either clean/commit there or use `--force` (**DANGER**).
- A moved directory breaks the link between worktree and repository; use `git worktree move <old> <new>` (main worktree and worktrees containing submodules cannot be moved this way) or run `git worktree repair` after moving manually.

## Solutions

### Safe default

**Clone or initialize a repository with submodules:**

```sh
git clone --recurse-submodules https://github.com/<owner>/<repo>.git
# Existing clone:
git submodule update --init --recursive
```

**Update submodules after pulling the parent:**

```sh
git pull --recurse-submodules       # or: git pull && git submodule update --init --recursive
```

**Update a submodule to the latest commit on its tracked branch:**

```sh
git submodule update --remote --merge sub/path     # or --rebase
git diff --submodule=log
git add sub/path && git commit -m "Bump sub/path to latest main"
```

`--remote` uses `submodule.<name>.branch` from `.gitmodules` (set at add time with `-b`, or with `git config -f .gitmodules submodule.sub.path.branch main`); without it, the submodule remote's default branch is used. `--remote` changes your working tree; you still must commit the new gitlink in the parent.

**Make changes inside a submodule:**

```sh
cd path/to/sub
git status -sb
git switch -c fix/parser main        # create or switch to a real branch; avoid committing on detached HEAD
# edit, test, commit
git push -u origin fix/parser        # push the submodule branch first
cd ../..
git add path/to/sub                  # records the new submodule commit
git commit -m "Use sub/parser fix for token handling"
git push                             # only after the submodule commit is on its remote
```

If you already committed on a detached `HEAD` inside the submodule, publish it before updating the parent: `git -C path/to/sub branch publish-fix HEAD && git -C path/to/sub push origin publish-fix`.

**Add a submodule:**

```sh
git submodule add -b main https://github.com/<owner>/<lib>.git libs/lib
git commit -m "Add libs/lib submodule"
```

This writes `.gitmodules`, clones the submodule, and stages the gitlink. Use `-b <branch>` if `git submodule update --remote` should follow a branch instead of the remote default.

**Remove a submodule cleanly:**

```sh
git submodule deinit -f path/to/sub      # clears submodule config and working tree
git rm -f path/to/sub                    # removes gitlink and .gitmodules entry
rm -rf .git/modules/path/to/sub          # DANGER: removes the leftover clone; verify the path first
git commit -m "Remove unused submodule"
git submodule status --recursive         # confirm it is gone
```

**Repair broken submodule state:**

```sh
git submodule sync --recursive           # refresh URLs from .gitmodules into .git/config
git submodule update --init --recursive  # fetch the recorded commits
```

If the parent points at a commit that was never pushed to the submodule remote, publish that commit from a clone that has it (`git branch publish <sha> && git push origin publish`) or update the parent to a published commit by checking out the desired commit inside the submodule and committing the gitlink. Shallow submodule clones can also fail to find older recorded commits; deepen the submodule clone (`git -C path/to/sub fetch --unshallow`) or avoid `shallow = true` for it.

**Create and use worktrees:**

```sh
git worktree add ../tnt-hotfix -b hotfix/login main   # new branch in a sibling directory
git worktree add ../tnt-release release/1.2           # existing branch, not checked out elsewhere
git worktree add --detach ../tnt-review <sha>         # throwaway detached checkout for review
git worktree add --orphan -b docs-site ../tnt-docs    # unborn branch for docs/gh-pages style work
git worktree list
git -C ../tnt-hotfix status -sb
```

Work in the new directory like any checkout: edit, commit, push. When finished:

```sh
git worktree remove ../tnt-hotfix        # refuses if dirty or has submodules
git branch -d hotfix/login               # delete the branch after it is merged
git worktree prune                       # clean metadata if a worktree directory was deleted manually
```

**Handle "branch already checked out":**

```sh
git worktree list                                   # find where the branch lives
git -C /path/to/other-worktree switch main          # free the branch in the other worktree
git worktree remove /path/to/other-worktree         # or remove it if its work is done
git worktree add --detach ../inspect feat           # or inspect detached without moving it
```

**Lock, move, and repair worktrees:**

```sh
git worktree lock --reason "external SSD" ../tnt-review   # prevent pruning
git worktree unlock ../tnt-review
git worktree move ../tnt-old ../tnt-new                    # not for main or submodule worktrees
git worktree repair                                        # after manual moves
```

### Alternatives and trade-offs

- **Submodules vs package manager vs monorepo vs subtree**: submodules pin an exact commit of a separately versioned repository and keep its history, permissions, and CI separate, at the cost of init/update/push ordering friction and detached `HEAD` confusion. Language package managers (Go modules, npm, Cargo, Maven) are better for normal versioned dependencies. A monorepo makes atomic cross-repo changes easy but needs different tooling. `git subtree` vendors another repository into a directory without `.gitmodules`, which is simpler for consumers but duplicates history and complicates upstream syncing. Choose submodules for source-level pinned dependencies such as a shared SDK or vendored config; keep the repo small with package managers where possible.
- **`git submodule update --remote --merge/--rebase` vs manual update**: `--remote` follows the configured branch and merges/rebases local submodule changes; manual `git -C sub pull` plus committing the gitlink gives full control and avoids surprise merge commits inside the submodule. Always review `git diff --submodule=log` before committing.
- **`submodule.recurse=true` vs explicit flags**: config recursion is convenient for daily use but surprises scripts and slows operations; in CI and scripts use `git clone --recurse-submodules` and `git submodule update --init --recursive` explicitly.
- **`git submodule absorbgitdirs`**: converts old-style submodules that have a real `.git` directory inside the submodule into the modern `.git/modules` layout; useful after importing old repositories or fixing broken layouts.
- **Worktrees vs stash/switch vs multiple clones**: worktrees share objects and refs (fast, disk-efficient, same config), but a branch can be checked out only once and all worktrees share one object database and config. Stash/switch is fine for short interruptions but interrupts builds and is easy to lose track of. Multiple clones are fully independent (useful for separate credentials or total isolation) but duplicate disk and fetch work and drift in configuration.
- **Bare repository + worktrees**: `git clone --bare <url> repo.git`, then `git -C repo.git worktree add ../main main`, `git -C repo.git worktree add ../feature -b feature main`. A clean way to manage multiple branches without a "main" checkout, often used for dotfiles.
- **Worktree options**: `--no-checkout` creates an empty checkout for sparse-checkout setup; `--lock` keeps a worktree on removable media from being pruned; `--relative-paths` / `worktree.useRelativePaths` makes links portable; per-worktree config (`git config --worktree`) requires `extensions.worktreeConfig=true`.
- **Submodule alternatives for vendoring**: `git submodule` vs `git subtree add --prefix=...` vs committing a generated lockfile; subtree avoids `.gitmodules` but produces large merge commits and harder updates; package managers keep the repo small.

## Verify the fix

- **Submodules**: `git submodule status --recursive` shows every line starting with a space (no `-`, `+`, or `U`); `git submodule foreach --recursive 'git rev-parse --short HEAD'` lists expected SHAs; `git diff --submodule=log` is clean; a fresh test clone (`git clone --recurse-submodules <url> /tmp/verify-sub && git -C /tmp/verify-sub submodule status --recursive`) succeeds, proving the referenced commits are published and URLs work; CI checkout with submodules enabled passes. After removal, `git submodule status` has no entry, `.gitmodules` no longer mentions the path, `git ls-files --stage | grep 160000` does not list it, and `.git/modules/<name>` is gone.
- **Worktrees**: `git worktree list` shows the expected paths and branches with no `prunable` markers; `git -C ../tnt-hotfix status -sb` is on the intended branch; `git branch -vv` shows each branch checked out where expected; the removed worktree path no longer appears in `git worktree list`; `git worktree prune -n -v` lists nothing to prune; after freeing a branch, `git worktree add ../dir <branch>` succeeds without `--force`.

## Rollback and aftercare

- **Submodule rollback**: return a submodule to the commit recorded in the parent with `git submodule update --force -- path/to/sub` (**DANGER**: discards uncommitted changes inside the submodule). Undo a committed gitlink bump with `git revert <sha>` or `git reset --keep HEAD~1` (unpushed); old commits are recoverable via reflog (see [undo-recovery](./undo-recovery.md)).
- **Restore a removed submodule**: from a commit before removal, restore both the gitlink and `.gitmodules` entry, then initialize: `git checkout <old-commit> -- .gitmodules path/to/sub && git submodule update --init --recursive`. If `.git/modules` was deleted, this clones the submodule again.
- **Worktree rollback**: removing a worktree with `git worktree remove` (without `--force`) never deletes commits or branches, only the working tree and metadata; uncommitted changes are refused unless forced. If a branch was deleted too, recover it with `git reflog` / `git branch <name> <sha>`. After a manual move, run `git worktree repair` from the main worktree or the moved worktree.
- **Aftercare**: document the submodule workflow in the README or CONTRIBUTING file (`git clone --recurse-submodules`, push submodule before parent, CI uses `submodules: recursive`); configure `.gitmodules` branch tracking only where updates are intentional; avoid committing in detached `HEAD`; remove worktrees with `git worktree remove` rather than `rm -rf`; delete merged branches (`git branch -d`); lock worktrees stored on removable drives; run `git worktree prune` after cleaning up.

## Common mistakes

- Committing inside a submodule on detached `HEAD` and bumping the parent without pushing the submodule commit, causing `Server does not allow request for unadvertised object` for everyone else.
- Updating files in a submodule without committing/pushing there, then committing only the parent or nothing at all.
- Editing `.gitmodules` by hand without `git submodule sync` (stale URLs remain in `.git/config`), or running `git submodule update --remote` and forgetting to commit the updated gitlink, so CI keeps using the old commit.
- Assuming `git pull` updates submodules automatically; it needs `--recurse-submodules` or an explicit `git submodule update`.
- Removing a submodule with only `git rm` (leaves `.gitmodules`/`.git/modules` clutter) or only `rm -rf` (leaves gitlink and config behind).
- Using shallow clones for a superproject whose submodules need older commits; recorded SHAs cannot be fetched from servers that disallow unadvertised objects.
- Checking out the same branch in two worktrees with `--force`, then committing from both and losing track of the index; or running `git worktree remove --force` / `add --force` without checking what work or branch state is discarded.
- Manually deleting a worktree directory without `git worktree prune`, leaving a branch reported as "already used by worktree".
- Moving a worktree directory with `mv` and not running `git worktree repair`; moving a worktree that contains submodules with `git worktree move`.
- Expecting worktrees to isolate submodules perfectly; multiple checkouts of a superproject with submodules are still described as incomplete support.

## Official documentation

- [Git Reference](https://git-scm.com/docs) — official command reference and manual pages.
- [Pro Git book](https://git-scm.com/book/en/v2) — official book covering Git workflows and recovery.
- [GitHub authentication docs](https://docs.github.com/en/authentication) — SSH keys, tokens and credential setup for GitHub remotes.

## Related pages

- [Undo and Recovery: Reset, Revert, Reflog, Stash, and Lost Commits](./undo-recovery.md)
- [Git Hygiene: Ignore Rules, Attributes, Hooks, LFS, and Large Repositories](./repo-hygiene-lfs.md)
- [Branches, Remotes, Push/Pull, Authentication, and Commit Signing](./remotes-auth.md)
- [Rebase vs Merge, Interactive Rebase, and Commit Hygiene](./rebase-vs-merge.md)

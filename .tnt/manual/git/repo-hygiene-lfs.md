---
title: "Git Hygiene: Ignore Rules, Attributes, Hooks, LFS, and Large Repositories"
domain: git
tags: [gitignore, gitattributes, hooks, pre-commit, lfs, large-repo, gc, partial-clone, sparse-checkout, maintenance, repo-size, line-endings]
symptoms:
  - "file still tracked after adding it to .gitignore"
  - "git check-ignore shows no rule"
  - "whole file changed because of CRLF/LF line endings"
  - "pre-commit hook not running / hook was ignored because it's not set as executable"
  - "core.hooksPath is set by husky or a global hook"
  - "fatal: the remote end hung up unexpectedly on large push"
  - "remote: error: File big.zip is 150.00 MB; this exceeds GitHub's file size limit of 100.00 MB"
  - "LFS pointer file instead of the real binary / smudge error"
  - "repository too large / clone is slow / .git is huge"
  - "git count-objects shows large size-pack"
risk: medium
---

# Git Hygiene: Ignore Rules, Attributes, Hooks, LFS, and Large Repositories

## When to use

Files you tried to ignore keep showing up, line endings or binary diffs misbehave, hooks are not running or need to be shared with the team, large binaries need Git LFS, or clones and `.git` have grown too large. The outcome is a clean `git status`, deterministic text/binary handling across platforms, working hooks, and a repository that stays fast and within hosting limits.

## 30-second triage

1. **Ignore problem**: `git check-ignore -v path/to/file` shows which pattern, file, and line matched. If it prints nothing but the file appears in `git status`, check whether it is already tracked: `git ls-files -- path/to/file`.
2. **Attributes / line endings**: `git check-attr -a -- path/to/file` shows effective attributes; `git ls-files --eol path/to/file` shows index and working-tree line endings; `git config --get core.autocrlf` shows the legacy setting.
3. **Hooks**: `git config --show-origin --get-all core.hooksPath`, `ls -l .git/hooks/pre-commit`, and on Git 2.54+ `git hook list --show-scope pre-commit`. Check for the warning `hint: The '.git/hooks/pre-commit' hook was ignored because it's not set as executable.`
4. **Size / LFS**: `git count-objects -vH`, `git lfs ls-files` (if LFS is installed), `du -sh .git`, and a list of largest blobs (commands below). Check for untracked large files with `git status --short`.

## Stop the bleeding

- **DANGER**: `git gc --prune=now`, `git reflog expire --expire=now --all`, `git clean -fdx`, and `git filter-repo --force` are destructive. Back up (`git clone --mirror <url> ../backup.git` or `git branch backup/pre-cleanup`) before history or disk cleanup. `git clean -fdx` deletes every untracked and ignored file, including `.env`, local databases, and caches; always preview with `git clean -ndx` first.
- Accidentally committed a file over 100 MiB and the push is rejected: do not retry or force it. If the commit is unpushed, remove the file from the commit:
  ```sh
  git rm --cached big-file.zip
  printf '%s\n' 'big-file.zip' >> .gitignore
  git commit --amend --no-edit
  ```
  If it is already pushed, see [history-rewrite](./history-rewrite.md) (`git filter-repo --strip-blobs-bigger-than 50M`).
- LFS checkout shows pointer text (`version https://git-lfs.github.com/spec/v1`) instead of the real file: do not edit or commit the pointer as if it were content. Install Git LFS (`git lfs install`) and run `git lfs pull`; if Git LFS is unavailable on the machine, set `GIT_LFS_SKIP_SMUDGE=1` for the clone so you get pointers intentionally.
- A hook blocks an urgent commit: do not make `--no-verify` a habit. Fix the lint/test/message issue, or bypass once explicitly and mention it in the pull request; server-side CI must remain the real gate. Globally set `core.hooksPath` hides every repository's own hooks and breaks tools like Husky or pre-commit; check `git config --show-origin --get-all core.hooksPath` and unset the global value if it was accidental.
- Disk full from Git objects: run `git count-objects -vH`, `git gc`, `git worktree prune`, and `git lfs prune` (removes cached LFS objects that can be re-downloaded). Do not delete `.git/objects` by hand.

## Root cause and investigation

**Ignore rules.** `.gitignore` files are versioned and apply to the directory they live in and below. `.git/info/exclude` is local-only for the repository; `core.excludesFile` (often `~/.config/git/ignore` on Linux, `~/.gitignore_global` if configured) applies to all repositories on the machine. Precedence runs from command line to deeper `.gitignore` files to `.git/info/exclude` to the global file. Rules:

- Trailing `/` matches directories only; a leading `/` anchors the pattern to the `.gitignore` directory; `**` matches across directories; `!pattern` negates an earlier pattern.
- You cannot re-include a file if its parent directory is excluded: `build/` followed by `!build/keep.txt` does nothing; use `build/*` and `!build/keep.txt`.
- Ignore rules never affect files already tracked by Git. That is why a committed `.env` stays in `git status` after adding it to `.gitignore`.

Diagnose with:

```sh
git check-ignore -v path/to/file          # which rule matches
git status --ignored --short              # ignored files show as "!!"
git ls-files -ci --exclude-standard       # tracked files that match ignore rules
```

**Attributes.** `.gitattributes` is committed and shared; it controls line-ending normalization, diff drivers, merge drivers, archive behavior, and LFS filters. Precedence: `$GIT_DIR/info/attributes` > deeper `.gitattributes` > parent `.gitattributes` > global `core.attributesFile`. Common entries:

```gitattributes
* text=auto
*.sh text eol=lf
*.bat text eol=crlf
*.png binary
dist/** export-ignore
*.generated.go linguist-generated=true
*.psd filter=lfs diff=lfs merge=lfs -text
```

`text=auto` lets Git detect text files and normalize them to LF in the index; `eol=lf` / `eol=crlf` fixes the working-tree ending for specific types. `binary` is shorthand for `-text -diff`. `-diff` marks a file as binary for diffs; `export-ignore` excludes paths from `git archive`; `linguist-generated` hides generated code from language statistics and collapses it in host diffs. Inspect with `git check-attr -a -- path/to/file` and `git ls-files --eol`.

**Hooks.** Hooks are executables invoked at specific Git events. Client-side hooks live in `.git/hooks` (not versioned) or in the directory named by `core.hooksPath`. They must have the executable bit on Linux/macOS; a script with CRLF line endings fails with a bad-interpreter error. Important hooks:

- `pre-commit` — lint, format, secret scan, large-file check before a commit is created; bypassed with `--no-verify`.
- `prepare-commit-msg` and `commit-msg` — edit or enforce the message (ticket IDs, DCO `Signed-off-by`); `commit-msg` is bypassed by `--no-verify`, `prepare-commit-msg` is not.
- `pre-push` — run tests before sending objects; `pre-rebase`, `post-checkout`, `post-merge`, `post-rewrite` — guard rebases, restore dependencies, sync metadata after amend/rebase.
- Server-side `pre-receive`, `update`, `post-receive` — enforce policy on the remote and cannot be bypassed by the client.

Because `.git/hooks` is not versioned, teams commit hooks in a tracked directory (for example `.githooks/`) and set `git config core.hooksPath .githooks` per clone, or use a hook manager (pre-commit, lefthook, Husky, simple-git-hooks). Git 2.54+ adds config-based hooks:

```ini
[hook "linter"]
  event = pre-commit
  command = ~/bin/lint-staged
```

Config hooks can be set globally, system-wide, or per repository; multiple hooks can share an event (add another `[hook "..."]` block) and run in config order; the traditional `$GIT_DIR/hooks` script runs last. The friendly name must not equal a hook event name (do not use `hook.commit-msg.*`; use a distinct name such as `msg-check`). Disable one with `git config hook.<name>.enabled false`; list them with `git hook list --show-scope pre-commit` (2.54+). Older Git ignores these keys silently, so config hooks do nothing there.

**LFS.** Git LFS replaces large files with small pointer files stored in Git while the real content lives on an LFS server. `git lfs install` (once per machine) adds the required filters to your global Git config; `git lfs track "*.psd"` writes `filter=lfs diff=lfs merge=lfs -text` entries into `.gitattributes`, which must be committed. Hosting limits on GitHub: files over 50 MiB warn on push, files over 100 MiB are blocked in regular Git; LFS per-file maximum is 2 GB on Free/Pro, 4 GB on Team, 5 GB on Enterprise Cloud, with storage and bandwidth quotas. Git LFS is not supported for GitHub Pages or template repositories. Check state with `git lfs ls-files` (`*` = downloaded, `-` = pointer only), `git lfs status`, `git lfs locks`.

**Large repositories.** Measure first:

```sh
git count-objects -vH
git rev-list --objects --all \
  | git cat-file --batch-check='%(objecttype) %(objectname) %(objectsize) %(rest)' \
  | awk '$1=="blob" {print $3, $4}' | sort -nr | head -20
```

`size-pack` in `count-objects` is the packed repository size; the pipeline lists the largest blobs with their paths. Other checks: `du -sh .git`, `git verify-pack -v .git/objects/pack/*.idx | sort -k3 -n | tail`, and `git-sizer` for detailed metrics. GitHub recommends repositories stay under 1 GB (strongly under 5 GB). Bloat usually comes from committed binaries, build outputs, vendored dependencies, old large files in history, or too many refs/tags.

## Solutions

### Safe default

**Stop tracking a file that should be ignored:**

```sh
git rm --cached path/to/file             # keeps the local file on disk
# for a directory: git rm -r --cached path/to/dir
printf '%s\n' 'path/to/file' >> .gitignore
git commit -m "Stop tracking local config; keep it out of Git"
```

For personal files, use `.git/info/exclude` instead of changing the committed `.gitignore`. For editor/OS noise, configure a global ignore file: `git config --global core.excludesFile ~/.config/git/ignore`.

**Normalize line endings once, with team coordination:**

```sh
# Commit a .gitattributes (example above), then:
git add --renormalize .
git commit -m "Normalize line endings"
git ls-files --eol | head
```

Keep `core.autocrlf` consistent across the team (`git config --global core.autocrlf false` on Linux/macOS; on Windows prefer `false` plus `.gitattributes` rather than `true`). Add the normalization commit's SHA to `.git-blame-ignore-revs` (see [cherry-pick-bisect-blame](./cherry-pick-bisect-blame.md)).

**Share a pre-commit or commit-msg hook:**

```sh
mkdir -p .githooks
# Create executable .githooks/commit-msg:
#   #!/bin/sh
#   grep -Eq '^[A-Z]+-[0-9]+ ' "$1" || { echo "commit-msg: start with TICKET-123" >&2; exit 1; }
chmod +x .githooks/commit-msg
git add --chmod=+x .githooks/commit-msg
git commit -m "Add shared commit-msg hook"
git config core.hooksPath .githooks
```

Document the `git config core.hooksPath .githooks` step in the README or a setup script, because it is local configuration and does not travel with the clone. Verify by making a commit with a bad message; it should be rejected with the hook's error.

For Git 2.54+ machines, the same idea without files:

```sh
git config --global hook.msg-check.event commit-msg
git config --global hook.msg-check.command '~/bin/check-commit-msg'
```

**Put new large binaries under Git LFS:**

```sh
git lfs install
git lfs track "*.psd" "*.zip"
git add .gitattributes
git commit -m "Track design assets with Git LFS"
git add design/homepage.psd
git commit -m "Add homepage design source"
git lfs ls-files
```

On another machine, install Git LFS before cloning (`git lfs install && git clone <url>`), or run `git lfs pull` in an existing clone. In CI where large assets are not needed, `GIT_LFS_SKIP_SMUDGE=1 git clone <url>` avoids downloading them. For binaries that cannot be merged, use `git lfs lock path/to/file` before editing and `git lfs unlock` afterwards (requires host support).

**Migrate existing large files into LFS (history rewrite):**

```sh
git lfs migrate info --everything --include="*.psd,*.zip"    # read-only summary
git branch backup/pre-lfs
git lfs migrate import --everything --include="*.psd,*.zip"  # DANGER: rewrites history
git push --force-with-lease origin <branch>                  # coordinate first
```

**DANGER**: `migrate import` rewrites commits and SHAs; back up, coordinate, force-push, and tell collaborators to re-clone. `git lfs migrate export --include="..." --everything` converts LFS files back to regular blobs (also a rewrite).

**Maintain and shrink repositories:**

```sh
git gc                              # safe routine packing and cleanup
git maintenance start               # schedule background maintenance (cron/systemd/launchd/Task Scheduler)
git maintenance run                 # run maintenance now; Git 2.54+ defaults to geometric repacking
git remote prune origin             # drop stale remote-tracking refs
git lfs prune                       # remove cached LFS objects that can be re-downloaded
```

If the repository is still too large, remove big blobs from history with `git filter-repo --strip-blobs-bigger-than 50M` in a fresh clone (see [history-rewrite](./history-rewrite.md)); local clones keep old objects until reflog expiry and `git gc --prune=now` (**DANGER**).

**Work with large repositories without full history or full checkout:**

```sh
git clone --depth 1 https://github.com/<owner>/<repo>.git           # shallow, single commit
git fetch --unshallow                                              # later, get full history
git clone --filter=blob:none https://github.com/<owner>/<repo>.git  # partial clone, blobs on demand
git clone --filter=blob:none --sparse https://github.com/<owner>/<repo>.git
cd <repo>
git sparse-checkout set services/api docs                         # cone-mode sparse checkout
git sparse-checkout list                                          # add <dir> to extend; disable restores all
```

### Alternatives and trade-offs

- **`.gitignore` vs `.git/info/exclude` vs global excludes**: committed `.gitignore` for rules the whole team needs; `.git/info/exclude` for your own local files (never shared); global `core.excludesFile` for editor/OS patterns across every repository.
- **`git rm --cached` vs `git update-index --skip-worktree` / `--assume-unchanged`**: skip-worktree is sometimes used to keep a local edit to a tracked template file, but it is fragile across switches, resets, and merges and can silently lose edits. Prefer committing a `.example` template and ignoring the real local file. `--assume-unchanged` is a performance hint, not an ignore mechanism.
- **`.gitattributes` vs `core.autocrlf`**: attributes are versioned and consistent for everyone; `core.autocrlf` is per-machine and the source of "works on my machine" churn. Use attributes, and set `core.safecrlf warn` if you want warnings.
- **Hook mechanisms**: committed scripts + `core.hooksPath` (simple, no dependency); hook managers such as pre-commit, lefthook, Husky (easy multi-language setup, extra runtime and cache); Git 2.54+ config hooks (no files, global/system scope, multiple hooks per event, require Git 2.54+); server-side hooks and CI (cannot be bypassed by `--no-verify`, authoritative). Client hooks are fast feedback, not security controls.
- **LFS vs Releases vs package registries vs no binaries**: LFS integrates with clone/checkout but consumes storage/bandwidth quotas and requires the LFS client; GitHub Releases have no stated total binary limit but are not checked out with the repo; package registries fit dependencies; generated artifacts usually should not be committed at all. GitHub Pages/template repos cannot use LFS. Migrating existing binaries shrinks clones but rewrites every affected commit; tracking only new files avoids rewriting but leaves old blobs in history.
- **Shallow vs partial vs sparse**: `--depth 1` is fastest but breaks `git blame`, `git describe`, `git merge-base`, and some submodule/CI flows until `--unshallow`; `--filter=blob:none` keeps the full commit graph (log, bisect, blame metadata) and fetches blobs lazily, requiring network access for missing objects; sparse-checkout reduces working-tree files and pairs well with partial clone (Git 2.52+ adds `git sparse-checkout clean`).
- **`git gc` vs `git maintenance start`**: `gc` is a manual full cleanup; `maintenance start` schedules incremental tasks (commit-graph, prefetch, repack, reflog/worktree cleanup) and in Git 2.54+ uses geometric repacking by default, avoiding repeated full repacks. `git repack -ad` forces a full repack; `git gc --prune=now` is destructive (**DANGER**).

## Verify the fix

- **Ignore**: `git check-ignore -v path/to/file` prints the matching rule; `git status --short` no longer lists the file; `git ls-files -- path/to/file` prints nothing; `git status --ignored --short` shows it with `!!`.
- **Attributes**: `git check-attr -a -- path/to/file` shows the intended `text`, `eol`, `diff`, or `filter` values; `git ls-files --eol path/to/file` shows `i/lf w/lf` (or the expected ending); the normalization commit's diff contains only the intended files.
- **Hooks**: `git config --get core.hooksPath` returns `.githooks`; `ls -l .githooks/commit-msg` is executable; `git hook list --show-scope commit-msg` lists config hooks on 2.54+; a deliberately bad commit message is rejected with your hook's error, and `--no-verify` bypasses it as expected.
- **LFS**: `git lfs ls-files` lists tracked patterns/files; `git show HEAD:path/to/file.psd | head -3` shows the LFS pointer (`version https://git-lfs.github.com/spec/v1`, `oid sha256:...`, `size ...`), while the working-tree file is a real binary (`file path/to/file.psd`); `git lfs fsck` reports no errors; a fresh clone downloads the real content.
- **Large repo**: `git count-objects -vH` shows reduced `size-pack`; `du -sh .git` shrinks after cleanup; `git fsck --full` reports no errors; the largest-blob pipeline shows no unexpected giant files; partial clone shows `git config --get remote.origin.promisor` = `true`; `git sparse-checkout list` shows the selected directories.

## Rollback and aftercare

- Undo `git rm --cached`: `git reset -- path` to unstage, or `git add path` to track it again; the file on disk is untouched.
- Undo attribute changes: revert the normalization commit; but reverting `.gitattributes` alone can reintroduce whole-file diffs, so decide with the team. Keep the normalization commit in `.git-blame-ignore-revs`.
- Undo hooks: `git config --unset core.hooksPath`; remove config hooks with `git config --unset-all hook.<name>.event` and `.command` (or disable with `enabled false`); delete `.githooks` if unused.
- LFS rollback: `git lfs untrack "*.psd"` removes the pattern from `.gitattributes` (existing LFS objects remain pointers in history); `git lfs migrate export` converts history back (rewrite, **DANGER**); `git lfs uninstall` removes global LFS filters but leaves pointer files in existing checkouts until you re-checkout or `git lfs pull` is replaced.
- Large-repo cleanup rollback: restore from the mirror backup if a filter-repo rewrite went wrong; `git gc --prune=now` and `git reflog expire --expire=now` are irreversible (**DANGER**).
- Aftercare: commit `.gitattributes` and `.gitignore` templates; add a pre-commit check for large files and secrets; enable host secret scanning and push protection; schedule `git maintenance start`; document LFS installation in the README and CI (`git lfs install`, `lfs: true` in checkout actions); keep `.git-blame-ignore-revs` updated; prune merged branches and old tags on the remote.

## Common mistakes

- Adding a file to `.gitignore` without `git rm --cached`: tracked files stay tracked forever. Trying to negate a file inside an excluded directory (`build/` then `!build/keep.txt`) also fails; use `build/*` first.
- Using `git add -f` to force ignored files, or committing `.env`, keys, `node_modules`, and build outputs.
- Mixing `core.autocrlf` settings across the team or normalizing line endings without a committed `.gitattributes` and coordination.
- Relying on `git update-index --assume-unchanged` or `--skip-worktree` as an ignore mechanism; edits get lost on checkout/reset.
- Putting hooks in `.git/hooks` and expecting teammates to get them, or forgetting `chmod +x` and shebang line endings; relying on client hooks for security; habitual `--no-verify`.
- Setting a global `core.hooksPath`, which silently disables every repository's own hooks; expecting config-based `hook.*` hooks to work on Git older than 2.54.
- Committing LFS pointer files on a machine without Git LFS installed (CI then gets pointer text), forgetting to commit `.gitattributes`, or using LFS on a host/plan without LFS. Using LFS for files that change on every build burns bandwidth.
- Running `git gc --prune=now`, `git clean -fdx`, or `git filter-repo --force` without backups or dry runs; expecting `git gc` to shrink the repository while old commits remain reachable from branches, tags, reflogs, or PR refs.
- Shallow-cloning a repository and then wondering why `git blame`, `git describe`, or `git merge-base` fails; using partial clones offline without realizing blobs are fetched on demand.
- Using `git filter-branch` instead of `git filter-repo` for large-file or secret removal.

## Official documentation

- [Git Reference](https://git-scm.com/docs) — official command reference and manual pages.
- [Pro Git book](https://git-scm.com/book/en/v2) — official book covering Git workflows and recovery.
- [GitHub authentication docs](https://docs.github.com/en/authentication) — SSH keys, tokens and credential setup for GitHub remotes.

## Related pages

- [History Rewrite, Force-Push Safety, and Leaked Secrets](./history-rewrite.md)
- [Cherry-Pick, Bisect, Blame, and History Archaeology](./cherry-pick-bisect-blame.md)
- [Submodules and Worktrees](./submodules-worktrees.md)
- [Branches, Remotes, Push/Pull, Authentication, and Commit Signing](./remotes-auth.md)

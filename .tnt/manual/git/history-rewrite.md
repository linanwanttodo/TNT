---
title: "History Rewrite, Force-Push Safety, and Leaked Secrets"
domain: git
tags: [history-rewrite, force-push, force-with-lease, filter-repo, secret, leaked-secret, sensitive-data, force-if-includes, filter-branch]
symptoms:
  - "committed a secret or API key and pushed it"
  - "pushed .env or a private key to GitHub"
  - "GH013: Repository rule violations found - Push cannot contain secrets"
  - "! [rejected] main -> main (non-fast-forward) / (stale info) / (fetch first)"
  - "how to remove a file from git history"
  - "git filter-repo --invert-paths"
  - "force push safely without overwriting teammates"
  - "remote: error: GH006: Protected branch update failed"
  - "repository is too big / remove large file from history"
  - "change author email across all commits"
risk: high
---

# History Rewrite, Force-Push Safety, and Leaked Secrets

## When to use

A secret, credential, private key, or sensitive file was committed; a huge file needs to be purged from history; commit metadata (author, email, message) must be corrected across a series; or you need to push a rewritten branch after a rebase or amend without destroying teammates' work. The goal is to contain the exposure first, rewrite only when necessary, force-push with guardrails, and prove the old content is gone from every ref.

## 30-second triage

1. **Secret or sensitive data**: has it been pushed or shared? Check locally:
   ```sh
   git log --all --oneline -S'<secret-string>'
   git log --all --full-history --oneline -- '**/.env' '*.pem' 'path/to/file'
   git branch -r --contains <commit-sha>
   ```
   If it ever reached a remote, CI, a fork, or a shared clone, treat it as compromised: **rotate or revoke it first**, before any Git surgery. If the push was blocked by GitHub push protection (`GH013`), the secret did not land via that push, but rotate anyway if it appeared in other remotes or logs.
2. **Force-push**: run `git fetch origin`, then compare:
   ```sh
   git status -sb
   git log --oneline --left-right HEAD...origin/<branch>
   git branch -r --contains origin/<branch>
   ```
   If `origin/<branch>` has commits you do not have, stop: you would erase them. Check whether the branch is protected or shared.
3. **Scope**: list refs and tags (`git for-each-ref`, `git tag -l`), check open PRs and forks on the host, and confirm whether the repository is public or private.
4. Decide: local-only mistake → amend or interactive rebase (no force-push). Pushed revocable secret → rotate and consider whether rewriting is required (host guidance: rotation is usually sufficient; rewrite for data that cannot be rotated). Pushed non-rotatable data or org requirement → `git filter-repo` in a fresh clone, then coordinated force-push.

## Stop the bleeding

- **Rotate or revoke exposed credentials immediately.** Deleting a file in a new commit does not remove it from earlier commits; automated scanners find pushed secrets within minutes. Update deployments, check audit logs, and notify security if production credentials or personal data were exposed.
- **Freeze the branch.** Ask collaborators to stop pushing to it, and merge or close open pull requests: rewriting changes every subsequent SHA, breaks PR diff views, and invalidates review comments.
- **Back up before rewriting.** Keep a copy of the original state outside the remote:
  ```sh
  git clone --mirror <remote-url> ../repo-backup.git
  # or, inside an existing clone:
  git branch backup/pre-rewrite
  ```
  **DANGER**: never push the backup branch or backup mirror back to the remote while it contains the secret; it re-exposes the data.
- **Do not use plain `git push --force` or `--mirror` casually.** **DANGER**: `--force` overwrites the remote branch regardless of what others pushed since your last fetch; `--mirror` force-updates every ref (branches, tags, notes) and deletes remote refs that do not exist locally. Use `--force-with-lease` for personal branches, and only use `--mirror` for a full sensitive-data purge after fetching all refs.
- **Push protection (`GH013`)**: do not bypass it for real secrets. Remove the secret from the commits being pushed (amend the latest commit, or reset/rebase older unpushed commits), rotate the credential, and push again. The bypass link is only for confirmed false positives.
- **Branch protection**: a secret purge may require temporarily allowing force pushes on protected branches or using a ruleset bypass. Plan it, do it briefly, and restore protection immediately afterwards.

## Root cause and investigation

Git history is an append-only chain of snapshots. A later commit that deletes a file leaves the earlier blob reachable from the old commit; anyone with the old SHA, a clone, a fork, or a cached pull request view can still read it. Rewriting creates new commits from the rewrite point onward, changes all descendant SHAs, and moves refs so the old objects become unreachable locally.

What rewriting cannot fix:

- Copies in other clones, forks, CI caches, artifacts, logs, package/module registries, or release assets.
- Host-side cached views keyed by old commit SHAs and pull request refs. GitHub does not automatically purge these; support assists only with sensitive data that cannot be mitigated by rotating credentials, not with non-sensitive history cleanup.
- Signatures: rewritten commits get new hashes, and tools like `git filter-repo` strip commit and tag signatures (even on commits before the rewrite point), so signatures must be recreated if the project requires them.

Tooling: use `git filter-repo` (Git project recommendation; install with `pipx install git-filter-repo`, `pip install --user git-filter-repo`, or `brew install git-filter-repo`; version 2.47+ provides `--sensitive-data-removal`). Avoid `git filter-branch`, which is slow, deprecated, and easy to misuse. BFG Repo-Cleaner is an alternative for simple blob removal but has fewer options.

Key `git filter-repo` behavior:

- It refuses to run unless the repository looks like a fresh clone, or you pass `--force` (**DANGER**: `--force` also allows rewriting a repository with uncommitted/unpushed work and "immediate pruning of reflogs and old objects").
- A plain run removes the `origin` remote to prevent accidental pushes. `--sensitive-data-removal` (or `--sdr`) fetches all refs from `origin` first with a mirror-like fetch (`+refs/*:refs/*`), rewrites everything, and keeps `origin` for pushing back.
- `--replace-text <file>`: one expression per line. Lines are literal text by default; `regex:` and `glob:` prefixes are supported; append `==>replacement` to choose the replacement, otherwise the default `***REMOVED***` is used.
- `--invert-paths --path <path>` removes paths from all history; add `--path` for every historical location or rename, or use `--path-glob`, `--use-base-name`, or `--path-regex`.
- `--strip-blobs-bigger-than <size>` removes large blobs (e.g. `50M`).
- `--mailmap <file>` or `--use-mailmap` rewrites author/committer identities; `--refs` limits which refs are rewritten.

Force-push mechanics:

- `git push --force-with-lease` succeeds only if the remote ref still equals your remote-tracking ref (`origin/<branch>`). If someone pushed since your last fetch, Git rejects it: `! [rejected] main -> main (stale info)`.
- `git push --force-with-lease=<ref>:<expected-sha>` checks an explicit expected value, independent of remote-tracking refs.
- `git push --force-with-lease --force-if-includes` (Git 2.30+) additionally requires that your branch already includes the tip of the remote-tracking ref, guarding against a stale remote-tracking ref after an amend.
- Plain `git push --force` skips all checks (**DANGER**); only use it when you have just verified the remote state and accept overwriting it.

Protected-branch errors look like `remote: error: GH006: Protected branch update failed for refs/heads/main.` or a ruleset `GH013` violation; a repository admin must temporarily allow the force-push or adjust the ruleset.

## Solutions

### Safe default

**Case 1: Secret in unpushed commits (or push was blocked by GH013).**

1. Rotate the credential if it was exposed anywhere.
2. Secret only in the latest commit:
   ```sh
   git rm --cached path/to/secret-file     # or edit the tracked file and git add it
   printf '%s\n' 'path/to/secret-file' >> .gitignore
   git commit --amend --no-edit
   ```
3. Secret in one or more older unpushed commits, simple local series:
   ```sh
   git reset --soft origin/main            # keep all changes staged; DANGER: verify nothing else is lost
   # unstage/remove the secret, commit clean commits again
   git restore --staged path/to/secret-file
   git commit -m "Add feature without secret"
   ```
   Or edit the offending commits with `git rebase -i <base>` (`edit`/`reword`).
4. Verify no commit reachable from your branches contains the secret:
   ```sh
   git log --all --oneline -S'<secret-string>'
   git log --all --full-history --oneline -- path/to/secret-file
   ```
   Both must print nothing. Push normally; no force-push is needed if the old commits were never pushed.

**Case 2: Secret or sensitive data already pushed and must be purged from history.**

1. Rotate/revoke first, freeze pushes, merge or close open PRs, and back up the current state as described above.
2. Install `git filter-repo` 2.47+ and verify `git filter-repo --version`.
3. Make a fresh clone (not your everyday working checkout):
   ```sh
   git clone https://github.com/<owner>/<repo>.git repo-clean
   cd repo-clean
   ```
4. Prepare a replacements file **outside the repository** (it contains the secret; delete it securely afterwards):
   ```text
   literal-secret-value==>***REMOVED***
   regex:AKIA[0-9A-Z]{16}==>***REMOVED***
   ```
   Keep it at `../replacements.txt`.
5. Run the purge:
   ```sh
   # Remove an entire file from every branch, tag, and ref:
   git filter-repo --sensitive-data-removal --invert-paths \
     --path path/to/secret-file --path old/path/if/it/was/renamed

   # Or replace secret strings inside legitimate files:
   git filter-repo --sensitive-data-removal --replace-text ../replacements.txt

   # Or purge large blobs:
   git filter-repo --sensitive-data-removal --strip-blobs-bigger-than 50M
   ```
   `--sensitive-data-removal` fetches all remote refs first and keeps `origin`. If you used a plain rewrite without it, `origin` is removed; re-add it with `git remote add origin <url>`.
6. Inspect the rewrite before pushing:
   ```sh
   git log --all --oneline -S'<secret-string>'                 # expect no output
   git log --all --full-history --oneline -- path/to/secret-file  # expect no output
   git rev-list --objects --all | grep -F 'secret-file'        # expect no output
   grep '^refs/pull/.*/head$' .git/filter-repo/changed-refs | head
   git count-objects -vH
   ```
   The last grep lists affected pull request refs (numbers appear between the second and third slashes). If too many refs changed, you can still discard this clone and redo the rewrite before pushing.
7. Push the rewritten history. With `--sensitive-data-removal`, all refs were fetched, so the documented full overwrite is:
   ```sh
   git push --force --mirror origin
   ```
   **DANGER**: this force-updates every branch and tag and deletes remote refs absent locally. For a single branch instead, use `git push --force-with-lease=refs/heads/<branch>:<old-sha> origin <branch>` and push tags explicitly with `git push --force origin 'refs/tags/*'` only if tags contained the secret or point into rewritten history.
8. Clean up every other copy: every collaborator must re-clone or follow the filter-repo cleanup instructions; forks containing the old commits must be deleted or cleaned by their owners; close/delete PRs referencing old commits; mark secret-scanning alerts as revoked; check CI caches, artifacts, release assets, and module/package registries for copies. If a package registry cached a published version containing the secret, rotate the credential and publish a fixed version.
9. Verify from a fresh clone:
   ```sh
   git clone https://github.com/<owner>/<repo>.git /tmp/verify-repo
   cd /tmp/verify-repo
   git log --all --oneline -S'<secret-string>'      # expect no output
   git grep -n '<secret-string>' || true
   ```

**Case 3: Force-pushing a rewritten personal branch (no secret).**

1. Confirm the branch is yours or PR-only, nobody else has commits on it, and you have a local backup ref or the old SHA.
2. Fetch first: `git fetch origin`.
3. Push with a lease:
   ```sh
   git push --force-with-lease --force-if-includes origin feature/x
   ```
4. If rejected with `(stale info)`: someone pushed or your remote-tracking ref is stale. Do not switch to `--force`. Inspect:
   ```sh
   git fetch origin
   git log --oneline HEAD..origin/feature/x    # commits on remote you would overwrite
   git log --oneline origin/feature/x..HEAD    # your commits
   ```
   Rebase your work onto `origin/feature/x` and retry the lease, or coordinate with the person who pushed.

**Case 4: Rewrite author/email metadata (no secret).**

```sh
# mailmap.txt (outside or inside the repo, your choice):
# Proper Name <proper@example.com> <old@example.com>
# Proper Name <proper@example.com> Old Name <old@example.com>
git filter-repo --mailmap ../mailmap.txt
```

For a single unpushed commit, fix identity with `git commit --amend --reset-author --no-edit` after correcting `git config user.name` and `user.email`. Never rewrite other people's commits to impersonate them.

### Alternatives and trade-offs

- **Rotate and leave history alone**: recommended by GitHub for revocable secrets (passwords, tokens, API keys). Once revoked, the old value is useless; rewriting costs coordination, breaks PRs and signatures, and risks recontamination when an old clone pushes again. Rewrite only for data that cannot be rotated (personal data, private keys still valid elsewhere, proprietary code, legal/compliance requirements).
- **BFG Repo-Cleaner vs git filter-repo**: BFG (`java -jar bfg.jar --delete-files id_rsa`, `--replace-text`) is fast on large repositories and simple for deleting blobs, but supports fewer transformations. `git filter-repo` is maintained as the Git project's recommendation and supports paths, regex replacements, mailmaps, ref selection, and `--sensitive-data-removal`.
- **`git filter-repo --force` on an existing clone vs fresh clone**: fresh clone is safer and avoids losing unpushed work; `--force` skips the fresh-clone check and immediately prunes reflogs/old objects (**DANGER**).
- **Per-branch `--force-with-lease` vs `--mirror`**: use `--force-with-lease` for your own PR branch; `--mirror` only for a repository-wide purge after `--sensitive-data-removal` fetched all refs. Forgetting tags or other branches leaves the secret reachable.
- **Deleting the whole PR/branch**: if the secret exists only on an unmerged PR branch and nobody depends on it, deleting the branch/PR on the host and pushing a clean branch is simpler than rewriting; old PR refs may persist until the PR is deleted or host support purges them.
- **Rewrite for large files**: `git filter-repo --strip-blobs-bigger-than 50M` or migrating to LFS (see [repo-hygiene-lfs](./repo-hygiene-lfs.md)) both rewrite history; if the repository is young and private, rewriting is cheap; on a large shared repository, weigh coordination cost against clone size.
- **`git history` (2.54+) / `git rebase -i`**: fine for local unpushed series and metadata fixes; not suitable for purging a blob across all branches and tags.
- **GitHub push protection bypass**: only for false positives; every bypass creates a secret-scanning alert and audit log entry and notifies owners.

## Verify the fix

- **Secret purge (local)**: `git log --all --oneline -S'<secret>'` prints nothing; `git log --all --full-history -- <path>` prints nothing; `git rev-list --objects --all | grep -F '<path>'` prints nothing; `git count-objects -vH` shows the expected reduced size; `.git/filter-repo/commit-map` maps every old commit to a new one.
- **Secret purge (remote)**: a fresh clone into `/tmp` shows no trace with `-S`, `git grep`, and `git rev-list --objects --all`; `git ls-remote origin` shows the new branch/tag SHAs; old SHAs on the host return 404 for branches/tags (cached PR views and forks may persist until cleaned/deleted); secret scanning alert is marked revoked/resolved.
- **Force-push**: `git fetch origin && git status -sb` shows the branch in sync with its upstream; `git log --oneline origin/<branch>..HEAD` is empty; `git branch -r --contains <old-sha>` is empty (unless old commits are still reachable through another branch, tag, or PR ref); the PR shows the new commits and CI passes.
- **Metadata rewrite**: `git log --format='%an <%ae> %s' -5` shows the corrected identity; `git shortlog -sne` confirms no old email remains; signatures verify again if re-signed (`git verify-commit HEAD`).
- Branch protection rules are restored, and collaborators confirm they re-cloned or cleaned their clones.

## Rollback and aftercare

- **Rollback**: a local backup ref (`backup/pre-rewrite`) or mirror clone can restore the old state locally; restoring the remote requires force-pushing the backup refs back, which re-exposes the secret. For non-secret rewrites this is safe only with team coordination (`git push --force-with-lease`); for secret purges, do not roll back to a secret-bearing state.
- **If a secret was re-pushed** by an old clone: rotate it again, repeat the purge from a fresh clone, and ensure every collaborator and fork is cleaned before pushing.
- **Local disk cleanup**: after the rewrite is verified and pushed, `git reflog expire --expire=now --all && git gc --prune=now` removes old objects from the local clone (**DANGER**: irreversible; never run before verification). Delete the replacement expressions file (it contains the secret), and delete the backup mirror once the incident is closed.
- **Re-sign if required**: enable signing (`commit.gpgsign true`, `gpg.format ssh` or GPG) and re-sign rewritten commits (`git rebase -S <base>`) or rely on the host's requirement for future commits; old signatures are gone.
- **Aftercare**: enable secret scanning and push protection on the host; add pre-commit and CI secret scanners (for example gitleaks or trufflehog); add `.env`, `*.pem`, `*.key` to `.gitignore` and commit `.env.example`; move secrets to a secret manager; use short-lived least-privilege tokens; restrict who can force-push and bypass rulesets; document the incident and the cleanup steps for the team.

## Common mistakes

- Deleting the secret in a new commit and believing it is gone from history; it remains in earlier commits, clones, and forks.
- Rewriting history without rotating the credential first; the secret stays valid and may already be scraped.
- Running `git filter-repo` in the main working clone (it removes `origin` on a plain run and rewrites refs) or passing `--force` without a backup.
- Forgetting tags, other branches, remote-tracking refs, stashes, or PR refs, so the secret survives somewhere.
- Using plain `git push --force` instead of `--force-with-lease`, overwriting teammates' commits; or bypassing a `stale info` rejection without inspecting `origin/<branch>`.
- Running `git push --mirror` without having fetched every ref (it deletes remote branches absent locally).
- Rewriting a shared main branch for a non-secret mistake instead of using `git revert`.
- Telling nobody: collaborators pull old history and push the secret back, or keep working on invalidated SHAs.
- Using deprecated `git filter-branch` or following outdated BFG recipes; putting the token in the remote URL; pasting the secret into the replacements file inside the repository.
- Using the push-protection bypass link for a real credential.
- Assuming the hosting platform automatically removes cached views, forks, or PR refs after a force-push.

## Official documentation

- [Git Reference](https://git-scm.com/docs) — official command reference and manual pages.
- [Pro Git book](https://git-scm.com/book/en/v2) — official book covering Git workflows and recovery.
- [GitHub authentication docs](https://docs.github.com/en/authentication) — SSH keys, tokens and credential setup for GitHub remotes.

## Related pages

- [Undo and Recovery: Reset, Revert, Reflog, Stash, and Lost Commits](./undo-recovery.md)
- [Rebase vs Merge, Interactive Rebase, and Commit Hygiene](./rebase-vs-merge.md)
- [Branches, Remotes, Push/Pull, Authentication, and Commit Signing](./remotes-auth.md)
- [Git Hygiene: Ignore Rules, Attributes, Hooks, LFS, and Large Repositories](./repo-hygiene-lfs.md)

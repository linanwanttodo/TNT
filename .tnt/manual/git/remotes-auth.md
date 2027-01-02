---
title: "Branches, Remotes, Push/Pull, Authentication, and Commit Signing"
domain: git
tags: [remote, fetch, pull, push, upstream, authentication, ssh, https, token, pat, credential-helper, signing, gpg, ssh-signing]
symptoms:
  - "fatal: The current branch main has no upstream branch."
  - "fatal: Authentication failed for 'https://github.com/...'"
  - "remote: Support for password authentication was removed on August 13, 2021."
  - "The requested URL returned error: 403"
  - "git@github.com: Permission denied (publickey)."
  - "Updates were rejected because the remote contains work that you do not have locally"
  - "hint: You have divergent branches and need to specify how to reconcile them."
  - "error: src refspec main does not match any"
  - "fatal: 'upstream' does not appear to be a git repository"
  - "origin/main [gone]"
  - "gpg failed to sign the data / commit shows Unverified on GitHub"
  - "ssh: connect to host github.com port 22: Connection timed out"
risk: medium
---

# Branches, Remotes, Push/Pull, Authentication, and Commit Signing

## When to use

You are connecting a local repository to a remote, pushing a branch for the first time, fixing failed authentication over HTTPS or SSH, reconciling diverged branches after a rejected push or pull, changing remote URLs, or setting up and verifying commit and tag signatures (SSH or GPG). The goal is working fetch/pull/push with correct upstream tracking and commits that show as **Verified** on the hosting platform.

## 30-second triage

1. `git remote -v` — shows fetch and push URLs. Check that no token or password is embedded in a URL (`https://<token>@...`); if one is, rotate it and remove it.
2. `git status -sb` — shows branch and tracking state: `## main...origin/main [ahead 2, behind 1]`, `## feature/x...origin/feature/x [gone]`, or no upstream information at all.
3. Test the transport directly:
   - SSH: `ssh -T git@github.com` (or `git@gitlab.com`). Success prints `Hi <user>! You've successfully authenticated, but GitHub does not provide shell access.` and exits 1; `Permission denied (publickey).` means key/auth trouble.
   - HTTPS: `git ls-remote https://github.com/<owner>/<repo>.git HEAD` returns a commit SHA and ref without cloning; `Authentication failed` or `403` points to credential trouble.
4. Decide: auth error → authentication section; rejected push → fetch and integrate; no upstream → `git push -u origin <branch>`; divergence → choose `--ff-only`, `--rebase`, or merge; signing error → signing section.

## Stop the bleeding

- Never put a personal access token or password in a remote URL, script, or committed file. If you find one, revoke it at the provider immediately, then `git remote set-url origin https://github.com/<owner>/<repo>.git`. Check with `git config --get-regexp '^remote\..*\.url$'`.
- Do not resolve a rejected non-fast-forward push with `git push --force` on a shared branch. Fetch first and integrate; forcing can erase commits teammates pushed since your last fetch. See [history-rewrite](./history-rewrite.md) for `--force-with-lease` rules.
- If `git pull` created an unwanted merge commit locally, undo it before pushing: `git reset --keep ORIG_HEAD` (unpushed), or `git revert -m 1 HEAD` (already pushed). Going forward, use `git pull --ff-only` or `--rebase`.
- Authentication failures: stop retrying the same password; repeated failures can lock accounts. Check token expiry, scopes, and SSO authorization before retrying. If locked out over SSH, generate a new key, add it to the account, and remove the old public key from the host's settings.
- Push rejected with `remote: error: GH013: Repository rule violations found` and `Push cannot contain secrets`: push protection blocked a secret in one of the pushed commits. Do not use the bypass link for a real secret; remove the secret from the commits (amend or rebase) and rotate it. See [history-rewrite](./history-rewrite.md).

## Root cause and investigation

A remote is a named URL (`origin` by default). A local branch may track an upstream remote branch: `branch.<name>.remote` plus `branch.<name>.merge`. `git fetch` downloads objects and updates remote-tracking refs such as `origin/main`; it never modifies your working tree. `git pull` is `fetch` plus integration (fast-forward, merge, or rebase). `git push` sends commits and updates the remote branch only if the update is a fast-forward, unless forced.

Inspect the state:

```sh
git remote -v
git remote show origin              # fetch/push URLs, HEAD branch, tracked branches, stale refs
git branch -vv                      # local branches, upstream, ahead/behind, [gone]
git log --oneline --graph --left-right HEAD...origin/main
```

Common push and pull failures:

- `! [rejected] main -> main (non-fast-forward)` (`hint: Updates were rejected because the tip of your current branch is behind its remote counterpart.`), `(fetch first)`, or `(stale info)` — the remote has commits you do not have, or moved since your last fetch, or `--force-with-lease` saw a mismatch. Run `git fetch origin` and inspect before integrating; never force over unseen work.
- `fatal: The current branch topic has no upstream branch.` — first push of a new branch. Use `git push -u origin topic` or set `git config --global push.autoSetupRemote true`.
- `error: src refspec main does not match any` — no local branch named `main`, or no commits yet. Check `git branch -a` and `git log`; `fatal: 'upstream' does not appear to be a git repository` means a remote name typo or missing remote (`git remote -v` lists valid names).
- `hint: You have divergent branches and need to specify how to reconcile them.` — `pull.rebase`/`pull.ff` is unset and histories diverged. Choose a strategy explicitly (below).
- `[origin/main: gone]` in `git branch -vv` — the upstream branch was deleted on the remote. Run `git fetch --prune`, then delete or repoint the local branch.

Authentication failure modes:

- **GitHub HTTPS password removed**: `remote: Support for password authentication was removed on August 13, 2021. Please use a personal access token instead.` Use a PAT (classic with `repo` scope, or fine-grained with repository Contents read/write) as the password, through a credential helper, or switch to SSH.
- **HTTP 403 / `fatal: Authentication failed`**: token expired or lacks scope; organization SAML SSO not authorized; a stale cached credential from another account; or read-only access. Check `gh auth status` if you use the GitHub CLI, and reject stale credentials with `printf 'protocol=https\nhost=github.com\n\n' | git credential reject`.
- **SSH `Permission denied (publickey)`**: no key offered, key not added to the account, or wrong key. Run `ssh -vT git@github.com` and `ssh-add -l`; confirm the matching `.pub` is in the host's SSH keys settings. `ssh: connect to host github.com port 22: Connection timed out` means port 22 is blocked (use port 443 below).
- **`Host key verification failed`**: unknown or changed host key. Verify the host's published fingerprint before updating `~/.ssh/known_hosts`; do not disable host checking globally.

Signing failure modes:

- `error: gpg failed to sign the data` / `fatal: failed to write commit object` — GPG key not selected, agent not running, expired key, or pinentry cannot prompt because `GPG_TTY` is unset. For SSH signing, check `gpg.format ssh`, `user.signingkey`, and that the private key is at the public-key path or loaded in `ssh-agent`.
- Commit shows **Unverified** on GitHub — the commit email is not a verified email on the account, the public key was added only as an authentication key rather than a signing key, or the signature was created by a server-side rebase/squash (GitHub's "Rebase and merge" does not preserve verified signatures).
- Check locally with `git log --show-signature -1`, `git verify-commit HEAD`, or `git verify-tag v1.0`.

## Solutions

### Safe default

**First push and upstream tracking:**

```sh
git remote add origin git@github.com:<owner>/<repo>.git    # or https://github.com/<owner>/<repo>.git
git remote -v
git push -u origin main
```

After the first push, plain `git push` and `git pull` work because the upstream is set. `git config --global push.autoSetupRemote true` makes first pushes set upstream automatically.

**HTTPS with a personal access token and credential helper:**

```sh
git config --global credential.helper libsecret     # Linux keyring (git-credential-libsecret)
git config --global credential.helper 'cache --timeout=3600'   # Linux, memory only
git config --global credential.helper osxkeychain   # macOS
git config --global credential.helper manager       # Windows (Git for Windows)
```

Create the token in the host's settings (GitHub: Settings → Developer settings → Personal access tokens; prefer fine-grained tokens limited to needed repositories and permissions, with an expiry). On the next `git fetch` or `git push`, enter your username and paste the token as the password. With the GitHub CLI, `gh auth login` followed by `gh auth setup-git` configures the credential helper for github.com; `gh auth status` shows the active account. Avoid `credential.helper store`: it writes tokens in plaintext to `~/.git-credentials`. Clear a bad cached credential with `printf 'protocol=https\nhost=github.com\n\n' | git credential reject`. For multiple accounts on the same host, set `git config --global credential.useHttpPath true` so credentials are stored per repository path, or use different SSH host aliases.

**SSH keys:**

```sh
ssh-keygen -t ed25519 -C "you@example.com" -f ~/.ssh/id_ed25519
eval "$(ssh-agent -s)"
ssh-add ~/.ssh/id_ed25519
cat ~/.ssh/id_ed25519.pub      # paste into GitHub Settings → SSH and GPG keys → New SSH key
ssh -T git@github.com          # expect: Hi <user>! You've successfully authenticated...
git remote set-url origin git@github.com:<owner>/<repo>.git
```

Keep per-host settings in `~/.ssh/config`:

```sshconfig
Host github.com
  HostName github.com
  User git
  IdentityFile ~/.ssh/id_ed25519
  IdentitiesOnly yes
  AddKeysToAgent yes
```

If port 22 is blocked, change the block above to `HostName ssh.github.com` and add `Port 443`, then test with `ssh -T -p 443 git@ssh.github.com`. On macOS, persist the key in the keychain with `ssh-add --apple-use-keychain ~/.ssh/id_ed25519` and `UseKeychain yes` in the config. On Linux, run an ssh-agent as a user service so keys survive reboots.

**Reconcile diverged branches after a rejected push:**

```sh
git fetch origin
git status -sb
git log --oneline --graph --left-right HEAD...origin/main
git pull --ff-only            # succeeds only when your branch can fast-forward
# or replay your local commits on top:
git rebase origin/main
# or merge if the repository uses merge commits:
git merge origin/main
git push
```

Set a default so `git pull` never guesses:

```sh
git config --global pull.ff only      # safest: refuse divergence, no surprise merge commits
git config --global pull.rebase true  # alternative if the team rebases on pull
```

**Remote housekeeping:**

```sh
git fetch --prune                          # delete stale origin/* refs; or git config --global fetch.prune true
git branch -vv                            # find [origin/x: gone]
git branch -d old-branch                  # after it is merged; -D if squash-merged (DANGER: unmerged work)
git remote set-url origin <new-url>       # change URL; git remote rename / remove also exist
git push origin --delete old-branch       # delete a branch on the remote
```

Fork workflow: `origin` is your fork and `upstream` is the canonical repository. `git remote add upstream <canonical-url>`, `git fetch upstream`, `git rebase upstream/main`, push to `origin` with `--force-with-lease` if you rewrote your fork branch.

**Tags:**

```sh
git push origin v1.2.3            # push one tag
git push --follow-tags            # push annotated tags reachable from the pushed commits
git push --tags                   # push every local tag (check git tag -l first)
git push origin --delete v1.2.3   # delete a remote tag
```

**Commit and tag signing with SSH (simplest):**

```sh
git config --global gpg.format ssh
git config --global user.signingkey ~/.ssh/id_ed25519.pub
git config --global commit.gpgsign true
git config --global tag.gpgsign true
```

Add the same public key to GitHub as a **Signing Key** (Settings → SSH and GPG keys → New SSH key → Key type: Signing Key), or upload a dedicated signing key. The commit email must be verified on the account. Set up local verification:

```sh
mkdir -p ~/.config/git
printf '%s namespaces="git" %s\n' "you@example.com" "$(cat ~/.ssh/id_ed25519.pub)" >> ~/.config/git/allowed_signers
git config --global gpg.ssh.allowedSignersFile ~/.config/git/allowed_signers
git commit -m "Test signed commit"
git verify-commit HEAD
git log --show-signature -1
```

Expected: `Good "git" signature for you@example.com with ED25519 key SHA256:...` and exit status 0.

**Commit and tag signing with GPG:**

```sh
gpg --full-generate-key                       # choose ed25519 or RSA 4096, set an expiry
gpg --list-secret-keys --keyid-format=long    # copy the long key id after "sec"
git config --global user.signingkey <KEY_ID>
git config --global commit.gpgsign true
git config --global tag.gpgsign true
gpg --armor --export <KEY_ID>                 # paste into host as a GPG signing key
```

Add `export GPG_TTY=$(tty)` to your shell profile so pinentry can prompt. Sign one commit or tag without changing defaults: `git commit -S -m "..."`, `git tag -s v1.0 -m "Release 1.0"`; verify with `git verify-commit HEAD`, `git verify-tag v1.0`, `git log --show-signature`.

### Alternatives and trade-offs

- **SSH vs HTTPS + PAT**: SSH keys do not expire by default and are per-machine, good for daily development, but port 22 is sometimes blocked (use 443) and keys need rotation. HTTPS with fine-grained PATs works through corporate proxies, scopes access per repository, and expires automatically; use it for scripts and CI, where deploy keys or GitHub App tokens are safer than personal tokens.
- **Credential helper choices**: OS keyring (`libsecret`, `osxkeychain`, `manager`) is best for interactive machines; `cache` keeps credentials in memory for a timeout; `store` is plaintext and should be avoided on shared machines. CI should inject short-lived tokens via environment or `GIT_ASKPASS`, never commit them.
- **`pull.ff only` vs `pull.rebase true` vs `pull.rebase false`**: strict failure prevents accidental merge commits; rebase keeps local history linear; merge preserves merge commits. Match the repository's convention; `pull.ff only` plus explicit `git pull --rebase` is a good conservative default.
- **Force-push variants**: `--force-with-lease` checks the remote-tracking ref; `--force-with-lease=<ref>:<expected-sha>` checks an explicit SHA; `--force-if-includes` (Git 2.30+) also requires your branch to include the remote-tracking tip, guarding against a stale remote-tracking ref. Plain `--force` overwrites whatever is on the remote (**DANGER**).
- **SSH signing vs GPG signing**: SSH signing reuses existing SSH keys, has no expiry/revocation metadata, and is simpler to set up; GPG supports key expiry and revocation and is often mandated by organizations. Some organizations use S/MIME (`gpg.format=x509`). If the key lives only in `ssh-agent`, set `user.signingkey` to `key::ssh-ed25519 ...` or configure `gpg.ssh.defaultKeyCommand` (for example `ssh-add -L`).
- **Signing and host merges**: GitHub signs web-UI commits itself (Verified); "Rebase and merge" creates new commits and does not verify signatures; merging locally with signed merge commits preserves verification.
- **Multiple remotes**: useful for forks (`origin` + `upstream`) and mirrors; set `remote.pushDefault` or `branch.<name>.pushRemote` when the push remote differs from the fetch remote.

## Verify the fix

- Authentication: `ssh -T git@github.com` prints the success greeting; `git ls-remote origin HEAD` returns a SHA; `git fetch origin` completes without prompts or errors; `git push --dry-run origin HEAD` reports what would be pushed. `git remote -v` contains no token, and `git config --show-origin --get-all credential.helper` shows the intended helper.
- Tracking: `git status -sb` prints `## feature/x...origin/feature/x [ahead 1]` with no missing-upstream warning; `git branch -vv` shows the upstream and no `[gone]` for active branches. After pushing, the host shows the new commit SHA and CI runs on it.
- Signing: `git verify-commit HEAD` exits 0 with `Good "git" signature for ...`; `git log --show-signature -1` shows the signature; `git cat-file -p HEAD | grep '^gpgsig'` prints the signature header; the host shows the **Verified** badge and the commit email matches a verified account email.

## Rollback and aftercare

- Revert a URL change: `git remote set-url origin <old-url>`; clear cached credentials with `git credential reject`; revoke any exposed token or SSH key at the provider and remove old public keys from account settings and `~/.ssh`.
- Undo tracking changes: `git branch --unset-upstream`; undo an accidental push to the wrong branch with a revert commit, or coordinate a `--force-with-lease` rollback (see [history-rewrite](./history-rewrite.md)).
- Stop auto-signing: `git config --global --unset commit.gpgsign` (or `git config --local commit.gpgsign false`); remove `tag.gpgsign`; revoke and replace a compromised signing key on the host, then re-sign new commits. Rewriting old commits does not make old signatures valid again; hosts keep verification records for commits verified before revocation.
- Aftercare: set `fetch.prune true`, `push.autoSetupRemote true`, `pull.ff only`, and `credential.useHttpPath true` for multi-account machines; keep private keys in `~/.ssh` or `~/.gnupg` with `600` permissions and never in a repository; set token expiry reminders; restore branch protection rules immediately after any coordinated force-push.

## Common mistakes

- Embedding a PAT in the remote URL (`https://<token>@github.com/...`): it leaks through `git remote -v`, shell history, config backups, and logs. Rotate it and switch to a helper.
- Using the account password for GitHub HTTPS (removed in August 2021) or a token without the needed scopes/SSO authorization and assuming the repository does not exist.
- Setting `git config user.email` to an address not verified on the hosting account, then wondering why signed commits show **Unverified**.
- Adding an SSH key to the account but not loading it into the agent or offering the wrong key; `IdentitiesOnly yes` prevents "too many authentication failures". Disabling host-key checking globally (`StrictHostKeyChecking no`) exposes you to man-in-the-middle attacks; verify fingerprints instead.
- Using `git push --tags` without listing local tags and accidentally publishing throwaway tags.
- Assuming `git fetch` updates the working tree, or running `git pull` with no strategy configured and getting an unexpected merge commit (or an error).
- Resolving a rejected push with `--force` without inspecting `origin/<branch>` for teammates' commits.
- Using `credential.helper store` on a shared machine, leaving tokens in plaintext; or confusing `git remote remove origin` (local config only) with deleting the remote repository.

## Official documentation

- [Git Reference](https://git-scm.com/docs) — official command reference and manual pages.
- [Pro Git book](https://git-scm.com/book/en/v2) — official book covering Git workflows and recovery.
- [GitHub authentication docs](https://docs.github.com/en/authentication) — SSH keys, tokens and credential setup for GitHub remotes.

## Related pages

- [History Rewrite, Force-Push Safety, and Leaked Secrets](./history-rewrite.md)
- [Rebase vs Merge, Interactive Rebase, and Commit Hygiene](./rebase-vs-merge.md)
- [Undo and Recovery: Reset, Revert, Reflog, Stash, and Lost Commits](./undo-recovery.md)
- [Merge Conflicts, Aborting Merges, and Undoing Bad Merges](./merge-conflicts.md)

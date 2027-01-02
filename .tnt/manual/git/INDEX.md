# Git Manual Index

This domain covers everyday and high-risk Git work on Linux, macOS, and Windows (Git 2.23+, with version notes for newer features): undoing and recovering commits and branches, resolving merge conflicts, choosing between rebase and merge, cleaning up commits, working with remotes and authentication (SSH, HTTPS tokens, credential helpers), signing commits, cherry-picking, bisecting, blaming, rewriting history and leaked-secret response, repository hygiene (ignore rules, attributes, hooks, LFS, large repositories), and submodules and worktrees.

## Pages

| Page | Title | Use when / symptoms |
| --- | --- | --- |
| [undo-recovery](./undo-recovery.md) | Undo and Recovery: Reset, Revert, Reflog, Stash, and Lost Commits | Undo or amend a commit, recover a deleted branch or lost commit, recover a dropped stash, undo `git reset --hard` or a bad rebase, move an accidental commit to another branch, choose between `reset`, `revert`, `restore`, and `stash` |
| [merge-conflicts](./merge-conflicts.md) | Merge Conflicts, Aborting Merges, and Undoing Bad Merges | `CONFLICT (content): Merge conflict in ...`, `Automatic merge failed`, aborting merge/rebase/cherry-pick, ours vs theirs, `fatal: refusing to merge unrelated histories`, reverting a bad merge, `git rerere` |
| [rebase-vs-merge](./rebase-vs-merge.md) | Rebase vs Merge, Interactive Rebase, and Commit Hygiene | Decide rebase vs merge vs squash, squash or reword commits before a PR, autosquash `fixup!` commits, `--update-refs` for stacked branches, `--onto`, `git range-diff`, writing atomic commits and good messages |
| [remotes-auth](./remotes-auth.md) | Branches, Remotes, Push/Pull, Authentication, and Commit Signing | First push and upstream tracking, `push rejected (non-fast-forward)`, divergent branches hint, HTTPS PAT / SSH key / credential helper setup, `403` and `Permission denied (publickey)`, remote URL changes, SSH/GPG commit and tag signing, **Verified** badge issues |
| [cherry-pick-bisect-blame](./cherry-pick-bisect-blame.md) | Cherry-Pick, Bisect, Blame, and History Archaeology | Backport a fix to a release branch, cherry-pick conflicts or empty picks, find the first bad commit with `git bisect` and `git bisect run`, who changed this line, `.git-blame-ignore-revs`, `git log -S` / `-G` pickaxe, `git log -L` |
| [history-rewrite](./history-rewrite.md) | History Rewrite, Force-Push Safety, and Leaked Secrets | Secret or private key committed or pushed, GitHub push protection `GH013` / `Push cannot contain secrets`, remove a file or large blob from history with `git filter-repo`, `git push --force-with-lease` vs `--force`, `(stale info)` rejection, rewrite author/email, `GH006` protected branch |
| [repo-hygiene-lfs](./repo-hygiene-lfs.md) | Git Hygiene: Ignore Rules, Attributes, Hooks, LFS, and Large Repositories | `.gitignore` not working for tracked files, `git check-ignore`, CRLF/LF whole-file diffs, `.gitattributes`, pre-commit / commit-msg hooks not running or not shared, Git 2.54 config hooks, Git LFS setup and migration, repository too large, `git gc`, `git maintenance`, partial clone, sparse-checkout |
| [submodules-worktrees](./submodules-worktrees.md) | Submodules and Worktrees | `fatal: No url found for submodule path`, `Server does not allow request for unadvertised object`, update or remove a submodule, detached HEAD in submodule, `fatal: '<branch>' is already checked out at ...`, `fatal: '<branch>' is already used by worktree at ...`, `git worktree add/remove/prune/repair/lock` |

## Symptoms and keywords

### Undo, recovery, reset, stash

- accidental commit, committed to wrong branch, undo last commit, amend commit, remove file from last commit, split commit
- `git reset --soft`, `git reset --mixed`, `git reset --hard`, `git reset --keep`, `git reset --merge`, `ORIG_HEAD`, `HEAD@{1}`
- `git revert`, `git revert -m 1`, revert merge commit, undo pushed commit, `git restore`, `git restore --staged`, unstage file, discard changes
- lost commit, deleted branch, recover branch, `git reflog`, reflog expired, `git fsck --unreachable`, dangling commit, `.git/lost-found`
- `git stash`, `git stash push -u`, `git stash pop` conflict, dropped stash, recover stash, `git stash branch`, `git stash list`
- `fatal: ambiguous argument 'HEAD~5': unknown revision or path not in the working tree`
- 撤销提交, 回退版本, 恢复误删分支, 找回丢失的提交, 暂存工作区, 撤销 reset

### Merge conflicts and bad merges

- `CONFLICT (content): Merge conflict in <file>`, `CONFLICT (add/add)`, `CONFLICT (modify/delete)`, `Automatic merge failed; fix conflicts and then commit the result.`
- `error: could not apply <sha>...`, rebase conflict, cherry-pick conflict, `git rebase --continue`, `git merge --abort`, `git rebase --abort`, `git cherry-pick --abort`
- `git checkout --ours`, `git checkout --theirs`, `git restore --ours`, `--theirs`, ours vs theirs, rebase ours theirs reversed, `-X ours`, `-X theirs`, `-s ours`
- conflict markers `<<<<<<<`, `=======`, `>>>>>>>`, `merge.conflictStyle`, `zdiff3`, `diff3`, `git add --resolved`, `git mergetool`, `git rerere`
- `fatal: refusing to merge unrelated histories`, `--allow-unrelated-histories`, `git merge-tree --write-tree`
- `error: commit <sha> is a merge but no -m option was given.`, undo merge, `git revert -m 1`, bad merge, `MERGE_HEAD`
- 合并冲突, 解决冲突, 撤销合并, 回滚合并, 合并冲突标记, ours theirs 区别

### Rebase, merge, interactive rebase, commit hygiene

- rebase vs merge, linear history, merge commit, fast-forward, `--no-ff`, `--squash`, squash merge, rebase and merge
- `git rebase -i`, interactive rebase, squash commits, fixup, `git commit --fixup`, `--fixup=amend:`, `--fixup=reword:`, autosquash, `rebase.autoSquash`, reword, edit commit, drop commit, `git rebase --edit-todo`
- `git rebase --onto`, `--root`, `--keep-base`, `--update-refs`, stacked branches, `--rebase-merges`, `--autostash`, `--exec`, `GIT_SEQUENCE_EDITOR`
- `git pull --rebase`, `pull.ff only`, `pull.rebase`, `hint: You have divergent branches and need to specify how to reconcile them.`
- `error: cannot rebase: You have unstaged changes.`, `error: cannot rebase: Your index contains uncommitted changes.`
- `git range-diff`, `git history reword`, `git history fixup`, `git history split` (Git 2.54+)
- commit hygiene, atomic commits, commit message format, imperative subject, 50/72 rule, Conventional Commits, trailers, `Signed-off-by`, `git commit --amend`, `git add -p`, `git commit -v`
- 变基, 合并还是变基, 压缩提交, 修改提交信息, 交互式变基, 提交规范

### Branches, remotes, push/pull, auth, signing

- `git remote -v`, `git remote add`, `git remote set-url`, `git remote rename`, `git remote remove`, `git remote prune`, `upstream`, fork workflow, multiple remotes
- `git fetch --prune`, `git fetch` vs `git pull`, `origin/main`, remote-tracking branch, `[gone]`, `git branch -vv`, `git branch --unset-upstream`
- `fatal: The current branch main has no upstream branch.`, `git push -u`, `git push --set-upstream`, `push.autoSetupRemote`
- `! [rejected] main -> main (non-fast-forward)`, `(fetch first)`, `(stale info)`, `Updates were rejected because the remote contains work that you do not have locally`, `error: src refspec main does not match any`, `fatal: 'upstream' does not appear to be a git repository`
- `git push --follow-tags`, `git push --tags`, remote tag delete, `git ls-remote`
- `fatal: Authentication failed`, `remote: Support for password authentication was removed on August 13, 2021.`, `The requested URL returned error: 403`, PAT, personal access token, fine-grained token, `gh auth login`, `gh auth setup-git`, `credential.helper`, `libsecret`, `osxkeychain`, `manager`, `cache`, `store`, `git credential reject`, `credential.useHttpPath`, `GIT_ASKPASS`
- SSH key, `ssh-keygen -t ed25519`, `ssh-agent`, `ssh-add`, `ssh -T git@github.com`, `git@github.com: Permission denied (publickey).`, `ssh: connect to host github.com port 22: Connection timed out`, `ssh.github.com` port 443, `~/.ssh/config`, `IdentitiesOnly`, `Host key verification failed`, `known_hosts`
- commit signing, GPG signing, SSH signing, `gpg.format ssh`, `user.signingkey`, `commit.gpgsign`, `tag.gpgsign`, `gpg.ssh.allowedSignersFile`, `allowed_signers`, `git verify-commit`, `git verify-tag`, `git log --show-signature`, `gpg failed to sign the data`, `GPG_TTY`, Unverified badge, Verified badge, vigilant mode
- 推送失败, 拉取失败, 认证失败, 令牌, 配置 SSH, 分支跟踪, 提交签名, 验证提交, 强制推送被拒绝

### Cherry-pick, bisect, blame, archaeology

- `git cherry-pick`, backport, cherry-pick conflict, `git cherry-pick --continue`, `--abort`, `--skip`, `cherry-pick -x`, `-n`, empty cherry-pick, `The previous cherry-pick is now empty`, cherry-pick merge `-m 1`, `git cherry -v`, `git format-patch`, `git am`
- `git bisect`, `git bisect start`, `git bisect good`, `git bisect bad`, `git bisect run`, `git bisect skip`, `git bisect reset`, `git bisect replay`, `git bisect terms`, `--first-parent`, first bad commit, regression, `Bisecting: N revisions left to test`
- bisect run exit codes, exit 125 skip, build failure skip, flaky test bisect
- `git blame`, `git blame -L`, `git blame -C -C`, `--ignore-rev`, `--ignore-revs-file`, `.git-blame-ignore-revs`, `blame.ignoreRevsFile`, who changed this line, formatting commit
- `git log -S`, `git log -G`, pickaxe, `--pickaxe-all`, find commit that added/removed string, `git log -L`, `git log --follow`, `git log --all --full-history`, `git log --grep`, `git show`
- 拣选提交, 回溯移植, 二分查找, 定位引入问题的提交, 代码追溯, 谁改的这行, 查找字符串历史

### History rewrite, force-push, leaked secrets

- leaked secret, committed API key, `.env` committed, private key in git, remove secret from history, rotate secret, revoke token, secret scanning, push protection
- `remote: error: GH013: Repository rule violations found`, `Push cannot contain secrets`, `remote rejected ... (push declined due to repository rule violations)`, bypass push protection
- `git filter-repo`, `--sensitive-data-removal`, `--invert-paths`, `--path`, `--path-glob`, `--replace-text`, `--strip-blobs-bigger-than`, `--mailmap`, `--use-mailmap`, fresh clone, `--force`, `origin` removed, `.git/filter-repo/changed-refs`, `.git/filter-repo/commit-map`, BFG Repo-Cleaner, `git filter-branch`
- `git push --force-with-lease`, `--force-with-lease=<ref>:<sha>`, `--force-if-includes`, plain `--force`, `--mirror`, `--force --mirror origin`, `(stale info)`, `(non-fast-forward)`
- `remote: error: GH006: Protected branch update failed`, branch protection, ruleset, force push shared branch, rewrite shared history
- `git reflog expire`, `git gc --prune=now`, remove large file from history, change author email in history
- 重写历史, 强制推送, 泄露密钥, 删除历史中的文件, 清除敏感信息, 清理 git 历史

### Repository hygiene, hooks, LFS, large repos

- `.gitignore` not working, file still tracked, `git rm --cached`, `git check-ignore -v`, negation pattern, `build/*` vs `build/`, `.git/info/exclude`, `core.excludesFile`, `git status --ignored`, `git ls-files -ci --exclude-standard`
- `.gitattributes`, `git check-attr`, line endings, CRLF, LF, `core.autocrlf`, `text=auto`, `eol=lf`, `eol=crlf`, `binary`, `-diff`, `git add --renormalize`, `git ls-files --eol`, `linguist-generated`, `export-ignore`
- hooks, `pre-commit`, `commit-msg`, `prepare-commit-msg`, `pre-push`, `pre-rebase`, `post-merge`, `post-checkout`, `post-rewrite`, `pre-receive`, `update`, `post-receive`, `core.hooksPath`, `.githooks`, `git add --chmod=+x`, `chmod +x`, `--no-verify`, hook ignored because not executable, husky, pre-commit framework, lefthook, `git hook list`, `hook.<name>.event`, `hook.<name>.command`, `hook.<name>.enabled`, config-based hooks (Git 2.54+)
- Git LFS, `git lfs install`, `git lfs track`, `git lfs ls-files`, `git lfs pull`, `git lfs prune`, `git lfs lock`, `git lfs migrate import`, `git lfs migrate export`, `git lfs migrate info`, `GIT_LFS_SKIP_SMUDGE`, LFS pointer file, smudge error, `.gitattributes` filter=lfs, 100 MB file limit, 50 MB warning, 2 GB LFS limit
- large repository, repository too big, `git count-objects -vH`, largest blobs, `git gc`, `git maintenance start`, `git maintenance run`, `git repack`, `git remote prune`, `git worktree prune`, `git-sizer`, shallow clone `--depth 1`, `git fetch --unshallow`, partial clone `--filter=blob:none`, `--filter=tree:0`, sparse-checkout, `git sparse-checkout set/add/list/disable`, `git sparse-checkout clean`, `git backfill`
- 忽略文件不生效, 钩子不执行, 大文件, 仓库太大, 换行符, 清理仓库, 部分克隆, 稀疏检出

### Submodules and worktrees

- `git submodule add`, `git submodule update --init --recursive`, `git submodule status`, `git submodule sync --recursive`, `git submodule foreach`, `git submodule update --remote`, `git submodule deinit`, `git submodule absorbgitdirs`, `.gitmodules`, gitlink, mode 160000, `.git/modules`, detached HEAD in submodule, `submodule.recurse`, `diff.submodule`, `status.submoduleSummary`, `submodule.<name>.branch`
- `fatal: No url found for submodule path`, `Server does not allow request for unadvertised object`, `fatal: transport 'file' not allowed`, `protocol.file.allow=always`, `fatal: not a git repository: .../.git/modules/...`, `git submodule update --init` fails, remove submodule, delete submodule
- `git worktree add`, `git worktree list`, `git worktree remove`, `git worktree prune`, `git worktree repair`, `git worktree move`, `git worktree lock`, `git worktree unlock`, `--detach`, `--orphan`, `--no-checkout`, `--relative-paths`, bare repo worktrees, parallel checkout, hotfix worktree, review worktree
- `fatal: 'main' is already checked out at ...`, `fatal: 'feat' is already used by worktree at ...`, `fatal: '<path>' is a missing but already registered worktree`, `fatal: '<path>' is a main working tree`, worktree dirty, worktree submodules
- 子模块, 子模块更新, 子模块删除, 工作树, 多分支并行开发, 分支已被检出, 分离头指针

### Tools, commands, and config quick list

- Commands: `git status`, `git log`, `git reflog`, `git fsck`, `git reset`, `git revert`, `git restore`, `git switch`, `git stash`, `git merge`, `git rebase`, `git cherry-pick`, `git bisect`, `git blame`, `git show`, `git diff`, `git range-diff`, `git fetch`, `git pull`, `git push`, `git remote`, `git branch`, `git tag`, `git submodule`, `git worktree`, `git gc`, `git maintenance`, `git filter-repo`, `git lfs`, `git sparse-checkout`, `git credential`, `git verify-commit`, `git verify-tag`, `git hook`, `git check-ignore`, `git check-attr`, `git ls-files`, `git merge-tree`, `git history` (2.54+)
- Config keys: `user.name`, `user.email`, `user.signingkey`, `commit.gpgsign`, `tag.gpgsign`, `gpg.format`, `gpg.ssh.allowedSignersFile`, `pull.ff`, `pull.rebase`, `push.default`, `push.autoSetupRemote`, `fetch.prune`, `rebase.autoSquash`, `rebase.autoStash`, `rebase.updateRefs`, `merge.conflictStyle`, `rerere.enabled`, `core.hooksPath`, `core.excludesFile`, `core.autocrlf`, `blame.ignoreRevsFile`, `submodule.recurse`, `diff.submodule`, `credential.helper`, `credential.useHttpPath`, `gc.reflogExpire`, `gc.reflogExpireUnreachable`, `maintenance.strategy`

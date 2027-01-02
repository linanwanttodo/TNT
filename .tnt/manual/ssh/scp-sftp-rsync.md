---
title: File Transfer with scp, sftp, and rsync
domain: ssh
tags: [ssh, scp, sftp, rsync, file-transfer, backup, delete, bandwidth, resume, tar]
symptoms:
  - "scp: Connection closed"
  - "scp: /path: Permission denied"
  - "subsystem request failed on channel 0"
  - "bash: scp: command not found"
  - "rsync: command not found"
  - "rsync error: unexplained error (code 255)"
  - "rsync --delete removed files at the destination"
  - "scp -r copied the directory into the wrong nesting level"
  - "sftp: connection closed"
risk: high
---

# File Transfer with scp, sftp, and rsync

## When to use

Use this page to copy files between hosts over SSH, choose between `scp`, `sftp`, `rsync`, and `tar` over SSH, preserve permissions and timestamps, resume large transfers, and avoid the data-loss traps around `rsync --delete`, trailing slashes, and `--remove-source-files`. OpenSSH 9.0+ changed `scp` to use the SFTP protocol by default, which explains many "it worked on the old server" failures.

## 30-second triage

1. Check which tools exist on both ends and whether SFTP is configured:
   ```sh
   ssh -V
   rsync --version | head -1
   ssh user@host 'command -v scp sftp rsync; ls -l /usr/lib/openssh/sftp-server 2>/dev/null; grep -i "^Subsystem" /etc/ssh/sshd_config /etc/ssh/sshd_config.d/*.conf 2>/dev/null'
   ```
2. Turn on verbose output for one small test file: `scp -v ./test.txt user@host:/tmp/`; for rsync always preview first with `rsync -avhn --itemize-changes src/ user@host:/dest/`.
3. Check space and permissions at the destination: `ssh user@host 'df -h /dest; ls -ld /dest; id'`.
4. Identify the protocol: `scp -v` shows `debug1: Sending subsystem: sftp` (or `subsystem request failed`) for SFTP mode; legacy `-O` shows the remote `scp` command.
5. Decision: `scp: Connection closed` or subsystem errors -> remote has no usable SFTP subsystem -> use `scp -O`, `sftp -s /path/sftp-server`, `rsync`, or tar; `rsync: command not found` -> install rsync remotely or use tar over SSH; permission errors -> destination directory ownership/mode; data already deleted by rsync -> go to Stop the bleeding.

## Stop the bleeding

- **DANGER:** `rsync --delete` deletes files in the destination that are not present in the source. Before using it: run with `--dry-run --itemize-changes` and read every `*deleting` line; confirm the source path exists and is the right tree; keep a backup or use `--backup --backup-dir=...`; cap damage with `--max-delete=N`. Never point `--delete` at `/`, `$HOME`, or a live production directory without a verified backup.
- **DANGER:** `rsync --remove-source-files` deletes source files after transfer. Verify checksums first; do not use it as a move when a partial transfer is possible.
- If `--delete` already removed data: stop cron jobs, scripts, and any running sync immediately (`pgrep -af rsync`); do not run rsync again; restore from backup, snapshot, or the `--backup-dir` copy; if there is no backup, unmount or avoid writing to the filesystem and use filesystem snapshot/recovery tools.
- If a transfer is copying to the wrong path: stop it with Ctrl-C or `kill <pid>` from `pgrep -af rsync`; inspect what was created before deleting anything; remove only paths you are certain were created by the mistaken run.
- Avoid `sshpass` and passwords on command lines; use keys or an agent.

## Root cause and investigation

### Protocol and tool differences

- **`scp` since OpenSSH 9.0** uses the SFTP subsystem by default. `-O` forces the legacy SCP/rcp protocol. Legacy SCP expands remote globs and `~` through the remote shell; SFTP mode handles names more predictably but fails on servers without an SFTP subsystem: `scp: Connection closed`, and with `-v`, `subsystem request failed on channel 0` or the connection closing right after auth. Legacy `-O` requires an `scp` binary in the remote user's `PATH`; minimal containers and appliances often lack it (`bash: scp: command not found`, `scp: not found`).
- **`sftp`** needs `Subsystem sftp ...` in `sshd_config` (commonly `internal-sftp` or `/usr/lib/openssh/sftp-server`). Missing or blocked subsystem gives `subsystem request failed on channel 0` / `sftp: connection closed`. If the binary exists but the subsystem line does not, `sftp -s /usr/lib/openssh/sftp-server user@host` runs it directly (still subject to `ForceCommand`, chroot, and shell restrictions).
- **`rsync` over SSH** requires the `rsync` binary on **both** ends. Missing remotely gives `rsync: command not found` (exit 127 inside SSH, local `rsync error: ... (code 255)`). `--rsync-path=/usr/bin/rsync` fixes a non-standard `PATH`; `--rsync-path="sudo rsync"` runs remote rsync as root (requires passwordless sudo or an interactive tty; prefer staging directories or proper ownership).
- **`tar` over SSH** needs only `tar` on both ends and works when rsync and SFTP are unavailable. It has no incremental sync or deletion semantics.

### rsync trailing-slash semantics

```sh
rsync -av src/ user@host:/dest/    # copies the CONTENTS of src into /dest/
rsync -av src  user@host:/dest/    # creates /dest/src/...
```
A trailing slash on the destination does not change the meaning. The classic disaster is an empty or wrong source with `--delete`: `rsync -av --delete empty/ /prod/` wipes `/prod`. Guard scripts with `test -d "$SRC"` and a dry run.

### scp and sftp semantics

- `scp -r dir host:/tmp/` creates `/tmp/dir` when `/tmp` exists. `scp -r dir host:/tmp/new` creates `/tmp/new` (renamed) when `new` does not exist, or `/tmp/new/dir` when it does. Test with one small directory before moving large trees.
- `scp -r` follows symbolic links; `sftp -r` does not follow symlinks; `rsync -a` preserves symlinks (`-L` dereferences them).
- `scp` does not create missing parent directories (`scp: realpath ... No such file or directory` or `No such file or directory`); create them first.
- Without `-p`, `scp` does not preserve source modification times and mode bits; `scp -p` preserves times and modes (not ownership). `rsync -a` is `-rlptgoD`: recursive, symlinks, permissions, times, group, owner (owner only when running as root), devices/specials. As non-root, `rsync -a` to a foreign-owned tree can end with `chown failed`/`failed to set times` and exit code 23; add `--no-o --no-g`, use `--chown=user:group` as root, or sync to a directory you own.
- Port flags differ: `ssh -p 2222`, `scp -P 2222`, `sftp -P 2222`, `rsync -e "ssh -p 2222"`. In `scp`/`sftp`, lowercase `-p` means preserve. Every tool reads `~/.ssh/config`, so a `Host` alias is less error-prone: `scp file app1:/srv/app/`.
- Remote paths are interpreted by the remote side. Quote paths with spaces, use `--` before names starting with `-`, and remember that legacy `scp -O` expands wildcards remotely through the shell.

### Common error messages

- `scp: Connection closed` / `subsystem request failed on channel 0` — SFTP subsystem missing or blocked. Use `scp -O`, fix `Subsystem sftp internal-sftp` in the server's `sshd_config`, or use `sftp -s`.
- `scp: /path: Permission denied` — you cannot write the destination directory or read the source; check `ls -ld` on the destination and every parent directory, and the remote user's identity.
- `scp: dest open "/path": Failure` — disk full, quota exceeded, read-only filesystem, immutable file, or permission on an existing file.
- `scp: realpath "/path": No such file or directory` — the destination parent directory does not exist.
- `rsync: [Receiver] mkdir failed: Permission denied` or `rsync: failed to set times ... Operation not permitted` — destination ownership/permissions; use a writable target, `--omit-dir-times`, or `--rsync-path="sudo rsync"`.
- `rsync error: some files/attrs were not transferred (see previous errors) (code 23)` — partial transfer with errors (permissions, vanished files, I/O); read the per-file errors above it. Code `24` means source files vanished during transfer (often benign on live directories); code `255` is an SSH/connection failure; code `25` means `--max-delete` stopped deletions; code `30` is a timeout. `0` is success.
- `connection unexpectedly closed` / `lost connection` — network drop or server timeout; resume with rsync or `sftp reget`, and add keepalives.

### Performance and filename handling

- Many small files: per-file overhead dominates; `tar` over SSH or `rsync` with a single connection is faster than individual `scp` calls. Large files over high-latency links: rsync with `--partial --append-verify` resumes; `scp` cannot resume.
- Compression (`scp -C`, `sftp -C`, `rsync -z`) helps slow WAN links and wastes CPU on fast LANs. `tar -I 'zstd -3'` is faster than gzip if `zstd` exists on both ends.
- Bandwidth limits: `scp -l 2000` and `sftp -l 2000` are in Kbit/s; `rsync --bwlimit=2000` is in KiB/s by default (suffixes such as `2m` are accepted).
- rsync 3.2.4+ offers `--secluded-args` (`-s`) to send filenames and options over the protocol instead of the remote shell, avoiding shell-injection and quoting issues; quote remote paths regardless.
- `scp -T` disables strict filename checking when receiving from a server; it trusts the server to send only requested names, so use only when wildcard mismatches force it.

## Solutions

### Safe default

Choose the tool for the job:

- One-off file or small directory: `scp -r ./build app1:/srv/app/` (add `-P 2222`, `-i ~/.ssh/id_ed25519_app`, `-p` to preserve times/modes, `-C` on slow links).
- Interactive browsing or batch transfers: `sftp app1`.
- Directory sync, backups, large or resumable transfers: `rsync -avh --progress src/ app1:/srv/app/`.

**sftp basics and batch mode**

```sh
sftp app1
# sftp> cd /srv/app
# sftp> lcd ~/build
# sftp> put build.tar.gz
# sftp> ls -l
# sftp> get -r logs
# sftp> df -h
# sftp> bye
```
```sh
sftp -b - app1 <<'EOF'
cd /srv/app
put build.tar.gz
ls -l build.tar.gz
EOF
```
Batch mode aborts on the first failing command (`get`, `put`, `cd`, `ls`, `mkdir`, `rm`, `chmod`, ...); prefix a command with `-` to ignore its failure (for example `-rm /tmp/old*`), and `@` to suppress command echo. Use `-r` for recursive transfers, `-a` to continue interrupted transfers, `-P` for port, `-i` for identity, `-J` for jump hosts.

**rsync safe workflow**

```sh
# 1. Preview: no writes, shows what would change and delete.
rsync -avhn --itemize-changes src/ app1:/srv/app/

# 2. Apply without deleting anything.
rsync -avh --progress src/ app1:/srv/app/

# 3. Deletions only after reading the preview, with a safety net.
rsync -avhn --delete --itemize-changes src/ app1:/srv/app/
rsync -avh --delete --max-delete=100 \
  --backup --backup-dir="/srv/app-backup-$(date +%F-%H%M)" \
  src/ app1:/srv/app/
```

Useful options: `--exclude='.git/' --exclude='node_modules/'` or `--exclude-from=FILE`; `-e "ssh -p 2222 -i ~/.ssh/id_ed25519_app"`; `--rsync-path="sudo rsync"`; `--numeric-ids` to copy numeric uid/gid without name lookup; `-H` hard links, `-A` ACLs, `-X` xattrs when both ends and the filesystem support them; `--chown=deploy:deploy` when syncing as root; `-c` to compare checksums instead of mtime/size; `--update` to skip files newer on the receiver; `--ignore-existing` to never overwrite.

**Resume and verify large transfers**

```sh
rsync -avhP --append-verify src/ app1:/srv/app/
# or keep partial files in a separate directory:
rsync -avh --partial --partial-dir=.rsync-partial src/ app1:/srv/app/
```
After transfer, compare checksums: `sha256sum file` locally and `ssh app1 'sha256sum /srv/app/file'`; or re-run the dry-run and expect no transfer lines. `sftp reget`/`reput` can resume interactively, but verify content afterwards; `scp` has no resume.

**Fallback when the remote lacks rsync or SFTP**

```sh
tar -C ./dir -czf - . | ssh app1 'mkdir -p /srv/app && tar -C /srv/app -xzf -'
```
This preserves relative paths, modes, and symlinks, needs only `tar`, and has no incremental or delete features. For root-owned files, extract as root via `ssh app1 'sudo tar -C /srv/app -xzf -'` (sudo must read stdin, which works for tar) or extract to a staging directory and move with sudo.

**Windows and macOS notes**

- Windows: `scp` and `sftp` are built into OpenSSH; use forward-slash paths like `C:/Users/you/file.txt` and quote paths with spaces. `rsync` is not built in; use WSL, a package manager, or tar over SSH.
- macOS: ships `scp`/`sftp` and an older `rsync` or `openrsync`; flags such as `--info=progress2` may be missing. Use `--progress` or install GNU rsync through Homebrew if you need modern options.

### Alternatives and trade-offs

- **`scp -O`:** legacy protocol for servers with no SFTP subsystem (older appliances, restricted shells). It still needs a remote `scp` binary and reintroduces remote shell wildcard/`~` behavior; fix the SFTP subsystem when you can.
- **`sftp -s /usr/lib/openssh/sftp-server`:** bypasses a missing `Subsystem` line when the server binary exists; does not bypass `ForceCommand`, chroot, or `PermitTTY` restrictions.
- **`rsync --rsync-path="sudo rsync"`:** sync into root-owned trees. Needs passwordless sudo for the remote user; consider a dedicated deploy user with group ownership instead.
- **`scp -3` versus `-R`:** `-3` (default) copies between two remote hosts through your machine; `-R` asks the origin host to run `scp` directly to the destination, which requires the origin to authenticate to the destination and is harder to control.
- **`rsync` daemon mode (`host::module` / `rsync://`):** no SSH encryption; requires daemon configuration and auth. Avoid exposing it to untrusted networks.
- **`sshfs`:** mount a remote directory locally for editing; convenient, but unreliable for bulk sync and hangs on network loss. Unmount with `fusermount -u` (Linux) or `umount` (macOS).
- **Versioned backups (`restic`, `borg`, `rclone`, snapshots):** better than `rsync --delete` when you need history; rsync is a mirror, not a backup. Pair rsync with `--backup --backup-dir` or filesystem snapshots.
- **Parallel transfers:** split many independent files across `xargs -P` or a parallel tool with separate `scp`/`rsync` calls; for one large directory over high latency, tar over SSH with `zstd` or `rsync` is usually better than many small streams.
- **`--remove-source-files`:** turns rsync into a verified move only after each file completes; still not atomic and not a substitute for a backup. Check exit code and checksums first.

## Verify the fix

```sh
sha256sum file.tar.gz
ssh app1 'sha256sum /srv/app/file.tar.gz'          # checksums must match
rsync -avhn --itemize-changes src/ app1:/srv/app/  # expect no transfer lines
ssh app1 'stat -c "%a %U:%G %n" /srv/app/file.tar.gz'
echo "exit=$?"                                     # rsync exit 0 = success
```
Interpret rsync exit codes: `0` success; `23` partial transfer with errors (read the errors); `24` vanished source files during transfer (often benign on live trees); `25` stopped by `--max-delete`; `30` timeout; `255` SSH failure. For a directory tree, `diff -r` against a local copy or a dry-run with no output confirms parity. `scp -v` and `sftp -v` should complete with exit 0 and no `subsystem request failed`.

## Rollback and aftercare

- Restore files overwritten or deleted by rsync from `--backup-dir` (copy them back with rsync or scp), a filesystem snapshot, or a backup. Without a backup, stop writes to the filesystem and use snapshot/recovery tooling; running more syncs only makes it worse.
- **DANGER:** `--remove-source-files` cannot be undone. Keep the source until checksums and exit code confirm the copy, and never use it with `--delete` on the same tree.
- Clean partial files only after confirming the transfer will be retried: remove `.rsync-partial` or a truncated `scp` target after checking sizes and checksums.
- Scripts: use `set -euo pipefail`, wrap rsync in `flock` to prevent overlapping runs, gate `--delete` behind a dry-run check and a non-empty source check (`test -d "$SRC" && [ -n "$(ls -A "$SRC")" ]`), log exit codes, and alert on `23`/`255`.
- Test restores from your backups regularly; a mirror that has never been restored is not a backup.

## Common mistakes

- Running `rsync --delete` without a dry run, backup, or `--max-delete`, especially with a wrong or empty source path.
- Mixing up trailing slashes: `rsync src/ dest/` copies contents; `rsync src dest/` creates `dest/src`.
- Confusing `scp -P` (port) with `scp -p` (preserve), or using `-p` with `rsync -e ssh` instead of `-e "ssh -p 2222"`.
- Running `rsync` without `-a` and losing permissions, symlinks, and timestamps.
- Expecting non-root rsync to preserve ownership; it cannot `chown`, and exits 23 when it tries.
- Using `--append` without `--append-verify` on files that may differ, producing corrupt resumes.
- Using `scp` for huge or interrupted transfers; it cannot resume. Use rsync or sftp `reget`.
- Forgetting rsync must exist on the remote (`rsync: command not found`); install it or use tar over SSH.
- Running `--remove-source-files` before verifying the copy.
- Leaving passwords or `sshpass` in shell history or scripts instead of using keys.
- Assuming `scp -r` and `rsync -a` treat symlinks the same; scp follows them, rsync preserves them.
- Failing to quote remote paths containing spaces or starting with `-`.

## Official documentation

- [OpenSSH ssh](https://man.openbsd.org/ssh) — client options, config files and escape sequences.
- [OpenSSH ssh_config](https://man.openbsd.org/ssh_config) — client configuration keywords and precedence.
- [OpenSSH sshd_config](https://man.openbsd.org/sshd_config) — server configuration and hardening options.

## Related pages

- [SSH Keys, Permissions, and ssh-agent](./ssh-keys-and-agent.md)
- [SSH Client Config Patterns, Keepalive, and Multiplexing](./ssh-config-patterns.md)
- [ProxyJump, Bastions, and Agent Forwarding Safety](./proxyjump-and-bastions.md)
- [Debugging SSH Connections with -vvv](./connection-debugging.md)
- [sshd Server Configuration and Hardening](./sshd-server-hardening.md)

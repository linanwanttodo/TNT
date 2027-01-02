---
title: Files, Permissions, ACLs, and Ownership
domain: linux
tags: [permissions, chmod, chown, acl, setfacl, getfacl, umask, ownership, setuid, sticky-bit]
symptoms:
  - "Permission denied"
  - "EACCES: permission denied, open '/path'"
  - "bash: ./script.sh: Permission denied"
  - "Operation not permitted"
  - "Permission denied even as root (AppArmor, SELinux, or immutable file)"
  - "New files get the wrong group or mode (umask)"
  - "ACL entries seem ignored or disappear after chmod"
risk: medium
---

# Files, Permissions, ACLs, and Ownership

## When to use

Use this page when a user, script, or service cannot read, write, or execute a file, when new files get the wrong group or mode, or when you need a shared directory without opening it to every local account. It covers mode bits, ownership, POSIX ACLs, umask, special bits, mount options, and Linux security modules, and leads to a least-privilege fix that survives restarts and package updates.

## 30-second triage

1. Identify the acting user and inspect every path component:
   ```sh
   id
   namei -l /srv/app/data/config.yml
   stat -c '%A %a %U:%G %n' /srv/app/data/config.yml
   getfacl -p /srv/app/data/config.yml 2>/dev/null
   ```
   Expected: `namei -l` prints one line per directory plus the file. The first component where the acting user (or one of its groups) lacks `x` on a directory, or the needed `r`/`w`/`x` on the file, is the failure point.

2. Test as the real account; services rarely run as you:
   ```sh
   sudo -u www-data test -r /srv/app/data/config.yml && echo readable || echo blocked
   sudo -u www-data test -x /srv/app/data && echo traversable || echo blocked
   ```
   `blocked` confirms a DAC/ACL problem. Find the process account with `ps -o user,group,pid,cmd -p <pid>` or `systemctl show -p User,Group <unit>`.

3. Rule out mount options and an LSM denial:
   ```sh
   findmnt -no TARGET,FSTYPE,OPTIONS -T /srv/app/data
   sudo dmesg -T | grep -iE 'apparmor|selinux|denied' | tail -10
   ```
   `ro` means read-only filesystem (`EROFS`); `noexec` blocks executing files even with `+x`. `apparmor="DENIED"` or an SELinux `avc: denied` means DAC is fine and the security module is blocking you.

4. Decision: fix path traversal or ownership first (most cases), then ACL/mask, then mount options, then LSM policy. Do not change mode bits before you know which layer fails.

## Stop the bleeding

- Never "fix" a permission error with `chmod -R 777` or `chown -R` on a system path. **DANGER** Recursive world-writable changes expose data to every local user and can break SSH keys, setuid binaries, and services; a recursive `chown` on `/`, `/usr`, `/etc`, or a home directory can make the host unbootable.
- Record state before changing anything so rollback is exact:
  ```sh
  stat -c '%A %a %U:%G %n' /path > /tmp/perm-before.txt
  namei -l /path >> /tmp/perm-before.txt
  getfacl -R -p /srv/share > /tmp/share-acl-before.txt 2>/dev/null
  ```
- If a recursive `chmod`/`chown` is already running and must stop, Ctrl-C leaves a partially changed tree. Note the exact command and target and repair from package checksums or backups, not another blind recursive command.
- If a package-owned file broke after a permission change, compare against the package database:
  ```sh
  sudo dpkg -V openssh-server    # Debian/Ubuntu: lists files whose checksum/mode differs
  sudo rpm -V openssh-server     # RHEL/Fedora
  ```
  Reinstall the package (`sudo apt install --reinstall openssh-server`) if many files changed.

## Root cause and investigation

### Path traversal: directories need `x`

A directory needs `x` to traverse, `r` to list names, and `w` plus `x` to create or remove entries. A `644` file is unreachable if a parent directory is `700` owned by someone else:

```text
$ namei -l /srv/app/data/config.yml
f: /srv/app/data/config.yml
drwxr-xr-x root root /
drwxr-xr-x root root srv
drwxr-x--- app  app  app
drwxr-x--- app  app  data
-rw-r----- app  app  config.yml
```

Any user outside group `app` cannot traverse `/srv/app` or read the file. `namei -l` also resolves symlinks; use `ls -l` to see link targets.

### Wrong owner versus the process user

```sh
ps -eo user,group,pid,cmd | grep '[m]yapp'
systemctl show -p User,Group,ExecStart myapp.service
sudo -u myapp test -r /srv/app/data/config.yml && echo ok
```

Common causes: a unit without `User=` runs as root while files belong to the deploy user; a deploy script runs as root and creates root-owned files in a directory the app must write; a home directory is `750` so another service user cannot reach a file inside it. On NFS, root is often squashed to `nobody` (`root_squash`), so files created by a root client appear owned by `nobody` on the server.

### Mode bits and special bits

Read the octal mode with `stat -c '%a'`. Per class (user, group, other): `r=4`, `w=2`, `x=1`. The leading digit encodes special bits: `4` setuid, `2` setgid, `1` sticky.

- Regular files: `644` (owner write, others read), `600` for secrets, scripts `755` or `750`.
- Directories: `755` public, `750` group-only, `700` private, shared writable `2775` (setgid) or `2770`.
- Setgid on a directory (`chmod g+s dir`, mode `2775`): new files and subdirectories inherit the directory's group, the standard way to keep one group on a shared tree.
- Sticky bit (`chmod +t dir`, mode `1777`, as on `/tmp`): only a file's owner, the directory owner, or root may delete entries.
- Setuid/setgid on executables (`4755`, `2755`) runs the binary with the owner's/group's privileges. Never add these to scripts or shells; audit with `find / -xdev -perm -4000 -type f 2>/dev/null`.

### ACLs and the mask

POSIX ACLs grant per-user or per-group permissions without changing ownership. `getfacl -p file` shows entries plus a `mask` that caps all named users, named groups, and the owning group:

```text
$ getfacl -p /srv/share/report.csv
# file: /srv/share/report.csv
# owner: deploy
# group: devs
user::rw-
user:alice:rw-
group::r--
mask::rw-
other::---
```

`alice` is effective only up to the mask; `#effective:r--` beside an entry means the mask limits it. Directories can carry default ACLs inherited by new entries:

```sh
sudo setfacl -m u:alice:rw /srv/share/report.csv   # named user
sudo setfacl -d -m g:devs:rwX /srv/share           # default ACL for new entries
sudo setfacl -m m::rwx /srv/share/report.csv       # raise the mask explicitly
sudo setfacl -b /srv/share/report.csv              # remove all ACL entries
```

A plain `chmod` rewrites the ACL mask (and `chmod -R` does so recursively), which is why ACLs seem to "disappear" after someone runs `chmod 644`. Back up and restore ACLs with `getfacl -R > acl.txt` and `setfacl --restore=acl.txt`; copy tools need `tar --acls` or `rsync -A` to preserve them.

### umask

`umask` decides which bits are removed from new files and directories; `umask -S` shows symbolic form (for example, `umask` `0002` prints `u=rwx,g=rwx,o=rx`). `0022` gives files `644` and directories `755`; `0002` gives `664`/`775` (common for a private group); `0077` gives `600`/`700`.

It is set in `/etc/profile`, `~/.bashrc`, `~/.profile`, `~/.zshrc`, PAM `pam_umask` with `/etc/login.defs` (`UMASK`), and systemd units (`UMask=` in `[Service]`). A running process's mask is in `/proc/<pid>/status` as `Umask:`. For services, set `UMask=0027` in a drop-in rather than relying on a login shell; for one-off commands use `install -d -m 0750 -o user -g group /path` or `mkdir -m 0750`.

### Read-only and noexec mounts

```sh
findmnt -no TARGET,FSTYPE,OPTIONS -T /srv/app/data
```

`ro` means writes fail with `EROFS` ("Read-only file system"), not `EACCES`; see [disk-space-inodes-mounts.md](./disk-space-inodes-mounts.md). `noexec` makes executing a binary or script fail with "Permission denied" even when the file is `755`; copy it to an exec-capable filesystem, or remount with `exec` as root after understanding why the mount was hardened.

### LSM denials, immutable files, and capabilities

- AppArmor (default on Ubuntu): `sudo aa-status`, `journalctl -k -g apparmor | tail`, `sudo dmesg -T | grep -i apparmor`. Denials look like `apparmor="DENIED" operation="open" ... profile="..." name="/path"`. Fix the profile under `/etc/apparmor.d/` (local additions belong in `/etc/apparmor.d/local/`) and reload with `sudo apparmor_parser -r /etc/apparmor.d/<profile>`; `sudo aa-complain <profile>` is a temporary diagnostic mode (weaker protection; revert with `aa-enforce`).
- SELinux (RHEL/Fedora): `getenforce`, `sudo ausearch -m avc -ts recent`, `ls -Z /path`, `sudo restorecon -Rv /path`.
- Immutable/append-only files: `lsattr /path` shows `i`; even root gets "Operation not permitted" until `sudo chattr -i /path`.
- Capabilities (common for binding low ports): `getcap -r /usr/local/bin /usr/bin 2>/dev/null`; set with `sudo setcap cap_net_bind_service=+ep /usr/local/bin/app`. Prefer a systemd unit with `AmbientCapabilities=cap_net_bind_service`.
- NFS root squash and read-only exports: check `findmnt -t nfs,nfs4` and the server's `/etc/exports`; `chown` as root over NFS may fail or map to `nobody` (use `no_root_squash` only on trusted networks, or chown on the server).

### Script execution errors

| Message | Usual cause | Fix |
| --- | --- | --- |
| `bash: ./script.sh: Permission denied` | No execute bit, `noexec` mount, or parent dir not traversable | `chmod u+x script.sh`; check `findmnt -T .`; fix dir `x` |
| `bash: ./script.sh: /bin/bash^M: bad interpreter: No such file or directory` | Windows CRLF line endings in the shebang | `sed -i 's/\r$//' script.sh` |
| `bash: ./tool: No such file or directory` while `ls` shows the file | Missing ELF interpreter (wrong architecture, musl/glibc mismatch, missing 32-bit libs) | `file ./tool`, `ldd ./tool`; install the loader or use a matching build |

## Solutions

### Safe default

1. Fix the specific failing component, starting from the top of the path, with the smallest change:
   ```sh
   sudo chmod o+x /srv /srv/app                 # only if traversal is genuinely needed
   sudo chown myapp:myapp /srv/app/data/config.yml
   sudo chmod 640 /srv/app/data/config.yml
   ```
   Test as the service user after each change with `sudo -u myapp test -r ...`. For a script that must be executable by a group: `sudo chown deploy:devs /usr/local/bin/deploy.sh && sudo chmod 750 /usr/local/bin/deploy.sh`. Never use setuid on scripts; Linux ignores the bit on shebang scripts, and setuid binaries are a security risk.

2. For a shared team directory, use one group plus setgid and default ACLs:
   ```sh
   sudo groupadd devs                             # if it does not exist
   sudo usermod -aG devs alice                    # alice must re-login
   sudo chown -R deploy:devs /srv/share
   sudo find /srv/share -type d -exec chmod 2770 {} +
   sudo find /srv/share -type f -exec chmod 660 {} +
   sudo setfacl -d -m g:devs:rwX /srv/share       # new entries inherit group access
   ```
   Expected: `ls -ld /srv/share` shows `drwxrws---` (the `s` is setgid); new files show group `devs`.

3. Grant one extra user access to a file or tree with an ACL instead of changing groups:
   ```sh
   sudo setfacl -m u:alice:rw /srv/app/data/config.yml
   sudo setfacl -m u:alice:rwx /srv/app/logs
   getfacl -p /srv/app/data/config.yml
   ```
   Expected: `user:alice:rw-` and a mask that includes `rw`.

4. Fix creation defaults for a service: `sudo systemctl edit myapp.service`, add:
   ```ini
   [Service]
   UMask=0027
   ```
   Then `sudo systemctl restart myapp.service` and confirm new files are `640`/`750`.

### Alternatives and trade-offs

- **ACL vs. shared group.** ACLs are precise per user and need no re-login, but every `chmod` rewrites the mask, and backups/copies must preserve ACLs (`tar --acls`, `rsync -A`). A shared group with setgid is simpler and more portable but requires re-login after group changes.
- **`chmod -R g+rwX` vs. separate file/dir modes.** Capital `X` adds execute only for directories and already-executable files, avoiding executable regular files. Review the target before running recursively; on large trees use separate `find ... -type d` and `-type f` passes.
- **File capabilities vs. root or a reverse proxy.** Capabilities let a binary bind port 80/443 without root, but are lost when the file is replaced. A reverse proxy or systemd socket activation avoids granting capabilities altogether.
- **`setfacl` vs. bind mount / symlink.** Symlinks do not change permissions; the target's permissions and parent traversal apply. Bind mounts can expose a directory with different mount options (`ro`, `noexec`) without copying.
- **macOS/Windows differences.** macOS uses `chmod +a` / `ls -le` for ACLs rather than `setfacl`; `umask` works the same. Windows uses NTFS ACLs (`icacls`); WSL follows Linux rules on the Linux filesystem but Windows ACLs on `/mnt/c`.

## Verify the fix

```sh
sudo -u myapp test -r /srv/app/data/config.yml && echo "read ok"
sudo -u myapp touch /srv/app/data/.perm-probe && rm /srv/app/data/.perm-probe && echo "dir write ok"
namei -l /srv/app/data/config.yml
stat -c '%A %a %U:%G %n' /srv/app/data/config.yml
getfacl -p /srv/app/data/config.yml
```

Passing means every `test` prints its `ok` line, `namei -l` shows `x` for the acting user on each directory and `r`/`w` on the file, and `getfacl` shows the intended entries with no `#effective:` restriction. Restart the service (`sudo systemctl restart myapp`) and confirm it is `active (running)` and writes to the path. For AppArmor, `sudo aa-status` should show the profile in enforce mode and `sudo journalctl -k --since "5 min ago" -g apparmor` should show no new `DENIED` lines. For package files, `sudo dpkg -V <pkg>` should print nothing.

## Rollback and aftercare

- Restore a saved mode/owner exactly, then restore ACLs:
  ```sh
  sudo chown olduser:oldgroup /path && sudo chmod 0640 /path
  sudo setfacl --restore=/tmp/share-acl-before.txt   # expects getfacl -R output
  ```
- For files under `/usr`, `/etc`, or `/var/lib` owned by a package, reinstall rather than hand-repair: `sudo apt install --reinstall <pkg>` (Debian/Ubuntu) or `sudo dnf reinstall <pkg>` (RHEL/Fedora). For a modified config file, compare with the package default and merge manually.
- Undo a systemd `UMask=` drop-in with `sudo systemctl edit myapp.service` (remove the lines) or delete the override file, then `sudo systemctl daemon-reload && sudo systemctl restart myapp`.
- Undo an ACL change with `sudo setfacl -b /path` (extended entries) or `sudo setfacl -k /path` (default ACLs on a directory), or restore the saved ACL file.
- Aftercare: put shared-directory conventions (group, setgid, default ACL, umask) in provisioning scripts and audit periodically with `find / -xdev -type f -perm -4000 2>/dev/null` (setuid) and `find /srv /home -xdev -type f -perm -0002 2>/dev/null` (world-writable). Both scans are read-only but can be slow; redirect to a file and review before acting.

## Common mistakes

- Running `chmod -R 777` or `chown -R` on `/`, `/etc`, `/usr`, or a home directory to silence one error (world-writable files are a local privilege-escalation path; fix the service user/group instead), or fixing the file but not the parent directory's missing `x` bit (`namei -l` shows it immediately).
- Testing as your own user or with `sudo` instead of the service account (root bypasses DAC checks and hides the real failure), or running `chmod` after `setfacl` and losing named ACL write access because the mask was rewritten.
- Expecting existing sessions and services to pick up new group membership after `usermod -aG` (a re-login or service restart is required), or setting setgid on a directory whose group lacks write permission / expecting setgid to work on shebang scripts (Linux ignores it).
- Ignoring `noexec`/`ro` mount options, AppArmor/SELinux denials, `chattr +i`, or NFS root squash; or treating a CRLF or missing-interpreter script as a permissions problem and running `chmod 777` on it.

## Official documentation

- [Linux man-pages](https://www.kernel.org/doc/man-pages/) — official manual pages for system calls, files and tools.
- [Linux kernel documentation](https://docs.kernel.org/) — kernel, cgroup, memory and filesystem reference.
- [systemd documentation](https://systemd.io/) — official systemd units, journal and service documentation.

## Related pages

- [Shell Startup, PATH, Environment, Users, and sudo](./shell-path-env-sudo.md)
- [Processes, Signals, Jobs, and Open Ports](./processes-signals-ports.md)
- [Disk Space, Inodes, Mounts, and fstab](./disk-space-inodes-mounts.md)
- [systemd Services, journald, and Log Locations](./systemd-services-journal.md)

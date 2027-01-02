---
title: Shell Startup, PATH, Environment, Users, and sudo
domain: linux
tags: [shell, bash, zsh, path, environment, rc-files, sudo, sudo-rs, users, groups, sudoers, command-not-found]
symptoms:
  - "command not found"
  - "bash: foo: command not found"
  - "zsh: command not found: foo"
  - "sudo: foo: command not found"
  - "bad interpreter: No such file or directory"
  - "sudo: A terminal is required to authenticate"
  - "sudo: interactive authentication is required"
  - "sudo: I'm sorry ... I'm afraid I can't do that"
  - "user is not in the sudoers file"
  - "Environment variable works in my terminal but not in cron or systemd"
risk: high
---

# Shell Startup, PATH, Environment, Users, and sudo

## When to use

Use this page when a command is "not found" for one user, shell, `sudo`, cron, or service but exists elsewhere; when environment variables or `PATH` entries do not apply where expected; when a script fails with "bad interpreter"; or when you need to add users, grant `sudo`, and edit sudoers without locking yourself out. It covers bash and zsh startup files, system-wide environment sources, users and groups, and the differences between classic `sudo` and `sudo-rs` (default on Ubuntu 25.10+ and 26.04 LTS).

## 30-second triage

1. Find out what the shell resolves and from where: `type -a foo`, `command -v foo`, `echo "$PATH" | tr ':' '\n'`. `type -a` lists every match in order (alias, function, builtin, then PATH binaries); `command -v` prints the path that would run, or nothing and exits non-zero. The first PATH match wins.

2. Identify the shell type and startup files:
   ```sh
   echo "$0"; echo "$SHELL"; shopt -q login_shell && echo login || echo non-login   # bash
   ls -la ~/.bashrc ~/.bash_profile ~/.profile ~/.zshrc ~/.zshenv ~/.zprofile ~/.zlogin 2>/dev/null
   ```
   For zsh use `[[ -o login ]] && echo login || echo non-login`. Interactive non-login bash reads `~/.bashrc`; login bash reads `~/.profile` (or `~/.bash_profile`); zsh reads `~/.zshenv` always and `~/.zshrc` only when interactive. Cron and systemd scripts read none of these.

3. For sudo problems, check the active implementation and the user's rights: `sudo --version | head -1`, `id`, `sudo -l`. Expected: `sudo-rs 0.2.x ...` on Ubuntu 25.10+/26.04 or `Sudo version 1.9.x` on classic sudo. `id` shows groups such as `sudo` (Ubuntu/Debian) or `wheel` (RHEL/Fedora). As administrator, inspect another account with `sudo -l -U alice`.

4. Decision: binary exists but not in PATH -> PATH/rc placement; `sudo` only fails -> `secure_path` or sudoers; env var missing in cron/systemd -> wrong environment source; auth denied -> group/sudoers; script error -> shebang/CRLF/permissions.

## Stop the bleeding

- Keep an existing root shell open (`sudo -i` in a second terminal or console) while editing sudoers or sudo-related config. If sudo breaks, `su -` (root password) or booting into recovery mode and running `mount -o remount,rw /` lets you fix it. Test every change with `visudo -c` before closing that shell.
- Never edit `/etc/sudoers` with a normal editor, `echo >>`, or `sed -i`; a syntax error disables sudo for everyone. Always use `visudo` or `visudo -f /etc/sudoers.d/<file>`. **DANGER** `chmod 777 /etc/sudoers`, `chmod +s /bin/bash`, or a broad `NOPASSWD: ALL` rule are privilege-escalation paths; do not use them as shortcuts.
- If a `PATH`/rc edit breaks your shell, start a clean one without startup files and repair the file:
  ```sh
  env -i HOME="$HOME" TERM="$TERM" PATH=/usr/bin:/bin bash --noprofile --norc
  ```
  For zsh: `zsh -f`. Restore the backup or remove the bad line, then `exec bash -l` or open a new terminal.
- A script failing with `bad interpreter` or CRLF: back it up first, then strip carriage returns:
  ```sh
  cp script.sh script.sh.bak
  file script.sh                 # look for "with CRLF line terminators"
  sed -i 's/\r$//' script.sh
  ```
- Do not use `sudo -E` to "pass everything through" (unsupported in sudo-rs, and preserving `LD_PRELOAD`/`PATH` as root is dangerous). Preserve only named variables or pass them explicitly.

## Root cause and investigation

### Shell startup file order

| Shell mode | bash | zsh |
| --- | --- | --- |
| Login (SSH login, `bash -l`, `su -`) | `/etc/profile` -> first of `~/.bash_profile`, `~/.bash_login`, `~/.profile` | `/etc/zshenv` -> `~/.zshenv` -> `/etc/zprofile` -> `~/.zprofile` -> `/etc/zshrc` -> `~/.zshrc` -> `/etc/zlogin` -> `~/.zlogin` |
| Interactive non-login (new terminal tab, `bash`) | `/etc/bash.bashrc` (Debian/Ubuntu) -> `~/.bashrc` | `/etc/zshenv` -> `~/.zshenv` -> `/etc/zshrc` -> `~/.zshrc` |
| Non-interactive (scripts, `ssh host cmd`, cron, systemd) | `$BASH_ENV` only, if set; no rc files | `/etc/zshenv` -> `~/.zshenv` only |
| Logout | `~/.bash_logout` | `~/.zlogout` |

Ubuntu's default `~/.profile` sources `~/.bashrc` when running bash interactively, which is why new terminals see `~/.bashrc` settings while non-interactive SSH commands do not. Ubuntu's default `~/.bashrc` starts with an interactive guard (`case $- in *i*) ;; *) return;; esac`), so `source ~/.bashrc` in a script does nothing.

System-wide sources:

- `/etc/profile` and `/etc/profile.d/*.sh`: login shells (bash/sh/zsh).
- `/etc/environment`: simple `KEY=value` lines read by PAM (`pam_env`) for login sessions and display managers; no shell expansion, no `export`.
- `/etc/bash.bashrc`, `/etc/zsh/zshrc`: interactive shells.
- `~/.config/environment.d/*.conf`: environment for systemd user services and desktop sessions (systemd environment generator), not for plain SSH shell commands.
- `~/.pam_environment`: deprecated in Linux-PAM 1.5.0 and no longer read by OpenSSH on recent Ubuntu releases; move values to `~/.config/environment.d/` or shell rc files.
- systemd services: `Environment=`, `EnvironmentFile=` in the unit; they never read shell rc files.

### PATH mechanics and "command not found"

`PATH` is a colon-separated list searched left to right. An empty entry (`::` or a trailing `:`) means the current directory, which is a security risk; never add `.` to root's PATH. Bash caches command locations in a hash table; after installing a new binary into an existing directory, `hash -r` clears stale entries.

Common causes of `command not found` (exit code 127):

1. **Not installed.** `command -v foo` empty; check packages (`dpkg -S "$(command -v foo)"`, `apt-file search bin/foo`, `dnf provides '*/foo'`, `pacman -Qo /path`).
2. **Installed outside PATH.** Find it with `dpkg -L <pkg> | grep /bin/` or `find /opt /usr/local /home -name foo -type f 2>/dev/null`, then add the directory to the right rc file.
3. **Defined in the wrong rc file.** An `export PATH=...` in `~/.bashrc` is invisible to cron, systemd, non-interactive `ssh host cmd`, and login `sh`. Put system-wide login PATH in `/etc/profile.d/10-local.sh`, user login PATH in `~/.profile`, interactive zsh in `~/.zshrc`, and set PATH explicitly in scripts/services that need it.
4. **Alias or function not loaded.** `type -a foo` shows `alias`/`function`; non-interactive shells do not load aliases from `~/.bashrc`. Use a script in PATH instead.
5. **`sudo: foo: command not found`.** `sudo` resets the environment and searches `secure_path` from `/etc/sudoers` (typically `/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin`), not your `PATH`. Your `~/.local/bin`, `/opt/tool/bin`, or project-local tools are missing there. Use the full path (`sudo /usr/local/bin/foo`), symlink into `/usr/local/bin`, or `sudo env "PATH=$PATH" foo`. **DANGER** Adding user-writable directories to `secure_path` lets a user run arbitrary binaries as root; never do that.
6. **Working directory not in PATH.** `./foo` is required when running a binary from the current directory.

### "No such file or directory" / "bad interpreter" for scripts

- `bash: ./script.sh: /bin/bash^M: bad interpreter: No such file or directory`: CRLF line endings. Verify with `file script.sh` (`with CRLF line terminators`) or `head -1 script.sh | od -c`; fix with `sed -i 's/\r$//' script.sh`.
- `bash: ./tool: No such file or directory` although the file exists: the ELF interpreter named in the binary is missing (wrong architecture, glibc binary on musl/Alpine, 32-bit binary without 32-bit loader). Check `file ./tool` and `ldd ./tool` (`not found` lines).
- Shebang interpreter path does not exist (`#!/bin/bash` on a system where bash is elsewhere, or a typo): fix the first line; `#!/usr/bin/env bash` finds bash via PATH.
- `Permission denied`: missing execute bit, `noexec` mount, or parent directory traversal; see [files-permissions-acl.md](./files-permissions-acl.md).

### Environment variables not visible where expected

- **Not exported:** `FOO=bar` sets a shell variable; child processes see it only after `export FOO` (or `FOO=bar command`). Check with `env | grep '^FOO='` (exported) vs `set | grep '^FOO='` (all shell variables).
- **Wrong file for the context:** `~/.bashrc` is not read by non-interactive shells; `~/.zshenv` is read by all zsh invocations; systemd/cron do not read shell files at all.
- **Stripped by sudo:** `env_reset` is always on in sudo-rs and default in classic sudo. Use `sudo --preserve-env=FOO` (and allow it via `env_keep` if restricted), `sudo env FOO="$FOO" cmd`, or configure the variable in the service/unit.
- **systemd services:** add `Environment=FOO=bar` or `EnvironmentFile=/etc/myapp/env` to the unit; `EnvironmentFile` does not perform shell expansion.
- **cron:** minimal environment; set variables at the top of the crontab or use absolute paths (see [packages-cron-timers.md](./packages-cron-timers.md)).

### Users, groups, and group membership

- Inspect accounts: `id alice`, `getent passwd alice` (`name:x:uid:gid:gecos:home:shell`), `getent group sudo`, `passwd -S alice` (`P` usable password, `L` locked, `NP` no password), `chage -l alice` (expiry), `last alice`, `faillock --user alice`.
- Create accounts: `sudo adduser alice` (Debian/Ubuntu interactive wrapper) or `sudo useradd -m -s /bin/bash alice && sudo passwd alice`. Without `-s /bin/bash`, `useradd` on Ubuntu uses `/bin/sh` (dash), which breaks bashisms such as `[[ ]]`, arrays, and `source`.
- Add to a supplementary group: `sudo usermod -aG sudo alice` (Ubuntu/Debian admin group) or `sudo usermod -aG wheel alice` (RHEL/Fedora/Arch). **Always include `-a`**: `usermod -G group user` replaces all supplementary groups and can strip existing access. Verify with `getent group sudo`.
- Group changes apply to new logins, not existing sessions or already-running services. The user must log out and back in (or start a new session with `su - alice` / `sudo -u alice -i`). For systemd user sessions, a re-login also refreshes the user manager's supplementary groups.
- Primary vs supplementary group: new files get the primary group (shown by `id -gn alice`) unless the directory has setgid. Change primary group with `usermod -g group alice` (rarely needed).
- Locked or expired account: `usermod -L alice` / `passwd -l alice` locks the password; `chage -E 0 alice` expires the account; `usermod -U`/`passwd -u` unlock. A shell of `/usr/sbin/nologin` or `/bin/false` blocks interactive login (`This account is currently not available.`); change with `sudo chsh -s /bin/bash alice` or `usermod -s /bin/bash alice`.
- Do not edit `/etc/passwd`, `/etc/group`, or `/etc/shadow` by hand; use `usermod`, `groupadd`, `gpasswd`, `vipw`/`vigr` if you must. **DANGER** A malformed `/etc/passwd` can prevent all logins.

### sudo vs. sudo-rs

Ubuntu 25.10 and 26.04 LTS ship `sudo-rs` (Rust rewrite) as the default `sudo`/`visudo`; classic sudo remains installable and selectable with `sudo update-alternatives --config sudo`. Check `sudo --version | head -1`.

Key differences that affect troubleshooting:

- **Supported flags** in sudo-rs include `-u`, `-g`, `-i`, `-s`, `-l`, `-v`, `-k`, `-K`, `-n`, `-S`, `-e`, `-D`, `-b`, `-A`, `-U`, `--preserve-env=list`, `--`. There is no `-E`; use `--preserve-env=VAR` or `sudo env VAR=value cmd`. `visudo` (visudo-rs) supports `-c`, `-f`, `-q`, `-s`, `-V`.
- **`env_reset` is always enabled**, `pwfeedback` is on by default, and `visiblepw` is always disabled. Sudoers `Defaults` that conflict are ignored.
- **Stricter command matching:** wildcards are supported only in argument positions as the final argument (for example `/sbin/service ntp *`), not in the middle of arguments (`/bin/rm *.txt` does not behave as in classic sudo). Command-path wildcards like `/sbin/fsck*` match `fsck` and `fsck_exfat`.
- **Sudoers validation:** use `visudo -c -f /etc/sudoers` and `visudo -c -f /etc/sudoers.d/<file>` after any change. Invalid or unsupported lines are reported instead of silently ignored; test with `sudo -l -U <user>`.
- **Error messages:** sudo-rs prints `sudo: I'm sorry <user>. I'm afraid I can't do that.` when no rule matches, `sudo: interactive authentication is required` when `-n` is used and a password is needed, and `sudo: A terminal is required to authenticate` when no TTY is available. Classic sudo prints `user is not in the sudoers file. This incident will be reported.` or `sudo: a terminal is required to read the password`. All mean the same: the user lacks a matching rule, the password could not be read, or the session is not authenticated.
- **Sudoers layout:** `/etc/sudoers` plus `/etc/sudoers.d/*`. Ubuntu grants full admin rights to group `sudo` via `%sudo ALL=(ALL:ALL) ALL`; RHEL/Fedora/Arch use `%wheel ALL=(ALL) ALL`. Drop-in files must be mode `0440`, owned by root, and named without `.` or trailing `~` (files with dots or `~` are ignored by the includedir). Use `sudo visudo -f /etc/sudoers.d/90-deploy` to create them safely.
- **Sessions and timestamps:** `sudo -v` refreshes the cached credential (default timeout 15 minutes), `sudo -k` invalidates it, `sudo -K` removes the timestamp. `sudo -i` starts a login shell as root; `sudo -u alice -i` starts a login shell as alice; `runuser -u alice -- cmd` runs as alice without a password when already root (good for scripts); `su - alice` requires alice's password (or root's when run by root).

## Solutions

### Safe default

1. **Fix "command not found"** by locating the binary and adding its directory in the right place:
   ```sh
   command -v foo || find /opt /usr/local "$HOME" -maxdepth 4 -name foo -type f 2>/dev/null
   echo 'export PATH="$HOME/.local/bin:$PATH"' >> ~/.bashrc    # or ~/.zshrc for interactive zsh
   printf '%s\n' 'export PATH="/opt/tool/bin:$PATH"' | sudo tee /etc/profile.d/10-tool.sh
   sudo chmod 0644 /etc/profile.d/10-tool.sh
   exec bash -l          # or open a new terminal
   ```
   Test interactive and login shells: `bash -ic 'command -v foo'`, `bash -lc 'command -v foo'` (zsh: `zsh -ic`, `zsh -lc`).

2. **Fix `sudo: foo: command not found`** without weakening `secure_path`: use the full path (`sudo /usr/local/bin/foo --version`), symlink into a root-owned PATH directory (`sudo ln -s /opt/tool/bin/foo /usr/local/bin/foo`), or run `sudo env "PATH=$PATH" foo --version`. The symlink is usually the cleanest permanent fix.

3. **Fix a script that will not start**: check `head -1 script.sh` and `file script.sh`, run `sed -i 's/\r$//' script.sh`, `chmod +x script.sh`, syntax-check with `bash -n script.sh`, then run `./script.sh`.

4. **Grant administrative access** (Ubuntu/Debian): `sudo usermod -aG sudo alice`, verify with `getent group sudo` and `sudo -l -U alice`. The user must log out and back in. On RHEL/Fedora/Arch use group `wheel`.

5. **Grant a narrow sudo rule** with a drop-in: `sudo visudo -f /etc/sudoers.d/90-deploy`, then add one line per allowed command:
   ```text
   deploy ALL=(root) /usr/bin/systemctl restart myapp.service
   deploy ALL=(root) /usr/bin/journalctl -u myapp.service -n 100
   ```
   Validate with `sudo visudo -c -f /etc/sudoers.d/90-deploy` (expect `parsed OK`) and `sudo -l -U deploy` (lists only the intended commands). Avoid `ALL` commands and wildcards for interpreters (`python`, `bash`, `vim`, `find`) that can spawn shells.

6. **Create a user properly**: `sudo useradd -m -s /bin/bash alice`, `sudo passwd alice`, `sudo usermod -aG sudo alice` (or `wheel`), then `id alice`. `-m` creates the home directory; `-s /bin/bash` avoids the `/bin/sh` default; set passwords interactively, never on the command line.

### Alternatives and trade-offs

- **Where to set environment variables.** `/etc/environment` (all PAM logins, simple `KEY=value`, no expansion), `/etc/profile.d/*.sh` (login shells), `~/.profile`/`~/.zshenv` (user login/all zsh), `~/.bashrc`/`~/.zshrc` (interactive only), `~/.config/environment.d/*.conf` (systemd user services), systemd `Environment=`/`EnvironmentFile=` (services), and crontab variables (cron). Choose the layer matching the consumer; setting everything in `~/.bashrc` is the most common cause of "works in terminal, fails in cron/systemd".
- **`sudo env "PATH=$PATH" cmd` vs. changing `secure_path`.** The `env` form is per-command and keeps the root PATH safe. Editing `secure_path` to include user-writable directories (`~/.local/bin`, project dirs) is a privilege-escalation hole; only add root-owned directories like `/opt/root-tools/bin` if truly needed.
- **NOPASSWD vs. password prompts for automation.** `NOPASSWD:` for specific commands is acceptable for deployment scripts; `NOPASSWD: ALL` for a login account removes the main protection against a stolen session. Prefer specific rules or a dedicated automation account with a restricted rule set. For non-interactive sessions use `sudo -n` to fail fast instead of hanging on a prompt.
- **`sudo -i` vs. `su -` vs. `runuser`.** `sudo -i` needs the caller's password and uses sudoers; `su -` needs the target's password (root password is usually locked on Ubuntu); `runuser -u user -- cmd` runs as root only and needs no password, which is convenient in root scripts.
- **sudo-rs vs. classic sudo.** sudo-rs is the default on Ubuntu 25.10+/26.04 and is stricter about sudoers syntax and wildcards; classic sudo has more `Defaults` options and `-E`. Switch with `sudo update-alternatives --config sudo` if a legacy sudoers file depends on classic-only behavior, and re-test `visudo -c` and `sudo -l -U`.
- **Shell functions/aliases vs. scripts.** Aliases and functions live only in interactive shells and are invisible to scripts, cron, and `sudo`. For anything shared, put an executable script in `/usr/local/bin` with a shebang and `chmod 755`.
- **`usermod -aG` vs. `gpasswd -a` vs. `adduser user group`.** All add a supplementary group; `usermod -aG` is the most universal, `adduser alice sudo` is Debian/Ubuntu sugar. Avoid editing `/etc/group` by hand.
- **macOS/Windows differences.** macOS uses zsh by default and reads `/etc/zprofile`, `/etc/zshenv`, and `~/.zshrc`; `path_helper` in `/etc/zprofile` builds PATH from `/etc/paths` and `/etc/paths.d/`. macOS sudo is classic sudo (no `sudo-rs`). Windows has no POSIX `PATH` rc files; use System Properties or `setx PATH` and `where.exe`/`Get-Command`.

## Verify the fix

```sh
type -a foo && command -v foo
bash -lc 'command -v foo'; bash -ic 'command -v foo'    # login and interactive shells
zsh -lc 'command -v foo'                                # if zsh users are affected
sudo -l -U alice; sudo visudo -c; sudo visudo -c -f /etc/sudoers.d/90-deploy
id alice; getent group sudo; su - alice -c 'id -nG'
file script.sh && ./script.sh                           # ASCII text, runs cleanly
```

Passing means the command resolves in every shell context that needs it, `sudo -l -U alice` shows exactly the intended rules, `visudo -c` reports `parsed OK` for the main file and each drop-in, `id alice` and a fresh login show the new group, and the script runs without interpreter or CRLF errors. Test the actual sudo command as the target user (`sudo -u alice -i`, then `sudo -n <command>`) before relying on it.

## Rollback and aftercare

- Restore a shell rc file from your backup or remove the added line; start a clean shell (`bash --noprofile --norc` or `zsh -f`) if the file currently breaks login. `/etc/environment` and `/etc/profile.d/` changes can be reverted by deleting the file or line.
- Undo a sudoers drop-in by deleting it with `sudo visudo -f /etc/sudoers.d/90-deploy` (remove the lines) or `sudo rm /etc/sudoers.d/90-deploy`, then re-run `sudo visudo -c`. If sudo is already broken, use `su -`, a root console, or recovery mode (`mount -o remount,rw /`, fix, `visudo -c`, reboot).
- Undo group membership: `sudo gpasswd -d alice sudo` (or `sudo deluser alice sudo` on Debian/Ubuntu); the user must re-login for it to take effect. Remove an account with `sudo userdel -r alice` only after backing up `/home/alice`; **DANGER** `-r` deletes the home directory and mail spool.
- Undo a PATH symlink: `sudo rm /usr/local/bin/foo` (verify it is the symlink you created with `ls -l`). Restore classic sudo if needed with `sudo update-alternatives --config sudo`.
- Aftercare: document every sudoers drop-in and its purpose; prefer group-based access (`sudo`/`wheel`) plus narrow rules; audit sudo usage with `journalctl -t sudo` or `journalctl _COMM=sudo` (and `/var/log/auth.log` where rsyslog exists); avoid sharing accounts; keep backups of `/etc/sudoers.d/` and shell rc files.

## Common mistakes

- `usermod -G sudo alice` without `-a`, wiping the user's other supplementary groups.
- Editing `/etc/sudoers` directly or appending with `echo >>`, breaking sudo for everyone; or not keeping a root shell open while testing.
- Forgetting that the user must log out and back in after `usermod -aG`, then concluding the group was not added.
- Adding `~/.local/bin` or another user-writable directory to `secure_path` (root runs user-controlled binaries).
- Using `sudo -E` (unsupported in sudo-rs) or preserving `LD_PRELOAD`/`LD_LIBRARY_PATH` into a root command.
- Putting `export PATH=...` or environment variables only in `~/.bashrc` and expecting cron, systemd, `ssh host cmd`, or `sudo` to see them.
- Running `source ~/.bashrc` in a script and getting nothing because of the interactive-shell guard at the top of Ubuntu's default file.
- Relying on `which` to find aliases/functions; `type -a` and `command -v` are more complete.
- Creating users with `useradd` without `-m` or `-s /bin/bash`, leaving no home directory or a `dash` login shell.
- Running `./script.sh` with CRLF line endings or without an execute bit and changing permissions instead of fixing the shebang/line endings.

## Official documentation

- [Linux man-pages](https://www.kernel.org/doc/man-pages/) — official manual pages for system calls, files and tools.
- [Linux kernel documentation](https://docs.kernel.org/) — kernel, cgroup, memory and filesystem reference.
- [systemd documentation](https://systemd.io/) — official systemd units, journal and service documentation.

## Related pages

- [Files, Permissions, ACLs, and Ownership](./files-permissions-acl.md)
- [systemd Services, journald, and Log Locations](./systemd-services-journal.md)
- [Packages, cron, and systemd Timers](./packages-cron-timers.md)
- [Processes, Signals, Jobs, and Open Ports](./processes-signals-ports.md)

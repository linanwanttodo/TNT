---
title: "PATH Conflicts, Shadowed Binaries, and Wrong Versions"
domain: install-uninstall
tags: [path, path-conflicts, shadowing, wrong-version, update-alternatives, symlink, shims, windows-path, macos-path]
symptoms:
  - "command -v or which points to the wrong copy of python, node, go, java, or a CLI tool"
  - "command not found right after installing, or works in one terminal but not another"
  - "sudo: command not found even though the command works without sudo"
  - "IDE, desktop launcher, cron, or systemd service runs a different version than the terminal"
  - "two package managers installed the same tool and PATH order decides which one runs"
risk: medium
---

# PATH Conflicts, Shadowed Binaries, and Wrong Versions

## When to use

A tool is installed, but the shell runs an older copy, a different package manager's copy, or nothing at all. This page helps you find which binary actually executes, why `PATH` resolves it that way across shells, `sudo`, IDEs, and services, and how to remove the duplicate install or reorder `PATH` safely on Linux, macOS, and Windows. For version-manager pins and shell startup order in depth, see [PATH and Version Managers](../dev/path-and-version-managers.md) and [Shell Startup, PATH, Environment, Users, and sudo](../linux/shell-path-env-sudo.md).

## 30-second triage

1. List every copy of the command and its real target:
   ```sh
   type -a <tool>
   command -v <tool>
   readlink -f "$(command -v <tool>)" 2>/dev/null || ls -l "$(command -v <tool>)"
   ```
   A healthy result shows one deliberate copy first, for example a version-manager shim or `~/.local/bin/<tool>`, followed by the system copy.
2. Print `PATH` in search order and check for empty or duplicate entries:
   ```sh
   echo "$PATH" | tr ':' '\n' | nl
   ```
   An empty line (leading, trailing, or double colon) means the current directory is searched; duplicates push the same directory into several positions.
3. Refresh the shell command cache and compare contexts:
   ```sh
   hash -r
   type -a <tool>
   bash -lc 'command -v <tool>; <tool> --version' 2>&1
   ```
   On Windows PowerShell: `where.exe <tool>; Get-Command <tool> -All | Format-Table Name, Source, CommandType`.
   If `hash -r` changes the answer, only the shell cache was stale. If `bash -lc` differs from the interactive shell, the startup file is wrong. If only the IDE, cron, or `sudo` differs, the environment of that launcher is the cause.

## Stop the bleeding

Back up the startup files before editing anything:

```sh
for f in ~/.zshenv ~/.zprofile ~/.zshrc ~/.bash_profile ~/.bash_login ~/.bashrc ~/.profile; do
  [ -f "$f" ] && cp "$f" "$f.bak.$(date +%Y%m%d%H%M%S)"
done
```

Test with an explicit environment instead of unwinding the broken shell with `unset`:

```sh
env -i HOME="$HOME" PATH="/usr/local/bin:/usr/bin:/bin" bash --noprofile --norc
```

**DANGER:** Do not delete system binaries in `/usr/bin`, `/bin`, or `/usr/local/bin` to resolve a conflict, and do not overwrite `/usr/bin/<tool>` with a symlink to a user-space or version-manager path. On Debian/Ubuntu, removing `/usr/bin/python3` breaks apt and desktop tooling. Do not run `chmod -R 777` on a `bin` directory or add `.` to `PATH`. Move a duplicate user-installed binary aside (`mv ~/.local/bin/<tool> ~/.local/bin/<tool>.disabled`) instead of deleting it.

## Root cause and investigation

### PATH order and shell startup files

`PATH` is searched left to right; the first executable match wins. Common causes of surprise resolution:

| Context | Reads which startup files | Common surprise |
| --- | --- | --- |
| bash interactive | `~/.bashrc` | PATH added only in `~/.profile` is missing in new terminals |
| bash login | `/etc/profile`, first of `~/.bash_profile`, `~/.bash_login`, `~/.profile` | `~/.bashrc` not read unless sourced; ssh and macOS terminals start login shells |
| zsh interactive | `~/.zshenv`, then `~/.zshrc` | PATH exported in `~/.zshrc` is not seen by non-interactive zsh scripts |
| fish | `~/.config/fish/config.fish` | POSIX `export PATH=...` syntax does nothing |
| scripts, cron, systemd | no interactive rc files | `~/.local/bin` is not on PATH unless set in the unit or `environment.d` |
| `sudo` | `/etc/sudoers` `Defaults secure_path` | user-installed tools in `~/.local/bin` or version-manager dirs disappear |
| GUI apps, IDEs | desktop session environment, not shell rc files | terminal and IDE disagree about which tool is installed |

Find every line that changes `PATH` or initializes a tool manager:

```sh
rg -n 'PATH|nvm|fnm|mise|asdf|pyenv|conda|rustup|sdkman|rbenv|volta|GOPATH|GOROOT|\.local/bin' \
  ~/.zshenv ~/.zprofile ~/.zshrc ~/.bash_profile ~/.bash_login ~/.bashrc ~/.profile \
  ~/.config/fish/config.fish 2>/dev/null
```

Expected: a short, deliberate list. Two managers exporting the same language, or the same directory added three times, is the usual root cause.

### Who installed the winning binary?

```sh
bin="$(readlink -f "$(command -v <tool>)")"
echo "$bin"
dpkg -S "$bin" 2>/dev/null       # Debian/Ubuntu
rpm -qf "$bin" 2>/dev/null       # Fedora/RHEL/openSUSE
pacman -Qo "$bin" 2>/dev/null    # Arch
brew list --versions 2>/dev/null | rg -i '<tool>'
snap list 2>/dev/null | rg -i '<tool>'
flatpak list --app 2>/dev/null | rg -i '<tool>'
```

If no package manager owns the file, inspect the directory and symlink chain (`ls -l "$(command -v <tool>)"`, `file "$bin"`, `head -1 "$bin"` for scripts). A script starting with `#!/usr/bin/env python3` runs whichever `python3` is first on `PATH`, not the one next to the script.

### Shell command hash, `sudo`, and non-interactive contexts

- bash and zsh cache command locations. After installing or removing a binary, run `hash -r` or open a new shell.
- `sudo` resets `PATH` to `secure_path`. Confirm with `sudo sh -c 'echo "$PATH"'` and compare to `echo "$PATH"`. Prefer `sudo /full/path/to/tool` for a one-off or install the tool system-wide; edit `secure_path` only through `visudo` and only if you understand the security impact.
- systemd user services and desktop sessions inherit `systemctl --user show-environment` and `~/.config/environment.d/*.conf`, not `~/.bashrc`. Add `PATH=/home/you/.local/bin:/usr/local/bin:/usr/bin:/bin` to a `.conf` file under `~/.config/environment.d/`, then log out and back in.
- cron uses a minimal `PATH` (`/usr/bin:/bin`). Set `PATH=` at the top of the crontab or call binaries by absolute path.

### macOS specifics

macOS terminals start login shells, so `~/.zprofile` (zsh) and `~/.bash_profile` (bash) are read; `~/.zshrc` runs only in interactive shells. `/etc/paths` and files in `/etc/paths.d/` feed `path_helper`, which login shells run. GUI apps get their environment from `launchd`, not the shell: `launchctl getenv PATH` shows it. Homebrew adds its prefix through `eval "$(/opt/homebrew/bin/brew shellenv)"` on Apple Silicon or `eval "$(/usr/local/bin/brew shellenv)"` on Intel. Having both lines, or a Rosetta terminal mixed with a native terminal, produces two different `brew` and tool paths.

### Windows specifics

- `where.exe <tool>` prints all matches in search order; `Get-Command <tool> -All` shows the same with command type. Use `where.exe`, not `where`, inside PowerShell.
- A new process receives the machine `PATH` followed by the user `PATH`. Entries added by Chocolatey (`C:\ProgramData\chocolatey\bin`), Scoop (`%USERPROFILE%\scoop\shims`), WinGet (`%LOCALAPPDATA%\Microsoft\WinGet\Links`), and installers under `C:\Program Files` all compete in that order.
- App Execution Aliases in `%LOCALAPPDATA%\Microsoft\WindowsApps` can shadow real tools: typing `python` opens the Microsoft Store stub instead of your installed Python. Disable the alias under Settings → Apps → Advanced app settings → App execution aliases.
- `setx PATH "%PATH%;C:\tools\bin"` truncates values over 1024 characters and does not update already-open terminals. Back up the value first (`[Environment]::GetEnvironmentVariable('Path','User')`), then write it with `[Environment]::SetEnvironmentVariable('Path', $new, 'User')` and open a new terminal.

### `update-alternatives` on Linux

Distribution packages for `java`, `gcc`, `editor`, and similar tools register alternatives under `/etc/alternatives`. Inspect and switch them instead of editing symlinks by hand:

```sh
update-alternatives --display java
update-alternatives --query java | head -20
update-alternatives --get-selections | rg 'java|gcc|editor'
sudo update-alternatives --config java
```

`--config` prints numbered choices and asks which one to use; `--set java /usr/lib/jvm/<jdk>/bin/java` selects non-interactively. Remove a stale manual registration with `sudo update-alternatives --remove java /old/path/bin/java`.

### Shims and direct binaries

Shim managers put a shim directory early in `PATH`; the shim resolves the project pin and executes the real binary. `mise which node`, `asdf which node`, `pyenv which python`, `rustup which cargo`, and `fnm current` show what the shim will run. If a manager's direct binary directory is also on `PATH` ahead of the shims, the direct version bypasses project pins. Keep only the shim directory on `PATH` for shim-based managers.

## Solutions

### Safe default

1. Identify the unwanted copy (triage steps above) and how it was installed (owner check above).
2. Remove the duplicate through its owner when possible:
   ```sh
   sudo apt purge <pkg>          # or: sudo dnf remove <pkg>, sudo pacman -Rns <pkg>, sudo zypper rm -u <pkg>
   brew uninstall <formula>      # macOS
   winget uninstall --id <Id> -e # Windows
   ```
   If it was a manual install or copy in `~/.local/bin`, move it aside: `mv ~/.local/bin/<tool> ~/.local/bin/<tool>.disabled`.
3. Put the intended directory first in the startup file that your shell actually reads, using a guard so the entry is not added repeatedly:
   ```sh
   # ~/.zshrc (interactive zsh) or ~/.bashrc (interactive bash)
   case ":$PATH:" in
     *":$HOME/.local/bin:"*) ;;
     *) export PATH="$HOME/.local/bin:$PATH" ;;
   esac
   ```
   On macOS with Homebrew, prefer `eval "$(/opt/homebrew/bin/brew shellenv)"` (Apple Silicon) or `/usr/local/bin/brew shellenv` (Intel) in `~/.zprofile` instead of hand-writing the prefix into `PATH`.
4. Refresh the shell and confirm:
   ```sh
   hash -r
   exec zsh -l    # or: exec bash -l
   type -a <tool>
   ```
5. Restart IDEs and GUI apps completely so they pick up the new environment. In VS Code, confirm the interpreter or toolchain selected for the project rather than relying on inherited `PATH`.
6. On Windows, edit the user `PATH` in System Properties or with `[Environment]::SetEnvironmentVariable`, remove the stale entry, and reopen the terminal and IDE.

### Alternatives and trade-offs

- **`update-alternatives`** is good for one system-wide default such as Java or `gcc`; it does not honor per-project pins and changing it can affect services. Use it for system tools, not for version-managed runtimes.
- **User-space install in `~/.local/bin`** avoids sudo and works for one user; it is invisible to `sudo` and system services unless you use absolute paths or configure them.
- **Shim managers (mise, asdf, fnm)** handle per-project versions and non-interactive shells better than PATH edits in rc files; they add one moving part and require the shim directory on `PATH`.
- **Containers or Nix shells** isolate toolchains completely and remove host PATH conflicts for a project. The cost is image or store size and a new workflow.
- **Symlink in `~/.local/bin`** pointing to a version-manager path is fragile: the target changes on every version switch or upgrade. Point to a stable wrapper script instead, or rely on the manager's shim.

## Verify the fix

```sh
type -a <tool>
command -v <tool>
<tool> --version
bash -lc 'command -v <tool>; <tool> --version'      # login shell agrees
bash -c 'command -v <tool>'                         # non-interactive shell agrees (or is documented as unsupported)
sudo sh -c 'command -v <tool>'                      # only if sudo should find it
```

Passing result: one expected path appears first in every context where the tool is needed, versions match across interactive shell, login shell, IDE terminal, and project directory, and `PATH` contains no duplicates or empty entries. On Windows, `where.exe <tool>` prints only the intended path first after opening a new terminal.

## Rollback and aftercare

- Restore the rc backup and open a new shell: `cp ~/.zshrc.bak.<timestamp> ~/.zshrc && exec zsh -l`.
- Move a disabled binary back (`mv ~/.local/bin/<tool>.disabled ~/.local/bin/<tool>`) or reinstall the removed package.
- Switch `update-alternatives` back with `sudo update-alternatives --config <name>`; restore Windows `PATH` from the saved value or `reg import` backup.
- Aftercare: keep one owner per tool, document required `PATH` entries in the project README or devcontainer, and avoid adding the same directory in several rc files. Re-run `type -a` after installing new toolchains.

## Common mistakes

- Writing `export PATH=~/bin` without `:$PATH`, which discards every system path.
- Adding `.` or an empty PATH entry, allowing binaries from the current directory to shadow system tools.
- Exporting `PATH` only in `~/.bashrc` and expecting cron, systemd, sudo, or GUI apps to see it.
- Symlinking `/usr/bin/<tool>` to a version-manager path that changes on upgrade.
- Mixing `sudo npm install -g` or `sudo pip install` with a user-space version manager, producing root-owned binaries and caches.
- Editing `PATH` with `setx` on Windows and hitting the 1024-character truncation or wondering why the current terminal did not change.
- Forgetting `hash -r` after replacing a binary in the same shell.
- Removing the distro's `/usr/bin/python3` or `node` because a version manager had a newer copy.

## Official documentation

- [Arch Wiki: Environment variables](https://wiki.archlinux.org/title/Environment_variables) — PATH behavior, shell startup files, session-wide variables, and `environment.d`.
- [Microsoft Learn: setx](https://learn.microsoft.com/en-us/windows-server/administration/windows-commands/setx) — behavior, limits, and why changes apply only to new processes.
- [Ubuntu manpages: update-alternatives(1)](https://manpages.ubuntu.com/manpages/resolute/man1/update-alternatives.1.html) — alternatives groups, priorities, `--display`, `--config`, and `--set`.

## Related pages

- [PATH and Version Managers](../dev/path-and-version-managers.md)
- [Shell Startup, PATH, Environment, Users, and sudo](../linux/shell-path-env-sudo.md)
- [Version Managers: Install, Switch, Remove, and Clean Up](./version-managers.md)
- [Broken Installs and Repair](./broken-installs-and-repair.md)

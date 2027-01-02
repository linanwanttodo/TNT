---
title: "Broken Installs and Repair: Interrupted Transactions, Dependencies, Libraries, and Permissions"
domain: install-uninstall
tags: [repair, broken-install, dpkg, apt, dnf, rpm, pacman, zypper, homebrew, msi, permissions, libraries, symlinks, signature]
symptoms:
  - "E: Unmet dependencies. Try 'apt --fix-broken install' with no packages"
  - "dpkg was interrupted, you must manually run 'sudo dpkg --configure -a'"
  - "Sub-process /usr/bin/dpkg returned an error code (1) or Could not get lock /var/lib/dpkg/lock-frontend"
  - "brew link fails, brew doctor reports missing dependencies or permission denied"
  - "MSI install or uninstall fails with error 1603, 2502, or 2503; winget repair fails"
  - "error while loading shared libraries: libfoo.so: cannot open shared object file"
  - "EACCES: permission denied during install, or files owned by root in your home directory"
risk: high
---

# Broken Installs and Repair: Interrupted Transactions, Dependencies, Libraries, and Permissions

## When to use

An install, upgrade, or uninstall stopped halfway, the package manager reports broken dependencies, a binary fails to start because a shared library is missing, an installer fails with a permission or signature error, or a Homebrew/WinGet/pacman transaction left the system inconsistent. This page walks from the least invasive repair to the last-resort steps, with backups and verification at each stage.

## 30-second triage

1. Read the exact error and identify the failing layer: package manager database, network/repository, signature, disk space, permissions, or missing library.
   ```sh
   df -h / /boot 2>/dev/null; df -i /
   df -h "$HOME" 2>/dev/null
   ```
   A full filesystem or exhausted inodes (`IUse%` near 100%) makes any install fail with confusing errors. Free space before retrying; see [Leftover Config, Caches, and Disk Space](./leftovers-disk-space-and-cleanup.md).
2. Check the package manager's own health command:
   ```sh
   dpkg --audit                       # Debian/Ubuntu: empty output is healthy
   sudo apt-get check                 # Debian/Ubuntu: no error lines
   sudo dnf check                     # Fedora/RHEL
   pacman -Dk                         # Arch: "No missing dependencies found"
   zypper verify                      # openSUSE
   brew doctor; brew missing          # macOS
   ```
3. Decide the branch:
   - Interrupted transaction, lock, or half-configured package: **Root cause → Interrupted transactions and locks**.
   - Dependency or conflict error: **Root cause → Dependencies, holds, and conflicts**.
   - Permission, ownership, read-only, or immutable-file error: **Root cause → Permissions and ownership**.
   - Missing library, broken symlink, or signature error: the matching section below.

## Stop the bleeding

Save the current state and the logs before attempting repairs. Repair commands can move packages between states, so a snapshot of selections plus the error log is your rollback path.

```sh
mkdir -p ~/repair-backup
dpkg --get-selections > ~/repair-backup/dpkg-selections.txt 2>/dev/null
apt-mark showmanual > ~/repair-backup/apt-manual.txt 2>/dev/null
rpm -qa | sort > ~/repair-backup/rpm-qa.txt 2>/dev/null
pacman -Qqe > ~/repair-backup/pacman-explicit.txt 2>/dev/null
brew bundle dump --file=~/repair-backup/Brewfile --force 2>/dev/null
```

Collect evidence while it is fresh:

```sh
sudo tail -n 80 /var/log/apt/term.log 2>/dev/null
sudo tail -n 40 /var/log/dpkg.log 2>/dev/null
journalctl -n 80 --no-pager 2>/dev/null
```

On Windows, copy `%TEMP%\MSI*.log` and `C:\ProgramData\chocolatey\logs\chocolatey.log` before retrying.

**DANGER:** Do not delete package manager lock files while a package process is still running, do not use `dpkg --force-all`, `rpm -e --nodeps`, `rpm --rebuilddb` without a database backup, or `pacman -Rdd` to silence an error, and never run `chmod -R 777` on system or home directories. These turn a recoverable error into a broken system.

## Root cause and investigation

### Interrupted transactions and locks

**Debian/Ubuntu.** `dpkg was interrupted` means a previous run was killed or crashed. Confirm no package process is alive, then finish the pending configuration:

```sh
pgrep -a 'apt|dpkg|aptitude|unattended-upgr' || echo "none running"
sudo dpkg --configure -a
sudo apt --fix-broken install
```

`Could not get lock /var/lib/dpkg/lock-frontend` usually means another apt/dpkg process (often `unattended-upgrades` or `apt-daily`) is running. Find the holder with `sudo fuser -v /var/lib/dpkg/lock-frontend /var/lib/dpkg/lock /var/cache/apt/archives/lock /var/lib/apt/lists/lock` or `sudo lsof /var/lib/dpkg/lock-frontend`. Wait for it or stop the timer (`systemctl status apt-daily.service apt-daily-upgrade.service unattended-upgrades`). Only when `pgrep -a 'apt|dpkg'` is empty may you remove stale locks:

```sh
sudo rm -f /var/lib/dpkg/lock-frontend /var/lib/dpkg/lock /var/cache/apt/archives/lock /var/lib/apt/lists/lock
sudo dpkg --configure -a
```

If `dpkg --audit` lists packages in a half-installed state, reinstall them after the configure pass: `sudo apt install --reinstall <pkg>`. If `/var/lib/dpkg/status` itself is damaged, back it up before touching it (`sudo cp -a /var/lib/dpkg/status /var/lib/dpkg/status.bak.$(date +%F)`); `/var/lib/dpkg/status-old` is the previous copy, and restoring it is a last resort that loses the most recent package state.

**Fedora/RHEL.** `sudo dnf check` reports dependency problems. `sudo dnf reinstall <pkg>` repairs a damaged package, `sudo dnf distro-sync` aligns installed versions with the repositories, and `sudo dnf history list` + `sudo dnf history undo <ID>` reverts a bad transaction (verify subcommand support with `dnf history --help` on DNF5). `rpm -Va` verifies every installed file and is noisy on purpose; `rpm -V <pkg>` checks one package. Rebuild the RPM database only if `rpm` fails with database errors: stop other package tools, back up with `sudo cp -a /var/lib/rpm /var/lib/rpm.bak.$(date +%F)`, then `sudo rpm --rebuilddb` (on SQLite-backed DNF5 the database lives in `/var/lib/rpm/rpmdb.sqlite`).

**Arch.** A stale `/var/lib/pacman/db.lck` after a crash blocks pacman. Confirm `pgrep -a pacman` is empty, then `sudo rm /var/lib/pacman/db.lck`. Check integrity with `pacman -Qk` (fast) or `pacman -Qkk` (checks every file's properties and hashes) and dependencies with `pacman -Dk`. Keyring errors (`invalid or corrupted package (PGP signature)`, `signature from ... is unknown trust`) mean the `archlinux-keyring` package is outdated or the keyring was not initialized: `sudo pacman -Sy archlinux-keyring && sudo pacman -Su`, or `sudo pacman-key --init && sudo pacman-key --populate archlinux`. A file conflict (`exists in filesystem`) from a package you trust can be resolved with `sudo pacman -S --overwrite '<path>' <pkg>`; do not use `--overwrite` globally.

**openSUSE.** `sudo zypper verify` checks dependencies; `sudo zypper refresh --force` refreshes metadata; `sudo zypper install --force <pkg>` reinstalls a damaged package; `sudo zypper clean -a` clears caches.

**macOS Homebrew.** `brew doctor` and `brew missing` identify the issue. `brew reinstall <formula>` reinstalls and relinks; `brew link --overwrite <formula>` fixes symlink conflicts with an older copy; `brew update-reset` repairs the tap repositories; `brew cleanup` clears stale downloads. If `brew` reports permission errors on the prefix, check `ls -ld "$(brew --prefix)"` and fix ownership of Homebrew-owned directories only (see [macOS: Homebrew and Apps](./macos-homebrew-and-apps.md)).

**Windows.** Repair an MSI with `msiexec /fa "{PRODUCT-GUID}" /L*v "$env:TEMP\repair.log"`; repair a WinGet package with `winget repair --id <Id> -e` when your WinGet version supports it (`winget repair --help`), otherwise Settings → Apps → Modify/Repair. Store apps: Settings → Apps → Advanced options → Repair or Reset, or `Get-AppxPackage <name> | Reset-AppxPackage`. For Chocolatey, `choco install <pkg> --force -y` reinstalls over a broken package; for Scoop, `scoop reset <app>` rebuilds shims and junctions, and `scoop checkup` reports environment problems.

### Dependencies, holds, and conflicts

**Debian/Ubuntu.** `E: Unmet dependencies` is fixed by `sudo apt --fix-broken install` (`apt-get -f install`), followed by `sudo dpkg --configure -a` if packages are still half-configured. A package on hold is skipped during upgrades and can block installs: `apt-mark showhold`, then `sudo apt-mark unhold <pkg>`. `apt why <pkg>` (apt 3.x) explains why a package is installed and `apt why-not <pkg>` explains why a candidate cannot be installed. Preview the fix with `apt-get -s -f install` before running it.

**RPM-based systems.** `rpm -q --whatrequires <pkg>` and `dnf repoquery --installed --whatrequires <pkg>` show what depends on a package you are trying to remove; remove the dependents first or keep the package. `dnf provides '*/libfoo.so*'` finds the package that ships a missing file.

**Arch.** `pacman -Qi <pkg>` shows `Required By` and `Optional For`; removing something still required by another package fails until you remove the dependent or keep it. `pacman -Qdtq` lists orphaned dependencies that nothing requires.

**Homebrew.** `brew uses --installed <formula>` shows reverse dependencies; `brew missing` lists missing dependencies; `brew install <missing>` or `brew reinstall <formula>` resolves them.

**Repository and signature errors.** `NO_PUBKEY`, `BADSIG`, or `The following signatures couldn't be verified` on apt means the repository signing key is missing or expired. Import the vendor key into `/etc/apt/keyrings/<name>.gpg` (ASCII-armored keys as `.asc`) and reference it from the deb822 `.sources` file with `Signed-By=/etc/apt/keyrings/<name>.gpg`. Do not use the deprecated `apt-key add`. A `404 Not Found` or `Release file is not valid yet` usually means a removed distribution release or a wrong system clock; remove dead repository entries instead of forcing updates. On dnf, `sudo rpm --import <key-url>` or the repo's `gpgkey=` entry handles signing keys.

**Stale package lists and caches.** `sudo apt update` refreshes lists; `sudo dnf clean all && sudo dnf makecache` refreshes dnf metadata; `sudo zypper refresh --force` refreshes zypper; `winget source update` then `winget source reset --force` repairs WinGet sources.

### Missing libraries and broken symlinks

```sh
ldd "$(command -v <tool>)" | rg 'not found'
ldconfig -p | rg '<libname>'
```

- Find the package that provides the library: `apt-file search '<libname>.so'` (install `apt-file` and run `sudo apt-file update`), `dnf provides '*/<libname>.so*'`, `pacman -Fy && pacman -F <libname>.so` (or `pkgfile`), `zypper search --provides '<libname>.so'`? Use `zypper what-provides 'libfoo.so()(64bit)'` if your zypper supports it, or `rpm -q --whatprovides`.
- After installing a library into `/usr/local/lib`, register it with `echo '/usr/local/lib' | sudo tee /etc/ld.so.conf.d/local.conf && sudo ldconfig`. Use `LD_LIBRARY_PATH` only as a temporary diagnostic; do not export it in shell rc files.
- AppImages that fail with a FUSE error need `libfuse2t64` (Ubuntu 24.04+/26.04) or `libfuse2` (older Ubuntu), or run `./app.AppImage --appimage-extract-and-run`.
- On macOS, `otool -L /path/to/binary` lists linked libraries. A missing Homebrew library is usually fixed by `brew reinstall <formula>` or installing the dependency named by `brew missing`.
- Find broken symlinks in user bin directories:
  ```sh
  find ~/.local/bin /usr/local/bin -type l ! -exec test -e {} \; -print 2>/dev/null
  ```
  Confirm the target is really gone, then remove the dangling link (`rm -i <link>`); if it belongs to a package, reinstall the package instead.

### Permissions and ownership

Symptoms: `Permission denied`, `EACCES`, `Operation not permitted` (even with sudo), installers that refuse to write to `/usr/local`, or files in your home directory owned by root after running `sudo npm`, `sudo pip`, or `sudo brew`.

```sh
ls -la <path>
stat <path>
namei -l <path>                 # Linux: permissions of every path component
lsattr <path> 2>/dev/null       # Linux: immutable flag "i" blocks root too
getfacl <path> 2>/dev/null      # ACLs
mount | rg ' ro[ ,]'            # read-only filesystems
```

- **Root-owned files in your home directory** come from running a tool with `sudo`. Fix ownership of the specific cache/config directory, never the whole home directory blindly:
  ```sh
  sudo chown -R "$(id -u):$(id -g)" ~/.npm ~/.cache/<app> ~/.config/<app>
  ```
  Then stop using `sudo` for user-level installs: set the npm prefix to a user directory or use a version manager.
- **`/usr/local` ownership**: only change directories that belong to the package manager or your own installs. `chown -R "$USER" /usr/local` can break software installed there by other tools. `chmod 777` is never a fix; restore sensible modes (`755` for directories and executables, `644` for regular files) or reinstall the package.
- **Immutable files** (`lsattr` shows `----i---------`): `sudo chattr -i <file>` removes the flag, but only do it if you know why the file was locked (some security tools set it deliberately).
- **Read-only filesystem**: `mount | rg ' ro[ ,]'` shows if the filesystem is mounted read-only, often after an I/O error. Fix the disk or remount deliberately; do not force writes.
- **ACLs**: `getfacl <dir>` shows entries including `default:` inheritance. Grant or remove a single user with `setfacl -m u:"$USER":rwx <dir>` or `setfacl -x u:"$USER" <dir>`.
- **umask**: `umask` prints the current mask (`0022` is typical). A restrictive mask such as `0077` makes files unreadable by group or other users, which can break services running as another user.
- **Windows**: MSI errors 2502/2503 mean the SYSTEM account cannot access `C:\Windows\Installer`; run the installer elevated and inspect `icacls "C:\Windows\Installer"` rather than opening permissions to Everyone. Error 1603 is generic: read the `/L*v` log for `Return value 3`.
- **macOS**: files inside `/System` are protected by SIP and cannot be modified even by root; never disable SIP to fix an install. Gatekeeper quarantine is covered in [macOS: Homebrew and Apps](./macos-homebrew-and-apps.md).

### Disk space and inode exhaustion during install

`No space left on device` during unpack or download can come from full data blocks or exhausted inodes (`df -i`). Check both, and check `/boot` separately on Debian/Ubuntu: a full `/boot` blocks kernel and package upgrades. Free space with the safe cleanup steps in [Leftover Config, Caches, and Disk Space](./leftovers-disk-space-and-cleanup.md), then rerun `sudo dpkg --configure -a` or the original install command.

## Solutions

### Safe default

1. Free disk space and inodes first if either is near full (`df -h`, `df -i`).
2. Repair the package manager state in this order: finish pending configuration, fix broken dependencies, reinstall only the damaged package:
   ```sh
   sudo dpkg --configure -a
   sudo apt --fix-broken install
   sudo apt install --reinstall <pkg>
   ```
   Use the equivalent for your manager: `sudo dnf check && sudo dnf reinstall <pkg>`, `sudo pacman -Dk`, `sudo zypper verify`, `brew doctor && brew reinstall <formula>`, `winget repair --id <Id> -e` or `msiexec /fa "{GUID}"`.
3. Fix the specific permission or ownership problem: `chown` only the affected directory, remove an immutable flag only when justified, register `/usr/local/lib` with `ldconfig`, or reinstall the package that owns a missing library.
4. Re-run the original install, upgrade, or uninstall command. If it fails again, capture the new log and search for the first error line, not the last.
5. Verify with the commands below before moving on.

### Alternatives and trade-offs

- **Reinstall the package vs restore from backup**: reinstalling is faster and safer for package-managed files. Restoring `/var/lib/dpkg/status-old` or rebuilding the RPM database is for database corruption only; both lose recent package-state changes.
- **Remove and reinstall vs repair in place**: on Windows, `msiexec /fa` and `winget repair` keep user data; uninstall-then-install may remove settings unless the app keeps them in `%APPDATA%`. On macOS, `brew reinstall` keeps configuration outside the Cellar; `brew uninstall --zap` deletes it.
- **Pinning a working version**: if a new version broke your workflow and the old one still installs, `sudo apt install <pkg>=<version> && sudo apt-mark hold <pkg>` (or `brew pin <formula>`, `dnf versionlock add <pkg>`) buys time. Holds delay security updates; remove them once the fix lands.
- **Undo the transaction**: `sudo dnf history undo <ID>`, `apt history-undo <ID>` on apt 3.x, or reinstall the previous version. Arch can downgrade from `/var/cache/pacman/pkg/` with `sudo pacman -U <old-package>` if the cache still holds it.
- **Boot or live environment**: if the package manager itself cannot run or the bootloader/kernel is broken, boot a live USB, mount the system, and repair from a chroot. Use this only when normal repair fails, and back up data first.

## Verify the fix

```sh
dpkg --audit                           # empty output
sudo apt-get check                     # no error lines
sudo dnf check                         # no problems
pacman -Dk                             # "No missing dependencies found"
sudo zypper verify                     # dependencies satisfied
brew doctor                            # "Your system is ready to brew."
brew missing                           # empty
ldd "$(command -v <tool>)" | rg 'not found'   # no output
command -v <tool> && <tool> --version
```

On Windows: `winget list --id <Id> -e` shows the expected version, `Get-Package *<name>*` returns one healthy row, and the application starts. A passing result means the manager reports no broken state, the original command exits 0, and the tool runs.

## Rollback and aftercare

- Undo a repair that made things worse: `sudo dnf history undo <ID>`, `apt history-undo <ID>` (apt 3.x), reinstall the previous version from your backup list, or restore the package database copy you made (`/var/lib/dpkg/status.bak.*`, `/var/lib/rpm.bak.*`).
- Reinstall packages from the saved list: `sudo apt install <pkg>`, `sudo dnf install <pkg>`, `sudo pacman -S <pkg>`, `brew bundle install --file=~/repair-backup/Brewfile`, `winget import -i packages.json`.
- Restore configuration from your `/etc` or app-data backup; if you changed ownership or ACLs, note what you changed so you can revert it.
- Aftercare: remove stale locks only when no process holds them, clear caches (`apt clean`, `dnf clean all`, `pacman -Sc`, `brew cleanup`), and fix the root cause (disk pressure, root-owned caches from sudo, outdated keyring) so the same failure does not return next upgrade.

## Common mistakes

- Deleting lock files while apt, dpkg, dnf, or pacman is still running.
- Using `--force-all`, `--nodeps`, `--overwrite` globally, or `-Rdd` to bypass an error instead of resolving the dependency or conflict.
- Running `chmod -R 777` or `chown -R user /` to fix permissions.
- Restoring `/var/lib/dpkg/status-old` or rebuilding the RPM database without a backup.
- Retrying an install on a full disk and misreading the resulting unpack or checksum errors as corruption.
- Deleting `/var/lib/apt/lists` or `/var/cache/dnf` manually while a package tool is running; use the manager's clean command.
- Treating a missing shared library as a PATH problem and exporting `LD_LIBRARY_PATH` globally.
- Downloading a "repair script" or piping a third-party command to `sudo bash` instead of using the distribution's package manager.
- Disabling Gatekeeper, SIP, or antivirus to get past a signature or permission error on software you have not verified.

## Official documentation

- [Debian Reference: Debian package management](https://www.debian.org/doc/manuals/debian-reference/ch02.en.html) — dpkg/apt states, dependency resolution, and recovery concepts.
- [Homebrew Troubleshooting](https://docs.brew.sh/Troubleshooting) — `brew doctor` diagnostics, link errors, permissions, and Xcode CLT repair.
- [Arch Wiki: System maintenance](https://wiki.archlinux.org/title/System_maintenance) — partial upgrades, keyring maintenance, orphan cleanup, and recovery practices.

## Related pages

- [Linux Package Managers: Install, Repair, and Remove](./linux-package-managers.md)
- [macOS: Homebrew, App Bundles, Launch Agents, and Clean Removal](./macos-homebrew-and-apps.md)
- [Windows: WinGet, Chocolatey, Scoop, and Uninstall Entries](./windows-winget-choco-scoop.md)
- [Leftover Config, Caches, and Disk Space](./leftovers-disk-space-and-cleanup.md)
- [Files, Permissions, and ACLs](../linux/files-permissions-acl.md)

---
title: "Linux Package Managers: Install, Repair, and Remove"
domain: install-uninstall
tags: [linux, apt, dpkg, dnf, rpm, pacman, zypper, snap, flatpak, appimage, install, uninstall]
symptoms:
  - "apt: E: Unable to locate package, E: Unmet dependencies, or Sub-process /usr/bin/dpkg returned an error code (1)"
  - "dnf, pacman, or zypper refuses to install or remove because of dependency, conflict, or signature errors"
  - "snap or flatpak app still leaves old revisions, runtimes, or user data after removal"
  - "AppImage does not start or does not appear in the application menu"
  - "find which package installed a file or binary before removing it"
risk: high
---

# Linux Package Managers: Install, Repair, and Remove

## When to use

You need to install, query, repair, or remove software on a Linux machine and want the right package manager plus the command that leaves the system clean. This page covers the native managers (apt/dpkg on Debian and Ubuntu, dnf/rpm on Fedora and RHEL, pacman on Arch, zypper on openSUSE) and the sandboxed formats (snap, Flatpak, AppImage). Use it before removing packages, adding third-party repositories, or switching an app from one format to another.

## 30-second triage

1. Identify the distribution and the package tools that exist:
   ```sh
   cat /etc/os-release
   for c in apt dnf pacman zypper snap flatpak; do command -v "$c"; done
   ```
   A healthy result names one native manager plus whichever sandbox tools are installed. `ID_LIKE=debian` or `rhel fedora` tells you the family even on derivatives.
2. Find what owns a command or file before you touch it:
   ```sh
   bin="$(command -v <tool>)"; echo "$bin"; readlink -f "$bin"
   dpkg -S "$(readlink -f "$bin")" 2>/dev/null   # Debian/Ubuntu
   rpm -qf "$(readlink -f "$bin")" 2>/dev/null   # Fedora/RHEL/openSUSE
   pacman -Qo "$(readlink -f "$bin")" 2>/dev/null # Arch
   ```
   "no path found" from all three means the file came from a manual install, a version manager, snap, Flatpak, or an AppImage.
3. Decide the branch:
   - Install, remove, or switch formats: follow **Solutions → Safe default**.
   - Transaction failed, lock held, or packages half-configured: go to [Broken Installs and Repair](./broken-installs-and-repair.md).
   - Old revisions, caches, or config directories remain: go to [Leftover Config, Caches, and Disk Space](./leftovers-disk-space-and-cleanup.md).

## Stop the bleeding

Before any removal or repair, save the current package state so you can reinstall exactly what was there. These commands only read the package database:

```sh
mkdir -p ~/pkg-backup
dpkg --get-selections > ~/pkg-backup/dpkg-selections.txt      # Debian/Ubuntu
apt-mark showmanual > ~/pkg-backup/apt-manual.txt            # Debian/Ubuntu
rpm -qa | sort > ~/pkg-backup/rpm-qa.txt                     # Fedora/RHEL/openSUSE
dnf history list > ~/pkg-backup/dnf-history.txt              # Fedora/RHEL
pacman -Qqe > ~/pkg-backup/pacman-explicit.txt               # Arch
snap list --all > ~/pkg-backup/snap-list.txt                 # snap
flatpak list --columns=application,installation,size > ~/pkg-backup/flatpak-list.txt
```

Check whether a package transaction is already running. A second apt/dnf/pacman process waits on a lock or fails; killing the first one can leave a half-configured system:

```sh
pgrep -a 'apt|dpkg|dnf|rpm|pacman|zypper' || echo "no package manager running"
```

**DANGER:** Never remove `libc6`, `systemd`, `sudo`, `openssh-server`, the package manager itself, or the running kernel (`uname -r`). Never force removal with `dpkg --force-all`, `rpm -e --nodeps`, or `pacman -Rdd` as a first move: they skip dependency checks and can leave a system that does not boot. If you already did, follow [Broken Installs and Repair](./broken-installs-and-repair.md) before rebooting.

## Root cause and investigation

### Which manager should own this software?

| Family | Install | Remove + config | Autoremove | Owner of a file | Health check |
| --- | --- | --- | --- | --- | --- |
| Debian/Ubuntu (apt/dpkg) | `sudo apt install <pkg>` | `sudo apt purge <pkg>` | `sudo apt autoremove --purge` | `dpkg -S <path>` | `sudo apt-get check`, `dpkg --audit` |
| Fedora/RHEL (dnf/rpm) | `sudo dnf install <pkg>` | `sudo dnf remove <pkg>` | `sudo dnf autoremove` | `rpm -qf <path>` | `sudo dnf check` |
| Arch (pacman) | `sudo pacman -Syu <pkg>` | `sudo pacman -Rns <pkg>` | built into `-Rns` | `pacman -Qo <path>` | `pacman -Dk`, `pacman -Qk` |
| openSUSE (zypper) | `sudo zypper install <pkg>` | `sudo zypper rm -u <pkg>` | built into `-u` | `rpm -qf <path>` | `zypper verify` |
| snap | `sudo snap install <name>` | `sudo snap remove <name>` | `--purge` drops the snapshot | `snap info <name>` | `snap list --all` |
| Flatpak | `flatpak install flathub <app-id>` | `flatpak uninstall --delete-data <app-id>` | `flatpak uninstall --unused` | `flatpak info -l <app-id>` | `flatpak repair` (needs root) |
| AppImage | download, `chmod +x`, run | delete the file and menu entry | n/a | not owned by any package | run `--appimage-version` |

### Debian and Ubuntu: apt and dpkg

`apt` is the interactive front end; `apt-get` and `dpkg-query` keep stable output for scripts. Running `apt` in a pipeline prints `WARNING: apt does not have a stable CLI interface. Use with caution in scripts.` and is expected.

```sh
apt list --installed 2>/dev/null | rg '^<pkg>/'      # installed?
apt-cache policy <pkg>                               # candidate vs installed version
apt-cache rdepends --installed <pkg>                 # what depends on it
apt why <pkg>                                        # why is it installed (apt 3.x)
apt why-not <pkg>                                    # why can it not be installed
apt-mark showhold                                    # packages pinned against upgrades
dpkg -l | awk '$1=="rc"{print $2}'                   # removed but config remains
```

- `apt-mark showhold` listing a package is normal when you pinned it; unhold before upgrading: `sudo apt-mark unhold <pkg>`.
- `dpkg -l` state `rc` means the binary is gone but conffiles remain in `/etc`. `sudo apt purge <pkg>` removes those files too.
- `apt` 3.x on Ubuntu 24.10+ and Debian 13+ adds `apt history-list` and `apt history-undo <ID>` (older systems read `/var/log/apt/history.log`).

### Fedora, RHEL, Arch, and openSUSE

```sh
dnf list installed <pkg>; dnf info <pkg>; rpm -ql <pkg>
dnf history list; dnf history info <ID>
pacman -Qi <pkg>; pacman -Ql <pkg>; pacman -Qdtq        # last one: orphaned dependencies
zypper se -i; zypper if <pkg>; zypper packages --orphaned
```

- Fedora 41 and later ship DNF5; `dnf --version` tells you which major version you have. Check `dnf history --help` before relying on a history subcommand, because DNF4 and DNF5 differ in supported history operations.
- On Arch, `pacman -Sy <pkg>` installs against stale lists and creates a partial upgrade. Always refresh and upgrade together (`sudo pacman -Syu`); for a single package after a full upgrade use `sudo pacman -S <pkg>`.
- On openSUSE Tumbleweed, `sudo zypper dup` is the upgrade command; `zypper up` is not equivalent.

### Sandboxed formats and AppImages

- **snap**: `snap list --all` shows current and disabled revisions; `snap info <name>` shows channels and installed size; `snap connections <name>` shows interface permissions. Removal keeps an automatic snapshot unless you pass `--purge`, and snapshots stay until `snap forget <id>`.
- **Flatpak**: `flatpak list --app` and `flatpak list --runtime` separate apps from shared runtimes; `flatpak info --show-permissions <app-id>` shows sandbox overrides. Removing an app does not remove its data under `~/.var/app/<app-id>` unless you pass `--delete-data`, and shared runtimes stay until `flatpak uninstall --unused`.
- **AppImage**: a single executable file, usually in `~/Applications` or `~/bin`, with an optional `.desktop` file in `~/.local/share/applications` and an icon in `~/.local/share/icons`. If it fails with a FUSE error, install `libfuse2t64` (Ubuntu 24.04+/26.04) or `libfuse2` (older releases), or run `./app.AppImage --appimage-extract-and-run`.

### Third-party repositories and format conflicts

A package installed from a third-party repository (apt `.sources`/`.list` in `/etc/apt/sources.list.d/`, dnf `.repo` in `/etc/yum.repos.d/`, pacman repo blocks in `/etc/pacman.conf`, zypper `.repo` in `/etc/zypp/repos.d/`) can conflict with the distribution version or with a snap/Flatpak copy. Common signs: two menu entries, two versions in `command -v -a`, or `apt update` failing with `NO_PUBKEY` or `404` for a repo you no longer use. Check enabled sources with `apt policy` (shows the origin), `dnf repolist --enabled`, `zypper repos`, or `pacman -Si <pkg>`.

## Solutions

### Safe default

1. Preview the transaction whenever the tool supports it. Simulations need no root and change nothing:
   ```sh
   apt-get -s purge <pkg>          # Debian/Ubuntu: prints what would be removed
   sudo dnf remove --assumeno <pkg> # Fedora/RHEL: shows plan, answers no
   pacman -Rns --print <pkg>        # Arch: prints targets only
   zypper rm -u --dry-run <pkg>     # openSUSE: shows plan, changes nothing
   ```
   Read the list: if `autoremove` or `-u` wants to remove something you still use, mark that package manual first (`sudo apt-mark manual <dep>` or `sudo pacman -D --asexplicit <dep>`).
2. Install from the distribution repository unless you need a newer version or a sandbox:
   ```sh
   sudo apt update && sudo apt install <pkg>
   sudo dnf install <pkg>
   sudo pacman -Syu <pkg>
   sudo zypper refresh && sudo zypper install <pkg>
   sudo snap install <name>
   flatpak install flathub <app-id>
   ```
   For a downloaded `.deb`, let apt resolve dependencies: `sudo apt install ./package.deb`, not `sudo dpkg -i package.deb`.
3. Remove cleanly:
   ```sh
   sudo apt remove <pkg> && sudo apt autoremove --purge   # or: sudo apt purge <pkg>
   sudo dnf remove <pkg> && sudo dnf autoremove
   sudo pacman -Rns <pkg>
   sudo zypper rm -u <pkg>
   sudo snap remove <name>                                # keeps a snapshot; add --purge to skip it
   flatpak uninstall --delete-data <app-id> && flatpak uninstall --unused
   ```
   `apt remove` keeps conffiles; `apt purge` deletes them. `pacman -Rns` removes the package, its unneeded dependencies, and its config files. `zypper rm -u` removes unneeded dependencies. Snap's `remove` takes a snapshot by default; `--purge` disables it.
4. Remove an AppImage: quit the app, delete the executable, then delete the matching desktop entry and icon. Check what the desktop file points to first:
   ```sh
   rg -l 'AppImage|<app-name>' ~/.local/share/applications 2>/dev/null
   rm -i ~/Applications/<app>.AppImage
   ```
5. Removing a third-party repository: delete its `.sources`/`.list`/`.repo` file and its keyring under `/etc/apt/keyrings/` or `/usr/share/keyrings/`, then run `sudo apt update` (or `sudo dnf clean all && sudo dnf makecache`). Do not leave a broken repo entry behind; every future update will fail. On apt 3.x, `sudo apt modernize-sources` converts legacy `.list` files to deb822 `.sources` format.

### Alternatives and trade-offs

- **Native package vs snap/Flatpak/AppImage**: native packages integrate with system libraries and are smallest, but versions track the distribution. Snap and Flatpak bundle dependencies, update independently, and confine permissions, at the cost of disk space and slower first start. AppImages are portable single files with no updater and no sandbox unless you add one.
- **Distribution package vs upstream repository or vendor installer**: upstream repos give newer releases and are fine when they publish a signed keyring. Prefer the deb822 `.sources` file with `Signed-By=` or a `.repo` with `gpgcheck=1`; avoid deprecated `apt-key add`. Removing the package later is the same, but remember to remove the repo and key.
- **AUR on Arch**: AUR helpers are unofficial. Read the `PKGBUILD` before building; remove with `sudo pacman -Rns <pkg>` after checking `pacman -Qi <pkg>` for dependencies that came from the AUR.
- **Flatpak system vs user installation**: `flatpak install --user` installs under `~/.local/share/flatpak` and needs no root; `--system` installs under `/var/lib/flatpak`. Uninstall from the same installation (`flatpak uninstall --user <app-id>` or `--system`), otherwise the other copy stays.
- **AppImage with AppImageLauncher or desktop integration**: removing the `.AppImage` file is not enough; the integration tool keeps desktop entries and sometimes moves the file to `~/Applications`. Remove the entry through the tool or delete the `.desktop` file.

## Verify the fix

```sh
dpkg-query -W -f='${Status}\n' <pkg> 2>&1   # "install ok installed" or "no packages found"
rpm -q <pkg>                                # "package <pkg> is not installed"
pacman -Q <pkg>                             # error: package '<pkg>' was not found
snap list <name>                            # error: no matching snaps installed
flatpak list --app | rg <app-id>            # no output
command -v <tool>                           # no output if the binary is gone
```

For an install, confirm the binary and version, and run the manager's health check with root where needed:

```sh
command -v <tool> && <tool> --version
sudo apt-get check                          # no error lines
sudo dnf check                              # "No problems found" or no output
pacman -Dk                                  # "No missing dependencies found"
zypper verify                               # "Dependencies of all installed packages are satisfied."
```

## Rollback and aftercare

- Reinstall a removed package from the backup: `sudo apt install <pkg>` (configuration removed by `purge` must be restored from your `/etc` backup), `sudo dnf install <pkg>`, `sudo pacman -S <pkg>`, `sudo zypper install <pkg>`.
- Undo a whole transaction: `sudo dnf history undo <ID>`, `apt history-undo <ID>` on apt 3.x, or reinstall the previous version (`sudo apt install <pkg>=<version>`, then `sudo apt-mark hold <pkg>` if the repo still offers it). Arch can downgrade from its cache if the old package is still in `/var/cache/pacman/pkg/`: `sudo pacman -U /var/cache/pacman/pkg/<pkg>-<oldver>.pkg.tar.zst`.
- Back up configuration before purging: `sudo tar czf ~/pkg-backup/<pkg>-etc-$(date +%F).tgz /etc/<pkg> 2>/dev/null`.
- Aftercare: purge residual configs (`dpkg -l | awk '$1=="rc"{print $2}'`), clear caches, and remove old snap revisions and unused Flatpak runtimes. See [Leftover Config, Caches, and Disk Space](./leftovers-disk-space-and-cleanup.md).

## Common mistakes

- Using `apt remove` and expecting `/etc` config to disappear; only `purge` removes conffiles.
- Accepting `autoremove` without reading the list, which can remove a library you installed manually for a local build.
- Running `sudo pacman -Sy <pkg>` or `sudo apt install` against stale lists and then hitting `404` or version conflicts.
- Deleting `/var/lib/dpkg/lock-frontend` or `/var/lib/pacman/db.lck` while a package manager is still running.
- Adding `--nodeps`, `--force-all`, or `-Rdd` to "get past" a dependency error instead of fixing the dependency.
- Installing the same app through apt, snap, and Flatpak, then wondering why the old version opens from the menu.
- Running `sudo ./app.AppImage`; AppImages are meant to run as your user and may create root-owned config files when elevated.
- Piping a vendor install script to `sudo bash` without reading it; download it, inspect it, and verify its checksum or signature first.

## Official documentation

- [Debian Wiki: apt](https://wiki.debian.org/Apt) — apt/dpkg concepts, configuration files, and common package management tasks on Debian-family systems.
- [Arch Wiki: pacman](https://wiki.archlinux.org/title/Pacman) — pacman query, removal, repair, and cache commands, plus partial-upgrade warnings.
- [Flatpak documentation: Using Flatpak](https://docs.flatpak.org/en/latest/using-flatpak.html) — install, update, uninstall, unused runtimes, and per-app data removal.

## Related pages

- [Broken Installs and Repair](./broken-installs-and-repair.md)
- [Leftover Config, Caches, and Disk Space](./leftovers-disk-space-and-cleanup.md)
- [Safe Uninstall Checklists: Services, Containers, Packages](./uninstall-checklists-and-services.md)
- [PATH Conflicts and Wrong Binaries](./path-conflicts-and-wrong-binaries.md)

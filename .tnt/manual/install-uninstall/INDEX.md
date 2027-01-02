# Install and Uninstall Manual Index

This domain covers cross-platform software install, repair, and uninstall: Linux package managers (apt/dpkg, dnf/rpm, pacman, zypper, snap, Flatpak, AppImage), macOS Homebrew and app removal, Windows WinGet/Chocolatey/Scoop and uninstall entries, version managers and their cleanup, PATH conflicts, broken installs, permissions, leftover config and cache cleanup, disk space, and safe removal of services, containers, and packages with platform checklists.

## Pages

| Page | Title | Use when / symptoms |
| --- | --- | --- |
| [linux-package-managers](./linux-package-managers.md) | Linux Package Managers: Install, Repair, and Remove | `E: Unable to locate package`, `E: Unmet dependencies`, dnf/pacman/zypper dependency or signature errors, snap/Flatpak old revisions or data, AppImage won't run or remove, find which package owns a file |
| [macos-homebrew-and-apps](./macos-homebrew-and-apps.md) | macOS: Homebrew, App Bundles, Launch Agents, and Clean Removal | `brew doctor` warnings, `brew link` or permission errors, remove `.app` or `.pkg` app completely, LaunchAgents/LaunchDaemons still running, `pkgutil --forget`, Gatekeeper "cannot be verified" or "damaged" |
| [windows-winget-choco-scoop](./windows-winget-choco-scoop.md) | Windows: WinGet, Chocolatey, Scoop, and Uninstall Entries | `winget uninstall` fails, Settings > Apps entry won't uninstall or is orphaned, MSI error 1603/2502/2503, choco/scoop shims, registry `UninstallString`, Store app removal |
| [version-managers](./version-managers.md) | Version Managers: Install, Switch, Remove, and Clean Up | Remove old Node/Python/Go/Rust/Java/Ruby versions, uninstall nvm/fnm/mise/asdf/pyenv/uv/rustup/SDKMAN/rbenv/Volta, `nvm: command not found`, leftover toolchains and caches |
| [path-conflicts-and-wrong-binaries](./path-conflicts-and-wrong-binaries.md) | PATH Conflicts, Shadowed Binaries, and Wrong Versions | `which`/`type -a` shows wrong copy, `command not found` after install, works in terminal but not sudo/IDE/cron, two package managers installed the same tool, Windows `where.exe` and App Execution Aliases, `update-alternatives` |
| [broken-installs-and-repair](./broken-installs-and-repair.md) | Broken Installs and Repair: Interrupted Transactions, Dependencies, Libraries, and Permissions | `dpkg was interrupted`, `Could not get lock /var/lib/dpkg/lock-frontend`, `Sub-process /usr/bin/dpkg returned an error code (1)`, `EACCES`, root-owned cache files, missing `libfoo.so`, broken symlinks, `NO_PUBKEY`, MSI repair, `brew missing` |
| [leftovers-disk-space-and-cleanup](./leftovers-disk-space-and-cleanup.md) | Leftover Config, Caches, and Disk Space Cleanup | Disk full or `No space left on device`, `df` 100% or inodes exhausted, `dpkg` `rc` packages, old kernels, snap revisions, Flatpak unused runtimes, Homebrew cache, Docker prune, journald vacuum, `~/Library` and `AppData` leftovers |
| [uninstall-checklists-and-services](./uninstall-checklists-and-services.md) | Safe Uninstall Checklists: Services, Containers, Packages, and Platform Removal | Full decommissioning runbook, stop/remove systemd units, timers, launchd agents, Windows services and scheduled tasks, Docker Compose `down -v`, volumes, firewall rules, reverse proxy, certbot certificates, users and env vars |

## Symptoms and keywords

### Linux package managers (apt, dnf, pacman, zypper, snap, Flatpak, AppImage)

- `E: Unable to locate package`, `E: Unmet dependencies. Try 'apt --fix-broken install'`, `Sub-process /usr/bin/dpkg returned an error code (1)`, `dpkg was interrupted`, `Could not get lock /var/lib/dpkg/lock-frontend`, `NO_PUBKEY`, `404 Not Found`, `apt-mark hold`, `apt purge` vs `apt remove`, `apt autoremove --purge`, `apt modernize-sources`, `dpkg -S`, `dpkg -L`, `apt-cache policy`, `apt-cache rdepends`, `apt why`, `apt why-not`, `apt history-list`, `apt history-undo`
- `dnf remove`, `dnf autoremove`, `dnf history undo`, `dnf check`, `dnf provides`, `rpm -qf`, `rpm -ql`, `rpm -Va`, `dnf5`, `kernel-core`, `installonly_limit`
- `pacman -Syu`, `pacman -Rns`, `pacman -Qo`, `pacman -Qdtq`, `pacman -Sc`, `pacman -Scc`, `paccache`, `pacman-key`, `archlinux-keyring`, `exists in filesystem`, `db.lck`
- `zypper install`, `zypper rm -u`, `zypper verify`, `zypper dup`, `zypper clean -a`, `zypper packages --orphaned`
- `snap remove --purge`, `snap list --all`, `snap set system refresh.retain=2`, `snap saved`, `snap restore`, `snap forget`, disabled revisions, `/var/lib/snapd/snaps`
- `flatpak uninstall --unused`, `flatpak uninstall --delete-data`, `flatpak repair`, `flatpak list --columns=application,size`, `flatpak override`, `~/.var/app`, `libfuse2t64`, `--appimage-extract-and-run`, AppImage desktop entry
- 安装软件, 卸载软件, 卸载残留, 依赖冲突, 修复 dpkg, 更换软件源, 签名错误, 清理旧内核, 删除 snap 旧版本, 卸载 flatpak

### macOS (Homebrew, apps, launchd)

- `brew uninstall`, `brew uninstall --cask`, `brew uninstall --zap`, `brew autoremove`, `brew cleanup --prune=all`, `brew doctor`, `brew missing`, `brew link --overwrite`, `brew reinstall`, `brew update-reset`, `brew leaves`, `brew uses --installed`, `brew bundle dump`, `brew bundle cleanup`, `brew services stop`, `brew services cleanup`, `brew shellenv`, `/opt/homebrew`, `/usr/local`, Rosetta, Apple Silicon, Intel
- `Could not symlink`, `Permission denied` under Homebrew prefix, `xcode-select`, Command Line Tools, `xattr -dr com.apple.quarantine`, `spctl`, "cannot be opened because the developer cannot be verified", "is damaged and can't be opened"
- `/Applications`, `~/Applications`, `.app` bundle, `CFBundleIdentifier`, `mdls`, `pkgutil --pkgs`, `pkgutil --files`, `pkgutil --forget`, `pkgutil --pkg-info`, `.pkg` receipt, vendor uninstaller
- `launchctl list`, `launchctl bootout`, `launchctl bootstrap`, `launchctl print`, `~/Library/LaunchAgents`, `/Library/LaunchAgents`, `/Library/LaunchDaemons`, `/Library/PrivilegedHelperTools`, login items, system extensions
- `~/Library/Application Support`, `~/Library/Caches`, `~/Library/Preferences`, `~/Library/Containers`, `~/Library/Group Containers`, `~/Library/Saved Application State`, `~/Library/Logs`
- 卸载 Mac 软件, 删除应用残留, 清理 LaunchAgent, 删除 pkg 安装包, brew 卸载, brew 权限错误, 无法打开应用, 应用已损坏

### Windows (WinGet, Chocolatey, Scoop, MSI, Store)

- `winget install`, `winget upgrade --all`, `winget uninstall --id ... -e`, `winget list`, `winget repair`, `winget pin`, `winget export`, `winget import`, `winget source reset --force`, `winget source update`, `0x8a15000f`, portable packages, `%LOCALAPPDATA%\Microsoft\WinGet\Packages`, `%LOCALAPPDATA%\Microsoft\WinGet\Links`
- `choco install`, `choco uninstall`, `choco upgrade`, `choco list`, `choco search`, `choco pin`, `choco outdated`, `--remove-dependencies`, `C:\ProgramData\chocolatey`, `chocolatey.log`, shim, `choco install --force`
- `scoop uninstall --purge`, `scoop cleanup *`, `scoop cache rm *`, `scoop checkup`, `scoop reset`, `scoop hold`, `scoop bucket`, `~/scoop/persist`, `~/scoop/shims`, `--global`
- Settings > Apps, `appwiz.cpl`, registry `Uninstall`, `HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall`, `WOW6432Node`, `HKCU`, `DisplayName`, `UninstallString`, `QuietUninstallString`, `InstallLocation`, `Get-Package`, `Get-CimInstance Win32_Product` (avoid), orphaned uninstall entry
- `msiexec /x`, `msiexec /fa`, `msiexec /qn`, `/L*v`, error `1603`, error `2502`, error `2503`, `C:\Windows\Installer`, `C:\ProgramData\Package Cache`, `Get-AppxPackage`, `Remove-AppxPackage`, `Reset-AppxPackage`, `Remove-AppxProvisionedPackage`
- `where.exe`, `Get-Command -All`, `%APPDATA%`, `%LOCALAPPDATA%`, `%PROGRAMDATA%`, `%TEMP%`, `reg export`, `reg import`, `Remove-Item -WhatIf`, `setx` truncation, `[Environment]::SetEnvironmentVariable`, App Execution Aliases, `%LOCALAPPDATA%\Microsoft\WindowsApps`
- 卸载软件, 卸载残留, 删除注册表卸载项, winget 卸载失败, 安装包错误 1603, 2502, 2503, 清理 AppData, 清理 C 盘, 修复安装

### Version managers, PATH conflicts, and permissions

- `nvm install`, `nvm use`, `nvm uninstall`, `nvm alias default`, `nvm cache clear`, `NVM_DIR`, `nvm: command not found`, `fnm env`, `fnm uninstall`, `FNM_DIR`, `mise uninstall`, `mise prune`, `mise cache clear`, `mise doctor`, `mise activate`, `asdf uninstall`, `asdf plugin remove`, `asdf set --home`, `asdf reshim`, `.tool-versions`
- `pyenv uninstall`, `pyenv versions`, `pyenv rehash`, `PYENV_ROOT`, `pyenv virtualenv-delete`, `uv python uninstall`, `uv python list`, `uv tool uninstall`, `uv cache prune`, `uv cache clean`, `UV_PYTHON_INSTALL_DIR`, `rustup toolchain uninstall`, `rustup component remove`, `rustup self uninstall`, `~/.rustup`, `~/.cargo`, `cargo install --list`
- `go env GOROOT GOPATH GOMODCACHE GOCACHE GOTOOLCHAIN`, `go clean -cache`, `go clean -modcache`, `/usr/local/go`, `~/sdk/go1.26.8`, `sdk uninstall java`, `sdk flush archives`, `~/.sdkman`, `rbenv uninstall`, `rbenv rehash`, `~/.rbenv`, `volta uninstall`, `nvm-windows`, `nvm root`
- `type -a`, `command -v`, `which -a`, `hash -r`, `echo $PATH`, `PATH` order, shadowed binary, wrong version, `sudo` `secure_path`, `sudo: command not found`, `update-alternatives --config`, `update-alternatives --display`, `/etc/alternatives`, shim, `environment.d`, `launchctl getenv PATH`, `path_helper`, `/etc/paths.d`
- `EACCES: permission denied`, root-owned files, `sudo npm install -g`, `sudo chown -R "$USER"`, `chmod -R 777` mistake, `namei -l`, `lsattr`, `chattr -i`, `getfacl`, `setfacl`, `umask`, read-only filesystem, `Operation not permitted`
- 版本管理器, 卸载 node 旧版本, 卸载 python 版本, 清理 nvm, 清理 pyenv, 清理 rustup, 切换版本, 环境变量冲突, PATH 顺序, 命令找不到, 权限不足, 文件属主 root

### Broken installs, leftovers, disk space, and uninstall checklists

- `ldd`, `error while loading shared libraries`, `cannot open shared object file`, `ldconfig`, `apt-file`, `dnf provides`, `pacman -F`, `otool -L`, broken symlink, `find -type l ! -exec test -e`, `/usr/local/lib`, `LD_LIBRARY_PATH`
- `df -h`, `df -i`, inode exhausted, `No space left on device`, `du -xh -d 1`, `ncdu`, `lsof +L1`, deleted-but-open files, `journalctl --disk-usage`, `journalctl --vacuum-size`, `/var/log/journal`, `/var/cache/apt/archives`, `/var/cache/dnf`, `/var/cache/pacman/pkg`, `~/Library/Caches`, `AppData`, `cleanmgr`, `Dism /Online /Cleanup-Image /StartComponentCleanup`, WinSxS, `C:\Windows\Installer` (never delete)
- `docker system df`, `docker system prune`, `docker image prune -a`, `docker builder prune`, `docker volume prune`, `docker volume prune -a`, `docker compose down -v`, `docker compose down --rmi all`, `podman system reset`, `/var/lib/docker`, `docker system prune --volumes`
- `systemctl list-units`, `systemctl list-unit-files`, `systemctl list-timers --all`, `systemctl cat`, `systemctl disable --now`, `systemctl daemon-reload`, `systemctl reset-failed`, `systemctl --user`, `/etc/systemd/system`, `crontab -l`, `/etc/cron.d`, `launchctl bootout`, `sc.exe delete`, `Stop-Service`, `Unregister-ScheduledTask`, `Get-NetFirewallRule`, `ufw status`, `firewall-cmd`, `certbot certificates`, `certbot delete`, `nginx -t`, `userdel -r`, `/etc/apt/keyrings`, `/etc/apt/sources.list.d`
- 磁盘满了, 清理缓存, 卸载残留文件, 清理旧内核, 清理 docker, 清理日志, 删除服务, 删除定时任务, 卸载检查清单, 停用服务, 清理证书, 删除用户, 清理环境变量

### Tools and commands quick list

- Package managers: `apt`, `apt-get`, `dpkg`, `apt-mark`, `apt-cache`, `apt-file`, `dnf`, `rpm`, `pacman`, `paccache`, `zypper`, `snap`, `flatpak`, `brew`, `winget`, `choco`, `scoop`, `msiexec`, `pkgutil`, `launchctl`, `Dism`, `cleanmgr`
- Version managers: `nvm`, `fnm`, `mise`, `asdf`, `pyenv`, `uv`, `rustup`, `cargo`, `go`, `sdk`, `rbenv`, `volta`, `nvm-windows`
- System tools: `systemctl`, `journalctl`, `crontab`, `update-alternatives`, `ldconfig`, `ldd`, `otool`, `lsof`, `fuser`, `ss`, `df`, `du`, `find`, `stat`, `namei`, `lsattr`, `chattr`, `getfacl`, `setfacl`, `getent`, `userdel`, `certbot`, `docker`, `docker compose`, `podman`, `helm`, `kubectl`, `reg export`, `reg import`, `sc.exe`, `Get-Service`, `Get-ScheduledTask`, `Get-AppxPackage`, `Remove-Item -WhatIf`

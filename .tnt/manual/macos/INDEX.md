---
title: macOS Manual Index
domain: macos
tags: [macos, index, homebrew, zsh, xcode, permissions, gatekeeper, launchd, apfs, rosetta, docker, orbstack]
symptoms:
  - "brew: command not found or brew install fails on Apple Silicon"
  - "zsh: command not found: node, java, python3, or go"
  - "xcode-select: error: no developer tools were found"
  - "Operation not permitted or app cannot be opened because the developer cannot be verified"
  - "Address already in use or a launchd service keeps restarting"
  - "No space left on device or Disk Utility reports purgeable space"
  - "leftover files after uninstalling a macOS app"
risk: low
---

# macOS Manual Index

macOS development and operations for Apple Silicon and Intel Macs: Homebrew, zsh and PATH, Xcode Command Line Tools, permissions and privacy controls, Gatekeeper and quarantine, ports and processes, launchd, APFS storage, uninstall leftovers, Rosetta, language runtimes, Docker/OrbStack, and cleanup.

Use the symptom groups below to pick one page, then run its **30-second triage** before changing anything. Commands that can destroy data or break a working system are marked **DANGER**.

## Pages

| Page | Title | Use when / symptoms |
| --- | --- | --- |
| [homebrew-and-architecture.md](./homebrew-and-architecture.md) | Homebrew and Apple Silicon vs Rosetta | `brew: command not found`, wrong Homebrew prefix, `Bad CPU type in executable`, mixed `/usr/local` and `/opt/homebrew`, `brew doctor` warnings, `brew install` or `brew link` failures, slow or broken upgrades, casks, Rosetta installation and architecture checks |
| [zsh-path-and-runtimes.md](./zsh-path-and-runtimes.md) | zsh Startup, PATH, and Java/Node/Python/Go Runtimes | `zsh: command not found`, PATH changes ignored, duplicate PATH entries, wrong `java`/`node`/`python3`/`go` picked up, Apple stub `/usr/bin/java`, login vs non-login shells, nvm/pyenv/uv/Go PATH, Apple Silicon vs x86_64 runtime mismatch |
| [xcode-clt-and-build-tools.md](./xcode-clt-and-build-tools.md) | Xcode Command Line Tools, xcode-select, and Build Failures | `xcode-select: error: no developer tools were found`, `command line tools are already installed`, missing headers or SDK, `xcrun: error: invalid active developer path`, license not accepted, `clang`/`ld`/`make` failures, SDK path and architecture checks |
| [permissions-privacy-gatekeeper.md](./permissions-privacy-gatekeeper.md) | Permissions, Privacy (TCC), Gatekeeper, and Quarantine | `Operation not permitted`, `Permission denied`, Full Disk Access prompts, Terminal blocked from `~/Documents` or `~/Library`, `app is damaged and can't be opened`, unidentified developer, quarantine xattr, codesign/spctl failures, ACLs and file flags |
| [ports-processes-launchd.md](./ports-processes-launchd.md) | Ports, Processes, launchd, and Docker/OrbStack | `EADDRINUSE` / `Address already in use`, port 3000/5000/8080 occupied, AirPlay Receiver on port 5000, process will not die, runaway CPU, launchd agent or daemon not starting, `brew services`, Docker/OrbStack port and VM issues, unified log queries |
| [disk-apfs-uninstall-cleanup.md](./disk-apfs-uninstall-cleanup.md) | Disk, APFS, Uninstall Leftovers, and Performance Cleanup | `No space left on device`, `df` and Finder disagree, purgeable space, APFS and Time Machine local snapshots, full disk, caches and Xcode/Docker/OrbStack data, removing apps and leftover launch agents/receipts, slow Mac, memory pressure and swap |

## Symptoms and keywords

### Homebrew, architecture, and Rosetta

- Errors: `zsh: command not found: brew`, `Bad CPU type in executable`, `Cannot install under Rosetta 2 in ARM default prefix (/opt/homebrew)`, `Error: Cannot link ...`, `Permission denied` on `/usr/local`, `brew doctor` warnings, `No such file or directory` for an installed binary
- Tools: `brew --prefix`, `brew config`, `brew doctor`, `brew list --versions`, `brew leaves`, `brew outdated`, `brew upgrade`, `brew reinstall`, `brew link`/`unlink`, `brew cleanup`, `brew autoremove`, `brew services`, `uname -m`, `arch`, `sysctl -n sysctl.proc_translated`, `softwareupdate --install-rosetta`, `arch -x86_64`, `arch -arm64`
- Concepts: Apple Silicon `arm64` vs Intel `x86_64`, `/opt/homebrew` vs `/usr/local`, Rosetta 2 translation, universal vs single-architecture binaries, native shell vs translated shell, Homebrew bottles, taps, casks, keg-only formulae
- Chinese: Homebrew 安装失败、brew 命令找不到、Apple Silicon、M 系列芯片、Rosetta、架构不匹配、Intel 与 ARM、brew doctor 报错、brew link 失败、软件包升级失败、Homebrew 路径

### zsh, PATH, and language runtimes

- Errors: `zsh: command not found: node`, `zsh: command not found: java`, `zsh: command not found: python3`, `zsh: command not found: go`, `The operation couldn't be completed. Unable to locate a Java Runtime`, wrong version selected, command works in one terminal but not another or not in scripts/IDE
- Tools: `echo $SHELL`, `dscl . -read ~ UserShell`, `chsh -s /bin/zsh`, `print -l $path`, `typeset -U path PATH`, `whence -v`, `type -a`, `hash -r`, `rehash`, `/usr/libexec/path_helper`, `java -version`, `/usr/libexec/java_home -V`, `JAVA_HOME`, `node -v`, `nvm`, `corepack`, `which -a python3`, `python3 --version`, `uv`, `pyenv`, `go version`, `go env GOROOT GOPATH GOMODCACHE`, `go env -w`
- Files: `/etc/zshenv`, `/etc/zprofile`, `/etc/zshrc`, `/etc/zlogin`, `/etc/paths`, `/etc/paths.d/`, `~/.zshenv`, `~/.zprofile`, `~/.zshrc`, `~/.zlogin`, `~/.zlogout`
- Chinese: zsh 配置、环境变量不生效、PATH 不生效、命令找不到、Java 版本切换、Node 版本、Python 版本、Go 环境、终端和 IDE 版本不一致、shell 配置文件顺序、重复 PATH

### Xcode Command Line Tools and builds

- Errors: `xcode-select: error: no developer tools were found`, `xcode-select: error: command line tools are already installed`, `xcrun: error: invalid active developer path`, `Agreeing to the Xcode/iOS license requires admin privileges`, `fatal error: 'stdio.h' file not found`, `ld: library not found`, `clang: error: unsupported option`, `unable to find utility`, SDK or deployment target mismatch
- Tools: `xcode-select -p`, `xcode-select --install`, `sudo xcode-select --switch`, `xcodebuild -version`, `xcodebuild -showsdks`, `sudo xcodebuild -license accept`, `sudo xcodebuild -runFirstLaunch`, `xcrun --find clang`, `xcrun --show-sdk-path`, `clang --version`, `pkgutil --pkg-info=com.apple.pkg.CLTools_Executables`, `softwareupdate --list`
- Chinese: Xcode 命令行工具、xcode-select 报错、缺少头文件、SDK 找不到、编译器报错、xcrun 无效路径、Xcode 许可协议、CLT 更新、构建工具丢失、clang 找不到

### Permissions, privacy, Gatekeeper, quarantine

- Errors: `Operation not permitted`, `Permission denied`, `zsh: permission denied`, `The file "..." couldn't be opened because you don't have permission to view it`, `"App" is damaged and can't be opened. You should move it to the Trash`, `cannot be opened because the developer cannot be verified`, `code object is not signed at all`, `spctl: rejected`
- Tools: `ls -leO@`, `stat -f '%Sp %Su:%Sg %N'`, `chmod`, `chown`, `xattr -l`, `xattr -p com.apple.quarantine`, `xattr -d com.apple.quarantine`, `xattr -dr`, `codesign -dv --verbose=4`, `codesign --verify --deep --strict`, `spctl -a -vvv -t exec`, `spctl --status`, `csrutil status`, `tccutil reset`, System Settings → Privacy & Security, Full Disk Access, Files and Folders, Automation, Accessibility
- Concepts: POSIX mode bits, ACL entries, `uchg`/`schg` flags, quarantine attribute, notarization, hardened runtime, ad-hoc signing, TCC database, Full Disk Access for terminals and editors, SIP
- Chinese: 权限不足、拒绝访问、Operation not permitted、隐私权限、完全磁盘访问权限、无法打开应用、应用已损坏、无法验证开发者、隔离属性、quarantine、Gatekeeper、签名验证、TCC 重置、chmod、chown

### Ports, processes, launchd, Docker/OrbStack

- Errors: `EADDRINUSE`, `listen EADDRINUSE: address already in use :::3000`, `Address already in use`, `Port 5000 is in use`, `Operation not permitted` when binding a low port, process ignores `kill`, `launchctl: service not found`, `Bootstrap failed: 5: Input/output error`, `Load failed: 5: Input/output error`, service exits repeatedly, Docker/OrbStack container cannot bind host port
- Tools: `lsof -nP -iTCP:PORT -sTCP:LISTEN`, `lsof -nP -i :PORT`, `ps -p PID -o pid,ppid,user,%cpu,%mem,etime,command`, `pgrep -ifl`, `kill -TERM`, `kill -KILL`, `top -l 1 -o cpu -n 10`, `launchctl list`, `launchctl print gui/$(id -u)/LABEL`, `launchctl bootstrap`, `launchctl bootout`, `launchctl kickstart -k`, `plutil -lint`, `brew services list`, `log show --last 10m --predicate`, `docker ps`, `docker compose ps`, `docker port`, `docker context ls`, `orb status`
- Files: `~/Library/LaunchAgents/`, `/Library/LaunchAgents/`, `/Library/LaunchDaemons/`, `/System/Library/LaunchDaemons/`, `~/Library/Logs/`, `/Library/Logs/`, `/var/log/system.log`, macOS AirPlay Receiver on port 5000
- Chinese: 端口被占用、端口冲突、进程杀不掉、强制结束进程、launchd 服务、开机自启、后台服务、服务不断重启、日志查看、Docker 端口冲突、OrbStack、5000 端口被占用、AirPlay 接收器

### Disk, APFS, uninstall, and performance

- Errors: `No space left on device`, `ENOSPC`, `write failed: No space left on device`, Finder shows free space but commands fail, `Disk Utility` First Aid errors, purgeable space not reclaimed, uninstall left launch agents or daemons, Mac slow or fans loud, apps killed by memory pressure
- Tools: `df -h`, `df -h /System/Volumes/Data`, `diskutil list`, `diskutil info /`, `diskutil apfs list`, `diskutil apfs listSnapshots /`, `tmutil listlocalsnapshots /`, `tmutil thinlocalsnapshots`, `du -xh -d 1 ~/Library`, `lsof +L1`, `mdfind`, `pkgutil --pkgs`, `pkgutil --files`, `pkgutil --forget`, `xcrun simctl delete unavailable`, `docker system df`, `docker system prune`, `vm_stat`, `sysctl vm.swapusage`, `memory_pressure`, `pmset -g assertions`
- Directories: `~/Library/Caches`, `~/Library/Logs`, `~/Library/Application Support`, `~/Library/Containers`, `~/Library/Group Containers`, `~/Library/Developer/Xcode/DerivedData`, `~/Library/Developer/CoreSimulator`, `/Library/Application Support`, `/Library/LaunchDaemons`, `/Library/PrivilegedHelperTools`
- Chinese: 磁盘满了、空间不足、APFS、可清除空间、purgeable、本地快照、时间机器快照、卸载残留、彻底卸载、缓存清理、Xcode 缓存、Docker 占用空间、电脑变慢、内存压力、swap、交换分区

## High-frequency error quick map

| Error / symptom | First check | Page |
| --- | --- | --- |
| `zsh: command not found: brew` | `uname -m`, `ls /opt/homebrew/bin/brew /usr/local/bin/brew`, inspect `~/.zprofile` | [homebrew-and-architecture.md](./homebrew-and-architecture.md) |
| `Bad CPU type in executable` | `uname -m`, `file "$(command -v TOOL)"`, `arch`, `sysctl -n sysctl.proc_translated` | [homebrew-and-architecture.md](./homebrew-and-architecture.md) |
| `zsh: command not found: node/java/python3/go` | `zsh -lic 'echo $PATH'`, `type -a NAME`, `print -l $path` | [zsh-path-and-runtimes.md](./zsh-path-and-runtimes.md) |
| `xcode-select: error: no developer tools were found` | `xcode-select -p`, `pkgutil --pkg-info=com.apple.pkg.CLTools_Executables` | [xcode-clt-and-build-tools.md](./xcode-clt-and-build-tools.md) |
| `fatal error: 'stdio.h' file not found` | `xcrun --show-sdk-path`, `clang --version`, `xcode-select -p` | [xcode-clt-and-build-tools.md](./xcode-clt-and-build-tools.md) |
| `Operation not permitted` in Terminal | `ls -leO@ ~/Documents`, System Settings → Privacy & Security → Full Disk Access | [permissions-privacy-gatekeeper.md](./permissions-privacy-gatekeeper.md) |
| `"App" is damaged and can't be opened` | `xattr -l /Applications/App.app`, `codesign --verify --deep --strict /Applications/App.app`, `spctl -a -vvv -t exec /Applications/App.app` | [permissions-privacy-gatekeeper.md](./permissions-privacy-gatekeeper.md) |
| `EADDRINUSE` / `Address already in use` | `lsof -nP -iTCP:PORT -sTCP:LISTEN`; for port 5000 check AirPlay Receiver | [ports-processes-launchd.md](./ports-processes-launchd.md) |
| launchd job will not start or keeps restarting | `plutil -lint PLIST`, `launchctl print gui/$(id -u)/LABEL`, `log show --last 10m` | [ports-processes-launchd.md](./ports-processes-launchd.md) |
| `No space left on device` | `df -h /System/Volumes/Data`, `diskutil apfs listSnapshots /`, `du -xh -d 1 ~/Library` | [disk-apfs-uninstall-cleanup.md](./disk-apfs-uninstall-cleanup.md) |
| App removed but helper or login item remains | `launchctl list`, `pkgutil --pkgs`, `mdfind`, `brew list --cask` | [disk-apfs-uninstall-cleanup.md](./disk-apfs-uninstall-cleanup.md) |

## Related manual pages

- [macOS: Homebrew, App Bundles, Launch Agents, and Clean Removal](../install-uninstall/macos-homebrew-and-apps.md) — install/uninstall-focused companion page
- [TNT Engineering Manual](../INDEX.md) — root index and other domains

---
title: WSL 2 and Docker Desktop on Windows
domain: windows
tags: [wsl, wsl2, docker-desktop, wslconfig, wsl.conf, vmmem, vhdx, mirrored-networking, systemd, virtualization, docker-pipe, dockerDesktopLinuxEngine, portproxy]
symptoms:
  - "wsl --install fails with 0x80370102 / 0x8007019e / 0x80070003"
  - "WSL is slow, npm install or git status crawls under /mnt/c, or VmmemWSL uses gigabytes of RAM"
  - "ext4.vhdx keeps growing after deleting files inside WSL"
  - "error during connect: open //./pipe/dockerDesktopLinuxEngine: The system cannot find the file specified"
  - "Docker Desktop is unable to start, engine keeps starting, or docker is not recognized in PowerShell or WSL"
  - "WSL localhost works on Windows but another machine cannot connect to a WSL or Docker service"
  - "docker login fails with docker-credential-desktop / wincred not found"
risk: medium
---

# WSL 2 and Docker Desktop on Windows

## When to use

Use this page to install or repair WSL 2, tune its memory, disk, filesystem, and network behavior, run Docker Desktop on the WSL 2 backend, and diagnose Docker engine, named-pipe, WSL integration, and port-forwarding failures.

## 30-second triage

1. Check WSL and distribution state:
   ```powershell
   wsl --version
   wsl --list --verbose
   wsl --status
   ```
   Healthy: `wsl --version` prints WSL version 2.x, kernel version, and Windows version; `wsl -l -v` shows your distro with `VERSION 2`. Older inbox WSL has no `--version`; use `wsl --status` and plan `wsl --update`.
2. Check Docker Desktop and the engine context:
   ```powershell
   docker context ls
   docker version
   Get-Service com.docker.service | Format-List Name, Status, StartType
   Get-Process *docker* -ErrorAction SilentlyContinue | Select-Object Name, Id
   ```
   Healthy: `desktop-linux` is the active context (`*`), `docker version` shows both `Client` and `Server: Docker Desktop`, and `com.docker.service` is `Running`. `open //./pipe/dockerDesktopLinuxEngine: The system cannot find the file specified` means the Linux engine is not running.
3. Check virtualization and resource usage:
   ```powershell
   Get-ComputerInfo -Property HyperVisorPresent, HyperVRequirementVirtualizationFirmwareEnabled
   Get-Process Vmmem* -ErrorAction SilentlyContinue | Select-Object Name, @{n='MemMB';e={[int]($_.WS/1MB)}}
   Get-ChildItem "$env:LOCALAPPDATA\Docker\wsl" -Recurse -Filter *.vhdx -ErrorAction SilentlyContinue | Select-Object FullName, @{n='GB';e={[math]::Round($_.Length/1GB,2)}}
   ```
   Healthy: `HyperVisorPresent : True` and firmware virtualization enabled; `VmmemWSL` stays under your configured limit; VHDX sizes are stable.
4. Decision: WSL install/virtualization error → Root cause; slow files or memory → tuning; Docker pipe/engine error → Docker repair; LAN access → networking section; disk growth → Safe default cleanup.

## Stop the bleeding

- `wsl --shutdown` stops all running distributions and the WSL 2 VM (Docker Desktop's Linux engine stops with it). Save work in Linux processes first; restart Docker Desktop afterwards.
- **DANGER:** `wsl --unregister <distro>` deletes the distribution's entire filesystem and cannot be undone. Export first:
  ```powershell
  wsl --export Ubuntu D:\backup\ubuntu-$(Get-Date -Format yyyyMMdd).tar
  ```
- **DANGER:** do not delete `ext4.vhdx`, `%LOCALAPPDATA%\Docker\wsl`, or `docker_data.vhdx` while WSL or Docker is running; you can corrupt the virtual disks. Stop them (`wsl --shutdown`, quit Docker Desktop) first.
- **DANGER:** Docker Desktop → Troubleshoot → "Clean / Purge data" and "Reset to factory defaults" delete containers, images, and volumes. Back up named volumes first if they hold data.
- Do not edit `.wslconfig` and expect changes without `wsl --shutdown`; WSL reads the file when the VM starts.

## Root cause and investigation

### How WSL 2 and Docker Desktop fit together

- WSL 2 runs a real Linux kernel in a lightweight VM managed by Windows. It needs the **Virtual Machine Platform** feature and CPU virtualization enabled in firmware (or nested virtualization inside a VM). WSL 1 is a syscall translation layer: fine for simple Linux commands on Windows files, but slower for heavy I/O and not used by Docker Desktop.
- Docker Desktop with the WSL 2 backend runs a `docker-desktop` distribution for the engine and stores data in a separate VHDX under `%LOCALAPPDATA%\Docker\wsl`. The Windows `docker.exe` CLI talks to the engine through the named pipe `\\.\pipe\dockerDesktopLinuxEngine` using the `desktop-linux` context. The `com.docker.service` Windows service (SYSTEM) performs privileged setup; the Docker Desktop app itself must be running for the engine to run.
- Docker Desktop → Settings → Resources → WSL Integration injects the `docker` CLI into selected WSL distributions. Without the toggle, `docker` inside WSL says command not found even though Windows `docker` works.

### Install and virtualization failures

```powershell
# Elevated: check optional features and install WSL
Get-WindowsOptionalFeature -Online -FeatureName VirtualMachinePlatform, Microsoft-Windows-Subsystem-Linux | Select-Object FeatureName, State
wsl --install
wsl --list --online
wsl --install -d Ubuntu-24.04
```

- `0x80370102` ("Please enable the Virtual Machine Platform Windows feature and ensure virtualization is enabled in the BIOS"): enable Intel VT-x / AMD-V / SVM in UEFI firmware, enable the `VirtualMachinePlatform` feature (`dism.exe /online /enable-feature /featurename:VirtualMachinePlatform /all /norestart`), and reboot. Inside a VM, enable nested virtualization on the hypervisor.
- `0x8007019e`: the Windows Subsystem for Linux optional component is not enabled — enable `Microsoft-Windows-Subsystem-Linux` or rerun `wsl --install` elevated.
- `0x80070003`: WSL distributions must live on the system drive (usually `C:`); check Settings → System → Storage → Where new content is saved.
- `wsl --install` enables features and installs Ubuntu; a reboot is usually required. `wsl --install --no-distribution` prepares WSL for Docker Desktop only. `wsl --update` updates WSL itself; `wsl --update --web-download` bypasses the Store when it is blocked.
- `wsl --set-default-version 2` sets the default for new distros; convert an existing distro with `wsl --set-version Ubuntu 2` (it takes time and is best done with `wsl --shutdown` first).

### Filesystem performance and path translation

- `/mnt/c` is served through a 9P protocol layer and is dramatically slower than Linux ext4 for many small files (git status, npm/pnpm install, Go builds, file watchers). Keep repositories in the Linux home directory (`~/src/...`, stored inside `ext4.vhdx`) and build there. Access them from Windows through `\\wsl.localhost\Ubuntu\home\<user>\src` (or `\\wsl$\Ubuntu\...`).
- File change notifications (inotify) do not fire reliably on `/mnt/c`; bundlers inside WSL watching Windows folders need polling. VS Code with the WSL extension (`code .` from inside the distro) keeps the workspace in Linux and avoids the issue.
- Windows tools are reachable from WSL through interop (`explorer.exe .`, `code .`) because `appendWindowsPath=true`. If WSL startup is slow because the Windows PATH is long, set `[interop] appendWindowsPath=false` in `/etc/wsl.conf` and call Windows tools by full path (`/mnt/c/...`).
- Windows ACLs still apply on `/mnt/c`: `chmod`/`chown` do not change Windows permissions unless DrvFs metadata is enabled, and files created there are owned by your Windows user.

### Memory and CPU limits

WSL 2 allocates up to 50% of host RAM (older builds capped at 8 GB) and returns memory lazily, which shows up as a large `VmmemWSL`/`Vmmem` process. Create or edit `%USERPROFILE%\.wslconfig`:

```ini
[wsl2]
memory=8GB
processors=4
swap=2GB
autoMemoryReclaim=gradual
```

- `autoMemoryReclaim` requires WSL 1.3.10+ (check `wsl --version`); values are `disabled`, `gradual`, and `dropcache`.
- After editing, run `wsl --shutdown`, wait a few seconds, then start the distro again. Confirm the limit inside WSL with `free -h` and `nproc`.
- Docker Desktop's VM is the WSL 2 VM, so `.wslconfig` limits apply to Docker too; Docker Desktop's own resource settings control CPU/memory hints and disk image location.

### WSL networking

- Default mode is NAT: Windows → WSL works through localhost forwarding for listening services; WSL → Windows uses the host address (`ip route show | grep -i default | awk '{ print $3 }'`); LAN → WSL needs a port proxy and firewall rule (see [Permissions, ACLs, Firewall, and Defender](./permissions-acls-firewall.md)).
- Mirrored mode (`networkingMode=mirrored` under `[wsl2]` in `.wslconfig`, Windows 11 22H2+ with WSL 2.0+) makes `localhost` bidirectional and lets LAN clients reach WSL services directly. Trade-off: ports bound in WSL and Windows share the same namespace, so binding 3000 in both conflicts.
- DNS issues behind VPNs or corporate proxies are often fixed by `dnsTunneling=true` and `autoProxy=true` in `[wsl2]`; run `wsl --shutdown` after changes.
- Check the distro IP with `wsl hostname -I` (from PowerShell) and inside WSL with `ip addr`; NAT IPs change across reboots.

### Docker Desktop engine and pipe failures

- `error during connect: ... open //./pipe/dockerDesktopLinuxEngine: The system cannot find the file specified` means the Docker Desktop app or its Linux engine is not running. Check `Get-Process *docker*`, `wsl -l -v` (a `docker-desktop` distro appears when the engine starts), and `docker context ls`.
- Repair sequence:
  1. Quit Docker Desktop from the tray, then `wsl --shutdown`.
  2. Start Docker Desktop from the Start menu and wait until the engine indicator is green (first start after `wsl --shutdown` can take a minute).
  3. `docker version` should show `Server: Docker Desktop`. If not, run `wsl --update`, restart the service `Restart-Service com.docker.service` (elevated), and retry.
  4. Check Docker Desktop → Settings → General → "Use the WSL 2 based engine" is enabled, and Settings → Resources → WSL Integration includes your distro.
  5. Inspect logs under `%LOCALAPPDATA%\Docker\log\host\` or use Settings → Troubleshoot → Get support / diagnostics bundle before resetting anything.
- `docker: command not found` in PowerShell: Docker Desktop is not installed or its `resources\bin` directory is missing from PATH; reinstall or repair Docker Desktop, then open a new terminal.
- `docker login` errors such as `exec: "docker-credential-desktop": executable file not found` or `docker-credential-wincred` missing: `%USERPROFILE%\.docker\config.json` names a `credsStore` that is not on PATH. With Docker Desktop, ensure `C:\Program Files\Docker\Docker\resources\bin` is on PATH and `"credsStore": "desktop"`; otherwise set `"credsStore": "wincred"` (built into Windows) and retry.
- `docker compose up` failing with `port is already allocated` or `bind: address already in use`: the host port is used by another process or container. Run `docker compose down`, check `Get-NetTCPConnection -LocalPort 3000`, and change the host port mapping if needed.
- Slow builds on Windows: avoid bind-mounting project files from `C:` into Linux containers (9P/network mount overhead); build inside WSL, use named volumes for caches such as `node_modules`, and add `.dockerignore` entries.

### Disk growth in WSL and Docker

- `ext4.vhdx` (WSL distro) and Docker's VHDX files grow on demand and do not shrink automatically when files are deleted inside Linux.
- WSL 2.0+: `wsl --manage Ubuntu --set-sparse true` enables sparse VHD, letting Windows reclaim freed blocks; run `wsl --shutdown` to apply.
- Older WSL: shut down WSL, then compact the disk with `diskpart`:
  ```text
  wsl --shutdown
  diskpart
  select vdisk file="C:\Users\<you>\AppData\Local\wsl\{GUID}\ext4.vhdx"
  attach vdisk readonly
  compact vdisk
  detach vdisk
  exit
  ```
  Find the exact path under `%LOCALAPPDATA%\wsl\` (or `%LOCALAPPDATA%\Packages\...\LocalState\` on older Store installs).
- Docker: `docker system df` shows images, containers, volumes, and build cache; `docker builder prune` and `docker image prune` reclaim space safely; `docker system prune` removes stopped containers, unused networks, and dangling images; `docker system prune -a` also removes unused images and `--volumes` removes named volumes (**DANGER**). To move Docker's disk image to another drive, use Settings → Resources → Advanced → Disk image location when available.

## Solutions

### Safe default

1. **Install or repair WSL** (elevated PowerShell, then reboot):
   ```powershell
   wsl --install
   # after reboot
   wsl --version
   wsl --set-default-version 2
   wsl --list --verbose
   ```
   Expected: Ubuntu (or your chosen distro) shows `VERSION 2` and starts with a Linux prompt.
2. **Fix Docker Desktop "pipe not found"**:
   ```powershell
   Get-Process *docker* -ErrorAction SilentlyContinue | Select-Object Name, Id
   wsl --shutdown
   Start-Process "C:\Program Files\Docker\Docker\Docker Desktop.exe"
   # wait until the tray icon shows the engine is running, then:
   docker context use desktop-linux
   docker version
   docker run --rm hello-world
   ```
   Expected: `docker version` lists Client and Server, and `hello-world` prints its greeting. If the engine still fails, run `wsl --update` and restart `com.docker.service` elevated.
3. **Tune WSL memory, CPU, and disk**:
   ```powershell
   notepad "$env:USERPROFILE\.wslconfig"   # add [wsl2] memory=8GB, processors=4, swap=2GB, autoMemoryReclaim=gradual
   wsl --shutdown
   wsl --manage Ubuntu --set-sparse true
   ```
   Start the distro and verify with `wsl -e free -h`, `wsl -e nproc`, and `wsl -e ps -p 1 -o comm=`.
4. **Enable systemd inside the distro** (needed by some services and tooling):
   ```ini
   # /etc/wsl.conf inside the distro
   [boot]
   systemd=true
   [user]
   default=lin
   ```
   Then `wsl --shutdown` from Windows and reopen the distro; `ps -p 1 -o comm=` should print `systemd`.
5. **Let LAN clients reach a WSL service**: use mirrored networking (`networkingMode=mirrored` in `.wslconfig`, then `wsl --shutdown`) on Windows 11 22H2+, or set up `netsh interface portproxy` plus a Private-profile firewall rule as shown in the firewall page.

### Alternatives and trade-offs

- **WSL 1** for simple Linux CLI usage on Windows files: no VM and no virtualization requirement, but slow syscalls on `/mnt/c`, no Docker backend, and no systemd. Not recommended for builds or containers.
- **Docker Desktop Hyper-V backend**: legacy alternative on Windows Pro/Enterprise when WSL 2 cannot be used; WSL 2 is the default and recommended backend.
- **Export/import to move a distro to another drive**: `wsl --export`, `wsl --unregister` (**DANGER**), `wsl --import Ubuntu D:\wsl\Ubuntu D:\backup\ubuntu.tar --version 2`; then set the default user in `/etc/wsl.conf` (imports default to root).
- **Podman Desktop or Rancher Desktop** as alternative container runtimes if Docker Desktop licensing or engine startup is a problem; commands differ slightly (`podman` vs `docker`).
- **`Optimize-VHD`** (Hyper-V PowerShell module, Pro/Enterprise) can compact a VHDX instead of `diskpart compact vdisk`; equivalent result, fewer editions supported.

## Verify the fix

```powershell
wsl --version
wsl -l -v
wsl -e uname -r
wsl -e free -h
docker context show
docker version
docker run --rm hello-world
docker compose ls
```

Passing result: distro `VERSION 2` and `Running`, `uname -r` prints a WSL kernel version, `free -h` shows the configured memory cap, `docker context show` prints `desktop-linux`, `docker version` shows both client and server, and `hello-world` exits `0`. Inside the distro, `docker ps` works when WSL Integration is enabled. For sparse disks, VHDX size drops after `wsl --shutdown`.

## Rollback and aftercare

- Revert `.wslconfig`: delete the file or remove the added keys, then `wsl --shutdown`. Revert sparse mode with `wsl --manage Ubuntu --set-sparse false`.
- Revert `/etc/wsl.conf` edits inside the distro (`sudo cp /etc/wsl.conf.bak /etc/wsl.conf`) and `wsl --shutdown`.
- To remove a distro permanently: export first, then `wsl --unregister <distro>` (**DANGER**); to remove WSL features entirely, disable `VirtualMachinePlatform` and `Microsoft-Windows-Subsystem-Linux` and reboot.
- Docker Desktop reset (Settings → Troubleshoot) deletes containers, images, and volumes; restore volumes from backups or rebuild from Dockerfiles and compose files. Keep project source in git, not only inside containers.
- Aftercare: keep WSL updated (`wsl --update`), cap memory in `.wslconfig` on 16 GB machines, run `docker system prune` periodically, and keep repos under `~/` rather than `/mnt/c`.

## Common mistakes

- Running `wsl --unregister` to "reset" Docker or a broken distro without exporting first.
- Deleting or moving VHDX files while WSL or Docker Desktop is running.
- Working on repositories under `/mnt/c` from WSL and blaming WSL for slow builds.
- Setting `memory=16GB` in `.wslconfig` without leaving RAM for Windows, or forgetting `wsl --shutdown` after edits.
- Disabling `appendWindowsPath` and then wondering why `code` or `explorer.exe` is missing inside WSL.
- Running Docker Desktop and a separately installed `dockerd` inside WSL at the same time; they conflict over sockets and ports.
- Expecting `docker` inside WSL without enabling WSL Integration for that distro.
- Using `localhost` from another machine; only mirrored networking or a port proxy exposes WSL services to the LAN.
- Running `docker system prune -a --volumes` to reclaim disk space and deleting database volumes.

## Official documentation

- [Basic commands for WSL](https://learn.microsoft.com/en-us/windows/wsl/basic-commands) — install, list, export/import, `--manage`, and shutdown commands.
- [Advanced settings configuration in WSL](https://learn.microsoft.com/en-us/windows/wsl/wsl-config) — `.wslconfig` and `wsl.conf` keys, the 8-second restart rule, and networking options.
- [Docker Desktop WSL 2 backend on Windows](https://docs.docker.com/desktop/features/wsl/) — prerequisites, WSL Integration, disk image location, and `autoMemoryReclaim` guidance.

## Related pages

- [Permissions, ACLs, Firewall, and Defender](./permissions-acls-firewall.md)
- [Processes, Services, Ports, and Performance](./processes-services-ports-performance.md)
- [Package Managers, Install/Uninstall, and Disk Cleanup](./package-managers-install-cleanup.md)
- [Long Paths, Encodings, and CRLF Line Endings](./long-paths-encoding-line-endings.md)

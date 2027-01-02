---
title: Package Managers, Install/Uninstall, and Disk Cleanup
domain: windows
tags: [winget, chocolatey, choco, scoop, install, uninstall, msiexec, msi, disk-cleanup, winsxs, dism, storage-sense, dev-drive, wsl-vhdx, docker-prune, temp-files]
symptoms:
  - "winget is not recognized, or winget fails with 0x80073D02 / Installer hash does not match / No installed package found"
  - "choco or scoop is not recognized after install, or installs fail with access denied / exit code 1603"
  - "an app cannot be uninstalled because files are in use, or uninstall leaves settings and services behind"
  - "msiexec returns 1603, 1618, or 3010 and the installer log is needed"
  - "C: drive is full, WinSxS or hiberfil.sys is huge, %TEMP% or caches grow to gigabytes"
  - "WSL ext4.vhdx or Docker Desktop disk image keeps growing after deleting files"
risk: medium
---

# Package Managers, Install/Uninstall, and Disk Cleanup

## When to use

Use this page to install developer software reproducibly with winget, Chocolatey, or Scoop, to run silent MSI/EXE installers, to remove applications cleanly including leftovers, and to reclaim disk space safely from Windows component stores, caches, WSL, and Docker.

## 30-second triage

1. See which package managers are available:
   ```powershell
   Get-Command winget, choco, scoop -ErrorAction SilentlyContinue | Format-Table Name, Source
   winget --version
   ```
   Healthy: at least `winget` (App Installer, built into Windows 10 1809+ and Windows 11) responds with `v1.x`. `choco` needs an elevated shell for installs; `scoop` is per-user and needs no admin.
2. Find what is installed and whether an update is waiting:
   ```powershell
   winget list; winget upgrade
   ```
   Expected: a table of installed packages; `winget upgrade` lists only packages with a newer manifest version.
3. Check disk usage before deciding what to clean:
   ```powershell
   Get-PSDrive C | Select-Object Name, @{n='UsedGB';e={[math]::Round($_.Used/1GB,1)}}, @{n='FreeGB';e={[math]::Round($_.Free/1GB,1)}}
   Get-ChildItem C:\ -Force -File | Sort-Object Length -Descending | Select-Object -First 8 Name, @{n='GB';e={[math]::Round($_.Length/1GB,2)}}
   ```
   Healthy: at least 10–15% free space. `hiberfil.sys` at roughly 40% of RAM and `pagefile.sys` are normal; `swapfile.sys` is small.
4. Decision: install/uninstall workflow → Solutions; MSI exit code → Root cause; low disk space → Safe default cleanup order; WSL/Docker growth → WSL and Docker cleanup.

## Stop the bleeding

- **DANGER:** never delete `C:\Windows\WinSxS`, `C:\Windows\Installer`, `C:\Program Files\WindowsApps`, or `C:\Windows\System32` by hand. These hold hard links, uninstall caches, and Store app payloads; deleting them breaks updates, repair, and uninstallers, and some cannot be recreated.
- **DANGER:** `wsl --unregister <distro>`, `docker system prune -a --volumes`, and `Dism /Online /Cleanup-Image /StartComponentCleanup /ResetBase` are irreversible for the data they remove. Read the section for each before running it.
- Save app configuration before uninstalling: copy `%APPDATA%\<Vendor>`, `%LOCALAPPDATA%\<Vendor>`, and project configs you edited by hand.
- Record the current state before cleanup: `winget export -o "$HOME\winget-packages-$(Get-Date -Format yyyyMMdd).json"` and `Get-PSDrive C | Select-Object Used, Free | Out-File "$HOME\disk-before-cleanup.txt"`.
- **DANGER:** `Get-CimInstance Win32_Product` is not a safe inventory command: it triggers MSI consistency checks and reconfiguration on every installed MSI, which can be slow and cause side effects. Use `winget list`, Settings → Apps, or the registry `Uninstall` keys instead.

## Root cause and investigation

### Choosing between winget, Chocolatey, and Scoop

| Manager | Install location | Admin needed | Best for | Watch out for |
| --- | --- | --- | --- | --- |
| winget | Varies per installer (per-user or machine) | Only for machine-scope MSI/EXE | MSI/EXE/Store apps, built-in, reproducible exports | `--scope` support depends on the manifest; some packages are user-scope only |
| Chocolatey | `C:\ProgramData\chocolatey` (shims in `bin`) | Yes for default installs | Many dev tools, Windows-wide setup, package scripts | Runs PowerShell install scripts; community packages vary in quality; machine-wide by default |
| Scoop | `%USERPROFILE%\scoop` (shims in `scoop\shims`) | No (unless `-g` global) | Portable CLI tools, user-level setups | Not for MSI-only apps; needs `git` and `7zip` for buckets; long paths still apply |

Pick one manager per tool. Installing the same tool with winget and Chocolatey leaves two shims and a PATH-order fight.

### winget behavior and common errors

```powershell
winget search --name "temurin" --source winget
winget show --id EclipseAdoptium.Temurin.21.JDK --source winget
winget list --id Git.Git
winget source list
winget source update
```

- `winget` missing: App Installer is absent (common on LTSC/Server images). Install App Installer from the Microsoft Store or the `winget-cli` GitHub releases, or repair it from an elevated PowerShell:
  ```powershell
  Install-PackageProvider -Name NuGet -Force | Out-Null
  Install-Module -Name Microsoft.WinGet.Client -Force -Repository PSGallery | Out-Null
  Repair-WinGetPackageManager -Force -Latest
  ```
- Logs are written to `%LOCALAPPDATA%\Packages\Microsoft.DesktopAppInstaller_8wekyb3d8bbwe\LocalState\DiagOutputDir`; append `--logs` or `--verbose-logs` to any command and run `winget --info` for paths.
- `0x80073D02`: the package or resources it modifies are in use. Close the app and its tray/background processes, stop its service, or reboot, then retry `winget upgrade --id <ID>`.
- `Installer hash does not match`: the downloaded installer differs from the manifest hash (stale manifest or tampered download). Run `winget source update` and retry; use `--ignore-security-hash` only after verifying the installer yourself — it is not recommended.
- `No installed package found matching input criteria`: the app was installed outside winget (plain MSI, Store, portable ZIP), or the ID differs. Check `winget list <query>` and the registry uninstall keys; use `--force` only to reinstall over an existing copy.
- `0x80070005` / access denied: run the shell elevated for `--scope machine`, or choose a user-scope package.
- Export/import for reproducible machines: `winget export -o packages.json`, then `winget import -i packages.json --accept-package-agreements --accept-source-agreements` on the new machine.

### Chocolatey and Scoop basics

```powershell
# Chocolatey: run from an elevated PowerShell
Set-ExecutionPolicy Bypass -Scope Process -Force
[System.Net.ServicePointManager]::SecurityProtocol = [System.Net.ServicePointManager]::SecurityProtocol -bor 3072
iex ((New-Object System.Net.WebClient).DownloadString('https://community.chocolatey.org/install.ps1'))
choco --version
choco install git 7zip -y
choco list
choco upgrade all -y
```

- Chocolatey logs to `C:\ProgramData\chocolatey\logs\chocolatey.log`; installed packages live under `C:\ProgramData\chocolatey\lib`; shims under `C:\ProgramData\chocolatey\bin`. If `choco` is not recognized in an already-open terminal, open a new elevated terminal (the installer updates the machine PATH).
- `choco pin -n <pkg>` freezes a package version during `choco upgrade all`. Exit code 1603 from an underlying MSI means the log names the MSI error and its `/L*v` log path.

```powershell
# Scoop: per-user, no admin
Set-ExecutionPolicy -ExecutionPolicy RemoteSigned -Scope CurrentUser
Invoke-RestMethod -Uri https://get.scoop.sh | Invoke-Expression
scoop install git 7zip
scoop bucket add extras
scoop list
scoop update *
scoop cleanup *
scoop checkup
```

- Scoop stores apps in `%USERPROFILE%\scoop\apps`, shims in `%USERPROFILE%\scoop\shims`, and persistent data in `%USERPROFILE%\scoop\persist`. `scoop uninstall <app>` removes the app; persisted data is kept for you to delete deliberately. `scoop reset <app>` recreates shims if another tool shadowed them.

### MSI and EXE installers, uninstall, and leftovers

```powershell
msiexec /i .\app.msi /qn /norestart /L*v "$env:TEMP\app-install.log"      # silent install + log
msiexec /x .\app.msi /qn /norestart                                       # uninstall by MSI path
msiexec /x "{XXXXXXXX-XXXX-XXXX-XXXX-XXXXXXXXXXXX}" /qn /norestart        # uninstall by product code
$keys = 'HKLM:\Software\Microsoft\Windows\CurrentVersion\Uninstall\*',
        'HKLM:\Software\WOW6432Node\Microsoft\Windows\CurrentVersion\Uninstall\*',
        'HKCU:\Software\Microsoft\Windows\CurrentVersion\Uninstall\*'
Get-ItemProperty $keys -ErrorAction SilentlyContinue | Where-Object DisplayName |
  Select-Object DisplayName, DisplayVersion, Publisher, InstallLocation, UninstallString | Sort-Object DisplayName
```

- MSI exit codes: `0` success, `1602` user cancelled, `1603` fatal error (check the `/L*v` log), `1618` another installation is already running (wait or reboot), `3010` success with reboot required, `1641` success and reboot started. `/passive` shows a progress bar; `/quiet` is fully silent; `/norestart` prevents surprise reboots.
- EXE installers have their own silent switches (`/S`, `/silent`, `/quiet`, `/verysilent`, `/NORESTART`); check the vendor documentation or run the installer with `/?`.
- Uninstall through Settings → Apps → Installed apps (or `appwiz.cpl`) when you do not know the product code; `winget uninstall --id <ID>`, `choco uninstall <pkg> -y`, and `scoop uninstall <app>` call the same underlying uninstaller.
- Leftovers after uninstall: `%APPDATA%\<Vendor>`, `%LOCALAPPDATA%\<Vendor>`, `%LOCALAPPDATA%\Programs\<App>` (per-user installs), `%ProgramData%\<Vendor>`, leftover services (`Get-Service | Where-Object DisplayName -match 'Vendor'`), scheduled tasks, Start-menu shortcuts, and registry keys under `HKCU\Software` / `HKLM\Software`. Read `InstallLocation` before deleting anything and skip folders shared with other apps (for example `%LOCALAPPDATA%\Programs\Python` when multiple interpreters live there).

### Where disk space actually goes

```powershell
Get-ChildItem C:\ -Force -File | Where-Object Name -match 'hiberfil|pagefile|swapfile' | Select-Object Name, @{n='GB';e={[math]::Round($_.Length/1GB,2)}}
Dism.exe /Online /Cleanup-Image /AnalyzeComponentStore
Get-ChildItem "$env:LOCALAPPDATA\Docker\wsl" -Recurse -Filter *.vhdx -ErrorAction SilentlyContinue | Select-Object FullName, @{n='GB';e={[math]::Round($_.Length/1GB,2)}}
```

`AnalyzeComponentStore` reports `Component Store Cleanup Recommended : Yes/No` and the component store size. A large `hiberfil.sys` (about 40% of RAM) is normal when hibernation/Fast Startup is on. WSL and Docker VHDX files grow but do not shrink automatically. For the biggest folders under your profile, use Settings → System → Storage or a disk-usage tool such as WizTree/TreeSize rather than slow recursive PowerShell scans.

## Solutions

### Safe default

**Install with winget (non-interactive, exact ID):**

```powershell
winget install --id Git.Git -e --source winget --accept-package-agreements --accept-source-agreements
winget list --id Git.Git
```

Expected: progress output, exit code `0`, and `winget list` shows the package and version.

**Uninstall cleanly:** `winget uninstall --id Git.Git` (or `choco uninstall <pkg> -y`, `scoop uninstall <app>`). Then check for leftovers with the registry inventory command above and remove only vendor-specific folders you recognize.

**Reclaim disk space in this order (least risky first):**

1. Temp files and built-in cleanup: `Get-ChildItem $env:TEMP -Force -ErrorAction SilentlyContinue | Remove-Item -Recurse -Force -ErrorAction SilentlyContinue` then `Start-Process cleanmgr`. In Disk Cleanup, use "Clean up system files" for Windows Update Cleanup and previous Windows installations. For scheduled runs: `cleanmgr /sageset:1` (choose categories once) then `cleanmgr /sagerun:1`. Settings → System → Storage → Storage Sense can also run automatically.
2. Developer caches (all re-downloadable):
   ```powershell
   npm cache clean --force
   py -m pip cache purge
   go clean -cache
   gradle --stop            # then delete ~/.gradle/caches if needed
   dotnet nuget locals all --clear
   ```
   `go clean -modcache` and deleting `~/.m2/repository` are safe but force full re-downloads on the next build.
3. WSL virtual disk: enable sparse mode (WSL 2.0+), then shut down WSL so Windows can reclaim blocks:
   ```powershell
   wsl --version; wsl --manage Ubuntu --set-sparse true; wsl --shutdown
   ```
   After a minute, re-check the `ext4.vhdx` size. If your WSL is older than 2.0, run `wsl --update` first.
4. Docker: see what is used, then remove only what you do not need:
   ```powershell
   docker system df
   docker builder prune
   docker image prune
   docker system prune          # stopped containers, unused networks, dangling images
   ```
   **DANGER:** `docker system prune -a` deletes all unused images; adding `--volumes` also deletes named volumes and their data. Confirm with `docker volume ls` first.
5. Windows component store (elevated): `Dism.exe /Online /Cleanup-Image /StartComponentCleanup`. **DANGER:** `Dism.exe /Online /Cleanup-Image /StartComponentCleanup /ResetBase` additionally removes all superseded component versions, so installed Windows updates can no longer be uninstalled. Skip `/ResetBase` unless you accept that.
6. Hibernation file (elevated): `powercfg /hibernate off` (laptops: check you do not rely on hibernate or Fast Startup). **Trade-off:** frees `hiberfil.sys` (roughly 40% of RAM) but disables hibernation and Fast Startup. On desktops this is usually fine; on laptops it can cost battery life and boot speed.

### Alternatives and trade-offs

- **Dev Drive (Windows 11)**: a ReFS volume tuned for developer workloads, created only at format time (existing volumes cannot be converted). Requirements: Windows 11 build 10.0.22621.2338+, 8 GB RAM minimum (16 GB recommended), at least 50 GB free, local admin. Create it via Settings → System → Storage → Advanced storage settings → Disks & volumes → Create dev drive, or from an elevated PowerShell on builds that expose the parameter (`Get-Help Format-Volume -Parameter DevDrive` to check): `Format-Volume -DriveLetter D -DevDrive -FileSystem ReFS -NewFileSystemLabel "DevDrive"`. Put source trees and package caches there, not your only copy of important data; some tools and backup/compression features expect NTFS.
- **Move WSL to another drive**: `wsl --export Ubuntu D:\backup\ubuntu.tar`, `wsl --unregister Ubuntu` (**DANGER:** deletes the distro), then `wsl --import Ubuntu D:\wsl\Ubuntu D:\backup\ubuntu.tar --version 2`. The default user resets to root; set `[user] default=<name>` in `/etc/wsl.conf` afterwards. Keep the tar until you confirm everything works.
- **Move Docker's disk image**: Docker Desktop → Settings → Resources → Advanced → Disk image location (if your version offers it), then Apply & restart. Do not move files by hand while Docker runs.
- **Storage Sense / scheduled cleanmgr** instead of manual cleanup: lower effort, less control over what is removed.
- **Export package lists** for reproducibility: winget `export`/`import`, a Chocolatey `packages.config`, or a Scoop export JSON.

## Verify the fix

```powershell
winget list --id <PackageId>            # empty after uninstall
Get-Service | Where-Object Status -eq 'Running' | Select-Object Name, DisplayName
Get-PSDrive C | Select-Object @{n='FreeGB';e={[math]::Round($_.Free/1GB,1)}}
docker system df
wsl -l -v
Dism.exe /Online /Cleanup-Image /AnalyzeComponentStore
powercfg /a
```

Passing result: the uninstalled package no longer appears, no orphaned vendor service remains running, free space increased by the expected amount, `docker system df` and the VHDX sizes reflect the cleanup, and `powercfg /a` reports hibernation unavailable if you disabled it.

## Rollback and aftercare

- Reinstall removed apps with `winget install --id <ID>` (or from your `winget-packages-*.json` export) and restore config backups from `%APPDATA%` / `%LOCALAPPDATA%`.
- Re-enable hibernation with `powercfg /hibernate on` (elevated); revert WSL sparse mode with `wsl --manage Ubuntu --set-sparse false`; re-enable disabled startup entries in Task Manager → Startup apps.
- `/ResetBase`, `docker system prune --volumes`, `wsl --unregister`, and deleted `%TEMP%` files cannot be undone; keep a System Restore point (`Checkpoint-Computer -Description "before cleanup"`, elevated, requires System Protection) before aggressive cleanup.
- Aftercare: run `winget upgrade` monthly, `scoop cleanup *` and `docker system prune` periodically, and keep at least 15% of C: free so Windows Update and builds do not stall.

## Common mistakes

- Deleting `WinSxS`, `C:\Windows\Installer`, or `WindowsApps` manually to free space; use DISM and Settings instead.
- Running `winget upgrade --all` without reading the list: it can upgrade tools you pinned, restart apps, or change major versions.
- Using `--ignore-security-hash` as a habit whenever winget complains.
- Mixing winget, Chocolatey, and Scoop for the same tool and then debugging PATH conflicts.
- Running `docker system prune -a --volumes` to "clean up" and losing database volumes.
- Disabling hibernation on a laptop that uses hibernate/Fast Startup, or expecting `/ResetBase` to be reversible.
- Removing `%LOCALAPPDATA%\Programs\<App>` while another app shares the folder, or deleting a runtime other tools depend on.
- Using `Get-CimInstance Win32_Product` in scripts; it triggers MSI reconfiguration.

## Official documentation

- [install command (winget)](https://learn.microsoft.com/en-us/windows/package-manager/winget/install) — exact options (`--id`, `-e`, `--scope`, `--silent`, `--location`, `--accept-package-agreements`).
- [Debugging and troubleshooting issues with WinGet](https://learn.microsoft.com/en-us/windows/package-manager/winget/troubleshooting) — log locations, `--logs`, and repairing App Installer.
- [Set up a Dev Drive on Windows 11](https://learn.microsoft.com/en-us/windows/dev-drive) — prerequisites, creation options, and unsupported scenarios.

## Related pages

- [PATH and Environment Variables](./path-environment-variables.md)
- [Processes, Services, Ports, and Performance](./processes-services-ports-performance.md)
- [WSL 2 and Docker Desktop on Windows](./wsl-and-docker-desktop.md)
- [Java, Node.js, Python, and Go on Windows](./runtimes-java-node-python-go.md)

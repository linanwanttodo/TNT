---
title: "Windows: WinGet, Chocolatey, Scoop, and Uninstall Entries"
domain: install-uninstall
tags: [windows, winget, chocolatey, choco, scoop, msi, uninstall, registry, powershell]
symptoms:
  - "winget install, upgrade, or uninstall fails or cannot find the package"
  - "Settings > Apps shows an entry that will not uninstall or points to a missing uninstaller"
  - "MSI uninstall fails with error 1603, 2502, or 2503"
  - "choco or scoop command not found, or a shim still points to an old version"
  - "find where a Windows program is installed, how it was installed, and what it left behind"
risk: high
---

# Windows: WinGet, Chocolatey, Scoop, and Uninstall Entries

## When to use

You are installing, repairing, or removing software on Windows 10/11 and need to know which package manager owns it, how to run the uninstaller non-interactively, or how to clean up an orphaned entry in Settings → Apps. This page covers WinGet, Chocolatey, Scoop, classic MSI/EXE uninstall entries in the registry, and Microsoft Store apps.

## 30-second triage

1. Open PowerShell and check which tools are present, and which copy of the command Windows resolves:
   ```powershell
   winget --version; choco --version; scoop --version
   where.exe <tool>
   Get-Command <tool> -All -ErrorAction SilentlyContinue | Format-Table Name, Source, CommandType
   ```
   `where.exe` prints every match in PATH order; the first line is what runs. Use `where.exe`, not `where`, because `where` is a PowerShell alias for `Where-Object`.
2. List what Windows thinks is installed and how:
   ```powershell
   winget list --id <Package.Id> -e
   Get-Package *<name>* | Select-Object Name, Version, ProviderName, Source
   ```
   WinGet IDs look like `Microsoft.VisualStudioCode` or `Git.Git`; `ProviderName` is `msi`, `Programs`, or `msix` for entries found by PowerShell.
3. Decide the branch:
   - Installed by WinGet, Chocolatey, or Scoop: remove it through that manager (**Solutions → Safe default**).
   - Entry in Settings → Apps is broken, or the product is not managed by any of them: use the registry/MSI steps below.
   - Install failed, MSI error, or a half-installed app: go to [Broken Installs and Repair](./broken-installs-and-repair.md).
   - Leftover `AppData` folders, caches, or disk space: go to [Leftover Config, Caches, and Disk Space](./leftovers-disk-space-and-cleanup.md).

## Stop the bleeding

Record what is installed before removing anything. These commands are read-only:

```powershell
New-Item -ItemType Directory -Force "$HOME\uninstall-backup" | Out-Null
winget export -o "$HOME\uninstall-backup\winget-packages.json"
choco list > "$HOME\uninstall-backup\choco-list.txt" 2>$null
scoop export > "$HOME\uninstall-backup\scoop.json" 2>$null
```

For registry entries, back up the key before deleting anything:

```powershell
reg export "HKLM\SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall\<KeyName>" "$HOME\uninstall-backup\uninstall-key.reg"
```

If an app runs a service or scheduled task, stop it first (`Get-Service`, `Stop-Service`, `Get-ScheduledTask`) and confirm with `Get-Process` that it is not running.

**DANGER:** Never delete `C:\Windows\Installer` or `C:\ProgramData\Package Cache` to free space; Windows needs them to repair and uninstall MSI and Visual C++ packages. Do not delete registry keys without exporting them first. Do not use `Remove-Item -Recurse -Force` on `$env:APPDATA`, `$env:LOCALAPPDATA`, or `C:\Program Files`; preview any recursive delete with `-WhatIf` first.

## Root cause and investigation

### WinGet

WinGet works per-user by default when an installer supports it and otherwise needs an elevated terminal for machine-wide installs. Useful commands:

```powershell
winget search <name>
winget show --id <Package.Id> -e
winget list --id <Package.Id> -e
winget upgrade
winget upgrade --id <Package.Id> -e
winget upgrade --all
winget pin list
```

- `winget list` can show the same program twice when a per-user and per-machine copy exist; read the `Source` and version columns.
- If a package is pinned, upgrades skip it: `winget pin remove --id <Package.Id>`.
- `winget source list` shows the configured sources; a broken source index causes `0x8a15000f` or "Failed when searching source" errors. Repair with `winget source update`, then `winget source reset --force` if it stays corrupt.
- Portable packages are installed under `%LOCALAPPDATA%\Microsoft\WinGet\Packages` with links in `%LOCALAPPDATA%\Microsoft\WinGet\Links`.

### Classic uninstall entries in the registry

Programs installed by MSI or vendor EXE installers register under one of three keys. Enumerate them with PowerShell (read-only):

```powershell
$paths = @(
  'HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall\*',
  'HKLM:\SOFTWARE\WOW6432Node\Microsoft\Windows\CurrentVersion\Uninstall\*',
  'HKCU:\SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall\*'
)
Get-ItemProperty $paths -ErrorAction SilentlyContinue |
  Where-Object { $_.DisplayName -like '*<App>*' } |
  Select-Object DisplayName, DisplayVersion, Publisher, InstallLocation, UninstallString, QuietUninstallString, PSPath |
  Format-List
```

- `PSPath` identifies the exact key. For MSI products, the key name under `Uninstall` is the product GUID used by `msiexec`.
- `UninstallString` starting with `MsiExec.exe /I{GUID}` or `/X{GUID}` means an MSI product; other strings are vendor uninstallers (often with `/S`, `/silent`, or `/uninstall` flags).
- `InstallLocation` empty or pointing to a deleted folder, or an `UninstallString` whose executable is missing, means the entry is orphaned. Back up the key (`reg export`), then remove it:
  ```powershell
  Remove-Item -Path 'HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall\<KeyName>' -WhatIf
  # run again without -WhatIf only after confirming the key is the orphaned entry
  ```
  Removing an orphaned key only cleans Settings → Apps; it does not delete leftover files.
- Do not use `Get-CimInstance Win32_Product` to inventory software. It is slow and triggers a consistency check on every installed MSI, which can start unexpected repairs.

### MSI products: uninstall, repair, and logs

```powershell
# Interactive uninstall with verbose log
msiexec /x "{PRODUCT-GUID}" /L*v "$env:TEMP\uninstall-<app>.log"

# Quiet uninstall (only when the MSI supports it)
msiexec /x "{PRODUCT-GUID}" /qn /L*v "$env:TEMP\uninstall-<app>.log"

# Repair: reinstall all files, then check the log
msiexec /fa "{PRODUCT-GUID}" /L*v "$env:TEMP\repair-<app>.log"
```

Find the GUID from the registry output above (`PSChildName`) or from `Get-Package`. Error `1603` is a generic failure: read the log for the first `Return value 3` line. Errors `2502` and `2503` ("The installer has encountered an unexpected error installing this package") mean the SYSTEM account cannot access `C:\Windows\Installer`; fix by running the installer elevated and checking `icacls "C:\Windows\Installer"` rather than granting Everyone full control.

### Chocolatey

Chocolatey installs machine-wide into `C:\ProgramData\chocolatey` by default and puts shims in `C:\ProgramData\chocolatey\bin`. Logs are in `C:\ProgramData\chocolatey\logs\chocolatey.log`.

```powershell
choco list
choco search <pkg>
choco info <pkg>
choco outdated
choco pin list
choco uninstall <pkg> -y
choco uninstall <pkg> -y --remove-dependencies   # only if listed in choco uninstall --help
choco upgrade <pkg> -y
choco install <pkg> --force -y                   # reinstall over a broken package
```

If `choco uninstall` fails because the package's uninstall script is missing or broken, the log shows the failing exit code. Reinstalling the same package version with `--force` often restores the uninstaller. `C:\ProgramData\chocolatey\lib\<pkg>` holds package metadata and tools; do not delete it manually unless you have confirmed the package is already uninstalled and no other package depends on it.

### Scoop

Scoop is user-scoped by default (`%USERPROFILE%\scoop`), installs apps under `apps\<app>\<version>`, links shims in `shims\`, and keeps app data you chose to persist under `persist\<app>`. It never needs administrator rights unless you use `--global` (then `C:\ProgramData\scoop`).

```powershell
scoop list
scoop status
scoop info <app>
scoop which <app>
scoop uninstall <app>
scoop uninstall <app> --purge     # also deletes persist\<app>
scoop cleanup *
scoop cache show
scoop hold <app>                  # stop updates; scoop unhold <app> reverses it
```

- `scoop checkup` reports common problems such as missing Windows features or stale shims.
- `scoop reset <app>` recreates shims and junctions after a failed install or upgrade.
- `scoop cleanup *` removes old app versions and frees space; `scoop cache rm *` clears the download cache.

### Microsoft Store and MSIX apps

```powershell
Get-AppxPackage *<name>* | Select-Object Name, PackageFullName, InstallLocation
Get-AppxPackage *<name>* | Remove-AppxPackage
Get-AppxProvisionedPackage -Online | Where-Object DisplayName -like '*<name>*'
```

Removing a provisioned package (`Remove-AppxProvisionedPackage -Online -PackageName <name>`) stops it from being installed for new users and requires an elevated PowerShell. Repair or reset a Store app from Settings → Apps → Advanced options, or with `Get-AppxPackage <name> | Reset-AppxPackage` on Windows 10 2004+.

## Solutions

### Safe default

1. Identify the owner of the program: WinGet, Chocolatey, Scoop, MSI, or a vendor EXE. Check `winget list --id <id> -e`, `choco list`, `scoop list`, and the registry query above; a program usually appears in one or two of them.
2. Remove it through the owner:
   ```powershell
   winget uninstall --id <Package.Id> -e
   # add --purge if winget show reports the installer supports removing user data
   choco uninstall <pkg> -y
   scoop uninstall <app> --purge
   ```
   For WinGet, `--scope user` or `--scope machine` selects one copy when both exist. If `winget uninstall` cannot find the package even though Settings → Apps lists it, fall back to the `UninstallString` from the registry.
3. For MSI products, run `msiexec /x "{GUID}" /L*v "$env:TEMP\uninstall.log"` and check the exit code (`$LASTEXITCODE` should be `0` or `3010` for reboot required).
4. Remove the package manager's leftover shims and caches:
   ```powershell
   choco list
   scoop cleanup *
   scoop cache rm *
   ```
   WinGet portable packages live under `%LOCALAPPDATA%\Microsoft\WinGet\Packages`; uninstalling through WinGet removes them. If a shim still resolves, find it with `where.exe <tool>` and remove the stale link only after confirming the target is gone.
5. Clean user data left behind. Most Windows uninstallers leave `%APPDATA%\<Vendor>`, `%LOCALAPPDATA%\<Vendor>`, or `%PROGRAMDATA%\<Vendor>`. Preview first:
   ```powershell
   Get-ChildItem "$env:APPDATA","$env:LOCALAPPDATA","$env:PROGRAMDATA" -Directory -ErrorAction SilentlyContinue |
     Where-Object Name -like '*<Vendor>*' | Select-Object FullName
   Remove-Item -Recurse -Path "$env:APPDATA\<Vendor>" -WhatIf
   ```
   Move the folder to a staging directory or back it up before deleting if it contains settings or license data.
6. Verify with `winget list --id <Package.Id> -e`, `choco list`, `scoop list`, `where.exe <tool>`, and `Get-Package *<name>*`; none should return the package, and the command should no longer resolve.

### Alternatives and trade-offs

- **WinGet vs vendor uninstaller**: WinGet calls the installer's own uninstall entry, so it handles MSI and EXE packages well. When WinGet metadata is stale or the product was installed manually, the registry `UninstallString` is the direct route.
- **Chocolatey vs Scoop**: Chocolatey is machine-wide and suited to shared machines and system tools; Scoop is per-user, portable, and easier to remove without admin. Do not install the same tool with both; their shims will fight over PATH order.
- **`winget repair`**: recent WinGet versions include a `repair` command for supported MSI/MSIX/Store packages (`winget repair --id <Id> -e`; check `winget repair --help`). When unsupported, use Settings → Apps → Modify/Repair or `msiexec /fa`.
- **Reinstall then uninstall**: when an uninstaller is missing or broken, reinstalling the same version over it often restores the uninstall entry. On Windows this is usually faster than manual registry surgery.
- **System Restore before risky changes**: `Checkpoint-Computer -Description "before <app> uninstall"` creates a restore point (enable System Protection first). Restore points cover system files and registry, not personal documents, and are not a backup of application data.

## Verify the fix

```powershell
winget list --id <Package.Id> -e          # "No installed package found" or no row
Get-Package *<name>*                      # no output
choco list | Select-String '<pkg>'; scoop list | Select-String '<app>'   # no output
where.exe <tool>                          # "INFO: Could not find files" (exit code 1)
Get-ItemProperty $paths -ErrorAction SilentlyContinue |
  Where-Object { $_.DisplayName -like '*<App>*' } | Select-Object DisplayName, PSPath
```

A passing result has no package row, no resolved command, and no remaining uninstall entry. If a service was part of the app, also confirm `Get-Service -Name '<svc>' -ErrorAction SilentlyContinue` is empty.

## Rollback and aftercare

- Reinstall from the saved inventory: `winget import -i "$HOME\uninstall-backup\winget-packages.json" --accept-package-agreements --accept-source-agreements`; `choco install <pkg> -y`; `scoop install <app>` (or `scoop import "$HOME\uninstall-backup\scoop.json"` if your Scoop version supports it).
- Restore a registry key with `reg import "$HOME\uninstall-backup\uninstall-key.reg"`.
- Restore removed app data from the staging folder or backup; for Store apps, reinstall from the Microsoft Store and sign in again. After large uninstalls, run Windows Disk Cleanup (`cleanmgr`) or Settings → System → Storage → Temporary files and review `%TEMP%` and `%LOCALAPPDATA%\Temp`.
- If you removed an app that registered a service, scheduled task, or firewall rule, check for leftovers with `Get-Service`, `Get-ScheduledTask`, and `Get-NetFirewallRule`; see [Safe Uninstall Checklists](./uninstall-checklists-and-services.md).

## Common mistakes

- Running `where python` in PowerShell, which filters pipeline objects instead of locating executables; use `where.exe`. `Get-CimInstance Win32_Product` is also a trap: it triggers MSI self-repair on every product.
- Editing `PATH` with `setx PATH "%PATH%;..."`: `setx` truncates values longer than 1024 characters and does not update the current window. Edit Environment Variables in System Properties or use `[Environment]::SetEnvironmentVariable` after backing up the old value.
- Removing a program's folder manually while its uninstall entry remains in Settings → Apps, leaving a broken entry that fails on click.
- Running `winget uninstall` without `--id ... -e`, matching a different package with a similar name.
- Expecting `winget uninstall` or `choco uninstall` to remove `%APPDATA%` settings; most uninstallers leave user data behind.

## Official documentation

- [Microsoft Learn: WinGet](https://learn.microsoft.com/en-us/windows/package-manager/winget/) — install, upgrade, uninstall, export/import, sources, and troubleshooting for WinGet.
- [Chocolatey: uninstall command](https://docs.chocolatey.org/en-us/choco/commands/uninstall/) — `choco uninstall` options, exit codes, and dependency removal behavior.
- [Scoop wiki](https://github.com/ScoopInstaller/Scoop/wiki) — Scoop concepts, buckets, cleanup, persistence, and uninstall behavior.

## Related pages

- [Broken Installs and Repair](./broken-installs-and-repair.md)
- [Leftover Config, Caches, and Disk Space](./leftovers-disk-space-and-cleanup.md)
- [PATH Conflicts and Wrong Binaries](./path-conflicts-and-wrong-binaries.md)
- [Safe Uninstall Checklists: Services, Containers, Packages](./uninstall-checklists-and-services.md)

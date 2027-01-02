---
title: Permissions, ACLs, UAC, Firewall, and Defender
domain: windows
tags: [permissions, acl, icacls, takeown, access-denied, uac, elevation, firewall, defender, controlled-folder-access, netfirewallrule, symlink-privilege]
symptoms:
  - "Access is denied / Permission denied / UnauthorizedAccessException / EPERM when writing or deleting files"
  - "Remove-Item : Access to the path '...' is denied, or a folder from another user/admin cannot be changed"
  - "You do not have sufficient privilege to perform this operation (creating symlinks)"
  - "This app has been blocked by your system administrator / blocked by policy"
  - "LAN clients cannot reach a local dev server, but localhost works (firewall or bind address)"
  - "Windows Defender Firewall has blocked some features of this app; Test-NetConnection TcpTestSucceeded : False"
  - "Defender blocks a build output or Controlled Folder Access stops an app writing to Documents/Desktop"
risk: high
---

# Permissions, ACLs, UAC, Firewall, and Defender

## When to use

Use this page when Windows returns access denied, when a project folder has broken ownership or ACLs, when a local dev server must be reachable from another machine through Windows Firewall, or when Defender or Controlled Folder Access blocks builds and scripts.

## 30-second triage

1. Check identity, elevation, and integrity level:
   ```powershell
   whoami /groups | findstr /i "S-1-16"
   ([Security.Principal.WindowsPrincipal][Security.Principal.WindowsIdentity]::GetCurrent()).IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)
   ```
   Healthy: `Medium Mandatory Level` (`S-1-16-8192`) for normal work; `High` (`S-1-16-12288`) only in an elevated shell. Many "access denied" errors on system folders simply mean "not elevated".
2. Read the ACL, owner, and attributes of the path:
   ```powershell
   icacls .\path
   (Get-Acl .\path).Owner
   Get-ItemProperty .\path | Select-Object Attributes, IsReadOnly
   ```
   Healthy: your account or a group you belong to has `(I)(OI)(CI)(M)` or `(F)` inherited from the parent, with no `(DENY)` entries. `(I)` means inherited; `(OI)(CI)` means object inherit and container inherit.
3. Test the network path and firewall state:
   ```powershell
   Get-NetConnectionProfile | Select-Object Name, InterfaceAlias, NetworkCategory
   Test-NetConnection 192.168.1.50 -Port 3000        # run from the client machine
   Test-NetConnection 127.0.0.1 -Port 3000           # run on the server machine
   ```
   `TcpTestSucceeded : True` locally but `False` remotely means bind address or firewall. `Connection refused` means nothing listens; a timeout usually means the firewall dropped the packet.
4. Decision: file/folder permission → ACL section; elevation needed → UAC section; symlink privilege → Developer Mode; network blocked → Firewall section; Defender/CFA → Defender section.

## Stop the bleeding

- **DANGER:** do not disable UAC (`EnableLUA=0`), turn off Windows Firewall for all profiles, or disable Defender real-time protection to make an error disappear. These remove security boundaries, break Store/App Installer apps, and require reboots to undo.
- **DANGER:** do not run `icacls <dir> /grant Everyone:F /T` or `takeown` on `C:\Windows`, `C:\Program Files`, `C:\ProgramData`, or a whole drive. It breaks system ACLs and can make the machine unbootable or un-updatable.
- Back up the ACL and files before changing a project folder: `$stamp = Get-Date -Format yyyyMMdd-HHmmss; icacls "D:\projects\myapp" /save "$HOME\acl-myapp-$stamp.txt" /T /C; Copy-Item "D:\projects\myapp" "$HOME\myapp-backup-$stamp" -Recurse -ErrorAction SilentlyContinue`. Restore later with `icacls "D:\projects\myapp" /restore "$HOME\acl-myapp-$stamp.txt"` from the folder's parent directory.
- For firewall problems, add one narrow rule for the Private profile instead of disabling the firewall; for Defender, use narrow exclusions or Dev Drive instead of disabling protection.

## Root cause and investigation

### Access denied: the seven usual causes

1. **Missing elevation (UAC)**: writing to `C:\Program Files`, `C:\Windows`, `HKLM`, the hosts file, system services, firewall rules, and `Add-MpPreference` requires an elevated token. Confirm with the admin check in triage; fix by opening an elevated terminal, not by weakening ACLs.
2. **NTFS ACL denies or missing grant**: an explicit `(DENY)` overrides every allow; a folder owned by another account (old admin, SYSTEM, another machine's SID) may not grant your user anything; inheritance may be disabled. `icacls path` shows the effective entries; `(DENY)` entries are the first thing to remove.
3. **Ownership mismatch**: files created by an elevated process or another user can leave you unable to change permissions. The owner can always change the ACL; take ownership only on your own project/data folders.
4. **Read-only or system attributes**: `ReadOnly` blocks overwrite/delete in some tools; `System`/`Hidden` confuse Explorer and scripts. Check `Attributes`; clear with `attrib -R -H -S .\file` or `(Get-Item .\file).Attributes = 'Normal'`.
5. **File locked by another process**: the error usually says `being used by another process` rather than access denied, but `EPERM`/`Access is denied` on `.exe` overwrite is a running binary. See [Processes, Services, Ports, and Performance](./processes-services-ports-performance.md).
6. **Controlled Folder Access / Defender**: writes to Documents, Desktop, Pictures, or Videos can be blocked with "Your administrator has blocked this action" even when NTFS allows it. Check `Get-MpPreference | Select-Object EnableControlledFolderAccess` and the Defender operational log for events 1123 (blocked) and 1124 (audit).
7. **Policy blocks**: "This app has been blocked by your system administrator" or "blocked by policy" comes from AppLocker/WDAC or a managed browser policy. Check `Get-AppLockerPolicy -Effective` (admin) and ask your administrator; local ACL changes will not help.

### Repairing ACLs safely

```powershell
icacls "D:\projects\myapp"
Get-Acl "D:\projects\myapp" | Format-List Owner, AccessToString
# Elevated: take ownership of your own project folder, then grant yourself Modify
takeown /F "D:\projects\myapp" /R /D Y
icacls "D:\projects\myapp" /grant "$($env:USERNAME):(OI)(CI)M" /T /C
# Remove one stale explicit entry, or inherit from the parent again
icacls "D:\projects\myapp" /remove:g "OLDHOST\olduser" /T /C
icacls "D:\projects\myapp" /reset /T /C
```

- `takeown /D Y` answers the "replace directory permissions" prompt; on non-English Windows run `takeown /?` to see the expected yes letter (for example `J` on German).
- `icacls` permission sets: `F` full, `M` modify, `RX` read/execute, `R` read, `W` write, `D` delete. Prefer `M` over `F`; grant to a specific user or group, never `Everyone` or `Users`.
- `(OI)(CI)` on a folder means files and subfolders inherit; `(I)` marks inherited entries you cannot remove without breaking inheritance (`/inheritance:d` disables inheritance, `/inheritance:e` re-enables it).
- `/grant:r` replaces existing explicit grants for that user; `/grant` adds. `/remove:g` removes grants; `/remove:d` removes denies; plain `/remove` removes both.

### UAC and elevation

```powershell
Start-Process pwsh -Verb RunAs          # open an elevated PowerShell (UAC prompt)
runas /user:Administrator cmd           # run as another account (separate profile/environment)
```

- Elevated windows start in `C:\Windows\System32`, lose mapped network drives, and do not inherit user-scope environment changes made after the parent process started. `Set-Location` to the project before running commands.
- Running an IDE or terminal permanently elevated creates files owned by the elevated token and breaks drag-and-drop from Explorer; elevate per task instead.
- Windows 11 24H2+ offers `sudo` (enable under Settings → System → For developers → Enable sudo) for single elevated commands.

### Symlink privilege

```powershell
whoami /priv | findstr /i "SeCreateSymbolicLinkPrivilege"
mklink /D .\link .\target                  # cmd; needs admin or Developer Mode
New-Item -ItemType SymbolicLink -Path .\link -Target .\target
New-Item -ItemType Junction -Path .\junc -Target C:\real\dir   # junction: no admin needed
```

`You do not have sufficient privilege to perform this operation` or `A required privilege is not held by the client` means neither elevated nor Developer Mode. Enable Settings → System → For developers → Developer Mode, or use a junction for directories on the same volume. Git checkout of symlinks, `npm link`, pnpm stores, and some Python/Node tools all depend on this.

### Windows Firewall

```powershell
Get-NetFirewallProfile | Select-Object Name, Enabled, DefaultInboundAction, DefaultOutboundAction
Get-NetConnectionProfile | Select-Object Name, InterfaceAlias, NetworkCategory
# Add a narrow inbound rule for a dev server (elevated)
New-NetFirewallRule -DisplayName "Dev Server 3000 (Private)" -Direction Inbound -Protocol TCP `
  -LocalPort 3000 -Action Allow -Profile Private -RemoteAddress LocalSubnet
# Equivalent with netsh
netsh advfirewall firewall add rule name="Dev Server 3000 (Private)" dir=in action=allow protocol=TCP localport=3000 profile=private remoteip=localsubnet
# Inspect and remove
Get-NetFirewallRule -DisplayName "Dev Server 3000*" | Get-NetFirewallPortFilter
Remove-NetFirewallRule -DisplayName "Dev Server 3000 (Private)"
```

- Windows Firewall blocks unsolicited inbound traffic by default on Public and Private profiles; outbound is allowed by default. A first launch of `node.exe` or `python.exe` may pop up the "Windows Defender Firewall has blocked some features of this app" dialog — allow **Private networks only**, not Public.
- If the network is classified `Public`, inbound rules for `Private` do not apply. For a trusted home/office LAN only: `Set-NetConnectionProfile -InterfaceAlias "Wi-Fi" -NetworkCategory Private` (elevated). Never switch a coffee-shop or hotel network to Private.
- `localhost` working while LAN fails is usually the **bind address**, not the firewall: `127.0.0.1` only accepts local connections. Bind `0.0.0.0` (Node `app.listen(3000, '0.0.0.0')`, Go `:3000`, Python `host='0.0.0.0'`, Vite `--host`). Check with `Get-NetTCPConnection -LocalPort 3000 -State Listen` — `LocalAddress 127.0.0.1` means local-only.
- WSL 2 NAT mode: localhost forwarding covers Windows → WSL, but LAN → WSL needs a port proxy plus a firewall rule: `$wslIp = (wsl hostname -I).Trim().Split(' ')[0]; netsh interface portproxy add v4tov4 listenaddress=0.0.0.0 listenport=3000 connectaddress=$wslIp connectport=3000; netsh interface portproxy show all`. The WSL IP changes on reboot; mirrored networking (`networkingMode=mirrored` in `.wslconfig`) avoids the proxy on Windows 11 22H2+. Remove a proxy with `netsh interface portproxy delete v4tov4 listenaddress=0.0.0.0 listenport=3000`.
- Docker Desktop published ports (`-p 3000:3000`) listen on the Windows host and trigger the same firewall rules; allow the port on Private only when LAN access is needed.

### Defender and Controlled Folder Access

```powershell
Get-MpComputerStatus | Select-Object RealTimeProtectionEnabled, AntivirusEnabled, AntivirusSignatureLastUpdated
Get-MpPreference | Select-Object EnableControlledFolderAccess, ExclusionPath, ExclusionProcess
Get-MpThreatDetection | Select-Object InitialDetectionTime, ThreatID, Resources | Sort-Object InitialDetectionTime -Descending | Select-Object -First 5
Get-WinEvent -LogName "Microsoft-Windows-Windows Defender/Operational" -MaxEvents 30 | Where-Object Id -in 1116, 1117, 1123, 1124 | Select-Object TimeCreated, Id, Message
```

- Event IDs 1116/1117 are malware detections/actions; 1123 is a Controlled Folder Access block; 1124 is a CFA audit event. `Get-MpThreatDetection` lists recent detections with the affected file paths.
- Exclusions (elevated) reduce scan overhead for build trees and caches:
  ```powershell
  Add-MpPreference -ExclusionPath "$env:USERPROFILE\src\myproject\node_modules"
  Add-MpPreference -ExclusionProcess "node.exe"
  ```
  **Security trade-off:** excluded files/processes are not scanned in real time. Exclude specific cache/build folders or use a Dev Drive; never exclude `C:\`, `C:\Users`, or the whole profile, and avoid process exclusions for interpreters that run downloaded code.
- Controlled Folder Access blocks unknown apps from writing to protected folders (Documents, Desktop, Pictures, Videos). Prefer allowing the specific app instead of turning CFA off:
  ```powershell
  Add-MpPreference -ControlledFolderAccessAllowedApplications "C:\Program Files\Git\usr\bin\bash.exe"
  ```
  **DANGER:** `Set-MpPreference -EnableControlledFolderAccess Disabled` removes ransomware protection for all apps; only do it temporarily with a clear reason, then re-enable with `Enabled`.

## Solutions

### Safe default

1. **Fix "access denied" on your own project folder** (elevated PowerShell, after the ACL backup):
   ```powershell
   takeown /F "D:\projects\myapp" /R /D Y
   icacls "D:\projects\myapp" /grant "$($env:USERNAME):(OI)(CI)M" /T /C
   icacls "D:\projects\myapp" | Select-Object -First 10
   ```
   Expected: your user appears with `(OI)(CI)(M)` (inherited or explicit) and no `(DENY)` remains; creating, editing, and deleting files works without elevation afterwards.
2. **Check elevation first** for anything under `Program Files`, `Windows`, `HKLM`, services, or firewall. If the command needs admin, rerun it in an elevated terminal; do not loosen ACLs on system folders.
3. **Allow a dev server from the LAN:**
   ```powershell
   # On the server, elevated: confirm it listens on 0.0.0.0, then add the rule
   Get-NetTCPConnection -LocalPort 3000 -State Listen | Select-Object LocalAddress, LocalPort
   New-NetFirewallRule -DisplayName "Dev Server 3000 (Private)" -Direction Inbound -Protocol TCP -LocalPort 3000 -Action Allow -Profile Private -RemoteAddress LocalSubnet
   ```
   From the client: `Test-NetConnection 192.168.1.50 -Port 3000` → `TcpTestSucceeded : True`. If the server still binds `127.0.0.1`, change the app's host setting and restart it.
4. **Defender blocked a build artifact or slowed builds:** confirm the detection in event 1116/1117, verify the file is legitimate, then add a narrow exclusion for the specific build/cache folder (not the whole drive) or move the repo to a Dev Drive. If Controlled Folder Access blocked an app, add that exact executable to `ControlledFolderAccessAllowedApplications`.
5. **Symlink failures:** enable Developer Mode (Settings → System → For developers) or run the single command elevated; use junctions for directories where possible.

### Alternatives and trade-offs

- **GUI Security tab → Advanced Security Settings**: shows effective access, ownership, inheritance, and lets you replace permissions on child objects. Slower than `icacls` but easier to review before applying.
- **`icacls /reset`**: restores inherited defaults; good when a folder was over-customized, but removes intentional explicit grants.
- **Run a service under a dedicated account**: cleaner than granting a user access to a whole data directory for services; requires password management and `sc.exe config <name> obj= ".\svcuser" password= "..."`.
- **Set network to Private** only on trusted networks; keeps discovery and dev ports working. On untrusted networks, keep Public and use `-RemoteAddress LocalSubnet` or localhost-only development.
- **Mirrored WSL networking** instead of portproxy + firewall rule: fewer moving parts for LAN access to WSL, but it changes how WSL and Windows share ports (a port bound in WSL conflicts with the same port on Windows).
- **Turn off Controlled Folder Access** only temporarily if allow-listing is impractical; document the reason and re-enable it.
- **Developer Mode vs elevated shell for symlinks**: Developer Mode is persistent and per-user; elevation works on locked-down machines where Developer Mode is disabled by policy.

## Verify the fix

```powershell
icacls "D:\projects\myapp" | Select-Object -First 10
New-Item "D:\projects\myapp\write-test.txt" -Value "ok" -Force | Out-Null
Remove-Item "D:\projects\myapp\write-test.txt"
Get-NetFirewallRule -DisplayName "Dev Server 3000*" | Select-Object DisplayName, Enabled, Profile, Direction, Action
Test-NetConnection 192.168.1.50 -Port 3000            # from another machine
Get-MpPreference | Select-Object EnableControlledFolderAccess, ExclusionPath
Get-MpThreatDetection | Sort-Object InitialDetectionTime -Descending | Select-Object -First 3
New-Item -ItemType SymbolicLink -Path .\symlink-test -Target .\existing-file
```

Passing result: write-test creation and deletion succeed, the firewall rule shows `Enabled : True` with `Profile : Private`, remote `TcpTestSucceeded : True`, Defender shows only expected exclusions, no new detections appear, and symlink creation succeeds.

## Rollback and aftercare

```powershell
# Restore ACLs saved earlier (run from the folder's parent directory)
icacls "D:\projects\myapp" /restore "$HOME\acl-myapp-YYYYMMDD-HHMMSS.txt"

# Restore original owner if you took ownership only temporarily
icacls "D:\projects\myapp" /setowner "OLDHOST\olduser" /T /C

# Remove firewall rule and port proxy
Remove-NetFirewallRule -DisplayName "Dev Server 3000 (Private)"
netsh interface portproxy delete v4tov4 listenaddress=0.0.0.0 listenport=3000

# Remove Defender exclusions and CFA allow-list entry
Remove-MpPreference -ExclusionPath "$env:USERPROFILE\src\myproject\node_modules"
Remove-MpPreference -ControlledFolderAccessAllowedApplications "C:\Program Files\Git\usr\bin\bash.exe"

# Switch a network back to Public
Set-NetConnectionProfile -InterfaceAlias "Wi-Fi" -NetworkCategory Public
```

Delete `acl-*.txt` backups only after the project builds and your tools can write to it. Re-enable Controlled Folder Access if you disabled it. Review Defender exclusions and firewall rules quarterly; remove rules for ports you no longer serve.

## Common mistakes

- `icacls /grant Everyone:F /T` or taking ownership of `C:\Windows`, `C:\Program Files`, or an entire drive.
- Disabling UAC via the registry (`EnableLUA=0`); it breaks Store apps and lowers security for every process.
- Running the IDE as Administrator permanently, then finding files that normal tools cannot edit.
- Turning off Windows Firewall for all profiles, or allowing a rule on the Public profile / `RemoteAddress Any`.
- Setting a café or hotel Wi-Fi to Private just to make a dev server visible.
- Forgetting the app binds `127.0.0.1` only, then blaming the firewall.
- Adding `C:\` or the entire user profile to Defender exclusions, or disabling real-time protection instead of a narrow exclusion.
- Running `chmod` inside WSL on `/mnt/c/...` and expecting Windows ACLs to change; use `icacls` on the Windows side.
- Using a force-unlock tool on a locked file instead of closing the holder.

## Official documentation

- [icacls](https://learn.microsoft.com/en-us/windows-server/administration/windows-commands/icacls) — permission sets, inheritance flags, `/save` and `/restore`, and `/grant:r`.
- [takeown](https://learn.microsoft.com/en-us/windows-server/administration/windows-commands/takeown) — ownership changes with `/R` and `/D`.
- [New-NetFirewallRule](https://learn.microsoft.com/en-us/powershell/module/netsecurity/new-netfirewallrule) — parameters for direction, profile, protocol, port, and remote address.

## Related pages

- [Processes, Services, Ports, and Performance](./processes-services-ports-performance.md)
- [WSL 2 and Docker Desktop on Windows](./wsl-and-docker-desktop.md)
- [Long Paths, Encodings, and CRLF Line Endings](./long-paths-encoding-line-endings.md)
- [PowerShell and Command Prompt Essentials](./powershell-cmd-essentials.md)

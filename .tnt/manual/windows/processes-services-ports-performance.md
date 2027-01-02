---
title: Processes, Services, Ports, File Locks, and Performance
domain: windows
tags: [processes, services, ports, port-in-use, eaddrinuse, file-locked, taskkill, netstat, get-nettcpconnection, sc.exe, windows-service, high-cpu, high-memory, startup-apps, defender-exclusions, performance]
symptoms:
  - "EADDRINUSE / listen tcp :3000: bind: Only one usage of each socket address / Address already in use / WinError 10048"
  - "port 3000 works nowhere even though nothing listens: Hyper-V or WinNAT excluded port range"
  - "The process cannot access the file because it is being used by another process (WinError 32 / EBUSY / EPERM)"
  - "Access is denied when rebuilding an .exe that is still running"
  - "a Windows service stops, refuses to start, or sc.exe / Get-Service shows Stopped"
  - "CPU, memory, or disk usage is stuck at 100%, VmmemWSL grows, fans spin, laptop slow"
  - "startup takes minutes or too many background apps start with Windows"
risk: medium
---

# Processes, Services, Ports, File Locks, and Performance

## When to use

Use this page when a dev server will not bind its port, a file cannot be deleted or overwritten because it is locked, a service will not start, or the machine is slow because a process, service, WSL VM, or startup app is consuming CPU, memory, or disk.

## 30-second triage

1. See what is listening on the port and which process owns it:
   ```powershell
   Get-NetTCPConnection -LocalPort 3000 -ErrorAction SilentlyContinue |
     Select-Object LocalAddress, LocalPort, State, OwningProcess
   Get-Process -Id <OwningProcess> | Select-Object Name, Id, Path
   ```
   Healthy: no rows means the port is free. A row with `State Listen` identifies the holder. In cmd: `netstat -ano | findstr :3000`.
2. See the top resource consumers:
   ```powershell
   Get-Process | Sort-Object CPU -Descending | Select-Object -First 8 Name, Id, CPU, @{n='MemMB';e={[int]($_.WS/1MB)}}
   Get-Process | Sort-Object WS -Descending | Select-Object -First 8 Name, Id, @{n='MemMB';e={[int]($_.WS/1MB)}}
   ```
   `CPU` is total processor seconds since the process started, not a percentage; compare it against how long the process has run (`(Get-Process -Id <pid>).StartTime`). `VmmemWSL` / `Vmmem` is the WSL 2 virtual machine; `MsMpEng` is Defender; `SearchIndexer` is Windows Search; `TiWorker`/`TrustedInstaller` is Windows Update.
3. Check the service and its configuration:
   ```powershell
   Get-Service -Name <ServiceName> | Format-List Name, Status, StartType, DisplayName
   sc.exe qc <ServiceName>
   ```
   Healthy: `Running` and `Automatic` (or `Manual` for on-demand services). `sc.exe qc` shows the binary path and the account it runs as.
4. Decision: port conflict → Ports section; locked file → File locks; service failed → Services; resource hog → Processes and performance; disk space → [Package Managers, Install/Uninstall, and Disk Cleanup](./package-managers-install-cleanup.md).

## Stop the bleeding

- **Never kill PID 4 (`System`), PID 0, `csrss.exe`, `lsass.exe`, `wininit.exe`, `services.exe`, or `smss.exe`.** Killing them bugchecks or reboots the machine. PID 4 owning port 80/443/445 is HTTP.sys/IIS/SMB, not a runaway app.
- Do not run `taskkill /IM node.exe /F` or `Stop-Process -Name node -Force`: it kills every Node process on the machine, including other projects' dev servers and language servers. Kill by PID.
- Capture evidence before terminating anything:
  ```powershell
  Get-CimInstance Win32_Process -Filter "ProcessId=<PID>" |
    Select-Object ProcessId, ParentProcessId, Name, ExecutablePath, CommandLine | Format-List
  ```
  `CommandLine` tells you which project the process belongs to and `ParentProcessId` tells you what launched it.
- Close the app gracefully first (`taskkill /PID <PID>` asks GUI apps to close; `Stop-Process -Id <PID>` without `-Force` also terminates, so save work first). For a dev server, prefer `Ctrl+C` in its terminal, then verify the port is free.
- Do not disable Defender (`WinDefend`), Windows Search (`WSearch`), or Windows Update services to make the machine faster; use narrow exclusions or Dev Drive instead.
- For a locked file, do not use a "force deleter" that bypasses the lock — it can corrupt the file or database. Find and close the holder.

## Root cause and investigation

### Processes and resource hogs

```powershell
# Full list with parent and command line (run elevated to see all users' processes)
Get-CimInstance Win32_Process | Sort-Object WorkingSetSize -Descending |
  Select-Object -First 12 ProcessId, ParentProcessId, Name, @{n='MemMB';e={[int]($_.WorkingSetSize/1MB)}} |
  Format-Table -AutoSize
tasklist /FI "IMAGENAME eq node.exe" /V

# Kill one process tree (DANGER: kills children too, e.g. a dev server's workers)
taskkill /PID <PID> /T /F
Stop-Process -Id <PID> -Force

# Live counters when Task Manager is not enough
Get-Counter '\Processor(_Total)\% Processor Time' -SampleInterval 1 -MaxSamples 3
Get-Counter '\PhysicalDisk(_Total)\% Disk Time' -SampleInterval 1 -MaxSamples 3
```

- Multiple `node.exe` or `java.exe` processes are normal (one per project, test runner, or IDE language server). Identify by `CommandLine`, not by image name.
- `Vmmem`/`VmmemWSL` large: the WSL 2 VM holds memory after builds or containers. Cap it in `%USERPROFILE%\.wslconfig` (`[wsl2] memory=8GB`, `processors=4`, `swap=2GB`, `autoMemoryReclaim=gradual`) and run `wsl --shutdown`; see [WSL 2 and Docker Desktop](./wsl-and-docker-desktop.md).
- `MsMpEng.exe` high CPU during builds/installs: Defender scans every new file. Prefer a Dev Drive or narrow exclusions (see Safe default), not disabling real-time protection.
- Disk at 100% with `System` or `MsMpEng`: often Windows Update (`TiWorker.exe`) or Defender scanning a huge tree; let it finish or exclude build/cache directories.
- Hung GUI app: Task Manager → Details → End task, or `taskkill /IM <app>.exe` then `/F` if it does not close.

### Services

```powershell
Get-Service | Where-Object Status -eq 'Running' | Sort-Object DisplayName | Format-Table Name, DisplayName
Get-CimInstance Win32_Service -Filter "Name='<ServiceName>'" | Select-Object Name, State, StartMode, StartName, PathName
# Start/stop/restart and change startup type (elevated PowerShell)
Start-Service -Name <ServiceName>; Restart-Service -Name <ServiceName>
Set-Service -Name <ServiceName> -StartupType Manual
# Service Control Manager errors from the System log
Get-WinEvent -LogName System -MaxEvents 200 | Where-Object { $_.ProviderName -eq 'Service Control Manager' } | Select-Object -First 10 TimeCreated, Id, Message
```

- In PowerShell, `sc` is an alias for `Set-Content`; always type `sc.exe` (`sc.exe query`, `sc.exe qc`, `sc.exe stop`, `sc.exe config <name> start= demand`).
- Event IDs 7000/7001 (failed to start), 7031/7034 (terminated unexpectedly), and 7038 (logon failure) point at the cause; the message includes the binary path and error code.
- A service stuck in `StartPending`/`StopPending` may be waiting on child processes; `Restart-Service` fails with `Cannot stop ... because it is in use` when other services depend on it — check `Get-Service -Name <name> -DependentServices`. Access denied means the shell is not elevated; protected services (Defender, Windows Update) refuse changes even elevated.
- Configure automatic restart on failure: `sc.exe failure <ServiceName> reset= 86400 actions= restart/5000/restart/5000/restart/5000` (the spaces after `reset=` and each action block are required; `sc.exe` parsing is strict).
- `services.msc` gives the GUI with Recovery, Log On, and Dependencies tabs. Vendor services that fail after install often run as a user account whose password changed; check `StartName`.

### Ports and port conflicts

```powershell
# Who owns it (PowerShell) and the cmd equivalent
Get-NetTCPConnection -LocalPort 3000 -ErrorAction SilentlyContinue |
  Select-Object LocalAddress, LocalPort, RemoteAddress, State, OwningProcess
netstat -ano | findstr :3000
# Map PID to name and command line, then stop only that PID
Get-CimInstance Win32_Process -Filter "ProcessId=<PID>" | Select-Object Name, CommandLine
Stop-Process -Id <PID> -Force
```

Typical error messages and what they mean:

| Runtime | Message | Meaning |
| --- | --- | --- |
| Node.js | `Error: listen EADDRINUSE: address already in use :::3000` | Another process is bound to 3000 |
| Go | `listen tcp :8080: bind: Only one usage of each socket address (protocol/network address/port) is normally permitted.` | Port taken, or inside an excluded/reserved range |
| Java | `java.net.BindException: Address already in use: bind` | Port taken or reserved |
| Python | `OSError: [WinError 10048] Only one usage of each socket address ...` | Port taken |
| Docker | `Bind for 0.0.0.0:3000 failed: port is already allocated` | Host port used by another container or app |

Special cases that look like "port in use" but are not:

- **Hyper-V / WinNAT excluded port ranges**: Windows reserves blocks of dynamic ports for Hyper-V, WSL, and Docker. Nothing is listening, yet `bind` fails. Run `netsh interface ipv4 show excludedportrange protocol=tcp`; if 3000 falls inside a `Start Port`–`End Port` range, choose a different port, or restart WinNAT to release dynamic reservations (`net stop winnat` then `net start winnat`, elevated; Docker/WSL networking restarts, so restart Docker Desktop afterwards). To reserve a port for your app persistently: `netsh int ipv4 add excludedportrange protocol=tcp startport=3000 numberofports=1 store=persistent` (elevated). Without `store=persistent`, the reservation disappears on reboot.
- **PID 4 (`System`) on port 80/443/445**: HTTP.sys, IIS, SQL Server Reporting Services, or SMB. Inspect with `netsh http show urlacl` and `Get-Service W3SVC, HTTP`; stop the owning Windows feature/service rather than killing PID 4.
- **IPv4 vs IPv6**: `localhost` may resolve to `::1` first while the server binds only `127.0.0.1`. Test `http://127.0.0.1:3000` and `http://[::1]:3000`; bind `0.0.0.0` or `::` if you need both.
- **TIME_WAIT**: connections in `TimeWait` are normal leftovers of closed connections (2 MSL) and do not block a well-behaved listener. Only an app without `SO_REUSEADDR` that binds the exact same 4-tuple is affected briefly.
- **LAN clients cannot connect while localhost works**: the server is bound to `127.0.0.1` only, or the firewall blocks it — see [Permissions, ACLs, Firewall, and Defender](./permissions-acls-firewall.md). Also check `netsh interface portproxy show all` for stale WSL/Docker proxies.

### File locks ("being used by another process")

- Typical errors: `The process cannot access the file because it is being used by another process` (WinError 32), `EBUSY`, `EPERM`, or `Access is denied` when linking/overwriting a running `.exe`. On Windows a running executable cannot be overwritten or deleted, unlike Linux.
- Common holders in dev work: a still-running `go build` output or `app.exe`, a `node` watcher, an IDE indexer, Explorer preview pane or thumbnailer, antivirus scan, OneDrive/Dropbox sync, Windows Search indexer, and database files held by a stopped-but-not-exited service.
- Find the holder with Sysinternals Handle (run elevated for other users' processes): `handle.exe -accepteula -nobanner "myapp.db"` or `handle.exe -accepteula -nobanner -p node.exe`. Or use Resource Monitor: `resmon` → CPU tab → Associated Handles → search for the file name.
- Quick PowerShell probe for loaded modules (slow, partial visibility): `Get-Process | Where-Object { $_.Modules.FileName -like '*myapp*' }`.
- Fix: close the owning app or stop its service (`Stop-Service`), stop the dev server with `Ctrl+C`, pause OneDrive sync, or wait for the scan to finish. For build outputs, add `.exe`/`obj`/`node_modules` exclusions or use a Dev Drive.

### Startup, power, and build performance

```powershell
Get-CimInstance Win32_StartupCommand | Select-Object Name, Command, Location, User | Format-Table -AutoSize
Get-ChildItem "$env:APPDATA\Microsoft\Windows\Start Menu\Programs\Startup"
Get-CimInstance Win32_OperatingSystem | Select-Object LastBootUpTime
powercfg /getactivescheme
```

- Disable startup items in Task Manager → Startup apps (or Settings → Apps → Startup) rather than deleting registry keys; `Get-CimInstance Win32_StartupCommand` shows what remains.
- High CPU while plugged in: switch from `Power saver` to `Balanced` or `High performance` (`powercfg /setactive SCHEME_MIN` for high performance, `SCHEME_BALANCED` for balanced).
- Slow builds on Windows usually come from Defender scanning every file, repos on `/mnt/c` in WSL, or antivirus/EDR filters. Move repos to a Dev Drive or WSL ext4, add narrow Defender exclusions for build caches, and check `Get-MpComputerStatus`.

## Solutions

### Safe default

1. **Free a port safely:** identify the PID, confirm its command line, stop only that process (or its parent dev server), then re-check:
   ```powershell
   Get-NetTCPConnection -LocalPort 3000 -ErrorAction SilentlyContinue | Select-Object State, OwningProcess
   Get-CimInstance Win32_Process -Filter "ProcessId=<PID>" | Select-Object Name, CommandLine
   Stop-Process -Id <PID> -Force
   Get-NetTCPConnection -LocalPort 3000 -ErrorAction SilentlyContinue
   ```
   Expected: the second `Get-NetTCPConnection` returns nothing and the app binds successfully. If the port is in an excluded range, switch ports or restart WinNAT as shown above.
2. **Stop a failing or unwanted service:** read its config and error first, then change startup type and restart:
   ```powershell
   sc.exe qc <ServiceName>
   Get-WinEvent -LogName System -MaxEvents 100 | Where-Object ProviderName -eq 'Service Control Manager' | Select-Object -First 5 TimeCreated, Id, Message
   Set-Service -Name <ServiceName> -StartupType Manual
   Start-Service -Name <ServiceName>
   Get-Service -Name <ServiceName>
   ```
   Expected: `Status` becomes `Running`; if it still fails, the event message names the binary or account problem.
3. **Unlock a file:** find the holder with `handle.exe` or `resmon`, close the app or stop the service, then retry the delete/build. For a running `.exe`, stop the process (`Get-Process myapp -ErrorAction SilentlyContinue | Stop-Process`) before rebuilding.
4. **Tame WSL and Defender memory/CPU:** cap the WSL VM in `%USERPROFILE%\.wslconfig`, run `wsl --shutdown`, and add narrow Defender exclusions for trusted build/cache directories only (elevated PowerShell):
   ```powershell
   Add-MpPreference -ExclusionPath "$env:LOCALAPPDATA\go-build"
   Add-MpPreference -ExclusionPath "$env:USERPROFILE\.gradle"
   Add-MpPreference -ExclusionPath "$env:USERPROFILE\src\myproject\node_modules"
   Get-MpPreference | Select-Object -ExpandProperty ExclusionPath
   ```
   **Security trade-off:** excluded paths are not scanned in real time. Never exclude `C:\`, `C:\Users`, or your whole profile, and prefer a Dev Drive for source trees.
5. **Trim startup load:** disable unneeded apps in Task Manager → Startup apps, keep the power plan at Balanced or High performance, and reboot once after changes.

### Alternatives and trade-offs

- **Sysinternals Suite** (`Process Explorer`, `Handle`, `TCPView`, `Autoruns`) for deeper inspection than Task Manager. Download from Microsoft Sysinternals or `winget search sysinternals`; `Autoruns` shows every autostart location (Run keys, services, scheduled tasks, shell extensions), so disable entries there only when you recognize them.
- **Dev Drive** for build-heavy work (Windows 11, ReFS, created at format time): better than broad Defender exclusions because it uses a performance mode; see [Package Managers, Install/Uninstall, and Disk Cleanup](./package-managers-install-cleanup.md).
- **Change the dev server port** instead of freeing 3000: quickest when the holder is a system service or excluded range. Prefer ports above 1024 outside the dynamic excluded ranges (for example 5173, 8080, 8443, 9000 — check `show excludedportrange`), or reserve a port persistently with `netsh int ipv4 add excludedportrange ... store=persistent` (admin; reduces the pool for Hyper-V/WSL).
- **Disable a service permanently** only if you know nothing depends on it (`Get-Service <name> -DependentServices`). Never disable WinDefend, WSearch, or Windows Update on a daily-driver machine.
- **Restart WinNAT** (`net stop winnat` / `net start winnat`) to clear dynamic port reservations; Docker and WSL networking stop until it restarts.

## Verify the fix

```powershell
Get-NetTCPConnection -LocalPort 3000 -ErrorAction SilentlyContinue   # no output = free
Get-Process -Id <PID> -ErrorAction SilentlyContinue                  # errors = process gone
Get-Service -Name <ServiceName> | Format-List Status, StartType     # Running
Get-NetTCPConnection -State Listen | Where-Object LocalPort -eq 3000 # only your app after restart
Get-Process Vmmem* -ErrorAction SilentlyContinue | Select-Object Name, @{n='MB';e={[int]($_.WS/1MB)}}
Get-MpPreference | Select-Object -ExpandProperty ExclusionPath
```

Passing result: the port is free before the app starts and owned by the app after, the process or service behaves as intended, WSL memory drops after `wsl --shutdown` and stays under the configured cap, and the machine idles at low CPU/disk. For a locked file, deleting or rebuilding it succeeds without a force-delete tool.

## Rollback and aftercare

```powershell
Set-Service -Name <ServiceName> -StartupType Automatic      # restore startup type
Remove-MpPreference -ExclusionPath "$env:LOCALAPPDATA\go-build"
Remove-MpPreference -ExclusionPath "$env:USERPROFILE\.gradle"
netsh int ipv4 delete excludedportrange protocol=tcp startport=3000 numberofports=1 store=persistent
```

Restart any app or service you stopped. If you changed `.wslconfig`, delete or edit the file and run `wsl --shutdown`. Removed startup entries can be re-enabled in Task Manager → Startup apps. Killed processes lose unsaved state — check for recovery files in the app. Keep an eye on Defender exclusions: review them quarterly and remove ones for projects you no longer build.

## Common mistakes

- `taskkill /IM node.exe /F` or killing every `java.exe`: takes down unrelated projects and IDE language servers.
- Killing PID 4 or `System` to free port 80/443; use `netsh http show urlacl`, IIS, or the owning service instead.
- Assuming a free port is available without checking `netsh interface ipv4 show excludedportrange protocol=tcp` when Hyper-V/WSL/Docker is installed.
- Typing `sc query` in PowerShell and getting `Set-Content` behavior; use `sc.exe`.
- Using a force-unlock/force-delete tool on a database or project file instead of closing the holder.
- Disabling Defender, Search, or Windows Update services globally to fix CPU spikes; use narrow exclusions, Dev Drive, or wait for scans/updates.
- Adding `C:\` or the whole user profile to Defender exclusions, or disabling Controlled Folder Access instead of allowing one app.
- Setting `autoMemoryReclaim` or `memory=` in `.wslconfig` without `wsl --shutdown`, or forgetting `store=persistent` on `netsh int ipv4 add excludedportrange` and losing the reservation after reboot.

## Official documentation

- [Get-NetTCPConnection](https://learn.microsoft.com/en-us/powershell/module/nettcpip/get-nettcpconnection) — parameters such as `-LocalPort`, `-State`, and `-OwningProcess`.
- [Dism](https://learn.microsoft.com/en-us/windows-server/administration/windows-commands/dism) — component store analysis and cleanup options referenced from disk cleanup.
- [Handle (Sysinternals)](https://learn.microsoft.com/en-us/sysinternals/downloads/handle) — syntax for finding which process holds a file open.

## Related pages

- [Permissions, ACLs, Firewall, and Defender](./permissions-acls-firewall.md)
- [WSL 2 and Docker Desktop on Windows](./wsl-and-docker-desktop.md)
- [Package Managers, Install/Uninstall, and Disk Cleanup](./package-managers-install-cleanup.md)
- [PowerShell and Command Prompt Essentials](./powershell-cmd-essentials.md)

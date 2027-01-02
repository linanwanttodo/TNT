---
title: PowerShell and Command Prompt Essentials
domain: windows
tags: [powershell, pwsh, cmd, execution-policy, profile, scripts, unblock-file, quoting, elevation, exit-codes, uac]
symptoms:
  - "running scripts is disabled on this system (PSSecurityException / UnauthorizedAccess)"
  - "The term 'x' is not recognized as the name of a cmdlet, function, script file, or operable program"
  - "The token '&&' is not a valid statement separator in this version"
  - "cannot be loaded because running scripts is disabled / not digitally signed"
  - "curl in PowerShell returns an object instead of downloading, or curl/sc/where behave differently than in cmd"
  - "script.ps1 opens in Notepad when double-clicked, or profile not loading"
  - "PowerShell window closes immediately or script error output disappears"
risk: low
---

# PowerShell and Command Prompt Essentials

## When to use

Use this page when a script or one-liner fails in Windows PowerShell 5.1 (`powershell.exe`), PowerShell 7 (`pwsh.exe`), or Command Prompt (`cmd.exe`), when execution policy or downloaded-file blocking stops a `.ps1`, or when quoting, redirection, exit codes, or elevation behave differently than expected.

## 30-second triage

1. Find out which shell and version you are in, and whether you are elevated:
   ```powershell
   $PSVersionTable.PSVersion
   ([Security.Principal.WindowsPrincipal][Security.Principal.WindowsIdentity]::GetCurrent()).IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)
   ```
   Healthy: a version such as `5.1.22621.4249` or `7.4.6`, and `True` only when you intentionally opened an elevated window. In cmd, run `ver` and `whoami /groups | findstr /i "12288"`.
2. Check the effective execution policy and where it comes from:
   ```powershell
   Get-ExecutionPolicy -List
   ```
   The first scope that is not `Undefined` wins in this order: `MachinePolicy`, `UserPolicy`, `Process`, `CurrentUser`, `LocalMachine`. `RemoteSigned` for `CurrentUser` is a normal developer setting; `Restricted` or `AllSigned` explains most script failures.
3. Check which executable or alias the name resolves to:
   ```powershell
   Get-Command java, python, git, curl, sc -All -ErrorAction SilentlyContinue | Format-Table CommandType, Name, Source, Version
   ```
   Healthy: the first row is the program you expect (`Application`), not an `Alias` or a stub in `WindowsApps`. If nothing is returned, the command is not on `PATH` — see [PATH and Environment Variables](./path-environment-variables.md).
4. Decision: execution policy or blocked file → Safe default below; syntax that works in cmd but fails in PowerShell → quoting/version section; command not found → PATH page; elevation needed → UAC section.

## Stop the bleeding

Do not "fix" script problems by running `Set-ExecutionPolicy Unrestricted -Scope LocalMachine` or by piping random internet scripts into `Invoke-Expression` (`iex (irm ...)`).

```powershell
# 1. Save the current policy so you can restore it
Get-ExecutionPolicy -List | Out-File "$HOME\execution-policy-backup.txt"

# 2. Back up your profile before touching it
if (Test-Path $PROFILE) { Copy-Item $PROFILE "$PROFILE.bak" -Force }

# 3. For a single untrusted script, inspect it, then unblock only that file
Get-Content .\script.ps1 -TotalCount 40
Unblock-File -Path .\script.ps1

# 4. Run one script without changing the machine policy
powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\script.ps1
```

`-ExecutionPolicy Bypass` on the command line applies only to that one process; it is the safe way to run a build script from an IDE or CI step. **DANGER:** never run `Remove-Item -Recurse -Force` on a path built from an unverified variable or profile, and never paste script content directly into an elevated prompt without reading it.

## Root cause and investigation

### Version differences: Windows PowerShell 5.1 vs PowerShell 7

| Feature | Windows PowerShell 5.1 (`powershell.exe`) | PowerShell 7 (`pwsh.exe`) |
| --- | --- | --- |
| Default on Windows | Preinstalled | Installed separately (`winget install --id Microsoft.PowerShell -e --source winget`) |
| Chain operators `&&` and `||` | Not supported: `The token '&&' is not a valid statement separator in this version` | Supported |
| Ternary `? :`, `??` | Not supported | Supported |
| `Out-File`/`>` default encoding | UTF-16LE | UTF-8 without BOM |
| `curl`, `wget` | Aliases for `Invoke-WebRequest` (use `curl.exe`) | Still aliases on Windows; use `curl.exe` |
| Execution policy | Stored and enforced separately from PowerShell 7 | Separate store; check `Get-ExecutionPolicy -List` in each shell |

Other aliases that surprise cmd users: `sc` is `Set-Content` in PowerShell, so use `sc.exe`; `where` is `Where-Object`, so use `where.exe`; `rm`, `cp`, `mv`, `ls`, `cat`, `ps`, `kill` map to PowerShell cmdlets with different arguments than the Linux tools.

### Execution policy and blocked scripts

```powershell
Get-ExecutionPolicy -List
Get-Item .\script.ps1 -Stream * -ErrorAction SilentlyContinue
Get-AuthenticodeSignature .\script.ps1 | Format-List Status, StatusMessage, SignerCertificate
```

- `Restricted`: no scripts, and profiles do not load. `RemoteSigned`: local scripts run; scripts downloaded from the internet need a signature or must be unblocked. `AllSigned`: everything must be signed. `Bypass`: nothing is blocked or warned.
- If `Get-ExecutionPolicy -List` shows `MachinePolicy` or `UserPolicy` set to something, Group Policy is in control; `Set-ExecutionPolicy` will print `overridden by the Group Policy` and the effective policy stays. Check with `gpresult /h "$HOME\gpresult.html"` and ask your administrator.
- A file downloaded via a browser, email, or chat carries the `Zone.Identifier` alternate data stream. `Unblock-File` removes it (`Get-Item file -Stream Zone.Identifier` returning nothing means it is unblocked). Right-click → Properties → **Unblock** does the same.
- `.ps1` files are associated with Notepad by design; double-clicking opens the editor. Run them from a terminal with `.\script.ps1` or `powershell.exe -File .\script.ps1`.

### Quoting, arguments, and exit codes

```powershell
# Spaces in path: use the call operator and quotes
& "C:\My Tools\run.ps1" -Name "value with spaces"

# Run from the current directory only with .\ (current dir is not on PATH)
.\build.ps1

# Native commands: PS 5.1 does not pass every argument as written; inspect or use --%
git commit -m "fix: handle spaces"
& git.exe log --pretty=format:'%h %s'

# Exit codes: cmdlets set $? and throw on -ErrorAction Stop; native exes set $LASTEXITCODE
& git.exe status
if ($LASTEXITCODE -ne 0) { Write-Error "git failed with $LASTEXITCODE" }
```

- Single quotes are literal; double quotes expand `$variables` and `` ` `` escapes (`"`r`n"` is CRLF). In PS 5.1, `&&` is a syntax error — use `;` and check `$LASTEXITCODE`, or wrap in `if`.
- `$ErrorActionPreference = 'Stop'` makes non-terminating cmdlet errors terminating; prefer per-call `-ErrorAction Stop` inside `try { } catch { }`.
- In PowerShell, `>` and `|` capture objects, not raw text. To pipe raw bytes or avoid re-encoding, use `cmd /c "tool.exe > out.txt"` or `Start-Process -RedirectStandardOutput`.
- `--%` stops PowerShell argument parsing for the rest of the line; use it for tools with their own quoting rules (for example `msbuild --% /p:Configuration=Release`).

### Elevation (UAC)

```powershell
# Open an elevated PowerShell window; UAC prompt appears
Start-Process pwsh -Verb RunAs

# Check whether the current shell is elevated
whoami /groups | findstr /i "12288"
```

- An elevated shell starts in `C:\Windows\System32` and does not see mapped network drives; `Set-Location` to your project first.
- Double-clicking a `.ps1` never elevates. If a script needs admin, have it re-launch itself with `Start-Process -Verb RunAs` or run the elevated window manually.
- Windows 11 24H2 and later include an optional `sudo` command (enable under Settings → System → For developers → Enable sudo); it behaves like Linux `sudo` for single commands.

### Profiles and cmd essentials

```powershell
$PROFILE                  # current user, current host (usually Documents\PowerShell\Microsoft.PowerShell_profile.ps1)
$PROFILE.CurrentUserAllHosts
Test-Path $PROFILE
notepad $PROFILE
```

Profiles are not created by default, and they only load if execution policy allows local scripts. A broken profile slows or breaks every shell — start with `pwsh -NoProfile` or `powershell.exe -NoProfile` to confirm, then fix the file.

Command Prompt equivalents worth knowing: `set NAME=value` (session only), `setx NAME value` (persistent, see PATH page), `dir /s /b pattern`, `where.exe name`, `tasklist`, `taskkill /PID <pid> /F`, `netstat -ano`, `sc.exe query <service>`, `chcp`, `type file`, `findstr /i text`, `robocopy src dst /MIR`, `%ERRORLEVEL%`, and `call other.bat` (without `call`, a batch file exits your script). cmd natively supports `&&` and `||`.

## Solutions

### Safe default

1. Allow your own scripts per user without weakening the machine:
   ```powershell
   Set-ExecutionPolicy -Scope CurrentUser -ExecutionPolicy RemoteSigned
   Get-ExecutionPolicy -List
   ```
   Expected: `CurrentUser` shows `RemoteSigned`, and `.\script.ps1` runs without prompting.
2. Unblock downloaded scripts instead of disabling policy:
   ```powershell
   Get-ChildItem -Path .\scripts -Filter *.ps1 -Recurse | Unblock-File
   ```
3. Diagnose "not recognized" before installing anything:
   ```powershell
   Get-Command <name> -All -ErrorAction SilentlyContinue | Format-List CommandType, Name, Source
   where.exe <name>
   ```
   If both are empty, install the tool or add its directory to `PATH` (see [PATH and Environment Variables](./path-environment-variables.md)). If it resolves to an alias or unexpected stub, call the real executable (`curl.exe`, `sc.exe`, `python.exe`) or fix the PATH order.
4. Install PowerShell 7 when you need modern syntax or predictable UTF-8 output:
   ```powershell
   winget install --id Microsoft.PowerShell -e --source winget --accept-source-agreements --accept-package-agreements
   pwsh -v
   ```
   Expected: `PowerShell 7.x.x`.

### Alternatives and trade-offs

- **AllSigned with a self-signed code-signing certificate**: appropriate for shared build servers and managed machines. Sign with `Set-AuthenticodeSignature -FilePath .\script.ps1 -Certificate $cert` and verify with `Get-AuthenticodeSignature`. More setup, and every script change needs a new signature.
- **`-ExecutionPolicy Bypass` per process** (IDE tasks, scheduled tasks, CI wrappers): no machine change, but anyone can pass the same flag, so it is convenience rather than a security boundary.
- **Group Policy**: use when the organization mandates policy; local `Set-ExecutionPolicy` output will say it is overridden.
- **`cmd.exe` or Git Bash**: fine for legacy `.bat` files and POSIX shell scripts; Git Bash is the easiest way to run `.sh` files on Windows without WSL. Do not mix syntax (`&&` works in cmd, not in PS 5.1; `$env:X` does not exist in cmd).
- **WSL** for bash-heavy toolchains: see [WSL 2 and Docker Desktop](./wsl-and-docker-desktop.md).

## Verify the fix

```powershell
Get-ExecutionPolicy -List
& .\script.ps1
Get-Item .\script.ps1 -Stream Zone.Identifier -ErrorAction SilentlyContinue
$PSVersionTable.PSVersion
```

Passing result: `CurrentUser` is `RemoteSigned` (or the policy your organization requires), the script runs and exits `0` (`$LASTEXITCODE`), the `Zone.Identifier` query prints nothing, and `pwsh -v` reports the expected version when you use PowerShell 7 features.

## Rollback and aftercare

```powershell
# Remove the per-user policy override (returns to the machine/group policy default)
Set-ExecutionPolicy -Scope CurrentUser -ExecutionPolicy Undefined

# Restore a saved profile
if (Test-Path "$PROFILE.bak") { Copy-Item "$PROFILE.bak" $PROFILE -Force }
```

Re-downloading or copying a file from a browser restores the `Zone.Identifier` block; that is expected. Keep `$HOME\execution-policy-backup.txt` until you confirm other tools (IDE terminals, build scripts) still work. If you install PowerShell 7, remember its execution policy is separate from Windows PowerShell 5.1 — set both per user.

## Common mistakes

- Setting `Unrestricted` or `Bypass` at `LocalMachine` scope to fix one script; it weakens every user and every future script.
- Blindly piping remote installers to `iex`: download, read, and `Unblock-File` instead.
- Editing `$PROFILE` while execution policy blocks profile loading, then blaming the profile; test with `-NoProfile`.
- Using `curl` or `wget` in PowerShell 5.1 expecting the Linux tools; call `curl.exe`.
- Using `sc stop ...` in PowerShell — `sc` is `Set-Content`; use `sc.exe`.
- Assuming `$LASTEXITCODE` is set by cmdlets or forgetting to check it after native commands.
- Writing `&&` in a script that must run on preinstalled Windows PowerShell 5.1.
- Running an entire IDE as Administrator permanently: files and configs get created with elevated ownership and drag-and-drop from Explorer breaks.

## Official documentation

- [Set-ExecutionPolicy](https://learn.microsoft.com/en-us/powershell/module/microsoft.powershell.security/set-executionpolicy) — scopes, precedence, and how Group Policy overrides local settings.
- [about_Execution_Policies](https://learn.microsoft.com/en-us/powershell/module/microsoft.powershell.core/about/about_execution_policies) — exact meaning of `Restricted`, `RemoteSigned`, `AllSigned`, and `Bypass`.
- [about_Profiles](https://learn.microsoft.com/en-us/powershell/module/microsoft.powershell.core/about/about_profiles) — profile paths, load order, and `-NoProfile`.

## Related pages

- [PATH and Environment Variables](./path-environment-variables.md)
- [Java, Node.js, Python, and Go on Windows](./runtimes-java-node-python-go.md)
- [Long Paths, Encodings, and CRLF Line Endings](./long-paths-encoding-line-endings.md)
- [Processes, Services, Ports, and Performance](./processes-services-ports-performance.md)

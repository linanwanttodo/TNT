---
title: PATH and Environment Variables on Windows
domain: windows
tags: [path, environment-variables, setx, where.exe, get-command, path-conflicts, windowsapps, app-execution-aliases, user-vs-machine, java_home, gopath]
symptoms:
  - "'python' is not recognized as an internal or external command, operable program or batch file"
  - "'node' is not recognized as the name of a cmdlet, function, script file, or operable program"
  - "where.exe python shows multiple entries or the wrong version runs"
  - "PATH was changed but a new terminal still uses the old value"
  - "setx truncated PATH, or 'The input line is too long' / 'WARNING: The data being saved is truncated to 1024 characters'"
  - "python opens the Microsoft Store or prints 'Python was not found; run without arguments to install from the Microsoft Store'"
  - "Access is denied when setting a machine environment variable"
  - "an environment variable is missing in an already-open IDE or Explorer-launched app"
risk: medium
---

# PATH and Environment Variables on Windows

## When to use

Use this page when a tool is installed but not found in the terminal, when the wrong version of `java`, `node`, `python`, or `go` runs, after a PATH edit appears to have no effect, or when a corrupted PATH must be repaired from a backup.

## 30-second triage

1. See every match and its order:
   ```powershell
   where.exe python
   Get-Command python -All -ErrorAction SilentlyContinue | Format-Table CommandType, Name, Source, Version
   ```
   Healthy: the first row is the executable you expect. If the first match is `...\WindowsApps\python.exe`, an Oracle `javapath` shim, or an old install directory, the problem is PATH order or a leftover entry.
2. Check the three PATH scopes and their sizes:
   ```powershell
   ($env:Path -split ';' | Where-Object { $_ }).Count
   [Environment]::GetEnvironmentVariable('Path','Machine')
   [Environment]::GetEnvironmentVariable('Path','User')
   ```
   Healthy: both persistent values are short, contain no empty entries, no quoted paths, and no duplicates. A `User` value close to 1024 characters means an earlier `setx` may have truncated or duplicated it.
3. Find duplicate and suspicious entries in the current session:
   ```powershell
   $env:Path -split ';' | Where-Object { $_ } | Group-Object | Where-Object Count -gt 1 | Select-Object Count, Name
   $env:Path -split ';' | Select-String -Pattern 'WindowsApps|javapath|Oracle|Python|nodejs|nvm|Go\\bin'
   ```
4. Decision: entry missing → add it (Safe default); wrong version wins → reorder or remove the conflicting entry; PATH truncated or garbled → restore from backup (Rollback); variable missing only in one app → restart that app or fix its launch environment.

## Stop the bleeding

Back up both persistent PATH values before any edit:

```powershell
$stamp = Get-Date -Format yyyyMMdd-HHmmss
[Environment]::GetEnvironmentVariable('Path','User') | Set-Content "$HOME\path-user-$stamp.txt"
[Environment]::GetEnvironmentVariable('Path','Machine') | Set-Content "$HOME\path-machine-$stamp.txt"
Get-Item "$HOME\path-user-$stamp.txt", "$HOME\path-machine-$stamp.txt" | Select-Object Name, Length
```

Do not run `setx PATH "%PATH%;C:\new\dir"`: it merges the machine and user PATH into your user variable, duplicates entries, expands `%VAR%` references, and silently truncates at 1024 characters. Do not edit `HKLM` environment values from a non-elevated shell, and do not remove `C:\Windows\System32` or `C:\Windows` from the machine PATH — that breaks most of Windows.

## Root cause and investigation

### How Windows composes PATH

- Persistent values live in the registry: machine scope at `HKLM\SYSTEM\CurrentControlSet\Control\Session Manager\Environment` (usually `REG_EXPAND_SZ`), user scope at `HKCU\Environment` (`REG_EXPAND_SZ` or `REG_SZ`).
- A new process receives machine PATH first, then user PATH, joined with `;`. Within a scope, earlier entries win; machine entries therefore win over user entries of the same name.
- Running processes keep the environment they started with. `setx`, `[Environment]::SetEnvironmentVariable(...)`, and the System Properties dialog update the registry only; Explorer, terminals, IDEs, and services keep the old value until they restart. Signing out and back in refreshes Explorer for everything launched from the Start menu.
- Session-only changes: `$env:NAME = 'value'` in PowerShell and `set NAME=value` in cmd affect only that process and its children.

```powershell
Get-ChildItem Env: | Sort-Object Name | Select-Object -First 15
[Environment]::GetEnvironmentVariable('JAVA_HOME','User')
[Environment]::GetEnvironmentVariable('JAVA_HOME','Machine')
reg query "HKCU\Environment"
reg query "HKLM\SYSTEM\CurrentControlSet\Control\Session Manager\Environment"
```

### Where PATH conflicts come from

- **App Execution Aliases**: `%LOCALAPPDATA%\Microsoft\WindowsApps` holds zero-byte reparse stubs such as `python.exe` and `python3.exe` that open the Microsoft Store or print `Python was not found; run without arguments to install from the Microsoft Store`. Turn them off under Settings → Apps → Advanced app settings → App execution aliases, or install Python and make sure its directory comes first.
- **Leftover installers**: Oracle's `C:\Program Files\Common Files\Oracle\Java\javapath`, old `C:\Program Files\Java\jdk-*\bin`, `C:\Python27`, or an uninstalled tool's folder that no longer exists.
- **Version managers**: nvm-windows uses a symlink at `C:\Program Files\nodejs`; fnm/Volta/Scoop shims live in the user profile (`%APPDATA%\fnm`, `%LOCALAPPDATA%\Volta\bin`, `%USERPROFILE%\scoop\shims`). Running two managers for one runtime causes one to overwrite the other's shim.
- **Wrong directory added**: adding `C:\Program Files\Java\jdk-21` instead of `...\bin`, or adding a project folder instead of the folder containing the `.exe`.
- **Quotes and trailing backslashes**: `"C:\Program Files\Tool"` stored with literal quotes is treated as a relative path and never matches; trailing `\` is tolerated but inconsistent.
- **Architecture**: 32-bit tools look at `HKLM\SOFTWARE\WOW6432Node`; a 32-bit shell can see a different registry view than a 64-bit shell.

### Other environment variables developers rely on

| Variable | Used by | Notes |
| --- | --- | --- |
| `JAVA_HOME` | Maven, Gradle, IDEs, some launchers | JDK root (contains `bin\java.exe`), no quotes, no `\bin`, no trailing `\` |
| `GOPATH`, `GOROOT`, `GOBIN`, `GOPROXY` | Go | Prefer `go env -w` over Windows env vars; `GOROOT` is set by the MSI |
| `PYTHONUTF8`, `PYTHONIOENCODING` | Python | Force UTF-8 instead of the system code page |
| `NODE_OPTIONS` | Node.js | For example `--max-old-space-size=4096` |
| `HTTP_PROXY`, `HTTPS_PROXY`, `NO_PROXY` | many CLIs | Some tools read lowercase variants only |
| `DOTNET_ROOT` | .NET | Needed when multiple SDKs are installed side by side |

`[Environment]::SetEnvironmentVariable` may store a value as plain `REG_SZ`; if a value must contain `%VAR%` references that expand, confirm the registry type is `REG_EXPAND_SZ` (use `reg add ... /t REG_EXPAND_SZ` or the System Properties dialog). Prefer absolute paths and avoid `%VAR%` inside new entries.

## Solutions

### Safe default

Add one directory to the **user** PATH without using `setx` (no admin needed):

```powershell
$dir = 'C:\Users\lin\AppData\Local\Programs\Python\Python312\Scripts'   # edit this
$p = [Environment]::GetEnvironmentVariable('Path','User')
$parts = @($p -split ';' | Where-Object { $_ })
if ($parts -notcontains $dir) {
    [Environment]::SetEnvironmentVariable('Path', (($parts + $dir) -join ';'), 'User')
    "Added: $dir"
} else {
    "Already present: $dir"
}
```

Open a **new** terminal and verify:

```powershell
where.exe python
python --version
```

Expected: the new directory appears first (or before the unwanted entry) and the version matches the install.

Remove a stale entry the same way, filtering it out and writing the remainder back:

```powershell
$drop = 'C:\Program Files\Common Files\Oracle\Java\javapath'   # edit this
$parts = @([Environment]::GetEnvironmentVariable('Path','User') -split ';' | Where-Object { $_ -and $_ -ne $drop })
[Environment]::SetEnvironmentVariable('Path', ($parts -join ';'), 'User')
```

Refresh the current PowerShell session from the registry instead of reopening everything (this discards session-only additions):

```powershell
$env:Path = [Environment]::GetEnvironmentVariable('Path','Machine') + ';' + [Environment]::GetEnvironmentVariable('Path','User')
```

For machine-scope changes, open an elevated PowerShell and use the same pattern with `'Machine'`. Use `setx` only for single non-PATH variables and short values, for example `setx JAVA_HOME "C:\Program Files\Eclipse Adoptium\jdk-21.0.5.11-hotspot"`; for machine scope `setx /M` needs elevation. Prefer the GUI (`SystemPropertiesAdvanced.exe` → Environment Variables) when editing by hand — it validates entries and does not truncate at 1024 characters.

If a newly launched Start-menu app still sees the old value, restart Explorer (taskbar flashes briefly and returns) or sign out:

```powershell
Stop-Process -Name explorer -Force
```

### Alternatives and trade-offs

- **Let a version manager own PATH**: nvm-windows, fnm, Volta, Scoop shims, or `py` for Python keep one stable directory on PATH and switch versions behind it. Best for multiple runtime versions; see [Java, Node.js, Python, and Go on Windows](./runtimes-java-node-python-go.md).
- **Per-project environment files**: `.env` with direnv, IDE run configurations, or `scripts/env.ps1` keep project variables out of the global registry. No global side effects, but every tool must opt in.
- **User scope vs machine scope**: user scope needs no admin and is safer for developer tools; machine scope applies to services and all users, so use it only for system-wide runtimes. Machine PATH wins on conflicts, so a machine-wide old JDK can shadow your user-scope newer one.
- **Symlink or shim into an existing PATH directory**: works when you cannot edit PATH (locked-down machines), but leaves an invisible dependency.
- **Registry `REG_EXPAND_SZ` edits with `reg add`**: needed for `%VAR%` expansion; riskier than the GUI or `[Environment]` API.

## Verify the fix

```powershell
# New terminal
where.exe python
Get-Command python -All | Format-Table Name, Source, Version
($env:Path -split ';' | Where-Object { $_ }) -notcontains ''
$env:Path -split ';' | Group-Object | Where-Object Count -gt 1
[Environment]::GetEnvironmentVariable('Path','User').Length
```

Passing result: `where.exe` lists the intended executable first, the PATH has no empty entries or duplicates, and the user PATH length stays well under 1024 characters. Re-run the failing command (`java -version`, `node -v`, `go version`) and confirm the expected version.

## Rollback and aftercare

Restore the exact text captured in Stop the bleeding:

```powershell
$backup = Get-Content "$HOME\path-user-YYYYMMDD-HHMMSS.txt" -Raw   # use the real timestamped file
[Environment]::SetEnvironmentVariable('Path', $backup.TrimEnd("`r","`n"), 'User')
```

For machine scope, run the same restore elevated with `'Machine'`. Then restart Explorer or sign out and back in. If the backup is missing, reconstruct PATH from `Machine` + `User` values shown by System Properties, keeping `C:\Windows\System32`, `C:\Windows`, `C:\Windows\System32\Wbem`, and `C:\Windows\System32\WindowsPowerShell\v1.0\` intact. Delete old `path-*.txt` backups only after the new terminal, IDE, and Start-menu apps all resolve the right tools.

## Common mistakes

- `setx PATH "%PATH%;C:\new"`: duplicates entries, mixes machine PATH into user PATH, expands variables, and truncates at 1024 characters.
- Editing the registry PATH by hand without a backup or while pointing at the wrong hive.
- Expecting already-open terminals, VS Code windows, or services to pick up a persistent change; restart them.
- Adding a path with surrounding quotes or adding the parent of `bin` instead of `bin` itself.
- Removing `System32` or `Windows` from machine PATH while "cleaning up" duplicates.
- Installing a second version manager and then deleting its folder without removing its PATH entry.
- Using `setx` from a non-elevated shell with `/M` and assuming it worked; it prints `ERROR: Access is denied.` and changes nothing.
- Leaving the Microsoft Store `python.exe` alias enabled while also installing python.org Python, then wondering which interpreter runs.

## Official documentation

- [about_Environment_Variables](https://learn.microsoft.com/en-us/powershell/module/microsoft.powershell.core/about/about_environment_variables) — scopes, drives, and how PowerShell reads and writes variables.
- [setx](https://learn.microsoft.com/en-us/windows-server/administration/windows-commands/setx) — persistence behavior, `/M`, and the 1024-character limit.
- [Get-Command](https://learn.microsoft.com/en-us/powershell/module/microsoft.powershell.core/get-command) — resolving executables, aliases, and `-All` precedence.

## Related pages

- [Java, Node.js, Python, and Go on Windows](./runtimes-java-node-python-go.md)
- [PowerShell and Command Prompt Essentials](./powershell-cmd-essentials.md)
- [Package Managers, Install/Uninstall, and Disk Cleanup](./package-managers-install-cleanup.md)
- [Long Paths, Encodings, and CRLF Line Endings](./long-paths-encoding-line-endings.md)

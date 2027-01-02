---
title: Long Paths, Encodings, and CRLF Line Endings
domain: windows
tags: [long-paths, max-path, longpathsenabled, symlink, developer-mode, crlf, lf, utf-8, bom, chcp, encoding, gitattributes, autocrlf, mojibake]
symptoms:
  - "Filename too long / The specified path, file name, or both are too long / ENAMETOOLONG / File name too long"
  - "You do not have sufficient privilege to perform this operation when creating symlinks"
  - "bash: ./script.sh: /bin/bash^M: bad interpreter: No such file or directory"
  - "env: 'node\\r': No such file or directory or $'\\r': command not found"
  - "garbled Chinese text (mojibake), or UnicodeDecodeError: 'gbk' codec can't decode byte / UnicodeEncodeError: 'gbk' codec can't encode character"
  - "JSON.parse fails with Unexpected token 'ï»¿' or Python raises JSONDecodeError: Unexpected UTF-8 BOM"
  - "git diff shows every line changed on Windows; LF will be replaced by CRLF warning"
  - "PowerShell Out-File output is rejected by Linux tools or shows as UTF-16"
risk: low
---

# Long Paths, Encodings, and CRLF Line Endings

## When to use

Use this page when a path longer than 260 characters breaks a clone, install, or build; when symlink creation fails with a privilege error; when files saved on Windows fail on Linux, WSL, or Docker because of CRLF or a BOM; or when Chinese or other non-ASCII text is garbled between cmd, PowerShell, Python, Java, Node, and files.

## 30-second triage

1. Check long-path support and find paths near the limit:
   ```powershell
   Get-ItemPropertyValue 'HKLM:\SYSTEM\CurrentControlSet\Control\FileSystem' -Name LongPathsEnabled
   Get-ChildItem . -Recurse -File -ErrorAction SilentlyContinue | Where-Object { $_.FullName.Length -gt 240 } | Select-Object -First 10 FullName, @{n='Len';e={$_.FullName.Length}}
   ```
   Healthy: `LongPathsEnabled` is `1` and no working files exceed 260 characters. `0` or a missing value explains long-path errors in long-path-aware tools.
2. Check symlink privilege and Developer Mode:
   ```powershell
   whoami /priv | findstr /i "SeCreateSymbolicLinkPrivilege"
   Get-ItemProperty 'HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\AppModelUnlock' -Name AllowDevelopmentWithoutDevLicense -ErrorAction SilentlyContinue
   ```
   Healthy: the privilege is listed and enabled in an elevated shell, or `AllowDevelopmentWithoutDevLicense` is `1` (Developer Mode on). Otherwise symlink creation fails.
3. Inspect a file's bytes, encoding, and line endings:
   ```powershell
   Format-Hex -Path .\file.sh | Select-Object -First 2
   $bytes = [IO.File]::ReadAllBytes('.\file.sh'); "CRLF count: " + ([regex]::Matches([Text.Encoding]::UTF8.GetString($bytes), "`r`n")).Count
   chcp
   ```
   Healthy: first bytes are text (no `EF BB BF` UTF-8 BOM, no `FF FE` UTF-16 BOM); a `.sh` file has zero CRLF; `chcp` is `65001` if you rely on UTF-8 in cmd.
4. Decision: path too long → Long paths section; symlink error → Developer Mode/Junctions; CRLF/LF → Line endings; garbled text or BOM errors → Encodings.

## Stop the bleeding

- Do not run `sed -i`, `dos2unix`, or PowerShell `Set-Content` across a whole repository before checking which files are text and which are binary (images, PDFs, archives, `.exe`, `.dll`); converting binaries corrupts them.
- Back up before converting or renormalizing:
  ```powershell
  Copy-Item .\script.sh .\script.sh.bak
  git status --short          # know what is dirty before touching line endings
  ```
- Do not enable the system-wide "Beta: Use Unicode UTF-8 for worldwide language support" setting casually; it changes the ANSI code page for every legacy app and can break older software.
- Do not set `LongPathsEnabled` and assume every tool honors it; apps must also be long-path aware or receive `\\?\` paths.
- **DANGER:** when deleting test folders with long paths, quote the `\\?\` path exactly and never build it from an unverified wildcard; `Remove-Item -LiteralPath "\\?\C:\..." -Recurse -Force` targets one exact tree.

## Root cause and investigation

### Long paths (MAX_PATH = 260)

- The Win32 API limits paths to 260 characters (`MAX_PATH`) unless the app opts in. Since Windows 10 version 1607, two conditions enable longer paths (up to about 32,767 characters): the registry value `HKLM\SYSTEM\CurrentControlSet\Control\FileSystem\LongPathsEnabled` (DWORD `1`) and an app manifest declaring `longPathAware`. The registry value is cached per process, so reboot (or restart the app) after changing it.
- Group Policy equivalent for managed machines: Computer Configuration → Administrative Templates → System → Filesystem → **Enable Win32 long paths**; apply with `gpupdate /force` and check `gpresult /h "$HOME\gpresult.html"`.
- `\\?\` bypasses normalization and the 260 limit for one path: `\\?\C:\very\long\path` or `\\?\UNC\server\share\path`. It requires backslashes only, no `.` or `..` segments, and an absolute path. Tools that accept it: `cmd` built-ins, `robocopy`, `tar`, PowerShell `-LiteralPath`, most C/C++/Go/Node APIs.
- Tool-specific support: Git needs `git config --system core.longpaths true` (elevated) or `--global`; Python 3.6+ and Go are long-path aware when the registry setting is on; Node.js handles long paths internally for most `fs` calls but some native modules and older npm packages still fail; Java and older .NET Framework tools vary.
- Workarounds when you cannot enable the registry: clone into a short root such as `C:\src\<repo>` instead of `C:\Users\<name>\Documents\Projects\<repo>`, map a drive letter with `subst X: C:\very\long\root` (remove with `subst X: /D`), or use a directory junction.
- Enable long paths (elevated PowerShell, then reboot):
  ```powershell
  New-ItemProperty -Path 'HKLM:\SYSTEM\CurrentControlSet\Control\FileSystem' -Name LongPathsEnabled -Value 1 -PropertyType DWord -Force
  # or: reg add "HKLM\SYSTEM\CurrentControlSet\Control\FileSystem" /v LongPathsEnabled /t REG_DWORD /d 1 /f
  ```

### Symlinks and Developer Mode

```powershell
# Settings -> System -> For developers -> Developer Mode (or elevated registry below)
reg add "HKLM\SOFTWARE\Microsoft\Windows\CurrentVersion\AppModelUnlock" /v AllowDevelopmentWithoutDevLicense /t REG_DWORD /d 1 /f
# Or for one command only: run the shell elevated
mklink /D .\link .\target
New-Item -ItemType SymbolicLink -Path .\link -Target .\target
New-Item -ItemType Junction -Path .\junc -Target C:\real\dir
```

- Creating symbolic links requires `SeCreateSymbolicLinkPrivilege`, held by administrators or granted by Developer Mode. Without either, `mklink`, `New-Item -ItemType SymbolicLink`, `git checkout` of symlinked files, `npm link`, and pnpm's store fail with `You do not have sufficient privilege to perform this operation` or `A required privilege is not held by the client`.
- **Junctions** (`mklink /J`, `New-Item -ItemType Junction`) redirect directories on the same volume without any privilege; use them as a non-admin alternative.
- Git: if symlinks in the repo cannot be created, either enable Developer Mode before cloning or set `git config --global core.symlinks false` (symlinks are checked out as plain text files containing the target path — builds relying on them may break). `fsutil behavior query SymlinkEvaluation` shows which symlink types are allowed (local vs remote).
- Inspect a link: `Get-Item .\link | Select-Object LinkType, Target` or `dir /AL` in cmd. Deleting a symlink removes the link, not its target; be careful with `Remove-Item -Recurse` on directories containing junctions.

### Encodings: code pages, UTF-8, and BOM

- Windows has two legacy code pages: the **OEM** code page used by cmd/console (for example `936` GBK on Chinese Windows, `437`/`850` on English Windows) and the **ANSI** code page used by legacy apps and some Windows PowerShell defaults (`936` GBK, `1252` Western). Check with `chcp`, `Get-WinSystemLocale`, and `Get-ItemProperty HKLM:\SYSTEM\CurrentControlSet\Control\Nls\CodePage | Select-Object ACP, OEMCP`.
- PowerShell defaults differ by version: Windows PowerShell 5.1 writes UTF-16LE with `>` and `Out-File`, and ANSI with `Set-Content`/`Add-Content`; PowerShell 7 writes UTF-8 without BOM for all of them. Always pass `-Encoding` explicitly in scripts that run on both.
- BOMs: UTF-8 BOM bytes `EF BB BF` break JSON parsers (`Unexpected token 'ï»¿'`), shell shebangs (`bad interpreter`), some YAML/TOML parsers, and `javac` in older JDKs; UTF-16 BOM `FF FE` makes tools see NUL bytes. `Format-Hex -Path file | Select-Object -First 2` shows the first bytes. Python source accepts a UTF-8 BOM, but `open(..., encoding='utf-8')` leaves `\ufeff` in the string unless you use `encoding='utf-8-sig'`.
- Reading and writing UTF-8 without BOM in Windows PowerShell 5.1:
  ```powershell
  $text = [IO.File]::ReadAllText('.\file.json')                      # detects BOM, assumes UTF-8/ANSI otherwise
  [IO.File]::WriteAllText('.\file.json', $text, [Text.UTF8Encoding]::new($false))
  ```
  In PowerShell 7 use `Set-Content -Path .\file.json -Value $text -Encoding utf8NoBOM` (the default) or `-Encoding utf8BOM` when a BOM is explicitly needed. `-Encoding utf8` in 5.1 writes a BOM; in 7 it writes no BOM.
- Console and native pipelines: `chcp 65001` switches cmd to UTF-8; in PowerShell set `[Console]::InputEncoding = [Console]::OutputEncoding = [Text.UTF8Encoding]::new()` and `$OutputEncoding = [Text.UTF8Encoding]::new()` for native commands. Windows Terminal defaults to UTF-8; legacy `conhost` windows may still need the code page change.
- Python on Chinese Windows defaults to the ANSI code page unless UTF-8 mode is on: set `PYTHONUTF8=1` (or `python -X utf8`) and `PYTHONIOENCODING=utf-8` for redirected output; open files with explicit `encoding='utf-8'`. Python 3.15+ enables UTF-8 mode by default.
- Java: before JDK 18 the default charset follows the Windows code page (`GBK`/`CP1252`), so files and console output differ from Linux. JDK 18+ defaults to UTF-8 (JEP 400); for older JDKs pass `-Dfile.encoding=UTF-8` or set `JAVA_TOOL_OPTIONS=-Dfile.encoding=UTF-8`, and compile with `javac -encoding UTF-8`.
- Node.js reads and writes UTF-8 by default (`fs.readFileSync(path, 'utf8')`); output to the console is Unicode and displays correctly only when the terminal code page/font supports it. `iconv-lite` handles GBK when you must read legacy files.
- Mojibake diagnosis: if a file shows `ä¸­æ–‡`, UTF-8 bytes were decoded as Latin-1/CP1252; if it shows `涓枃`, UTF-8 bytes were decoded as GBK. Reopen with the correct encoding rather than editing the garbled text; `Get-Content .\file -Encoding UTF8` or `[Text.Encoding]::GetEncoding(936)` in .NET can read legacy GBK files.

### Line endings: CRLF vs LF

```powershell
git config --show-origin --get core.autocrlf
git ls-files --eol | Select-String 'crlf'
git ls-files --eol | Select-String 'w/crlf|i/crlf' | Select-Object -First 20
```

- Windows tools traditionally write CRLF (`\r\n`); Linux, macOS, WSL, Docker, and most build tools expect LF (`\n`). `.bat`/`.cmd` files should stay CRLF; `.sh`, `Makefile`, `Dockerfile`, shebang scripts, and config files used by Linux containers must be LF.
- A shell script with CRLF fails with `/bin/bash^M: bad interpreter` or `$'\r': command not found`; `env: 'node\r': No such file or directory` comes from a CRLF `.env` or config file.
- Git line-ending settings: `core.autocrlf=true` converts LF→CRLF on checkout and CRLF→LF on commit (classic Windows setting); `input` converts on commit only (Linux/macOS); `false` stores bytes as-is. `core.eol` selects `native`/`crlf`/`lf` when `autocrlf` does not decide. WSL Git reads Linux config, not Windows Git config — using both on the same repo without `.gitattributes` produces whole-file diffs.
- Recommended team-neutral setup: set `core.autocrlf=false` and let `.gitattributes` decide:
  ```gitattributes
  * text=auto
  *.sh text eol=lf
  *.bash text eol=lf
  *.bat text eol=crlf
  *.cmd text eol=crlf
  *.png binary
  *.jpg binary
  *.zip binary
  *.exe binary
  ```
  After adding or changing `.gitattributes`, renormalize tracked files once: `git add --renormalize .` then review and commit.
- Convert one file safely:
  ```powershell
  $p = '.\script.sh'
  $t = [IO.File]::ReadAllText($p) -replace "`r`n", "`n"
  [IO.File]::WriteAllText($p, $t, [Text.UTF8Encoding]::new($false))
  ```
  In Git Bash or WSL: `sed -i 's/\r$//' script.sh` or `dos2unix script.sh`; reverse with `unix2dos` or `-replace "`n", "`r`n"`. `.editorconfig` with `end_of_line = lf` and `charset = utf-8` keeps editors consistent.

## Solutions

### Safe default

1. **Enable long paths once per machine** (elevated PowerShell, then reboot):
   ```powershell
   New-ItemProperty -Path 'HKLM:\SYSTEM\CurrentControlSet\Control\FileSystem' -Name LongPathsEnabled -Value 1 -PropertyType DWord -Force
   git config --global core.longpaths true
   ```
   Keep repositories in a short root such as `C:\src\` to stay well below the limit.
2. **Fix symlink errors** without elevation: Settings → System → For developers → Developer Mode on; for a single command, run an elevated terminal; for directories, prefer `New-Item -ItemType Junction`.
3. **Standardize a repo on UTF-8 without BOM and LF**:
   ```powershell
   git config core.autocrlf false
   # add .gitattributes as shown above, then:
   git add --renormalize .
   git status --short
   ```
   Commit the `.gitattributes` change and the renormalized files together; verify `git ls-files --eol` shows `i/lf` for text files.
4. **Fix a single script or config** that fails on Linux/WSL with `\r` or BOM:
   ```powershell
   $p = '.\deploy.sh'
   $t = [IO.File]::ReadAllText($p) -replace "`r`n", "`n"
   [IO.File]::WriteAllText($p, $t, [Text.UTF8Encoding]::new($false))
   Format-Hex -Path $p | Select-Object -First 1
   ```
5. **Force UTF-8 for Python/Java tools**:
   ```powershell
   [Environment]::SetEnvironmentVariable('PYTHONUTF8','1','User')
   [Environment]::SetEnvironmentVariable('JAVA_TOOL_OPTIONS','-Dfile.encoding=UTF-8','User')
   ```
   Open a new terminal; verify with `python -c "import locale; print(locale.getpreferredencoding(False))"` and `java -XshowSettings:properties -version 2>&1 | Select-String file.encoding`.

### Alternatives and trade-offs

- **`\\?\` prefixes** in scripts when you cannot change the registry: works without reboot, but paths must be absolute, backslash-only, and many tools mishandle them in UI or globbing.
- **`subst` drive mapping or a junction** for a single deep tree: quick, no registry change; drive mappings are per-session and invisible to elevated processes unless created elevated.
- **Group Policy long paths** for managed fleets: consistent across machines, requires admin/GPO access.
- **UTF-8 system locale beta** (Control Panel → Region → Administrative → Change system locale → Use Unicode UTF-8): fixes legacy ANSI apps globally, but can break old applications that expect GBK/CP1252 and requires a reboot; not a first choice.
- **`core.autocrlf=true`** on Windows-only teams: simplest for solo Windows work, but causes whole-file diffs when Linux/WSL users or CI share the repo. `.gitattributes` is safer for cross-platform teams.
- **`core.symlinks=false`** when Developer Mode is blocked by policy: avoids checkout failures, but symlinked files become plain text and builds depending on them break.
- **PowerShell 7** for file writing in scripts: consistent UTF-8 no-BOM defaults and `utf8NoBOM`, versus explicit .NET calls in 5.1.

## Verify the fix

```powershell
# Long paths: create and remove a >260 character path using the extended prefix
$base = '\\?\C:\temp-longpath-test'
New-Item -ItemType Directory -Path "$base\$('a'*120)\$('b'*120)" -Force | Out-Null
Test-Path "$base\$('a'*120)\$('b'*120)"
Remove-Item -LiteralPath $base -Recurse -Force

# Symlink
New-Item -ItemType SymbolicLink -Path .\symlink-test -Target .\existing-file
(Get-Item .\symlink-test).LinkType

# Encoding and line endings
Format-Hex -Path .\deploy.sh | Select-Object -First 1
git ls-files --eol | Select-Object -First 10
git diff --stat
```

Passing result: `Test-Path` returns `True` and cleanup removes the tree; `LinkType` prints `SymbolicLink`; the hex dump starts with `23 21` (`#!`) with no `EF BB BF`; `git ls-files --eol` shows `i/lf w/lf` for shell scripts and no unexpected `w/crlf`; `git diff` after renormalization shows no spurious whole-file changes.

## Rollback and aftercare

- Turn long paths back off with `Set-ItemProperty 'HKLM:\SYSTEM\CurrentControlSet\Control\FileSystem' -Name LongPathsEnabled -Value 0` and reboot; remove `core.longpaths` with `git config --global --unset core.longpaths`.
- Turn Developer Mode off under Settings → System → For developers; existing symlinks remain but new ones need elevation.
- Restore converted files from `.bak` copies; revert `.gitattributes` and run `git add --renormalize .` again if needed; `git checkout -- <file>` restores the committed version.
- Remove `PYTHONUTF8`/`JAVA_TOOL_OPTIONS` with `[Environment]::SetEnvironmentVariable('PYTHONUTF8',$null,'User')`.
- Delete long-path test folders with `Remove-Item -LiteralPath "\\?\C:\temp-longpath-test" -Recurse -Force` if a normal delete fails.

## Common mistakes

- Enabling `LongPathsEnabled` without rebooting, or expecting a 32-bit/old app without `longPathAware` to honor it.
- Using `\\?\` with forward slashes, relative paths, or `..` segments; the prefix disables normalization.
- Rewriting files with PowerShell 5.1 `Out-File`/`>` and shipping UTF-16LE or a BOM that breaks JSON or shebangs.
- Running `dos2unix` or `sed -i` over binary files or a whole repository without checking `git status`.
- Setting `core.autocrlf=false` on a repo that already has mixed endings without renormalizing through `.gitattributes`.
- Editing garbled text instead of reopening the file with the correct source encoding.
- Running `chmod` on `/mnt/c/...` in WSL expecting Windows ACLs to change.
- Enabling the UTF-8 system locale beta on a work machine without testing legacy line-of-business apps first.

## Official documentation

- [Maximum Path Length Limitation](https://learn.microsoft.com/en-us/windows/win32/fileio/maximum-file-path-limitation) — `LongPathsEnabled`, `longPathAware`, and `\\?\` extended paths.
- [about_Character_Encoding](https://learn.microsoft.com/en-us/powershell/module/microsoft.powershell.core/about/about_character_encoding) — PowerShell 5.1 vs 7 defaults, BOM behavior, and `-Encoding` values.
- [gitattributes](https://git-scm.com/docs/gitattributes) — `text`, `eol`, `binary`, and renormalization rules for cross-platform repositories.

## Related pages

- [PowerShell and Command Prompt Essentials](./powershell-cmd-essentials.md)
- [Java, Node.js, Python, and Go on Windows](./runtimes-java-node-python-go.md)
- [WSL 2 and Docker Desktop on Windows](./wsl-and-docker-desktop.md)
- [Permissions, ACLs, Firewall, and Defender](./permissions-acls-firewall.md)

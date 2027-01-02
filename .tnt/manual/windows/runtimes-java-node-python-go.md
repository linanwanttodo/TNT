---
title: Java, Node.js, Python, and Go on Windows
domain: windows
tags: [java, jdk, java_home, temurin, node, npm, nvm-windows, fnm, volta, python, py-launcher, venv, go, gopath, cgo, gcc, windowsapps, app-execution-aliases]
symptoms:
  - "'java' is not recognized, JAVA_HOME is not defined correctly, or java -version shows the wrong JDK"
  - "'node' is not recognized, or npm.ps1 cannot be loaded because running scripts is disabled on this system"
  - "nvm use fails with exit status 1 or requires administrator rights"
  - "'python' is not recognized, python opens the Microsoft Store, or Python was not found"
  - "Activate.ps1 cannot be loaded because running scripts is disabled; pip is not recognized"
  - "'go' is not recognized, gcc: executable file not found in %PATH% (cgo), or go build fails with Access is denied"
  - "npm install fails with EPERM symlink errors or node-gyp cannot find Python/Visual Studio"
risk: medium
---

# Java, Node.js, Python, and Go on Windows

## When to use

Use this page to install and switch between JDKs, Node.js versions, Python interpreters, and Go toolchains on Windows, to fix "not recognized" and wrong-version errors, to resolve PowerShell shim/execution-policy failures for `npm` and `venv`, and to make native builds (node-gyp, cgo) and global tool installs work.

## 30-second triage

1. See which binaries and versions actually resolve:
   ```powershell
   where.exe java
   java -version
   javac -version
   where.exe node; node -v; npm -v
   where.exe python; py -0p; python --version
   where.exe go; go version
   ```
   Healthy: one clean path per tool, matching the expected version. `java -version` prints to stderr (`openjdk version "21.0.x"`). `py -0p` lists every installed Python with its path.
2. Check the variables and policy that affect these tools:
   ```powershell
   $env:JAVA_HOME
   [Environment]::GetEnvironmentVariable('JAVA_HOME','User')
   go env GOPATH GOROOT GOMODCACHE GOCACHE CGO_ENABLED CC
   Get-ExecutionPolicy -List
   ```
   Healthy: `JAVA_HOME` points at a JDK root (contains `bin\java.exe`); Go shows a writable `GOPATH`; `CurrentUser` policy is `RemoteSigned` so `.ps1` shims can run.
3. Check for shadowing entries:
   ```powershell
   Get-Command java, node, npm, python, py, go -All -ErrorAction SilentlyContinue | Format-Table Name, CommandType, Source
   ```
   Watch for `WindowsApps\python.exe` (Store stub), `Oracle\Java\javapath`, old `jdk-*` folders, or two version managers in the list.
4. Decision: command not found or wrong version → PATH/JAVA_HOME sections; `npm.ps1` or `Activate.ps1` blocked → execution policy fix; native module/cgo failure → build tools section; symlink EPERM → Developer Mode.

## Stop the bleeding

- Back up PATH before installing another runtime or editing variables: see [PATH and Environment Variables](./path-environment-variables.md).
- Do not install two version managers for the same runtime (for example nvm-windows plus fnm or Volta, or Scoop `nodejs` plus the MSI). They overwrite the same shim/symlink and leave PATH pointing at a stale directory.
- Do not run installers, `npm install -g`, `pip install`, or `go install` from a permanently elevated shell; files get admin ownership and later user-level commands fail with `EPERM`.
- Do not set `JAVA_HOME` to the `bin` directory, wrap it in quotes, or append `\bin`; Maven and Gradle fail with `JAVA_HOME is not defined correctly` or `Error: JAVA_HOME is set to an invalid directory`.
- Do not work around `npm.ps1` blocks by always typing `-ExecutionPolicy Bypass`; fix the per-user policy once (below) or call `npm.cmd`.
- Do not install runtimes into `C:\Windows\System32` or a path with spaces/Chinese characters if you can avoid it; some native tools still mishandle them.

## Root cause and investigation

### Shared Windows runtime issues

- **Execution policy blocks `.ps1` shims**: `npm`, `npx`, `pnpm`, `yarn`, and Python's `Activate.ps1` resolve to `.ps1` files first in PowerShell. The error is `npm.ps1 cannot be loaded because running scripts is disabled on this system` (`PSSecurityException` / `UnauthorizedAccess`). Fix the policy for your user (page 1) or invoke the `.cmd` wrapper (`npm.cmd`, `npx.cmd`).
- **App Execution Aliases**: `%LOCALAPPDATA%\Microsoft\WindowsApps` contains stubs for `python.exe`, `python3.exe`, and sometimes `node.exe`. Disable unused aliases under Settings → Apps → Advanced app settings → App execution aliases, or ensure the real install directory precedes `WindowsApps` in PATH.
- **Environment changes need a restart**: already-open terminals, VS Code, and IDEs keep the old environment. Restart them after PATH, `JAVA_HOME`, or policy changes.
- **Symlinks need privilege**: `npm link`, pnpm stores, Volta shims, and `nvm-windows` rely on symlinks/junctions; enable Developer Mode or run the specific command elevated (page 7).
- **Defender and long paths**: large `node_modules`, Go module caches, and deep `venv` paths trigger slow scans and `ENAMETOOLONG`/`Filename too long`. See pages 3, 4, and 7.

### Java (JDK)

- Install a JDK (not just a JRE): `winget search temurin` then `winget install --id EclipseAdoptium.Temurin.21.JDK -e --source winget` (alternatives: `Microsoft.OpenJDK.21`, `Amazon.Corretto.21.JDK`). Installers place the JDK under `C:\Program Files\Eclipse Adoptium\jdk-21.0.x-hotspot\` or `C:\Program Files\Microsoft\jdk-21.0.x\`.
- `JAVA_HOME` should be the JDK root; add its `bin` directory to PATH (use the literal path, not `%JAVA_HOME%\bin`, when setting via `[Environment]`). Maven and Gradle read `JAVA_HOME` first; `where.exe java` shows what the terminal will run.
- Oracle installers add `C:\Program Files\Common Files\Oracle\Java\javapath` to PATH, which often shadows newer JDKs. Remove that entry (page 2) or uninstall the Oracle runtime you do not use.
- Multiple JDKs: switch per session or per project instead of editing global variables:
  ```powershell
  $jdk = 'C:\Program Files\Eclipse Adoptium\jdk-21.0.5.11-hotspot'   # edit
  $env:JAVA_HOME = $jdk
  $env:Path = "$jdk\bin;$env:Path"
  java -version
  ```
  Gradle can pin a JDK in `gradle.properties` (`org.gradle.java.home=C:\\Program Files\\...`); Maven projects can use toolchains; IDEs have their own JDK settings.
- `JAVA_TOOL_OPTIONS` is read by every JVM (for example `-Dfile.encoding=UTF-8`, proxy flags, `-Xmx`); `JDK_JAVA_OPTIONS` is read only by the `java` launcher. Both print `Picked up JAVA_TOOL_OPTIONS: ...` on stderr, which is normal.
- Java 18+ defaults to UTF-8 (JEP 400); older JDKs use the Windows code page unless you pass `-Dfile.encoding=UTF-8`.

### Node.js

- Official installer: `winget install --id OpenJS.NodeJS.LTS -e --source winget` installs to `C:\Program Files\nodejs` and adds it plus `%APPDATA%\npm` (global packages) to PATH. Verify `where.exe node`, `node -v`, `npm -v`.
- Version manager (pick one):
  - **nvm-windows**: install with `winget search nvm` then the `CoreyButler.NVMforWindows` package, or from its GitHub releases. Uninstall existing Node.js first. It creates a symlink at `C:\Program Files\nodejs` pointing at the active version, so `nvm use` needs an elevated terminal; commands: `nvm install lts`, `nvm list`, `nvm list available`, `nvm use 22.11.0`, `nvm root`, `nvm uninstall 22.11.0`.
  - **fnm**: `winget install --id Schniz.fnm -e --source winget`; add `fnm env --use-on-cd | Out-String | Invoke-Expression` to `$PROFILE`; then `fnm install --lts`, `fnm use lts-latest`, `fnm default lts-latest`.
  - **Volta**: `winget install --id Volta.Volta -e --source winget`; `volta install node@22`, `volta list`; pins per project via `package.json`.
- `npm.ps1 cannot be loaded`: run `Set-ExecutionPolicy -Scope CurrentUser RemoteSigned` in a normal terminal (not elevated) and reopen it, or use `npm.cmd`.
- Global installs: `npm config get prefix` should be `%APPDATA%\npm` (on PATH). Do not set the prefix under `C:\Program Files`; that causes `EPERM`/`EACCES` unless every command runs elevated.
- Native modules (`node-gyp`): need Python 3 and Visual Studio Build Tools with the "Desktop development with C++" workload. Install Build Tools via the Visual Studio Installer, or `winget install --id Microsoft.VisualStudio.2022.BuildTools -e --source winget` then add the workload; point npm at Python if it picks the wrong one: `npm config set python "C:\Users\lin\AppData\Local\Programs\Python\Python312\python.exe"`. Errors look like `gyp ERR! find Python` or `gyp ERR! find VS`.
- `EPERM: operation not permitted, symlink` during `npm install`/`pnpm install`: enable Developer Mode or run that install elevated (page 7).
- Useful settings: `npm config set fund false`, registry mirror for slow networks (`npm config set registry https://registry.npmmirror.com`), proxy (`npm config set proxy http://...`), and `NODE_OPTIONS=--max-old-space-size=4096` for large builds.

### Python

- Install from python.org via winget (`winget install --id Python.Python.3.12 -e --source winget`, or `Python.Python.3.13`) or the official installer. Keep "Add python.exe to PATH" checked and "py launcher" enabled. Per-user installs land in `%LOCALAPPDATA%\Programs\Python\Python312\`; all-users installs in `C:\Program Files\Python312\`.
- The `py` launcher (`C:\Windows\py.exe`) selects and manages versions: `py -0p` lists installed interpreters with paths, `py -3.12 script.py` picks a version, `py -m pip ...` and `py -m venv .venv` use the newest default.
- Store stub: if `where.exe python` shows `%LOCALAPPDATA%\Microsoft\WindowsApps\python.exe` first, running `python` opens the Microsoft Store or prints `Python was not found; run without arguments to install from the Microsoft Store`. Disable the `python.exe`/`python3.exe` app execution aliases, or put the real Python directory first in PATH.
- `pip` not recognized: use `py -m pip` (or `python -m pip`), which always targets the same interpreter. User-installed console scripts go to `%APPDATA%\Python\Python312\Scripts`; add it to PATH if you use `pip install --user`.
- Virtual environments:
  ```powershell
  py -m venv .venv
  .\.venv\Scripts\Activate.ps1      # PowerShell; needs RemoteSigned policy
  # cmd: .venv\Scripts\activate.bat
  # Git Bash/WSL: source .venv/Scripts/activate
  python -c "import sys; print(sys.executable)"
  deactivate
  ```
  If `Activate.ps1 cannot be loaded because running scripts is disabled`, fix execution policy (page 1) or use `activate.bat` in cmd. Recreate the venv after upgrading or moving the base Python; never commit `.venv`.
- Encoding: set `PYTHONUTF8=1` to force UTF-8 mode on older Python releases (3.15+ defaults to UTF-8); open files with explicit `encoding='utf-8'`; `PYTHONIOENCODING=utf-8` helps redirected output on GBK consoles.
- `python3` is usually not available on Windows; use `python` or `py`. `uv` (`winget install --id astral-sh.uv -e --source winget`) is an optional fast installer/venv tool.

### Go

- Install the MSI: `winget install --id GoLang.Go -e --source winget` (installs to `C:\Program Files\Go`, adds `C:\Program Files\Go\bin` to machine PATH). Open a new terminal; `go version` prints `go version go1.x windows/amd64`.
- Defaults: `GOPATH=%USERPROFILE%\go`, `GOMODCACHE=%GOPATH%\pkg\mod`, `GOCACHE=%LOCALAPPDATA%\go-build`, `GOROOT=C:\Program Files\Go`. Add `%USERPROFILE%\go\bin` to PATH so `go install tool@latest` binaries (`gopls`, `golangci-lint`, `air`) are found.
- Change settings persistently with `go env -w` (stored in `%APPDATA%\go\env`), not Windows env vars:
  ```powershell
  go env -w GOPROXY=https://proxy.golang.org,direct
  # China networks: go env -w GOPROXY=https://goproxy.cn,direct
  go env -w GOMODCACHE=D:\go\pkg\mod
  go env -u GOPROXY        # remove a setting
  ```
- Multiple Go versions: `GOTOOLCHAIN` (default `auto`) lets Go 1.21+ download the toolchain named in `go.mod`; force a version with `go env -w GOTOOLCHAIN=go1.23.6` or `GOTOOLCHAIN=local` to stay on the installed one. The official download helper also works: `go install golang.org/dl/go1.23.6@latest`, then `go1.23.6 download`.
- CGO and gcc: pure-Go builds need no C compiler, but cgo packages and `go test -race` require gcc. `cgo: C compiler "gcc" not found: exec: "gcc": executable file not found in %PATH%` means install MinGW-w64 (for example MSYS2: `winget install --id MSYS2.MSYS2 -e --source winget`, then `pacman -S mingw-w64-x86_64-gcc` and add `C:\msys64\mingw64\bin` to PATH) and verify `gcc --version`. Set `CGO_ENABLED=0` only if you do not need cgo or the race detector.
- `go build` fails with `Access is denied` when the output `.exe` is still running; stop the process before rebuilding (page 4). Defender scanning `%LOCALAPPDATA%\go-build` and `GOMODCACHE` slows builds; add narrow exclusions or use a Dev Drive (page 4).

## Solutions

### Safe default

1. **Java:**
   ```powershell
   winget search temurin
   winget install --id EclipseAdoptium.Temurin.21.JDK -e --source winget --accept-package-agreements --accept-source-agreements
   [Environment]::SetEnvironmentVariable('JAVA_HOME','C:\Program Files\Eclipse Adoptium\jdk-21.0.5.11-hotspot','User')   # edit to the real folder
   # then append that JDK's \bin directory to User PATH (see PATH page), open a new terminal:
   where.exe java
   java -version
   ```
   Expected: `where.exe java` points into the Temurin folder (not Oracle `javapath`), and `java -version` reports 21.
2. **Node.js:**
   ```powershell
   winget install --id OpenJS.NodeJS.LTS -e --source winget --accept-package-agreements --accept-source-agreements
   Set-ExecutionPolicy -Scope CurrentUser -ExecutionPolicy RemoteSigned
   # new terminal:
   node -v; npm -v; npm config get prefix
   ```
   Expected: Node LTS version, matching npm version, and prefix `C:\Users\<you>\AppData\Roaming\npm` which is on PATH.
3. **Python:**
   ```powershell
   winget install --id Python.Python.3.12 -e --source winget --accept-package-agreements --accept-source-agreements
   # new terminal:
   py -0p
   py -3.12 -m venv .venv
   .\.venv\Scripts\Activate.ps1
   python -m pip --version
   ```
   Expected: `py -0p` lists Python 3.12; activation changes the prompt to `(.venv)` and `sys.executable` points inside `.venv`.
4. **Go:**
   ```powershell
   winget install --id GoLang.Go -e --source winget --accept-package-agreements --accept-source-agreements
   # new terminal; add %USERPROFILE%\go\bin to User PATH if you use go install tools
   go version
   go env GOPATH GOMODCACHE GOCACHE
   ```
   Expected: `go version go1.x windows/amd64` and a writable `GOPATH` under your profile or your chosen drive.

### Alternatives and trade-offs

- **Version managers**: nvm-windows (simple, admin needed for `nvm use`), fnm (fast, per-shell via profile hook), Volta (per-project pinning, shims), Scoop (`nodejs-lts`, `openjdk`, `go` packages; per-user, no admin). Choose one per runtime; mixing leaves PATH conflicts.
- **WSL for Linux-native toolchains**: running Java/Node/Python/Go inside WSL avoids Windows-specific native build, symlink, and CRLF issues and matches Linux CI. Trade-off: keep code in the Linux filesystem, and IDE integration via VS Code Remote-WSL or JetBrains Gateway.
- **`uv` for Python**: faster installs and venv creation (`uv venv`, `uv pip install`); works alongside the `py` launcher. Some legacy tools still expect `pip`.
- **MSYS2/MinGW-w64** vs TDM-GCC/WinLibs for gcc: MSYS2 is the best-maintained path; either works if `gcc` is on PATH and matches the Go architecture (64-bit).
- **Store Python vs python.org**: Store Python is easy and per-user, but path layout and some native-package behavior differ; python.org plus `py` is the most predictable for development.
- **Java distributions**: Temurin, Microsoft OpenJDK, and Corretto are interchangeable for most projects; pick one vendor per major version to avoid duplicate PATH entries.

## Verify the fix

```powershell
where.exe java; java -version; javac -version; $env:JAVA_HOME
where.exe node; node -v; npm -v; npm config get prefix
py -0p; where.exe python; python --version
go version; go env GOPATH GOMODCACHE CGO_ENABLED
mvn -v            # if Maven is installed, confirm it uses the intended JDK
go run .          # or: go test ./...
```

Passing result: every tool resolves to the intended install path, versions match the project requirements, `JAVA_HOME` points at the JDK root used by Maven/Gradle, `py -0p` lists the expected interpreters, and a small build/run succeeds without elevation.

## Rollback and aftercare

```powershell
# Uninstall packages added via winget
winget uninstall --id EclipseAdoptium.Temurin.21.JDK
winget uninstall --id OpenJS.NodeJS.LTS
winget uninstall --id Python.Python.3.12
winget uninstall --id GoLang.Go

# Remove user-scope variables and go env settings
[Environment]::SetEnvironmentVariable('JAVA_HOME',$null,'User')
[Environment]::SetEnvironmentVariable('PYTHONUTF8',$null,'User')
go env -u GOPROXY
Remove-Item "$env:APPDATA\go\env" -ErrorAction SilentlyContinue

# Restore execution policy, remove a venv
Set-ExecutionPolicy -Scope CurrentUser -ExecutionPolicy Undefined
Remove-Item .\.venv -Recurse -Force
```

Restore PATH from the backup taken on the PATH page, then open a new terminal. Uninstall nvm-windows versions with `nvm uninstall <version>` before removing the tool. Keep `.venv` and `node_modules` out of git; recreate them after changing runtime versions.

## Common mistakes

- `JAVA_HOME` pointing to `bin`, wrapped in quotes, or containing `%JAVA_HOME%`; or Oracle `javapath` shadowing the new JDK.
- Installing nvm-windows without uninstalling the existing Node.js, or running `nvm use` without admin rights.
- Running `npm` in PowerShell, hitting `npm.ps1`, and using `-ExecutionPolicy Bypass` in every new shell instead of fixing the user policy once.
- Installing both Store Python and python.org Python and not knowing which `python` runs (`where.exe python`).
- Typing `python3` on Windows, or calling bare `pip` when multiple interpreters exist (`py -m pip` is unambiguous).
- Setting `GOROOT` manually or editing `GOPATH` through Windows env vars instead of `go env -w`.
- Expecting `go test -race` or cgo packages to build without gcc, or setting `CGO_ENABLED=0` and then debugging race-detector failures.
- Running `go build` over a running `.exe` and treating `Access is denied` as a permissions bug.
- Running installers as Administrator "to be safe", then fighting `EPERM` in user-level commands.
- Forgetting to restart the terminal or IDE after changing PATH, `JAVA_HOME`, or execution policy.

## Official documentation

- [Python on Windows](https://docs.python.org/3/using/windows.html) — full installer options, `py` launcher, Store differences, and UTF-8 mode.
- [Download and install Go](https://go.dev/doc/install) — Windows MSI, default install location, and `GOPATH`/`GOROOT` setup.
- [Installation of the JDK on Microsoft Windows Platforms](https://docs.oracle.com/en/java/javase/21/install/installation-jdk-microsoft-windows-platforms.html) — JDK install layout, `JAVA_HOME`, and PATH configuration.

## Related pages

- [PATH and Environment Variables](./path-environment-variables.md)
- [PowerShell and Command Prompt Essentials](./powershell-cmd-essentials.md)
- [Long Paths, Encodings, and CRLF Line Endings](./long-paths-encoding-line-endings.md)
- [Package Managers, Install/Uninstall, and Disk Cleanup](./package-managers-install-cleanup.md)

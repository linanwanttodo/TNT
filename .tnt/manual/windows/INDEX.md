# Windows Manual Index

This domain covers Windows development and operations on Windows 10 and Windows 11 (with notes where PowerShell 7, Windows 11 22H2/24H2, or WSL 2.x change the steps): PowerShell 5.1/7 and Command Prompt essentials, PATH and environment variables, winget/Chocolatey/Scoop, software install/uninstall and disk cleanup, processes/services/ports/file locks and performance, NTFS permissions/ACLs/UAC/firewall/Defender, WSL 2 and Docker Desktop, long paths/symlinks/encodings/CRLF, and running Java, Node.js, Python, and Go natively.

## Pages

| Page | Title | Use when / symptoms |
| --- | --- | --- |
| [powershell-cmd-essentials](./powershell-cmd-essentials.md) | PowerShell and Command Prompt Essentials | `running scripts is disabled on this system`, `The term 'x' is not recognized as the name of a cmdlet`, `The token '&&' is not a valid statement separator`, blocked/downloaded `.ps1` files, `curl`/`sc`/`where` aliases, quoting, exit codes, UAC elevation, `$PROFILE` |
| [path-environment-variables](./path-environment-variables.md) | PATH and Environment Variables on Windows | `'python' is not recognized as an internal or external command`, wrong `java`/`node`/`python` version, `where.exe` shows WindowsApps stub or Oracle javapath, PATH edit has no effect, `setx` truncated PATH, `Access is denied` setting machine variables |
| [package-managers-install-cleanup](./package-managers-install-cleanup.md) | Package Managers, Install/Uninstall, and Disk Cleanup | winget/Chocolatey/Scoop installs and failures (`0x80073D02`, `Installer hash does not match`, `choco`/`scoop` not recognized), `msiexec` 1603/1618/3010, uninstall leftovers, C: drive full, WinSxS/hiberfil.sys/temp/caches, WSL VHDX and Docker prune, Dev Drive |
| [processes-services-ports-performance](./processes-services-ports-performance.md) | Processes, Services, Ports, File Locks, and Performance | `EADDRINUSE` / `Only one usage of each socket address` / `Address already in use`, Hyper-V excluded port ranges, `The process cannot access the file because it is being used by another process`, `Access is denied` rebuilding a running `.exe`, service won't start, `sc.exe`, high CPU/RAM/disk, `VmmemWSL`, startup apps, Defender build slowdowns |
| [permissions-acls-firewall](./permissions-acls-firewall.md) | Permissions, ACLs, UAC, Firewall, and Defender | `Access is denied` / `UnauthorizedAccessException` / `EPERM`, `icacls`/`takeown` repairs, `(DENY)` entries, read-only attributes, symlink privilege, LAN clients can't reach a dev server, `Test-NetConnection` `TcpTestSucceeded : False`, firewall rule for a port, Controlled Folder Access, Defender exclusions |
| [wsl-and-docker-desktop](./wsl-and-docker-desktop.md) | WSL 2 and Docker Desktop on Windows | `0x80370102` / `0x8007019e` / `0x80070003` on `wsl --install`, slow `/mnt/c`, `VmmemWSL` memory, `ext4.vhdx` growth, `open //./pipe/dockerDesktopLinuxEngine: The system cannot find the file specified`, Docker Desktop won't start, `docker` not recognized, WSL integration, mirrored networking, `.wslconfig`, systemd, `docker-credential-desktop` |
| [long-paths-encoding-line-endings](./long-paths-encoding-line-endings.md) | Long Paths, Encodings, and CRLF Line Endings | `Filename too long` / `ENAMETOOLONG`, `LongPathsEnabled`, `You do not have sufficient privilege to perform this operation` (symlinks), Developer Mode, `bad interpreter: /bin/bash^M`, `$'\r': command not found`, mojibake, `'gbk' codec can't decode`, UTF-8 BOM JSON errors, UTF-16 `Out-File`, `git diff` whole-file changes, `core.autocrlf`, `.gitattributes` |
| [runtimes-java-node-python-go](./runtimes-java-node-python-go.md) | Java, Node.js, Python, and Go on Windows | `'java' is not recognized`, `JAVA_HOME is not defined correctly`, wrong JDK, `npm.ps1 cannot be loaded because running scripts is disabled`, nvm-windows `nvm use` errors, Store Python stub, `Activate.ps1` blocked, `py -0p`, `go` not recognized, cgo `gcc` not found, `node-gyp` Python/VS errors, `EPERM` symlinks |

## Symptoms and keywords

### Shell, scripts, execution policy

- PowerShell 5.1 vs PowerShell 7, `pwsh`, `powershell.exe`, `cmd.exe`, `$PSVersionTable`, Windows Terminal
- `running scripts is disabled on this system`, `PSSecurityException`, `UnauthorizedAccess`, `cannot be loaded because running scripts is disabled`
- `Set-ExecutionPolicy -Scope CurrentUser RemoteSigned`, `Get-ExecutionPolicy -List`, `MachinePolicy`, `UserPolicy`, `LocalMachine`, `AllSigned`, `Restricted`, `Bypass`, `Unblock-File`, `Zone.Identifier`, `Get-AuthenticodeSignature`, `Set-AuthenticodeSignature`
- `The term 'x' is not recognized as the name of a cmdlet, function, script file, or operable program`
- `The token '&&' is not a valid statement separator in this version`, `;` vs `&&`, `$LASTEXITCODE`, `$?`, `-ErrorAction Stop`, `$ErrorActionPreference`, `try/catch`, `--%`
- `curl` alias `Invoke-WebRequest`, `curl.exe`, `sc` alias `Set-Content`, `sc.exe`, `where` alias `Where-Object`, `where.exe`
- `$PROFILE`, `$PROFILE.CurrentUserAllHosts`, `-NoProfile`, `.ps1` opens in Notepad, `Start-Process -Verb RunAs`, `whoami /groups`, `12288`, elevated prompt, `sudo` Windows 11
- 脚本无法运行, 执行策略, 禁止运行脚本, 管理员权限, 命令行, PowerShell 报错, 环境变量

### PATH and environment variables

- `'python' is not recognized as an internal or external command, operable program or batch file`, `'node' is not recognized`, `'java' is not recognized`
- `where.exe`, `Get-Command -All`, `$env:Path -split ';'`, `[Environment]::GetEnvironmentVariable`, `[Environment]::SetEnvironmentVariable`
- user PATH vs machine PATH, `HKLM\SYSTEM\CurrentControlSet\Control\Session Manager\Environment`, `HKCU\Environment`, `REG_EXPAND_SZ`, `SystemPropertiesAdvanced.exe`
- `setx`, `setx /M`, 1024-character truncation, `WARNING: The data being saved is truncated to 1024 characters`, `The input line is too long`
- PATH conflict, duplicate PATH entries, wrong version first, `WindowsApps`, App Execution Aliases, `Oracle\Java\javapath`, `C:\Program Files\Common Files\Oracle\Java\javapath`
- `JAVA_HOME`, `GOPATH`, `GOROOT`, `PYTHONUTF8`, `NODE_OPTIONS`, `HTTP_PROXY`, `HTTPS_PROXY`, `NO_PROXY`, `DOTNET_ROOT`
- restart Explorer, `Stop-Process -Name explorer -Force`, environment variable not updating in IDE
- 环境变量, 路径, 命令找不到, PATH 冲突, 修改环境变量不生效, Python 找不到, Java 找不到

### Package managers, install, uninstall, cleanup

- `winget`, `winget install --id ... -e --source winget`, `--accept-package-agreements`, `--accept-source-agreements`, `--scope machine`, `--silent`, `winget list`, `winget upgrade`, `winget uninstall`, `winget export`, `winget import`, `winget source update`, `winget --info`, `--logs`, `--verbose-logs`, `--ignore-security-hash`, `--force`
- `0x80073D02`, resources currently in use, `Installer hash does not match`, `No installed package found matching input criteria`, `0x80070005`, `Repair-WinGetPackageManager`, `Microsoft.WinGet.Client`, App Installer, winget not recognized, winget 安装失败
- Chocolatey, `choco`, `choco install -y`, `choco upgrade all -y`, `choco uninstall`, `choco pin`, `choco list`, `C:\ProgramData\chocolatey`, `chocolatey.log`, `community.chocolatey.org/install.ps1`
- Scoop, `scoop`, `scoop install`, `scoop bucket add extras`, `scoop update *`, `scoop cleanup *`, `scoop uninstall`, `scoop checkup`, `scoop reset`, `~\scoop\shims`, `~\scoop\persist`, `get.scoop.sh`
- `msiexec /i`, `msiexec /x`, `/qn`, `/passive`, `/norestart`, `/L*v`, MSI exit code `1603`, `1618`, `3010`, `1641`, `1602`, `appwiz.cpl`, `UninstallString`, `InstallLocation`, `Win32_Product` warning
- uninstall leftovers, `%APPDATA%`, `%LOCALAPPDATA%`, `%LOCALAPPDATA%\Programs`, `%ProgramData%`, orphan service, 卸载不干净, 卸载残留
- Disk Cleanup, `cleanmgr`, `cleanmgr /sageset`, `cleanmgr /sagerun`, Storage Sense, Temporary files, `Dism /Online /Cleanup-Image /AnalyzeComponentStore`, `/StartComponentCleanup`, `/ResetBase`, WinSxS, component store
- `powercfg /hibernate off`, `hiberfil.sys`, Fast Startup, System Restore, `Checkpoint-Computer`, `vssadmin list shadowstorage`
- `%TEMP%`, npm cache, `npm cache clean --force`, `pip cache purge`, `go clean -cache`, `go clean -modcache`, Gradle caches, `.m2/repository`, `dotnet nuget locals all --clear`
- Docker cleanup, `docker system df`, `docker system prune`, `docker system prune -a --volumes`, `docker builder prune`, `docker image prune`
- WSL disk, `ext4.vhdx`, `wsl --manage Ubuntu --set-sparse true`, `wsl --shutdown`, `diskpart compact vdisk`
- Dev Drive, ReFS, `Format-Volume -DevDrive`, `fsutil devdrives`, Windows 11 storage, 磁盘清理, C盘满了, 空间不足, 清理缓存, 软件卸载, 安装失败

### Processes, services, ports, locks, performance

- `Get-Process`, `tasklist`, `taskkill /PID`, `taskkill /T /F`, `Stop-Process -Id`, `Get-CimInstance Win32_Process`, `CommandLine`, `ParentProcessId`, process tree, PID 4, `System`
- `EADDRINUSE`, `address already in use`, `listen tcp :8080: bind: Only one usage of each socket address (protocol/network address/port) is normally permitted.`, `Address already in use: bind`, `WinError 10048`, `port is already allocated`
- `Get-NetTCPConnection -LocalPort`, `-State Listen`, `-OwningProcess`, `netstat -ano | findstr :3000`, port in use, 端口被占用, 端口冲突
- Hyper-V excluded port range, WinNAT, `netsh interface ipv4 show excludedportrange protocol=tcp`, `net stop winnat`, `net start winnat`, `netsh int ipv4 add excludedportrange`, `store=persistent`, `netsh http show urlacl`, IIS, TIME_WAIT, IPv4 vs IPv6, `localhost` vs `127.0.0.1`, `netsh interface portproxy show all`
- `The process cannot access the file because it is being used by another process`, WinError 32, `EBUSY`, `EPERM`, file locked, `handle.exe`, `handle64.exe -accepteula`, Sysinternals Handle, Resource Monitor, `resmon`, Associated Handles, `Access is denied` running exe, 文件被占用, 无法删除文件, 文件锁定
- Services, `Get-Service`, `sc.exe query`, `sc.exe qc`, `sc.exe config`, `sc.exe failure`, `Start-Service`, `Restart-Service`, `Set-Service -StartupType`, `services.msc`, `Win32_Service`, `Service Control Manager`, event 7000/7001/7031/7034, `StartPending`, service won't start, 服务无法启动, 服务停止
- High CPU, high memory, disk 100%, `Get-Counter`, Task Manager, Resource Monitor, `VmmemWSL`, `Vmmem`, `MsMpEng`, `SearchIndexer`, `TiWorker`, `TrustedInstaller`, `node.exe`, `java.exe`
- Startup apps, `Get-CimInstance Win32_StartupCommand`, `shell:startup`, Task Manager Startup, `powercfg /getactivescheme`, `powercfg /setactive SCHEME_MIN`, `LastBootUpTime`
- Defender exclusion, `Add-MpPreference -ExclusionPath`, `Remove-MpPreference`, build slow, 电脑卡顿, 内存占用高, CPU 占用高, 开机启动项, 端口占用, 进程结束

### Permissions, ACLs, UAC, firewall, Defender

- `Access is denied`, `Permission denied`, `UnauthorizedAccessException`, `EPERM`, `Remove-Item : Access to the path ... is denied`, `You need permission to perform this action`, 拒绝访问, 权限不足
- `icacls`, `/grant`, `/grant:r`, `/remove:g`, `/remove:d`, `/reset`, `/inheritance:e`, `/inheritance:d`, `/setowner`, `/save`, `/restore`, `/T`, `/C`, `(OI)(CI)`, `(I)`, `(DENY)`, `(M)`, `(F)`
- `takeown /F`, `takeown /R /D Y`, `Get-Acl`, `Set-Acl`, owner, ownership, `attrib -R`, `ReadOnly`, `Attributes`, `IsReadOnly`
- UAC, elevation, `whoami /groups`, `S-1-16-12288`, `Medium Mandatory Level`, `High Mandatory Level`, `Start-Process -Verb RunAs`, `runas /user`, `sudo` Windows 11, admin check
- `SeCreateSymbolicLinkPrivilege`, symlink privilege, `You do not have sufficient privilege to perform this operation`, `A required privilege is not held by the client`, Developer Mode, `AllowDevelopmentWithoutDevLicense`, junction, `mklink /J`
- AppLocker, WDAC, `Get-AppLockerPolicy -Effective`, `This app has been blocked by your system administrator`, blocked by policy
- Windows Firewall, `Get-NetFirewallProfile`, `Get-NetConnectionProfile`, `Set-NetConnectionProfile -NetworkCategory Private`, `New-NetFirewallRule`, `Remove-NetFirewallRule`, `Get-NetFirewallRule`, `Get-NetFirewallPortFilter`, `netsh advfirewall firewall add rule`, `netsh advfirewall firewall delete rule`, Private vs Public profile, `RemoteAddress LocalSubnet`, `Test-NetConnection`, `TcpTestSucceeded : False`, `Connection refused` vs timeout, 防火墙, 端口放行, 局域网访问不了
- WSL port proxy, `netsh interface portproxy add v4tov4`, WSL LAN access, `bind 0.0.0.0`, Vite `--host`
- Defender, `Get-MpComputerStatus`, `Get-MpPreference`, `Get-MpThreatDetection`, `Get-MpThreat`, `Add-MpPreference`, `Controlled Folder Access`, `EnableControlledFolderAccess`, `ControlledFolderAccessAllowedApplications`, event 1116/1117/1123/1124, Defender blocked file, 杀毒软件拦截, 受控文件夹访问

### WSL and Docker Desktop

- `wsl --install`, `wsl --install -d Ubuntu-24.04`, `wsl --install --no-distribution`, `wsl --update`, `wsl --update --web-download`, `wsl --version`, `wsl --status`, `wsl --list --verbose`, `wsl -l -v`, `wsl --list --online`, `wsl --set-default-version 2`, `wsl --set-version Ubuntu 2`, `wsl --shutdown`, `wsl --terminate`, `wsl --unregister`, `wsl --export`, `wsl --import`, `wsl --manage Ubuntu --set-sparse true`, `wsl --manage Ubuntu --resize`
- `0x80370102`, `0x8007019e`, `0x80070003`, `WslRegisterDistribution failed`, Virtual Machine Platform, `Microsoft-Windows-Subsystem-Linux`, `Get-WindowsOptionalFeature`, virtualization, VT-x, AMD-V, SVM, BIOS, nested virtualization, Hyper-V, `HyperVisorPresent`
- `.wslconfig`, `wsl.conf`, `[wsl2]`, `memory=8GB`, `processors=4`, `swap=2GB`, `autoMemoryReclaim=gradual`, `networkingMode=mirrored`, `dnsTunneling`, `autoProxy`, `[boot] systemd=true`, `[user] default`, `[interop] appendWindowsPath=false`, `/etc/wsl.conf`, 8 second rule
- `/mnt/c` slow, `\\wsl.localhost`, `\\wsl$\Ubuntu`, ext4, `ext4.vhdx`, `VmmemWSL`, `wsl hostname -I`, `wsl -e`, mirrored networking, NAT, DNS in WSL, WSL 内存占用, WSL 磁盘占用, WSL 很慢, WSL 无法启动, 虚拟化未开启
- Docker Desktop, WSL 2 backend, `Use the WSL 2 based engine`, `docker context ls`, `desktop-linux`, `docker context use desktop-linux`, `docker version`, `docker run --rm hello-world`, `com.docker.service`, `Restart-Service com.docker.service`
- `error during connect`, `open //./pipe/dockerDesktopLinuxEngine: The system cannot find the file specified`, `dockerDesktopLinuxEngine`, Docker engine not running, `Docker Desktop is unable to start`, engine starting, `docker: command not found`, WSL Integration, `docker-desktop` distro
- `docker-credential-desktop`, `docker-credential-wincred`, `credsStore`, `%USERPROFILE%\.docker\config.json`, Docker proxy, Docker disk image location, `%LOCALAPPDATA%\Docker\wsl`, `docker_data.vhdx`, `docker compose down`, `docker compose up`, 端口已分配, Docker 启动失败, Docker 无法连接

### Long paths, symlinks, encoding, line endings

- `Filename too long`, `path too long`, `The specified path, file name, or both are too long`, `ENAMETOOLONG`, `File name too long`, `MAX_PATH`, 260 characters, `LongPathsEnabled`, `HKLM\SYSTEM\CurrentControlSet\Control\FileSystem`, `longPathAware`, `\\?\`, `\\?\UNC\`, Enable Win32 long paths, GPO, `core.longpaths`, `subst`, junction, 路径过长, 文件名太长
- symlink, `mklink`, `mklink /D`, `mklink /J`, `New-Item -ItemType SymbolicLink`, `New-Item -ItemType Junction`, `SeCreateSymbolicLinkPrivilege`, Developer Mode, `AllowDevelopmentWithoutDevLicense`, `core.symlinks`, `fsutil behavior query SymlinkEvaluation`, `LinkType`, 软链接, 符号链接
- CRLF, LF, `\r\n`, `bad interpreter: /bin/bash^M`, `$'\r': command not found`, `env: 'node\r': No such file or directory`, `dos2unix`, `unix2dos`, `.gitattributes`, `* text=auto`, `*.sh text eol=lf`, `*.bat text eol=crlf`, `core.autocrlf`, `core.eol`, `git ls-files --eol`, `git add --renormalize`, `LF will be replaced by CRLF`, whole-file diff, `.editorconfig`, 换行符, 回车换行, 脚本报错 ^M
- encoding, UTF-8, UTF-8 BOM, `EF BB BF`, `FF FE`, UTF-16, `Out-File`, `Set-Content -Encoding`, `utf8NoBOM`, `utf8BOM`, `[Text.UTF8Encoding]::new($false)`, `Format-Hex`, `Get-Content -Encoding`, `chcp`, `chcp 65001`, code page 936, GBK, CP1252, ACP, OEMCP, mojibake, 乱码, 中文乱码, `UnicodeDecodeError: 'gbk' codec can't decode byte`, `UnicodeEncodeError: 'gbk' codec can't encode character`, `JSONDecodeError: Unexpected UTF-8 BOM`, `Unexpected token 'ï»¿'`, `PYTHONUTF8`, `PYTHONIOENCODING`, `-X utf8`, `-Dfile.encoding=UTF-8`, `JAVA_TOOL_OPTIONS`, `javac -encoding UTF-8`, JEP 400, UTF-8 system locale beta

### Java, Node.js, Python, Go

- Java, JDK, JRE, `java -version`, `javac -version`, `where.exe java`, `JAVA_HOME`, `JAVA_HOME is not defined correctly`, `Error: JAVA_HOME is set to an invalid directory`, `JAVA_TOOL_OPTIONS`, `JDK_JAVA_OPTIONS`, `org.gradle.java.home`, Temurin, `EclipseAdoptium.Temurin.21.JDK`, `Microsoft.OpenJDK.21`, `javapath`, multiple JDKs, Maven `mvn -v`, 多个 JDK, Java 环境变量
- Node.js, `node -v`, `npm -v`, `OpenJS.NodeJS.LTS`, nvm-windows, `CoreyButler.NVMforWindows`, `nvm install lts`, `nvm use`, `nvm list`, `nvm root`, `nvm use` exit status 1, fnm, `Schniz.fnm`, `fnm env --use-on-cd`, Volta, `volta install node@22`, `npm.ps1 cannot be loaded because running scripts is disabled`, `npm.cmd`, `npm config get prefix`, `%APPDATA%\npm`, `node-gyp`, `gyp ERR! find Python`, `gyp ERR! find VS`, Visual Studio Build Tools, `EPERM: operation not permitted, symlink`, `NODE_OPTIONS`, `--max-old-space-size`, registry mirror `registry.npmmirror.com`, corepack, pnpm, yarn, Node 版本切换, npm 报错
- Python, `py`, `py -0p`, `py -3.12`, `py -m venv`, `.venv`, `Activate.ps1`, `Activate.ps1 cannot be loaded because running scripts is disabled`, `activate.bat`, `py -m pip`, `pip` not recognized, `Python.Python.3.12`, `Python was not found; run without arguments to install from the Microsoft Store`, `python` opens Microsoft Store, WindowsApps python stub, App Execution Aliases, `%LOCALAPPDATA%\Programs\Python`, `%APPDATA%\Python\Python312\Scripts`, `PYTHONUTF8`, `uv`, 虚拟环境, Python 找不到, pip 安装失败
- Go, `go version`, `go env`, `go env -w`, `go env -u`, `GOPATH`, `GOROOT`, `GOMODCACHE`, `GOCACHE`, `GOBIN`, `GOPROXY`, `goproxy.cn`, `GOTOOLCHAIN`, `go install golang.org/dl`, `go clean -cache`, `go clean -modcache`, `CGO_ENABLED`, `gcc: executable file not found in %PATH%`, MinGW-w64, MSYS2, `go test -race`, `go build` `Access is denied`, Go 环境配置, Go 安装

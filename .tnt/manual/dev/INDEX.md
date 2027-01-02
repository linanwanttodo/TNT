# Dev Manual Index

This domain covers the general software development environment on a developer machine: `PATH` and version managers, environment variables and `.env` files, proxy and TLS certificate trust for CLI tools, encodings/locale/CRLF, package managers and lockfiles (npm/pnpm/yarn, pip/uv, Go modules, cargo), Make and compiler/linker errors, reproducible builds, debugging and profiling, IDE/language-server diagnostics, and local ports and dev servers. Pages assume Linux first, with macOS and Windows differences noted where they change the commands or outcome.

## Pages

| Page | Title | Use when / symptoms |
| --- | --- | --- |
| [path-and-version-managers](./path-and-version-managers.md) | PATH and Version Managers | `command not found: node`, `nvm: command not found`, wrong `node`/`python3`/`go`/`cargo` version in a terminal, IDE, cron job, or CI; GUI/IDE cannot find the toolchain; nvm, fnm, mise, asdf, pyenv, rustup, uv, or Go `GOTOOLCHAIN` conflicts; Corepack removed in Node 25+ |
| [env-vars-and-dotenv](./env-vars-and-dotenv.md) | Environment Variables and .env Files | `.env` values undefined in the app, child process, IDE, Docker, or systemd; exported vs shell-local variables; precedence conflicts; trailing `\r`, quotes, BOM, spaces around `=`; secret leaked via `VITE_*`/`NEXT_PUBLIC_*` or committed `.env`; `Argument list too long` from huge env vars |
| [proxy-and-tls-trust](./proxy-and-tls-trust.md) | Proxy and TLS Certificate Trust | `curl: (60) SSL certificate problem: unable to get local issuer certificate`, `self-signed certificate in certificate chain`, npm `SELF_SIGNED_CERT_IN_CHAIN`/`UNABLE_TO_GET_ISSUER_CERT_LOCALLY`, git `server certificate verification failed`, Go `x509: certificate signed by unknown authority`, Python `SSLCertVerificationError`, `Could not resolve proxy`, `407 Proxy Authentication Required`, `NO_PROXY` missing localhost; configuring corporate CA for curl, git, npm, pnpm, yarn, pip, uv, Go, cargo |
| [encoding-locale-crlf](./encoding-locale-crlf.md) | Encoding, Locale, and CRLF Line Endings | Mojibake (`ä¸­æ–‡`, `Ã©`), `UnicodeDecodeError`, `UnicodeEncodeError`, `SyntaxError: Non-UTF-8 code`, `/bin/bash^M: bad interpreter`, `env: 'node\r'`, `setlocale: cannot change locale`, `Unexpected UTF-8 BOM` / `JSONDecodeError`, `LF will be replaced by CRLF`, `CRLF would be replaced by LF`, GBK/GB18030 to UTF-8 conversion, `.gitattributes`, `git add --renormalize` |
| [package-managers-and-lockfiles](./package-managers-and-lockfiles.md) | Package Managers and Lockfiles | npm `ERESOLVE`, `EINTEGRITY`, `EACCES`, `EUSAGE` (`npm ci` out of sync), `EBADENGINE`; pnpm `ERR_PNPM_OUTDATED_LOCKFILE`, `ERR_PNPM_UNEXPECTED_STORE`, `pnpm approve-builds`/`allowBuilds`, ignored `pnpm.overrides`; yarn `YN0028`, `--immutable`; pip `externally-managed-environment` (PEP 668); uv `--locked`/`--frozen`; Go `updates to go.mod needed`, `missing go.sum entry`, checksum mismatch; Cargo `--locked` errors; cache repair and offline installs |
| [make-compiler-linker-and-reproducible-builds](./make-compiler-linker-and-reproducible-builds.md) | Make, Compiler/Linker Errors, and Reproducible Builds | `Makefile:12: *** missing separator. Stop.`, `No rule to make target`, clock skew; `undefined reference`, `multiple definition`, `cannot find -lfoo`, header not found, `pkg-config`; `cannot open shared object file`, `GLIBCXX_3.4.xx not found`, rpath vs `LD_LIBRARY_PATH`; `cc1plus: fatal error: Killed` (OOM); builds differing across paths/times, `SOURCE_DATE_EPOCH`, `-trimpath`, `--remap-path-prefix` |
| [debuggers-profilers-and-ide-diagnostics](./debuggers-profilers-and-ide-diagnostics.md) | Debuggers, Profilers, and IDE Diagnostics | Hangs, 100% CPU, memory growth, crashes with no core; `ptrace: Operation not permitted`; `ulimit -c 0`; gdb/lldb, `dlv`, Go `pprof`, `node --inspect`/`--cpu-prof`, `py-spy`, cProfile, ASan/UBSan/TSan, `strace`, `perf`; IDE shows errors that `go build`/`tsc --noEmit`/`cargo check` do not; gopls, tsserver, pyright, rust-analyzer, clangd `compile_commands.json`; stale language server caches |
| [ports-and-dev-servers](./ports-and-dev-servers.md) | Ports and Dev Servers | `EADDRINUSE: address already in use :::3000`, `[Errno 98] Address already in use`, `bind: address already in use`; `Port 5173 is in use`; `ss`/`lsof`/`fuser`; `localhost` vs `127.0.0.1` vs `::1`; `ERR_CONNECTION_REFUSED`, LAN/phone access, firewall; Vite/Next host checks, HMR websocket failures; `ENOSPC: System limit for number of file watchers reached`; Docker `port is already allocated`; killing orphaned dev servers safely |

## Symptoms and keywords

### PATH and version managers

- `command not found`, `zsh: command not found: pnpm`, `bash: go: command not found`, `nvm: command not found`, `nvm is not a function`
- `type -a`, `which -a`, `command -v`, `hash -r`, `echo $PATH`, PATH order, shims, `~/.zshrc`, `~/.bashrc`, `~/.zshenv`, `~/.profile`, `environment.d`, `launchctl`, `setx`
- nvm, fnm, mise, asdf, pyenv, uv python, rustup, Volta, `update-alternatives`, `.nvmrc`, `.tool-versions`, `.mise.toml`, `.python-version`, `rust-toolchain.toml`, `go.mod` toolchain, `GOTOOLCHAIN`, `GOROOT`, `GOPATH`, `corepack`, `packageManager`
- GUI/IDE PATH mismatch, cron/systemd/git hook cannot find tool, wrong version picked, multiple Python/Node installs

### Environment variables and .env

- `export`, shell-local vs exported, `printenv`, `env`, `env -i`, `set -a`, `unset`, `direnv`, `.envrc`, `.env`, `.env.local`, `.env.example`, `.envrc`, `env_file`, `EnvironmentFile`, `--env-file`, `--env-file-if-exists`, `load_dotenv`, `NODE_OPTIONS`, `NODE_ENV`, `VITE_`, `NEXT_PUBLIC_`, `REACT_APP_`
- trailing space, CRLF in `.env`, BOM, quotes, `#` comment, duplicate keys, stale environment, `/proc/PID/environ`, `ps eww`, `setx` truncation, `Argument list too long`, `E2BIG`
- secret in `.env`, rotated credentials, gitignore

### Proxy and TLS trust

- `curl: (60) SSL certificate problem`, `unable to get local issuer certificate`, `self-signed certificate in certificate chain`, `unable to verify the first certificate`, `certificate has expired`, `certificate is not yet valid`
- `curl: (5) Could not resolve proxy`, `curl: (7) Failed to connect to ... port`, `CONNECT tunnel failed`, `407 Proxy Authentication Required`, `502 Bad Gateway`, `403` from proxy
- `npm error code SELF_SIGNED_CERT_IN_CHAIN`, `UNABLE_TO_GET_ISSUER_CERT_LOCALLY`, `CERT_HAS_EXPIRED`, `ETIMEDOUT`, `ECONNREFUSED`, `ENOTFOUND`
- `fatal: unable to access ... server certificate verification failed. CAfile: none CRLfile: none`
- `x509: certificate signed by unknown authority`, `tls: failed to verify certificate`, `proxyconnect tcp`
- `SSLCertVerificationError`, `CERTIFICATE_VERIFY_FAILED`, `Could not fetch URL ... problem confirming the ssl certificate`, uv `invalid peer certificate: UnknownIssuer`
- `HTTP_PROXY`, `HTTPS_PROXY`, `ALL_PROXY`, `NO_PROXY`, `no_proxy`, `http_proxy`, `CURL_CA_BUNDLE`, `SSL_CERT_FILE`, `SSL_CERT_DIR`, `NODE_EXTRA_CA_CERTS`, `NODE_USE_SYSTEM_CA`, `--use-system-ca`, `NODE_USE_ENV_PROXY`, `PIP_CERT`, `REQUESTS_CA_BUNDLE`, `UV_SYSTEM_CERTS`, `UV_TLS_CA_STORE`, `GIT_SSL_CAINFO`, `GIT_SSL_NO_VERIFY`, `CARGO_HTTP_CAINFO`
- `http.sslCAInfo`, `http.sslBackend`, `http.proxy`, `.npmrc` `cafile`/`strict-ssl`, `pnpm-workspace.yaml` `httpsProxy`/`noProxy`, `.yarnrc.yml` `httpsCaFilePath`/`httpsProxy`, `pip config debug`, `update-ca-certificates`, `update-ca-trust`, `certutil`, `security add-trusted-cert`, `openssl s_client`, MITM proxy, corporate CA, TLS interception

### Encoding, locale, and CRLF

- mojibake, garbled Chinese, `ä¸­æ–‡`, `æµ‹è¯•`, `Ã©`, `???`, replacement character
- `UnicodeDecodeError: 'ascii' codec can't decode`, `UnicodeEncodeError: 'ascii' codec can't encode`, `'gbk' codec can't encode`, `SyntaxError: Non-UTF-8 code`, `UnicodeError`
- `Unexpected token ''`, `Unexpected UTF-8 BOM`, `JSONDecodeError`, BOM, `\ufeff`, `utf-8-sig`, `ef bb bf`, UTF-16LE, PowerShell 5.1 redirect, `chcp 65001`
- `/bin/bash^M: bad interpreter`, `/usr/bin/env: bad interpreter`, `env: 'node\r'`, `$'\r': command not found`, `^M`, CRLF, LF, `\r\n`, `dos2unix`, `sed -i 's/\r$//'`, `file --mime-encoding`, `cat -A`, `od -c`
- `warning: setlocale: LC_ALL: cannot change locale`, `perl: warning: Setting locale failed`, `LANG`, `LC_ALL`, `LC_CTYPE`, `LC_COLLATE`, `LC_NUMERIC`, `C.UTF-8`, `en_US.UTF-8`, `locale -a`, `locale-gen`, `LC_ALL=C sort`, `PYTHONUTF8`, `PYTHONIOENCODING`, `PYTHONHASHSEED`
- `iconv`, GBK, GB18030, GB2312, Windows-1252, Latin-1, `uchardet`, `charset_normalizer`, `.editorconfig`, `end_of_line`, `charset = utf-8`
- `core.autocrlf`, `.gitattributes`, `text=auto`, `eol=lf`, `eol=crlf`, `git ls-files --eol`, `git add --renormalize`, `LF will be replaced by CRLF`, `CRLF would be replaced by LF`, `core.safecrlf`

### Package managers and lockfiles

- npm: `npm error code ERESOLVE`, `unable to resolve dependency tree`, `EINTEGRITY`, `EACCES`, `EUSAGE`, `can only install packages when your package.json and package-lock.json or npm-shrinkwrap.json are in sync`, `ETARGET`, `E404`, `EBADENGINE`, `overrides`, `npm ci`, `npm ls`, `npm explain`, `npm cache verify`, `npm ping`, `package-lock.json`
- pnpm: `ERR_PNPM_OUTDATED_LOCKFILE`, `Cannot install with "frozen-lockfile"`, `ERR_PNPM_UNEXPECTED_STORE`, `ERR_PNPM_PEER_DEP_ISSUES`, `pnpm-workspace.yaml`, `overrides`, `allowBuilds`, `onlyBuiltDependencies`, `pnpm approve-builds`, `pnpm ignored-builds`, `nodeLinker: hoisted`, `pnpm store prune`, `pnpm why`
- yarn: `YN0028`, `lockfile would have been modified`, `yarn install --immutable`, `--frozen-lockfile`, `.yarnrc.yml`, `yarn.lock`, Yarn Classic vs Berry, PnP, `nodeLinker: node-modules`
- pip/uv: `error: externally-managed-environment`, `This environment is externally managed`, PEP 668, `--break-system-packages`, `venv`, `uv venv`, `uv sync --frozen`, `uv sync --locked`, `uv lock --check`, `uv tool install`, `pipx`, `ResolutionImpossible`, `Could not find a version that satisfies the requirement`, `No matching distribution found`, `pip config debug`, `PIP_INDEX_URL`, `--require-hashes`, `pip check`, `uv cache clean`
- Go: `go: updates to go.mod needed; to update it: go mod tidy`, `missing go.sum entry`, `checksum mismatch`, `go mod tidy -diff`, `go mod verify`, `go mod download`, `GOPROXY`, `GOSUMDB`, `GOPRIVATE`, `GONOPROXY`, `GONOSUMDB`, `GOFLAGS`, `GOTOOLCHAIN`, `go mod vendor`, `go.work`, `go clean -modcache`, `410 Gone`
- Cargo: `the lock file ... needs to be updated but --locked was passed`, `failed to select a version`, `no matching package named`, `cargo tree -d`, `cargo tree -i`, `cargo update -p --precise`, `cargo vendor`, `--frozen`, `--offline`, `.cargo/config.toml`, `[source.crates-io]`, sparse registry, `CARGO_HOME`
- caches, offline install, mirror lag, lockfile drift, monorepo workspace, dependency confusion, integrity hash

### Build tools, compiler/linker errors, reproducible builds

- Make: `Makefile:12: *** missing separator.  Stop.`, `did you mean TAB instead of 8 spaces?`, `No targets specified and no makefile found`, `No rule to make target`, `is up to date`, `Clock skew detected`, `Nothing to be done`, `.PHONY`, `.RECIPEPREFIX`, `make -n`, `make -j`, `make -B`, `make -k`, `make -p`, `make --debug=b`
- compile: `fatal error: foo.h: No such file or directory`, `No such file or directory` for header, `cc: command not found`, `linker 'cc' not found`, `pkg-config`, `Package foo was not found in the pkg-config search path`, `-Werror`, `-fPIC`, `relocation R_X86_64_PC32`
- link: `undefined reference to`, `collect2: error: ld returned 1 exit status`, `multiple definition of`, `first defined here`, `cannot find -lfoo`, `skipping incompatible`, `-fcommon`, `extern "C"`, `nm`, `ldd`, `readelf -d`, `objdump -p`
- runtime: `error while loading shared libraries: libfoo.so: cannot open shared object file`, `cannot open shared object file`, `GLIBCXX_3.4.32 not found`, `GLIBC_2.38 not found`, `version ... not found`, `LD_LIBRARY_PATH`, `-Wl,-rpath`, `$ORIGIN`, `/etc/ld.so.conf.d`, `ldconfig -p`
- OOM: `cc1plus: fatal error: Killed signal terminated program`, `gcc: fatal error: Killed`, `signal 9`, `dmesg` oom-killer, `make -j2`, `cargo build -j 2`
- reproducible builds: `SOURCE_DATE_EPOCH`, `-ffile-prefix-map`, `-fdebug-prefix-map`, `-frandom-seed`, `-Wl,--build-id=sha1`, `ar rcD`, deterministic archive, `go build -trimpath -buildvcs=false`, `-ldflags="-s -w -buildid="`, `go version -m`, `RUSTFLAGS=--remap-path-prefix`, `--locked`, `LC_ALL=C TZ=UTC`, `umask 022`, `sha256sum` mismatch, bit-for-bit, `diffoscope`, Nix

### Debugging, profiling, and IDE diagnostics

- hang, deadlock, stuck process, `thread apply all bt`, `gdb -p`, `lldb`, `ptrace: Operation not permitted`, `kernel.yama.ptrace_scope`, `/proc/PID/wchan`, `SIGQUIT`, `kill -QUIT`, `GOTRACEBACK`, `RUST_BACKTRACE`, core dump, `ulimit -c 0`, `core_pattern`, `coredumpctl`, `gcore`
- Go: `dlv debug`, `dlv attach`, `dlv test`, `go tool pprof`, `/debug/pprof/`, CPU profile, heap profile, goroutine dump, block/mutex profile, `go test -race`, `go test -bench -cpuprofile`, `go tool trace`, `GODEBUG=gctrace=1`, `-gcflags="all=-N -l"`
- Node: `--inspect`, `--inspect-brk`, `chrome://inspect`, `kill -USR1`, `--cpu-prof`, `--heap-prof`, `--heapsnapshot-signal`, `--report-on-fatalerror`, `--report-on-signal`, `--enable-source-maps`, `NODE_DEBUG`, `.cpuprofile`, `ERR_OSSL_EVP_UNSUPPORTED`, `digital envelope routines::unsupported`
- Python: `py-spy top`, `py-spy dump`, `faulthandler`, `-X faulthandler`, `-X dev`, `cProfile`, `pstats`, `tracemalloc`, `debugpy`, `breakpoint()`, `pdb`
- C/C++/Rust: AddressSanitizer, `-fsanitize=address,undefined`, UBSan, TSan, `-fsanitize=thread`, LeakSanitizer, `valgrind`, `strace -f -e trace=file,network`, `perf record -g`, `perf top`, `perf_event_paranoid`, `cargo flamegraph`, `bpftrace`, `rr`
- IDE: red squiggles but CLI green, `gopls`, `gopls check`, `gopls: no views`, `~/.cache/gopls`, `tsserver`, `tsc --noEmit`, TypeScript workspace version, `pyright`, Python interpreter `.venv/bin/python`, `rust-analyzer`, `cargo metadata`, `clangd`, `compile_commands.json`, `bear`, `cmake -DCMAKE_EXPORT_COMPILE_COMMANDS=ON`, Problems panel, reload window, restart language server

### Ports and dev servers

- `EADDRINUSE`, `Error: listen EADDRINUSE: address already in use :::3000`, `OSError: [Errno 98] Address already in use`, `[Errno 48]`, `listen tcp :8080: bind: address already in use`, `bind: permission denied`, `EACCES` port 80
- `Port 5173 is in use, trying another one...`, `strictPort`, `server.host`, `server.allowedHosts`, `allowedDevOrigins`, `allowedHosts`, HMR websocket failed, `502 Bad Gateway`, `ERR_CONNECTION_REFUSED`, `curl: (7) Failed to connect to localhost`, `curl: (52) Empty reply from server`
- `ss -ltnp`, `lsof -nP -iTCP:3000 -sTCP:LISTEN`, `fuser -n tcp 3000`, `netstat -ano`, `Get-NetTCPConnection`, `docker-proxy`, `port is already allocated`, `Bind for 0.0.0.0:3000 failed`
- `localhost` vs `127.0.0.1` vs `::1`, IPv6, dual-stack, `0.0.0.0`, `127.0.0.2`, `TIME_WAIT`, `SO_REUSEADDR`, `SO_REUSEPORT`, firewall, `ufw`, `firewall-cmd`, LAN IP, phone testing, tunnel, `mkcert`
- `ENOSPC: System limit for number of file watchers reached`, `inotify`, `fs.inotify.max_user_watches`, `fs.inotify.max_user_instances`, `EMFILE: too many open files`, `ulimit -n`, `CHOKIDAR_USEPOLLING`, `usePolling`, WSL2 `/mnt/c`

### Chinese terms users may type (中文关键词)

- 找不到命令 / 命令不存在 / 版本不对 / 环境变量不生效 / 环境变量配置 / 多版本切换
- 代理 / 公司代理 / 证书错误 / 自签名证书 / SSL 证书验证失败 / 无法验证证书 / 证书信任 / 内网 CA / 代理认证 407
- 乱码 / 中文乱码 / 编码转换 / GBK 转 UTF-8 / UTF-8 BOM / 换行符 / CRLF / LF / 脚本报错 bad interpreter / locale 警告 / 中文排序
- 依赖冲突 / 锁文件 / 锁文件过期 / 安装失败 / 镜像源 / 权限不足 EACCES / 外部管理环境 externally-managed-environment / 缓存损坏 / 离线安装 / 校验和不匹配
- 编译错误 / 链接错误 / 未定义引用 / 重复定义 / 找不到头文件 / 找不到动态库 / GLIBCXX 版本 / 内存不足被杀 / Makefile missing separator / 可复现构建 / 构建结果不一致 / 时间戳
- 进程卡死 / CPU 占用高 / 内存泄漏 / 崩溃没有 core / 无法 attach / ptrace / 性能分析 / 火焰图 / pprof / 断点调试 / IDE 报错但命令行正常 / 语言服务器 / 缓存
- 端口占用 / 端口被占用 / 地址已在使用 / 开发服务器启动失败 / 无法访问 localhost / 局域网访问不了 / 热更新失效 / 文件监听数量上限 / 守护进程残留 / 杀进程

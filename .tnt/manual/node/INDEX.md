# Node Manual Index

This domain covers Node.js and JavaScript/TypeScript tooling on Linux, macOS, and Windows: installing Node and switching versions (nvm, fnm, Volta, mise, official binaries, Corepack), npm/pnpm/Yarn/Bun package managers, lockfiles and dependency resolution, global versus local installs and PATH, ESM versus CommonJS and `package.json` exports, native modules and node-gyp, TypeScript/Vite/webpack build errors, debugging/profiling/heap and memory problems, security audits and dependency/Node upgrades, performance tuning, and the common runtime errors (`EACCES`, `ERR_MODULE_NOT_FOUND`, `ERESOLVE`, OpenSSL legacy provider, port in use, JavaScript heap out of memory, certificate and proxy failures).

## Pages

| Page | Title | Use when / symptoms |
| --- | --- | --- |
| [install-and-switch-node](./install-and-switch-node.md) | Install Node.js and Switch Versions | `node: command not found`, wrong Node version in terminal/IDE/CI, `nvm: command not found`, `corepack: command not found` on Node 25+, `EACCES` on `npm install -g`, `npm prefix -g` under `/usr/local`, switching between LTS lines, official binary checksums, Corepack and `packageManager` |
| [package-managers-lockfiles-and-installs](./package-managers-lockfiles-and-installs.md) | npm, pnpm, Yarn, and Bun: Package Managers, Lockfiles, and Installs | `ERESOLVE unable to resolve dependency tree`, `npm ci` `EUSAGE` out-of-sync lockfile, `ERR_PNPM_IGNORED_BUILDS`, `ERR_PNPM_OUTDATED_LOCKFILE`, `ERR_PNPM_FROZEN_LOCKFILE_WITH_OUTDATED_LOCKFILE`, `YN0028`, `EINTEGRITY`, mixed lockfiles, pnpm 11/12 `allowBuilds` and config changes, Bun `trustedDependencies`, hoisting and phantom dependencies |
| [esm-cjs-and-package-exports](./esm-cjs-and-package-exports.md) | ESM vs CommonJS, package.json exports, and Module Resolution Errors | `ERR_MODULE_NOT_FOUND`, `ERR_PACKAGE_PATH_NOT_EXPORTED`, `ERR_UNSUPPORTED_DIR_IMPORT`, `ERR_REQUIRE_ESM`, `ERR_REQUIRE_ASYNC_MODULE`, `ERR_UNKNOWN_FILE_EXTENSION`, `__dirname is not defined in ES module scope`, `require is not defined in ES module scope`, `Cannot use import statement outside a module`, `MODULE_TYPELESS_PACKAGE_JSON`, dual-package hazard, `exports` conditions, Node type stripping |
| [native-modules-and-node-gyp](./native-modules-and-node-gyp.md) | Native Modules, node-gyp, and ABI Mismatch Errors | `NODE_MODULE_VERSION` mismatch, `gyp ERR! find Python`, `gyp ERR! find VS`, `make failed with exit code 2`, `EACCES ... .cache/node-gyp`, `ERR_DLOPEN_FAILED`, `cannot open shared object file`, `invalid ELF header`, `Module did not self-register`, `sharp`/`canvas`/`better-sqlite3`/`bcrypt` install failures, Electron rebuild |
| [typescript-vite-webpack-build-errors](./typescript-vite-webpack-build-errors.md) | TypeScript, Vite, and webpack Build Errors | `TS2307`, `TS2835`, `TS1479`, `TS7016`, `TS2580`, `TS5095`, Vite `Failed to resolve import`, stale `node_modules/.vite`, Vite 8 Rolldown/Oxc migration, webpack `Can't resolve 'fs'`, `process is not defined`, `fullySpecified`, `ERR_OSSL_EVP_UNSUPPORTED` during build, build heap OOM, source maps |
| [debugging-profiling-and-memory](./debugging-profiling-and-memory.md) | Debugging, Profiling, Heap, and Memory Problems | `JavaScript heap out of memory`, `Reached heap limit`, `Ineffective mark-compacts`, exit code 134/137, `OOMKilled`, memory leak or growing RSS, event loop lag, `--inspect`/`--inspect-brk`, Chrome DevTools, `--cpu-prof`, `--heap-prof`, `--heapsnapshot-near-heap-limit`, `--report-on-fatalerror`, `NODE_COMPILE_CACHE`, worker threads |
| [runtime-network-tls-and-openssl-errors](./runtime-network-tls-and-openssl-errors.md) | Runtime Errors: Ports, OpenSSL, TLS, and Network | `EADDRINUSE: address already in use :::3000`, `EACCES` on port 80, `error:0308010C:digital envelope routines::unsupported`, `ERR_OSSL_EVP_UNSUPPORTED`, `SELF_SIGNED_CERT_IN_CHAIN`, `UNABLE_TO_VERIFY_LEAF_SIGNATURE`, `CERT_HAS_EXPIRED`, `ERR_TLS_CERT_ALTNAME_INVALID`, `NODE_EXTRA_CA_CERTS`, `--use-system-ca`, proxy variables, `TypeError: fetch failed`, `EMFILE`, inotify `ENOSPC` |
| [security-audit-and-upgrades](./security-audit-and-upgrades.md) | Security Audits, Dependency Upgrades, and Supply-Chain Hardening | `npm audit` vulnerabilities, `npm audit fix` / `--force`, `pnpm audit`, `yarn npm audit`, `bun audit`, `EINTEGRITY`, suspicious `postinstall` scripts, `--ignore-scripts`, `overrides`/`resolutions`, registry tokens and provenance, Node LTS upgrade and `EBADENGINE`, SBOM |

## Symptoms and keywords

### Install, versions, PATH, global packages

- `node: command not found`, `zsh: command not found: node`, `command not found: pnpm`, `corepack: command not found`
- wrong Node version, `nvm use` ignored, `nvm: command not found`, nvm works in terminal but not in IDE, cron, git hook, or CI
- `node -v` vs `npm -v` mismatch, `which -a node`, `readlink -f $(command -v node)`, `npm prefix -g`, `npm root -g`, `npm bin -g` unknown command
- nvm, fnm, Volta, mise, asdf, nvm-windows, Homebrew `node@24`, NodeSource, official binary tarball, `SHASUMS256.txt`, `sha256sum -c`, `winget install OpenJS.NodeJS.LTS`
- `.nvmrc`, `.node-version`, `mise.toml`, `volta pin`, `engines.node`, `packageManager`, Corepack `corepack enable`, `corepack use`
- Node 22 EOL April 2027, Node 24 LTS maintenance, Node 26 LTS, Node 25 EOL, Node 27 Alpha, new annual release schedule
- `EACCES: permission denied, mkdir '/usr/local/lib/node_modules/...'`, per-user npm prefix `~/.npm-global`, never `sudo npm install -g`
- 切换 Node 版本, 安装 Node, node 命令找不到, 全局 npm 包权限不足, 环境变量 PATH

### Package managers, lockfiles, installs

- `ERESOLVE unable to resolve dependency tree`, `Could not resolve dependency`, peer dependency conflict, `--legacy-peer-deps`, `--force`, `--strict-peer-deps`
- `npm ci` `EUSAGE`, package.json and package-lock.json not in sync, missing lockfile, `package-lock.json`, `npm-shrinkwrap.json`, `lockfileVersion`
- `pnpm-lock.yaml`, `ERR_PNPM_OUTDATED_LOCKFILE`, `ERR_PNPM_FROZEN_LOCKFILE_WITH_OUTDATED_LOCKFILE`, `ERR_PNPM_IGNORED_BUILDS`, `ERR_PNPM_PEER_DEP_ISSUES`, `pnpm approve-builds`, `pnpm ignored-builds`, `pnpm ci`, `allowBuilds`, `onlyBuiltDependencies` removed, `minimumReleaseAge`, `blockExoticSubdeps`, `pnpm-workspace.yaml`, `.npmrc` auth only, `pnpm_config_*`
- `yarn.lock`, `YN0028`, `yarn install --immutable`, `yarn install --frozen-lockfile`, `yarn npm audit`, `.yarnrc.yml`, `resolutions`
- `bun.lock`, `bun.lockb`, `bun ci`, `bun install --frozen-lockfile`, `trustedDependencies`, `bun pm untrusted`, `bun pm trust`, `bun pm migrate`, `--linker=isolated`
- `overrides`, `resolutions`, `npm explain`, `npm ls`, `pnpm why`, `yarn why`, `bun pm why`, `npm dedupe`, `pnpm dedupe`
- `EINTEGRITY`, `ETARGET`, `E404`, `E401`, `E403`, `EBADENGINE`, `EJSONPARSE`, `ENOTFOUND registry`, `npm cache verify`, `npm cache clean --force`, `pnpm store prune`, `npm ping`, `npm doctor`
- workspaces, hoisting, phantom dependencies, `NODE_ENV=production`, `--omit=dev`, `--production`
- 依赖冲突, 锁文件不一致, 安装依赖报错, 切换包管理器, 忽略构建脚本, 镜像源 registry

### ESM, CommonJS, exports, module resolution

- `ERR_MODULE_NOT_FOUND: Cannot find module ... imported from`, `Cannot find package`, `Did you mean to import "./dep.js"?`, `MODULE_NOT_FOUND`, `Require stack:`
- `ERR_PACKAGE_PATH_NOT_EXPORTED: Package subpath './...' is not defined by "exports"`, `ERR_UNSUPPORTED_DIR_IMPORT`, `ERR_UNKNOWN_FILE_EXTENSION`, `ERR_INVALID_PACKAGE_TARGET`, `ERR_INVALID_PACKAGE_CONFIG`
- `ERR_REQUIRE_ESM`, `require() of ES Module ... not supported`, `ERR_REQUIRE_ASYNC_MODULE`, top-level await in `require()`, `--no-require-module`, `--trace-require-module=all`
- `ReferenceError: __dirname is not defined in ES module scope`, `require is not defined in ES module scope`, `import.meta.dirname`, `import.meta.filename`, `createRequire(import.meta.url)`
- `Cannot use import statement outside a module`, `Unexpected token 'export'`, `Named export ... not found ... CommonJS module`, default import from CJS
- `"type": "module"`, `"type": "commonjs"`, `.mjs`, `.cjs`, `.mts`, `.cts`, `"exports"`, `"imports"`, `#alias`, conditional exports, `--conditions`, `"main"` vs `"module"`, `MODULE_TYPELESS_PACKAGE_JSON`
- dual package hazard, `import type`, Node type stripping, `ERR_UNSUPPORTED_TYPESCRIPT_SYNTAX: TypeScript enum is not supported in strip-only mode`, `--experimental-transform-types`
- ESM CommonJS 混用, 找不到模块, exports 子路径, 找不到包, 模块解析

### Native modules and node-gyp

- `NODE_MODULE_VERSION` mismatch, `was compiled against a different Node.js version`, `process.versions.modules`, `npm rebuild`, `pnpm rebuild`, `--build-from-source`, `npm_config_build_from_source`
- `gyp ERR! find Python`, `Can't find Python executable`, `gyp ERR! find VS`, `msvs_version not set`, `make failed with exit code 2`, `gyp ERR! configure error`, `EACCES ... .cache/node-gyp`, `--nodedir`
- `ERR_DLOPEN_FAILED`, `cannot open shared object file`, `invalid ELF header`, `wrong architecture`, `ldd`, `otool -L`, `file *.node`, Alpine musl vs glibc, `libc6-compat`, `--libc=musl`
- `Module did not self-register`, `Module has already been loaded`, duplicate native addon, Electron ABI, `@electron/rebuild`, `electron-builder install-app-deps`
- sharp, canvas, better-sqlite3, sqlite3, bcrypt, argon2, node-pty, node-sass, N-API, Node-API, prebuild-install, node-pre-gyp, prebuildify, node-gyp-build
- 原生模块编译失败, node-gyp 报错, ABI 不匹配, 重新编译

### TypeScript, Vite, webpack builds

- `TS2307: Cannot find module ... or its corresponding type declarations`, `TS2835: Relative import paths need explicit file extensions`, `TS1479`, `TS7016: Could not find a declaration file`, `TS2580: Cannot find name 'process'`, `TS1259: esModuleInterop`, `TS5095: Option 'bundler'`, `TS6059: rootDir`, `TS18003: No inputs were found`
- `tsc --noEmit`, `tsc --showConfig`, `tsc --traceResolution`, `tsc --explainFiles`, `tsc -b --clean`, `tsconfig.json`, `moduleResolution: nodenext`, `moduleResolution: bundler`, `verbatimModuleSyntax`, `isolatedModules`, `skipLibCheck`, `@types/node`, `paths` aliases, `rewriteRelativeImportExtensions`
- Vite: `Failed to resolve import ... Does the file exist?`, `optimizeDeps`, `optimizeDeps.include`, `optimizeDeps.exclude`, `node_modules/.vite`, `vite --force`, `vite --debug`, `resolve.dedupe`, `ssr.noExternal`, Vite 8 Rolldown, Oxc, `optimizeDeps.rolldownOptions`
- webpack: `Module not found: Error: Can't resolve 'fs'`, `Can't resolve 'path'`, `process is not defined`, `global is not defined`, `fullySpecified`, `resolve.fallback`, `ProvidePlugin`, `output.hashFunction: 'xxhash64'`, webpack 5.61, `ERR_OSSL_EVP_UNSUPPORTED`, `node_modules/.cache/webpack`
- `FATAL ERROR: Reached heap limit` during `tsc`/`vite build`/`webpack`, `NODE_OPTIONS=--max-old-space-size=4096`, source maps, `--enable-source-maps`
- TypeScript 类型检查失败, 打包报错, 找不到模块, 路径别名, Vite 构建失败, webpack 打包失败

### Debugging, profiling, memory, performance

- `FATAL ERROR: Reached heap limit Allocation failed - JavaScript heap out of memory`, `Ineffective mark-compacts near heap limit`, exit code 134, exit code 137, `OOMKilled`, `Killed`, cgroup memory limit, `memory.max`, `memory.events`
- memory leak, growing RSS, `process.memoryUsage()`, `heapUsed`, `heapTotal`, `external`, `arrayBuffers`, `v8.getHeapStatistics()`, `heap_size_limit`, `--trace-gc`, `--max-old-space-size`, `--max-old-space-size-percentage`, `--max-semi-space-size`
- `--heapsnapshot-near-heap-limit`, `--heapsnapshot-signal=SIGUSR2`, `v8.writeHeapSnapshot`, heap snapshot, Chrome DevTools Comparison, Retainers, `MaxListenersExceededWarning`, timers, event listener leak
- `--inspect`, `--inspect-brk`, `--inspect-wait`, `Debugger listening on ws://127.0.0.1:9229`, `chrome://inspect`, `node inspect`, `kill -USR1`, `--enable-source-maps`, `NODE_DEBUG`, `--trace-warnings`, `--trace-uncaught`, `--unhandled-rejections=strict`
- diagnostic report, `--report-on-fatalerror`, `--report-on-signal`, `--report-directory`, `process.report.writeReport()`, `--report-exclude-env`
- `--cpu-prof`, `.cpuprofile`, `--heap-prof`, `--prof`, `--prof-process`, event loop lag, `monitorEventLoopDelay`, `eventLoopUtilization`, `UV_THREADPOOL_SIZE`, worker threads, cluster
- `NODE_COMPILE_CACHE`, `module.enableCompileCache()`, `node --run`, `node --watch`, `node --env-file`, `--disable-warning`, `--use-env-proxy`
- 内存溢出, 内存泄漏, 进程被 kill, 性能分析, 断点调试, 事件循环阻塞

### Runtime errors: ports, OpenSSL, TLS, proxy, network, limits

- `listen EADDRINUSE: address already in use :::3000`, port 3000 in use, `ss -ltnp`, `lsof -iTCP:3000`, `netstat -ano | findstr :3000`, `taskkill /PID`, `kill -9`, `server.close()`, `EACCES: permission denied 0.0.0.0:80`, `setcap cap_net_bind_service`, `CAP_NET_BIND_SERVICE`, reverse proxy
- OpenSSL 3, `error:0308010C:digital envelope routines::unsupported`, `error:03000086:digital envelope routines::initialization error`, `ERR_OSSL_EVP_UNSUPPORTED`, `createHash('md4')`, `--openssl-legacy-provider`, `NODE_OPTIONS=--openssl-legacy-provider`, `--openssl-config`, legacy provider
- TLS, certificate: `SELF_SIGNED_CERT_IN_CHAIN`, `UNABLE_TO_VERIFY_LEAF_SIGNATURE`, `DEPTH_ZERO_SELF_SIGNED_CERT`, `CERT_HAS_EXPIRED`, `ERR_TLS_CERT_ALTNAME_INVALID`, `unable to get local issuer certificate`, `openssl s_client`, `NODE_EXTRA_CA_CERTS`, `npm config set cafile`, `--use-system-ca`, `NODE_USE_SYSTEM_CA=1`, `--use-openssl-ca`, `NODE_TLS_REJECT_UNAUTHORIZED=0` (unsafe), `strict-ssl false` (unsafe)
- proxy: `HTTPS_PROXY`, `HTTP_PROXY`, `NO_PROXY`, `--use-env-proxy`, `NODE_USE_ENV_PROXY=1`, `EnvHttpProxyAgent`, `npm config set proxy`, `npm config set https-proxy`, corporate MITM proxy
- `TypeError: fetch failed`, `fetch failed` cause, `ECONNREFUSED`, `ENOTFOUND`, `EAI_AGAIN`, `ETIMEDOUT`, `UND_ERR_CONNECT_TIMEOUT`, `UND_ERR_HEADERS_TIMEOUT`, `HeadersTimeoutError`, `UND_ERR_SOCKET`, `socket hang up`, `ECONNRESET`, `EPIPE`, `undici` Agent, `dispatcher`, `headersTimeout`, `bodyTimeout`
- `EMFILE: too many open files`, `ENFILE`, `ulimit -n`, `LimitNOFILE`, `ENOSPC: System limit for number of file watchers reached`, `fs.inotify.max_user_watches`, `fs.inotify.max_user_instances`, `ENOSPC: no space left on device`
- 端口被占用, 端口冲突, 证书错误, 自签名证书, 代理, OpenSSL 报错, fetch 失败, 打开文件过多, 文件监视器限制

### Security, audits, upgrades

- `npm audit`, `npm audit --omit=dev`, `npm audit --json`, `npm audit fix`, `npm audit fix --force`, `npm audit signatures`, `npm audit --audit-level=high`
- `pnpm audit`, `pnpm audit --prod`, `pnpm audit --fix override`, `pnpm audit --fix update`, `pnpm audit signatures`, `auditConfig.ignoreGhsas`, `--ignore-registry-errors`
- `yarn npm audit`, `yarn audit --level`, `--environment production`, `--severity`, `bun audit`, `bun audit fix`, `bun audit fix --latest`, `bun pm scan`
- GHSA, CVE, advisory, vulnerability, severity, `fixAvailable`, `isSemVerMajor`, transitive dependency, `npm explain`, `npm ls`
- supply chain, lifecycle scripts, `preinstall`, `postinstall`, `prepare`, `--ignore-scripts`, `allowBuilds`, `trustedDependencies`, `bun pm untrusted`, `pnpm approve-builds`
- lockfile integrity, `EINTEGRITY`, frozen install, `npm ci`, `pnpm ci`, `yarn install --immutable`, `bun ci`, registry token, `.npmrc` `_authToken`, `${NPM_TOKEN}`, `npm whoami`, `npm token revoke`, 2FA, `npm publish --provenance`, provenance, attestation, scoped registry, typosquatting, dependency confusion
- `overrides`, `resolutions`, `npm outdated`, `npm update`, `npm install <pkg>@latest`, `npm-check-updates`, `pnpm outdated`, `pnpm update --latest`, `yarn up`, `bun outdated`, `bun update`
- Dependabot, Renovate, SBOM, `npm sbom`, `pnpm sbom`, CycloneDX, SPDX, `--permission` model, `--allow-fs-read`, `--allow-fs-write`
- Node upgrade, LTS schedule, `npm WARN deprecated`, `--trace-deprecation`, `EBADENGINE`, native module rebuild after upgrade, Docker base image `node:26-bookworm-slim`
- 依赖漏洞, 安全审计, 升级依赖, 升级 Node, 供应链安全, 恶意脚本, 令牌泄露, 锁文件校验

### Tools and commands quick list

- Node: `node`, `npm`, `npx`, `corepack`, `node --run`, `node --watch`, `node --env-file`, `node --test`, `node --inspect`, `node --cpu-prof`, `node --heap-prof`, `node --trace-gc`, `node --max-old-space-size`, `node --report-on-fatalerror`, `node --use-system-ca`, `node --use-env-proxy`, `node --openssl-legacy-provider`, `node --conditions`, `node --no-require-module`, `node --experimental-transform-types`
- Managers: `npm install`, `npm ci`, `npm audit`, `npm ls`, `npm explain`, `npm outdated`, `npm update`, `npm dedupe`, `npm rebuild`, `npm pkg`, `npm config`, `npm cache verify`, `npm doctor`, `npm ping`, `npm sbom`, `pnpm install`, `pnpm ci`, `pnpm add`, `pnpm remove`, `pnpm why`, `pnpm audit`, `pnpm approve-builds`, `pnpm ignored-builds`, `pnpm rebuild`, `pnpm store prune`, `pnpm runtime`, `pnpm dedupe`, `pnpm sbom`, `yarn install`, `yarn npm audit`, `yarn up`, `yarn why`, `yarn dlx`, `yarn set version`, `bun install`, `bun ci`, `bun add`, `bun audit`, `bun outdated`, `bun update`, `bun pm untrusted`, `bun pm trust`, `bun pm ls`, `bun pm why`, `bunx`
- Build and type tools: `tsc --noEmit`, `tsc --showConfig`, `tsc --traceResolution`, `tsc -b`, `vite`, `vite build`, `vite --force`, `vite --debug`, `webpack`, `webpack --stats detailed`, `tsx`, `ts-node`, `@types/node`, `node-gyp`, `@electron/rebuild`
- Version managers: `nvm install`, `nvm use`, `nvm alias default`, `nvm ls`, `nvm exec`, `fnm install`, `fnm use`, `fnm default`, `fnm env --use-on-cd`, `volta install`, `volta pin`, `volta list`, `mise use`, `mise install`, `asdf install nodejs`
- Diagnostics and OS: `ss -ltnp`, `lsof -iTCP:<port>`, `netstat -ano`, `tasklist`, `taskkill`, `kill`, `kill -USR1`, `kill -USR2`, `openssl s_client`, `curl -v`, `ldd`, `file`, `ulimit -n`, `sysctl fs.inotify.max_user_watches`, `node -p "process.versions.modules"`

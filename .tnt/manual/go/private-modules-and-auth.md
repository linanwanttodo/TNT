---
title: Private modules and authentication
domain: go
tags: [go, private-modules, goprivate, git, ssh, authentication, proxy]
symptoms:
  - "fatal: could not read Username for 'https://github.com': terminal prompts disabled"
  - "401 Unauthorized, 403 Forbidden, 404 Not Found, or 410 Gone for an internal module"
  - "Permission denied (publickey) or ssh: handshake failed"
  - "sum.golang.org lookup 404 or checksum error for a private module"
risk: high
---

# Private modules and authentication

## When to use

Use this page when `go get`, `go mod tidy`, `go mod download`, or CI cannot fetch modules from a private Git host, or when private modules trigger proxy, sumdb, or Git authentication errors. It covers `GOPRIVATE`/`GONOPROXY`/`GONOSUMDB`, Git over SSH or HTTPS, credential helpers, private proxies, and vendoring for CI.

## 30-second triage

```bash
go env GOPROXY GOSUMDB GOPRIVATE GONOPROXY GONOSUMDB GOINSECURE
GIT_TERMINAL_PROMPT=0 git ls-remote https://github.com/your-org/private-mod.git HEAD
ssh -o BatchMode=yes -o ConnectTimeout=5 -T git@github.com 2>&1 | head -n 3
git config --global --get-regexp '^url\..*\.insteadof$' || true
```

Healthy results: `git ls-remote` prints a 40-character commit hash and `HEAD`; SSH prints `Hi <user>! You've successfully authenticated, but GitHub does not provide shell access.` (other hosts print their own banner); `go env` shows `GOSUMDB=sum.golang.org` and `GOPROXY` not set to `off`. `404 Not Found` or `could not read Username` on `ls-remote` means credentials or repo access, not Go.

Decision:

- `GOPRIVATE` empty and private paths hit the public proxy: scope private patterns below.
- `could not read Username`/`401`/`403` over HTTPS: fix Git credential helper or token.
- `Permission denied (publickey)`: fix SSH key, agent, or URL rewrite.
- `sum.golang.org` 404 or checksum error on private paths: set `GONOSUMDB`/`GOPRIVATE`, never global `GOSUMDB=off`.

## Stop the bleeding

Do not weaken verification or leak credentials while diagnosing:

```bash
cp go.mod go.mod.bak.$(date +%Y%m%d%H%M%S)
cp go.sum go.sum.bak.$(date +%Y%m%d%H%M%S) 2>/dev/null || true
GOPROXY=off go test ./...   # only works from warm cache or vendor
```

If you have a working authenticated checkout, vendoring unblocks CI immediately without giving CI credentials:

```bash
go mod vendor
go test -mod=vendor ./...
```

**DANGER**: Never run `go env -w GOSUMDB=off`, `GOINSECURE=*`, or `GIT_SSL_NO_VERIFY=true` to silence private-module errors; these disable integrity or TLS checks globally. Never paste a token into a `GOPROXY` URL, remote URL, issue, or shell history. If a token was exposed, revoke and rotate it first.

## Root cause and investigation

**1. Private patterns not scoped.** Modules matching `GOPRIVATE` bypass the proxy and checksum database by default; `GONOPROXY` and `GONOSUMDB` default to `GOPRIVATE` when unset. Check effective values and test a private lookup with explicit scoping:

```bash
go env GOPRIVATE GONOPROXY GONOSUMDB
GOPRIVATE='github.com/your-org/*' go list -m -json github.com/your-org/private-mod@latest | head -n 10
```

Expected on success: JSON containing `"Path"` and `"Version"`. `410 Gone` often means the public proxy was asked for a private path and refused; `404` means the path/version is missing or unauthorized.

**2. Git HTTPS authentication.** Go shells out to Git, so Git must authenticate non-interactively. The error `terminal prompts disabled` appears when Git needs a username or password and cannot prompt. Inspect helpers and rewrite rules, then test:

```bash
git config --show-origin --get-all credential.helper
git config --global --get-regexp '^url\..*\.insteadof$' || true
GIT_TERMINAL_PROMPT=0 git ls-remote https://github.com/your-org/private-mod.git HEAD
```

Configure a platform credential helper (`libsecret` on Linux, `osxkeychain` on macOS, `manager` on Windows) or a token supplied by your secret store; for CI, inject a short-lived read-only token through the helper without echoing it. Do not commit tokens or put them in repository config.

**3. SSH authentication or URL rewrite.** If `ssh -T` fails with `Permission denied (publickey)`, check keys and agent (`ls -l ~/.ssh`, `ssh-add -l`). Go fetches `https://host/path` URLs unless a Git `insteadOf` rewrite sends that prefix to SSH. Add a narrow per-org rewrite and verify it:

```bash
git config --global url."ssh://git@github.com/your-org/".insteadOf "https://github.com/your-org/"
GIT_TERMINAL_PROMPT=0 git ls-remote https://github.com/your-org/private-mod.git HEAD
```

If `Host key verification failed` appears, add the host key only after verifying its official fingerprint with your hosting provider.

**4. Private proxy, checksum database, and module path.** Private modules are unknown to `sum.golang.org`, so leave `GONOSUMDB` matching them while keeping `GOSUMDB=sum.golang.org` for public modules. If your organization runs a private proxy, configure it explicitly (see below). Also confirm the repository's `go.mod` `module` path matches the import path; a mismatch reports `module declares its path as ... but was required as ...`.

## Solutions

### Safe default

Scope private module paths to your organizations, keep public verification on, and authenticate Git with SSH per org:

```bash
go env -w GOPRIVATE='github.com/your-org/*,gitlab.example.com/*'
go env -w GONOPROXY='github.com/your-org/*,gitlab.example.com/*'
go env -w GONOSUMDB='github.com/your-org/*,gitlab.example.com/*'
go env -w GOPROXY='https://proxy.golang.org,direct'
go env -w GOSUMDB='sum.golang.org'
go env GOPRIVATE GONOPROXY GONOSUMDB GOPROXY GOSUMDB
```

If a shell or CI variable sets any of these, it overrides `go env -w`; unset or update it there. Then configure the narrow Git rewrite and test a fresh download:

```bash
git config --global url."ssh://git@github.com/your-org/".insteadOf "https://github.com/your-org/"
GIT_TERMINAL_PROMPT=0 git ls-remote https://github.com/your-org/private-mod.git HEAD
GOMODCACHE=/tmp/tnt-private-check GOPRIVATE='github.com/your-org/*' \
  go mod download github.com/your-org/private-mod@latest
go mod tidy
go mod verify
```

Expected: `ls-remote` prints a commit hash; `go mod download` exits `0` with no output; `go mod tidy` updates `go.sum` with private module hashes; `go mod verify` prints `all modules verified`.

For CI that must build without private credentials, commit a vendor tree from an authenticated machine:

```bash
go mod vendor
git status --short vendor   # inspect what will be committed
go test -mod=vendor ./...
```

In CI, run `go test -mod=vendor ./...` and `go build -mod=vendor ./...`; Go 1.14+ selects vendor mode automatically when `vendor/modules.txt` matches `go.mod`.

### Alternatives and trade-offs

- **SSH rewrite per organization**: no tokens to rotate, but requires SSH keys/agent on every developer and CI runner; a broad `https://github.com/` rewrite breaks HTTPS-only workflows.
- **HTTPS token via credential helper**: works well with existing Git setup and CI secret stores; scope tokens read-only to required repos, rotate them, and avoid plaintext `.netrc` when a keyring helper exists.
- **Private module proxy (for example Athens or an internal artifact proxy)**: centralizes access control and caching for CI; configure `GOPROXY=https://proxy.corp.example.com,https://proxy.golang.org,direct` and, if the private proxy serves those private paths, set `GONOPROXY=none` while keeping `GONOSUMDB='corp.example.com/*'`. Note that fallback to the public proxy can leak private module paths if the private proxy returns 404, so use a private proxy that handles both or omit public fallback.
- **Vendoring**: eliminates build-time private auth and makes builds reproducible; costs repository size, review noise, and requires periodic `go mod vendor` refreshes and vulnerability scanning of vendored code.
- **`GOPRIVATE=*` or `GOSUMDB=off`**: simple but disables checksum verification for every module and slows resolution; never use as a default.

## Verify the fix

```bash
go env GOPRIVATE GONOPROXY GONOSUMDB GOPROXY GOSUMDB
GIT_TERMINAL_PROMPT=0 git ls-remote https://github.com/your-org/private-mod.git HEAD
GOMODCACHE=/tmp/tnt-private-check GOPRIVATE='github.com/your-org/*' go mod download github.com/your-org/private-mod@latest
go mod tidy && go mod verify && go test ./...
```

Passing: effective patterns include all private hosts; `ls-remote` returns a commit hash; fresh download exits `0`; `go mod verify` reports `all modules verified`; tests pass. Confirm `go env GOSUMDB` is still `sum.golang.org` and `GOPRIVATE` is not `*`.

## Rollback and aftercare

```bash
git config --global --unset url."ssh://git@github.com/your-org/".insteadOf
git config --global --get-regexp '^url\.' || true
go env -u GOPRIVATE GONOPROXY GONOSUMDB
go env GOPRIVATE GONOPROXY GONOSUMDB GOPROXY GOSUMDB
```

Restore `go.mod`/`go.sum` backups only if your changes modified them unintentionally; regenerate `go.sum` with authenticated `go mod tidy` instead of hand-editing. If a credential leaked, revoke it at the provider, purge it from CI variables and shell history, and audit access logs. To stop vendoring, remove `vendor/` with **DANGER** `rm -rf vendor` (recoverable via `go mod vendor` only while auth works), then run `go mod tidy && go test ./...`. Keep tokens short-lived and least-privilege, and document required `GOPRIVATE` patterns in the repository README.

## Common mistakes

- Setting `GOSUMDB=off` globally or `GOINSECURE=*` instead of scoping `GONOSUMDB`/`GOPRIVATE`.
- Embedding tokens in Git remote URLs, `GOPROXY` URLs, committed files, or shell commands visible in history and logs.
- Setting `GOPRIVATE=*`, which bypasses the proxy and checksum database for public dependencies too.
- Adding a global `https://github.com/` SSH rewrite that breaks HTTPS-only repositories and tooling.
- Deleting `go.sum` or hand-editing private module hashes instead of running authenticated `go mod tidy`.
- Forgetting that Go invokes Git and therefore needs non-interactive Git credentials in CI, containers, and cron jobs.

## Official documentation

- [Private modules](https://go.dev/ref/mod#private-modules) — `GOPRIVATE`, `GONOPROXY`, `GONOSUMDB`, and direct fetch behavior.
- [Module proxies](https://go.dev/ref/mod#module-proxy) — proxy protocol, fallback rules, and private proxy behavior.
- [Go checksum database](https://go.dev/doc/security/checksum-database) — why private modules need scoped exclusions instead of disabling verification.

## Related pages

- [Install, upgrade, and select Go toolchains](./install-and-upgrade-go.md)
- [Go environment, caches, proxy, and checksum database](./go-env-paths-and-proxy.md)
- [Modules: tidy, vendor, workspaces, and version selection](./modules-tidy-vendor-workspaces.md)
- [Build, test, vet, race, and CI caching](./build-test-vet-race-ci.md)
- [Cross-compilation, cgo, benchmarks, pprof, and trace](./cross-compile-cgo-and-performance.md)

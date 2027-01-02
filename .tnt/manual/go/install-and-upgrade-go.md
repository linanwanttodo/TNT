---
title: Install, upgrade, and select Go toolchains
domain: go
tags: [go, install, upgrade, gotoolchain, path, goroot]
symptoms:
  - "go: command not found or an old Go version runs from /usr/bin/go"
  - "go: go.mod requires go >= ... (running go ...; GOTOOLCHAIN=local)"
  - "go: downloading go1.27.2 fails or toolchain not available"
  - "GOROOT mismatch or multiple Go installations conflict"
risk: medium
---

# Install, upgrade, and select Go toolchains

## When to use

Use this page when Go is missing, an upgrade is needed, `go version` shows an unexpected version, or a build fails because `go.mod` requires a newer toolchain. Examples use Go 1.27.2 on Linux amd64; substitute your release and platform archive.

## 30-second triage

Run these read-only checks from the project directory:

```bash
go version; command -v go; type -a go
go env GOVERSION GOROOT GOTOOLCHAIN GOENV
grep -E '^(go|toolchain)[[:space:]]' go.mod
```

Healthy output resembles:

```text
go version go1.27.2 linux/amd64
/usr/local/go/bin/go  GOVERSION=go1.27.2  GOROOT=/usr/local/go  GOTOOLCHAIN=auto  GOENV=/home/<user>/.config/go/env
```

`type -a go` must list the intended install first; `/usr/bin/go` or `~/go/bin/go` ahead of `/usr/local/go/bin/go` means PATH shadowing. Decision:

- `go: command not found` or wrong binary first: fix install and PATH below.
- `go.mod requires go >= ...` or `toolchain not available`: see `GOTOOLCHAIN` and directives.
- Toolchain download errors: fix `GOPROXY`/network first (see [environment and proxy](./go-env-paths-and-proxy.md)).
- `GOROOT` missing or stale: remove the stale override.

## Stop the bleeding

Pin toolchain behavior for the current shell and restore a sane PATH:

```bash
export GOTOOLCHAIN=local             # installed toolchain only
# or: export GOTOOLCHAIN=go1.27.2   # exact version, may download via GOPROXY
export PATH=/usr/local/go/bin:$PATH && hash -r
```

If a bad `go env -w` setting breaks every command, back up the user config before undoing one key:

```bash
cp "$(go env GOENV)" "$(go env GOENV).bak.$(date +%Y%m%d%H%M%S)"
go env -u GOTOOLCHAIN
```

**DANGER**: Do not delete `/usr/local/go` before the replacement archive is downloaded and its SHA-256 matches <https://go.dev/dl/>. Rename the old directory instead of deleting it.

## Root cause and investigation

**1. PATH shadowing or stale GOROOT.** Check which binary wins and whether an exported root overrides it:

```bash
type -a go; readlink -f "$(command -v go)"; go env GOROOT; env | grep '^GOROOT='
```

Expected: one binary at `/usr/local/go/bin/go` and `GOROOT=/usr/local/go`. A stale exported `GOROOT` (for example `/usr/lib/go-1.22`) makes the new binary read the wrong standard library, producing `go: cannot find GOROOT directory` or odd stdlib errors. Search startup files with `grep -RIn 'GOROOT' ~/.bashrc ~/.profile ~/.zshrc 2>/dev/null`, then `unset GOROOT` and remove the export.

**2. `go` and `toolchain` directives versus `GOTOOLCHAIN`.** The `go` line in `go.mod` is the minimum language/build version; the optional `toolchain` line names a preferred toolchain. With `GOTOOLCHAIN=auto` (default), Go selects a newer toolchain when required and downloads it through `GOPROXY`. With `GOTOOLCHAIN=local`, Go never switches and fails when the installed version is too old. Verify:

```bash
go env GOTOOLCHAIN; grep -E '^(go|toolchain)[[:space:]]' go.mod
```

A plain `GOTOOLCHAIN=go1.27.2` forces that version and fails if unavailable; `go1.27.2+auto` uses it when sufficient and permits a newer one.

**3. Toolchain download blocked by network or proxy.** A message like `go: downloading go1.27.2` followed by a timeout, `410 Gone`, or a checksum error means auto-selection cannot fetch or verify the toolchain module:

```bash
go env GOPROXY GOSUMDB; GOPROXY=https://proxy.golang.org,direct GOTOOLCHAIN=auto go version
```

If the official proxy is unreachable, configure a trusted proxy or install the official tarball below.

**4. Corrupt or unverified tarball.** Compare the archive hash with the published checksum and confirm its layout:

```bash
sha256sum /tmp/go1.27.2.linux-amd64.tar.gz; tar -tzf /tmp/go1.27.2.linux-amd64.tar.gz | head -n 5
```

The hash must match <https://go.dev/dl/> exactly; the listing should begin with `go/VERSION` and `go/bin/`.

## Solutions

### Safe default

Install the official tarball while keeping the previous installation as a backup:

```bash
cd /tmp && curl -fLO https://go.dev/dl/go1.27.2.linux-amd64.tar.gz
sha256sum go1.27.2.linux-amd64.tar.gz   # compare with https://go.dev/dl/
if [ -d /usr/local/go ]; then sudo mv /usr/local/go "/usr/local/go.bak-$(date +%Y%m%d)"; fi
sudo tar -C /usr/local -xzf /tmp/go1.27.2.linux-amd64.tar.gz
export PATH=/usr/local/go/bin:$PATH && hash -r && go version
```

Expected: `go version go1.27.2 linux/amd64`. Persist PATH once and re-enable default toolchain selection:

```bash
grep -qxF 'export PATH=/usr/local/go/bin:$PATH' "$HOME/.profile" || echo 'export PATH=/usr/local/go/bin:$PATH' >> "$HOME/.profile"
go env -u GOTOOLCHAIN; go env GOTOOLCHAIN   # expected: auto
```

Set or raise the module's version explicitly:

```bash
go get go@1.27.2 && go mod tidy && go get toolchain@go1.27.2
go mod edit -toolchain=go1.27.2    # explicit edit if needed
```

For side-by-side official versions without touching `/usr/local/go`:

```bash
go install golang.org/dl/go1.27.2@latest && "$(go env GOPATH)/bin/go1.27.2" download
"$(go env GOPATH)/bin/go1.27.2" version   # -> go version go1.27.2 linux/amd64
```

The side-by-side toolchain lives under `~/sdk/go1.27.2`.

### Alternatives and trade-offs

- **OS package manager** (`apt`, `dnf`, `apk`, Homebrew): easy system integration, but often lags patch releases and installs `/usr/bin/go`, which may shadow the tarball. Use only if an older release is acceptable.
- **`golang.org/dl` side-by-side**: best for testing a release or matching a teammate; needs network once, disk under `~/sdk`, and `$(go env GOPATH)/bin` in PATH.
- **`GOTOOLCHAIN=auto` vs pinned**: auto is convenient but downloads toolchains during builds, so CI needs proxy access and caching; `local` with a preinstalled version or a pinned `go1.27.2`/`go1.27.2+auto` is reproducible, and a plain pin fails without network.
- **Containers or version managers**: pin `golang:1.27.2` or commit the version in repo config; trade-off is a separate upgrade cadence and larger images.

## Verify the fix
```bash
command -v go && go version
go env GOVERSION GOROOT GOTOOLCHAIN
go build ./... && go test ./...
```

Passing: `command -v go` prints `/usr/local/go/bin/go`; `go version` and `GOVERSION` agree; `GOROOT` is `/usr/local/go`; build and tests exit `0`; a fresh login shell still shows the new version. Inside a module, `go version` should print the selected toolchain.

## Rollback and aftercare

```bash
ls -ld /usr/local/go "/usr/local/go.bak-YYYYMMDD"
# DANGER: removes the new toolchain; confirm the backup exists first.
sudo rm -rf /usr/local/go && sudo mv "/usr/local/go.bak-YYYYMMDD" /usr/local/go
export PATH=/usr/local/go/bin:$PATH && hash -r && go version; go env -u GOTOOLCHAIN
```

After verification, remove the backup and archive: **DANGER** `sudo rm -rf "/usr/local/go.bak-YYYYMMDD"`; `rm -f /tmp/go1.27.2.linux-amd64.tar.gz`. Commit `go.mod` version changes separately, update CI pins and container images, and apply Go security patch releases promptly.

## Common mistakes

- Extracting over `/usr/local/go` without moving the old directory first, or deleting it before testing the new install.
- Exporting `GOROOT` globally; the `go` binary already knows its root.
- Running `sudo go build`/`go install`; root-owned `GOPATH`/`GOCACHE` files follow.
- Leaving `GOTOOLCHAIN=local` in `GOENV`, or raising `go` without CI toolchain access.
- Skipping SHA-256 verification of the archive.

## Official documentation

- [Downloads — The Go Programming Language](https://go.dev/dl/) — official archives, SHA-256 checksums, and release notes.
- [Go toolchain management](https://go.dev/doc/toolchain) — `GOTOOLCHAIN`, `go`/`toolchain` directives, and automatic selection.
- [Download and install](https://go.dev/doc/install) — official installation steps and PATH guidance.

## Related pages

- [Go environment, caches, proxy, and checksum database](./go-env-paths-and-proxy.md)
- [Private modules and authentication](./private-modules-and-auth.md)
- [Modules: tidy, vendor, workspaces, and version selection](./modules-tidy-vendor-workspaces.md)
- [Build, test, vet, race, and CI caching](./build-test-vet-race-ci.md)
- [Cross-compilation, cgo, benchmarks, pprof, and trace](./cross-compile-cgo-and-performance.md)

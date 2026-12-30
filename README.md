# tnt (Go)

Go rewrite of the TNT coding agent: engine, tools, providers, CLI and TUI.
The TypeScript reference lives in `../tnt-ts` (snapshot of TNT main at
`a6f4aec4e9`); the VS Code extension is not part of this repository.

The rewrite is migrated file by file in 20 batches — see
[MIGRATION.md](MIGRATION.md) and the machine-readable inventory
[`migration/batches.json`](migration/batches.json).

## Status

Baseline only: module layout, CLI entry (`--help`, `--version`), Makefile,
Go CI (Ubuntu + Windows), migration rules and the 20-batch inventory.
All 20 batches are `pending`; interactive/headless modes and the engine land
as batches 01–20 are ported.

## Requirements

- Go 1.26+ (see `go.mod`)

## Commands

```sh
make build            # bin/tnt (version via VERSION=...)
make run ARGS="--help"
make test             # go test ./...
make vet              # go vet ./...
make lint             # vet + gofmt check
make fmt              # gofmt -w .
make clean
```

Without make:

```sh
go run ./cmd/tnt --help
go run ./cmd/tnt --version
go test ./...
```

## Layout

```
cmd/tnt/            CLI entry point
internal/cli/       CLI shell (mirrors extensions/cli/src)
internal/core/      engine and shared packages (mirrors core/)
internal/packages/  ported packages (mirrors packages/)
internal/version/   version string (ldflags override)
migration/          batches.json — file-level TS -> Go migration inventory
```

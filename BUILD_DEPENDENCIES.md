# Build Dependencies & Secrets

What the CI and the release paths need to run, and what is optional. Everything
here is read from `.github/workflows/` and the packages' own scripts, so a row
that no longer matches a workflow is a bug in this file.

The CLI ships through GitHub Release assets, not a registry:
`Release the CLI for every desktop OS` assembles one tarball per platform because
the bundled `sqlite3` binding is native.

## Current state

`gh secret list --repo linanwanttodo/TNT` returns nothing today. Every path that
wants a credential is therefore inert rather than failing:

- `CLI PR Checks > smoke-api` runs on same-repo PRs and on pushes to `main` when
  `ANTHROPIC_API_KEY` exists; a `smoke-key` gate job reports the absence and the
  aggregate job lists the resulting skip under `allowed-skips`. The smoke suites
  themselves also `skipIf` the key is missing, so a green job never claims a run
  that did not happen.
- Core's provider tests are skipped when no key exists
  (`IGNORE_API_KEY_TESTS`, set by `.github/actions/check-llm-changes` from the
  changed files and from `TNT_HAS_PROVIDER_KEYS`).

## Gates

| Workflow                     | Trigger                              | Needs                                                                                             |
| ---------------------------- | ------------------------------------ | ------------------------------------------------------------------------------------------------- |
| `engine-checks.yml`          | `pull_request` and `push` to `main`  | none - prettier, `core/`, and the npm packages (not the CLI)                                      |
| `cli-pr-checks.yml`          | `pull_request` and `push` to `main`  | `OPENAI_API_KEY`, `ANTHROPIC_API_KEY` for the `smoke-api` job only                                |
| `stale-issue-helper.yaml`    | daily schedule                       | none                                                                                              |
| `delete-stale-branches.yaml` | weekday schedule, manual             | `GITHUB_TOKEN` with `contents: write` - it deletes old branches                                   |
| `docs-gh-pages.yml`          | push to `main` touching docs, manual | Pages enabled with "GitHub Actions" as the source                                                 |
| `docs-pr-checks.yml`         | `pull_request` touching docs         | none - type-checks and builds the docs site without publishing                                    |
| `agent-eval-nightly.yml`     | daily schedule, manual               | none - builds the CLI, runs the agent baseline and compares it with the recorded runtime baseline |

Both gates ignore documentation-only commits (`paths-ignore`), and both fire on a
direct push to `main`: work lands that way here, and a gate that listens only to
`pull_request` never sees it.

Every job declares `timeout-minutes`. A hung install or a test process that never
exits would otherwise bill the six-hour default.

## Release paths

| Workflow             | Trigger | Needs                                                                               |
| -------------------- | ------- | ----------------------------------------------------------------------------------- |
| `cli-release.yml`    | manual  | none beyond `GITHUB_TOKEN`; the version must match `extensions/cli/package.json`    |
| `vscode-release.yml` | manual  | none beyond `GITHUB_TOKEN`; the version must match `extensions/vscode/package.json` |

The CLI and the VS Code extension are the two releases. The workspace packages
the CLI imports - `@tnt/config-yaml`, `@tnt/fetch`, `@tnt/llm-info`,
`@tnt/openai-adapters` - are consumed as `file:` dependencies
(`extensions/cli/package.json`), so their four npm publish chains and the
reusable release workflow they forwarded to were deleted: nothing in this
product reads the published versions, and the chains only kept a
`SEMANTIC_RELEASE_*` secret pair alive for a build nobody consumes.

## Secrets

| Secret                                                                                                                                                                                                                       | Purpose                                                  | Read by                                                                                    |
| ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------- | ------------------------------------------------------------------------------------------ |
| `GITHUB_TOKEN`                                                                                                                                                                                                               | Default per-run token                                    | `delete-stale-branches.yaml`, `docs-gh-pages.yml`, `cli-release.yml`, `vscode-release.yml` |
| `OPENAI_API_KEY`                                                                                                                                                                                                             | Provider tests in `core/` and the adapters               | `engine-checks.yml`                                                                        |
| `ANTHROPIC_API_KEY`                                                                                                                                                                                                          | Anthropic tests, and the CLI `smoke-api` job             | `engine-checks.yml`, `cli-pr-checks.yml`                                                   |
| `GEMINI_API_KEY`, `MISTRAL_API_KEY`, `VOYAGE_API_KEY`, `RELACE_API_KEY`, `INCEPTION_API_KEY`, `AZURE_OPENAI_API_KEY`, `AZURE_OPENAI_GPT41_API_KEY`, `AZURE_FOUNDRY_CODESTRAL_API_KEY`, `AZURE_FOUNDRY_MISTRAL_SMALL_API_KEY` | Provider-specific tests that skip when the key is absent | `engine-checks.yml`                                                                        |

## Local environment

`extensions/cli` reads its configuration from the TNT global directory, `~/.tnt`
by default (`TNT_GLOBAL_DIR`, with `TNT_GLOBAL_DIR` accepted as the older
name). The env example files are at:

- `extensions/cli/.env.example`
- `packages/sdk/typescript/.env.example`

## Adding a runner dependency

`Search` and `Glob` register only when `rg` answers on `PATH`, so a machine
without ripgrep runs a different tool catalog than a machine with it - which is
why the CLI test job installs it rather than skipping those tools. Anything else
the tests shell out to belongs in the same place.

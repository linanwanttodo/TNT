# Permissions

Tool policies apply in one of six modes: `default`, `acceptEdits`, `plan`, `auto`,
`bypassPermissions` and `dontAsk`.

Every tool call is matched against an ordered policy list. A policy carries one of three
permissions:

- `allow` - the call runs without asking.
- `ask` - the call is shown to the user, who accepts or rejects it.
- `exclude` - the tool is mapped to core's `disabled` policy, so it is not offered.

## Rule precedence

In `default` mode the sources are applied in this order, earlier entries winning per
tool:

1. Command-line flags (`--allow`, `--ask`, `--exclude`)
2. `~/.tnt/settings.json` `permissions` (legacy `permissions.yaml` is read once)
3. Default policies from `getDefaultToolPolicies()` in
   [`core/permissions/defaultPolicies.ts`](../../../core/permissions/defaultPolicies.ts)

`config.yaml` has no permissions section: permissions live in `settings.json`.

Project-level settings, hooks and MCP files are ignored until you trust their
current contents with `--trust-project` (or `TNT_TRUST_PROJECT=1`); the grant is
recorded per real path and revoked when any of those files change.

`acceptEdits`, `plan`, `bypassPermissions` and `dontAsk` do not consult this list.
Each replaces it with its own policy table; `default` and `auto` keep the user's
rules. See [modes.md](./modes.md).

## Tool matching

Policies match tool names, and the first matching policy wins:

- `Read` matches the `Read` tool exactly.
- `mcp__github__*` and `external_?` match names with wildcards.
- `*` matches every tool and is used as the fallback.
- `Bash(git status*)` matches `Bash` calls whose `command` argument matches the glob.
  Command matching exists only for `Bash`; a pattern with parentheses on any other tool
  is matched against the tool name and will not match a bare name like `Read`.

When several command-line flags match one tool, `--exclude` is pushed before `--ask`
before `--allow`, so the most restrictive flag wins.

### Typed rules

Three prefixes name the argument instead of the tool, so one line answers for every
tool that takes it. They work in `settings.json`, `permissions.yaml`,
`--allow`/`--ask`/`--exclude`, and keep `Tool(arg)` unchanged:

- `command:<glob>` — `Bash` calls whose command matches. Allow rules use the same
  segment shape as `Bash(...)` (`command:git *` allows `git status` but not a chained
  command or redirection); restrictive rules fire when any segment matches.
- `path:<glob>` — file tools (`Read`, `Write`, `Edit`, `MultiEdit`, `ApplyPatch`,
  `Delete`, `NotebookEdit`, ...) whose path matches the resolved location, including
  `..` and symlink checks. An allow rule must cover every path a patch names; a
  restrictive rule fires when any path matches.
- `domain:<glob>` — `Fetch` by URL host (case-insensitive) and `WebSearch` by its
  `domains` entries. An allow rule requires every requested domain to match; a
  restrictive rule fires when any does.

A typed rule whose argument is absent does not match, so `path:` does not answer a
tool-listing probe that carries no path.

## Audit trail

Every human decision on an `ask` is appended to
`<global-dir>/audit/permissions.jsonl` as one JSON object per line: timestamp,
session id, tool name, `approved` / `denied` / `timed_out`, `source` (`manual`,
`auto`, `policy` or `hook`), whether the answer was kept for the session, the
permission mode and reason when one applies, and the call (capped at 4,000
characters). Automatic decisions are recorded too: auto-mode classifier allows
and denials, policy exclusions, stale-policy refusals, headless ask refusals
and hook denials carry the mode they ran under. A failed append is logged and
ignored: the audit is evidence, not a second permission system.

```bash
tnt audit                  # newest decisions, all sessions
tnt audit --session        # only the current session
tnt audit --session <id> --limit 20 --json
tnt audit --since 2026-12-22T00:00:00Z --until 2026-12-23T00:00:00Z
```

The table shows timestamp, decision, tool, session, source (defaulting to
`manual` for older entries without a source field) and call; `--json` returns
the stored entries unchanged. `--since` and `--until` accept any date/time
string that `Date.parse` understands and include both endpoints.

The file is append-only; `tnt audit` never rewrites it.

## Command-line flags

Each of `--allow`, `--ask`, and `--exclude` takes one tool matching pattern per
occurrence. Any mode other than `default` refuses them at startup
(`PERMISSION_FLAGS_IGNORED_BY_MODE`), because those modes build their policies from the
mode alone; `--allow "*"` is the escape hatch for headless automation that wants
everything.

```bash
# Allow Read, ask before Write, disable Bash
tnt --allow Read --ask Write --exclude Bash

# Plan mode: documentation writes only, non-writing commands only
tnt --readonly "Help me understand this codebase"
```

## `~/.tnt/permissions.yaml` (personal settings)

A personal file holds the same three lists:

```yaml title="~/.tnt/permissions.yaml"
allow:
  - Read

ask:
  - Write

exclude:
  - Bash
```

The file is created on the first start. The TUI writes to it when the user accepts a
decision with the "always" option, so users normally change it through the TUI rather
than by hand. Entries are matched in `exclude` → `ask` → `allow` order, one tool per
entry.

## Headless mode permissions

Headless runs cannot answer an `ask`. The default table is the same ask baseline used in
the TUI, so write tools, `Bash`, and the wildcard fallback are `ask`; the request builder
excludes `ask` tools in a headless run, which means `-p` does not even offer them to the
model. Opt a tool back in explicitly:

```bash
# Allow file edits but keep shell commands unavailable
tnt -p --allow Write --allow Edit "Rename the helper module"

# Automation escape hatch: every tool, including Bash
tnt -p --allow "*" "Run the test suite and fix what fails"
```

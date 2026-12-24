# Modes

A mode decides where tool policies come from. The values match Claude Code:
`default`, `acceptEdits`, `plan`, `auto`, `bypassPermissions`, `dontAsk`.

## `default` (Manual)

The configuration layers apply in this order:

1. Command-line overrides (`--allow`, `--ask`, `--exclude`)
2. `~/.tnt/permissions.yaml`
3. Default tool policies

Reads and searches are allowed; write tools ask before running. Bash commands that the
classifier proves non-writing (for example `git status` or `ls`) run from the
`readOnlyAllow` policy, and every other command asks. Headless runs drop ask tools and
refuse a call that reaches approval.

## `acceptEdits`

`ACCEPT_EDITS_MODE_POLICIES` lets the four write tools run inside the workspace without
asking (`workspaceOnly` still escalates a write outside it). Reads are allowed, Bash
keeps the default read-only-allowed / otherwise-ask rule, and MCP and plugin tools
still ask.

## `plan`

The policy list is `PLAN_MODE_POLICIES`; the configuration file and the command-line
overrides are not consulted. The four write tools are `exclude`d, reads stay open, and
Bash is allowed only for commands the classifier proves non-writing. MCP and plugin
tools fall through to an `ask`: the TUI asks, while a headless run drops them and
refuses a call that reaches approval.

The composer's top border is labelled `[Plan]` in blue.

## `auto`

The user's rules still apply; what would otherwise open a prompt is decided by
`core/permissions/autoMode.ts` instead of the human, in this order:

1. read-only and metadata tools in `AUTO_SAFE_TOOLS` run without a classifier
   call;
2. a call `acceptEdits` would allow (an edit inside the workspace) runs
   without one;
3. the classifier (`classifyAutoAction`) sees the recent transcript and the
   proposed call and answers allow or block, block denying the call with its
   reason;
4. after `AUTO_DENIAL_LIMITS` (3 consecutive or 20 total blocks) the next ask
   goes back to the human; any allowed call resets the consecutive count.

A failed or unparseable classifier never counts as consent: an interactive run
prompts, and a headless run refuses. The legacy `--mode auto` still maps to
`bypassPermissions`.

## `bypassPermissions`

`BYPASS_PERMISSIONS_POLICIES` allows every tool. `--permission-mode bypassPermissions`
requires `--dangerously-skip-permissions`, and `TNT_PERMISSION_MODE=bypassPermissions`
counts as the explicit setting; the legacy `--auto` alias also selects it. It is never
part of the Shift+Tab cycle. The composer labels it `[Bypass permissions]` in red.

## `dontAsk`

`DONT_ASK_MODE_POLICIES` is the `default` table with every ask replaced by `exclude`:
the tool is not offered and a call is refused, because there is nobody to prompt. It is
the headless and serve semantics and is not part of the Shift+Tab cycle.

Entry to `plan` and `bypassPermissions` is refused when `--allow`, `--ask` or
`--exclude` is also present (`PERMISSION_FLAGS_IGNORED_BY_MODE`): those modes
build their policies from the mode alone.

## Aliases

- `--mode agent` maps to `default`
- `--readonly` maps to `plan`
- `--auto` maps to `bypassPermissions`

All three print a deprecation warning. A new TUI session starts in `auto`
unless another mode is selected explicitly. `TNT_PERMISSION_MODE` and
`CLAUDE_CODE_PERMISSION_MODE` accept the same six values when no flag selects a mode;
the TNT variable wins.

## Startup default from settings.json

`defaultMode` in `settings.json` selects the startup mode when no flag, legacy
alias or environment variable names one. The precedence is
`--permission-mode` and the legacy flags, then the environment variables, then
the settings key. With no explicit setting, TUI and CLI sessions start in
`auto`. A value that is not one of the six modes is
refused at startup with a reason. A persisted
`bypassPermissions` counts as the explicit setting, so it does not need
`--dangerously-skip-permissions`. The key applies to headless and serve runs
the same way.

## Switching

Shift+Tab cycles `Manual → Accept edits → Plan → Auto → Bypass permissions →
Manual` (`src/ui/UserInput.tsx`). `dontAsk` is headless and serve semantics and
never reaches the TUI. The workspace name stays visible in the status bar in every mode; the
mode itself is shown on the composer border, each mode in its own colour.

## ACP

An ACP client sees the same five modes through `session/set_mode` and
`current_mode_update`; `dontAsk` is not offered. The worker starts in
`defaultMode` from `settings.json`, or `auto` when none is set. A mode change
applies to that worker only, so two sessions can run in different modes.

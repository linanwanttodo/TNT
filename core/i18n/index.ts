/**
 * UI strings for the CLI, with a locale the user can switch at runtime.
 *
 * Keys are dotted and grouped by the surface that uses them. A missing key
 * falls back to English rather than printing the key, so a partially
 * translated locale still renders readable text.
 */

import * as fs from "fs";
import * as path from "path";

import { writeFileAtomically } from "../util/atomicWrite.js";
import { env } from "../util/env.js";

export type Locale = "en" | "zh-CN";

export const LOCALES: Locale[] = ["en", "zh-CN"];

export const LOCALE_LABELS: Record<Locale, string> = {
  en: "English",
  "zh-CN": "简体中文",
};

const en = {
  "cli.invalidRemoteUrl": "Invalid remote URL: {message}",
  "cli.modelFlagRemoved":
    "Error: --model no longer loads models from the hub; add models to the assistant configuration file",
  "cli.mcpFlagRemoved":
    "Error: --mcp no longer loads servers from the hub; add MCP servers to the assistant configuration file",
  "cli.requestTimeoutRequiresPrint":
    "Error: --request-timeout only works with -p/--print",
  "cli.permissionFlagsWithMode":
    "Error: {flags} cannot be combined with {mode} mode, which applies its own tool policy",
  "lsp.noInitializeResponse": "language server did not answer initialize",
  "subagent.depthOverflow":
    "Delegation depth overflowed: parent was at {depth}.",
  "subagent.modelUnavailable": "Model or LLM API not available",
  "power.lowBatteryWarning":
    "Battery low ({percent}%): concurrency is limited and heavy tasks are paused. Plug in to restore normal limits.",
  "power.criticalBatteryWarning":
    "Battery critical ({percent}%): autonomous goals are paused and concurrency is limited. Plug in now.",
  "stream.contextLengthExceededAfterCompactions":
    "Context length exceeded after {count} compactions: {reason}",
  "stream.providerRefusedRequest": "the provider refused the request",
  "plugins.dependencyNotAllowed":
    "{id} depends on {reference}, but {marketplace} does not allow dependencies on {target}",
  "plugins.unrecognizedMarketplaceSource":
    "Unrecognized marketplace source: {value}. Use one of {kinds}, or owner/repo.",
  "services.llmInitWithSource": "Failed to initialize LLM with {source} model",
  "services.modelServiceNotInitialized":
    "ModelService not initialized - assistant data missing",
  "services.invalidModelIndex":
    "Invalid model index: {index}. Available models: 0-{max}",
  "services.llmInitSelected": "Failed to initialize LLM with selected model",
  "services.noModelHeadless":
    "No model specified in headless mode; configure one in config.yaml",
  "services.noConfigPathForReload":
    "No configuration path available for reload",
  "services.agentNotMarkdown":
    "Failed to load agent from {path}. Not a markdown file",
  "services.agentLoadFailed": "Failed to load agent from {path}: {message}",
  "services.serveUnauthorized": "A valid serve token is required.",
  "services.updateVersionUnavailable": "No target version for the update",
  "services.updateVersionInvalid":
    "Invalid release version for the installer: {version}",
  "services.noChatModelAtIndex":
    "No chat model at index {index} ({count} available)",
  "services.modelConfig.nameRequired": "name is required",
  "services.modelConfig.modelRequired": "model is required",
  "services.modelConfig.providerRequired": "provider is required",
  "services.modelConfig.apiKeyString": "apiKey must be a string",
  "services.modelConfig.apiBaseInvalid": "apiBase must be a valid URL",
  "services.modelConfig.rolesInvalid": "roles must be a subset of: {roles}",
  "services.modelConfig.contextLengthInvalid":
    "contextLength must be a positive integer",
  "services.modelConfig.useResponsesApiBoolean":
    "useResponsesApi must be a boolean",
  "services.modelConfig.nameExists": 'a model named "{name}" already exists',
  "services.modelConfig.noModelNamed": 'no model named "{name}" in {path}',
  "services.modelConfig.noConfigFile": "no config file at {path}",
  "services.modelConfig.parseFailed":
    "config.yaml could not be parsed: {reason}",
  "services.modelConfig.providerUnsupported":
    'provider "{provider}" is not supported',
  "services.noWorktreeAt": "No worktree at {path}",
  "cmd.loop":
    "Schedule a recurring agent run: /loop every 20 minutes <prompt>, /loop 0 9 * * * <prompt>, /loop, /loop off",
  "cmd.ide":
    "JetBrains IDE integration: /ide (status), /ide connect jetbrains (bridge the built-in MCP Server), /ide tools <server>, /ide diagnostics <file>",
  "ide.statusHeader": "IDE integration:",
  "ide.terminalUnknown": "No IDE terminal detected (plain shell).",
  "ide.jetbrainsMcp": "JetBrains MCP Server:",
  "ide.channelDown":
    "not reachable (check that your JetBrains IDE is running and its built-in MCP Server is enabled)",
  "ide.jetbrainsPluginHint":
    "Enable the built-in MCP Server in your JetBrains IDE, then run /ide again. This applies to IntelliJ IDEA, WebStorm, PyCharm and other JetBrains IDEs.",
  "ide.lspChannel": "LSP (static errors):",
  "ide.serversRunning": "{count} language server(s) running",
  "ide.lspNone": "no language servers (declared by plugins)",
  "ide.dynamicHint":
    "Dynamic errors: run the app or tests through Bash and background jobs (/jobs); the transcript captures stderr for the agent.",
  "ide.vscodeNote":
    "VS Code live diagnostics need an extension-side API; none is open to a terminal process today — the JetBrains MCP bridge and the LSP stack are the working channels.",
  "ide.unknownConnectTarget":
    "Unknown connect target: {target}. Try: jetbrains",
  "ide.unknownSubcommand":
    "Unknown /ide subcommand: {sub}. Try /ide, /ide connect jetbrains, /ide tools <server>, /ide diagnostics <file>",
  "ide.mcpUnavailable": "The MCP service is not initialized in this session.",
  "ide.connected": "Connected:",
  "ide.toolsHint": "{count} tool(s) exposed by the IDE:",
  "ide.toolsErrorsNote":
    "★ tools report IDE inspections/errors — ask the agent to call them for real-time static errors.",
  "ide.connectFailed":
    "Could not connect to {url}. Is the IDE running with its MCP Server plugin enabled?",
  "ide.serverNotConnected":
    'Server "{server}" is not connected. Connect it first.',
  "ide.serverNoTools": 'Server "{server}" is connected but exposes no tools.',
  "ide.toolsHeader": 'Tools on "{server}":',
  "automations.titleRequired": "A title is required",
  "automations.promptRequired": "A prompt is required",
  "automations.invalidCron": "Invalid cron expression: {expr}",
  "automations.invalidInterval":
    "The interval must be a whole number between 1 and 1000",
  "automations.invalidDelay": "The delay must be a positive number of minutes",
  "automations.invalidOnce": "The one-shot time must be in the future",
  "automations.noSchedule": "Provide a schedule: cron, an interval, or a delay",
  "automations.notFound": "No automation with id {id}",
  "automations.disabledAll": "Disabled {count} automation(s)",
  "automations.disabledOne": "Disabled {id}",
  "automations.missingPrompt": "Add the prompt: /loop <schedule> <prompt>",
  "automations.invalidEvery": "The interval must be at least 1",
  "automations.invalidSchedule":
    "Unrecognized schedule: {spec}. Try every 20 minutes, a five-field cron expression, or a plain number of minutes.",
  "automations.created":
    "Scheduled. The run lands in this session at every occurrence.",
  "automations.nextUnknown": "next occurrence unknown",
  "automations.listEmpty":
    "No scheduled runs. Create one with /loop every 20 minutes <prompt>.",
  "automations.listTitle": "Scheduled runs:",
  "automations.paused": "paused",
  "automations.retrying": "retrying (attempt {attempt}) at {at}",
  "automations.stopHint":
    "Stopping the current turn does not stop these schedules. Use /loop off <id> to stop one.",
  "services.cannotEnterWorktree": "Cannot enter {path}: {message}",
  "services.pluginNotInstalled": "Plugin not installed: {name}",
  "plugins.manifestNotObject": "Marketplace manifest must be an object",
  "plugins.manifestNoName": "Marketplace manifest has no name",
  "plugins.manifestImpersonates":
    "Marketplace name impersonates an official catalogue: {name}",
  "plugins.manifestNameMismatch":
    "Marketplace declares {name} but was added as {expected}",
  "plugins.manifestNoOwner": "Marketplace manifest has no owner",
  "plugins.manifestPluginsNotList": "Marketplace plugins must be a list",
  "plugins.manifestEntryNotObject": "Marketplace plugin entry is not an object",
  "plugins.manifestEntryNeedsNameAndSource":
    "Marketplace plugin needs both a name and a source",
  "plugins.manifestNotFound": "Marketplace manifest not found at {path}",
  "plugins.manifestOfficialOnly":
    "Marketplace {name} may only be served from the official organization",
  "ui.imageTooLarge":
    "Image size {size}MB exceeds maximum allowed size of {max}MB",
  "ui.tooManyImages": "Cannot add more than {count} images",
  "ui.imageMemoryLimit":
    "Adding image would exceed total memory limit. Current usage: {current}MB, Maximum: {max}MB",
  "tools.patchOutsideWorkspace":
    "ApplyPatch writes inside the workspace only; '{path}' is outside it.",
  "tools.couldNotReadPatch": "Could not read the patch: {message}",
  "tools.authRequired": "Error: Authentication required",
  "tools.reportFailureStatus": "Error reporting failure: {status} {detail}",
  "tools.reportFailure": "Error reporting failure: {message}",
  "tools.setStatusFailedStatus": "Error setting status: {status} {detail}",
  "tools.setStatusFailed": "Error setting status: {message}",
  "tools.modelServiceUninitialized": "Model service is not initialized",
  "tools.filepathMustBeString": "Filepath must be a string",
  "tools.contentMustBeString": "New file content must be a string",
  "tools.editRebaseUnavailable":
    "The file changed while this edit was awaiting approval and the original replacement is unavailable. Read it again before editing.",
  "tools.editRebaseFailed":
    "The file changed while this edit was awaiting approval and the approved replacement could not be replayed. {reason}\nCurrent context:\n{context}\nRead the current context above and send a fresh edit.",
  "tools.editReapplied":
    "Reapplied the approved edit to the current file contents. External changes were preserved.",
  "tools.writeChangedSinceSeen":
    "{path} changed since you read it. The current content follows; resend the full file with these changes included instead of issuing another Read.\n{content}",
  "tools.patchRebaseFailed":
    "The file changed before this patch could run and the hunk no longer applies. {reason}\nCurrent context:\n{context}\nSend a fresh patch against this content.",
  "tools.commandArgRequired":
    "command arg is required and must be a non-empty string",
  "plugins.unsafeMarketplaceName": "Unsafe marketplace name: {name}",
  "plugins.pathOutsideCache":
    "Refusing to touch a path outside the marketplace cache: {path}",
  "plugins.corruptedRegistry":
    "Corrupted marketplace registry {file}: {message}",
  "plugins.installLocationAbsolute": "installLocation must be absolute: {path}",
  "plugins.notAPluginId": "Not a plugin id: {id}",
  "plugins.couldNotFetch": "Could not fetch marketplace: {reason}",
  "plugins.noAttemptMade": "no attempt made",
  "plugins.npmPackFailed": "npm pack failed for {pkg}: {reason}",
  "plugins.npmPackNoArchive": "npm pack produced no archive for {pkg}",
  "plugins.couldNotUnpack": "Could not unpack {archive}: {reason}",
  "plugins.gitMissingGithub":
    "git is not installed, so a github marketplace cannot be fetched",
  "plugins.gitMissingGit":
    "git is not installed, so a git marketplace cannot be fetched",
  "plugins.noMarketplace": "No marketplace named {name}",
  "plugins.marketplaceNotFetched":
    "Marketplace {name} is not fetched; re-add it to refresh",
  "plugins.marketplaceHasNoPlugin":
    "Marketplace {marketplace} has no plugin named {plugin}",
  "plugins.sourceMissing":
    "Plugin source {source} is missing from marketplace {marketplace}",
  "plugins.needsGit": "Plugin {id} needs git to be installed and on PATH",
  "plugins.subdirMissing":
    "Plugin {id} declares the subdirectory {path}, which the repository does not contain",
  "plugins.unsupportedSource":
    "Unsupported plugin source {source}; supported forms are a relative path, github:<owner>/<repo>, git:<url>, url:<git-url> and npm:<package>",
  "plugins.unsupportedSourceType": "Unsupported plugin source type {type}",
  "plugins.npmNeedsPackage": "An npm plugin source needs a package",
  "plugins.githubNeedsRepo": "A github plugin source needs a repo",
  "plugins.urlNeedsUrl": "A url plugin source needs a url",
  "plugins.zipInvalid": "Invalid plugin ZIP: {reason}",
  "plugins.zipUnsafePath": "Unsafe archive path or file type: {path}",
  "plugins.zipNeedsHttps":
    "Plugin ZIP downloads require HTTPS without embedded credentials",
  "plugins.zipNeedsChecksum": "Plugin ZIP sources require a SHA-256 checksum",
  "plugins.zipChecksumMismatch": "Plugin ZIP SHA-256 checksum mismatch",
  "plugins.zipTooLarge": "Plugin ZIP exceeds the download or extraction limits",
  "plugins.zipEmpty": "Plugin ZIP response has no content",
  "plugins.zipManifestMismatch":
    "Plugin ZIP must contain a valid manifest for {name}",
  "plugins.gitSubdirNeedsUrlAndPath":
    "A git-subdir plugin source needs a url and a path",
  "plugins.pipUnsupported": "Python package plugins are not supported",
  "plugins.dependencyCycle": "Dependency cycle: {path}",
  "services.apiClientUnavailable": "API client not available",
  "services.configUnavailable": "Config not available",
  "services.configUnavailableForMcp": "Config not available for MCP service",
  "mcp.serversFailedToLoad": "MCP server(s) failed to load:\n{errors}",
  "mcp.serverNotConfigured": "Server {server} not found in configuration",
  "config.noModels": "No models found in the configured assistant",
  "config.noChatModels":
    "No models with the chat role found in the configured assistant",
  "config.llmInitFailed":
    "Failed to initialize LLM. Please check your configuration.",
  "config.hubRemoved":
    'Hub package loading has been removed. Cannot load "{slug}" from hub.',
  "config.ruleFileReadFailed": 'Failed to read rule file "{spec}": {message}',
  "cli.readonlyAutoConflict":
    "Cannot use both --readonly and --auto flags together",
  "config.failedToLoadConfig": "Failed to load config",
  "ui.ttyLess":
    'Cannot start TUI in TTY-less environment. No TTY available for interactive mode.\nFor non-interactive use, run with -p flag:\n  tnt -p "your prompt here"',
  "ui.rawModeRequired":
    'Terminal does not support raw mode required for interactive UI.\nUse -p flag for headless mode: tnt -p "your prompt"',
  "ui.remoteTtyLess":
    "Cannot start remote TUI in TTY-less environment. No TTY available for interactive mode.",
  "ui.jumpToLatest": "↓ Jump to latest message · Ctrl+End",
  "ui.remoteRawMode":
    "Terminal does not support raw mode required for interactive UI.",
  "auto.denied": "Auto mode blocked this action: {reason}",
  "auto.fallback":
    "Auto mode blocked too many actions in a row; this one needs your decision.",
  "auto.unavailable":
    "The auto mode classifier is unavailable; this one needs your decision.",
  "startup.trustTitle":
    "This project's configuration wants to apply its settings, hooks and MCP servers:",
  "startup.trustQuestion": "Trust this project's configuration? [y/N]",
  "startup.trustGranted": "Trusted this project's current configuration.",
  "tools.globNeedsPattern":
    "Glob needs a pattern: an empty pattern would list the whole tree.",
  "tools.globNeedsRipgrep":
    "Glob lists files with ripgrep (rg), which is not installed. Use List for one directory, or install rg.",
  "tools.unknownAgentTypeWithList":
    "Unknown agent type: {name}. Available agents: {agents}",
  "tools.unknownAgentType": "Unknown agent type: {name}",
  "workflow.invalidName":
    'Invalid workflow name "{name}": use letters, digits, ".", "_" or "-", starting with a letter or digit.',
  "workflow.metaNameMismatch":
    'Workflow meta.name "{metaName}" does not match the file name "{name}.ts"; rename one of them.',
  "workflow.noSessionModel":
    "No session model is configured for workflow agents.",
  "workflow.unknownAgentType":
    'Unknown workflow agentType "{name}". Available agents: {agents}.',
  "workflow.unknownModel":
    'Unknown workflow model "{name}": no configured model matches that name or id.',
  "workflow.noActiveSession":
    "No active session to dispatch workflow agents from.",
  "workflow.unsupportedIsolation":
    'Unsupported workflow isolation "{isolation}": only "worktree" is available.',
  "workflow.agentFailed": "Workflow agent failed.",
  "workflow.needsScript":
    "Workflow needs a script, or the name of a saved workflow.",
  "workflow.noSaved":
    'No saved workflow named "{name}" in .tnt/workflows or ~/.tnt/workflows.',
  "workflow.positiveNumber": "Workflow {field} must be a positive number.",
  "workflow.scriptChanged":
    "The saved workflow changed after it was approved; review the updated script and confirm again before running it.",
  "tools.noActiveParentSession": "No active parent session.",
  "tools.noActiveSession": "No active session found",
  "tools.summonTeamNoActiveTeam":
    "No roster could be chosen. Name one with the team argument, or activate one with /team <name>. Available rosters: {available}.",
  "tools.summonTeamUnknownTeam":
    'No roster named "{name}". Available rosters: {available}.',
  "tools.summonTeamNoLead":
    "Team {team} has no lead, so it cannot be summoned. Fix its roster so exactly one member has lead: true.",
  "tools.summonTeamUnresolvedLead":
    "Could not resolve the lead {name} for team {team}.",
  "tools.summonTeamFailed":
    "The {team} lead failed before reporting: {message}",
  "tools.summonTeamUnknownMode":
    'Unknown run mode "{mode}". Use auto, parallel or serial.',
  "tools.summonTeamUnknownMember":
    'Team member "{name}" is not a dispatchable member of team {team}. Members: {members}.',
  "tools.summonTeamNoMembers":
    "No members to run. Name at least one member of {team}, or leave members unset to run every non-lead member.",
  "tools.summonTeamTooManyMembers":
    "{count} members were requested, but a team run may dispatch at most {max}.",
  "tools.summonTeamWorkflowFailed":
    "The {team} team workflow run failed: {message}",
  "tools.summonTeamPlanTitle":
    "SummonTeam: {team} ({mode}) via a generated workflow script",
  "tools.summonTeamPlanLegacyTitle":
    "SummonTeam: {team} ({mode}) via legacy lead dispatch (TNT_TEAM_LEGACY=1)",
  "tools.summonTeamPlanMembers": "Members in scope: {members}",
  "tools.summonTeamPlanLead":
    "Lead {lead} plans (auto) and synthesizes the final report; member reports stay in the script.",
  "tools.summonTeamPlanLimits":
    "Concurrency: {concurrency}, max agents: {maxAgents}. Budget cap: {budget}.",
  "tools.summonTeamPlanNoBudget":
    "none set (TNT_TEAM_BUDGET_USD / TNT_TEAM_BUDGET_TOKENS set one; the agent-count cap still applies)",
  "tools.summonTeamPlanFrozen":
    "Members cannot message each other during the run; set TNT_TEAM_LEGACY=1 to restore lead-driven dispatch with member briefs.",
  "tools.assignTeamModelMemberRequired":
    "A team member name is required to assign a model.",
  "tools.assignTeamModelNoActiveTeam":
    "No team is active: activate a team before assigning a member model.",
  "tools.assignTeamModelUnknownMember":
    'Team member "{member}" is not in the active team "{team}". Members: {members}.',
  "tools.assignTeamModelModelRequired":
    "A model name is required to assign a model to {member}.",
  "tools.assignTeamModelUnknownModel":
    'Unknown model "{model}". Configured models: {models}.',
  "tools.assignTeamModelNoModels":
    'Unknown model "{model}". No models are configured.',
  "subagent.teamMemberTimeout":
    "Team member {name} timed out after {minutes} minutes.",
  "subagent.teammateIdleBlocked":
    "TeammateIdle blocked completion too many times.",
  "compaction.summaryEmpty": "Compaction summary is empty",
  "compaction.exceedsBudget":
    "Compaction request exceeds the available context budget",
  "compaction.noSummarizer":
    "Compaction has no summarizer: pass options.summarize to write the summary.",
  "config.failedToLoadConfigWithReason": "Failed to load config: {reason}",
  "config.failedToLoadConfigDetails": "Failed to load config:\\n{details}",
  "mcp.toolNotFoundOnServer": "Tool {name} not found on {server}",
  "mcp.toolNotFound": "Tool {name} not found",
  "composer.historySearchHint":
    'history search "{query}" · {current}/{total} · ctrl+f next · enter select · esc cancel',
  "composer.placeholder":
    "Ask anything, @ for context, / for slash commands, ! for shell mode",
  "composer.placeholderRemote":
    "Ask anything, / for slash commands, ! for shell mode",
  "composer.interruptHint": "esc to interrupt",
  "composer.voiceRecording":
    "● [{wave}] {time} recording · ctrl+space stop · esc cancel",
  "composer.voiceTranscribing": "transcribing voice…",
  "composer.queuedHint": "{count} queued · ctrl+x remove · ctrl+r edit",
  "selection.copiedLines": "copied {count} lines",
  "selection.copiedLine": "copied 1 line",
  "selection.copyEmpty": "nothing to copy",
  "selection.copyFile": "no clipboard here, wrote the selection to {path}",
  "selection.copyFailed": "copy failed",
  "selection.pasteEmpty": "clipboard is empty",
  "selection.pasteFailed": "paste failed",
  "selection.menuCopy": "Copy",
  "selection.menuPaste": "Paste",
  "selection.menuSelectAll": "Select all",
  "commands.noMatches": "No matching commands found",
  "cmd.help": "Show help message",
  "cmd.clear": "Clear the chat history",
  "cmd.update": "Update the TNT",
  "cmd.theme": "Pick the UI theme with a live preview",
  "theme.title": "Theme",
  "theme.subtitle": "Choose the text style that looks best with your terminal",
  "theme.auto": "Auto (match terminal)",
  "theme.dark": "Dark mode",
  "theme.light": "Light mode",
  "theme.darkColorblind": "Dark mode (colorblind-friendly)",
  "theme.lightColorblind": "Light mode (colorblind-friendly)",
  "theme.darkAnsi": "Dark mode (ANSI colors only)",
  "theme.lightAnsi": "Light mode (ANSI colors only)",
  "theme.custom": "New custom theme…",
  "theme.syntaxLine": "Syntax theme: {name} ({action})",
  "theme.syntaxDisable": "ctrl+t to disable",
  "theme.syntaxEnable": "ctrl+t to enable",
  "theme.footer": "Enter to select · Esc to cancel",
  "cmd.info": "Show session information",
  "cmd.model": "Switch between available chat models",
  "cmd.think": "Set or show the reasoning depth for this session",
  "cmd.vim": "Turn vim keys in the composer on or off (/vim on|off)",
  "vim.enabled":
    "Vim keys on. Esc leaves insert mode; i, a and o start typing again.",
  "vim.disabled": "Vim keys off. Typing is unchanged.",
  "vim.invalid": "Unknown vim setting: {value}. Use /vim on or /vim off.",
  "cmd.debug": "Show debug sessions and where the program is paused (/debug)",
  "debug.none": "No debug session.",
  "ui.vimInsertMode": "-- INSERT --",
  "ui.vimNormalMode": "-- NORMAL --",
  "cmd.brief":
    "Brief each user message with its goal before the agent acts (/brief on|off|status)",
  "brief.on":
    "Brief on. The goal, constraints, acceptance signals and references are sent before your message.",
  "brief.off": "Brief off. Messages are sent unchanged.",
  "brief.statusOn": "Brief: on",
  "brief.statusOff": "Brief: off (messages are sent unchanged)",
  "brief.lastBrief": "Brief for the last user message:",
  "brief.noMessage": "No user message in this session yet.",
  "brief.noBrief":
    "No brief for the last message: it is a command, too short, or has nothing to extract.",
  "brief.usage": "Usage: /brief on|off|status",
  "brief.saveFailed": "Could not save the brief setting: {message}",
  "cmd.mcp": "Manage MCP server connections",
  "cmd.mcpListHeader": "Configured MCP servers:",
  "cmd.mcpListUnknown": "(unknown)",
  "cmd.mcpListHint": "Use /mcp market to browse the registry.",
  "loop.toolFailureNotice":
    "The {tool} tool has failed {count} times in a row (last error: {error}). Stop retrying the same call: change the input, use a different tool, or report the blocker to the user.",
  "cmd.init": "Create an AGENTS.md file",
  "cmd.compact": "Summarize chat history into a compact form",
  "cmd.resume": "Resume a previous chat session",
  "cmd.fork": "Start a forked chat session from the current history",
  "cmd.tree":
    "Browse the session tree, continue from an entry or branch off it",
  "cmd.title": "Set the title for the current session",
  "cmd.goal": "Set the goal for the current session",
  "cmd.plugins": "List installed plugins and what they contribute",
  "cmd.rename": "Rename the current session",
  "cmd.exit": "Exit the chat",
  "cmd.jobs": "List background jobs",
  "cmd.tasks": "Show todos, jobs, team tasks and delegated runs in one board",
  "cmd.cost": "Show context, cache, output and cost for this session",
  "cmd.usage": "Show token usage, cost and a daily heatmap",
  "usage.title": "Usage",
  "usage.empty": "No usage recorded yet. Run a turn first.",
  "usage.windowLine":
    "Last {days} days: {tokens} tokens, {cost}, {requests} requests{unpriced}",
  "usage.unpricedInline": " ({count} unpriced)",
  "usage.heatmapTitle": "Daily activity (last {weeks} weeks: {from} to {to})",
  "usage.heatmapLegend": "Less {glyphs} More",
  "usage.heatmapCaption":
    "Rows are Monday to Sunday, top to bottom; each character is one local day.",
  "usage.sessionsTitle": "By session (top {shown} of {total}, sorted by cost)",
  "usage.table.session": "Session",
  "usage.table.model": "Model",
  "usage.table.requests": "Requests",
  "usage.table.tokens": "Tokens",
  "usage.table.cost": "Cost",
  "usage.unknownSession": "unknown",
  "usage.moreSessions": "... and {count} more sessions",
  "usage.modelsTitle": "By model",
  "usage.moreModels": "... and {count} more models",
  "usage.unpricedNote":
    "{count} request(s) had no model price; their cost is counted as $0.",
  "usage.localNote": "Local ledger: {path} (never uploaded)",
  "cmd.sessions": "Show all chat sessions",
  "cmd.subagents": "Show sessions delegated from the current one",
  "cmd.workflow": "Run a saved workflow, or stop a running one",
  "cmd.workflows": "List workflow runs and saved workflows",
  "cmd.back": "Return from a delegated session to its parent",
  "cmd.parent": "Alias for /back",
  "cmd.todos": "List this session's todo items",
  "cmd.skills": "List all available skills",
  "cmd.importSkill": "Import a skill from a URL or name into ~/.tnt/skills",
  "cmd.export":
    "Export a session to JSON, or to one HTML page with /export html",
  "cmd.import": "Import a session from JSON file",
  "cmd.diff": "Show the current diff from the remote environment",
  "cmd.apply": "Apply the current diff to the local working tree",
  "files.noMatches": "No matching files found",
  "interrupted.notice":
    "Interrupted · partial reply kept · scheduled runs and background jobs keep running",
  "action.thinking": "Thinking…",
  "action.background": "ctrl+b to background",
  "action.compacting": "Compacting history",
  "ui.reasoningFolded": "Thinking...",
  "ui.reasoningFoldedHint": "Thinking  click to expand",
  "status.think": "think",
  "think.current": "Reasoning depth: {depth}",
  "think.set": "Reasoning depth set to {depth} for this session",
  "think.off": "off",
  "think.default": "default",
  "thought.level.off": "Off",
  "thought.level.low": "Low",
  "thought.level.medium": "Medium",
  "thought.level.high": "High",
  "thought.level.xhigh": "Extra high",
  "thought.level.max": "Max",
  "think.invalid":
    "Unknown depth '{value}'. Use one of: off, low, medium, high, xhigh, max, default",
  "status.cost": "Cost",
  "status.unpriced": "unpriced",
  "status.cache": "cache",
  "status.tools": "tools",
  "status.steps": "steps",
  "status.turnCost": "this turn",
  "status.balance": "balance",
  "status.prefix": "Prefix",
  "status.cacheExtended": "extended",
  "status.cacheMoved": "moved",
  "status.exit": "ctrl+c to exit",
  "status.noModel": "No model · /model",
  "mcp.failed": "MCP servers failed to connect: {servers}",
  "mcp.failedHint": "Run /mcp to see the details.",
  "session.empty":
    "No previous sessions found. Start a new conversation with: tnt",
  "session.loading": "Loading sessions...",
  "session.recent": "Recent Sessions",
  "session.local": "(local)",
  "session.remote": "(remote)",
  "session.pressEsc": "Press Esc to exit",
  "session.navigate": "↑/↓ to navigate, Enter to select, Esc to exit",
  "subagent.empty": "No subagent sessions for this conversation yet.",
  "subagent.parentInputMessageRequired":
    "A parent-input request needs a message.",
  "realm.unknownParent": "Cannot fork unknown realm {realm}.",
  "realm.serviceConflict":
    "Service {key} is already provided in realm {realm} by {owner}.",
  "subagent.title": "Subagent sessions ({count})",
  "subagent.unlabeled": "agent",
  "subagent.breadcrumb": "subagent: {type}",
  "subagent.readOnly":
    "Transcript. The parent can resume this child with SendMessage; use /back to return.",
  "subagent.selectorTitle": "Subagent sessions",
  "subagent.loading": "Loading subagent sessions...",
  "subagent.noParent": "This conversation is not a delegated session.",
  "subagent.tree.initializing": "Initializing...",
  "subagent.tree.waitingInput": "Waiting for parent input",
  "subagent.tree.done": "Done",
  "subagent.tree.cancelled": "Cancelled",
  "subagent.tree.failed": "Failed",
  "subagent.tree.background": "Running in the background",
  "subagent.tree.toolUseOne": "{count} tool use",
  "subagent.tree.toolUses": "{count} tool uses",
  "subagent.tree.tokens": "{count} tokens",
  "subagent.tree.finishedOne": "1 subagent finished",
  "subagent.tree.finishedMany": "{count} subagents finished",
  "subagent.tree.failedCount": "{count} failed",
  "compaction.boundary": "context compacted",
  "compaction.done": "Chat history compacted successfully.",
  "compaction.cancelled": "Compaction cancelled.",
  "compaction.failed": "Compaction failed: {error}",
  "setup.intro":
    "A provider is needed before the first request can be sent. Nothing is sent anywhere while you answer these four questions.",
  "setup.title": "Model configuration",
  "setup.selectProtocol":
    "Choose the API protocol, not a vendor. Any compatible endpoint can use it.",
  "setup.protocolRequired": "Choose a protocol before continuing.",
  "setup.protocolInstructions": "↑/↓ choose · Enter confirm · Esc cancel",
  "setup.baseUrlPrompt":
    "Enter the base URL for this endpoint. A trailing slash is optional.",
  "setup.apiKeyPrompt":
    "Enter the API key. It is stored in the config file with owner-only permissions.",
  "setup.modelPrompt":
    "Enter the model name. Several models can be added at once, separated by spaces.",
  "setup.confirm": "Enter confirm · Esc cancel",
  "setup.modelInstructions":
    "Type to filter · ↑/↓ choose · Enter confirm · Esc cancel",
  "setup.loadingModels": "Fetching the model list...",
  "setup.modelsFound": "Models ({count})",
  "setup.modelsMatched": "{count} of {total} models",
  "setup.noMatchingModels":
    "No model matches. Press Enter to use the typed name.",
  "setup.modelsMore": "More models - keep typing to narrow the list.",
  "setup.saving": "Saving...",
  "setup.saveFailed": "Saving the model failed: {reason}",
  "setup.invalidBaseUrl": "Enter a valid http(s) URL.",
  "setup.modelRequired": "A model name is required.",
  "setup.protocol": "Protocol",
  "setup.baseUrl": "Base URL",
  "setup.apiKey": "API key",
  "setup.model": "Model name",
  "setup.apiKeyRequired": "An API key is required.",
  "setup.invalidProtocol": "Choose a number between 1 and {count}.",
  "setup.saved": "Config file written to {path}",
  "setup.openrouterNoKey": "OpenRouter returned no key",
  "setup.openrouterFailed": "OpenRouter returned HTTP {status}",
  "setup.bedrock": "Using AWS Bedrock (TNT_USE_BEDROCK detected)",
  "setup.browserLoginCancelled": "Browser sign-in cancelled.",
  "setup.browserLoginTimedOut": "Browser sign-in was not completed in time.",
  "setup.browserLoginWaiting":
    "Opening the sign-in page in your browser. Sign in there to continue.",
  "setup.browserLoginUrl":
    "The browser did not open. Open this page to sign in:",
  "language.title": "Language",
  "skills.unknown": 'Unknown skill "{name}". Run /skills to see the list.',
  "skills.none":
    "No skills found. Add skills under .tnt/skills or .claude/skills.",
  "skills.explicitOnly": "explicit only",
  "skills.browser.title": "Skills ({count})",
  "skills.browser.searchLabel": "Search: ",
  "skills.browser.loading": "Loading skills...",
  "skills.browser.hints":
    "↑/↓ move · Enter run · Space enable/disable · type to filter · Esc close",
  "skills.browser.disabledRun":
    'Skill "{name}" is disabled. Press Space to enable it.',
  "skills.browser.warnings":
    "{count} skill scan warning(s). Run /skills list for details.",
  "skills.diagnosticsHeader": "Skill scan warnings:",
  "skills.duplicateDiagnostic":
    'Skill "{name}" at {loser} is not loaded: {winner} already uses that name, and the earlier search path wins.',
  "skills.symlinkDiagnostic":
    'Skill "{name}" at {path} links to {target}, outside the skills directory.',
  "tree.title": "Session tree",
  "tree.hint": "↑/↓ move · Enter continue here · d derive here · Esc close",
  "tree.loading": "Reading the session tree...",
  "tree.empty": "This session has no entries yet.",
  "tree.current": "current",
  "tree.compaction": "compaction summary",
  "tree.branchSummary": "branch summary",
  "tree.noSession": "This session has no stored transcript to branch.",
  "tree.unknownEntry": "No session entry {id}.",
  "tree.noSummarizer":
    "No model is available to summarize the branch being left.",
  "tree.busy":
    "Wait for the current turn to finish before moving in the session tree.",
  "tree.changedOnDisk": "The session changed on disk; reopen it before moving.",
  "tree.missingEntry": "That entry is not in the session any more.",
  "tree.leased": "Another TNT process has this session open.",
  "tree.changedDuringSummary":
    "The conversation changed while the branch summary was written; nothing was moved.",
  "tree.switched": "Now at that entry; {count} entries summarized.",
  "tree.switchedBare": "Now at that entry.",
  "tree.derived":
    "A new turn here starts a new branch; the previous one stays in the session.",
  "tree.summaryMissing":
    "The move happened but the branch was not summarized: {error}",
  "tree.moveFailed": "Moving in the session tree failed: {error}",
  "session.forkFailed": "Failed to create fork command: {error}",
  "session.titleUsage": "Please provide a title. Usage: /title <your title>",
  "session.titleUpdated": 'Session title updated to: "{title}"',
  "session.titleFailed": "Failed to update title: {error}",
  "session.goalUsage":
    "No goal set. Usage: /goal <objective> or /goal clear to remove it.",
  "session.currentGoal": "Current goal: {goal}",
  "session.goalCleared": "Goal cleared",
  "session.goalSet": "Goal set: {goal}",
  "session.saveFailedStatus": "Save failed: {reason}",
  "session.fileNotFound": "File not found: {path}",
  "session.invalidFile":
    "Invalid session file: expected a valid TNT exported session (version 1).",
  "plugin.none": "No plugins installed.",
  "cmd.worktree": "List, create and remove managed worktrees",
  "plugin.addMarketplaceHint":
    "Add a marketplace: /plugins marketplace add <name> github:<owner>/<repo>",
  "plugin.installHint": "Then install: /plugins install <name>@<marketplace>",
  "plugin.placeHint":
    "Or place plugins under ~/.tnt/plugins/cache/<marketplace>/<name>/<version>.",
  "plugin.marketplacesRegistered": "{count} marketplace(s) registered",
  "plugin.installedHeader": "Installed plugins ({count})",
  "plugin.installUsage": "Usage: /plugins install <name>[@marketplace]",
  "plugin.noMarketplace": "No marketplace to install from.",
  "plugin.uninstallUsage": "Usage: /plugins uninstall <name>[@marketplace]",
  "plugin.needMarketplace": "No marketplaces registered. Add one first.",
  "plugin.chooseMarketplace":
    "Name the marketplace: Registered are {list}. Use {name}@<marketplace>",
  "plugin.uninstallDone":
    "Removed {id} from the registry. Its cached files stay until cleaned.",
  "plugin.uninstallMissing": "No installation recorded for {id}.",
  "plugin.installFailed": "Could not install {reference}: {message}",
  "plugin.installed": "Installed {id} {version}",
  "plugin.alreadyInstalled": "Already installed {id} {version}",
  "plugin.marketplace.empty": "No marketplaces registered.",
  "plugin.marketplace.added": "Added marketplace {name} with {count} plugins.",
  "plugin.marketplace.addedReused":
    "Added marketplace {name} with {count} plugins (reused local files).",
  "plugin.marketplace.removeHint":
    "Removed marketplace {name}. Cached plugins stay until cleaned.",
  "plugin.marketplace.unknown": "No marketplace named {name}.",
  "plugin.marketplace.addUsage":
    "Usage: /plugins marketplace add <name> <source> | /plugins marketplace add <source>",
  "plugin.marketplace.addFailed": "Could not add marketplace: {message}",
  "worktree.notGitRepository":
    "The current directory is not a git repository; worktrees need one.",
  "worktree.empty": "No managed worktrees.",
  "worktree.createHint": "/worktree create [ref] to create one.",
  "worktree.listHeader": "{count} managed worktree(s):",
  "worktree.dirty": "(dirty)",
  "worktree.sessions": "[{count} session(s)]",
  "worktree.created": "Worktree created at {path}",
  "worktree.startHint":
    "Start a session in this directory (cd {path}; tnt) or open the folder in VS Code and use the TNT panel.",
  "worktree.createFailed": "Could not create worktree: {message}",
  "worktree.removeUsage": "Usage: /worktree remove <path> [--force]",
  "worktree.removed": "Removed worktree {path}",
  "worktree.removeFailed": "Could not remove worktree: {message}",
  "worktree.removeHint":
    "/worktree create [ref] to create; /worktree remove <path> [--force] to remove.",
  "mcp.search.usage": "Usage: /mcp search <keyword>",
  "mcp.search.header": "{count} server(s) found in the MCP registry:",
  "mcp.search.noMatches": 'No MCP servers matched "{query}".',
  "mcp.search.failed": "MCP registry search failed: {message}",
  "mcp.install.usage": "Usage: /mcp install <name> (see /mcp search)",
  "mcp.install.done": "Added {name} to {path}. Restart TNT to connect it.",
  "mcp.install.failed": "Could not install {name}: {message}",
  "mcp.sub.search": "Search the public MCP registry",
  "mcp.sub.install": "Install a server from the MCP registry by name",
  "mcp.sub.remove": "Remove a configured MCP server from mcp.json",
  "mcp.sub.enable": "Enable a configured MCP server",
  "mcp.sub.disable": "Disable a configured MCP server without removing it",
  "plugin.sub.list": "List installed plugins and their enabled state",
  "plugin.sub.install": "Install a plugin from a marketplace",
  "plugin.sub.uninstall": "Uninstall a plugin",
  "plugin.sub.search": "Search registered marketplaces",
  "plugin.sub.enable": "Enable an installed plugin",
  "plugin.sub.disable": "Disable an installed plugin without uninstalling it",
  "plugin.sub.marketplace": "Manage plugin marketplaces",
  "cmd.context": "Show this session's context usage breakdown",
  "cmd.permissions": "List and edit permission rules and the permission mode",
  "cmd.config": "Browse, get and set settings values",
  "cmd.memory": "List and inspect memory and instruction files",
  "cmd.hooks": "List hooks and enable or disable them",
  "cmd.hooks.list": "Configured hooks",
  "cmd.agents": "List built-in, markdown and plugin agents",
  "permissions.sub.list": "List permission rules by settings layer",
  "permissions.sub.add": "Add a rule to your user settings",
  "permissions.sub.remove": "Remove a rule from your user settings",
  "permissions.sub.mode": "Show or switch the permission mode",
  "audit.noEntries": "No permission decisions recorded.",
  "audit.header": "Timestamp  Decision   Tool            Session  Source  Call",
  "audit.invalidTime":
    'Error: {option} expects a valid date or time, got "{value}".',
  "config.sub.list": "List known settings keys and their values",
  "config.sub.get": "Show one settings value and where it comes from",
  "config.sub.set": "Set a settings value (user or project layer)",
  "config.sub.unset": "Remove a settings value from a layer",
  "memory.sub.list": "List memory and instruction files",
  "memory.sub.show": "Show a memory file's contents",
  "memory.sub.enable": "Inject memory files into the system prompt",
  "memory.sub.disable": "Stop injecting memory files (files stay on disk)",
  "hooks.sub.list": "List hooks from settings and plugins",
  "hooks.sub.enable": "Enable a hook by its list number",
  "hooks.sub.disable": "Disable a hook by its list number",
  "skills.sub.list": "List skills and their enabled state",
  "skills.sub.enable": "Enable a skill by name",
  "skills.sub.disable": "Disable a skill by name",
  "agents.sub.list": "List agents from every source",
  "plugin.enableUsage": "Usage: /plugins enable <name>",
  "plugin.disableUsage": "Usage: /plugins disable <name>",
  "plugin.enabledDone":
    "Enabled {name}. It loads from the next session (or reload).",
  "plugin.disabledDone":
    "Disabled {name}. It stays installed but will not load.",
  "plugin.enableFailed": "Could not change plugin {name}: {message}",
  "plugin.stateEnabled": "enabled",
  "plugin.stateDisabled": "disabled",
  "plugin.installSource":
    "Install {id} from marketplace {marketplace}.\n  Marketplace source: {marketplaceSource}\n  Plugin source: {pluginSource}",
  "plugin.installConfirmHint":
    "Nothing was installed. Re-run with --yes to confirm: /plugins install {reference} --yes",
  "plugin.installDeclined": "Install cancelled; nothing was installed.",
  "mcp.removeUsage": "Usage: /mcp remove <name>",
  "mcp.enableUsage": "Usage: /mcp enable <name>",
  "mcp.disableUsage": "Usage: /mcp disable <name>",
  "mcp.removeDone": "Removed MCP server {name} from {path}.",
  "mcp.removeMissing": "No MCP server named {name} in mcp.json.",
  "mcp.removeReadOnly":
    "MCP server {name} is only declared in {path}, which TNT treats as read-only; edit that file to remove it.",
  "mcp.enableDone":
    "Enabled MCP server {name} in {path}. Restart TNT to connect it.",
  "mcp.disableDone":
    "Disabled MCP server {name} in {path}. It stays configured but will not connect.",
  "mcp.stateDisabled": "disabled",
  "mcp.installSource":
    "Install MCP server {name} from the registry at {registry}.\n  {target}",
  "mcp.installConfirmHint":
    "Nothing was installed. Re-run with --yes to confirm: /mcp install {name} --yes",
  "skills.enableUsage": "Usage: /skills enable <name>",
  "skills.disableUsage": "Usage: /skills disable <name>",
  "skills.enabledDone": "Enabled skill {name}.",
  "skills.disabledDone":
    "Disabled skill {name}. It stays on disk but will not load.",
  "skills.notFound":
    "No skill named {name}. Run /skills list to see installed skills.",
  "plugin.searchHeader": "{count} plugin(s) found:",
  "plugin.searchNoMatches":
    "No plugins matched. /plugins search <keyword> searches every registered marketplace.",
  "plugin.searchTruncated":
    "Showing the first 30; narrow the keyword for more.",
  "plugin.usageHint":
    "/plugins opens the browser; search, install, marketplace subcommands available.",
  "plugins.browser.tabInstalled": "Installed",
  "plugins.browser.tabDiscover": "Discover",
  "plugins.browser.tabMarketplaces": "Marketplaces",
  "plugins.browser.tabErrors": "Errors",
  "plugins.browser.tabStats": "Stats",
  "plugins.browser.tabServices": "Services",
  "plugins.browser.installs": "{count} installs",
  "plugins.browser.errorsEmpty": "No plugin errors.",
  "plugins.browser.statsSummary":
    "{plugins} installed plugins · {marketplaces} marketplaces · {catalog} catalog plugins",
  "plugins.browser.servicesMcp": "MCP servers: {list}",
  "plugins.browser.servicesSkills": "Skills: {list}",
  "plugins.browser.servicesCommands": "Commands: {list}",
  "plugins.browser.servicesAgents": "Agents: {list}",
  "plugins.browser.marketplaceRow": "Marketplace {name}",
  "plugins.browser.searchLabel": "Search: ",
  "plugins.browser.noMatches": "No matches.",
  "plugins.browser.loadingCatalog": "Loading the marketplace catalog...",
  "plugins.browser.installing": "Installing {id}...",
  "plugins.browser.refreshed": "Refreshed marketplace {name}.",
  "plugins.browser.marketplaceUnknownCount":
    "manifest unreadable - try Enter to refresh",
  "plugins.browser.hints":
    "Tab switch tab · Type to search · Enter details/refresh · Esc back",
  "plugins.browser.busy": "Working on {id}...",
  "plugins.browser.catalogWarning":
    "Partial catalog load: {names} could not be read. Other marketplaces are still shown.",
  "plugins.browser.unknownEnabledWarning": "Enabled but not installed: {names}",
  "plugins.browser.version": "Version: {version}",
  "plugins.browser.detailsStatus": "Status: {status}",
  "plugins.browser.unknown": "not recorded",
  "plugins.browser.author": "Author: {author}",
  "plugins.browser.marketplace": "Marketplace: {marketplace}",
  "plugins.browser.source": "Source: {source}",
  "plugins.browser.updateLine": "Update available: {from} -> {to}",
  "plugins.browser.willInstall": "Will install:",
  "plugins.browser.componentCommands": "Commands: {list}",
  "plugins.browser.componentAgents": "Agents: {list}",
  "plugins.browser.componentSkills": "Skills: {list}",
  "plugins.browser.componentMcp": "MCP servers: {list}",
  "plugins.browser.componentsUnknown":
    "Components are listed after the plugin is installed.",
  "plugins.browser.noComponents": "Nothing declared.",
  "plugins.browser.statusEnabled": "enabled",
  "plugins.browser.statusDisabled": "disabled",
  "plugins.browser.statusUpdate": "update available",
  "plugins.browser.statusPending": "pending",
  "plugins.browser.statusError": "error",
  "plugins.browser.statusNotInstalled": "not installed",
  "plugins.browser.actionInstall": "i install",
  "plugins.browser.actionUpdate": "u update",
  "plugins.browser.actionEnable": "e enable",
  "plugins.browser.actionDisable": "e disable",
  "plugins.browser.actionUninstall": "d uninstall",
  "plugins.browser.actionBack": "b back",
  "plugins.browser.updating": "Updating {id}...",
  "plugins.browser.updated": "Updated {id} to {version}.",
  "plugins.browser.updateFailed": "Could not update {id}: {message}",
  "plugins.browser.enableDone": "Enabled {id}.",
  "plugins.browser.disableDone": "Disabled {id}.",
  "plugins.browser.enableFailed": "Could not enable {id}: {message}",
  "plugins.browser.disableFailed": "Could not disable {id}: {message}",
  "plugins.browser.marketplaceStats":
    "{available} available · {installed} installed · updated {updated}",
  "plugins.browser.marketplaceStatsNoUpdate":
    "{available} available · {installed} installed",
  "plugins.browser.marketplaceStatsUnknown":
    "catalog unreadable · {installed} installed · updated {updated}",
  "plugins.browser.addMarketplace": "+ Add marketplace",
  "plugins.browser.addMarketplaceHint":
    "owner/repo, a git/url/file/directory source, then Enter",
  "plugins.browser.addMarketplaceLabel": "Marketplace source: ",
  "plugins.browser.marketplaceAdded":
    "Added marketplace {name} ({count} plugins).",
  "plugins.browser.marketplaceAddFailed":
    "Could not add marketplace: {message}",
  "plugins.browser.marketplaceRemoved":
    "Removed marketplace {name}. Installed plugins stay on disk.",
  "plugins.browser.marketplaceRemoveFailed":
    "Could not remove marketplace {name}: {message}",
  "plugins.browser.marketplaceNotRegistered":
    "Marketplace {name} is not registered here.",
  "plugins.browser.marketplaceHints":
    "Enter refresh · d remove · ←/→ switch tab · Esc close",
  "plugins.browser.componentHooks": "Hooks: {list}",
  "plugins.browser.declaredComponents": "Declares: {list}",
  "plugins.browser.dependencies": "Dependencies: {list}",
  "plugins.browser.tokenEstimate":
    "Context cost estimate: ~{tokens} tokens (contribution files, {chars} chars / 4; bodies load on demand)",
  "plugins.browser.updatedJustNow": "just now",
  "plugins.browser.updatedMinutes": "{count}m ago",
  "plugins.browser.updatedHours": "{count}h ago",
  "plugins.browser.updatedDays": "{count}d ago",
  "review.noPatches": "No patches to apply.",
  "review.applyingFixes": "\\nApplying fixes...",
  "review.appliedPatch": "  ✓ Applied patch from {name}",
  "review.patchConflict":
    "  ✗ Could not apply patch from {name} (conflict with working tree)",
  "review.appliedSummary": "\\nApplied {applied}/{total} patches.",
  "review.conflictsSuffix": " {count} had conflicts (see above).",
  "review.noChanges":
    "No changes detected. Make some changes or specify a different base branch with --base.",
  "review.failed": "Error: {message}",
  "review.workerNeedsFork":
    "Error: the review worker must be run as a forked process (via tnt review).",
  "review.hubUnavailable":
    "\\n{names} is not a review source this build can read: hub reviews are not available.\\n  Point --review-agents at a file instead, for example .tnt/agents/my-review.md\\n",
  "review.none":
    "\\nNo reviews found. To add one:\\n  1. Create .tnt/agents/my-review.md with agent instructions\\n  2. Or point at a file: tnt review --review-agents .tnt/agents/my-review.md\\n",
  "checks.detecting": "Auto-detecting PR from current branch...",
  "checks.noPr":
    "Could not detect a PR for the current branch. Please provide a PR URL.",
  "checks.foundPr": "Found PR: {url}",
  "checks.diff": "   Diff:",
  "checks.none": "No checks found for this PR.",
  "checks.header": "\\nChecks for {url}\\n",
  "checks.commit": "   Commit: {message}",
  "checks.suggestion": "   Suggestion: {status}",
  "checks.accepting": "\\nAccepting {count} pending suggestion(s)...\\n",
  "checks.accepted": "✓  Accepted: {name}",
  "checks.acceptFailed": "✗  Failed to accept {name}: {message}",
  "checks.noPendingAccept": "No pending suggestions to accept.",
  "checks.rejecting": "\\nRejecting {count} pending suggestion(s)...\\n",
  "checks.rejected": "✗  Rejected: {name}",
  "checks.rejectFailed": "✗  Failed to reject {name}: {message}",
  "checks.noPendingReject": "No pending suggestions to reject.",
  "schedule.empty":
    'No scheduled tasks. Add one: tnt schedule add --name daily --cron "0 9 * * *" --task-prompt "..."',
  "schedule.created": "Created scheduled task (permission mode: {mode}):",
  "schedule.hostNote":
    "\nNote: tasks only fire while a host is running (VS Code extension, or `tnt schedule daemon`). There is no cloud scheduler.",
  "schedule.notFound": "No scheduled task with id {id}",
  "schedule.removed": "Removed {id}",
  "schedule.noRuns": "No runs yet.",
  "schedule.runLine": "{startedAt}  {taskName}  {status}  ({trigger}){error}",
  "schedule.runError": "  {error}",
  "schedule.lockHeld":
    "Another scheduler host already holds the lock (VS Code or another daemon). Exiting.",
  "schedule.daemonStarted":
    "tnt schedule daemon running. Tasks fire only while this process (or VS Code) is alive. Ctrl+C to stop.",
  "schedule.daemonRun": "[{finishedAt}] {taskName}: {status}",
  "schedule.usage":
    "Usage: tnt schedule <list|add|remove|enable|disable|run|history|daemon>",
  "schedule.taskLine": "{marker} {name}  [{id}]",
  "schedule.triggerCron": 'cron "{cron}" ({timeZone})',
  "schedule.triggerEvery": "every {minutes}m",
  "schedule.taskDetails":
    "    {trigger} · missed: {missedPolicy} · mode: {permissionMode}{model}",
  "schedule.taskModel": " · model: {model}",
  "schedule.taskWorkspace": "    workspace: {workspace}",
  "schedule.taskTimes": "    next: {next}  last: {last}",
  "schedule.taskPrompt": "    prompt: {prompt}",
  "schedule.runSummary": "{status} (exit {exitCode}) in {duration}s",
  "schedule.runSummaryUnknown": "{status} (exit {exitCode}) in ?s",
  "goals.empty": "No autonomous goals.",
  "goals.hostNote":
    "\nNote: goals run only while a host is running (\`tnt serve\` or \`tnt schedule daemon\`).",
  "goals.created": "Created autonomous goal:",
  "goals.notFound": "No autonomous goal with id {id}",
  "goals.paused": "Paused goal {id}",
  "goals.resumed": "Resumed goal {id}",
  "goals.approved": "Approved goal {id}",
  "goals.dropped": "Dropped goal {id}",
  "goals.stopAll": "Paused {count} runnable goal(s)",
  "goals.goalLine": "{marker} {title}  [{id}]",
  "goals.statusLine": "    status: {status}{reason}",
  "goals.meta": "    source: {source}  priority: {priority}",
  "goals.workspace": "    workspace: {workspace}",
  "goals.budget":
    "    budget: spent tokens {tokens}, cost ${cost}, runs {runs}; remaining: {remaining}",
  "goals.times": "    next: {next}  last report: {last}",
  "goals.lastReport": "    last: {marker}: {summary}",
  "goals.reportsHeader": "    recent reports:",
  "goals.reportLine": "      {at} [{marker}] {summary}",
  "goals.reportEvidence": "  evidence: {evidence}",
  "goals.reportNextStep": "  next: {next}",
  "goals.reportBlockers": "  blockers: {blockers}",
  "goals.usage":
    "Usage: tnt goals <list|show|add|pause|resume|approve|drop|stop-all>",
  "goals.error": "Error: {message}",
  "goals.hostStarted": "Autonomous goals runner started.",
  "goals.executorStartFailed":
    "cannot start autonomous CLI ({entry}): {message}",
  "goals.executorAborted": "autonomous run aborted",
  "goals.executorFailed": "autonomous run failed with exit code {exitCode}",
  "chat.compacting": "Compacting chat history...",
  "chat.compacted": "Chat history compacted successfully.",
  "chat.compactionSkipped": "Continuing without compaction...",
  "chat.forking": "Forking from existing session...",
  "chat.resuming": "Resuming previous session...",
  "chat.noPreviousSession": "No previous session found, starting fresh...",
  "chat.fileFilterFailed": "Error filtering files:",
  "chat.timedOut":
    "Headless turn cut short after {seconds}s (--request-timeout or TNT_HEADLESS_TIMEOUT)",
  "chat.commandCleared": "Chat history cleared.",
  "chat.commandNeedsTui":
    "{command} needs the interactive terminal: it opens a screen this run has nowhere to put.",
  "chat.noModelConfigured":
    "No chat model is configured, so there is nothing to answer with. Add one with /model or in ~/.tnt/config.yaml.",
  "chat.sessionLoadFailed": "Error loading session:",
  "chat.fileReadFailed": "Error reading file {path}:",
  "serve.shuttingDown": "\\nShutting down server...",
  "startup.anthropicKey": "Using ANTHROPIC_API_KEY from the environment",
  "cmd.outputStyle": "Output style",
  "cmd.profile": "Mode of work",
  "profile.current": "Mode of work: {name}",
  "profile.noneSelected": "No mode of work selected.",
  "profile.available": "Available modes of work:",
  "profile.desc.default": "the usual agent behaviour",
  "profile.desc.plan": "investigate and plan, write nothing but documents",
  "profile.desc.debug": "find the cause of a failure before changing anything",
  "profile.desc.review": "findings first, ordered by severity",
  "profile.set": "Mode of work set to {name}.",
  "profile.cleared": "Mode of work cleared.",
  "profile.unknown": "No mode of work named {name}.",
  "profile.enteredPlanMode":
    "Plan mode is on; ask for agent mode when you want changes made.",
  "profile.usage": "Usage: /profile <name> | /profile clear",
  "outputStyle.current": "Output style: {name}",
  "outputStyle.none": "No output style selected.",
  "outputStyle.available": "Available styles:",
  "outputStyle.noneAvailable": "No output styles are installed.",
  "outputStyle.set": "Output style set to {name}.",
  "outputStyle.cleared": "Output style cleared.",
  "outputStyle.unknown": "No output style named {name}.",
  "outputStyle.usage":
    "Usage: /output-style <name> | /output-style clear | /output-style save [name]",
  "outputStyle.fromSettings": "Output style: {name} (from settings)",
  "outputStyle.saved": "Default output style set to {name} in {path}.",
  "outputStyle.saveNothing":
    "Nothing to save: select a style first, or pass a style name.",
  "outputStyle.saveFailed": "Could not write {path}: {message}",
  "cmd.team": "Team rosters",
  "cmd.peer": "Peer exploration with replicas of the session model",
  "peer.usage":
    "Usage: /peer [--replicas N] [--rounds N] [--budget N] <question>",
  "peer.flagNeedsNumber": "{flag} needs a positive number.",
  "team.current": "Active team: {name}",
  "team.none": "No team active.",
  "team.noneAvailable": "No team rosters found.",
  "team.available": "Available teams:",
  "team.memberCount": "{count} members",
  "team.usage":
    "Usage: /team [name] | /team off | /team create <name> [--from <file>]",
  "team.set": "Team {name} activated. Lead: {lead}.",
  "team.off": "Team deactivated.",
  "team.unknown": "No team named {name}. Available teams: {available}",
  "team.noTeams":
    "No team named {name}, and no rosters are loaded. Create one with /team create <name>.",
  "team.createUsage": "Usage: /team create <name> [--from <file>]",
  "team.createExists": "A roster already exists at {path}.",
  "team.created":
    "Team {name} scaffolded at {path}. Edit the lead prompt, add member files, then /team {name}.",
  "team.createFailed": "Could not write {path}: {message}",
  "team.goalActive": "Session goal (optional context): {goal}.",
  "cmd.meeting":
    "Meeting room of native and external members: /meeting <topic> [--members a,acp:kernel] [--rounds N] [--budget USD] [--shared] [--wait], /meeting status|say|review|summary|stop|merge|permissions",
  "meeting.usage":
    "Usage: /meeting <topic> [--members explore,acp:kernel] [--rounds 6] [--budget 2] [--tokens 200000] [--shared] [--wait] | /meeting say <text> | /meeting review | /meeting summary | /meeting status | /meeting stop [member] | /meeting merge <member> [--confirm] | /meeting permissions | /meeting approve <id> [option] | /meeting deny <id>",
  "meeting.invalidArgs": "Invalid /meeting arguments: {detail}",
  "meeting.started":
    'Meeting opened on "{topic}" with {members} (round limit {rounds}). Members work in parallel; only their conclusion bodies enter the room.',
  "meeting.hint":
    "Reports land in the background: /meeting status prints new ones, /meeting stop ends the meeting.",
  "meeting.alreadyRunning":
    "A meeting round is already running. /meeting status to watch it, /meeting stop to end it.",
  "meeting.unknownRole":
    "Unknown member role(s): {roles}. Built-in roles: {available} (configured, markdown, plugin and team agents also work by name).",
  "meeting.noMeeting": "No meeting is open. Open one with /meeting <topic>.",
  "meeting.busy":
    "The current round is still running. /meeting status to watch it, /meeting stop to end it.",
  "meeting.roundStarted": "Round started.",
  "meeting.statusHeader":
    'Meeting "{topic}" - {phase}, round {round}/{maxRounds}',
  "meeting.budgetLine": "Spent so far: {tokens} tokens, ${usd}.",
  "meeting.boardHeader": "Board:",
  "meeting.noNewReports": "No new reports yet.",
  "meeting.stopped": "Meeting stopped; in-flight members were aborted.",
  "meeting.memberStopped": "Stopped {name}; the meeting continues.",
  "meeting.unknownMember": "No member named {name} in this meeting.",
  "meeting.memberStoppedBeforeStart":
    "meeting member {name} stopped before starting",
  "meeting.memberUnknownRole": "unknown meeting member role: {role}",
  "meeting.noActiveSession": "no active session to host the meeting",
  "meeting.memberFailed": "member {name} failed",
  "meeting.sub.status": "Member states and unprinted reports",
  "meeting.sub.say": "Interject; @name targets one member",
  "meeting.sub.review": "Cross-review round",
  "meeting.sub.summary": "Summary round, ends the meeting",
  "meeting.sub.stop": "Stop the meeting, or one member",
  "meeting.isolatedNote":
    "Members write in isolated worktrees on their own branches. Preview a merge with /meeting merge <member>, apply it with --confirm.",
  "meeting.notGitNote":
    "Workspace is not a git checkout with commits, so members share it without worktree isolation.",
  "meeting.sharedNote":
    "Members share the workspace (--shared); no worktree isolation.",
  "meeting.noPermissions": "No permission questions are waiting.",
  "meeting.permissionsWaiting":
    "{count} permission question(s) waiting on you:",
  "meeting.unknownPermission": "No pending permission question {id}.",
  "meeting.unknownPermissionOption":
    "Option {option} is not valid for {id}. Options: {options}",
  "meeting.permissionApproved": "Approved {id} ({option}).",
  "meeting.permissionDenied": "Denied {id}.",
  "meeting.noWorktree": "Member {name} has no isolated worktree to merge.",
  "meeting.mergeEmpty": "Member {name} has no changes to merge.",
  "meeting.mergePlan": "Merge plan for {name} ({branch}): {files}",
  "meeting.mergeConflicts":
    "Conflicts in: {files}. Nothing was applied; resolve in the member worktree or merge manually.",
  "meeting.mergeClean":
    "No conflicts. Apply with /meeting merge {name} --confirm.",
  "meeting.merged": "Merged {name}: {files}",
  "meeting.sub.merge": "Preview/apply merging a member branch",
  "meeting.sub.permissions": "Permission questions waiting on you",
  "agent.goalAlignmentLine":
    "Current session goal: {goal}. Align your work and decisions with this goal; confirm before acting on anything outside it.",
  "agent.receptionistDiscipline":
    "You are the user's proxy while the {team} team is active. A team is the same dispatch mechanism as a subagent at a larger scale: its roster is a wider pool of experts. Decide yourself whether a task needs one subagent, several running in parallel or in sequence, or the whole team through SummonTeam; you own planning, ordering and reporting. A session goal, if set, is context to align with, never a precondition: without one, work from the user's request as usual. Declare file scopes so non-overlapping work runs in parallel and overlapping work is serialized. Report when a result is ready, a decision is needed, or the work failed. /team off leaves the roster.",
  "agent.autoConvoke":
    "Auto-convoke is enabled. When a task itself needs several deliverable subtasks, collaboration across roles, or the user names a team, you may convene a team directly with SummonTeam and tell the user once which team you used and how to stop it with /team off. Small single-piece work stays with you: never convene a team for it. A session goal is optional context, neither a trigger nor a precondition.",
  "cmd.lsp": "Language server status",
  "cmd.diagnostics": "Language server diagnostics",
  "cmd.index": "Codebase index",
  "index.usage": "Usage: /index [status] | /index embed [name]",
  "index.embedNone":
    "No embeddings model is configured. Add a models entry with roles: [embed] - provider transformers.js runs locally without a key.",
  "index.embedList": "Embeddings model: {current}. Configured:",
  "index.embedUnset": "none selected",
  "index.embedUsage": "Usage: /index embed <name>",
  "index.embedSelected":
    "Embeddings model set to {name}. The next search builds the vector index with it.",
  "index.embedUnknown": "No embeddings model named {name} is configured.",
  "index.started":
    "Indexing started in the background. /index status reports progress.",
  "index.progress": "Indexing... {percent}% - {desc}",
  "index.statusBuilt": "The codebase index is built for this workspace.",
  "index.statusFullTextOnly":
    "The codebase index is built for this workspace (full text only). Add a models entry with roles: [embed] - provider transformers.js runs locally without a key - to enable semantic search.",
  "index.statusMissing":
    "No codebase index for this workspace yet. Run /index to build it.",
  "index.disabled":
    "Indexing is not enabled: the config declares no codebase context provider, so there is nothing to index.",
  "index.failed": "Indexing failed: {message}",
  "lsp.title": "Language servers",
  "lsp.none":
    "No language server is declared. Install the bundled LSP plugin with /plugins install lsp@tnt --yes, or declare one under lspServers in a plugin manifest.",
  "lsp.stateRunning": "running",
  "lsp.stateDiscovered": "discovered, not started",
  "lsp.stateIdle": "reclaimed while idle",
  "lsp.stateMissing": "not installed",
  "lsp.stateInactive": "no matching root marker in this project",
  "lsp.installHint": "install: {hint}",
  "lsp.footer":
    "Servers start on demand for the queried file and stop after sitting idle. /plugins manages declarations.",
  "diagnostics.usage": "Usage: /diagnostics <file>",
  "diagnostics.missing": "No such file: {path}",
  "diagnostics.noServers":
    "No language server is running. Install the bundled LSP plugin with /plugins install lsp@tnt --yes, or declare one in a plugin manifest under lspServers.",
  "diagnostics.clean": "No diagnostics for {path}.",
  "diagnostics.header": "{count} diagnostic(s) for {path}:",
  "diagnostics.severity.error": "error",
  "diagnostics.severity.warning": "warning",
  "diagnostics.severity.info": "info",
  "diagnostics.severity.hint": "hint",
  "help.title": "Keyboard Shortcuts:",
  "help.navigationMove": "Navigate command/file suggestions or history",
  "help.navigationComplete": "Complete command or file selection",
  "help.navigationSubmit": "Submit message",
  "help.navigationNewLine": "New line",
  "help.controlsClearInput": "Clear input",
  "help.controlsExit": "Exit application",
  "help.controlsClearScreen": "Clear screen",
  "help.controlsModes": "Cycle permission modes (default/acceptEdits/plan)",
  "help.controlsCancel": "Cancel streaming or close suggestions",
  "help.controlsHistory": "Search the input history",
  "help.controlsPalette": "Open the command palette",
  "help.controlsReasoning": "Expand or fold reasoning rows",
  "help.controlsBackground": "Send the running tool call to the background",
  "help.controlsQueueRemove":
    "Take the newest queued message back (R also edits it)",
  "help.controlsPaste": "Attach an image from the clipboard",
  "help.controlsScrollPage": "Scroll the transcript one page",
  "help.controlsMouse":
    "Toggle mouse capture (Shift+drag selects text while captured)",
  "help.controlsSelectRows": "Extend a text selection one row",
  "help.controlsSelectCells": "Extend a text selection one cell",
  "help.controlsSelectLine": "Extend a text selection to the row's edge",
  "help.controlsSelectAll": "Select the whole transcript",
  "help.controlsCopy": "Copy the selection again",
  "help.controlsTranscriptHome": "Jump to the start of the transcript",
  "help.controlsTranscriptTail": "Jump to the live tail",
  "help.vimInsert": "Insert: i a I A o O",
  "help.vimMotions": "Move: h j k l w b e 0 ^ $ gg G",
  "help.vimEdits": "Edit: d c y x p r ~ J > < u .",
  "help.vimNormal": "Esc leaves insert mode and cancels a pending command",
  "help.specialTitle": "Special Characters:",
  "help.specialFiles": "Search and attach files for context",
  "help.specialSlash": "Access slash commands",
  "help.specialBash": "Execute bash commands directly",
  "help.specialContinuation":
    "A backslash at the end of a line keeps it going on the next one",
  "help.commandsTitle": "Available Commands:",
  "help.commandsSlashHint": "Type {slash} to see available slash commands",
  "help.commandsBashHint":
    "Type {bang} followed by a command to execute bash directly",
  "todos.none": "No todos yet.",
  "todos.header": "Todos ({done}/{total} completed)",
  "mcp.title": "MCP Servers",
  "mcp.serverTitle": "Server: {name}",
  "mcp.serverRestarted": 'Server "{name}" restarted',
  "mcp.serverStopped": 'Server "{name}" stopped',
  "mcp.actionError": "Error: {message}",
  "mcp.backLabel": "Back",
  "mcp.restartAll": "Restart all servers",
  "mcp.stopAll": "Stop all servers",
  "mcp.explore": "Explore MCP Servers",
  "mcp.restartOne": "Restart server",
  "mcp.stopOne": "Stop server",
  "mcp.statusLabel": "Status:",
  "mcp.statusIdle": "idle",
  "mcp.statusConnecting": "connecting",
  "mcp.statusConnected": "connected",
  "mcp.statusError": "error",
  "mcp.statusWithWarnings": "connected (with warnings)",
  "mcp.toolsCount": "tools {count}",
  "mcp.promptsCount": "prompts {count}",
  "mcp.errorLabel": "Error:",
  "mcp.warningsLabel": "Warnings:",
  "mcp.toolsLabel": "Tools: {count}",
  "mcp.promptsLabel": "Prompts: {count}",
  "mcp.commandFragment": " • Command: {command}",
  "mcp.urlFragment": " • URL: {url}",
  "mcp.working": "Working...",
  "mcp.footerHint": "↑/↓ to navigate, Enter to select, Esc to go back",
  "skills.header": "Available skills:",
  "skills.importUsage":
    "Please provide a skill URL or name. Usage: /import-skill <url-or-name>",
  "session.cleared": "Chat history cleared",
  "session.goodbye": "Goodbye!",
  "serve.started": "Server started on http://localhost:{port}",
  "serve.session": "Session id: {id}",
  "serve.bindFailed": "Error: could not bind to {host}:{port} - {message}",
  "serve.endpoints": "Endpoints:",
  "serve.endpointList":
    "  GET  /state      - Get current agent state\n  GET  /events     - Stream engine events (SSE)\n  POST /message    - Send a message (body: { message: string })\n  POST /permission - Approve/reject tool (body: { requestId, approved })\n  POST /pause      - Pause the current agent run\n  GET  /diff       - Get git diff against main branch\n  POST /exit       - Gracefully shut down the server",
  "serve.inactivity":
    "\nServer will shut down after {seconds} seconds of inactivity",
  "serve.inactivityDisabled":
    "\nServer will keep running until stopped (no idle timeout)",
  "serve.configHeader": "\nConfiguration:",
  "serve.assistantLine": "  Assistant: {name}",
  "serve.modelLine": "  Model: {provider}/{model}",
  "serve.configFileLine": "  Config file: {path}",
  "serve.exitRequested": "\nReceived exit request, shutting down server...",
  "serve.processingInitialPrompt": "\nProcessing initial prompt...",
  "serve.skippingInitialPrompt":
    "Skipping initial prompt because existing conversation history was found.",
  "serve.inactivityShutdown":
    "\nShutting down due to {seconds} seconds of inactivity",
  "serve.tokenRequired":
    "Refusing to bind {host}: a serve endpoint reachable beyond this machine can post prompts and approve tool permissions, so it requires a token. Pass --token <value> or set TNT_SERVE_TOKEN.",
  "serve.tokenGateActive":
    "Token gate active: send Authorization: Bearer <token>, or ?token= on the SSE endpoint.",
  "checks.summary.passed": "{count} passed",
  "checks.summary.failing": "{count} failing",
  "checks.summary.pending": "{count} pending",
  "plugin.marketplace.refreshed":
    "Marketplace {name}: {updated} plugin(s) updated",
  "plugin.marketplace.refreshFailed": "Could not refresh {name}: {message}",
  "plugin.marketplace.unchanged": "Marketplace {name} is already up to date.",
  "plugin.marketplace.refreshUpdateFailed":
    "  {id} could not be updated: {message}",
  "plugin.marketplace.unknownAction":
    "Unknown marketplace action: {action}. Use add, list, refresh or remove.",
  "plugin.dependenciesInstalled": "  dependencies: {list}",
  "plugin.dependencySource":
    "  dependency {id} from marketplace {marketplace} ({marketplaceSource}); plugin source: {pluginSource}{cross}",
  "plugin.dependencyCrossMarketplace": " [cross-marketplace]",
  "tool.cancelled": "Cancelled by user",
  "tool.errorSummary": "Error: {message}",
  "tool.pathSummary": "{name} {path} ({count} lines)",
  "tool.outputSummary": "{name} tool output ({count} lines)",
  "tool.fileCreated": "File created successfully",
  "tool.fileUpdated": "File updated successfully",
  "tool.fileEdited": "File edited successfully",
  "tool.listedItem": "Listed {count} item",
  "tool.listedItems": "Listed {count} items",
  "tool.foundMatch": "Found {count} match",
  "tool.foundMatches": "Found {count} matches",
  "tool.taskListStatus": "Task list status:\n{content}",
  "update.error": "Update service error",
  "update.failed": "Update failed",
  "update.preparing": "Preparing update...",
  "update.working": "Working...",
  "update.runVersion": "Run update to v{version}",
  "update.run": "Run update",
  "update.autoOff": "Turn off auto-updates",
  "update.autoOn": "Turn on auto-updates",
  "update.bannerAvailable": "Update available: v{current} -> v{latest}",
  "update.bannerUpdating": "Updating v{current} -> v{latest}",
  "update.restartingWhenDone": "restarting when it finishes",
  "update.bannerUpdated":
    "Updated v{current} -> v{latest}. Restart to use it: exit and reopen tnt.",
  "update.bannerFailed": "Update failed: {reason}",
  "models.title": "Select Model",
  "models.add": "Add a model… (provider, URL, key, model id)",
  "models.none": "No chat models available in the configuration",
  "models.loadFailed": "Failed to load models",
  "models.loading": "Loading available models...",
  "models.selectionSaveFailed":
    "Switched to {model}, but saving it to config.yaml failed: {reason}",
  "models.switched": "Switched to model: {model}",
  "models.switchFailed": "Switching the model failed: {reason}",
  "models.added": "Added and switched to model: {models}",
  "models.reloadFailed":
    "Wrote {models} to config.yaml, but this process did not load it. Restart tnt to use the new model.",
  "mcp.restarted": "All servers restarted",
  "mcp.stopped": "All servers stopped",
  "session.exportMissing": "Failed to export: Session {id} not found",
  "session.exported": "Session exported to {path}",
  "session.exportFailed": "Failed to export session: {message}",
  "session.exportUsage":
    "Usage: /export opens the JSON picker; /export html [path] writes a self-contained page",
  "session.exportNoDirectory": "Cannot write the export: {path} does not exist",
  "session.exportPermission":
    "Cannot write the export: no permission for {path}",
  "session.exportIsDirectory": "Cannot write the export: {path} is a directory",
  "session.exportNoSpace":
    "Cannot write the export: no space left on the device for {path}",
  "session.exportWriteFailed": "Cannot write the export: {path}: {message}",
  "session.htmlUntitled": "Untitled session",
  "session.htmlWorkspace": "Workspace",
  "session.htmlModel": "Model",
  "session.htmlMessages": "Entries",
  "session.htmlExported": "Exported",
  "session.htmlCost": "Cost",
  "session.htmlSessionId": "Session",
  "session.htmlExpandAll": "Expand all",
  "session.htmlCollapseAll": "Collapse all",
  "session.htmlContents": "Contents",
  "session.htmlYou": "You",
  "session.htmlAssistant": "Assistant",
  "session.htmlThinking": "Thinking",
  "session.htmlToolResult": "Tool result",
  "session.htmlToolFailed": "failed",
  "session.htmlToolCanceled": "canceled",
  "session.htmlToolUnfinished": "unfinished",
  "session.htmlInput": "Input",
  "session.htmlOutput": "Output",
  "session.htmlNestedCalls": "Nested calls ({count})",
  "session.htmlTruncated": "truncated {lines} lines",
  "session.htmlShowRest": "Show the remaining {lines} lines",
  "session.htmlCompaction": "Compaction",
  "session.htmlCompactionSummary":
    "Show the summary that replaced the earlier turns",
  "session.htmlBranchSummary": "Branch summary",
  "session.htmlBranchSummaryHint":
    "A branch this conversation left, kept so it is not forgotten",
  "session.htmlEmptyTurn": "(empty turn)",
  "session.htmlFooter": "Exported by TNT on {when}",
  "common.back": "Back",
  "common.agentConfigReadFailed":
    "Warning: Could not read agent configuration file:",
  "common.ruleProcessFailed":
    'Warning: Failed to process rule "{rule}": {message}',
  "common.warningDetail": "Warning: {detail}",
  "common.verboseLogging": "Verbose logging enabled (session: {session})",
  "common.logsAt": "Logs: {path}",
  "common.filterSession":
    "Filter this session: grep '\\[{sessionId}\\]' {path}",
  "common.unknownCommand": "Error: Unknown command '{command}'\n",
  "cli.formatRequiresPrint":
    "Error: --format flag can only be used with -p/--print flag",
  "cli.silentRequiresPrint":
    "Error: --silent flag can only be used with -p/--print flag",
  "cli.outputSchemaRequiresPrint":
    "Error: --output-schema flag can only be used with -p/--print flag",
  "cli.invalidFormat":
    'Error: Unsupported --format "{value}". Expected one of: {expected}',
  "cli.invalidMaxSteps":
    'Error: --max-steps expects a whole number of rounds of 1 or more, got "{value}".',
  "cli.invalidRequestTimeout":
    'Error: --request-timeout expects a whole number of seconds of 0 or more, got "{value}"',
  "cli.conflictingReadonlyAuto":
    "Error: Cannot use both --readonly and --auto flags together",
  "cli.modeConflictsWithReadonlyAuto":
    "Error: Cannot use --mode together with --readonly or --auto",
  "mcp.sub.list": "List configured MCP servers",
  "mcp.sub.market": "Browse and add MCP servers",
  "mcp.marketTitle": "MCP marketplace",
  "mcp.marketHint": "↑/↓ to navigate, Enter to add, Esc to close",
  "mcp.marketInstalled": "installed",
  "mcp.marketAdded": "Added {name} to {path}. Restart tnt to connect it.",
  "mcp.marketNeedsEnv": "Set {keys} in {path} before the server can connect.",
  "mcp.marketFailed": "Could not add {name}: {message}",
  "mcp.overwriteMalformed":
    "Refusing to overwrite malformed {file}: {reason}. Fix the JSON and retry; the file was left untouched.",
  "mcp.overwriteNotObject":
    "Refusing to overwrite {file}: expected a JSON object. The file was left untouched.",
  "mcp.overwriteServersNotObject":
    'Refusing to overwrite {file}: "mcpServers" is not an object. The file was left untouched.',
  "mcp.serverMissingName": "Server has no name to install under",
  "mcp.serverNonHttpUrl": "Server {name} has a non-http remote URL",
  "mcp.invalidRegistryName":
    "Registry entry has an invalid server name: {name}",
  "mcp.invalidNpmIdentifier":
    "Registry entry {name} has an invalid npm identifier: {identifier}",
  "mcp.legacyConfigServers":
    "Warning: mcpServers in config.yaml is deprecated; move the server definitions to ~/.tnt/mcp.json.",
  "settings.untrustedProject":
    "Warning: this project's settings, hooks and MCP servers are not trusted; run with --trust-project (or set TNT_TRUST_PROJECT=1) to apply them.",
  "config.slugRemoved":
    "Error: --config accepts a local file path only; hub assistant slugs are no longer supported.",
  "config.selectedModelFileMissing":
    "Cannot save the model selection: {path} does not exist.",
  "config.selectedModelUnknown":
    'Cannot select "{model}": it is not defined in {path}.',
  "settings.legacyPermissions":
    "Warning: permissions.yaml is deprecated; its rules are read once, and new rules are written to settings.json.",
  "settings.invalidDefaultMode":
    'Error: Invalid defaultMode "{value}" in settings.json. Expected one of: default, acceptEdits, plan, auto, bypassPermissions, dontAsk.',
  "settings.invalidFieldWarning":
    "Warning: ignoring invalid settings field {key} in {path}: {message}",
  "settings.restrictivePermissionClosed":
    " Permission rules from settings are failing closed (ask) until this is fixed.",
  "settings.malformedFileRefuse":
    "Refusing to overwrite malformed settings file: {path}. Fix the JSON and retry; the original file was left unchanged.",
  "settings.permissionsNotObject":
    "Refusing to modify permissions in {path}: it is not an object. Fix it by hand; the original file was left unchanged.",
  "settings.permissionsAllowNotArray":
    "Refusing to modify permissions.allow in {path}: it is not an array of strings. Fix it by hand; the original file was left unchanged.",
  "settings.modelMissingProviderModel":
    'Warning: settings model "{name}" has no provider/model and was skipped.',
  "settings.modelSecretApiKey":
    'Warning: settings model "{name}" references a $secret apiKey that is not in the shared secret store; the model is listed but has no key until the secret is saved again from the settings page.',
  "cli.invalidPermissionMode":
    'Error: Invalid --permission-mode "{value}". Expected one of: default, acceptEdits, plan, auto, bypassPermissions, dontAsk.',
  "cli.permissionModeConflicts":
    "Error: --permission-mode cannot be combined with --readonly, --auto, or --mode.",
  "cli.bypassModeRequiresFlag":
    "Error: bypassPermissions requires --dangerously-skip-permissions (or TNT_PERMISSION_MODE=bypassPermissions).",
  "cli.deprecatedModeAlias": "Warning: {from} is deprecated; using {to}.",
  "cli.invalidMode":
    'Error: Invalid --mode "{value}". Expected one of: agent, plan, auto',
  "cli.conflictingResumeFork":
    "Error: Cannot use both --resume and --fork flags together",
  "cli.forkRequiresSessionId":
    "Error: --fork requires a session ID (e.g., --fork abc123)",
  "cli.invalidConfigPath": "Error: --config must be a valid path",
  "cli.allowRequiresTool":
    "Error: --allow requires a tool name (e.g., --allow Read)",
  "cli.askRequiresTool":
    "Error: --ask requires a tool name (e.g., --ask Write)",
  "cli.excludeRequiresTool":
    "Error: --exclude requires a tool name (e.g., --exclude Write)",
  "cli.invalidNumericFlag":
    'Error: --{name} expects a whole number between 1 and {max}, got "{value}".',
  "cli.noModelsFound": "No models were found.",
  "cli.noApiClient": "No LLM API instance found.",
  "cli.headlessNeedsPrompt":
    'Headless mode requires a prompt. Use: tnt -p "your prompt"\nOr pipe input: echo "prompt" | tnt -p\nOr use an agent file: tnt -p --agent .tnt/agents/review.md\nNote: an agent file is local markdown whose frontmatter needs a name; its body is the prompt.',
  "serve.servicesUnavailable": "Failed to initialize required services",
  "cli.promptRequired":
    "Error: A prompt is required when using the -p/--print flag, unless --prompt, --agent, or --resume is provided.",
  "cli.usageExamples": "Usage examples:",
  "stream.contextLimitAfterCompaction":
    "Context limit exceeded even after compaction: {error}",
  "stream.contextLimitCompactionFailed":
    "Context limit exceeded and compaction failed. Unable to continue.",
  "stream.contextValidationFailed": "Context length validation failed: {error}",
  "startup.failedToLoadConfigFrom":
    'Failed to load config from "{path}": {error}',
  "config.unknownConfigSourceType": "Unknown config source type: {type}",
  "cli.foundValidationErrors": "Found {count} validation errors.",
  "chat.blockedByPromptHook": "blocked by UserPromptSubmit hook",
  "cli.unsupportedFormat":
    'Error: Unsupported --format "{value}" for tnt {command}. Expected: {expected}',
  "common.slashUnknownCommand": "Unknown command: {command}",
  "debug.overallStatus": "Overall Status:",
  "debug.individualServices": "Individual Services:",
  "debug.introConditions": "Intro Message Conditions:",
  "debug.noConfig": "No config",
  "debug.noModel": "No model",
  "debug.noMcp": "No MCP service",
  "debug.apiReady": "API client ready",
  "debug.noApi": "No API client",
  "debug.resourceError": "Resource monitoring error",
  "debug.label": "Debug: ",
  "debug.current": "Current: ",
  "debug.peak": "Peak: ",
  "debug.average": "Average: ",
  "jobs.none": "No background jobs",
  "jobs.backHint": "Press Esc to go back",
  "jobs.listHint": "Press Esc/b to go back, x to stop this job only",
  "jobs.listNavHint":
    "↑/↓ to navigate, Enter to view details, x to stop the selected job only, Esc to exit",
  "jobs.viewOrStop": "/jobs to view or stop one",
  "jobs.status": "Status:",
  "jobs.duration": "Duration:",
  "jobs.command": "Command:",
  "jobs.exitCode": "Exit Code:",
  "jobs.error": "Error:",
  "jobs.outputTail": "Last 10 lines of output:",
  "permission.continue": "Allow once",
  "permission.continueThisSession": "Allow for this session",
  "permission.continueDontAsk": "Always allow (save a permission rule)",
  "permission.tellDifferently": "No, and tell it what to do instead",
  "permission.prompt": "Allow this tool call?",
  "permission.note":
    "Dangerous commands are blocked regardless of your choice.",
  "permission.hint": "Up/Down to choose, Enter to confirm, Esc to refuse",
  "permission.workingDirectory": "Working directory",
  "permission.diffToggle": "press e to expand or collapse the diff",
  "edit.none": "No user messages to edit.",
  "edit.exitHint": "Press Esc to exit",
  "edit.inputHint": "Enter to submit, Esc to cancel, Shift+Enter for newline",
  "edit.prompt": "Select a message to edit:",
  "tool.executionFailed": "Tool execution failed",
  "session.you": "You",
  "session.assistant": "Assistant",
  "selector.loading": "Loading...",
  "selector.search": "Search",
  "selector.noMatch": 'No match for "{query}"',
  "selector.searchHint":
    "Type to filter · ↑/↓ to navigate · Enter to select · Esc to cancel",
  "selector.navigateHint": "↑/↓ to navigate · Enter to select · Esc to cancel",
  "intro.noModel":
    "No chat model is configured. Run /model to add one, then send your message.",
  "diff.title": "Diff: {file}  +{added} -{removed}",
  "diff.unknownFile": "(unknown file)",
  "diff.hunk": "hunk {current}/{total}",
  "diff.empty": "No changes to display",
  "diff.position": "lines {start}-{end} of {total}",
  "diff.hint": "Up/Down scroll · PgUp/PgDn page · n/p hunk · Esc close",
  "palette.title": "Commands",
  "notify.turnComplete": "TNT finished the turn",
  "palette.filter": "type to filter",
  "palette.empty": "No command matches that filter",
  "palette.hint": "Up/Down to choose, Enter to run, Esc to close",
  "quiz.typeAnswer": "Type answer, Enter submit",
  "quiz.hint":
    "Enter to select · Up/Down to navigate · Tab to switch questions · Esc to cancel",
  "quiz.hintMulti":
    "Space to toggle · Enter to submit · Up/Down to navigate · Tab to switch questions · Esc to cancel",
  "quiz.other": "Other",
  "quiz.otherHint": "type your answer",
  "quiz.selectAtLeastOne": "Select at least one option",
  "quiz.cancelled": "User canceled the question",
  "mcp.none": "No servers configured",
  "mcp.hubOpened": "Opened MCP servers hub in browser",
  "tool.willCall": "Will call {name}",
  "ui.todoMore": "… {count} more",
  "language.changed": "Language set to {locale}",
  "voice.listHeader": "Local voice models (downloaded on demand):",
  "voice.modelLine": "{mark} {id} - {sizeMb} MB [{state}]{recommended}",
  "voice.stateDownloaded": "downloaded",
  "voice.stateMissing": "not downloaded",
  "voice.recommendedSuffix": " (recommended)",
  "voice.selected": "Selected: {model}",
  "voice.downloading":
    "Downloading {model} ({sizeMb} MB) into ~/.tnt/.utils/voice-models/{model}...",
  "voice.progress": "  {file}: {percent}%",
  "voice.selectedModel": "Selected local voice model: {model}",
  "voice.deleted": "Deleted local voice model: {model}",
  "voice.notDownloaded": "Model {model} is not downloaded.",
  "voice.unknownAction":
    "Unknown voice action: {action}. Use: list, download <model>, use <model>, delete <model>",
  "voice.unknownModel": "Unknown voice model: {model}. Available: {models}",
  "voice.usageDownload": "Usage: tnt voice download <model>. Models: {models}",
  "voice.usageUse": "Usage: tnt voice use <model>",
  "voice.usageDelete": "Usage: tnt voice delete <model>",
};

export type TranslationKey = keyof typeof en;

const zhCN: Record<TranslationKey, string> = {
  "cli.invalidRemoteUrl": "远程 URL 无效：{message}",
  "cli.modelFlagRemoved":
    "错误：--model 不再从 hub 加载模型；请改为在助手配置文件中添加模型",
  "cli.mcpFlagRemoved":
    "错误：--mcp 不再从 hub 加载服务；请改为在助手配置文件中添加 MCP 服务器",
  "cli.requestTimeoutRequiresPrint":
    "错误：--request-timeout 只能与 -p/--print 一起使用",
  "cli.permissionFlagsWithMode":
    "错误：{flags} 不能与 {mode} 模式同时使用，该模式使用自己的工具策略",
  "lsp.noInitializeResponse": "语言服务器未响应 initialize",
  "subagent.depthOverflow": "委派层级溢出：父级深度为 {depth}。",
  "subagent.modelUnavailable": "模型或 LLM API 不可用",
  "power.lowBatteryWarning":
    "电量低（{percent}%）：并发已受限，重任务已暂停。请接通电源以恢复正常限制。",
  "power.criticalBatteryWarning":
    "电量严重不足（{percent}%）：自主目标已暂停，并发已受限。请立即接通电源。",
  "stream.contextLengthExceededAfterCompactions":
    "经过 {count} 次压缩后仍超出上下文长度：{reason}",
  "stream.providerRefusedRequest": "服务提供方拒绝了该请求",
  "plugins.dependencyNotAllowed":
    "{id} 依赖 {reference}，但 {marketplace} 不允许依赖 {target}",
  "plugins.unrecognizedMarketplaceSource":
    "无法识别的插件市场来源：{value}。可用形式：{kinds}，或 owner/repo。",
  "services.llmInitWithSource": "初始化 {source} 模型失败",
  "services.modelServiceNotInitialized": "ModelService 未初始化：缺少助手数据",
  "services.invalidModelIndex": "无效的模型索引：{index}。可用模型：0-{max}",
  "services.llmInitSelected": "初始化所选模型失败",
  "services.noModelHeadless": "无头模式未指定模型；请在 config.yaml 中配置",
  "services.noConfigPathForReload": "没有可用于重新加载的配置路径",
  "services.agentNotMarkdown": "无法从 {path} 加载智能体：不是 Markdown 文件",
  "services.agentLoadFailed": "无法从 {path} 加载智能体：{message}",
  "services.serveUnauthorized": "需要有效的服务令牌。",
  "services.updateVersionUnavailable": "更新没有目标版本",
  "services.updateVersionInvalid": "安装程序的发布版本无效：{version}",
  "services.noChatModelAtIndex":
    "索引 {index} 处没有聊天模型（共有 {count} 个）",
  "services.modelConfig.nameRequired": "必须提供 name",
  "services.modelConfig.modelRequired": "必须提供 model",
  "services.modelConfig.providerRequired": "必须提供 provider",
  "services.modelConfig.apiKeyString": "apiKey 必须是字符串",
  "services.modelConfig.apiBaseInvalid": "apiBase 必须是有效的 URL",
  "services.modelConfig.rolesInvalid": "roles 必须是以下值的子集：{roles}",
  "services.modelConfig.contextLengthInvalid": "contextLength 必须是正整数",
  "services.modelConfig.useResponsesApiBoolean": "useResponsesApi 必须是布尔值",
  "services.modelConfig.nameExists": "已存在名为“{name}”的模型",
  "services.modelConfig.noModelNamed": "{path} 中没有名为“{name}”的模型",
  "services.modelConfig.noConfigFile": "{path} 处没有配置文件",
  "services.modelConfig.parseFailed": "config.yaml 无法解析：{reason}",
  "services.modelConfig.providerUnsupported": "不支持“{provider}”这个 provider",
  "services.noWorktreeAt": "{path} 处没有工作树",
  "cmd.loop":
    "定时执行：/loop every 20 minutes <提示词>、/loop 0 9 * * * <提示词>、/loop、/loop off",
  "cmd.ide":
    "JetBrains IDE \u96c6\u6210\uff1a/ide\uff08\u72b6\u6001\uff09\u3001/ide connect jetbrains\uff08\u6865\u63a5\u5185\u7f6e MCP Server\uff09\u3001/ide tools <server>\u3001/ide diagnostics <\u6587\u4ef6>",
  "ide.statusHeader": "IDE 集成：",
  "ide.terminalUnknown": "未检测到 IDE 终端（普通 shell）。",
  "ide.jetbrainsMcp": "JetBrains MCP Server：",
  "ide.channelDown":
    "\u4e0d\u53ef\u8fbe\uff08\u8bf7\u786e\u8ba4 JetBrains IDE \u5df2\u542f\u52a8\u5e76\u542f\u7528\u5185\u7f6e MCP Server\uff09",
  "ide.jetbrainsPluginHint":
    "\u5728 JetBrains IDE \u4e2d\u542f\u7528\u5185\u7f6e MCP Server\uff0c\u7136\u540e\u91cd\u65b0\u6267\u884c /ide\u3002IntelliJ IDEA\u3001WebStorm\u3001PyCharm \u7b49 JetBrains IDE \u5747\u9002\u7528\u3002",
  "ide.lspChannel": "LSP（静态报错）：",
  "ide.serversRunning": "{count} 个语言服务器运行中",
  "ide.lspNone": "无语言服务器（由插件声明）",
  "ide.dynamicHint":
    "动态报错：通过 Bash 与后台任务（/jobs）运行应用或测试，transcript 会捕获 stderr 供 agent 阅读。",
  "ide.vscodeNote":
    "VS Code 的实时 diagnostics 需要扩展端 API；终端进程今天没有开放接口 —— JetBrains MCP 桥和 LSP 栈是当前可用的通道。",
  "ide.unknownConnectTarget": "未知的连接目标：{target}。可选：jetbrains",
  "ide.unknownSubcommand":
    "未知的 /ide 子命令：{sub}。可用：/ide、/ide connect jetbrains、/ide tools <server>、/ide diagnostics <文件>",
  "ide.mcpUnavailable": "本会话未初始化 MCP 服务。",
  "ide.connected": "已连接：",
  "ide.toolsHint": "该 IDE 暴露了 {count} 个工具：",
  "ide.toolsErrorsNote":
    "★ 工具可读取 IDE 的检查/错误 —— 让 agent 调用它们即可获得实时静态报错。",
  "ide.connectFailed":
    "无法连接 {url}。请确认 IDE 已启动且启用了 MCP Server 插件。",
  "ide.serverNotConnected": "服务器“{server}”未连接。请先连接。",
  "ide.serverNoTools": "服务器“{server}”已连接但没有暴露工具。",
  "ide.toolsHeader": "“{server}”上的工具：",
  "automations.titleRequired": "必须提供标题",
  "automations.promptRequired": "必须提供提示词",
  "automations.invalidCron": "无效的 cron 表达式：{expr}",
  "automations.invalidInterval": "间隔必须是 1 到 1000 的整数",
  "automations.invalidDelay": "延迟必须是正的分钟数",
  "automations.invalidOnce": "一次性执行时间必须在未来",
  "automations.noSchedule": "请提供计划：cron、间隔或延迟",
  "automations.notFound": "没有 id 为 {id} 的定时任务",
  "automations.disabledAll": "已停用 {count} 个定时任务",
  "automations.disabledOne": "已停用 {id}",
  "automations.missingPrompt": "请补充提示词：/loop <计划> <提示词>",
  "automations.invalidEvery": "间隔至少为 1",
  "automations.invalidSchedule":
    "无法识别的计划：{spec}。可用 every 20 minutes、五段式 cron 表达式，或纯分钟数。",
  "automations.created": "已创建。到点后会自动在本会话中执行。",
  "automations.nextUnknown": "下次执行时间未知",
  "automations.listEmpty":
    "暂无定时任务。用 /loop every 20 minutes <提示词> 创建。",
  "automations.listTitle": "定时任务：",
  "automations.paused": "已暂停",
  "automations.retrying": "重试中（第 {attempt} 次）{at}",
  "automations.stopHint":
    "停止当前回合不会停止这些定时任务；用 /loop off <id> 停止某一个。",
  "services.cannotEnterWorktree": "无法进入 {path}：{message}",
  "services.pluginNotInstalled": "插件未安装：{name}",
  "plugins.manifestNotObject": "插件市场清单必须是一个对象",
  "plugins.manifestNoName": "插件市场清单缺少 name",
  "plugins.manifestImpersonates": "插件市场名称冒充官方目录：{name}",
  "plugins.manifestNameMismatch":
    "插件市场声明为 {name}，但添加时名为 {expected}",
  "plugins.manifestNoOwner": "插件市场清单缺少 owner",
  "plugins.manifestPluginsNotList": "插件市场的 plugins 必须是列表",
  "plugins.manifestEntryNotObject": "插件市场中的插件条目不是对象",
  "plugins.manifestEntryNeedsNameAndSource":
    "插件市场条目需要同时提供 name 与 source",
  "plugins.manifestNotFound": "未找到插件市场清单：{path}",
  "plugins.manifestOfficialOnly": "插件市场 {name} 只能由官方组织提供",
  "ui.imageTooLarge": "图片大小 {size}MB 超过允许的上限 {max}MB",
  "ui.tooManyImages": "最多只能添加 {count} 张图片",
  "ui.imageMemoryLimit":
    "添加图片会超出总内存上限。当前用量：{current}MB，上限：{max}MB",
  "tools.patchOutsideWorkspace":
    "ApplyPatch 只能写入工作区内部；'{path}' 在工作区之外。",
  "tools.couldNotReadPatch": "无法读取补丁：{message}",
  "tools.authRequired": "错误：需要身份验证",
  "tools.reportFailureStatus": "上报失败时出错：{status} {detail}",
  "tools.reportFailure": "上报失败时出错：{message}",
  "tools.setStatusFailedStatus": "设置状态失败：{status} {detail}",
  "tools.setStatusFailed": "设置状态失败：{message}",
  "tools.modelServiceUninitialized": "模型服务尚未初始化",
  "tools.filepathMustBeString": "filepath 必须是字符串",
  "tools.contentMustBeString": "新文件内容必须是字符串",
  "tools.editRebaseUnavailable":
    "文件在此编辑等待批准期间发生变化，且原始替换内容不可用。请重新读取后再编辑。",
  "tools.editRebaseFailed":
    "文件在此编辑等待批准期间发生变化，已批准的替换无法重放。{reason}\n当前上下文：\n{context}\n请根据上面的当前上下文重新发送编辑。",
  "tools.editReapplied": "已将批准的编辑重放到当前文件内容，外部改动已保留。",
  "tools.writeChangedSinceSeen":
    "{path} 在读取后发生变化。当前内容如下；请把它包含在完整文件中重新发送，不必再次调用 Read。\n{content}",
  "tools.patchRebaseFailed":
    "文件在补丁执行前发生变化，补丁块已无法应用。{reason}\n当前上下文：\n{context}\n请根据当前内容重新发送补丁。",
  "tools.commandArgRequired": "command 参数必填，且必须是非空字符串",
  "plugins.unsafeMarketplaceName": "不安全的插件市场名称：{name}",
  "plugins.pathOutsideCache": "拒绝操作插件市场缓存之外的路径：{path}",
  "plugins.corruptedRegistry": "插件市场注册表已损坏 {file}：{message}",
  "plugins.installLocationAbsolute": "installLocation 必须是绝对路径：{path}",
  "plugins.notAPluginId": "不是有效的插件 id：{id}",
  "plugins.couldNotFetch": "无法获取插件市场：{reason}",
  "plugins.noAttemptMade": "未尝试获取",
  "plugins.npmPackFailed": "npm pack 失败（{pkg}）：{reason}",
  "plugins.npmPackNoArchive": "npm pack 未产出归档：{pkg}",
  "plugins.couldNotUnpack": "无法解包 {archive}：{reason}",
  "plugins.gitMissingGithub": "未安装 git，无法获取 github 插件市场",
  "plugins.gitMissingGit": "未安装 git，无法获取 git 插件市场",
  "plugins.noMarketplace": "未找到名为 {name} 的市场",
  "plugins.marketplaceNotFetched": "市场 {name} 尚未抓取；请重新添加以刷新",
  "plugins.marketplaceHasNoPlugin":
    "市场 {marketplace} 中没有名为 {plugin} 的插件",
  "plugins.sourceMissing": "插件来源 {source} 在市场 {marketplace} 中不存在",
  "plugins.needsGit": "插件 {id} 需要安装 git 并加入 PATH",
  "plugins.subdirMissing": "插件 {id} 声明的子目录 {path} 在仓库中不存在",
  "plugins.unsupportedSource":
    "不支持的插件来源 {source}；支持的形式为相对路径、github:<owner>/<repo>、git:<url>、url:<git-url> 与 npm:<package>",
  "plugins.unsupportedSourceType": "不支持的插件来源类型 {type}",
  "plugins.npmNeedsPackage": "npm 插件来源需要 package",
  "plugins.githubNeedsRepo": "github 插件来源需要 repo",
  "plugins.urlNeedsUrl": "url 插件来源需要 url",
  "plugins.zipInvalid": "插件 ZIP 无效：{reason}",
  "plugins.zipUnsafePath": "归档路径或文件类型不安全：{path}",
  "plugins.zipNeedsHttps": "插件 ZIP 下载必须使用 HTTPS，且不能内嵌凭据",
  "plugins.zipNeedsChecksum": "插件 ZIP 来源必须提供 SHA-256 校验值",
  "plugins.zipChecksumMismatch": "插件 ZIP 的 SHA-256 校验值不一致",
  "plugins.zipTooLarge": "插件 ZIP 超过下载或解压上限",
  "plugins.zipEmpty": "插件 ZIP 响应没有内容",
  "plugins.zipManifestMismatch": "插件 ZIP 必须包含 {name} 的有效清单",
  "plugins.gitSubdirNeedsUrlAndPath": "git-subdir 插件来源需要 url 与 path",
  "plugins.pipUnsupported": "不支持 Python 包插件",
  "plugins.dependencyCycle": "依赖环：{path}",
  "services.apiClientUnavailable": "API 客户端不可用",
  "services.configUnavailable": "配置不可用",
  "services.configUnavailableForMcp": "MCP 服务不可用：配置缺失",
  "mcp.serversFailedToLoad": "MCP 服务器加载失败：\n{errors}",
  "mcp.serverNotConfigured": "配置中未找到服务器 {server}",
  "config.noModels": "所配置的助手中没有模型",
  "config.noChatModels": "所配置的助手中没有具备 chat 角色的模型",
  "config.llmInitFailed": "初始化 LLM 失败。请检查你的配置。",
  "config.hubRemoved": 'Hub 包加载已被移除，无法从 hub 加载 "{slug}"。',
  "config.ruleFileReadFailed": '无法读取规则文件 "{spec}"：{message}',
  "cli.readonlyAutoConflict": "不能同时使用 --readonly 与 --auto。",
  "config.failedToLoadConfig": "加载配置失败",
  "ui.ttyLess":
    '无法在无 TTY 的环境中启动 TUI：交互模式需要终端。\n非交互使用请加 -p 参数：\n  tnt -p "你的提示词"',
  "ui.rawModeRequired":
    '终端不支持交互界面所需的 raw 模式。\n无头模式请加 -p 参数：tnt -p "你的提示词"',
  "ui.remoteTtyLess": "无法在无 TTY 的环境中启动远程 TUI：交互模式需要终端。",
  "ui.jumpToLatest": "↓ 跳转到最新消息 · Ctrl+End",
  "ui.remoteRawMode": "终端不支持交互界面所需的 raw 模式。",
  "auto.denied": "Auto 模式已拦截该操作：{reason}",
  "auto.fallback": "Auto 模式连续拦截了太多操作；这一项需要你决定。",
  "auto.unavailable": "Auto 模式分类器不可用；这一项需要你决定。",
  "startup.trustTitle": "本项目的配置想要应用其设置、hooks 和 MCP server：",
  "startup.trustQuestion": "信任本项目的配置吗？[y/N]",
  "startup.trustGranted": "已信任本项目的当前配置。",
  "tools.globNeedsPattern": "Glob 需要一个模式：空模式会列出整棵树。",
  "tools.globNeedsRipgrep":
    "Glob 使用 ripgrep (rg) 列出文件，但它未安装。请改用 List 查看单个目录，或安装 rg。",
  "tools.unknownAgentTypeWithList":
    "未知的智能体类型：{name}。可用智能体：{agents}",
  "tools.unknownAgentType": "未知的智能体类型：{name}",
  "workflow.invalidName":
    '无效的 workflow 名称 "{name}"：只能用字母、数字、"."、"_"、"-"，且以字母或数字开头。',
  "workflow.metaNameMismatch":
    'Workflow meta.name "{metaName}" 与文件名 "{name}.ts" 不一致；请改名其一。',
  "workflow.noSessionModel": "未配置会话模型，无法派发 workflow 智能体。",
  "workflow.unknownAgentType":
    '未知的 workflow agentType "{name}"。可用智能体：{agents}。',
  "workflow.unknownModel":
    '未知的 workflow 模型 "{name}"：没有配置的模型与该名称或 id 匹配。',
  "workflow.noActiveSession": "没有活动会话，无法派发 workflow 智能体。",
  "workflow.unsupportedIsolation":
    '不支持的 workflow isolation "{isolation}"：只支持 "worktree"。',
  "workflow.agentFailed": "Workflow 智能体失败。",
  "workflow.needsScript": "Workflow 需要 script，或已保存 workflow 的名称。",
  "workflow.noSaved":
    '.tnt/workflows 与 ~/.tnt/workflows 中都没有名为 "{name}" 的已保存 workflow。',
  "workflow.positiveNumber": "Workflow {field} 必须是正数。",
  "workflow.scriptChanged":
    "已保存的 workflow 在批准后发生了变化；请重新检查更新后的脚本并再次确认后再运行。",
  "tools.noActiveParentSession": "当前没有活动父会话。",
  "tools.noActiveSession": "未找到活动会话",
  "tools.summonTeamNoActiveTeam":
    "未能确定名册。可用 team 参数指定，或用 /team <名称> 激活。可用名册：{available}。",
  "tools.summonTeamUnknownTeam":
    '没有名为 "{name}" 的名册。可用名册：{available}。',
  "tools.summonTeamNoLead":
    "团队 {team} 没有领队，无法召集。请修正名册，使恰好一名成员带有 lead: true。",
  "tools.summonTeamUnresolvedLead": "无法解析团队 {team} 的领队 {name}。",
  "tools.summonTeamFailed": "团队 {team} 的领队在汇报前失败：{message}",
  "tools.summonTeamUnknownMode":
    '未知的运行模式 "{mode}"。请使用 auto、parallel 或 serial。',
  "tools.summonTeamUnknownMember":
    '团队成员 "{name}" 不是团队 {team} 中可派发的成员。成员：{members}。',
  "tools.summonTeamNoMembers":
    "没有可运行的成员。请指定 {team} 的至少一名成员，或省略 members 以运行所有非领队成员。",
  "tools.summonTeamTooManyMembers":
    "请求了 {count} 名成员，但一次团队运行最多派发 {max} 名。",
  "tools.summonTeamWorkflowFailed":
    "{team} 团队的 workflow 运行失败：{message}",
  "tools.summonTeamPlanTitle":
    "SummonTeam：{team}（{mode}），经生成的 workflow 脚本运行",
  "tools.summonTeamPlanLegacyTitle":
    "SummonTeam：{team}（{mode}），经旧版领队派发运行（TNT_TEAM_LEGACY=1）",
  "tools.summonTeamPlanMembers": "本次范围内的成员：{members}",
  "tools.summonTeamPlanLead":
    "领队 {lead} 负责规划（auto）并汇总最终报告；成员报告只留在脚本变量里。",
  "tools.summonTeamPlanLimits":
    "并发：{concurrency}，最多智能体：{maxAgents}。预算上限：{budget}。",
  "tools.summonTeamPlanNoBudget":
    "未设置（可用 TNT_TEAM_BUDGET_USD / TNT_TEAM_BUDGET_TOKENS 设置；智能体数量上限仍然生效）",
  "tools.summonTeamPlanFrozen":
    "成员在运行期间不能互发消息；设置 TNT_TEAM_LEGACY=1 可恢复领队驱动派发与成员 brief。",
  "tools.assignTeamModelMemberRequired": "分配模型需要团队成员的名称。",
  "tools.assignTeamModelNoActiveTeam":
    "当前没有活动团队：请先激活团队，再为成员分配模型。",
  "tools.assignTeamModelUnknownMember":
    '团队成员 "{member}" 不在活动团队 "{team}" 中。成员：{members}。',
  "tools.assignTeamModelModelRequired":
    "为 {member} 分配模型需要提供模型名称。",
  "tools.assignTeamModelUnknownModel":
    '未知模型 "{model}"。已配置的模型：{models}。',
  "tools.assignTeamModelNoModels": '未知模型 "{model}"。当前没有配置任何模型。',
  "subagent.teamMemberTimeout": "团队成员 {name} 在 {minutes} 分钟后超时。",
  "subagent.teammateIdleBlocked": "TeammateIdle 阻止完成的次数过多。",
  "compaction.summaryEmpty": "压缩摘要为空",
  "compaction.exceedsBudget": "压缩请求超出可用的上下文预算",
  "compaction.noSummarizer":
    "压缩没有摘要器：请传入 options.summarize 来写入摘要。",
  "config.failedToLoadConfigWithReason": "加载配置失败：{reason}",
  "config.failedToLoadConfigDetails": "加载配置失败：\\n{details}",
  "mcp.toolNotFoundOnServer": "在 {server} 上未找到工具 {name}",
  "mcp.toolNotFound": "未找到工具 {name}",
  "composer.historySearchHint":
    '历史搜索 "{query}" · {current}/{total} · ctrl+f 下一条 · 回车选中 · esc 取消',
  "composer.placeholder": "输入内容，@ 引用上下文，/ 打开命令，! 执行 shell",
  "composer.placeholderRemote": "输入内容，/ 打开命令，! 执行 shell",
  "composer.interruptHint": "esc 中断",
  "composer.voiceRecording":
    "● [{wave}] {time} 录音中 · ctrl+space 停止 · esc 取消",
  "composer.voiceTranscribing": "正在转写语音…",
  "composer.queuedHint": "{count} 条待发送 · ctrl+x 移除 · ctrl+r 编辑",
  "selection.copiedLines": "已复制 {count} 行",
  "selection.copiedLine": "已复制 1 行",
  "selection.copyEmpty": "没有可复制的内容",
  "selection.copyFile": "这里没有剪贴板，选区已写入 {path}",
  "selection.copyFailed": "复制失败",
  "selection.pasteEmpty": "剪贴板为空",
  "selection.pasteFailed": "粘贴失败",
  "selection.menuCopy": "复制",
  "selection.menuPaste": "粘贴",
  "selection.menuSelectAll": "全选",
  "commands.noMatches": "没有匹配的命令",
  "cmd.help": "显示帮助信息",
  "cmd.clear": "清空对话历史",
  "cmd.update": "更新 TNT",
  "cmd.theme": "选择界面主题（实时预览）",
  "theme.title": "主题",
  "theme.subtitle": "选择与终端最匹配的文字样式",
  "theme.auto": "自动（跟随终端）",
  "theme.dark": "深色模式",
  "theme.light": "浅色模式",
  "theme.darkColorblind": "深色模式（色盲友好）",
  "theme.lightColorblind": "浅色模式（色盲友好）",
  "theme.darkAnsi": "深色模式（仅 ANSI 颜色）",
  "theme.lightAnsi": "浅色模式（仅 ANSI 颜色）",
  "theme.custom": "新建自定义主题…",
  "theme.syntaxLine": "语法主题：{name}（{action}）",
  "theme.syntaxDisable": "ctrl+t 关闭",
  "theme.syntaxEnable": "ctrl+t 开启",
  "theme.footer": "Enter 选择 · Esc 取消",
  "cmd.info": "显示当前会话信息",
  "cmd.model": "切换可用的对话模型",
  "cmd.think": "设置或查看本次会话的推理深度",
  "cmd.vim": "开关输入框的 vim 按键（/vim on|off）",
  "vim.enabled": "已开启 vim 按键。Esc 退出插入模式，i、a、o 继续输入。",
  "vim.disabled": "已关闭 vim 按键，输入方式保持不变。",
  "vim.invalid": "未知的 vim 设置：{value}。请使用 /vim on 或 /vim off。",
  "cmd.debug": "查看调试会话与程序暂停位置（/debug）",
  "debug.none": "当前没有调试会话。",
  "ui.vimInsertMode": "-- 插入 --",
  "ui.vimNormalMode": "-- 普通 --",
  "cmd.brief":
    "在代理行动前，为每条用户消息生成目标简报（/brief on|off|status）",
  "brief.on": "简报已开启。目标、约束、验收信号和引用会放在你的消息之前发送。",
  "brief.off": "简报已关闭。消息将原样发送。",
  "brief.statusOn": "简报：开启",
  "brief.statusOff": "简报：关闭（消息原样发送）",
  "brief.lastBrief": "上一条用户消息的简报：",
  "brief.noMessage": "当前会话还没有用户消息。",
  "brief.noBrief": "上一条消息没有简报：它是命令、太短，或没有可提取的内容。",
  "brief.usage": "用法：/brief on|off|status",
  "brief.saveFailed": "无法保存简报设置：{message}",
  "cmd.mcp": "管理 MCP 服务器连接",
  "cmd.mcpListHeader": "已配置的 MCP 服务器：",
  "cmd.mcpListUnknown": "（未知）",
  "cmd.mcpListHint": "用 /mcp market 浏览注册表。",
  "loop.toolFailureNotice":
    "{tool} 工具已连续失败 {count} 次（最近错误：{error}）。不要重试同样的调用：修改输入、换用其他工具，或把阻塞点报告给用户。",
  "cmd.init": "创建 AGENTS.md 文件",
  "cmd.compact": "把对话历史压缩成摘要",
  "cmd.resume": "恢复之前的一次会话",
  "cmd.fork": "从当前历史派生一个新会话",
  "cmd.tree": "浏览会话树，从某个条目继续或在其上分支",
  "cmd.title": "设置当前会话标题",
  "cmd.goal": "设置当前会话目标",
  "cmd.plugins": "列出已安装插件及其贡献的内容",
  "cmd.rename": "重命名当前会话",
  "cmd.exit": "退出对话",
  "cmd.jobs": "列出后台任务",
  "cmd.tasks": "在同一面板显示待办、后台任务、团队任务与委托运行",
  "cmd.cost": "显示本会话的上下文、缓存、输出与费用",
  "cmd.usage": "查看 token 用量、花费与每日热力图",
  "usage.title": "用量统计",
  "usage.empty": "还没有用量记录，先运行一轮对话。",
  "usage.windowLine":
    "最近 {days} 天：{tokens} tokens，{cost}，{requests} 次请求{unpriced}",
  "usage.unpricedInline": "（{count} 次无价格）",
  "usage.heatmapTitle": "每日活跃（最近 {weeks} 周：{from} 至 {to}）",
  "usage.heatmapLegend": "少 {glyphs} 多",
  "usage.heatmapCaption":
    "从上到下每行对应周一至周日，每个字符是一个本地自然日。",
  "usage.sessionsTitle": "按会话（花费最高的 {shown} / {total} 个）",
  "usage.table.session": "会话",
  "usage.table.model": "模型",
  "usage.table.requests": "请求数",
  "usage.table.tokens": "Token 数",
  "usage.table.cost": "花费",
  "usage.unknownSession": "未知会话",
  "usage.moreSessions": "……另有 {count} 个会话",
  "usage.modelsTitle": "按模型",
  "usage.moreModels": "……另有 {count} 个模型",
  "usage.unpricedNote": "{count} 次请求的模型没有价格，费用按 $0 计。",
  "usage.localNote": "本地账本：{path}（不会上传）",
  "cmd.sessions": "显示全部会话",
  "cmd.subagents": "显示由当前会话派生的子代理会话",
  "cmd.workflow": "运行已保存的 workflow，或停止运行中的一个",
  "cmd.workflows": "列出 workflow 运行与已保存的 workflow",
  "cmd.back": "从子代理会话返回其父会话",
  "cmd.parent": "/back 的别名",
  "cmd.todos": "列出当前会话的待办项",
  "cmd.skills": "列出全部可用技能",
  "cmd.importSkill": "从 URL 或名称导入技能到 ~/.tnt/skills",
  "cmd.export": "把会话导出为 JSON；/export html 导出一个 HTML 页面",
  "cmd.import": "从 JSON 文件导入会话",
  "cmd.diff": "显示远端环境的当前 diff",
  "cmd.apply": "把当前 diff 应用到本地工作区",
  "files.noMatches": "没有匹配的文件",
  "interrupted.notice": "已中断 · 部分回复已保留 · 定时任务与后台任务继续运行",
  "action.thinking": "思考中…",
  "action.background": "ctrl+b 放到后台",
  "action.compacting": "正在压缩历史",
  "ui.reasoningFolded": "思考中…",
  "ui.reasoningFoldedHint": "思考过程  点击展开",
  "status.think": "思考",
  "think.current": "推理深度：{depth}",
  "think.set": "本次会话推理深度已设为 {depth}",
  "think.off": "关闭",
  "think.default": "默认",
  "thought.level.off": "关闭",
  "thought.level.low": "低",
  "thought.level.medium": "中",
  "thought.level.high": "高",
  "thought.level.xhigh": "极高",
  "thought.level.max": "最高",
  "think.invalid":
    "未知深度 '{value}'。可选值：off、low、medium、high、xhigh、max、default（也可写 关闭/低/中/高/极高/最高/默认）",
  "status.cost": "费用",
  "status.unpriced": "条未定价",
  "status.cache": "缓存",
  "status.tools": "工具",
  "status.steps": "步",
  "status.turnCost": "本轮",
  "status.balance": "余额",
  "status.prefix": "前缀",
  "status.cacheExtended": "仅追加",
  "status.cacheMoved": "已失效",
  "status.exit": "ctrl+c 退出",
  "status.noModel": "无模型 · /model",
  "mcp.failed": "MCP 服务器连接失败：{servers}",
  "mcp.failedHint": "输入 /mcp 查看详情。",
  "session.empty": "没有找到历史会话。输入 tnt 开始新会话。",
  "session.loading": "正在加载会话...",
  "session.recent": "最近的会话",
  "session.local": "（本地）",
  "session.remote": "（远程）",
  "session.pressEsc": "按 Esc 退出",
  "session.navigate": "↑/↓ 移动，Enter 选择，Esc 退出",
  "subagent.empty": "本次会话还没有子代理记录。",
  "subagent.parentInputMessageRequired": "父代理输入请求必须包含消息。",
  "realm.unknownParent": "不能从不存在的 realm {realm} 创建子 realm。",
  "realm.serviceConflict": "服务 {key} 已在 realm {realm} 由 {owner} 提供。",
  "subagent.title": "子代理会话（{count}）",
  "subagent.unlabeled": "子代理",
  "subagent.breadcrumb": "子代理：{type}",
  "subagent.readOnly":
    "会话记录。父代理可通过 SendMessage 续聊；输入 /back 返回父会话。",
  "subagent.selectorTitle": "子代理会话",
  "subagent.loading": "正在加载子代理会话...",
  "subagent.noParent": "当前会话不是子代理会话。",
  "subagent.tree.initializing": "正在初始化...",
  "subagent.tree.waitingInput": "等待父代理输入",
  "subagent.tree.done": "已完成",
  "subagent.tree.cancelled": "已取消",
  "subagent.tree.failed": "失败",
  "subagent.tree.background": "正在后台运行",
  "subagent.tree.toolUseOne": "{count} 次工具调用",
  "subagent.tree.toolUses": "{count} 次工具调用",
  "subagent.tree.tokens": "{count} 个 token",
  "subagent.tree.finishedOne": "1 个子代理已完成",
  "subagent.tree.finishedMany": "{count} 个子代理已完成",
  "subagent.tree.failedCount": "{count} 个失败",
  "compaction.boundary": "上下文已压缩",
  "compaction.done": "上下文压缩完成。",
  "compaction.cancelled": "已取消压缩。",
  "compaction.failed": "压缩失败：{error}",
  "setup.intro":
    "发送第一个请求前需要先配置模型服务。回答这四个问题不会向任何服务发送数据。",
  "setup.title": "模型配置",
  "setup.selectProtocol":
    "选择接口协议，而不是厂商；任何兼容该协议的服务都可以使用。",
  "setup.protocolRequired": "请先选择协议。",
  "setup.protocolInstructions": "↑/↓ 选择 · 回车确认 · Esc 取消",
  "setup.baseUrlPrompt": "请输入该接口的 base URL（末尾斜杠可有可无）。",
  "setup.apiKeyPrompt": "请输入 API 密钥。密钥会写入配置文件，仅当前用户可读。",
  "setup.modelPrompt": "请输入模型名称。可用空格分隔一次添加多个模型。",
  "setup.confirm": "回车确认 · Esc 取消",
  "setup.modelInstructions": "输入以筛选 · ↑/↓ 选择 · 回车确认 · Esc 取消",
  "setup.loadingModels": "正在获取模型列表...",
  "setup.modelsFound": "模型（{count}）",
  "setup.modelsMatched": "匹配 {count} 个，共 {total} 个模型",
  "setup.noMatchingModels": "没有匹配的模型，按回车使用输入的名称。",
  "setup.modelsMore": "还有更多模型，继续输入可缩小范围。",
  "setup.saving": "正在保存...",
  "setup.saveFailed": "保存模型失败：{reason}",
  "setup.invalidBaseUrl": "请输入有效的 http(s) URL。",
  "setup.modelRequired": "模型名称不能为空。",
  "setup.protocol": "协议",
  "setup.baseUrl": "接口地址",
  "setup.apiKey": "API 密钥",
  "setup.model": "模型名称",
  "setup.apiKeyRequired": "API 密钥不能为空。",
  "setup.invalidProtocol": "请输入 1 到 {count} 之间的数字。",
  "setup.saved": "配置文件已写入 {path}",
  "setup.openrouterNoKey": "OpenRouter 没有返回密钥。",
  "setup.openrouterFailed": "OpenRouter 返回 HTTP {status}。",
  "setup.bedrock": "正在使用 AWS Bedrock（检测到 TNT_USE_BEDROCK）",
  "setup.browserLoginCancelled": "浏览器登录已取消。",
  "setup.browserLoginTimedOut": "浏览器登录未能及时完成。",
  "setup.browserLoginWaiting": "正在浏览器中打开登录页，完成登录后继续。",
  "setup.browserLoginUrl": "浏览器没有自动打开，请手动打开此页面登录：",
  "language.title": "语言",
  "skills.unknown": "未知技能“{name}”。运行 /skills 查看列表。",
  "skills.none": "没有找到技能。把技能放在 .tnt/skills 或 .claude/skills 下。",
  "skills.explicitOnly": "仅显式调用",
  "skills.browser.title": "技能（{count}）",
  "skills.browser.searchLabel": "搜索：",
  "skills.browser.loading": "正在加载技能...",
  "skills.browser.hints":
    "↑/↓ 移动 · Enter 运行 · Space 启用/停用 · 输入筛选 · Esc 返回",
  "skills.browser.disabledRun": "技能“{name}”已停用。按 Space 启用。",
  "skills.browser.warnings":
    "有 {count} 条技能扫描警告。运行 /skills list 查看详情。",
  "skills.diagnosticsHeader": "技能扫描警告：",
  "skills.duplicateDiagnostic":
    "技能“{name}”（{loser}）未加载：名称已被 {winner} 占用，搜索顺序靠前的路径生效。",
  "skills.symlinkDiagnostic":
    "技能“{name}”（{path}）指向技能目录之外的 {target}。",
  "tree.title": "会话树",
  "tree.hint": "↑/↓ 移动 · Enter 从此处继续 · d 从此处派生 · Esc 关闭",
  "tree.loading": "正在读取会话树...",
  "tree.empty": "这个会话还没有任何条目。",
  "tree.current": "当前",
  "tree.compaction": "压缩摘要",
  "tree.branchSummary": "分支摘要",
  "tree.noSession": "这个会话没有可分支的存档。",
  "tree.unknownEntry": "会话中没有条目 {id}。",
  "tree.noSummarizer": "没有可用的模型来总结被离开的分支。",
  "tree.busy": "请等当前回合结束后再在会话树中移动。",
  "tree.changedOnDisk": "会话在磁盘上已被改动，请重新打开后再移动。",
  "tree.missingEntry": "该条目已不在会话中。",
  "tree.leased": "另一个 TNT 进程正打开着这个会话。",
  "tree.changedDuringSummary": "写分支摘要期间会话发生了变化，因此没有移动。",
  "tree.switched": "已从该条目继续，摘要了 {count} 个条目。",
  "tree.switchedBare": "已从该条目继续。",
  "tree.derived": "在此处发送新消息会开一条新分支，原来的分支仍留在会话里。",
  "tree.summaryMissing": "已移动，但分支没有生成摘要：{error}",
  "tree.moveFailed": "在会话树中移动失败：{error}",
  "session.forkFailed": "创建 fork 命令失败：{error}",
  "session.titleUsage": "请提供标题。用法：/title <标题>",
  "session.titleUpdated": '会话标题已更新为："{title}"',
  "session.titleFailed": "更新标题失败：{error}",
  "session.goalUsage": "未设置目标。用法：/goal <目标>，或 /goal clear 清除。",
  "session.currentGoal": "当前目标：{goal}",
  "session.goalCleared": "目标已清除",
  "session.goalSet": "目标已设置：{goal}",
  "session.saveFailedStatus": "保存失败：{reason}",
  "session.fileNotFound": "文件不存在：{path}",
  "session.invalidFile": "会话文件无效：需要 TNT 导出的合法会话（版本 1）。",
  "plugin.none": "未安装任何插件。",
  "cmd.worktree": "列出、创建和移除受管 worktree",
  "plugin.addMarketplaceHint":
    "添加插件市场：/plugins marketplace add <名称> github:<owner>/<repo>",
  "plugin.installHint": "然后安装：/plugins install <名称>@<市场>",
  "plugin.placeHint":
    "或把插件放在 ~/.tnt/plugins/cache/<市场>/<名称>/<版本> 下。",
  "plugin.marketplacesRegistered": "已注册 {count} 个插件市场",
  "plugin.installedHeader": "已安装插件（{count}）",
  "plugin.installUsage": "用法：/plugins install <名称>[@市场]",
  "plugin.noMarketplace": "没有可用于安装的插件市场。",
  "plugin.uninstallUsage": "用法：/plugin uninstall <名称>[@市场]",
  "plugin.needMarketplace": "尚未注册插件市场，请先添加一个。",
  "plugin.chooseMarketplace": "请指定市场：已注册 {list}。使用 {name}@<市场>",
  "plugin.uninstallDone": "已从注册表移除 {id}，其缓存文件保留待清理。",
  "plugin.uninstallMissing": "没有 {id} 的安装记录。",
  "plugin.installFailed": "无法安装 {reference}：{message}",
  "plugin.installed": "已安装 {id} {version}",
  "plugin.alreadyInstalled": "此前已安装 {id} {version}",
  "plugin.marketplace.empty": "尚未注册插件市场。",
  "plugin.marketplace.added": "已添加市场 {name}，包含 {count} 个插件。",
  "plugin.marketplace.addedReused":
    "已添加市场 {name}，包含 {count} 个插件（复用了本地文件）。",
  "plugin.marketplace.removeHint": "已移除市场 {name}，插件缓存保留待清理。",
  "plugin.marketplace.unknown": "没有名为 {name} 的市场。",
  "plugin.marketplace.addUsage":
    "用法：/plugin marketplace add <名称> <来源> 或 /plugin marketplace add <来源>",
  "plugin.marketplace.addFailed": "添加市场失败：{message}",
  "worktree.notGitRepository":
    "当前目录不是 git 仓库，worktree 需要一个 git 仓库。",
  "worktree.empty": "尚无受管 worktree。",
  "worktree.createHint": "/worktree create [分支名] 创建一个。",
  "worktree.listHeader": "{count} 个受管 worktree：",
  "worktree.dirty": "（有未提交变更）",
  "worktree.sessions": "［{count} 个会话使用］",
  "worktree.created": "worktree 已创建：{path}",
  "worktree.startHint":
    "在该目录启动会话（cd {path}; tnt），或在 VS Code 中打开该文件夹并使用 TNT 面板。",
  "worktree.createFailed": "创建 worktree 失败：{message}",
  "worktree.removeUsage": "用法：/worktree remove <路径> [--force]",
  "worktree.removed": "已移除 worktree：{path}",
  "worktree.removeFailed": "移除 worktree 失败：{message}",
  "worktree.removeHint":
    "/worktree create [分支名] 创建；/worktree remove <路径> [--force] 移除。",
  "mcp.search.usage": "用法：/mcp search <关键词>",
  "mcp.search.header": "在 MCP 注册表中找到 {count} 个服务：",
  "mcp.search.noMatches": "没有匹配“{query}”的 MCP 服务。",
  "mcp.search.failed": "MCP 注册表搜索失败：{message}",
  "mcp.install.usage": "用法：/mcp install <名称>（先用 /mcp search 查询）",
  "mcp.install.done": "已将 {name} 写入 {path}。重启 TNT 后连接。",
  "mcp.install.failed": "安装 {name} 失败：{message}",
  "mcp.sub.search": "搜索公共 MCP 注册表",
  "mcp.sub.install": "按名称从 MCP 注册表安装服务",
  "mcp.sub.remove": "从 mcp.json 移除已配置的 MCP 服务",
  "mcp.sub.enable": "启用已配置的 MCP 服务",
  "mcp.sub.disable": "禁用已配置的 MCP 服务（不删除）",
  "plugin.sub.list": "列出已安装插件及其启用状态",
  "plugin.sub.install": "从插件市场安装插件",
  "plugin.sub.uninstall": "卸载插件",
  "plugin.sub.search": "搜索已注册的插件市场",
  "plugin.sub.enable": "启用已安装插件",
  "plugin.sub.disable": "禁用已安装插件（不卸载）",
  "plugin.sub.marketplace": "管理插件市场",
  "cmd.context": "查看当前会话的上下文占用明细",
  "cmd.permissions": "查看与编辑权限规则和权限模式",
  "cmd.config": "浏览、读取与设置 settings 值",
  "cmd.memory": "列出并查看 memory 与指令文件",
  "cmd.hooks": "列出 hooks 并启用或禁用",
  "cmd.hooks.list": "已配置的 hooks",
  "cmd.agents": "列出内置、markdown 与插件 agents",
  "permissions.sub.list": "按 settings 层列出权限规则",
  "permissions.sub.add": "向用户 settings 添加规则",
  "permissions.sub.remove": "从用户 settings 移除规则",
  "permissions.sub.mode": "查看或切换权限模式",
  "audit.noEntries": "没有记录任何权限决定。",
  "audit.header": "时间  决定  工具  会话  来源  调用",
  "audit.invalidTime": '错误：{option} 需要有效的日期或时间，得到 "{value}"。',
  "config.sub.list": "列出已知 settings 键及其值",
  "config.sub.get": "查看单个 settings 值及其来源",
  "config.sub.set": "设置 settings 值（user 或 project 层）",
  "config.sub.unset": "从某层移除 settings 值",
  "memory.sub.list": "列出 memory 与指令文件",
  "memory.sub.show": "查看 memory 文件内容",
  "memory.sub.enable": "将 memory 文件注入系统提示",
  "memory.sub.disable": "停止注入 memory 文件（文件保留）",
  "hooks.sub.list": "列出来自 settings 与插件的 hooks",
  "hooks.sub.enable": "按列表编号启用 hook",
  "hooks.sub.disable": "按列表编号禁用 hook",
  "skills.sub.list": "列出技能及其启用状态",
  "skills.sub.enable": "按名称启用技能",
  "skills.sub.disable": "按名称禁用技能",
  "agents.sub.list": "列出所有来源的 agents",
  "plugin.enableUsage": "用法：/plugins enable <name>",
  "plugin.disableUsage": "用法：/plugins disable <name>",
  "plugin.enabledDone": "已启用 {name}。将在下个会话（或重载后）加载。",
  "plugin.disabledDone": "已禁用 {name}。仍保持安装，但不会加载。",
  "plugin.enableFailed": "无法更改插件 {name}：{message}",
  "plugin.stateEnabled": "已启用",
  "plugin.stateDisabled": "已禁用",
  "plugin.installSource":
    "将从市场 {marketplace} 安装 {id}。\n  市场来源：{marketplaceSource}\n  插件来源：{pluginSource}",
  "plugin.installConfirmHint":
    "尚未安装任何内容。加 --yes 重新运行以确认：/plugins install {reference} --yes",
  "plugin.installDeclined": "已取消安装，未安装任何内容。",
  "mcp.removeUsage": "用法：/mcp remove <name>",
  "mcp.enableUsage": "用法：/mcp enable <name>",
  "mcp.disableUsage": "用法：/mcp disable <name>",
  "mcp.removeDone": "已从 {path} 移除 MCP 服务 {name}。",
  "mcp.removeMissing": "mcp.json 中没有名为 {name} 的 MCP 服务。",
  "mcp.removeReadOnly":
    "MCP 服务 {name} 只声明在 {path}，TNT 将其视为只读；请编辑该文件移除。",
  "mcp.enableDone": "已在 {path} 启用 MCP 服务 {name}。重启 TNT 后连接。",
  "mcp.disableDone": "已在 {path} 禁用 MCP 服务 {name}。配置保留，但不会连接。",
  "mcp.stateDisabled": "已禁用",
  "mcp.installSource":
    "将从注册表 {registry} 安装 MCP 服务 {name}。\n  {target}",
  "mcp.installConfirmHint":
    "尚未安装任何内容。加 --yes 重新运行以确认：/mcp install {name} --yes",
  "skills.enableUsage": "用法：/skills enable <name>",
  "skills.disableUsage": "用法：/skills disable <name>",
  "skills.enabledDone": "已启用技能 {name}。",
  "skills.disabledDone": "已禁用技能 {name}。文件保留，但不会加载。",
  "skills.notFound":
    "没有名为 {name} 的技能。运行 /skills list 查看已安装技能。",
  "plugin.searchHeader": "找到 {count} 个插件：",
  "plugin.searchNoMatches":
    "没有匹配的插件。/plugins search <关键词> 会搜索所有已注册市场。",
  "plugin.searchTruncated": "仅显示前 30 个；缩小关键词可查看更多。",
  "plugin.usageHint":
    "/plugins 打开浏览器；另有 search、install、marketplace 子命令。",
  "plugins.browser.tabInstalled": "已安装",
  "plugins.browser.tabDiscover": "发现",
  "plugins.browser.tabMarketplaces": "市场",
  "plugins.browser.tabErrors": "错误",
  "plugins.browser.tabStats": "统计",
  "plugins.browser.tabServices": "服务",
  "plugins.browser.installs": "{count} 次安装",
  "plugins.browser.errorsEmpty": "没有插件错误。",
  "plugins.browser.statsSummary":
    "已安装 {plugins} 个插件 · {marketplaces} 个市场 · 目录 {catalog} 个插件",
  "plugins.browser.servicesMcp": "MCP 服务：{list}",
  "plugins.browser.servicesSkills": "技能：{list}",
  "plugins.browser.servicesCommands": "命令：{list}",
  "plugins.browser.servicesAgents": "子代理：{list}",
  "plugins.browser.marketplaceRow": "市场 {name}",
  "plugins.browser.searchLabel": "搜索：",
  "plugins.browser.noMatches": "没有匹配项。",
  "plugins.browser.loadingCatalog": "正在加载插件市场目录...",
  "plugins.browser.installing": "正在安装 {id}...",
  "plugins.browser.refreshed": "已刷新市场 {name}。",
  "plugins.browser.marketplaceUnknownCount": "清单不可读——按 Enter 刷新",
  "plugins.browser.hints":
    "Tab 切换标签 · 输入即搜索 · Enter 查看详情/刷新 · Esc 返回",
  "plugins.browser.busy": "正在处理 {id}...",
  "plugins.browser.catalogWarning":
    "插件目录仅部分加载：无法读取 {names}。其他市场仍会显示。",
  "plugins.browser.unknownEnabledWarning": "已启用但未安装：{names}",
  "plugins.browser.version": "版本：{version}",
  "plugins.browser.detailsStatus": "状态：{status}",
  "plugins.browser.unknown": "未记录",
  "plugins.browser.author": "作者：{author}",
  "plugins.browser.marketplace": "市场：{marketplace}",
  "plugins.browser.source": "来源：{source}",
  "plugins.browser.updateLine": "有可用更新：{from} -> {to}",
  "plugins.browser.willInstall": "将安装：",
  "plugins.browser.componentCommands": "命令：{list}",
  "plugins.browser.componentAgents": "代理：{list}",
  "plugins.browser.componentSkills": "技能：{list}",
  "plugins.browser.componentMcp": "MCP 服务：{list}",
  "plugins.browser.componentsUnknown": "安装插件后会列出组件。",
  "plugins.browser.noComponents": "未声明任何组件。",
  "plugins.browser.statusEnabled": "已启用",
  "plugins.browser.statusDisabled": "已禁用",
  "plugins.browser.statusUpdate": "有可用更新",
  "plugins.browser.statusPending": "处理中",
  "plugins.browser.statusError": "错误",
  "plugins.browser.statusNotInstalled": "未安装",
  "plugins.browser.actionInstall": "i 安装",
  "plugins.browser.actionUpdate": "u 更新",
  "plugins.browser.actionEnable": "e 启用",
  "plugins.browser.actionDisable": "e 禁用",
  "plugins.browser.actionUninstall": "d 卸载",
  "plugins.browser.actionBack": "b 返回",
  "plugins.browser.updating": "正在更新 {id}...",
  "plugins.browser.updated": "已将 {id} 更新至 {version}。",
  "plugins.browser.updateFailed": "无法更新 {id}：{message}",
  "plugins.browser.enableDone": "已启用 {id}。",
  "plugins.browser.disableDone": "已禁用 {id}。",
  "plugins.browser.enableFailed": "无法启用 {id}：{message}",
  "plugins.browser.disableFailed": "无法禁用 {id}：{message}",
  "plugins.browser.marketplaceStats":
    "{available} 个可用 · 已安装 {installed} 个 · 更新于 {updated}",
  "plugins.browser.marketplaceStatsNoUpdate":
    "{available} 个可用 · 已安装 {installed} 个",
  "plugins.browser.marketplaceStatsUnknown":
    "目录不可读 · 已安装 {installed} 个 · 更新于 {updated}",
  "plugins.browser.addMarketplace": "+ 添加市场",
  "plugins.browser.addMarketplaceHint":
    "owner/repo，或 git/url/file/directory 来源，然后按 Enter",
  "plugins.browser.addMarketplaceLabel": "市场来源：",
  "plugins.browser.marketplaceAdded": "已添加市场 {name}（{count} 个插件）。",
  "plugins.browser.marketplaceAddFailed": "无法添加市场：{message}",
  "plugins.browser.marketplaceRemoved":
    "已移除市场 {name}。已安装插件保留在磁盘上。",
  "plugins.browser.marketplaceRemoveFailed": "无法移除市场 {name}：{message}",
  "plugins.browser.marketplaceNotRegistered": "市场 {name} 未在此注册。",
  "plugins.browser.marketplaceHints":
    "Enter 刷新 · d 移除 · ←/→ 切换标签 · Esc 关闭",
  "plugins.browser.componentHooks": "Hooks：{list}",
  "plugins.browser.declaredComponents": "声明组件：{list}",
  "plugins.browser.dependencies": "依赖：{list}",
  "plugins.browser.tokenEstimate":
    "上下文成本估算：约 {tokens} tokens（贡献文件 {chars} 字符 / 4；正文按需加载）",
  "plugins.browser.updatedJustNow": "刚刚",
  "plugins.browser.updatedMinutes": "{count} 分钟前",
  "plugins.browser.updatedHours": "{count} 小时前",
  "plugins.browser.updatedDays": "{count} 天前",
  "review.noPatches": "没有可用的补丁。",
  "review.applyingFixes": "\\n正在应用修复...",
  "review.appliedPatch": "  ✓ 已应用补丁 {name}",
  "review.patchConflict": "  ✗ 补丁 {name} 应用失败（与工作区冲突）",
  "review.appliedSummary": "\\n已应用 {applied}/{total} 个补丁。",
  "review.conflictsSuffix": " 其中 {count} 个存在冲突（见上）。",
  "review.noChanges":
    "未检测到改动。请先修改代码，或用 --base 指定其它基线分支。",
  "review.failed": "错误：{message}",
  "review.workerNeedsFork":
    "错误：评审工作进程需要由 tnt review 以子进程方式启动。",
  "review.hubUnavailable":
    "\\n{names} 不是本版本可读取的评审来源：hub 评审不可用。\\n  请把 --review-agents 指向文件，例如 .tnt/agents/my-review.md\\n",
  "review.none":
    "\\n未找到评审配置。添加方式：\\n  1. 创建 .tnt/agents/my-review.md 并写入智能体指令\\n  2. 或指向一个文件：tnt review --review-agents .tnt/agents/my-review.md\\n",
  "checks.detecting": "正在根据当前分支自动检测 PR...",
  "checks.noPr": "无法从当前分支检测到 PR，请提供 PR 链接。",
  "checks.foundPr": "已找到 PR：{url}",
  "checks.diff": "   差异：",
  "checks.none": "该 PR 没有检查项。",
  "checks.header": "\\n{url} 的检查项\\n",
  "checks.commit": "   提交：{message}",
  "checks.suggestion": "   建议：{status}",
  "checks.accepting": "\\n正在接受 {count} 条待处理建议...\\n",
  "checks.accepted": "✓  已接受：{name}",
  "checks.acceptFailed": "✗  接受 {name} 失败：{message}",
  "checks.noPendingAccept": "没有待接受的建议。",
  "checks.rejecting": "\\n正在拒绝 {count} 条待处理建议...\\n",
  "checks.rejected": "✗  已拒绝：{name}",
  "checks.rejectFailed": "✗  拒绝 {name} 失败：{message}",
  "checks.noPendingReject": "没有待拒绝的建议。",
  "schedule.empty":
    '暂无定时任务。添加一个：tnt schedule add --name daily --cron "0 9 * * *" --task-prompt "..."',
  "schedule.created": "已创建定时任务（权限模式：{mode}）：",
  "schedule.hostNote":
    "\n注意：只有在宿主进程运行时任务才会触发（VS Code 扩展，或 `tnt schedule daemon`）。没有云端调度器。",
  "schedule.notFound": "没有 id 为 {id} 的定时任务",
  "schedule.removed": "已移除 {id}",
  "schedule.noRuns": "暂无运行记录。",
  "schedule.runLine":
    "{startedAt}  {taskName}  {status}  （触发：{trigger}）{error}",
  "schedule.runError": "  错误：{error}",
  "schedule.lockHeld":
    "另一个调度器宿主已持有锁（VS Code 或另一个守护进程）。正在退出。",
  "schedule.daemonStarted":
    "tnt schedule daemon 正在运行。只有本进程（或 VS Code）存活时任务才会触发。按 Ctrl+C 停止。",
  "schedule.daemonRun": "[{finishedAt}] {taskName}：{status}",
  "schedule.usage":
    "用法：tnt schedule <list|add|remove|enable|disable|run|history|daemon>",
  "schedule.taskLine": "{marker} {name}  【{id}】",
  "schedule.triggerCron": '定时规则 "{cron}"（{timeZone}）',
  "schedule.triggerEvery": "每 {minutes} 分钟",
  "schedule.taskDetails":
    "    {trigger} · 错过: {missedPolicy} · 模式: {permissionMode}{model}",
  "schedule.taskModel": " · 模型: {model}",
  "schedule.taskWorkspace": "    工作区: {workspace}",
  "schedule.taskTimes": "    下次: {next}  上次: {last}",
  "schedule.taskPrompt": "    提示词: {prompt}",
  "schedule.runSummary": "{status}（退出码 {exitCode}），耗时 {duration} 秒",
  "schedule.runSummaryUnknown": "{status}（退出码 {exitCode}），耗时未知",
  "goals.empty": "暂无自主目标。",
  "goals.hostNote":
    "\n注意：只有在宿主进程运行时目标才会执行（\`tnt serve\` 或 \`tnt schedule daemon\`）。",
  "goals.created": "已创建自主目标：",
  "goals.notFound": "没有 id 为 {id} 的自主目标",
  "goals.paused": "已暂停目标 {id}",
  "goals.resumed": "已恢复目标 {id}",
  "goals.approved": "已批准目标 {id}",
  "goals.dropped": "已删除目标 {id}",
  "goals.stopAll": "已暂停 {count} 个可运行目标",
  "goals.goalLine": "{marker} {title}  【{id}】",
  "goals.statusLine": "    状态：{status}{reason}",
  "goals.meta": "    来源：{source}  优先级：{priority}",
  "goals.workspace": "    工作区：{workspace}",
  "goals.budget":
    "    预算：已用 tokens {tokens}，花费 ${cost}，运行 {runs} 次；剩余：{remaining}",
  "goals.times": "    下次：{next}  最近报告：{last}",
  "goals.lastReport": "    最近：{marker}：{summary}",
  "goals.reportsHeader": "    最近报告：",
  "goals.reportLine": "      {at}［{marker}］{summary}",
  "goals.reportEvidence": "  证据：{evidence}",
  "goals.reportNextStep": "  下一步：{next}",
  "goals.reportBlockers": "  阻塞：{blockers}",
  "goals.usage":
    "用法：tnt goals <list|show|add|pause|resume|approve|drop|stop-all>",
  "goals.error": "错误：{message}",
  "goals.hostStarted": "自主目标运行器已启动。",
  "goals.executorStartFailed": "无法启动自主目标 CLI（{entry}）：{message}",
  "goals.executorAborted": "自主目标运行已中止",
  "goals.executorFailed": "自主目标运行失败，退出码 {exitCode}",
  "chat.compacting": "正在压缩对话历史...",
  "chat.compacted": "对话历史已压缩完成。",
  "chat.compactionSkipped": "未压缩，继续执行...",
  "chat.forking": "正在从已有会话分叉...",
  "chat.resuming": "正在恢复上一个会话...",
  "chat.noPreviousSession": "未找到上一个会话，从头开始...",
  "chat.fileFilterFailed": "筛选文件时出错：",
  "chat.timedOut":
    "无头这一轮在 {seconds} 秒后被中断（--request-timeout 或 TNT_HEADLESS_TIMEOUT）",
  "chat.commandCleared": "聊天历史已清空。",
  "chat.commandNeedsTui":
    "{command} 需要交互终端：它会打开一个本次运行无法承载的界面。",
  "chat.noModelConfigured":
    "没有配置任何对话模型，无法回答。请用 /model 添加，或编辑 ~/.tnt/config.yaml。",
  "chat.sessionLoadFailed": "加载会话时出错：",
  "chat.fileReadFailed": "读取文件 {path} 时出错：",
  "serve.shuttingDown": "\\n正在关闭服务器...",
  "startup.anthropicKey": "使用环境变量中的 ANTHROPIC_API_KEY",
  "cmd.outputStyle": "输出风格",
  "cmd.profile": "工作模式",
  "profile.current": "当前工作模式：{name}",
  "profile.noneSelected": "尚未选择工作模式。",
  "profile.available": "可选工作模式：",
  "profile.desc.default": "常规做事方式",
  "profile.desc.plan": "只调研与出方案，除了文档不改任何文件",
  "profile.desc.debug": "先找到失败原因，再动任何代码",
  "profile.desc.review": "先给发现，按严重度排序",
  "profile.set": "工作模式已设为 {name}。",
  "profile.cleared": "工作模式已清除。",
  "profile.unknown": "没有名为 {name} 的工作模式。",
  "profile.enteredPlanMode": "已进入计划模式；需要改动时请切回 agent 模式。",
  "profile.usage": "用法：/profile <名称> 或 /profile clear",
  "outputStyle.current": "当前输出风格：{name}",
  "outputStyle.none": "尚未选择输出风格。",
  "outputStyle.available": "可用风格：",
  "outputStyle.noneAvailable": "没有已安装的输出风格。",
  "outputStyle.set": "输出风格已设为 {name}。",
  "outputStyle.cleared": "已清除输出风格。",
  "outputStyle.unknown": "没有名为 {name} 的输出风格。",
  "outputStyle.usage":
    "用法：/output-style <名称> | /output-style clear | /output-style save [名称]",
  "outputStyle.fromSettings": "当前输出风格：{name}（来自设置）",
  "outputStyle.saved": "已将默认输出风格设为 {name}（{path}）。",
  "outputStyle.saveNothing": "没有可保存的风格：先选择风格，或传入风格名。",
  "outputStyle.saveFailed": "无法写入 {path}：{message}",
  "cmd.team": "专家团名册",
  "cmd.peer": "用会话模型的多个副本并行探索",
  "peer.usage": "用法：/peer [--replicas N] [--rounds N] [--budget N] <问题>",
  "peer.flagNeedsNumber": "{flag} 需要一个正数。",
  "team.current": "当前激活团队：{name}",
  "team.none": "尚未激活团队。",
  "team.noneAvailable": "没有找到团队名册。",
  "team.available": "可用团队：",
  "team.memberCount": "{count} 名成员",
  "team.usage":
    "用法：/team [名称] | /team off | /team create <名称> [--from <文件>]",
  "team.set": "团队 {name} 已激活。领队：{lead}。",
  "team.off": "已退出团队。",
  "team.unknown": "没有名为 {name} 的团队。可用团队：{available}",
  "team.noTeams":
    "没有名为 {name} 的团队，也没有已加载的名册。可用 /team create <名称> 创建。",
  "team.createUsage": "用法：/team create <名称> [--from <文件>]",
  "team.createExists": "{path} 已存在名册。",
  "team.created":
    "团队 {name} 已在 {path} 生成模板。编辑领队提示词、添加成员文件，然后 /team {name} 激活。",
  "team.createFailed": "无法写入 {path}：{message}",
  "team.goalActive": "会话目标（可选上下文）：{goal}。",
  "cmd.meeting":
    "子代理成员组会：/meeting <议题> [--members a,b] [--rounds N] [--budget USD] [--wait]，/meeting status|say|review|summary|stop",
  "meeting.usage":
    "用法：/meeting <议题> [--members explore,verification] [--rounds 6] [--budget 2] [--tokens 200000] [--wait] | /meeting say <发言> | /meeting review | /meeting summary | /meeting status | /meeting stop [成员]",
  "meeting.invalidArgs": "/meeting 参数无效：{detail}",
  "meeting.started":
    "会议已开启，议题「{topic}」，成员 {members}（轮次上限 {rounds}）。成员并行工作，只有结论正文进会议室。",
  "meeting.hint":
    "汇报在后台陆续到达：/meeting status 打印新汇报，/meeting stop 结束会议。",
  "meeting.alreadyRunning":
    "已有一轮会议在运行。/meeting status 查看，/meeting stop 结束。",
  "meeting.unknownRole":
    "未知成员角色：{roles}。内置角色：{available}（已配置、markdown、插件与团队 agent 也可按名加入）。",
  "meeting.noMeeting": "当前没有会议。用 /meeting <议题> 开会。",
  "meeting.busy": "本轮还在运行。/meeting status 查看，/meeting stop 结束。",
  "meeting.roundStarted": "新一轮已开始。",
  "meeting.statusHeader": "会议「{topic}」- {phase}，第 {round}/{maxRounds} 轮",
  "meeting.budgetLine": "已花费：{tokens} tokens，${usd}。",
  "meeting.boardHeader": "议题板：",
  "meeting.noNewReports": "暂无新汇报。",
  "meeting.stopped": "会议已停止，运行中的成员已中止。",
  "meeting.memberStopped": "已停止 {name}，会议继续。",
  "meeting.unknownMember": "本会议没有名为 {name} 的成员。",
  "meeting.memberStoppedBeforeStart": "会议成员 {name} 在开始前已停止",
  "meeting.memberUnknownRole": "未知的会议成员角色：{role}",
  "meeting.noActiveSession": "没有可主持会议的活动会话",
  "meeting.memberFailed": "成员 {name} 执行失败",
  "meeting.sub.status": "成员状态与未打印的汇报",
  "meeting.sub.say": "主持人插话；@成员 只点名该成员",
  "meeting.sub.review": "交叉评审轮",
  "meeting.sub.summary": "汇总轮，结束会议",
  "meeting.sub.stop": "停止会议，或只停一位成员",
  "meeting.isolatedNote":
    "成员在各自的隔离 worktree 分支上写。/meeting merge <成员> 预览合并，--confirm 应用。",
  "meeting.notGitNote":
    "工作区不是带提交的 git 仓库，成员共享工作区、无 worktree 隔离。",
  "meeting.sharedNote": "成员共享工作区（--shared），无 worktree 隔离。",
  "meeting.noPermissions": "没有等待处理的权限询问。",
  "meeting.permissionsWaiting": "有 {count} 个权限询问等你处理：",
  "meeting.unknownPermission": "没有待处理的权限询问 {id}。",
  "meeting.unknownPermissionOption":
    "选项 {option} 对 {id} 无效。可用选项：{options}",
  "meeting.permissionApproved": "已批准 {id}（{option}）。",
  "meeting.permissionDenied": "已拒绝 {id}。",
  "meeting.noWorktree": "成员 {name} 没有可合并的隔离 worktree。",
  "meeting.mergeEmpty": "成员 {name} 没有可合并的变更。",
  "meeting.mergePlan": "{name} 的合并计划（{branch}）：{files}",
  "meeting.mergeConflicts":
    "冲突文件：{files}。未应用任何变更；请在成员 worktree 中解决或手动合并。",
  "meeting.mergeClean": "无冲突。用 /meeting merge {name} --confirm 应用。",
  "meeting.merged": "已合并 {name}：{files}",
  "meeting.sub.merge": "预览/应用成员分支合并",
  "meeting.sub.permissions": "等待你处理的权限询问",
  "agent.goalAlignmentLine":
    "当前会话目标：{goal}。你的工作与决策对齐此目标；目标外的事项先确认再动。",
  "agent.receptionistDiscipline":
    "你是使用者的代理，{team} 团队已激活。团队与子代理是同一种派发机制的不同规模：名册只是更大的专家池。由你自行决定任务需要单个子代理、多个并行或串行派发、还是用 SummonTeam 召集整个团队；规划、顺序与汇报都由你负责。会话目标若已设置只是对齐用的上下文，不是前提：没有也照常按用户请求工作。声明文件范围，让不重叠的工作并行、重叠的工作串行。结果就绪、需要决策或失败时汇报。/team off 退出名册。",
  "agent.autoConvoke":
    "已开启自动召集。当任务本身需要拆成多个可交付子任务、涉及多角色协作、或用户点名团队时，你可以直接用 SummonTeam 召集团队，并转呈一次用了哪个团队、如何用 /team off 停止。小活不召集：单一交付物由你自己完成。会话目标只是可选上下文，既不是触发条件也不是前提。",
  "cmd.lsp": "语言服务器状态",
  "cmd.diagnostics": "语言服务器诊断",
  "cmd.index": "代码库索引",
  "index.usage": "用法：/index [status] | /index embed [名称]",
  "index.embedNone":
    "未配置嵌入模型。在 models 中加一条 roles: [embed] 的模型即可——provider 用 transformers.js 可本地运行、无需密钥。",
  "index.embedList": "当前嵌入模型：{current}。可用：",
  "index.embedUnset": "未选择",
  "index.embedUsage": "用法：/index embed <名称>",
  "index.embedSelected": "嵌入模型已设为 {name}，下次检索将用它构建向量索引。",
  "index.embedUnknown": "没有名为 {name} 的嵌入模型配置。",
  "index.started": "索引已在后台开始，/index status 可查看进度。",
  "index.progress": "正在索引……{percent}% - {desc}",
  "index.statusBuilt": "当前工作区已建立代码库索引。",
  "index.statusFullTextOnly":
    "当前工作区已建立代码库索引（仅全文检索）。在 models 中加一条 roles: [embed] 的模型即可启用语义检索——provider 用 transformers.js 可本地运行、无需密钥。",
  "index.statusMissing": "当前工作区还没有代码库索引，运行 /index 构建。",
  "index.disabled":
    "索引未启用：配置中没有声明 codebase 上下文提供者，没有可索引的内容。",
  "index.failed": "索引失败：{message}",
  "lsp.title": "语言服务器",
  "lsp.none":
    "尚未声明任何语言服务器。用 /plugins install lsp@tnt --yes 安装内置 LSP 插件，或在插件清单的 lspServers 中自行声明。",
  "lsp.stateRunning": "运行中",
  "lsp.stateDiscovered": "已发现，未启动",
  "lsp.stateIdle": "空闲已回收",
  "lsp.stateMissing": "未安装",
  "lsp.stateInactive": "当前项目没有匹配的根标记",
  "lsp.installHint": "安装：{hint}",
  "lsp.footer":
    "服务器按查询文件的语言按需启动，空闲后自动停止。/plugins 管理声明。",
  "diagnostics.usage": "用法：/diagnostics <文件>",
  "diagnostics.missing": "文件不存在：{path}",
  "diagnostics.noServers":
    "没有运行中的语言服务器。用 /plugins install lsp@tnt --yes 安装内置 LSP 插件，或在插件清单的 lspServers 中自行声明。",
  "diagnostics.clean": "{path} 没有诊断信息。",
  "diagnostics.header": "{path} 共 {count} 条诊断：",
  "diagnostics.severity.error": "错误",
  "diagnostics.severity.warning": "警告",
  "diagnostics.severity.info": "信息",
  "diagnostics.severity.hint": "提示",
  "help.title": "键盘快捷键：",
  "help.navigationMove": "在命令/文件建议或历史记录中移动",
  "help.navigationComplete": "补全命令或文件选择",
  "help.navigationSubmit": "提交消息",
  "help.navigationNewLine": "换行",
  "help.controlsClearInput": "清空输入",
  "help.controlsExit": "退出程序",
  "help.controlsClearScreen": "清屏",
  "help.controlsModes": "切换权限模式（default/acceptEdits/plan）",
  "help.controlsCancel": "取消流式输出或关闭建议",
  "help.controlsHistory": "搜索输入历史",
  "help.controlsPalette": "打开命令面板",
  "help.controlsReasoning": "展开或折叠思考内容",
  "help.controlsBackground": "把正在运行的工具调用转到后台",
  "help.controlsQueueRemove": "取回最新一条排队消息（R 还会放回输入框）",
  "help.controlsPaste": "附加剪贴板中的图片",
  "help.controlsScrollPage": "翻页滚动对话",
  "help.controlsMouse": "切换鼠标捕获（捕获时按住 Shift 拖拽即可选择文本）",
  "help.controlsSelectRows": "上下扩展文本选区一行",
  "help.controlsSelectCells": "左右扩展文本选区一格",
  "help.controlsSelectLine": "扩展到本行开头或结尾",
  "help.controlsSelectAll": "全选对话内容",
  "help.controlsCopy": "再次复制选区",
  "help.controlsTranscriptHome": "跳到对话开头",
  "help.controlsTranscriptTail": "跳到最新位置",
  "help.vimInsert": "插入：i a I A o O",
  "help.vimMotions": "移动：h j k l w b e 0 ^ $ gg G",
  "help.vimEdits": "编辑：d c y x p r ~ J > < u .",
  "help.vimNormal": "Esc 退出插入模式，并取消未完成的命令",
  "help.specialTitle": "特殊字符：",
  "help.specialFiles": "搜索并附加文件作为上下文",
  "help.specialSlash": "打开斜杠命令",
  "help.specialBash": "直接执行 bash 命令",
  "help.specialContinuation": "续行（写在行尾）",
  "help.commandsTitle": "可用命令：",
  "help.commandsSlashHint": "输入 {slash} 查看可用的斜杠命令",
  "help.commandsBashHint": "输入 {bang} 加命令可直接执行 bash",
  "todos.none": "暂无待办事项。",
  "todos.header": "待办事项（{done}/{total} 已完成）",
  "mcp.title": "MCP 服务器",
  "mcp.serverTitle": "服务器：{name}",
  "mcp.serverRestarted": "服务器“{name}”已重启",
  "mcp.serverStopped": "服务器“{name}”已停止",
  "mcp.actionError": "错误：{message}",
  "mcp.backLabel": "返回",
  "mcp.restartAll": "重启全部服务器",
  "mcp.stopAll": "停止全部服务器",
  "mcp.explore": "浏览 MCP 服务器",
  "mcp.restartOne": "重启服务器",
  "mcp.stopOne": "停止服务器",
  "mcp.statusLabel": "状态：",
  "mcp.statusIdle": "空闲",
  "mcp.statusConnecting": "连接中",
  "mcp.statusConnected": "已连接",
  "mcp.statusError": "错误",
  "mcp.statusWithWarnings": "已连接（有警告）",
  "mcp.toolsCount": "工具 {count}",
  "mcp.promptsCount": "提示词 {count}",
  "mcp.errorLabel": "错误：",
  "mcp.warningsLabel": "警告：",
  "mcp.toolsLabel": "工具：{count}",
  "mcp.promptsLabel": "提示词：{count}",
  "mcp.commandFragment": " • 命令：{command}",
  "mcp.urlFragment": " • URL：{url}",
  "mcp.working": "处理中...",
  "mcp.footerHint": "↑/↓ 移动，Enter 选择，Esc 返回",
  "skills.header": "可用技能：",
  "skills.importUsage":
    "请提供技能 URL 或名称。用法：/import-skill <url-or-name>",
  "session.cleared": "聊天记录已清空",
  "session.goodbye": "再见！",
  "serve.started": "服务器已启动：http://localhost:{port}",
  "serve.session": "会话 id：{id}",
  "serve.bindFailed": "错误：无法绑定 {host}:{port} —— {message}",
  "serve.endpoints": "端点：",
  "serve.endpointList":
    "  GET  /state      - 获取当前智能体状态\n  GET  /events     - 以 SSE 流式推送引擎事件\n  POST /message    - 发送消息（body: { message: string }）\n  POST /permission - 批准/拒绝工具调用（body: { requestId, approved }）\n  POST /pause      - 暂停当前智能体运行\n  GET  /diff       - 获取相对主分支的 git diff\n  POST /exit       - 优雅关闭服务",
  "serve.inactivity": "\n闲置 {seconds} 秒后服务器将自动关闭",
  "serve.inactivityDisabled": "\n服务器将保持运行，不会因空闲自动关闭",
  "serve.configHeader": "\n配置：",
  "serve.assistantLine": "  助手：{name}",
  "serve.modelLine": "  模型：{provider}/{model}",
  "serve.configFileLine": "  配置文件：{path}",
  "serve.exitRequested": "\n收到退出请求，正在关闭服务器...",
  "serve.processingInitialPrompt": "\n正在处理初始提示词...",
  "serve.skippingInitialPrompt": "已存在会话历史，跳过初始提示词。",
  "serve.inactivityShutdown": "\n已闲置 {seconds} 秒，正在关闭服务器",
  "serve.tokenRequired":
    "拒绝绑定 {host}：能从本机之外访问的 serve 端点可以发布提示并批准工具权限，必须携带令牌。请传 --token <值> 或设置 TNT_SERVE_TOKEN。",
  "serve.tokenGateActive":
    "令牌门已启用：请求须携带 Authorization: Bearer <令牌>；SSE 端点可用 ?token=。",
  "checks.summary.passed": "{count} 通过",
  "checks.summary.failing": "{count} 失败",
  "checks.summary.pending": "{count} 待处理",
  "plugin.marketplace.refreshed": "市场 {name}：已更新 {updated} 个插件",
  "plugin.marketplace.refreshFailed": "刷新 {name} 失败：{message}",
  "plugin.marketplace.unchanged": "市场 {name} 已是最新。",
  "plugin.marketplace.refreshUpdateFailed": "  {id} 更新失败：{message}",
  "plugin.marketplace.unknownAction":
    "未知的市场操作：{action}。可用 add、list、refresh、remove。",
  "plugin.dependenciesInstalled": "  依赖：{list}",
  "plugin.dependencySource":
    "  依赖 {id} 来自市场 {marketplace}（{marketplaceSource}）；插件来源：{pluginSource}{cross}",
  "plugin.dependencyCrossMarketplace": "［跨市场］",
  "tool.cancelled": "已被用户取消",
  "tool.errorSummary": "错误：{message}",
  "tool.pathSummary": "{name} {path}（{count} 行）",
  "tool.outputSummary": "{name} 工具输出（{count} 行）",
  "tool.fileCreated": "文件创建成功",
  "tool.fileUpdated": "文件更新成功",
  "tool.fileEdited": "文件编辑成功",
  "tool.listedItem": "已列出 {count} 项",
  "tool.listedItems": "已列出 {count} 项",
  "tool.foundMatch": "找到 {count} 处匹配",
  "tool.foundMatches": "找到 {count} 处匹配",
  "tool.taskListStatus": "任务清单状态：\n{content}",
  "update.error": "更新服务出错",
  "update.failed": "更新失败",
  "update.preparing": "正在准备更新...",
  "update.working": "处理中...",
  "update.runVersion": "更新到 v{version}",
  "update.run": "执行更新",
  "update.autoOff": "关闭自动更新",
  "update.autoOn": "开启自动更新",
  "update.bannerAvailable": "有可用更新：v{current} -> v{latest}",
  "update.bannerUpdating": "正在更新 v{current} -> v{latest}",
  "update.restartingWhenDone": "完成后自动重启",
  "update.bannerUpdated":
    "已从 v{current} 更新到 v{latest}。重启后生效：退出后重新打开 tnt 即可使用。",
  "update.bannerFailed": "更新失败：{reason}",
  "models.title": "选择模型",
  "models.add": "添加模型…（协议、地址、密钥、模型 ID）",
  "models.none": "配置中没有可用的对话模型",
  "models.loadFailed": "加载模型失败",
  "models.loading": "正在加载可用模型...",
  "models.selectionSaveFailed":
    "已切换到 {model}，但写入 config.yaml 失败：{reason}",
  "models.switched": "已切换到模型：{model}",
  "models.switchFailed": "切换模型失败：{reason}",
  "models.added": "已添加并切换到模型：{models}",
  "models.reloadFailed":
    "已把 {models} 写入 config.yaml，但当前进程没有载入它。请重启 tnt 后再使用该模型。",
  "mcp.restarted": "已重启所有服务器",
  "mcp.stopped": "已停止所有服务器",
  "session.exportMissing": "导出失败：未找到会话 {id}",
  "session.exported": "会话已导出到 {path}",
  "session.exportFailed": "导出会话失败：{message}",
  "session.exportUsage":
    "用法：/export 打开 JSON 导出选择器；/export html [路径] 写出单文件页面",
  "session.exportNoDirectory": "无法写入导出文件：目录 {path} 不存在",
  "session.exportPermission": "无法写入导出文件：没有 {path} 的写入权限",
  "session.exportIsDirectory": "无法写入导出文件：{path} 是一个目录",
  "session.exportNoSpace": "无法写入导出文件：设备上没有足够空间写入 {path}",
  "session.exportWriteFailed": "无法写入导出文件：{path}：{message}",
  "session.htmlUntitled": "未命名会话",
  "session.htmlWorkspace": "工作区",
  "session.htmlModel": "模型",
  "session.htmlMessages": "条目",
  "session.htmlExported": "导出时间",
  "session.htmlCost": "花费",
  "session.htmlSessionId": "会话",
  "session.htmlExpandAll": "全部展开",
  "session.htmlCollapseAll": "全部折叠",
  "session.htmlContents": "目录",
  "session.htmlYou": "你",
  "session.htmlAssistant": "助手",
  "session.htmlThinking": "思考",
  "session.htmlToolResult": "工具结果",
  "session.htmlToolFailed": "失败",
  "session.htmlToolCanceled": "已取消",
  "session.htmlToolUnfinished": "未完成",
  "session.htmlInput": "输入",
  "session.htmlOutput": "输出",
  "session.htmlNestedCalls": "内部调用（{count}）",
  "session.htmlTruncated": "已截断 {lines} 行",
  "session.htmlShowRest": "显示剩余 {lines} 行",
  "session.htmlCompaction": "压缩",
  "session.htmlCompactionSummary": "查看替代了前文的摘要",
  "session.htmlBranchSummary": "分支摘要",
  "session.htmlBranchSummaryHint":
    "这是本会话离开的一条分支，保留下来以免被遗忘",
  "session.htmlEmptyTurn": "（空回合）",
  "session.htmlFooter": "由 TNT 于 {when} 导出",
  "common.back": "返回",
  "common.agentConfigReadFailed": "警告：无法读取 agent 配置文件：",
  "common.ruleProcessFailed": "警告：处理规则「{rule}」失败：{message}",
  "common.warningDetail": "警告：{detail}",
  "common.verboseLogging": "已启用详细日志（会话：{session}）",
  "common.logsAt": "日志位置：{path}",
  "common.filterSession": "筛选本次会话：grep '\\[{sessionId}\\]' {path}",
  "common.unknownCommand": "错误：未知命令「{command}」\n",
  "cli.formatRequiresPrint": "错误：--format 只能与 -p/--print 一起使用",
  "cli.silentRequiresPrint": "错误：--silent 只能与 -p/--print 一起使用",
  "cli.outputSchemaRequiresPrint":
    "错误：--output-schema 只能与 -p/--print 一起使用",
  "cli.invalidFormat": '错误：不支持 --format "{value}"。可选值：{expected}',
  "cli.invalidMaxSteps":
    '错误：--max-steps 需要 1 或更大的整数轮数，得到 "{value}"。',
  "cli.invalidRequestTimeout":
    '错误：--request-timeout 需要 0 或更大的整数秒数，得到 "{value}"',
  "cli.conflictingReadonlyAuto": "错误：不能同时使用 --readonly 和 --auto",
  "cli.modeConflictsWithReadonlyAuto":
    "错误：--mode 不能与 --readonly 或 --auto 同时使用",
  "mcp.sub.list": "列出已配置的 MCP server",
  "mcp.sub.market": "浏览并添加 MCP server",
  "mcp.marketTitle": "MCP 市场",
  "mcp.marketHint": "↑/↓ 选择，Enter 添加，Esc 关闭",
  "mcp.marketInstalled": "已安装",
  "mcp.marketAdded": "已将 {name} 添加到 {path}。重启 tnt 后连接。",
  "mcp.marketNeedsEnv": "连接前请在 {path} 中填写 {keys}。",
  "mcp.marketFailed": "添加 {name} 失败：{message}",
  "mcp.overwriteMalformed":
    "拒绝覆盖格式错误的 {file}：{reason}。请修复 JSON 后重试；该文件未被修改。",
  "mcp.overwriteNotObject": "拒绝覆盖 {file}：需要 JSON 对象。该文件未被修改。",
  "mcp.overwriteServersNotObject":
    '拒绝覆盖 {file}："mcpServers" 不是对象。该文件未被修改。',
  "mcp.serverMissingName": "服务器缺少可安装的名称",
  "mcp.serverNonHttpUrl": "服务器 {name} 的远程 URL 不是 http/https",
  "mcp.invalidRegistryName": "注册表条目的服务器名称无效：{name}",
  "mcp.invalidNpmIdentifier":
    "注册表条目 {name} 的 npm 标识符无效：{identifier}",
  "mcp.legacyConfigServers":
    "警告：config.yaml 中的 mcpServers 已弃用；请把 server 定义迁移到用户目录下的 mcp.json。",
  "settings.untrustedProject":
    "警告：本项目的设置、hooks 和 MCP server 尚未受信任；请使用 --trust-project（或设置 TNT_TRUST_PROJECT=1）后再应用。",
  "config.slugRemoved":
    "错误：--config 只接受本地文件路径；hub assistant slug 支持已移除。",
  "config.selectedModelFileMissing": "无法保存模型选择：{path} 不存在。",
  "config.selectedModelUnknown": "无法选择“{model}”：{path} 中没有定义该模型。",
  "settings.legacyPermissions":
    "警告：permissions.yaml 已弃用；其规则只会被读取一次，新规则写入 settings.json。",
  "settings.invalidDefaultMode":
    '错误：settings.json 中的 defaultMode "{value}" 无效。可选值：default、acceptEdits、plan、auto、bypassPermissions、dontAsk。',
  "settings.invalidFieldWarning":
    "警告：忽略 {path} 中无效的设置字段 {key}：{message}",
  "settings.restrictivePermissionClosed":
    " 在修复之前，设置中的权限规则将按失败关闭（ask）处理。",
  "settings.malformedFileRefuse":
    "拒绝覆盖格式错误的设置文件：{path}。请修复 JSON 后重试；原文件未作修改。",
  "settings.permissionsNotObject":
    "拒绝修改 {path} 中的 permissions：它不是对象。请手动修复；原文件未作修改。",
  "settings.permissionsAllowNotArray":
    "拒绝修改 {path} 中的 permissions.allow：它不是字符串数组。请手动修复；原文件未作修改。",
  "settings.modelMissingProviderModel":
    "警告：settings 模型“{name}”缺少 provider/model，已跳过。",
  "settings.modelSecretApiKey":
    "警告：settings 模型“{name}”引用了共享密钥存储中不存在的 $secret apiKey；该模型会被列出但没有密钥，直到在设置页面重新保存该密钥。",
  "cli.invalidPermissionMode":
    '错误：无效的 --permission-mode "{value}"。可选值：default、acceptEdits、plan、auto、bypassPermissions、dontAsk。',
  "cli.permissionModeConflicts":
    "错误：--permission-mode 不能与 --readonly、--auto 或 --mode 同时使用。",
  "cli.bypassModeRequiresFlag":
    "错误：bypassPermissions 需要显式传入 --dangerously-skip-permissions（或设置 TNT_PERMISSION_MODE=bypassPermissions）。",
  "cli.deprecatedModeAlias": "警告：{from} 已弃用；改用 {to}。",
  "cli.invalidMode": '错误：无效的 --mode "{value}"。可选值：agent, plan, auto',
  "cli.conflictingResumeFork": "错误：不能同时使用 --resume 和 --fork",
  "cli.forkRequiresSessionId":
    "错误：--fork 需要一个会话 ID（例如 --fork abc123）",
  "cli.invalidConfigPath": "错误：--config 必须是有效路径",
  "cli.allowRequiresTool": "错误：--allow 需要一个工具名（例如 --allow Read）",
  "cli.askRequiresTool": "错误：--ask 需要一个工具名（例如 --ask Write）",
  "cli.excludeRequiresTool":
    "错误：--exclude 需要一个工具名（例如 --exclude Write）",
  "cli.invalidNumericFlag":
    '错误：--{name} 需要 1 到 {max} 之间的整数，得到 "{value}"。',
  "cli.noModelsFound": "未找到任何模型。",
  "cli.noApiClient": "未找到 LLM API 实例。",
  "cli.headlessNeedsPrompt":
    '无头模式需要一个提示词。用法：tnt -p "你的提示词"\n或者通过管道输入：echo "prompt" | tnt -p\n或者使用 agent 文件：tnt -p --agent .tnt/agents/review.md\n注意：agent 文件是本地 markdown，frontmatter 需要 name 字段，正文就是提示词。',
  "serve.servicesUnavailable": "无法初始化所需服务。",
  "cli.promptRequired":
    "错误：使用 -p/--print 时必须提供提示词，除非使用 --prompt、--agent 或 --resume。",
  "cli.usageExamples": "用法示例：",
  "stream.contextLimitAfterCompaction": "压缩后仍超出上下文限制：{error}",
  "stream.contextLimitCompactionFailed": "超出上下文限制且压缩失败，无法继续。",
  "stream.contextValidationFailed": "上下文长度校验失败：{error}",
  "startup.failedToLoadConfigFrom": '无法从 "{path}" 加载配置：{error}',
  "config.unknownConfigSourceType": "未知的配置来源类型：{type}",
  "cli.foundValidationErrors": "发现 {count} 个校验错误。",
  "chat.blockedByPromptHook": "已被 UserPromptSubmit 钩子阻止",
  "cli.unsupportedFormat":
    '错误：tnt {command} 不支持 --format "{value}"。期望：{expected}',
  "common.slashUnknownCommand": "未知命令：{command}",
  "debug.overallStatus": "总体状态：",
  "debug.individualServices": "各服务状态：",
  "debug.introConditions": "欢迎信息条件：",
  "debug.noConfig": "无配置",
  "debug.noModel": "无模型",
  "debug.noMcp": "无 MCP 服务",
  "debug.apiReady": "API 客户端就绪",
  "debug.noApi": "无 API 客户端",
  "debug.resourceError": "资源监控出错",
  "debug.label": "调试：",
  "debug.current": "当前：",
  "debug.peak": "峰值：",
  "debug.average": "平均：",
  "jobs.none": "没有后台任务",
  "jobs.backHint": "按 Esc 返回",
  "jobs.listHint": "按 Esc/b 返回，按 x 只停止这一个任务",
  "jobs.listNavHint":
    "↑/↓ 选择，Enter 查看详情，按 x 只停止选中的任务，Esc 退出",
  "jobs.viewOrStop": "/jobs 查看或停止某一个",
  "jobs.status": "状态：",
  "jobs.duration": "耗时：",
  "jobs.command": "命令：",
  "jobs.exitCode": "退出码：",
  "jobs.error": "错误：",
  "jobs.outputTail": "最后 10 行输出：",
  "permission.continue": "仅本次允许",
  "permission.continueThisSession": "本次会话内允许",
  "permission.continueDontAsk": "始终允许（写入权限规则）",
  "permission.tellDifferently": "不继续，并说明要怎么做",
  "permission.prompt": "是否允许执行这个工具？",
  "permission.note": "危险命令无论选择什么都会被阻止。",
  "permission.hint": "上下键选择，回车确认，Esc 拒绝",
  "permission.workingDirectory": "当前工作目录",
  "permission.diffToggle": "按 e 展开或收起 diff",
  "edit.none": "没有可编辑的用户消息。",
  "edit.exitHint": "按 Esc 退出",
  "edit.inputHint": "回车提交，Esc 取消，Shift+Enter 换行",
  "edit.prompt": "选择要编辑的消息：",
  "tool.executionFailed": "工具执行失败",
  "session.you": "你",
  "session.assistant": "助手",
  "selector.loading": "加载中...",
  "selector.search": "搜索",
  "selector.noMatch": "没有匹配“{query}”的选项",
  "selector.searchHint": "输入以筛选 · ↑/↓ 选择 · 回车确认 · Esc 取消",
  "selector.navigateHint": "↑/↓ 选择 · 回车确认 · Esc 取消",
  "intro.noModel": "尚未配置对话模型。输入 /model 添加模型后再发送消息。",
  "diff.title": "差异：{file}  +{added} -{removed}",
  "diff.unknownFile": "（未知文件）",
  "diff.hunk": "第 {current}/{total} 个 hunk",
  "diff.empty": "没有可显示的变更",
  "diff.position": "第 {start}-{end} 行，共 {total} 行",
  "diff.hint": "上下滚动 · PgUp/PgDn 翻页 · n/p 跳 hunk · Esc 关闭",
  "palette.title": "命令",
  "notify.turnComplete": "TNT 完成了本轮",
  "palette.filter": "输入以筛选",
  "palette.empty": "没有匹配的命令",
  "palette.hint": "上下选择，回车执行，Esc 关闭",
  "quiz.typeAnswer": "输入答案，回车提交",
  "quiz.hint": "回车选择 · 上下导航 · Tab 切换问题 · Esc 取消",
  "quiz.hintMulti": "空格切换 · 回车提交 · 上下导航 · Tab 切换问题 · Esc 取消",
  "quiz.other": "其他",
  "quiz.otherHint": "输入你的答案",
  "quiz.selectAtLeastOne": "请至少选择一项",
  "quiz.cancelled": "用户取消了问题",
  "mcp.none": "未配置 MCP 服务器",
  "mcp.hubOpened": "已在浏览器中打开 MCP 服务器中心",
  "tool.willCall": "将调用 {name}",
  "ui.todoMore": "… 还有 {count} 条",
  "language.changed": "语言已切换为 {locale}",
  "voice.listHeader": "本地语音模型（按需下载）：",
  "voice.modelLine": "{mark} {id}，{sizeMb} MB [{state}]{recommended}",
  "voice.stateDownloaded": "已下载",
  "voice.stateMissing": "未下载",
  "voice.recommendedSuffix": "（推荐）",
  "voice.selected": "当前模型：{model}",
  "voice.downloading":
    "正在下载 {model}（{sizeMb} MB）到 ~/.tnt/.utils/voice-models/{model}...",
  "voice.progress": "  {file}：{percent}%",
  "voice.selectedModel": "已选择本地语音模型：{model}",
  "voice.deleted": "已删除本地语音模型：{model}",
  "voice.notDownloaded": "模型 {model} 尚未下载。",
  "voice.unknownAction":
    "未知语音操作：{action}。可用：list、download <model>、use <model>、delete <model>",
  "voice.unknownModel": "未知语音模型：{model}。可用：{models}",
  "voice.usageDownload": "用法：tnt voice download <model>。可用模型：{models}",
  "voice.usageUse": "用法：tnt voice use <model>",
  "voice.usageDelete": "用法：tnt voice delete <model>",
};

const DICTIONARIES: Record<Locale, Record<TranslationKey, string>> = {
  en,
  "zh-CN": zhCN,
};

function detectLocale(): Locale {
  // process.env can be absent or partial (some sandboxes stub the process
  // global), so read it defensively rather than assuming it exists.
  const envVars =
    typeof process !== "undefined" && process.env ? process.env : undefined;
  const candidates = [
    envVars?.LC_ALL,
    envVars?.LC_MESSAGES,
    envVars?.LANG,
    envVars?.LANGUAGE,
  ].filter((value): value is string => Boolean(value));
  const fromEnv = candidates.join(":").toLowerCase();
  return fromEnv.toLowerCase().startsWith("zh") ? "zh-CN" : "en";
}

// Resolved on use: importing this module must not require the global directory to be
// readable yet (the API transport imports `t` and runs before any settings load).
function settingsPath(): string {
  return path.join(env.continueHome, "settings.json");
}

function readStoredLocale(): Locale | undefined {
  try {
    if (!fs.existsSync(settingsPath())) {
      return undefined;
    }
    const parsed = JSON.parse(fs.readFileSync(settingsPath(), "utf8"));
    // `language` is the unified (compatibility) field; `locale` is the
    // legacy spelling read for the compatibility window. GUI values arrive
    // as "zh"/"en" and normalize to the CLI's locale ids.
    const stored = parsed?.language ?? parsed?.locale;
    if (typeof stored !== "string") return undefined;
    const normalized = stored.toLowerCase().startsWith("zh")
      ? "zh-CN"
      : stored.toLowerCase().startsWith("en")
        ? "en"
        : undefined;
    return normalized && LOCALES.includes(normalized) ? normalized : undefined;
  } catch {
    return undefined;
  }
}

function writeStoredLocale(locale: Locale): void {
  try {
    const dir = path.dirname(settingsPath());
    if (!fs.existsSync(dir)) {
      fs.mkdirSync(dir, { recursive: true });
    }
    let existing: Record<string, unknown> = {};
    if (fs.existsSync(settingsPath())) {
      existing = JSON.parse(fs.readFileSync(settingsPath(), "utf8"));
    }
    const { locale: _legacyLocale, ...rest } = existing;
    writeFileAtomically(
      settingsPath(),
      JSON.stringify({ ...rest, language: locale }, null, 2),
    );
  } catch {
    // A home directory that cannot be written should not stop the CLI from
    // running; the locale simply will not persist.
  }
}

let currentLocale: Locale | undefined;
const localeListeners = new Set<() => void>();

export function subscribeLocale(listener: () => void): () => void {
  localeListeners.add(listener);
  return () => localeListeners.delete(listener);
}

export function getLocale(): Locale {
  if (!currentLocale) {
    currentLocale = readStoredLocale() ?? detectLocale();
  }
  return currentLocale;
}

export function setLocale(locale: Locale): void {
  if (getLocale() === locale) {
    return;
  }
  currentLocale = locale;
  writeStoredLocale(locale);
  localeListeners.forEach((listener) => listener());
}

export function t(
  key: TranslationKey,
  params?: Record<string, string | number>,
): string {
  const dictionary = DICTIONARIES[getLocale()] ?? en;
  const text = dictionary[key] ?? en[key] ?? key;
  if (!params) {
    return text;
  }
  return Object.entries(params).reduce(
    (acc, [name, value]) => acc.replaceAll(`{${name}}`, String(value)),
    text,
  );
}

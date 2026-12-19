import type {
  CommandDescriptor,
  CommandResult,
} from "../commands/registry/types.js";
import type { ChatHistoryItem } from "../index.js";
import type { ExecutionPermissionMode } from "../tools/executionPermission";
import type { AgentEvent } from "./agentEvents.js";
import { ToCoreFromIdeOrWebviewProtocol } from "./core.js";
import { ToWebviewFromIdeOrCoreProtocol } from "./webview.js";

export interface InstalledPluginView {
  id: string;
  name: string;
  version?: string;
  description?: string;
  enabled: boolean;
  /** Contribution counts from the shared plugin loader, when known. */
  contributions?: {
    skills: number;
    commands: number;
    agents: number;
    mcpServers: number;
  };
}

/** One marketplace catalogue entry, as the management UI renders it. */
export interface PluginCatalogEntryView {
  /** "name@marketplace". */
  id: string;
  name: string;
  marketplace: string;
  version?: string;
  description?: string;
  author?: string;
  category?: string;
  tags?: string[];
  /** Human-readable provenance, e.g. "github: owner/repo" or a URL. */
  source: string;
  /** Declared component kinds (hooks/mcp/skills/…) when the catalogue says. */
  componentTypes?: string[];
  dependencies?: string[];
  installed: boolean;
  enabled?: boolean;
}

/**
 * The trust-gate preview for one install: everything the user is asked to
 * approve before any code is fetched. `install` only runs when the request
 * carries `confirmed: true`, which the GUI sends after showing this.
 */
export interface PluginInstallPreview {
  id: string;
  name: string;
  marketplace: string;
  version?: string;
  description?: string;
  author?: string;
  source: string;
  componentTypes?: string[];
  dependencies: string[];
  /**
   * Transitive dependencies with their own marketplace/source, for the
   * trust gate: confirming the top plugin must disclose code fetched
   * from other marketplaces too.
   */
  dependencySources?: string[];
  alreadyInstalled: boolean;
}

export type PluginManageRequest =
  | { action: "search"; query: string }
  | { action: "previewInstall"; id: string }
  | { action: "install"; id: string; confirmed: boolean }
  | { action: "uninstall"; id: string }
  | { action: "setEnabled"; id: string; enabled: boolean };

export interface PluginManageResult {
  status: "ok" | "error";
  /** Human-readable outcome for a toast / inline status line. */
  message?: string;
  error?: string;
  /** Refreshed installed list after a mutating action. */
  plugins?: InstalledPluginView[];
  results?: PluginCatalogEntryView[];
  preview?: PluginInstallPreview;
  /** Non-fatal note, e.g. the default marketplace could not be seeded. */
  warning?: string;
}

/** One MCP server from the shared mcp.json, as the management UI sees it. */
export interface McpServerView {
  name: string;
  /** Command line or URL the server launches/connects to. */
  target?: string;
  enabled: boolean;
  /** Env keys the entry declares (names only, never values). */
  envKeys?: string[];
}

export interface McpCatalogEntryView {
  name: string;
  title: string;
  description: string;
  /** "curated" = the bundled list; "registry" = the public MCP registry. */
  origin: "curated" | "registry";
  /** Launch command or remote URL, for the trust-gate preview. */
  target?: string;
  envKeys?: string[];
  installed: boolean;
}

export interface McpInstallPreview {
  name: string;
  title: string;
  description: string;
  origin: "curated" | "registry";
  target?: string;
  envKeys?: string[];
  alreadyInstalled: boolean;
  /**
   * Env keys already set on the existing entry (names only). A reinstall
   * preserves their values; the preview says so explicitly instead of
   * silently overwriting secrets with empty placeholders.
   */
  preservedEnvKeys?: string[];
}

export type McpManageRequest =
  | { action: "list" }
  | { action: "search"; query: string }
  | { action: "previewInstall"; name: string }
  | { action: "install"; name: string; confirmed: boolean }
  | { action: "remove"; name: string }
  | { action: "setEnabled"; name: string; enabled: boolean };

export interface McpManageResult {
  status: "ok" | "error";
  message?: string;
  error?: string;
  servers?: McpServerView[];
  results?: McpCatalogEntryView[];
  preview?: McpInstallPreview;
  warning?: string;
}

export interface AgentTurnRequest {
  sessionId: string;
  history: ChatHistoryItem[];
  /** The tool-permission mode the host holds for this turn. */
  mode: ExecutionPermissionMode;
  /** The composer mode, which selects the system prompt. */
  agentMode: "agent" | "plan" | "chat";
  modelTitle?: string;
  /** Tool policy chosen in the Tools settings page, keyed by tool name. */
  toolPolicies?: Record<string, string>;
  /** Tool group toggles, keyed by group name. */
  toolGroups?: Record<string, string>;
}

export type ToCoreFromWebviewProtocol = ToCoreFromIdeOrWebviewProtocol & {
  didChangeSelectedProfile: [{ id: string }, void];
  "permissions/setMode": [{ mode: ExecutionPermissionMode }, void];
  "plugins/list": [
    undefined,
    { plugins: InstalledPluginView[]; error?: string },
  ];
  /**
   * Plugin management (search / install / uninstall / enable / disable)
   * against the same marketplace + installed tree the CLI uses. Install is
   * two-step: `previewInstall` returns the provenance for a confirmation
   * dialog, and `install` refuses unless `confirmed` is true.
   */
  "plugins/manage": [PluginManageRequest, PluginManageResult];
  /**
   * MCP server management against the shared mcp.json (enable/disable
   * is the entry's `disabled` mark, as in the CLI). Same two-step trust gate as plugins for installs.
   */
  "mcp/manage": [McpManageRequest, McpManageResult];
  /**
   * System slash commands the host can execute on this surface, as plain
   * descriptors from the core command registry. The GUI merges these into
   * its slash dropdown ahead of config prompt commands.
   */
  "commands/list": [undefined, { commands: CommandDescriptor[] }];
  /**
   * Execute one system slash command in the host. The result is the
   * registry's discriminated union: `message` renders locally (never enters
   * model history), `prompt` expands to a normal turn, `sessionOp` asks the
   * GUI to clear/load a session, and `none` means the input was not a
   * command at all and should be sent as ordinary text.
   */
  "commands/execute": [
    { name: string; args: string[]; sessionId?: string },
    CommandResult,
  ];
  /** Runs one engine turn; events stream back as `agent/event`. */
  "agent/runTurn": [
    AgentTurnRequest,
    { turnId: string; history: ChatHistoryItem[] },
  ];
  "agent/interruptTurn": [{ sessionId: string }, void];
  "agent/permissionResponse": [
    {
      sessionId: string;
      requestId: string;
      approved: boolean;
      remember?: boolean;
    },
    void,
  ];
};
export type ToWebviewFromCoreProtocol = ToWebviewFromIdeOrCoreProtocol & {
  "agent/event": [AgentEvent, void];
};

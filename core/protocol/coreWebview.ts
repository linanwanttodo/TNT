import type { ContextUsage } from "../context/contextUsage.js";
import type {
  AcpConfigOption,
  AcpKernelInfo,
  AcpSessionState,
} from "../acp/types";
import type {
  CommandDescriptor,
  CommandResult,
} from "../commands/registry/types.js";
import type { ChatHistoryItem } from "../index.js";
import type { PermissionDecision, PermissionMode } from "../permissions/types";
import type {
  MeetingCreateRequest,
  MeetingEvent,
  MeetingHostState,
  MeetingMergePlanView,
} from "../meeting/types.js";
import type { AgentEvent, AgentQuizItemAnswer } from "./agentEvents.js";
import { ToCoreFromIdeOrWebviewProtocol } from "./core.js";
import { ToWebviewFromIdeOrCoreProtocol } from "./webview.js";

export interface StorageCategoryView {
  id: string;
  label: string;
  description: string;
  deletable: boolean;
  paths: string[];
  sizeBytes: number;
  fileCount: number;
  maxBytes?: number;
}

export interface StorageUsageView {
  root: string;
  generatedAt: string;
  totalBytes: number;
  categories: StorageCategoryView[];
  configFiles: string[];
  limits: { indexMaxBytes: number; cacheMaxBytes: number };
  limitSources: { index: string; cache: string };
  warnings: string[];
}

export interface StorageDeleteView {
  freedBytes: number;
  deleted: string[];
  errors: string[];
  usage: StorageUsageView;
}

export interface StorageUninstallView {
  ok: boolean;
  message?: string;
}

export interface StorageSessionView {
  id: string;
  kind: string;
  title?: string;
  sizeBytes: number;
  updatedAtMs: number;
  leased: boolean;
  symlinked: boolean;
}

export interface StorageSessionsView {
  sessions: StorageSessionView[];
}

export interface StorageDeleteSessionView {
  ok: boolean;
  trashedTo?: string;
  error?: string;
  sessions: StorageSessionView[];
}

export interface InstalledPluginView {
  id: string;
  name: string;
  /** Marketplace part of the id, when the id carries one. */
  marketplace?: string;
  version?: string;
  description?: string;
  author?: string;
  enabled: boolean;
  /** Contribution counts from the shared plugin loader, when known. */
  contributions?: {
    skills: number;
    commands: number;
    agents: number;
    mcpServers: number;
    hooks: number;
  };
  /**
   * Contribution names read from the plugin's own tree (also for a
   * disabled plugin: what it would contribute when re-enabled).
   */
  componentNames?: {
    skills: string[];
    commands: string[];
    agents: string[];
    mcpServers: string[];
    hooks: string[];
  };
  /**
   * Context-cost estimate computed from the real contribution files
   * (characters / 4). Absent when nothing measurable is on disk; never
   * fabricated for a catalogue entry that has not been downloaded.
   */
  tokenEstimate?: { tokens: number; chars: number };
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
  /**
   * Install count from the official marketplace statistics, only when
   * that published data names this plugin. Absent otherwise.
   */
  installs?: number;
}

/** One registered marketplace source, as the management UI renders it. */
export interface MarketplaceView {
  name: string;
  /** Human-readable provenance, e.g. "owner/marketplace-name". */
  source: string;
  /**
   * Plugins the catalogue currently lists. Absent when the cached
   * manifest could not be read (see `error`), never a fabricated zero.
   */
  available?: number;
  /** Installed plugins whose id belongs to this marketplace. */
  installed: number;
  /** Recorded last refresh/add time (ISO), when the registry has one. */
  lastUpdated?: string;
  /** Why the catalogue could not be read, when it could not. */
  error?: string;
  /**
   * Read-only external cache (another tool's marketplace directory):
   * browsable, but not removable or refreshable from here.
   */
  readOnly?: boolean;
}

/** One real plugin-system problem for the Errors tab. */
export interface PluginErrorView {
  id: string;
  title: string;
  detail: string;
  marketplace?: string;
}

/** Everything the detail page shows for one plugin, installed or not. */
export interface PluginDetailView {
  id: string;
  name: string;
  marketplace?: string;
  version?: string;
  description?: string;
  author?: string;
  category?: string;
  tags?: string[];
  /** Catalogue provenance; absent for an installed plugin with no entry. */
  source?: string;
  /** Declared component kinds from the catalogue, when stated. */
  componentTypes?: string[];
  dependencies: string[];
  /** Transitive dependencies with their own source, for trust disclosure. */
  dependencySources: string[];
  installed: boolean;
  enabled?: boolean;
  componentNames?: InstalledPluginView["componentNames"];
  tokenEstimate?: { tokens: number; chars: number };
  installs?: number;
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
  | { action: "detail"; id: string }
  | { action: "previewInstall"; id: string }
  | { action: "install"; id: string; confirmed: boolean }
  | { action: "uninstall"; id: string }
  | { action: "setEnabled"; id: string; enabled: boolean }
  /** Marketplace list + current errors, for the Marketplaces/Errors tabs. */
  | { action: "overview" }
  | { action: "addMarketplace"; source: string; name?: string }
  | { action: "removeMarketplace"; name: string }
  | { action: "refreshMarketplace"; name: string };

export interface PluginManageResult {
  status: "ok" | "error";
  /** Human-readable outcome for a toast / inline status line. */
  message?: string;
  error?: string;
  /** Refreshed installed list after a mutating action. */
  plugins?: InstalledPluginView[];
  results?: PluginCatalogEntryView[];
  preview?: PluginInstallPreview;
  detail?: PluginDetailView;
  /** Refreshed marketplace list after overview / a marketplace action. */
  marketplaces?: MarketplaceView[];
  /** Current real errors (unreadable catalogues, unknown enabled ids). */
  errors?: PluginErrorView[];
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

/**
 * The GUI's answer to a `question.requested` engine event, mirroring how
 * `agent/permissionResponse` answers `permission.requested`. `answers`
 * carries the per-question detail in request order; `answer` is the folded
 * string (plain for one question, Q/A blocks for a set) and may be sent
 * alone for the legacy single-question shape. `cancelled: true` settles
 * the ask as an error instead of an answer.
 */
export interface AgentQuestionResponse {
  sessionId: string;
  requestId: string;
  answer?: string;
  isCustomAnswer?: boolean;
  answers?: AgentQuizItemAnswer[];
  cancelled?: boolean;
}

export interface AgentTurnRequest {
  sessionId: string;
  history: ChatHistoryItem[];
  /** The tool-permission mode the host holds for this turn. */
  mode: PermissionMode;
  /** The composer mode, which selects the system prompt. */
  agentMode: "agent" | "plan" | "debug" | "chat";
  modelTitle?: string;
  /** Tool policy chosen in the Tools settings page, keyed by tool name. */
  toolPolicies?: Record<string, string>;
  /** Tool group toggles, keyed by group name. */
  toolGroups?: Record<string, string>;
  /** Code Mode read-only pilot opt-in from settings (default off). */
  codeMode?: boolean;
}

export interface SettingsSourceView {
  scope: "user" | "project" | "local";
  kind: string;
  path: string;
  readonly: boolean;
}
export interface SettingsLayerView extends SettingsSourceView {
  exists: boolean;
}
export interface SettingsAddModelInput {
  name: string;
  provider: string;
  model: string;
  apiBase?: string;
  contextLength?: number;
  roles?: string[];
}

export interface SettingsPayload {
  settings: Record<string, unknown>;
  sources?: Record<string, SettingsSourceView>;
  layers?: SettingsLayerView[];
  errors?: string[];
}

/** A machine the editor-area Agent panel can run against. */
export interface AgentPanelMachine {
  id: string;
  kind: "local" | "remote";
  /** Remote host name from the editor's remote connection, when any. */
  remoteName?: string;
  current: boolean;
}

/** Local state the editor-area Agent panel shows above its empty composer. */
export interface AgentPanelContext {
  branch?: string;
  isGit: boolean;
  machine: "local" | "remote";
  machines: AgentPanelMachine[];
}

export interface AgentPanelBranches {
  current?: string;
  branches: string[];
}

export type ToCoreFromWebviewProtocol = ToCoreFromIdeOrWebviewProtocol & {
  didChangeSelectedProfile: [{ id: string }, void];
  /** Workspace, branch and machine labels for the editor Agent panel header. */
  "agentPanel/context": [undefined, AgentPanelContext];
  "agentPanel/branches": [undefined, AgentPanelBranches];
  "agentPanel/checkoutBranch": [{ name: string }, AgentPanelBranches];
  "agentPanel/createBranch": [{ name: string }, AgentPanelBranches];
  /** Switch machines: "connect" opens the editor's remote picker. */
  "agentPanel/selectMachine": [
    { id: "local" | "remote" | "connect" },
    { ok: boolean; error?: string },
  ];
  "permissions/setMode": [{ mode: PermissionMode; sessionId?: string }, void];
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
   * Unified settings (single source of truth, core/settings). Handled
   * directly by the IDE host like `plugins/list` — deliberately NOT in the
   * webview→core pass-through list, because the host owns the
   * SettingsService (secret store + file watching) and pushes
   * `settings/changed` itself.
   */
  "settings/get": [undefined, SettingsPayload];
  "settings/update": [
    { key: string; value: unknown; layer?: "user" | "project" | "local" },
    SettingsPayload,
  ];
  /** Store a secret value host-side; the value is never echoed back. */
  "settings/setSecret": [{ name: string; value: string }, { stored: true }];
  /**
   * Dedicated controlled model channels (audit #15/#20): the generic
   * settings/update allowlist forbids `models`, so saving a model secret
   * or adding a model goes through these host-validated handlers. The
   * apiKey value is stored in secret storage and referenced as
   * `{ $secret: "model:<name>" }`; it is never echoed back.
   */
  "settings/saveModelSecret": [
    { modelName: string; value: string },
    SettingsPayload & { secretName: string },
  ];
  "settings/addModel": [
    { model: SettingsAddModelInput; apiKey?: string },
    SettingsPayload & { modelName: string; secretName?: string },
  ];
  /** Remove a settings model (and its model-level secret) host-side. */
  "settings/deleteModel": [
    { modelName: string },
    SettingsPayload & { modelName: string },
  ];
  /** Ask the host to open settings in an editor tab (singleton panel). */
  "settings/openEditor": [{ tab?: string } | undefined, void];
  /** Ask the host to open the scheduled-tasks panel in an editor tab. */
  "scheduled/openEditor": [undefined, void];
  /**
   * One-time migration report of GUI localStorage preferences. The host
   * merges them into settings (existing settings values win); on ack the
   * GUI clears the legacy keys and never reports again.
   */
  "settings/reportLocalStorage": [
    {
      language?: string;
      fontSize?: number;
      agentSettingsPrefs?: Record<string, unknown>;
    },
    { applied: string[]; ignored: string[] },
  ];
  /**
   * System slash commands the host can execute on this surface, as plain
   * descriptors from the core command registry. The GUI merges these into
   * its slash dropdown ahead of config prompt commands.
   */
  "commands/list": [undefined, { commands: CommandDescriptor[] }];
  /**
   * State directory storage usage by category, plus selective deletion and
   * the uninstall/clean-data entry (core/storage). Host-handled like settings.
   */
  "storage/usage": [undefined, StorageUsageView];
  "storage/delete": [
    { categories: string[]; confirmed: boolean },
    StorageDeleteView,
  ];
  "storage/uninstall": [
    { target: "data" | "extension"; confirmed: boolean },
    StorageUninstallView,
  ];
  /** Session files under sessions/: list with sizes, delete one to the trash. */
  "storage/sessions": [undefined, StorageSessionsView];
  "storage/deleteSession": [
    { id: string; kind?: string; confirmed: boolean },
    StorageDeleteSessionView,
  ];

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
    {
      turnId: string;
      history: ChatHistoryItem[];
      mode?: PermissionMode;
      /** The last request's context breakdown, recorded by the engine. */
      contextUsage?: ContextUsage;
    },
  ];
  "agent/interruptTurn": [{ sessionId: string }, void];
  "agent/permissionResponse": [
    {
      sessionId: string;
      requestId: string;
      approved: boolean;
      remember?: boolean;
      decision?: PermissionDecision;
    },
    void,
  ];
  /** The GUI's answer to a `question.requested` engine event. */
  "agent/questionResponse": [AgentQuestionResponse, void];
  /**
   * ACP shell: the session's kernel is either TNT native or an external
   * ACP agent. External sessions are opened before the first prompt; once
   * a prompt has been sent the kernel is locked for that session.
   */
  "acp/listKernels": [undefined, { kernels: AcpKernelInfo[] }];
  "acp/openSession": [
    {
      sessionId: string;
      kernelId: string;
      /**
       * True when rebinding a persisted session that already has history:
       * the binding starts locked, so the kernel cannot be switched.
       */
      locked?: boolean;
    },
    AcpSessionState,
  ];
  "acp/setConfigOption": [
    { sessionId: string; configId: string; value: string | boolean },
    { configOptions: AcpConfigOption[] },
  ];
  "acp/setMode": [
    { sessionId: string; modeId: string },
    { modes: AcpSessionState["modes"] },
  ];
  "acp/closeSession": [{ sessionId: string }, void];
  "acp/manageKernel": [
    {
      action: "add" | "remove" | "setEnabled";
      kernel?: {
        id: string;
        name: string;
        command: string;
        args?: string[];
        env?: Record<string, string>;
      };
      kernelId?: string;
      enabled?: boolean;
    },
    { kernels: AcpKernelInfo[] },
  ];
  /** Meeting room host protocol. The room lives in the extension host;
   * the panel renders snapshots and applies pushed events. */
  "meeting/getState": [undefined, MeetingHostState];
  "meeting/create": [MeetingCreateRequest, MeetingHostState];
  "meeting/say": [{ text: string }, MeetingHostState];
  "meeting/review": [undefined, MeetingHostState];
  "meeting/summarize": [undefined, MeetingHostState];
  "meeting/stop": [{ memberId?: string }, MeetingHostState];
  "meeting/permission": [
    { requestId: string; optionId: string | null },
    MeetingHostState,
  ];
  "meeting/mergePlan": [{ memberId: string }, MeetingMergePlanView];
  "meeting/mergeApply": [
    { memberId: string; confirmed: boolean },
    MeetingMergePlanView,
  ];
  "meeting/processLog": [{ memberId: string }, { processLog: string | null }];
  /**
   * Composer voice input: one recorded segment (WAV) transcribed by the
   * host through a Whisper-compatible endpoint. Errors are returned, not
   * thrown, so the composer can show a configure-me hint inline.
   */
  "composer/transcribe": [
    { audioBase64: string; mimeType: string },
    { text?: string; error?: string },
  ];
  /**
   * Independent lightweight side calls that never enter the main
   * conversation history (and therefore never disturb its prompt cache):
   * polish a voice transcript, optimize the composer draft, or suggest
   * the next step as ghost text. Text streams back chunk by chunk.
   */
  "composer/polishVoice": [{ text: string }, AsyncGenerator<string, void>];
  "composer/optimizePrompt": [
    { text: string; mode?: string },
    AsyncGenerator<string, void>,
  ];
  "composer/suggestNext": [
    { lastUserText: string; lastAssistantText: string },
    { suggestion?: string },
  ];
};
export type ToWebviewFromCoreProtocol = ToWebviewFromIdeOrCoreProtocol & {
  "agent/event": [AgentEvent, void];
  /** External kernel state changed outside a direct GUI request. */
  "acp/kernelStateChanged": [
    {
      sessionId: string;
      configOptions?: AcpConfigOption[];
      modes?: AcpSessionState["modes"];
      notice?: string;
    },
    void,
  ];
  "meeting/event": [MeetingEvent, void];
  /**
   * Pushed by the IDE host when the settings files change on disk (or via
   * `settings/update`), carrying the full merged settings mirror.
   */
  "settings/changed": [SettingsPayload & { changedKeys: string[] }, void];
};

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

export type ToCoreFromWebviewProtocol = ToCoreFromIdeOrWebviewProtocol & {
  didChangeSelectedProfile: [{ id: string }, void];
  "permissions/setMode": [{ mode: ExecutionPermissionMode }, void];
  "plugins/list": [
    undefined,
    { plugins: InstalledPluginView[]; error?: string },
  ];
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
  /** Ask the host to open settings in an editor tab (singleton panel). */
  "settings/openEditor": [{ tab?: string } | undefined, void];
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
  /**
   * Pushed by the IDE host when the settings files change on disk (or via
   * `settings/update`), carrying the full merged settings mirror.
   */
  "settings/changed": [SettingsPayload & { changedKeys: string[] }, void];
};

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
  "settings/get": [
    undefined,
    { settings: Record<string, unknown>; errors?: string[] },
  ];
  "settings/update": [
    { key: string; value: unknown; layer?: "user" | "project" | "local" },
    { settings: Record<string, unknown>; errors?: string[] },
  ];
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
  /**
   * Pushed by the IDE host when the settings files change on disk (or via
   * `settings/update`), carrying the full merged settings mirror.
   */
  "settings/changed": [
    { settings: Record<string, unknown>; changedKeys: string[] },
    void,
  ];
};

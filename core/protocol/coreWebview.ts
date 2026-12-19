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
  /** Code Mode read-only pilot opt-in from settings (default off). */
  codeMode?: boolean;
}

export type ToCoreFromWebviewProtocol = ToCoreFromIdeOrWebviewProtocol & {
  didChangeSelectedProfile: [{ id: string }, void];
  "permissions/setMode": [{ mode: ExecutionPermissionMode }, void];
  "plugins/list": [
    undefined,
    { plugins: InstalledPluginView[]; error?: string },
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

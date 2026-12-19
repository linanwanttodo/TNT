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
};

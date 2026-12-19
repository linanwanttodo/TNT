/**
 * ACP host: binds GUI sessions to external ACP agent processes and runs
 * turns on them, translating `session/update` notifications into the same
 * `AgentEvent` stream the native engine produces.
 *
 * Session rules:
 * - A GUI session may switch kernels freely until its first prompt is sent;
 *   after that it is locked, because each agent owns its session format and
 *   histories cannot be handed over mid-conversation.
 * - Selecting the native kernel closes any external binding (when unlocked)
 *   and reports empty config options; the GUI then uses the native path.
 *
 * Reverse requests from the agent: permission requests are forwarded to the
 * GUI (`permission.requested` event + `agent/permissionResponse`), text
 * file read/write is served for real but confined to the workspace, and
 * terminals / unknown methods get an honest JSON-RPC method-not-found
 * (terminals were declared unsupported in `initialize`).
 *
 * Like `kernels.ts`, this module avoids `vscode` imports for testability;
 * `VsCodeMessenger` injects the workspace root and GUI callbacks.
 */

import crypto from "crypto";
import fs from "fs";
import path from "path";

import {
  normalizeConfigOptions,
  normalizeModes,
  mapSessionUpdate,
} from "core/acp/updateMapping";
import type {
  AcpConfigOption,
  AcpSessionState,
  AcpWireContentBlock,
  AcpWireRequestPermissionParams,
  AcpWireRequestPermissionResult,
} from "core/acp/types";
import type { ChatHistoryItem, ToolCallState } from "core";
import {
  createEventSequence,
  type AgentEvent,
  type AgentEventInput,
} from "core/protocol/agentEvents";

import {
  AcpClient,
  AcpRpcError,
  JSON_RPC_INVALID_PARAMS,
  JSON_RPC_METHOD_NOT_FOUND,
} from "./client";
import { NATIVE_KERNEL_ID, type KernelRegistry } from "./kernels";

export interface KernelStateChangedPayload {
  sessionId: string;
  configOptions?: AcpConfigOption[];
  modes?: AcpSessionState["modes"];
  notice?: string;
}

export interface AcpHostDeps {
  kernels: KernelRegistry;
  workspaceRoot: () => string | undefined;
  sendKernelStateChanged: (payload: KernelStateChangedPayload) => void;
}

interface PendingPermission {
  options: AcpWireRequestPermissionParams["options"];
  resolve: (result: AcpWireRequestPermissionResult) => void;
}

interface ActiveTurn {
  turnId: string;
  emit: (event: AgentEvent) => void;
  next: (event: AgentEventInput) => AgentEvent;
  assistantText: string;
  reasoningText: string;
  toolStates: Map<string, ToolCallState>;
  toolNames: Map<string, string>;
  pendingPermissions: Map<string, PendingPermission>;
  interrupted: boolean;
}

interface Binding {
  kernelId: string;
  kernelName: string;
  client: AcpClient;
  acpSessionId: string;
  locked: boolean;
  configOptions: AcpConfigOption[];
  modes: AcpSessionState["modes"];
  agentName?: string;
  activeTurn: ActiveTurn | null;
}

export class AcpHost {
  private readonly bindings = new Map<string, Binding>();

  constructor(private readonly deps: AcpHostDeps) {}

  hasExternalBinding(sessionId: string): boolean {
    return this.bindings.has(sessionId);
  }

  /** Display name of the bound external kernel/agent, if any. */
  bindingDisplayName(sessionId: string): string | undefined {
    const binding = this.bindings.get(sessionId);
    return binding?.agentName ?? binding?.kernelName;
  }

  private stateOf(binding: Binding): AcpSessionState {
    return {
      kernelId: binding.kernelId,
      configOptions: binding.configOptions,
      modes: binding.modes,
      agentName: binding.agentName,
    };
  }

  async openSession(
    sessionId: string,
    kernelId: string,
  ): Promise<AcpSessionState> {
    const existing = this.bindings.get(sessionId);
    if (existing && existing.kernelId === kernelId) {
      return this.stateOf(existing);
    }
    if (existing?.locked) {
      throw new Error(
        `Session is locked to kernel "${existing.kernelId}" because a ` +
          `prompt has already been sent; start a new session to switch ` +
          `kernels.`,
      );
    }
    if (existing) {
      this.closeBinding(sessionId, existing);
    }

    if (kernelId === NATIVE_KERNEL_ID) {
      return { kernelId, configOptions: [], modes: null };
    }

    const kernel = this.deps.kernels.get(kernelId);
    if (!kernel) {
      throw new Error(`Unknown ACP kernel "${kernelId}".`);
    }
    if (!kernel.enabled) {
      throw new Error(`ACP kernel "${kernel.name}" is disabled.`);
    }
    if (!kernel.installed || !kernel.command) {
      throw new Error(
        `ACP kernel "${kernel.name}" is not available. ` +
          (kernel.installHint ?? ""),
      );
    }

    const workspaceRoot = this.deps.workspaceRoot();
    if (!workspaceRoot) {
      throw new Error(
        "Open a workspace folder before starting an external ACP kernel.",
      );
    }

    // The binding is registered before initialize so reverse requests and
    // notifications arriving during startup have somewhere to land; it is
    // removed again if startup fails.
    let binding: Binding | null = null;
    const client = new AcpClient({
      command: kernel.command,
      args: kernel.args,
      env: kernel.env,
      cwd: workspaceRoot,
      onNotification: (method, params) => {
        if (binding) {
          this.onAgentNotification(sessionId, binding, method, params);
        }
      },
      onRequest: (method, params) => {
        if (!binding) {
          return Promise.reject(
            new AcpRpcError(
              "ACP session is still starting.",
              JSON_RPC_INVALID_PARAMS,
            ),
          );
        }
        return this.onAgentRequest(sessionId, binding, method, params);
      },
    });
    binding = {
      kernelId,
      kernelName: kernel.name,
      client,
      acpSessionId: "",
      locked: false,
      configOptions: [],
      modes: null,
      activeTurn: null,
    };
    this.bindings.set(sessionId, binding);

    try {
      const initialize = await client.initialize();
      binding.agentName =
        initialize.agentInfo?.title ??
        initialize.agentInfo?.name ??
        undefined;
      const session = await client.newSession(workspaceRoot);
      binding.acpSessionId = session.sessionId;
      binding.configOptions = normalizeConfigOptions(session.configOptions);
      binding.modes = normalizeModes(session.modes);
    } catch (error) {
      this.bindings.delete(sessionId);
      client.dispose();
      throw error instanceof Error
        ? error
        : new Error(`Failed to start ACP kernel "${kernel.name}".`);
    }

    return this.stateOf(binding);
  }

  async setConfigOption(
    sessionId: string,
    configId: string,
    value: string | boolean,
  ): Promise<{ configOptions: AcpConfigOption[] }> {
    const binding = this.requireBinding(sessionId);
    const result = await binding.client.setConfigOption(
      binding.acpSessionId,
      configId,
      value,
    );
    binding.configOptions = normalizeConfigOptions(result.configOptions);
    return { configOptions: binding.configOptions };
  }

  async setMode(
    sessionId: string,
    modeId: string,
  ): Promise<{ modes: AcpSessionState["modes"] }> {
    const binding = this.requireBinding(sessionId);
    // Agents without mode support reject here; the error is passed through
    // rather than pretending the mode changed.
    await binding.client.setMode(binding.acpSessionId, modeId);
    if (binding.modes) {
      binding.modes = { ...binding.modes, currentModeId: modeId };
    } else {
      binding.modes = {
        currentModeId: modeId,
        availableModes: [{ id: modeId, name: modeId }],
      };
    }
    return { modes: binding.modes };
  }

  async closeSession(sessionId: string): Promise<void> {
    const binding = this.bindings.get(sessionId);
    if (binding) {
      this.closeBinding(sessionId, binding);
    }
  }

  disposeAll(): void {
    for (const [sessionId, binding] of [...this.bindings]) {
      this.closeBinding(sessionId, binding);
    }
  }

  private requireBinding(sessionId: string): Binding {
    const binding = this.bindings.get(sessionId);
    if (!binding) {
      throw new Error(
        "No external ACP kernel is open for this session; open one first.",
      );
    }
    return binding;
  }

  private closeBinding(sessionId: string, binding: Binding): void {
    this.bindings.delete(sessionId);
    if (binding.activeTurn) {
      for (const pending of binding.activeTurn.pendingPermissions.values()) {
        pending.resolve({ outcome: { outcome: "cancelled" } });
      }
      binding.activeTurn.pendingPermissions.clear();
    }
    binding.client.dispose();
  }

  /**
   * Runs one turn on the bound external kernel. Mirrors the native path:
   * failures are reported as `turn.failed` events and the (partial)
   * history is still returned, so the GUI settles the same way.
   */
  async runExternalTurn(
    sessionId: string,
    history: ChatHistoryItem[],
    emit: (event: AgentEvent) => void,
  ): Promise<{ turnId: string; history: ChatHistoryItem[] }> {
    const binding = this.requireBinding(sessionId);
    if (binding.activeTurn) {
      throw new Error("A turn is already running on this ACP session.");
    }

    const promptBlocks = promptBlocksFromHistory(history);
    const userText = promptBlocks
      .filter(
        (block): block is Extract<AcpWireContentBlock, { type: "text" }> =>
          block.type === "text",
      )
      .map((block) => block.text)
      .join("\n");

    const turnId = crypto.randomUUID();
    const sequence = createEventSequence(sessionId, turnId);
    const turn: ActiveTurn = {
      turnId,
      emit,
      next: sequence.next,
      assistantText: "",
      reasoningText: "",
      toolStates: new Map(),
      toolNames: new Map(),
      pendingPermissions: new Map(),
      interrupted: false,
    };
    binding.activeTurn = turn;
    // The first prompt locks the kernel for this session.
    binding.locked = true;

    const send = (event: AgentEventInput): void => {
      emit(turn.next(event));
    };

    send({
      type: "turn.started",
      model: binding.agentName ?? binding.kernelName,
      historyLength: history.length,
      userInput: userText,
    });

    try {
      const result = await binding.client.prompt(
        binding.acpSessionId,
        promptBlocks,
      );
      if (result.stopReason === "cancelled" || turn.interrupted) {
        send({
          type: "turn.interrupted",
          reason: "cancelled",
          notice: "Turn cancelled.",
        });
      } else {
        if (result.stopReason !== "end_turn") {
          send({
            type: "notice",
            message: `Agent stopped: ${result.stopReason}.`,
          });
        }
        send({ type: "turn.completed", content: turn.assistantText });
      }
    } catch (error) {
      const message =
        error instanceof Error ? error.message : String(error);
      if (turn.interrupted) {
        send({
          type: "turn.interrupted",
          reason: "cancelled",
          notice: message,
        });
      } else {
        send({ type: "turn.failed", message });
      }
    } finally {
      for (const pending of turn.pendingPermissions.values()) {
        pending.resolve({ outcome: { outcome: "cancelled" } });
      }
      turn.pendingPermissions.clear();
      binding.activeTurn = null;
    }

    const assistantItem: ChatHistoryItem = {
      message: { role: "assistant", content: turn.assistantText },
      contextItems: [],
      ...(turn.toolStates.size > 0
        ? { toolCallStates: [...turn.toolStates.values()] }
        : {}),
      ...(turn.reasoningText
        ? {
            reasoning: {
              active: false,
              text: turn.reasoningText,
              startAt: Date.now(),
              endAt: Date.now(),
            },
          }
        : {}),
    };
    return { turnId, history: [...history, assistantItem] };
  }

  /** Returns true when an external turn was interrupted. */
  interrupt(sessionId: string): boolean {
    const binding = this.bindings.get(sessionId);
    if (!binding?.activeTurn) {
      return false;
    }
    binding.activeTurn.interrupted = true;
    for (const pending of binding.activeTurn.pendingPermissions.values()) {
      pending.resolve({ outcome: { outcome: "cancelled" } });
    }
    binding.activeTurn.pendingPermissions.clear();
    binding.client.cancel(binding.acpSessionId);
    return true;
  }

  /** Returns true when the response matched a pending ACP permission. */
  resolvePermission(
    sessionId: string,
    requestId: string,
    approved: boolean,
    remember?: boolean,
  ): boolean {
    const binding = this.bindings.get(sessionId);
    const pending = binding?.activeTurn?.pendingPermissions.get(requestId);
    if (!binding?.activeTurn || !pending) {
      return false;
    }
    binding.activeTurn.pendingPermissions.delete(requestId);

    const preferredKinds = approved
      ? remember
        ? ["allow_always", "allow_once"]
        : ["allow_once", "allow_always"]
      : remember
        ? ["reject_always", "reject_once"]
        : ["reject_once", "reject_always"];
    const option = preferredKinds
      .map((kind) => pending.options.find((o) => o.kind === kind))
      .find(Boolean);
    pending.resolve(
      option
        ? { outcome: { outcome: "selected", optionId: option.optionId } }
        : { outcome: { outcome: "cancelled" } },
    );
    return true;
  }

  private onAgentNotification(
    sessionId: string,
    binding: Binding,
    method: string,
    params: unknown,
  ): void {
    if (method !== "session/update") {
      // Unknown notifications are surfaced, not swallowed.
      this.deps.sendKernelStateChanged({
        sessionId,
        notice: `Unmapped ACP notification: "${method}".`,
      });
      return;
    }
    const update =
      params && typeof params === "object"
        ? (params as { update?: unknown }).update
        : undefined;
    const turn = binding.activeTurn;
    const mapped = mapSessionUpdate(update, turn?.toolNames);

    if (mapped.configOptions) {
      binding.configOptions = mapped.configOptions;
      this.deps.sendKernelStateChanged({
        sessionId,
        configOptions: mapped.configOptions,
      });
    }
    if (mapped.currentModeId) {
      if (binding.modes) {
        binding.modes = {
          ...binding.modes,
          currentModeId: mapped.currentModeId,
        };
      }
      this.deps.sendKernelStateChanged({
        sessionId,
        modes: binding.modes,
      });
    }

    if (!turn) {
      // Outside a turn there is no event stream; route notices through
      // kernel-state so the GUI can still show them.
      for (const event of mapped.events) {
        if (event.type === "notice") {
          this.deps.sendKernelStateChanged({
            sessionId,
            notice: event.message,
          });
        }
      }
      return;
    }

    for (const event of mapped.events) {
      this.applyToTurn(turn, event);
      turn.emit(turn.next(event));
    }
  }

  /** Accumulates the persisted history item from the live event stream. */
  private applyToTurn(turn: ActiveTurn, event: AgentEventInput): void {
    switch (event.type) {
      case "content.delta":
        turn.assistantText += event.delta;
        break;
      case "reasoning.delta":
        turn.reasoningText += event.delta;
        break;
      case "tool.started": {
        const id = event.toolCallId ?? crypto.randomUUID();
        turn.toolNames.set(id, event.toolName);
        if (!turn.toolStates.has(id)) {
          turn.toolStates.set(id, {
            toolCallId: id,
            toolCall: {
              id,
              type: "function",
              function: {
                name: event.toolName,
                arguments: JSON.stringify(event.args ?? {}),
              },
            },
            status: "calling",
            parsedArgs: event.args ?? {},
          });
        }
        break;
      }
      case "tool.updated": {
        const state = event.toolCallId
          ? turn.toolStates.get(event.toolCallId)
          : undefined;
        if (state) {
          state.status = event.status;
        }
        break;
      }
      case "tool.finished": {
        const id = event.toolCallId ?? crypto.randomUUID();
        turn.toolNames.set(id, event.toolName);
        let state = turn.toolStates.get(id);
        if (!state) {
          state = {
            toolCallId: id,
            toolCall: {
              id,
              type: "function",
              function: {
                name: event.toolName,
                arguments: JSON.stringify(event.args ?? {}),
              },
            },
            status: event.status,
            parsedArgs: event.args ?? {},
          };
          turn.toolStates.set(id, state);
        }
        state.status = event.status;
        if (event.result !== undefined) {
          state.output = [
            {
              name: "Tool Result",
              description: "Tool execution result",
              content: event.result,
            },
          ];
        }
        break;
      }
      default:
        break;
    }
  }

  private async onAgentRequest(
    _sessionId: string,
    binding: Binding,
    method: string,
    params: unknown,
  ): Promise<unknown> {
    switch (method) {
      case "session/request_permission":
        return this.requestPermission(
          binding,
          params as AcpWireRequestPermissionParams,
        );
      case "fs/read_text_file":
        return this.readTextFile(params);
      case "fs/write_text_file":
        return this.writeTextFile(params);
      default:
        // Includes terminal/* (declared unsupported) and elicitation/*.
        throw new AcpRpcError(
          `Method not found: ${method} (TNT does not implement it)`,
          JSON_RPC_METHOD_NOT_FOUND,
        );
    }
  }

  private requestPermission(
    binding: Binding,
    params: AcpWireRequestPermissionParams,
  ): Promise<AcpWireRequestPermissionResult> {
    const turn = binding.activeTurn;
    if (!turn) {
      // No live turn means no GUI prompt to attach the question to.
      return Promise.resolve({ outcome: { outcome: "cancelled" } });
    }
    const requestId = crypto.randomUUID();
    const toolCall = params?.toolCall ?? { toolCallId: "" };
    return new Promise((resolve) => {
      turn.pendingPermissions.set(requestId, {
        options: params?.options ?? [],
        resolve,
      });
      turn.emit(
        turn.next({
          type: "permission.requested",
          requestId,
          toolCallId: toolCall.toolCallId || undefined,
          toolName: toolCall.name ?? toolCall.title ?? "tool",
          toolArgs: toolCall.rawInput ?? {},
        }),
      );
    });
  }

  /** Resolves an agent-supplied path, confined to the workspace root. */
  private resolveWorkspacePath(rawPath: unknown): string {
    const workspaceRoot = this.deps.workspaceRoot();
    if (!workspaceRoot) {
      throw new AcpRpcError(
        "No workspace folder is open.",
        JSON_RPC_INVALID_PARAMS,
      );
    }
    if (typeof rawPath !== "string" || !rawPath) {
      throw new AcpRpcError(
        "A file path is required.",
        JSON_RPC_INVALID_PARAMS,
      );
    }
    const root = fs.realpathSync(workspaceRoot);
    const resolved = path.resolve(root, rawPath);
    // Resolve symlinks on the deepest existing ancestor so a symlinked
    // directory cannot smuggle the path outside the workspace.
    let existing = resolved;
    while (!fs.existsSync(existing) && path.dirname(existing) !== existing) {
      existing = path.dirname(existing);
    }
    const realExisting = fs.realpathSync(existing);
    const realResolved = path.join(
      realExisting,
      path.relative(existing, resolved),
    );
    if (
      realResolved !== root &&
      !realResolved.startsWith(root + path.sep)
    ) {
      throw new AcpRpcError(
        `Path "${rawPath}" is outside the workspace; TNT only serves ` +
          `files inside the workspace to ACP agents.`,
        JSON_RPC_INVALID_PARAMS,
      );
    }
    return realResolved;
  }

  private readTextFile(params: unknown): { content: string } {
    const { path: rawPath, line, limit } = (params ?? {}) as {
      path?: unknown;
      line?: unknown;
      limit?: unknown;
    };
    const filePath = this.resolveWorkspacePath(rawPath);
    let content: string;
    try {
      content = fs.readFileSync(filePath, "utf8");
    } catch (error) {
      throw new AcpRpcError(
        `Could not read "${String(rawPath)}": ` +
          (error instanceof Error ? error.message : String(error)),
        JSON_RPC_INVALID_PARAMS,
      );
    }
    if (typeof line === "number" || typeof limit === "number") {
      const lines = content.split("\n");
      const start = typeof line === "number" ? Math.max(0, line - 1) : 0;
      const end =
        typeof limit === "number" ? start + Math.max(0, limit) : undefined;
      content = lines.slice(start, end).join("\n");
    }
    return { content };
  }

  private writeTextFile(params: unknown): Record<string, never> {
    const { path: rawPath, content } = (params ?? {}) as {
      path?: unknown;
      content?: unknown;
    };
    if (typeof content !== "string") {
      throw new AcpRpcError(
        "fs/write_text_file requires string content.",
        JSON_RPC_INVALID_PARAMS,
      );
    }
    const filePath = this.resolveWorkspacePath(rawPath);
    try {
      fs.mkdirSync(path.dirname(filePath), { recursive: true });
      fs.writeFileSync(filePath, content, "utf8");
    } catch (error) {
      throw new AcpRpcError(
        `Could not write "${String(rawPath)}": ` +
          (error instanceof Error ? error.message : String(error)),
        JSON_RPC_INVALID_PARAMS,
      );
    }
    return {};
  }
}

/**
 * Builds ACP prompt blocks from the last user message in the history.
 * Text parts become text blocks; `data:` image URLs become ACP image
 * blocks; remote image URLs cannot be fetched here, so they are passed as
 * resource links for the agent to resolve (or reject) itself.
 */
export function promptBlocksFromHistory(
  history: ChatHistoryItem[],
): AcpWireContentBlock[] {
  for (let i = history.length - 1; i >= 0; i--) {
    const item = history[i];
    if (item.message.role !== "user") {
      continue;
    }
    const content = item.message.content;
    if (typeof content === "string") {
      return [{ type: "text", text: content }];
    }
    const blocks: AcpWireContentBlock[] = [];
    for (const part of content) {
      if (part.type === "text") {
        blocks.push({ type: "text", text: part.text });
      } else if (part.type === "imageUrl") {
        const url = part.imageUrl.url;
        const dataMatch = /^data:([^;,]+);base64,(.*)$/s.exec(url);
        if (dataMatch) {
          blocks.push({
            type: "image",
            mimeType: dataMatch[1],
            data: dataMatch[2],
          });
        } else {
          blocks.push({ type: "resource_link", uri: url, name: "image" });
        }
      }
      // Audio parts have no ACP prompt mapping here and are skipped.
    }
    return blocks.length > 0 ? blocks : [{ type: "text", text: "" }];
  }
  return [{ type: "text", text: "" }];
}

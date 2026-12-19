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
 * (terminals were declared unsupported in `initialize`). Writes always need
 * GUI approval first (an external agent must not silently rewrite the
 * workspace, let alone .git/hooks or .vscode/settings), and reading a
 * sensitive file (.env and friends) needs approval too. Without a live
 * turn there is no GUI prompt to ask, so those requests are denied.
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
  JSON_RPC_PERMISSION_DENIED,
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
  /**
   * Called when a session becomes locked to an external kernel (first
   * prompt sent, or a persisted locked session rebound). The messenger
   * persists the kernel id on the session record so a restart rebinds
   * the same kernel instead of silently using the native engine.
   */
  onKernelLocked?: (sessionId: string, kernelId: string) => void;
}

/** Env prefixes each preset kernel may inherit from the host environment
 * (its own provider's auth/config vars). User kernels get none: anything
 * they need goes in their configured env explicitly. */
const PRESET_ENV_PREFIXES: Record<string, string[]> = {
  "claude-code": ["ANTHROPIC_", "CLAUDE_"],
  codex: ["OPENAI_", "CODEX_"],
  gemini: ["GEMINI_", "GOOGLE_"],
};

interface PendingPermission {
  options: AcpWireRequestPermissionParams["options"];
  resolve: (result: AcpWireRequestPermissionResult) => void;
  /** Host-internal approvals (fs write / sensitive read) also learn which
   * option kind the user picked, so "always" can be remembered. */
  onSelectedKind?: (kind: string | null) => void;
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
  /** Non-sensitive paths the user approved with "always" for this binding. */
  alwaysApprovedWrites: Set<string>;
}

export class AcpHost {
  private readonly bindings = new Map<string, Binding>();
  /** Per-session chain serializing open/close so concurrent calls cannot
   * spawn two agents and leak one binding. */
  private readonly sessionChains = new Map<string, Promise<unknown>>();

  private withSessionLock<T>(
    sessionId: string,
    fn: () => Promise<T>,
  ): Promise<T> {
    const previous = this.sessionChains.get(sessionId) ?? Promise.resolve();
    const run = previous.then(fn, fn);
    // Keep the chain alive across failures without leaking rejections.
    this.sessionChains.set(
      sessionId,
      run.then(
        () => undefined,
        () => undefined,
      ),
    );
    return run;
  }

  constructor(private readonly deps: AcpHostDeps) {}

  hasExternalBinding(sessionId: string): boolean {
    return this.bindings.has(sessionId);
  }

  /** Kernel id of the bound external kernel, if any. */
  bindingKernelId(sessionId: string): string | undefined {
    return this.bindings.get(sessionId)?.kernelId;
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
    options?: { locked?: boolean },
  ): Promise<AcpSessionState> {
    // Serialize per session: two concurrent opens (double click, GUI
    // reload racing a pick) must not spawn two agents and leak one.
    return this.withSessionLock(sessionId, () =>
      this.openSessionLocked(sessionId, kernelId, options),
    );
  }

  private async openSessionLocked(
    sessionId: string,
    kernelId: string,
    options?: { locked?: boolean },
  ): Promise<AcpSessionState> {
    const existing = this.bindings.get(sessionId);
    if (existing && existing.kernelId === kernelId) {
      if (options?.locked && !existing.locked) {
        existing.locked = true;
        this.deps.onKernelLocked?.(sessionId, kernelId);
      }
      return this.stateOf(existing);
    }
    if (existing?.locked || (existing && options?.locked)) {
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
      if (options?.locked) {
        throw new Error(
          "This session is locked to an external ACP kernel; it cannot " +
            "be rebound to the native kernel.",
        );
      }
      return { kernelId, configOptions: [], modes: null };
    }

    const kernel = this.deps.kernels.getLaunchInfo(kernelId);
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
    let client: AcpClient;
    try {
      client = new AcpClient({
        command: kernel.command,
        args: kernel.args,
        env: kernel.env,
        envAllowlistPrefixes: PRESET_ENV_PREFIXES[kernelId] ?? [],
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
    } catch (error) {
      // e.g. Windows quoting rejection for kernel command/args.
      throw error instanceof Error
        ? error
        : new Error(`Failed to start ACP kernel "${kernel.name}".`);
    }
    binding = {
      kernelId,
      kernelName: kernel.name,
      client,
      acpSessionId: "",
      locked: options?.locked ?? false,
      configOptions: [],
      modes: null,
      activeTurn: null,
      alwaysApprovedWrites: new Set(),
    };
    this.bindings.set(sessionId, binding);

    try {
      const initialize = await client.initialize();
      binding.agentName =
        initialize.agentInfo?.title ?? initialize.agentInfo?.name ?? undefined;
      const session = await client.newSession(workspaceRoot);
      binding.acpSessionId = session.sessionId;
      binding.configOptions = normalizeConfigOptions(session.configOptions);
      binding.modes = normalizeModes(session.modes);
      if (this.bindings.get(sessionId) !== binding) {
        // Disposed/replaced while starting up; do not resurrect it.
        client.dispose();
        throw new Error(
          `ACP kernel "${kernel.name}" session was closed while starting.`,
        );
      }
    } catch (error) {
      if (this.bindings.get(sessionId) === binding) {
        this.bindings.delete(sessionId);
      }
      client.dispose();
      throw error instanceof Error
        ? error
        : new Error(`Failed to start ACP kernel "${kernel.name}".`);
    }

    if (binding.locked) {
      this.deps.onKernelLocked?.(sessionId, kernelId);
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
    return this.withSessionLock(sessionId, async () => {
      const binding = this.bindings.get(sessionId);
      if (binding) {
        this.closeBinding(sessionId, binding);
      }
    });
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
    if (this.bindings.get(sessionId) === binding) {
      this.bindings.delete(sessionId);
    }
    if (binding.activeTurn) {
      for (const pending of binding.activeTurn.pendingPermissions.values()) {
        pending.onSelectedKind?.(null);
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
    if (!binding.locked) {
      binding.locked = true;
      this.deps.onKernelLocked?.(sessionId, binding.kernelId);
    }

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
      const message = error instanceof Error ? error.message : String(error);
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
        pending.onSelectedKind?.(null);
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
      pending.onSelectedKind?.(null);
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

    // Never amplify the user's choice: approving once must not select
    // allow_always just because the agent offered no allow_once (that
    // would silently grant standing permission), and likewise for
    // reject. Downgrading remember -> once is safe and allowed. When no
    // acceptable option exists the request is cancelled, not upgraded.
    const preferredKinds = approved
      ? remember
        ? ["allow_always", "allow_once"]
        : ["allow_once"]
      : remember
        ? ["reject_always", "reject_once"]
        : ["reject_once"];
    const option = preferredKinds
      .map((kind) => pending.options.find((o) => o.kind === kind))
      .find(Boolean);
    pending.onSelectedKind?.(option?.kind ?? null);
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
        return this.readTextFile(binding, params);
      case "fs/write_text_file":
        return this.writeTextFile(binding, params);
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
    if (realResolved !== root && !realResolved.startsWith(root + path.sep)) {
      throw new AcpRpcError(
        `Path "${rawPath}" is outside the workspace; TNT only serves ` +
          `files inside the workspace to ACP agents.`,
        JSON_RPC_INVALID_PARAMS,
      );
    }
    return realResolved;
  }

  /**
   * Asks the user (via the live turn's permission UI) to approve an fs
   * operation the agent requested. Returns false when there is no live
   * turn to ask on, the user rejects, or the turn is interrupted - the
   * caller then denies the operation rather than doing it silently.
   * Sensitive paths only ever get allow_once: no standing approval.
   */
  private requestFsApproval(
    binding: Binding,
    request: {
      operation: "read" | "write";
      filePath: string;
      relativePath: string;
      sensitiveReason: string | null;
      contentBytes?: number;
    },
  ): Promise<boolean> {
    if (
      request.operation === "write" &&
      !request.sensitiveReason &&
      binding.alwaysApprovedWrites.has(request.filePath)
    ) {
      return Promise.resolve(true);
    }
    const turn = binding.activeTurn;
    if (!turn) {
      return Promise.resolve(false);
    }
    const requestId = crypto.randomUUID();
    const options = request.sensitiveReason
      ? [
          {
            optionId: "allow-once",
            name: "Allow once",
            kind: "allow_once" as const,
          },
          {
            optionId: "reject-once",
            name: "Reject",
            kind: "reject_once" as const,
          },
        ]
      : [
          {
            optionId: "allow-once",
            name: "Allow once",
            kind: "allow_once" as const,
          },
          {
            optionId: "allow-always",
            name: "Always allow writes to this file",
            kind: "allow_always" as const,
          },
          {
            optionId: "reject-once",
            name: "Reject",
            kind: "reject_once" as const,
          },
        ];
    return new Promise<boolean>((resolve) => {
      turn.pendingPermissions.set(requestId, {
        options,
        resolve: () => undefined,
        onSelectedKind: (kind) => {
          if (kind === "allow_always" && !request.sensitiveReason) {
            binding.alwaysApprovedWrites.add(request.filePath);
          }
          resolve(kind === "allow_once" || kind === "allow_always");
        },
      });
      turn.emit(
        turn.next({
          type: "permission.requested",
          requestId,
          toolCallId: requestId,
          toolName: request.sensitiveReason
            ? `${request.operation === "write" ? "Write" : "Read"} sensitive file`
            : "Write file",
          toolArgs: {
            path: request.relativePath,
            ...(request.sensitiveReason
              ? { sensitive: request.sensitiveReason }
              : {}),
            ...(request.contentBytes !== undefined
              ? { bytes: request.contentBytes }
              : {}),
          },
        }),
      );
    });
  }

  private relativeToWorkspace(filePath: string): string {
    const workspaceRoot = this.deps.workspaceRoot();
    if (!workspaceRoot) {
      return filePath;
    }
    try {
      return path.relative(fs.realpathSync(workspaceRoot), filePath);
    } catch {
      return filePath;
    }
  }

  private async readTextFile(
    binding: Binding,
    params: unknown,
  ): Promise<{ content: string }> {
    const {
      path: rawPath,
      line,
      limit,
    } = (params ?? {}) as {
      path?: unknown;
      line?: unknown;
      limit?: unknown;
    };
    const filePath = this.resolveWorkspacePath(rawPath);
    const relativePath = this.relativeToWorkspace(filePath);
    const sensitiveReason = sensitivePathReason(relativePath);
    if (sensitiveReason) {
      const approved = await this.requestFsApproval(binding, {
        operation: "read",
        filePath,
        relativePath,
        sensitiveReason,
      });
      if (!approved) {
        throw new AcpRpcError(
          `Reading "${relativePath}" was denied: it is a sensitive file ` +
            `(${sensitiveReason}) and the user did not approve the read.`,
          JSON_RPC_PERMISSION_DENIED,
        );
      }
    }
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

  private async writeTextFile(
    binding: Binding,
    params: unknown,
  ): Promise<Record<string, never>> {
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
    const relativePath = this.relativeToWorkspace(filePath);
    const sensitiveReason = sensitivePathReason(relativePath);
    // Every agent write needs approval; sensitive paths additionally
    // never get a standing ("always") approval.
    const approved = await this.requestFsApproval(binding, {
      operation: "write",
      filePath,
      relativePath,
      sensitiveReason,
      contentBytes: Buffer.byteLength(content, "utf8"),
    });
    if (!approved) {
      throw new AcpRpcError(
        `Writing "${relativePath}" was denied: ` +
          (sensitiveReason
            ? `it is a sensitive path (${sensitiveReason}) and the user ` +
              `did not approve the write.`
            : `the user did not approve the write.`),
        JSON_RPC_PERMISSION_DENIED,
      );
    }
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
 * Why a workspace-relative path is sensitive for agent fs access, or null.
 * Sensitive reads/writes always need one-time user approval: .git and
 * .vscode content can execute code on the next git/VS Code action, and
 * .env-style files hold secrets an external agent should not exfiltrate
 * into its provider's context without the user seeing the request.
 */
export function sensitivePathReason(relativePath: string): string | null {
  const segments = relativePath.split(/[\\/]+/).filter(Boolean);
  const basename = (segments[segments.length - 1] ?? "").toLowerCase();
  for (const segment of segments) {
    const lower = segment.toLowerCase();
    if (lower === ".git") {
      return "inside .git (hooks/config can execute code)";
    }
    if (lower === ".vscode") {
      return "inside .vscode (settings/tasks can execute code)";
    }
    if (lower === ".ssh" || lower === ".aws" || lower === ".gnupg") {
      return `inside ${lower} (credentials)`;
    }
    if (lower === ".tnt" || lower === ".continue") {
      return `inside ${lower} (agent configuration may hold keys)`;
    }
  }
  if (
    (basename === ".env" || basename.startsWith(".env.")) &&
    !/\.env\.(example|sample|template|dist)$/.test(basename)
  ) {
    return "environment file (may hold secrets)";
  }
  if (
    [".npmrc", ".netrc", ".pypirc", ".git-credentials", "credentials"].includes(
      basename,
    ) ||
    /^id_(rsa|ed25519|ecdsa|dsa)(\.pub)?$/.test(basename) ||
    basename.endsWith(".pem") ||
    basename.endsWith(".key")
  ) {
    return "credential file";
  }
  return null;
}

/**
 * Builds ACP prompt blocks from the last user message in the history.
 * Text parts become text blocks; `data:` image URLs become ACP image
 * blocks; remote image URLs cannot be fetched here, so they are passed as
 * resource links for the agent to resolve (or reject) itself.
 *
 * @-mention context items are included as text blocks with their gathered
 * content: dropping them silently would send the external agent a prompt
 * missing exactly the files the user attached. Audio parts have no ACP
 * prompt mapping here, so they become an explicit omission note instead
 * of vanishing.
 */
export function promptBlocksFromHistory(
  history: ChatHistoryItem[],
): AcpWireContentBlock[] {
  for (let i = history.length - 1; i >= 0; i--) {
    const item = history[i];
    if (item.message.role !== "user") {
      continue;
    }
    const blocks: AcpWireContentBlock[] = [];
    const content = item.message.content;
    if (typeof content === "string") {
      if (content) {
        blocks.push({ type: "text", text: content });
      }
    } else {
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
        } else if (part.type === "audio") {
          blocks.push({
            type: "text",
            text: "[Audio attachment omitted: this external ACP kernel prompt has no audio mapping.]",
          });
        }
      }
    }
    for (const contextItem of item.contextItems ?? []) {
      const uri = contextItem.uri?.value;
      const header = uri
        ? `[Attached context: ${contextItem.name} (${uri})]`
        : `[Attached context: ${contextItem.name}]`;
      blocks.push({
        type: "text",
        text: contextItem.content
          ? header + "\n" + contextItem.content
          : header,
      });
      if (uri && contextItem.uri?.type === "file") {
        blocks.push({
          type: "resource_link",
          uri: uri.startsWith("file://") ? uri : "file://" + uri,
          name: contextItem.name,
        });
      }
    }
    return blocks.length > 0 ? blocks : [{ type: "text", text: "" }];
  }
  return [{ type: "text", text: "" }];
}

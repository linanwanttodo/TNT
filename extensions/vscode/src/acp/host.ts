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
  type AgentEditEvent,
  type AgentEvent,
  type AgentEventInput,
} from "core/protocol/agentEvents";

import {
  AcpClient,
  AcpRpcError,
  JSON_RPC_FILE_CONFLICT,
  JSON_RPC_INVALID_PARAMS,
  JSON_RPC_METHOD_NOT_FOUND,
  JSON_RPC_PERMISSION_DENIED,
} from "./client";
import type { BundledAgentLaunch } from "./bundled";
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
  /**
   * Called after an ACP session is bound (new or loaded) so the host can
   * persist the agent's own session id on the editor session record.
   */
  onSessionOpened?: (
    sessionId: string,
    kernelId: string,
    acpSessionId: string,
  ) => void;
  /**
   * Resolves and extracts the TNT agent bundled inside the extension for the
   * built-in kernel. Injected by the extension host (it needs the extension
   * path and global storage); tests can provide a launch plan directly.
   */
  prepareBundledAgent?: () => BundledAgentLaunch;
  /**
   * Edit lifecycle received from the agent's tool calls (`_meta.tnt.edit`
   * plus any ACP `diff` content). The extension's editor bridge uses these
   * events to apply/highlight edits in the open VS Code editor.
   */
  onEditEvent?: (sessionId: string, edit: AgentEditEvent) => void;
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

  /** ACP agent session id of the bound kernel, if any. */
  bindingAcpSessionId(sessionId: string): string | undefined {
    return this.bindings.get(sessionId)?.acpSessionId;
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
    options?: { locked?: boolean; acpSessionId?: string },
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
    options?: { locked?: boolean; acpSessionId?: string },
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

    const kernel = this.deps.kernels.getLaunchInfo(kernelId);
    if (!kernel) {
      throw new Error(`Unknown ACP kernel "${kernelId}".`);
    }
    if (!kernel.enabled) {
      throw new Error(`ACP kernel "${kernel.name}" is disabled.`);
    }
    if (kernel.kind !== "bundled" && (!kernel.installed || !kernel.command)) {
      throw new Error(
        `ACP kernel "${kernel.name}" is not available. ` +
          (kernel.installHint ?? ""),
      );
    }

    const workspaceRoot = this.deps.workspaceRoot();
    if (!workspaceRoot) {
      throw new Error(
        "Open a workspace folder before starting the TNT or an external ACP kernel.",
      );
    }

    const bundled =
      kernel.kind === "bundled" ? this.deps.prepareBundledAgent?.() : undefined;
    if (kernel.kind === "bundled" && !bundled) {
      throw new Error(
        `The bundled TNT agent for kernel "${kernel.name}" is not available ` +
          `in this extension build.`,
      );
    }

    // The binding is registered before initialize so reverse requests and
    // notifications arriving during startup have somewhere to land; it is
    // removed again if startup fails.
    let binding: Binding | null = null;
    let client: AcpClient;
    let newClient = (launch: BundledAgentLaunch | undefined): AcpClient =>
      new AcpClient({
        command: launch ? launch.command : (kernel.command ?? ""),
        args: launch ? launch.args : kernel.args,
        env: launch ? launch.env : kernel.env,
        envAllowlistPrefixes: PRESET_ENV_PREFIXES[kernelId] ?? [],
        inheritHostEnv: Boolean(launch ?? bundled),
        serveFs: !(launch ?? bundled),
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
    try {
      client = newClient(bundled);
    } catch (error) {
      // e.g. Windows quoting rejection for kernel command/args.
      throw error instanceof Error
        ? error
        : new Error(`Failed to start ACP kernel "${kernel.name}".`);
    }
    let activeLaunch = bundled;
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
      let initialize: Awaited<ReturnType<AcpClient["initialize"]>> | undefined;
      const fallbacks: BundledAgentLaunch[] = [];
      for (let next = bundled?.fallback; next; next = next.fallback) {
        fallbacks.push(next);
      }
      let lastReason = "";
      let initialized = false;
      const attempts: Array<BundledAgentLaunch | undefined> = [
        bundled,
        ...fallbacks,
      ];
      for (let attempt = 0; attempt < attempts.length; attempt++) {
        if (attempt > 0) {
          const nextLaunch = attempts[attempt];
          client.dispose();
          activeLaunch = nextLaunch;
          client = newClient(nextLaunch);
          binding.client = client;
        }
        try {
          initialize = await client.initialize();
          initialized = true;
          break;
        } catch (error) {
          lastReason = error instanceof Error ? error.message : String(error);
          if (attempt === attempts.length - 1) {
            throw error;
          }
        }
      }
      if (!initialized || !initialize) {
        throw new Error(`No compatible TNT kernel could start: ${lastReason}`);
      }
      if (activeLaunch && bundled && activeLaunch !== bundled) {
        this.deps.sendKernelStateChanged({
          sessionId,
          notice:
            `Kernel v${bundled.version ?? "?"} (${bundled.source ?? "external"}) ` +
            `is incompatible with this extension: ${lastReason}. ` +
            `Using TNT kernel v${activeLaunch.version ?? "?"} (${activeLaunch.source ?? "bundled"}).`,
        });
      }
      binding.agentName =
        initialize.agentInfo?.title ?? initialize.agentInfo?.name ?? undefined;
      let session:
        | { sessionId: string; modes?: unknown; configOptions?: unknown }
        | undefined;
      let restoreFailed = false;
      if (
        options?.acpSessionId &&
        initialize.agentCapabilities?.loadSession === true
      ) {
        try {
          session = await client.loadSession(
            options.acpSessionId,
            workspaceRoot,
          );
        } catch {
          // The agent no longer has that transcript; start a fresh session
          // instead of bricking the editor session, and say so: the GUI
          // keeps showing the old messages, which the agent cannot recall.
          restoreFailed = true;
          session = undefined;
        }
      }
      if (!session) {
        session = await client.newSession(workspaceRoot);
      }
      if (restoreFailed) {
        this.deps.sendKernelStateChanged({
          sessionId,
          notice:
            `Could not restore the previous ${kernel.name} session; ` +
            `started a new agent session. Earlier messages stay visible, ` +
            `but the agent does not remember them.`,
        });
      }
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

    this.deps.onSessionOpened?.(sessionId, kernelId, binding.acpSessionId);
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

  /** Applies a GUI permission/agent mode to the agent when it supports it. */
  private async applyMode(binding: Binding, modeId: string): Promise<void> {
    const option = binding.configOptions.find((option) => option.id === "mode");
    const available =
      option?.type === "select"
        ? option.options.flatMap((entry) =>
            "value" in entry
              ? [entry.value]
              : entry.options.map((o) => o.value),
          )
        : undefined;
    if (available && !available.includes(modeId)) {
      return;
    }
    if (option?.type === "select" && option.currentValue === modeId) {
      return;
    }
    try {
      await binding.client.setMode(binding.acpSessionId, modeId);
      if (binding.modes) {
        binding.modes = { ...binding.modes, currentModeId: modeId };
      }
    } catch {
      // Agents without mode support keep their own default.
    }
  }

  /** Picks the agent's model option matching the GUI's selected model title. */
  private async applyModelTitle(
    binding: Binding,
    modelTitle: string,
  ): Promise<void> {
    const option = binding.configOptions.find(
      (option) => option.id === "model" && option.type === "select",
    );
    if (!option || option.type !== "select") {
      return;
    }
    const matches = option.options.flatMap((entry) =>
      "value" in entry ? [entry] : entry.options,
    );
    const value = matches.find(
      (candidate) =>
        candidate.name === modelTitle ||
        candidate.name.startsWith(`${modelTitle} (`),
    )?.value;
    if (!value || value === option.currentValue) {
      return;
    }
    try {
      const result = await binding.client.setConfigOption(
        binding.acpSessionId,
        "model",
        value,
      );
      binding.configOptions = normalizeConfigOptions(result.configOptions);
    } catch {
      // The model picker also writes shared config; a model the agent cannot
      // switch to yet must not block the turn.
    }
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
    options?: { mode?: string; modelTitle?: string },
  ): Promise<{ turnId: string; history: ChatHistoryItem[] }> {
    const binding = this.requireBinding(sessionId);
    if (binding.activeTurn) {
      throw new Error("A turn is already running on this ACP session.");
    }
    if (options?.mode) {
      await this.applyMode(binding, options.mode);
    }
    if (options?.modelTitle) {
      await this.applyModelTitle(binding, options.modelTitle);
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
      this.notifyEdit(sessionId, event);
      this.applyToTurn(turn, event);
      turn.emit(turn.next(event));
    }
  }

  private notifyEdit(sessionId: string, event: AgentEventInput): void {
    const edit =
      "edit" in event && event.edit ? (event.edit as AgentEditEvent) : null;
    if (edit) {
      this.deps.onEditEvent?.(sessionId, edit);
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
    const locations = Array.isArray(toolCall.locations)
      ? (toolCall.locations as unknown[])
      : undefined;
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
          ...(toolCall.title ? { toolTitle: toolCall.title } : {}),
          ...(toolCall.kind ? { toolKind: toolCall.kind } : {}),
          ...(locations ? { locations } : {}),
          ...(params?.options?.length
            ? {
                permissionOptions: params.options.map((option) => ({
                  optionId: option.optionId,
                  name: option.name,
                  kind: option.kind,
                })),
              }
            : {}),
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
    // directory cannot smuggle the path outside the workspace. Existence
    // is probed with lstat, not existsSync: existsSync follows links, so
    // a dangling symlink (leaf or intermediate directory) looks absent,
    // the walk stops at its parent inside the workspace, and the later
    // write would follow the link and land outside. A dangling link is
    // refused outright - its target does not exist yet, so there is no
    // real path to show on the approval card or check for containment.
    let existing = resolved;
    for (;;) {
      let stat: fs.Stats;
      try {
        stat = fs.lstatSync(existing);
      } catch (error) {
        const code = (error as NodeJS.ErrnoException).code;
        if (
          (code === "ENOENT" || code === "ENOTDIR") &&
          path.dirname(existing) !== existing
        ) {
          existing = path.dirname(existing);
          continue;
        }
        throw new AcpRpcError(
          `Path "${rawPath}" cannot be resolved: ` +
            (error instanceof Error ? error.message : String(error)),
          JSON_RPC_INVALID_PARAMS,
        );
      }
      if (stat.isSymbolicLink()) {
        try {
          fs.realpathSync(existing);
        } catch {
          throw new AcpRpcError(
            `Path "${rawPath}" goes through a dangling symbolic link ` +
              `("${path.relative(root, existing) || existing}"); TNT ` +
              `refuses to serve it because the link target does not ` +
              `exist and cannot be verified inside the workspace.`,
            JSON_RPC_INVALID_PARAMS,
          );
        }
      }
      break;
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
      /** Diff/content preview for writes, shown on the approval card. */
      preview?: FsWritePreview;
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
            operation: request.operation,
            ...(request.sensitiveReason
              ? { sensitive: request.sensitiveReason }
              : {}),
            ...(request.contentBytes !== undefined
              ? { bytes: request.contentBytes }
              : {}),
            // The approval card must show what is being approved, not
            // just a path and a byte count (blind approval). Writes
            // carry a diff/content preview; sensitive reads carry the
            // path + reason above and deliberately no content.
            ...(request.preview
              ? {
                  preview: request.preview.text,
                  previewTruncated: request.preview.truncated,
                  isNewFile: request.preview.isNewFile,
                }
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
      // The approval wait is a window where the path could be swapped
      // for a link elsewhere; only read what was actually approved.
      if (this.resolveWorkspacePath(rawPath) !== filePath) {
        throw new AcpRpcError(
          `Reading "${relativePath}" was denied: the path changed ` +
            `while approval was pending.`,
          JSON_RPC_PERMISSION_DENIED,
        );
      }
    }
    let content: string;
    try {
      content = readFileNoFollow(filePath);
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
    // Snapshot the on-disk content before asking the user: the approval
    // card shows this version, so a write must not overwrite a newer
    // version edited while the user was deciding.
    const originalFingerprint = fileFingerprint(filePath);
    // Preview for the approval card: current on-disk content (when it
    // exists and is small enough to diff) vs the agent's new content.
    let oldContent: string | null = null;
    let oldContentNote: string | undefined;
    try {
      const stat = fs.statSync(filePath);
      if (stat.size > MAX_PREVIEW_OLD_BYTES) {
        oldContent = "";
        oldContentNote =
          `existing file is ${stat.size} bytes; ` +
          `its current content is not shown`;
      } else {
        oldContent = readFileNoFollow(filePath);
      }
    } catch {
      oldContent = null; // does not exist yet (or unreadable): new file
    }
    // Every agent write needs approval; sensitive paths additionally
    // never get a standing ("always") approval.
    const approved = await this.requestFsApproval(binding, {
      operation: "write",
      filePath,
      relativePath,
      sensitiveReason,
      contentBytes: Buffer.byteLength(content, "utf8"),
      preview: buildFsWritePreview({
        oldContent,
        oldContentNote,
        newContent: content,
        sensitive: sensitiveReason !== null,
      }),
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
    // Re-resolve after the approval wait: if the path was swapped for a
    // link (dangling or pointing elsewhere) while the user deliberated,
    // it no longer matches what was approved and must not be written.
    if (this.resolveWorkspacePath(rawPath) !== filePath) {
      throw new AcpRpcError(
        `Writing "${relativePath}" was denied: the path changed while ` +
          `approval was pending.`,
        JSON_RPC_PERMISSION_DENIED,
      );
    }
    if (fileFingerprint(filePath) !== originalFingerprint) {
      throw new AcpRpcError(
        `Writing "${relativePath}" was refused: ${originalFingerprint === null ? "the file was created" : "the file changed"} on disk while approval was pending.`,
        JSON_RPC_FILE_CONFLICT,
      );
    }
    try {
      fs.mkdirSync(path.dirname(filePath), { recursive: true });
      // The parent may have been created (or swapped) since resolution;
      // verify its real location is still inside the workspace before
      // writing through it.
      const workspaceRoot = this.deps.workspaceRoot();
      const root = workspaceRoot ? fs.realpathSync(workspaceRoot) : null;
      const realParent = fs.realpathSync(path.dirname(filePath));
      if (
        !root ||
        (realParent !== root && !realParent.startsWith(root + path.sep))
      ) {
        throw new AcpRpcError(
          `Writing "${relativePath}" was denied: its parent directory ` +
            `is outside the workspace.`,
          JSON_RPC_PERMISSION_DENIED,
        );
      }
      writeFileNoFollow(filePath, content);
    } catch (error) {
      if (error instanceof AcpRpcError) {
        throw error;
      }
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
 * Reads a file without following a final-component symbolic link.
 * resolveWorkspacePath already returns the real target, so a link at
 * this exact path can only have been swapped in after resolution;
 * O_NOFOLLOW makes that fail instead of silently reading the target.
 * (O_NOFOLLOW is unavailable on Windows, where this degrades to a plain
 * read and the resolution/approval checks above still apply.)
 */
function readFileNoFollow(filePath: string): string {
  const fd = fs.openSync(
    filePath,
    fs.constants.O_RDONLY | (fs.constants.O_NOFOLLOW ?? 0),
  );
  try {
    return fs.readFileSync(fd, "utf8");
  } finally {
    fs.closeSync(fd);
  }
}

/** Write counterpart of readFileNoFollow: never writes through a link. */
function writeFileNoFollow(filePath: string, content: string): void {
  const fd = fs.openSync(
    filePath,
    fs.constants.O_WRONLY |
      fs.constants.O_CREAT |
      fs.constants.O_TRUNC |
      (fs.constants.O_NOFOLLOW ?? 0),
    0o666,
  );
  try {
    fs.writeFileSync(fd, content, "utf8");
  } finally {
    fs.closeSync(fd);
  }
}

/** Files above this size are fingerprinted by metadata plus head/tail samples. */
export const FINGERPRINT_FULL_HASH_BYTES = 8 * 1024 * 1024;
const FINGERPRINT_SAMPLE_BYTES = 64 * 1024;

/**
 * Fingerprint of a file, or null when it does not exist. Small files are
 * hashed in full; large ones use size, mtime and head/tail samples so the
 * extension host never blocks hashing hundreds of megabytes twice per write
 * approval.
 */
export function fileFingerprint(filePath: string): string | null {
  let fd: number;
  try {
    fd = fs.openSync(
      filePath,
      fs.constants.O_RDONLY | (fs.constants.O_NOFOLLOW ?? 0),
    );
  } catch (error) {
    const code = (error as NodeJS.ErrnoException).code;
    if (code === "ENOENT" || code === "ENOTDIR") {
      return null;
    }
    throw error;
  }
  try {
    const stat = fs.fstatSync(fd);
    const digest = crypto.createHash("sha256");
    if (stat.size <= FINGERPRINT_FULL_HASH_BYTES) {
      const buffer = Buffer.allocUnsafe(64 * 1024);
      let bytesRead: number;
      while (
        (bytesRead = fs.readSync(fd, buffer, 0, buffer.length, null)) > 0
      ) {
        digest.update(buffer.subarray(0, bytesRead));
      }
      return digest.digest("hex");
    }
    digest.update(`${stat.size}:${stat.mtimeMs}:`);
    const sample = Buffer.allocUnsafe(FINGERPRINT_SAMPLE_BYTES);
    const head = fs.readSync(fd, sample, 0, sample.length, 0);
    digest.update(sample.subarray(0, head));
    const tailStart = Math.max(0, stat.size - FINGERPRINT_SAMPLE_BYTES);
    const tail = fs.readSync(fd, sample, 0, sample.length, tailStart);
    digest.update(sample.subarray(0, tail));
    return digest.digest("hex");
  } finally {
    fs.closeSync(fd);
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
    if (
      lower === ".ssh" ||
      lower === ".aws" ||
      lower === ".gnupg" ||
      lower === ".kube" ||
      lower === ".docker" ||
      lower === ".azure" ||
      lower === "gcloud" ||
      lower === ".password-store" ||
      lower === ".terraform"
    ) {
      return `inside ${lower} (credentials)`;
    }
    if (lower === ".tnt" || lower === ".continue") {
      return `inside ${lower} (agent configuration may hold keys)`;
    }
  }
  if (
    (basename === ".env" ||
      basename.startsWith(".env.") ||
      basename === ".envrc" ||
      basename.startsWith(".envrc.") ||
      basename === ".flaskenv") &&
    !/\.env\.(example|sample|template|dist)$/.test(basename)
  ) {
    return "environment file (may hold secrets)";
  }
  if (
    [
      ".npmrc",
      ".netrc",
      ".pypirc",
      ".git-credentials",
      "credentials",
      ".credentials",
      ".authinfo",
      ".pgpass",
      ".my.cnf",
      ".boto",
      ".s3cfg",
      ".terraformrc",
      ".htpasswd",
      "kubeconfig",
      ".kubeconfig",
      "wallet.dat",
      "keystore.json",
    ].includes(basename) ||
    // credentials.json / google-credentials.yml / service-account*.json /
    // secrets.toml and friends (but not source files like credentials.ts)
    /(^|[-_.])credentials\.(json|ya?ml|toml|ini)$/.test(basename) ||
    /(^|[-_.])secrets\.(json|ya?ml|toml|ini)$/.test(basename) ||
    /service[-_]account.*\.json$/.test(basename) ||
    /firebase-adminsdk.*\.json$/.test(basename) ||
    /^id_(rsa|ed25519|ecdsa|dsa)(\.pub)?$/.test(basename) ||
    /_(rsa|ed25519|ecdsa|dsa)$/.test(basename) ||
    // Key/certificate containers and state files that embed secrets.
    /\.(pem|key|p12|pfx|keystore|jks|ppk|kdbx|ovpn|tfstate|tfvars)$/.test(
      basename,
    )
  ) {
    return "credential file";
  }
  return null;
}

export interface FsWritePreview {
  text: string;
  truncated: boolean;
  isNewFile: boolean;
}

/** Old content larger than this is not read for the approval diff. */
const MAX_PREVIEW_OLD_BYTES = 256 * 1024;
const MAX_PREVIEW_LINES = 120;
const MAX_PREVIEW_CHARS = 6000;
const MAX_PREVIEW_LINE_CHARS = 300;

/**
 * Builds the approval-card preview for an agent fs write: a line diff
 * of old vs new content (or the new content for a new file), capped
 * with an explicit truncation marker so the user knows when they are
 * not seeing everything. For sensitive files the existing content is
 * never shown (it would copy secrets into the chat history); only the
 * agent's proposed new content is previewed.
 */
export function buildFsWritePreview(input: {
  oldContent: string | null;
  oldContentNote?: string;
  newContent: string;
  sensitive: boolean;
}): FsWritePreview {
  const isNewFile = input.oldContent === null;
  if (input.newContent.includes("\0")) {
    return {
      text: "(binary content; preview not shown)",
      truncated: true,
      isNewFile,
    };
  }
  const newLines = splitLines(input.newContent);
  let lines: string[];
  if (input.sensitive) {
    lines = [
      isNewFile
        ? "(new sensitive file; proposed content:)"
        : "(existing sensitive content is not shown; proposed new content:)",
      ...newLines.map((line) => `+ ${line}`),
    ];
  } else if (isNewFile) {
    lines = ["(new file)", ...newLines.map((line) => `+ ${line}`)];
  } else if (input.oldContentNote) {
    lines = [
      `(${input.oldContentNote}; proposed new content:)`,
      ...newLines.map((line) => `+ ${line}`),
    ];
  } else if (input.oldContent === input.newContent) {
    lines = ["(no changes: new content is identical to the current file)"];
  } else {
    lines = diffLines(splitLines(input.oldContent ?? ""), newLines);
  }
  return capPreview(lines, isNewFile);
}

function splitLines(content: string): string[] {
  const lines = content.split("\n");
  if (lines.length > 1 && lines[lines.length - 1] === "") {
    lines.pop();
  }
  return lines;
}

/** Line diff with common prefix/suffix trimmed; LCS for the middle. */
function diffLines(oldLines: string[], newLines: string[]): string[] {
  let start = 0;
  while (
    start < oldLines.length &&
    start < newLines.length &&
    oldLines[start] === newLines[start]
  ) {
    start++;
  }
  let oldEnd = oldLines.length;
  let newEnd = newLines.length;
  while (
    oldEnd > start &&
    newEnd > start &&
    oldLines[oldEnd - 1] === newLines[newEnd - 1]
  ) {
    oldEnd--;
    newEnd--;
  }
  const context = 3;
  const out: string[] = [];
  for (let i = Math.max(0, start - context); i < start; i++) {
    out.push(`  ${oldLines[i]}`);
  }
  const oldMid = oldLines.slice(start, oldEnd);
  const newMid = newLines.slice(start, newEnd);
  if (oldMid.length * newMid.length <= 360_000) {
    out.push(...lcsDiff(oldMid, newMid));
  } else {
    out.push(...oldMid.map((line) => `- ${line}`));
    out.push(...newMid.map((line) => `+ ${line}`));
  }
  for (let i = oldEnd; i < Math.min(oldLines.length, oldEnd + context); i++) {
    out.push(`  ${oldLines[i]}`);
  }
  return out;
}

function lcsDiff(oldLines: string[], newLines: string[]): string[] {
  const rows = oldLines.length;
  const cols = newLines.length;
  const dp: number[][] = Array.from({ length: rows + 1 }, () =>
    new Array<number>(cols + 1).fill(0),
  );
  for (let i = rows - 1; i >= 0; i--) {
    for (let j = cols - 1; j >= 0; j--) {
      dp[i][j] =
        oldLines[i] === newLines[j]
          ? dp[i + 1][j + 1] + 1
          : Math.max(dp[i + 1][j], dp[i][j + 1]);
    }
  }
  const out: string[] = [];
  let i = 0;
  let j = 0;
  while (i < rows && j < cols) {
    if (oldLines[i] === newLines[j]) {
      out.push(`  ${oldLines[i]}`);
      i++;
      j++;
    } else if (dp[i + 1][j] >= dp[i][j + 1]) {
      out.push(`- ${oldLines[i]}`);
      i++;
    } else {
      out.push(`+ ${newLines[j]}`);
      j++;
    }
  }
  while (i < rows) {
    out.push(`- ${oldLines[i++]}`);
  }
  while (j < cols) {
    out.push(`+ ${newLines[j++]}`);
  }
  return out;
}

function capPreview(lines: string[], isNewFile: boolean): FsWritePreview {
  let truncated = false;
  const capped = lines.map((line) => {
    if (line.length > MAX_PREVIEW_LINE_CHARS) {
      truncated = true;
      return `${line.slice(0, MAX_PREVIEW_LINE_CHARS)}…`;
    }
    return line;
  });
  let shown = capped;
  if (capped.length > MAX_PREVIEW_LINES) {
    truncated = true;
    shown = capped.slice(0, MAX_PREVIEW_LINES);
  }
  let text = shown.join("\n");
  if (text.length > MAX_PREVIEW_CHARS) {
    truncated = true;
    text = text.slice(0, MAX_PREVIEW_CHARS);
  }
  if (truncated) {
    text +=
      `\n… (preview truncated: showing part of ${lines.length} lines; ` +
      `approve only if the visible part is enough, or reject and ask ` +
      `the agent to make a smaller change)`;
  }
  return { text, truncated, isNewFile };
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

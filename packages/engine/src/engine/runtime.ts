import type { ChatHistoryItem } from "core/index.js";

import { promptCacheKeyForSession } from "../cache/promptCacheKey.js";
import type { PermissionMode } from "../permissions/types.js";
import { services as baseServices } from "../services/index.js";
import type { ServicesType } from "../services/index.js";

import { createIsolatedChatHistory, type EngineServices } from "./context.js";
import { runWithScope } from "./runtimeContext.js";

export interface SessionRuntimeOptions {
  /** The conversation this runtime owns; also its prompt cache slot. */
  sessionId?: string;
  parentSessionId?: string;
  cwd?: string;
  /** Model name this runtime reports through `model.getState()`. */
  model?: string;
  permissionMode?: PermissionMode;
  isHeadless?: boolean;
  initialHistory?: ChatHistoryItem[];
  /** Host-owned chat history. Unset creates one isolated for this runtime. */
  chatHistory?: EngineServices["chatHistory"];
  /** Host session adapter; null leaves `session` unset so the caller keeps its own. */
  session?: EngineServices["session"] | null;
  /** Host-specific services layered over the process defaults. */
  serviceOverrides?: Partial<ServicesType>;
  /** Host-specific engine services layered over the runtime fields. */
  engineOverrides?: Partial<EngineServices>;
  /** MCP connections owned by this runtime. */
  mcpServers?: Map<string, unknown>;
  /** Hook handlers registered for this runtime. */
  hookHandlers?: Map<string, unknown>;
  /** Telemetry attributes scoped to this runtime. */
  telemetryTags?: Record<string, string>;
}

let runtimeCounter = 0;

function nextSessionId(): string {
  runtimeCounter += 1;
  return `runtime-${process.pid}-${runtimeCounter}`;
}

/**
 * One isolated agent runtime: its own session identity, working directory,
 * model selection, permission mode, chat history, MCP/hook registries and
 * telemetry tags. Code running inside `run` sees this runtime through
 * `engineServices()` and `currentServices()`; two runtimes can turn at once in
 * the same process without sharing history or cache keys.
 */
export class SessionRuntime {
  readonly sessionId: string;
  readonly parentSessionId?: string;
  readonly cwd: string;
  readonly modelName?: string;
  readonly permissionMode: PermissionMode;
  readonly isHeadless: boolean;
  readonly chatHistory: EngineServices["chatHistory"];
  readonly mcpServers: Map<string, unknown>;
  readonly hookHandlers: Map<string, unknown>;
  readonly telemetryTags: Record<string, string>;
  readonly services: ServicesType;
  private readonly engineServicesSet: EngineServices;
  private historyGeneration = 0;

  constructor(options: SessionRuntimeOptions = {}) {
    this.sessionId = options.sessionId ?? nextSessionId();
    this.parentSessionId = options.parentSessionId;
    this.cwd = options.cwd ?? process.cwd();
    this.modelName = options.model;
    this.permissionMode = options.permissionMode ?? "default";
    this.isHeadless = options.isHeadless ?? false;
    this.chatHistory =
      options.chatHistory ??
      createIsolatedChatHistory(options.initialHistory ?? []);
    this.mcpServers = options.mcpServers ?? new Map();
    this.hookHandlers = options.hookHandlers ?? new Map();
    this.telemetryTags = {
      "session.id": this.sessionId,
      "workspace.path": this.cwd,
      ...(this.modelName ? { "model.name": this.modelName } : {}),
      ...(options.telemetryTags ?? {}),
    };

    const baseEngine = baseServices as unknown as EngineServices;
    const runtimeEngine: EngineServices = {
      chatHistory: this.chatHistory,
      systemMessage:
        options.engineOverrides?.systemMessage ?? baseEngine.systemMessage,
      emit: options.engineOverrides?.emit,
      permissionManager:
        options.engineOverrides?.permissionManager ??
        baseEngine.permissionManager,
      tools: options.engineOverrides?.tools ?? baseEngine.tools,
      ...(options.session === null
        ? {}
        : {
            session: options.session ?? {
              promptCacheKey: () => this.promptCacheKey(),
              current: () => ({ history: this.chatHistory.getHistory() }),
              historyGeneration: () => this.historyGeneration,
              replaceHistoryIfGeneration: (generation, history) => {
                if (generation !== this.historyGeneration) return false;
                this.chatHistory.setHistory(history);
                this.historyGeneration += 1;
                return true;
              },
            },
          }),
      toolPermissions: this.buildPermissions(baseEngine),
      model: this.buildModel(baseEngine),
      ...options.engineOverrides,
    };
    this.engineServicesSet = runtimeEngine;

    this.services = {
      ...baseServices,
      chatHistory: this.chatHistory as unknown as ServicesType["chatHistory"],
      ...options.serviceOverrides,
    } as ServicesType;
  }

  private buildPermissions(
    base: EngineServices,
  ): EngineServices["toolPermissions"] {
    const override = base.toolPermissions;
    return {
      isHeadless: () => this.isHeadless,
      getCurrentMode: () => this.permissionMode,
      getState: () => {
        const state = override.getState();
        if (state.currentMode === this.permissionMode) return state;
        return { ...state, currentMode: this.permissionMode };
      },
    };
  }

  private buildModel(base: EngineServices): EngineServices["model"] {
    if (!this.modelName) return base.model;
    return {
      getState: () => {
        const state = base.model?.getState?.() ?? {
          llmApi: null,
          model: null,
          assistant: null,
        };
        const model = state.model ?? ({ provider: "runtime" } as never);
        return {
          ...state,
          model: { ...model, name: this.modelName as string },
        };
      },
    };
  }

  promptCacheKey(): string {
    return promptCacheKeyForSession({
      sessionId: this.sessionId,
      parentSessionId: this.parentSessionId,
    });
  }

  engineServices(): EngineServices {
    return this.engineServicesSet;
  }

  /** Runs `fn` with this runtime installed as the current service scope. */
  run<T>(fn: () => T): T {
    return runWithScope(
      { engine: this.engineServicesSet, services: this.services },
      fn,
    );
  }
}

export function createRuntime(
  options: SessionRuntimeOptions = {},
): SessionRuntime {
  return new SessionRuntime(options);
}

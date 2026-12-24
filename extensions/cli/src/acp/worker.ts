/* eslint-disable max-lines */
import fs from "fs";
import path from "path";

import * as acp from "@agentclientprotocol/sdk";
import type { ModelConfig } from "@tnt/config-yaml";
import type { BaseLlmApi } from "@tnt/openai-adapters";
import {
  putAttachment,
  readAttachment,
} from "core/attachments/attachmentStore.js";
import { loadSettings } from "core/config/settings.js";
import {
  extractToolTargets,
  isLiveEditTool,
} from "core/edit/liveEdit/partialArguments.js";
import {
  fireSessionEnd,
  fireSessionStart,
  fireStop,
  fireUserPromptSubmit,
  takeSessionStartContext,
} from "core/hooks/fireHook.js";
import type {
  ChatHistoryItem,
  MessageContent,
  MessagePart,
} from "core/index.js";
import type { PermissionMode } from "core/permissions/types.js";
import { setAdditionalWorkspaceDirectories } from "core/permissions/workspacePath.js";
import { SERVICE_NAMES, type ModelServiceState } from "core/services/types.js";
import {
  startAgentTurn,
  type AgentTurnController,
} from "core/session/controller.js";
import {
  getCurrentSession,
  saveSession,
  selectSession,
  loadOrCreateSessionById,
  loadSessionById,
  getSessionUsage,
} from "core/session/index.js";
import { assertSessionId } from "core/session/paths.js";
import { prepareTurn, requestHistory } from "core/session/prepareTurn.js";
import { sessionStore } from "core/session/store.js";
import { getVersion } from "core/startup/version.js";
import { getTerminalRunner, setTerminalRunner } from "core/terminal/runner.js";
import { readTodoState } from "core/tools/todo.js";
import { setWorkspaceFileService } from "core/tools/workspaceFiles.js";
import { sameDirectory } from "core/util/canonicalPath.js";
import { logger } from "core/util/log.js";
import { composeServedPrompt } from "core/utils/promptNotes.js";
import {
  countChatHistoryTokens,
  getModelContextLimit,
} from "core/utils/tokenizer.js";

import { contentWithAttachments, expandMentions } from "../agent/atMentions.js";
import { consolidateMemoryAfterTurn } from "../memory/sessionConsolidation.js";
import {
  initializeServices,
  serviceContainer,
  services,
} from "../services/index.js";
import { titleSessionIfUntitled } from "../session/title.js";
import { configureConsoleForHeadless, safeStderr } from "../startup/init.js";

import {
  ACP_MODE_IDS,
  applyConfigOption,
  applyThoughtLevel,
  buildConfigOptions,
  effectiveThoughtLevel,
  modeState,
  parseModeId,
} from "./configOptions.js";
import { invalidParams, internalError, sessionNotFound } from "./errors.js";
import { toMcpServerConfig } from "./mcp.js";
import { requestToolPermission } from "./permissions.js";
import { createAcpTerminalRunner } from "./terminal.js";
import { createStdioStream } from "./transport.js";
import {
  acpUsagePayload,
  editSegmentUpdate,
  eventToUpdate,
  planUpdateFromTodoResult,
  planUpdateFromTodos,
  sendUpdate,
  toolTitle,
  usageUpdate,
} from "./updates.js";

interface WorkerState {
  sessionId: string;
  configPath?: string;
  booted: boolean;
  prepared: boolean;
  mcpInjected: boolean;
  mode: PermissionMode;
  clientCapabilities?: acp.ClientCapabilities;
  active?: AgentTurnController;
  updateChain: Promise<void>;
}

function textOfContent(content: unknown): string {
  if (typeof content === "string") return content;
  if (!Array.isArray(content)) return "";
  return content
    .map((part) => {
      if (!part || typeof part !== "object") return "";
      const block = part as {
        type?: string;
        text?: string;
        uri?: string;
        resource?: { text?: string };
      };
      if (block.type === "text") return block.text ?? "";
      if (block.type === "resource_link") return block.uri ?? "";
      if (block.type === "resource") return block.resource?.text ?? "";
      return "";
    })
    .filter(Boolean)
    .join("\n\n");
}

function audioFormat(mimeType: string): "wav" | "mp3" {
  const mime = mimeType.toLowerCase();
  if (mime.includes("wav")) return "wav";
  if (mime.includes("mpeg") || mime.includes("mp3")) return "mp3";
  throw invalidParams(`Unsupported audio MIME type: ${mimeType}`);
}

function promptContent(blocks: acp.ContentBlock[]): {
  content: MessageContent;
  text: string;
} {
  const parts: MessagePart[] = [];
  const textParts: string[] = [];

  for (const block of blocks) {
    if (block.type === "text") {
      parts.push({ type: "text", text: block.text });
      textParts.push(block.text);
      continue;
    }
    if (block.type === "resource_link") {
      const text = `@${block.uri}`;
      parts.push({ type: "text", text });
      textParts.push(text);
      continue;
    }
    if (block.type === "resource") {
      const resource = block.resource;
      const text =
        resource && "text" in resource && typeof resource.text === "string"
          ? resource.text
          : `@${resource?.uri ?? ""}`;
      parts.push({ type: "text", text });
      textParts.push(text);
      continue;
    }
    if (block.type === "image") {
      try {
        parts.push({
          type: "attachment",
          attachment: putAttachment(Buffer.from(block.data, "base64"), {
            mime: block.mimeType,
          }),
        });
      } catch (error) {
        const text = `[Image not attached: ${error instanceof Error ? error.message : String(error)}]`;
        parts.push({ type: "text", text });
        textParts.push(text);
      }
      continue;
    }
    if (block.type === "audio") {
      parts.push({
        type: "audio",
        audio: {
          data: block.data,
          format: audioFormat(block.mimeType),
        },
      });
      continue;
    }
  }

  if (parts.length === 0) {
    throw invalidParams("Prompt contains no content");
  }
  if (parts.length === 1 && parts[0].type === "text") {
    return { content: parts[0].text, text: textParts[0] ?? "" };
  }
  return { content: parts, text: textParts.join("\n\n") };
}

function configOptions(mode: PermissionMode): acp.SessionConfigOption[] {
  return buildConfigOptions({
    models: services.model.getAvailableChatModels(),
    currentModelIndex: services.model.getCurrentModelIndex(),
    mode,
    thoughtLevel: effectiveThoughtLevel(services.model.getState().model),
  });
}

function modelState(): { model: ModelConfig; llmApi: BaseLlmApi } {
  const state = services.model.getState();
  if (!state.model || !state.llmApi) {
    throw internalError("No chat model is configured");
  }
  return { model: state.model, llmApi: state.llmApi };
}

async function ensureBooted(state: WorkerState): Promise<void> {
  if (state.booted) return;

  await initializeServices({
    headless: true,
    skipOnboarding: true,
    options: state.configPath ? { config: state.configPath } : {},
  });

  // initializeServices runs the CLI's headless recipe, which marks chat
  // history as remote and permissions as non-interactive. ACP has a client to
  // ask, so both are reset before the first turn.
  await services.chatHistory.initialize(undefined, false);

  // The unified settings merge always projects a `defaultMode` (defaulting to
  // "auto" for the TUI). ACP keeps its historical Manual default unless the
  // user explicitly configured permissions.defaultMode.
  const defaultMode = (loadSettings().permissions?.defaultMode ??
    "default") as PermissionMode;
  state.mode = ACP_MODE_IDS.has(defaultMode) ? defaultMode : "default";
  services.toolPermissions.initializeSync(
    { isHeadless: false, mode: state.mode },
    services.agentFile.getState(),
    services.mcp.getState(),
  );
  // initializeSync updates the service instance; the engine reads the
  // container snapshot in toolExecution, so publish the new policies too.
  serviceContainer.set(
    SERVICE_NAMES.TOOL_PERMISSIONS,
    services.toolPermissions.getState(),
  );

  // Resolve the model once so a missing key fails at session creation rather
  // than halfway through the first prompt.
  await serviceContainer.get<ModelServiceState>(SERVICE_NAMES.MODEL);
  state.booted = true;
}

function installWorkspaceFileService(
  state: WorkerState,
  client: acp.AgentContext,
): void {
  const capabilities = state.clientCapabilities?.fs;
  if (!capabilities?.readTextFile && !capabilities?.writeTextFile) {
    setWorkspaceFileService(null);
    return;
  }

  setWorkspaceFileService({
    readTextFile: async (absolutePath) => {
      if (!capabilities.readTextFile) {
        throw new Error("The editor does not support reading files");
      }
      const response = await client.request(
        acp.methods.client.fs.readTextFile,
        { sessionId: state.sessionId, path: absolutePath },
      );
      return response.content;
    },
    writeTextFile: async (absolutePath, content) => {
      if (!capabilities.writeTextFile) {
        throw new Error("The editor does not support writing files");
      }
      await client.request(acp.methods.client.fs.writeTextFile, {
        sessionId: state.sessionId,
        path: absolutePath,
        content,
      });
    },
  });
}

function installTerminalRunner(
  state: WorkerState,
  client: acp.AgentContext,
): void {
  setTerminalRunner(
    state.clientCapabilities?.terminal
      ? createAcpTerminalRunner(client, state.sessionId)
      : null,
  );
}

async function injectMcpServers(
  state: WorkerState,
  servers: acp.McpServer[],
): Promise<void> {
  if (state.mcpInjected || servers.length === 0) return;
  state.mcpInjected = true;
  for (const server of servers) {
    try {
      await services.mcp.addServer(toMcpServerConfig(server));
    } catch (error) {
      logger.warn("Could not connect an ACP MCP server", {
        name: server.name,
        error: error instanceof Error ? error.message : String(error),
      });
    }
  }
}

interface PrepareSessionOptions {
  kind: "new" | "load" | "resume";
  cwd: string;
  mcpServers?: acp.McpServer[];
  additionalDirectories?: string[];
  client: acp.AgentContext;
}

async function prepareSession(
  state: WorkerState,
  {
    kind,
    cwd,
    mcpServers = [],
    additionalDirectories = [],
    client,
  }: PrepareSessionOptions,
): Promise<void> {
  // A load/resume of a missing transcript is a protocol error, not a reason to
  // boot services (and possibly fail on model configuration first).
  if (kind !== "new" && !loadSessionById(state.sessionId)) {
    throw sessionNotFound(state.sessionId);
  }

  await ensureBooted(state);
  installWorkspaceFileService(state, client);
  installTerminalRunner(state, client);
  await injectMcpServers(state, mcpServers);

  // The client names the directory the way it saw it and `process.cwd()` names it the way
  // the kernel resolved it; on macOS those differ by `/private`. Compare the directory, not
  // the spelling.
  if (!sameDirectory(cwd, process.cwd())) {
    throw invalidParams(
      `Session cwd ${cwd} does not match the worker cwd ${process.cwd()}`,
    );
  }
  const resolved = path.resolve(cwd);
  if (!fs.existsSync(resolved) || !fs.statSync(resolved).isDirectory()) {
    throw invalidParams(`Session cwd does not exist: ${cwd}`);
  }

  for (const directory of additionalDirectories) {
    if (!path.isAbsolute(directory)) {
      throw invalidParams(
        `additionalDirectories must be absolute: ${directory}`,
      );
    }
    if (!fs.existsSync(directory) || !fs.statSync(directory).isDirectory()) {
      throw invalidParams(`additionalDirectories does not exist: ${directory}`);
    }
  }
  setAdditionalWorkspaceDirectories(additionalDirectories);

  const session =
    kind === "new"
      ? loadOrCreateSessionById(state.sessionId, [], {
          source: "acp",
          persistEmpty: true,
          lease: true,
        })
      : selectSession(state.sessionId);

  if (!session) throw sessionNotFound(state.sessionId);

  await prepareTurn({ session, initializeChatHistory: true });
  state.prepared = true;

  // ACP runs the same lifecycle hooks as the TUI, headless and serve; a hooks
  // file written for one surface must not be silently inert in this one. A
  // session can open before a model is configured, so the name is optional.
  let modelName: string | undefined;
  try {
    modelName = modelState().model.model;
  } catch {
    // No model yet: hooks still run, without the model field.
  }
  await fireSessionStart(
    kind === "new" ? "startup" : "resume",
    modelName,
  ).catch(() => {});
}

function userContentBlocks(content: MessageContent): acp.ContentBlock[] {
  if (typeof content === "string") {
    return content ? [{ type: "text", text: content }] : [];
  }
  return content.flatMap((part: MessagePart): acp.ContentBlock[] => {
    if (part.type === "text") {
      return [{ type: "text", text: part.text }];
    }
    if (part.type === "imageUrl") {
      const match = /^data:([^;]+);base64,(.*)$/s.exec(part.imageUrl.url);
      return match
        ? [{ type: "image", mimeType: match[1], data: match[2] }]
        : [];
    }
    if (part.type === "attachment") {
      const label =
        part.attachment.kind === "image"
          ? `[Image${part.attachment.name ? `: ${part.attachment.name}` : ""}]`
          : `[File${part.attachment.name ? `: ${part.attachment.name}` : ""}]`;
      if (part.attachment.kind !== "image") {
        return [{ type: "text", text: label }];
      }
      const bytes = readAttachment(part.attachment);
      return bytes
        ? [
            {
              type: "image",
              mimeType: part.attachment.mime,
              data: bytes.toString("base64"),
            },
          ]
        : [{ type: "text", text: `${label} (attachment unavailable)` }];
    }
    if (part.type === "audio") {
      return [
        {
          type: "audio",
          mimeType: `audio/${part.audio.format}`,
          data: part.audio.data,
        },
      ];
    }
    return [];
  });
}

async function replayHistory(
  client: acp.AgentContext,
  sessionId: string,
  history: ChatHistoryItem[],
): Promise<void> {
  for (const item of history) {
    if (item.hidden) continue;
    const role = item.message.role;
    if (role === "user") {
      for (const content of userContentBlocks(item.message.content)) {
        await sendUpdate(client, sessionId, {
          sessionUpdate: "user_message_chunk",
          content,
        });
      }
      continue;
    }
    if (role === "assistant") {
      const text = textOfContent(item.message.content);
      if (text) {
        await sendUpdate(client, sessionId, {
          sessionUpdate: "agent_message_chunk",
          content: { type: "text", text },
        });
      }
      for (const tool of item.toolCallStates ?? []) {
        const output = (tool.output ?? [])
          .map((entry) =>
            String((entry as { content?: unknown }).content ?? ""),
          )
          .join("\n");
        await sendUpdate(client, sessionId, {
          sessionUpdate: "tool_call",
          toolCallId: tool.toolCallId,
          title: toolTitle(tool.toolCallId, {}),
          name: tool.toolCallId,
          kind: "other",
          status:
            tool.status === "done"
              ? "completed"
              : tool.status === "errored" || tool.status === "canceled"
                ? "failed"
                : "in_progress",
          content: output
            ? [
                {
                  type: "content",
                  content: { type: "text", text: output },
                },
              ]
            : undefined,
        });
      }
    }
  }
}

export async function runAcpWorker(
  sessionId?: string,
  configPath?: string,
  sessionCwd?: string,
): Promise<void> {
  configureConsoleForHeadless(true);
  logger.configureHeadlessMode(true);

  if (!sessionId) {
    safeStderr("tnt --acp-worker requires --session-id\n");
    process.exitCode = 1;
    return;
  }
  try {
    assertSessionId(sessionId);
  } catch {
    safeStderr(`Invalid ACP session id: ${sessionId}\n`);
    process.exitCode = 1;
    return;
  }

  // The supervisor starts the worker from the package directory so a tsx
  // loader resolves; the session owns the cwd that tools and config see.
  if (sessionCwd) {
    try {
      process.chdir(path.resolve(sessionCwd));
    } catch (error) {
      safeStderr(
        `Could not enter ACP session cwd ${sessionCwd}: ${
          error instanceof Error ? error.message : String(error)
        }\n`,
      );
      process.exitCode = 1;
      return;
    }
  }

  const state: WorkerState = {
    sessionId,
    configPath,
    booted: false,
    prepared: false,
    mcpInjected: false,
    mode: "default",
    updateChain: Promise.resolve(),
  };

  const app = acp.agent({ name: "tnt-worker" });

  app.onRequest(acp.methods.agent.initialize, async (context) => {
    state.clientCapabilities = context.params.clientCapabilities;
    return {
      protocolVersion: acp.PROTOCOL_VERSION,
      agentInfo: {
        name: "tnt",
        title: "TNT CLI",
        version: getVersion(),
      },
      authMethods: [],
      agentCapabilities: {
        loadSession: true,
        promptCapabilities: {
          image: true,
          audio: true,
          embeddedContext: true,
        },
      },
    } satisfies acp.InitializeResponse;
  });

  app.onRequest(acp.methods.agent.authenticate, async () => ({}));

  const openSession = async (
    kind: "new" | "load" | "resume",
    cwd: string,
    mcpServers: acp.McpServer[] = [],
    additionalDirectories: string[] = [],
    client: acp.AgentContext,
  ): Promise<acp.NewSessionResponse> => {
    await prepareSession(state, {
      kind,
      cwd,
      mcpServers,
      additionalDirectories,
      client,
    });
    return {
      sessionId,
      modes: modeState(state.mode),
      configOptions: configOptions(state.mode),
    };
  };

  app.onRequest(acp.methods.agent.session.new, async (context) => {
    return await openSession(
      "new",
      context.params.cwd,
      context.params.mcpServers ?? [],
      context.params.additionalDirectories ?? [],
      context.client,
    );
  });

  app.onRequest(acp.methods.agent.session.load, async (context) => {
    await prepareSession(state, {
      kind: "load",
      cwd: context.params.cwd,
      mcpServers: context.params.mcpServers ?? [],
      additionalDirectories: context.params.additionalDirectories ?? [],
      client: context.client,
    });
    const history = services.chatHistory.getHistory();
    await replayHistory(context.client, sessionId, history);

    const { todos } = readTodoState(history);
    if (todos.length > 0) {
      await sendUpdate(
        context.client,
        sessionId,
        planUpdateFromTodos(todos),
      ).catch((error) => {
        logger.warn("Could not replay the ACP plan", { error });
      });
    }

    try {
      const { model } = modelState();
      const sessionUsage = getSessionUsage();
      const usage = usageUpdate(
        countChatHistoryTokens(history, model),
        getModelContextLimit(model),
        sessionUsage.totalCost,
        sessionUsage,
      );
      if (usage) await sendUpdate(context.client, sessionId, usage);
    } catch (error) {
      logger.warn("Could not send the loaded ACP usage", { error });
    }

    return {
      modes: modeState(state.mode),
      configOptions: configOptions(state.mode),
    };
  });

  app.onRequest(acp.methods.agent.session.resume, async (context) => {
    return await openSession(
      "resume",
      context.params.cwd,
      context.params.mcpServers ?? [],
      context.params.additionalDirectories ?? [],
      context.client,
    );
  });

  app.onNotification(acp.methods.agent.session.cancel, async () => {
    state.active?.interrupt("user_abort");
  });

  app.onRequest(acp.methods.agent.session.prompt, async (context) => {
    if (!state.prepared) {
      throw invalidParams("Open a session before prompting");
    }
    if (state.active) {
      throw invalidParams("Session already has an active prompt");
    }

    const prompt = promptContent(context.params.prompt);

    const { model, llmApi } = modelState();
    const abortController = new AbortController();
    let stopReason: acp.StopReason = "end_turn";
    let interrupted = false;

    const promptHook = await fireUserPromptSubmit(prompt.text ?? "").catch(
      () => null,
    );
    if (promptHook?.blocked) {
      return { stopReason: "refusal" } satisfies acp.PromptResponse;
    }
    const notes = [
      takeSessionStartContext(),
      promptHook?.additionalContext,
    ].filter((note): note is string => Boolean(note));

    const mentions = prompt.text ? expandMentions(prompt.text) : null;
    const baseContent =
      typeof prompt.content === "string" && notes.length > 0
        ? composeServedPrompt(prompt.content, notes)
        : prompt.content;
    services.chatHistory.addUserMessage(
      mentions
        ? contentWithAttachments(baseContent, mentions.attachments)
        : baseContent,
      mentions?.contextItems ?? [],
    );

    const editSnapshots = new Map<
      string,
      { path: string; oldText: string | null; toolName: string }
    >();

    const queueUpdate = (update: acp.SessionUpdate): void => {
      state.updateChain = state.updateChain
        .then(() => sendUpdate(context.client, sessionId, update))
        .catch((error) => {
          logger.warn("Could not send an ACP session update", { error });
        });
    };

    // Live edit previews: as the model streams an edit tool's arguments, the
    // file text built so far travels to the client as a segment update. The
    // client debounces rendering, so segments are batched here to keep the
    // ACP pipe calm on long files.
    const segmentSnapshots = new Map<string, string | null>();
    const pendingSegments = new Map<
      string,
      {
        editId: string;
        path: string;
        oldText: string | null;
        newText: string;
        toolName: string;
      }
    >();
    let segmentTimer: ReturnType<typeof setTimeout> | undefined;
    const flushSegments = (): void => {
      if (segmentTimer) {
        clearTimeout(segmentTimer);
        segmentTimer = undefined;
      }
      for (const segment of pendingSegments.values()) {
        queueUpdate(editSegmentUpdate(segment));
      }
      pendingSegments.clear();
    };
    const queueSegment = (delta: {
      toolCallId: string;
      toolName: string;
      argumentsStr: string;
    }): void => {
      if (!isLiveEditTool(delta.toolName)) return;
      const targets = extractToolTargets(delta.toolName, delta.argumentsStr);
      for (const target of targets) {
        const filePath = path.isAbsolute(target.path)
          ? target.path
          : path.resolve(process.cwd(), target.path);
        const key = `${delta.toolCallId}\0${filePath}`;
        if (!segmentSnapshots.has(key)) {
          try {
            segmentSnapshots.set(key, fs.readFileSync(filePath, "utf8"));
          } catch {
            segmentSnapshots.set(key, null);
          }
        }
        const original = segmentSnapshots.get(key) ?? null;
        const desired = target.content(original ?? "");
        if (desired === undefined) continue;
        pendingSegments.set(key, {
          editId: delta.toolCallId,
          path: filePath,
          oldText: original,
          newText: desired,
          toolName: delta.toolName,
        });
      }
      if (pendingSegments.size > 0 && !segmentTimer) {
        segmentTimer = setTimeout(() => {
          segmentTimer = undefined;
          flushSegments();
        }, 40);
      }
    };

    const controller = startAgentTurn({
      sessionId,
      chatHistory: requestHistory(services.chatHistory.getHistoryForLLM()),
      model,
      llmApi,
      abortController,
      callbacks: {
        onToolCallDelta: (delta) => queueSegment(delta),
        onToolPermissionRequest: (
          toolName,
          toolArgs,
          requestId,
          _preview,
          details,
        ) => {
          requestToolPermission({
            client: context.client,
            sessionId,
            toolName,
            toolArgs,
            requestId,
            toolCallId: details?.toolCallId,
            signal: abortController.signal,
          });
        },
      },
      runOverrides: {
        isHeadless: false,
        mode: state.mode,
      },
      onEvent: (event) => {
        // A finished tool's final diff supersedes any queued segment.
        if (event.type === "tool.finished") flushSegments();
        const update = eventToUpdate(event, {
          notices: Boolean(state.clientCapabilities?.session?.notices),
          compaction: Boolean(state.clientCapabilities?.session?.compaction),
          editSnapshots,
        });
        if (update) queueUpdate(update);

        // Every Todo result carries the complete list, so it is also the
        // moment the client's plan changes.
        if (event.type === "tool.finished" && event.toolName === "Todo") {
          const plan = event.result
            ? planUpdateFromTodoResult(event.result)
            : null;
          if (plan) queueUpdate(plan);
        }
      },
    });

    state.active = controller;
    let response = "";
    try {
      response = await controller.done;
    } catch (error) {
      if (abortController.signal.aborted) {
        stopReason = "cancelled";
      } else {
        throw internalError(
          error instanceof Error ? error.message : String(error),
        );
      }
    } finally {
      state.active = undefined;
      interrupted = abortController.signal.aborted;
      flushSegments();
    }

    await state.updateChain;

    const sessionUsage = getSessionUsage();
    const usage = usageUpdate(
      countChatHistoryTokens(services.chatHistory.getHistoryForLLM(), model),
      getModelContextLimit(model),
      sessionUsage.totalCost,
      sessionUsage,
    );
    if (usage) {
      try {
        await sendUpdate(context.client, sessionId, usage);
      } catch (error) {
        logger.warn("Could not send an ACP usage update", { error });
      }
    }

    if (!interrupted && response) {
      await titleSessionIfUntitled({
        session: getCurrentSession(),
        assistantResponse: response,
        llmApi,
        model,
      }).catch(() => undefined);
      await fireStop(response).catch(() => {});
      await consolidateMemoryAfterTurn().catch(() => {});
    }

    saveSession();
    if (interrupted && stopReason === "end_turn") stopReason = "cancelled";
    const responseUsage = acpUsagePayload(sessionUsage);
    return {
      stopReason,
      usage: responseUsage,
      _meta: {
        tnt: {
          usage: responseUsage,
          cost: {
            amount: sessionUsage.totalCost,
            currency: "USD",
            unpricedRequests: sessionUsage.unpricedRequests ?? 0,
          },
        },
      },
    } as acp.PromptResponse;
  });

  // `session/set_mode` and the `mode` config option are the same switch, so
  // both go through here and both notify: `current_mode_update` for clients
  // tracking modes, `config_option_update` for clients tracking the options.
  const applyMode = (mode: PermissionMode): void => {
    state.mode = mode;
    services.toolPermissions.switchMode(mode);
    serviceContainer.set(
      SERVICE_NAMES.TOOL_PERMISSIONS,
      services.toolPermissions.getState(),
    );
  };

  const sendConfigOptionUpdate = async (
    client: acp.AgentContext,
  ): Promise<acp.SessionConfigOption[]> => {
    const options = configOptions(state.mode);
    await sendUpdate(client, sessionId, {
      sessionUpdate: "config_option_update",
      configOptions: options,
    });
    return options;
  };

  app.onRequest(acp.methods.agent.session.setMode, async (context) => {
    const mode = parseModeId(context.params.modeId);
    applyMode(mode);
    await sendUpdate(context.client, sessionId, {
      sessionUpdate: "current_mode_update",
      currentModeId: mode,
    });
    await sendConfigOptionUpdate(context.client);
    return {};
  });

  app.onRequest(acp.methods.agent.session.setConfigOption, async (context) => {
    const applied = await applyConfigOption(
      context.params.configId,
      context.params.value,
      {
        availableModelCount: services.model.getAvailableChatModels().length,
        switchModel: async (index) => {
          await services.model.switchModel(index);
          serviceContainer.set(SERVICE_NAMES.MODEL, services.model.getState());
        },
        switchMode: applyMode,
        setThoughtLevel: applyThoughtLevel,
      },
    );
    if (applied.configId === "mode") {
      await sendUpdate(context.client, sessionId, {
        sessionUpdate: "current_mode_update",
        currentModeId: applied.mode,
      });
    }
    const options = await sendConfigOptionUpdate(context.client);
    return { configOptions: options };
  });

  app.onRequest(acp.methods.agent.session.list, async () => {
    const meta = sessionStore.getMeta(sessionId);
    return {
      sessions: meta
        ? [
            {
              sessionId,
              cwd: meta.workspaceDirectory,
              title: meta.title,
              updatedAt: meta.updatedAt,
            },
          ]
        : [],
    };
  });

  app.onRequest(acp.methods.agent.session.close, async () => {
    state.active?.interrupt("user_abort");
    await getTerminalRunner()?.dispose?.();
    await fireSessionEnd("other").catch(() => {});
    sessionStore.releaseLease(sessionId);
    return {};
  });

  app.onRequest(acp.methods.agent.session.delete, async () => {
    state.active?.interrupt("user_abort");
    await getTerminalRunner()?.dispose?.();
    sessionStore.delete(sessionId, { force: true });
    return {};
  });

  const connection = app.connect(createStdioStream());
  process.stdin.once("end", () => connection.close());
  process.stdin.once("close", () => connection.close());
  try {
    await connection.closed;
  } finally {
    state.active?.interrupt("shutdown");
    setWorkspaceFileService(null);
    await getTerminalRunner()
      ?.dispose?.()
      .catch(() => {});
    setTerminalRunner(null);
    setAdditionalWorkspaceDirectories([]);
    await services.mcp.cleanup().catch(() => {});
    sessionStore.releaseLease(sessionId);
    // The parent closed the pipe. Nothing else is allowed to keep this worker
    // alive, so a lingering handle cannot become an orphan.
    setTimeout(() => process.exit(0), 50);
  }
}

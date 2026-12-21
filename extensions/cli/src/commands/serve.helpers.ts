import type { ModelConfig } from "@tnt/config-yaml";
import chalk from "chalk";
import type { ChatHistoryItem, Session, ToolStatus } from "core/index.js";
import type { Express, NextFunction, Request, Response } from "express";

import { describeChangedFiles } from "../agent/changedFiles.js";
import { takeExplorationNote } from "../agent/explorationNote.js";
import { DEFAULT_SESSION_TITLE } from "../config/constants.js";
import { engineServices } from "../engine/context.js";
import {
  fireSessionEnd,
  fireSessionStart,
  fireStop,
  fireUserPromptSubmit,
  takeSessionStartContext,
} from "../hooks/fireHook.js";
import { t } from "../i18n/index.js";
import type { TurnBudgetLimits } from "../loop/turnBudget.js";
import { subscribeAgentEvents } from "../protocol/eventBus.js";
import { services } from "../services/index.js";
import { resolveRoleModel } from "../services/modelRouting.js";
import { runAgentTurn } from "../session/controller.js";
import { updateSessionTitle } from "../session/index.js";
import { StreamCallbacks } from "../stream/streamChatResponse.types.js";
import { stopAllBackgroundSubagents } from "../subagent/backgroundRuns.js";
import { runtimeContextNote } from "../subagent/runtimeContextNote.js";
import { formatError } from "../utils/formatError.js";
import { getGitDiffSnapshot } from "../utils/git.js";
import { logger } from "../utils/logger.js";
import {
  composeServedPrompt,
  splitServedPrompt,
} from "../utils/promptNotes.js";
import { requestToken, tokenEquals } from "../utils/requestToken.js";

/**
 * Remove partial assistant message if the last message is an empty assistant message.
 * Used when a response is interrupted.
 */
/**
 * Decide whether to enqueue the initial prompt on server startup.
 * We only want to send it when starting a brand-new session; if any non-system
 * messages already exist (e.g., after resume), skip to avoid replaying.
 */
export function shouldQueueInitialPrompt(
  history: ChatHistoryItem[],
  prompt?: string | null,
): boolean {
  if (!prompt) {
    return false;
  }

  // If there are any visible non-system messages, we already have conversation context
  const hasConversation = history.some(
    (item) => !item.hidden && item.message.role !== "system",
  );
  return !hasConversation;
}

export function removePartialAssistantMessage(
  sessionHistory: ChatHistoryItem[],
): void {
  try {
    const svcHistory = services.chatHistory.getHistory();
    const last = svcHistory[svcHistory.length - 1];
    if (last && last.message.role === "assistant" && !last.message.content) {
      services.chatHistory.setHistory(svcHistory.slice(0, -1));
    }
  } catch {
    const lastMessage = sessionHistory[sessionHistory.length - 1];
    if (
      lastMessage &&
      lastMessage.message.role === "assistant" &&
      !lastMessage.message.content
    ) {
      sessionHistory.pop();
    }
  }
}

/**
 * Announce a served session. The server hosts one session for its whole life, so
 * SessionStart and SessionEnd belong to the process, not to a request: without
 * them a hooks.json written for the reference sees tool calls but no session in
 * a `tnt serve` deployment, which is the mode the web client uses.
 */
export async function startServedSession(
  resumed: boolean,
  model?: string,
): Promise<void> {
  await fireSessionStart(resumed ? "resume" : "startup", model).catch(() => {});
}

export async function endServedSession(
  reason: "clear" | "logout" | "prompt_input_exit" | "other",
): Promise<void> {
  await fireSessionEnd(reason).catch(() => {});
}

/**
 * The prompt as the model should see it: a UserPromptSubmit hook may block the
 * turn or add context to it, and the note a SessionStart hook wrote for the
 * session leads on the first prompt only.
 */
export async function prepareServedPrompt(
  message: string,
  context?: { model?: ModelConfig; signal?: AbortSignal },
): Promise<{
  text: string;
  blocked: boolean;
  blockReason?: string;
}> {
  const promptHook = await (
    context?.signal
      ? fireUserPromptSubmit(message, context.signal)
      : fireUserPromptSubmit(message)
  ).catch(() => null);
  if (promptHook?.blocked) {
    return {
      text: message,
      blocked: true,
      blockReason: promptHook.blockReason,
    };
  }
  const notes = [
    takeSessionStartContext(),
    promptHook?.additionalContext,
    describeChangedFiles(),
    runtimeContextNote({ model: context?.model }),
    takeExplorationNote(),
  ].filter((note): note is string => Boolean(note));
  return {
    text: composeServedPrompt(message, notes),
    blocked: false,
  };
}

/** A served turn that produced an answer is a Stop; an interrupted one is not. */
export async function finishServedTurn(
  lastAssistantMessage: string,
): Promise<void> {
  await fireStop(lastAssistantMessage).catch(() => {});
}

/**
 * Run one served turn. Interruption belongs to the abort controller: `POST
 * /pause` and `POST /exit` abort it, and the engine stops on the signal. What
 * used to sit here was a 100ms poll of a callback the caller passed as
 * `() => false`, so it could only ever add a timer to every response.
 */
/**
 * The stream callbacks shared by every surface that serves a session over
 * HTTP (serve and webui standalone): permission requests land in the state's
 * pendingPermission for the HTTP face to expose, and system notices go to
 * the history. Tool events are no-ops here because ChatHistoryService
 * already records them.
 */
export function buildServedStreamCallbacks(
  state: ServerState,
): StreamCallbacks {
  return {
    onContent: (_: string) => {
      // onContent is empty - doesn't update history during streaming
      // This is just for real-time display purposes
    },
    onContentComplete: (_: string) => {
      // Note: streamChatResponse already adds messages to history via handleToolCalls
      // so we don't need to add them here - this callback is just for notification
      // that content streaming is complete
    },
    onToolStart: (__: string, _?: any) => {
      // Note: handleToolCalls already adds the tool call message to history
      // This callback is just for notification/UI updates
      // The tool call state is already created and added by handleToolCalls
    },
    onToolResult: (_result: string, _toolName: string, _status: ToolStatus) => {
      // No-op when using ChatHistoryService; it updates tool states/results
    },
    onToolError: (_error: string, _toolName?: string) => {
      // No-op; errors are added to history via handleToolCalls flow
    },
    onToolPermissionRequest: (
      toolName: string,
      toolArgs: any,
      requestId: string,
      toolCallPreview?: any[],
    ) => {
      // Set pending permission state
      state.pendingPermission = {
        toolName,
        toolArgs,
        requestId,
        timestamp: Date.now(),
        toolCallPreview,
      };

      // Add a system message indicating permission is needed via service
      try {
        services.chatHistory.addSystemMessage(
          `WARNING: Tool ${toolName} requires permission`,
        );
      } catch (err) {
        // Do not mutate session history; ChatHistoryService is the source of truth
        logger.error(
          "Failed to add system message via ChatHistoryService",
          err,
          { context: "onToolPermissionRequest", toolName, requestId },
        );
      }

      // Don't wait here - the streamChatResponse will handle waiting
    },
    onSystemMessage: (message: string) => {
      try {
        services.chatHistory.addSystemMessage(message);
      } catch (err) {
        // Do not mutate session history; ChatHistoryService is the source of truth
        logger.error(
          "Failed to add system message via ChatHistoryService",
          err,
          { context: "onSystemMessage" },
        );
      }
    },
  };
}

export async function streamServeResponse(
  state: ServerState,
  llmApi: any,
  abortController: AbortController,
  turnBudgetLimits?: Partial<TurnBudgetLimits>,
): Promise<string> {
  const callbacks = buildServedStreamCallbacks(state);

  // The session history keeps the system prompt at its head for the /state
  // snapshot, but the request header re-injects the same prompt (the same
  // constructSystemMessage inputs), so a leading system item would be sent
  // twice. The stream gets the history without it.
  const history =
    state.session.history[0]?.message?.role === "system"
      ? state.session.history.slice(1)
      : state.session.history;

  try {
    const response = await runAgentTurn({
      chatHistory: history,
      model: state.model,
      llmApi,
      abortController,
      callbacks,
      turnBudgetLimits,
    });
    return response || "";
  } finally {
    // The permission prompt is answered (or timed out) inside the turn; once
    // the turn is over there is nothing left to answer, whatever the outcome.
    state.pendingPermission = null;
  }
}

export interface PendingPermission {
  toolName: string;
  toolArgs: any;
  requestId: string;
  timestamp: number;
  toolCallPreview?: any[];
}

/**
 * Name an untitled session from the first assistant response, matching the
 * TUI and headless surfaces; a title set earlier is kept. The describer can
 * fail or stay silent - a small model, a rate limit - so the user's own words
 * name the session instead, and "Untitled Session" never piles up in the
 * list. A failure here must never fail the served turn.
 */
export async function titleServeSessionIfUntitled(
  session: Session,
  response: string,
  llmApi: any,
  model: any,
): Promise<string | undefined> {
  try {
    if (session.title !== DEFAULT_SESSION_TITLE) {
      return undefined;
    }
    if (!response || !response.trim()) {
      return undefined;
    }
    let generated: string | undefined;
    try {
      const { ChatDescriber } = await import("core/util/chatDescriber.js");
      const routed = resolveRoleModel("title", { model, llmApi }, () =>
        engineServices().model.getState(),
      );
      generated = await ChatDescriber.describeWithBaseLlmApi(
        routed.llmApi,
        routed.model,
        response,
      );
    } catch (error) {
      logger.debug("Serve session title generation failed:", error as Error);
    }
    if (!generated || !generated.trim()) {
      const firstPrompt = firstUserText(session.history);
      if (firstPrompt) {
        generated = firstPrompt;
      }
    }
    if (generated) {
      updateSessionTitle(generated);
    }
    return generated;
  } catch (error) {
    logger.debug("Serve session title generation failed:", error as Error);
    return undefined;
  }
}

/** The session's first prompt as a one-line title candidate. */
function firstUserText(history: Session["history"]): string | undefined {
  for (const item of history) {
    if (item.hidden || item.message.role !== "user") continue;
    const content = item.message.content;
    const text =
      typeof content === "string"
        ? content
        : Array.isArray(content)
          ? content
              .map((part) =>
                typeof part === "string"
                  ? part
                  : ((part as { text?: string }).text ?? ""),
              )
              .join(" ")
          : "";
    const served = splitServedPrompt(text).userText.trim();
    if (served) {
      const oneLine = served.replace(/\s+/g, " ");
      return oneLine.length > 60 ? `${oneLine.slice(0, 57)}...` : oneLine;
    }
  }
  return undefined;
}

export interface ServerState {
  session: Session;
  config: any;
  model: any;
  isProcessing: boolean;
  lastActivity: number;
  currentAbortController: AbortController | null;
  serverRunning: boolean;
  pendingPermission: PendingPermission | null;
  systemMessage?: string;
}

/**
 * Pause the served run: background subagents outlive turns so pausing ends
 * them even between turns, then any in-flight processing is aborted and the
 * reply body returned.
 */
export function pauseServedRun(state: ServerState): {
  success: boolean;
  message: string;
} {
  state.lastActivity = Date.now();

  // Background runs outlive turns; pausing ends them even between turns.
  const stoppedBackground = stopAllBackgroundSubagents();
  if (!state.isProcessing) {
    return {
      success: stoppedBackground > 0,
      message:
        stoppedBackground > 0
          ? `Stopped ${stoppedBackground} background run(s)`
          : "No active processing to pause",
    };
  }

  // Abort the current processing
  if (state.currentAbortController) {
    state.currentAbortController.abort();
  }

  // Set isProcessing to false
  state.isProcessing = false;

  return { success: true, message: "Agent run paused" };
}

/**
 * Guards the unauthenticated HTTP surface against browser-originated
 * requests. A page the user is reading can reach a loopback server, so the
 * guard closes both routes in:
 *
 * - DNS rebinding, by rejecting any Host header that is not one of the
 *   loopback hosts on the served port (a rebound page sends its own domain).
 *   Relaxed when the operator bound a non-loopback interface with `--host`,
 *   since that exposure was chosen explicitly.
 * - cross-site writes, by rejecting requests that carry an Origin header
 *   other than a loopback origin. Browsers attach Origin on cross-origin
 *   POSTs; command-line clients typically send none and are unaffected.
 */
export function attachBrowserOriginGuard(
  app: Express,
  port: number,
  boundHost?: string,
): void {
  const loopbackHosts = new Set([
    `127.0.0.1:${port}`,
    `localhost:${port}`,
    `[::1]:${port}`,
  ]);
  const loopback = isLoopbackServeHost(boundHost);

  app.use((req: Request, res: Response, next: NextFunction) => {
    const origin = req.headers.origin;
    if (typeof origin === "string" && origin.length > 0) {
      const originHost = origin.replace(/^https?:\/\//i, "").toLowerCase();
      if (!loopbackHosts.has(originHost)) {
        return res
          .status(403)
          .json({ error: "Cross-origin requests are not accepted" });
      }
    }

    if (loopback) {
      const host = (req.headers.host || "").toString().toLowerCase();
      if (host.length > 0 && !loopbackHosts.has(host)) {
        return res
          .status(403)
          .json({ error: "Host header does not match the loopback server" });
      }
    }

    next();
  });
}

/**
 * The hosts a serve run may bind without a token: the loopback names only.
 * Anything else - another machine's interface, a container bridge, a LAN
 * address - is reachable by others, so it demands the token gate below.
 */
export function isLoopbackServeHost(host?: string): boolean {
  if (!host) return true;
  return ["127.0.0.1", "localhost", "::1"].includes(host.toLowerCase());
}

/**
 * Whether a serve run may start under this host/token pair. `undefined` means
 * allowed; a string is the translated refusal the caller shows instead of
 * binding. The requirement is one-directional on purpose: a token is optional
 * on loopback (the surface is already private to the machine) and mandatory
 * everywhere else, because the server can post prompts and approve tool
 * permissions - the two actions a remote attacker wants most.
 */
export function serveTokenRefusal(
  boundHost: string | undefined,
  token: string | undefined,
): string | undefined {
  if (isLoopbackServeHost(boundHost)) return undefined;
  if (token) return undefined;
  return t("serve.tokenRequired", { host: boundHost ?? "" });
}

/**
 * The request-level token check behind the gate. The token travels as a
 * Bearer header, the webui cookie (shared shape, so a client that talks to
 * both surfaces keeps one helper), or a `?token=` query parameter - the last
 * one exists because EventSource cannot set request headers.
 */
export function serveTokenGateHandler(
  token: string,
): (req: Request, res: Response, next: NextFunction) => void {
  return (req: Request, res: Response, next: NextFunction) => {
    const queryToken =
      typeof req.query?.token === "string" ? req.query.token : undefined;
    const presented = requestToken(req) ?? queryToken;
    if (typeof presented === "string" && tokenEquals(presented, token)) {
      next();
      return;
    }
    res.status(401).json({ error: t("services.serveUnauthorized") });
  };
}

/** Registers the token gate ahead of every route. */
export function registerServeTokenGate(app: Express, token: string): void {
  app.use(serveTokenGateHandler(token));
}

/**
 * GET /events - Stream the engine event contract as server-sent events.
 * The polling /state endpoint stays for the current remote client; a client
 * that understands events gets reasoning, tool lifecycle, and approvals
 * without waiting for the next snapshot.
 */
export function registerSseEventRoute(app: Express, state: ServerState): void {
  app.get("/events", (req: Request, res: Response) => {
    state.lastActivity = Date.now();

    res.setHeader("Content-Type", "text/event-stream");
    res.setHeader("Cache-Control", "no-cache");
    res.setHeader("Connection", "keep-alive");
    res.flushHeaders?.();

    const unsubscribe = subscribeAgentEvents((event) => {
      res.write(`event: ${event.type}\n`);
      res.write(`data: ${JSON.stringify(event)}\n\n`);
    }, state.session.sessionId);

    const keepAlive = setInterval(() => {
      res.write(": keep-alive\n\n");
    }, 15_000);

    req.on("close", () => {
      clearInterval(keepAlive);
      unsubscribe();
    });
  });
}

/**
 * GET /diff - Return git diff against main branch.
 */
export function registerDiffRoute(app: Express, state: ServerState): void {
  app.get("/diff", async (_req: Request, res: Response) => {
    state.lastActivity = Date.now();

    try {
      const diffResult = await getGitDiffSnapshot();

      if (!diffResult.repoFound) {
        res.status(404).json({
          error: "Not in a git repository or main branch doesn't exist",
          diff: "",
        });
        return;
      }

      res.json({
        diff: diffResult.diff,
      });
    } catch (error) {
      logger.error(`Git diff error: ${formatError(error)}`);
      res.status(500).json({
        error: `Failed to get git diff: ${formatError(error)}`,
        diff: "",
      });
    }
  });
}

/**
 * Check if the agent should be marked as complete based on conversation history.
 * The agent is complete if the last message is from the assistant and has no tool calls.
 */
export function checkAgentComplete(
  history: { message: { role: string; tool_calls?: any[] } }[] | undefined,
): boolean {
  if (!history || history.length === 0) {
    return false;
  }
  const lastItem = history[history.length - 1];
  if (lastItem?.message?.role !== "assistant") {
    return false;
  }
  const toolCalls = (lastItem.message as any).tool_calls;
  return !toolCalls || toolCalls.length === 0;
}

/**
 * A failed bind is otherwise an unhandled 'error' event: Node exits without a word
 * and a caller reads exit 0 as "the server started". This names the address and the
 * reason, and exits 1 so a script can tell the difference.
 */
export function attachBindErrorHandler(
  server: { on(event: "error", handler: (error: Error) => void): unknown },
  host: string,
  port: number,
): void {
  server.on("error", (error) => {
    console.error(
      chalk.red(
        t("serve.bindFailed", { host, port, message: formatError(error) }),
      ),
    );
    process.exit(1);
  });
}

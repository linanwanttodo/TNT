import chalk from "chalk";
import type { ChatHistoryItem } from "core/index.js";
import express, { Request, Response } from "express";

import { expandMentions } from "../agent/atMentions.js";
import { isPromptProfile } from "../agent/promptProfiles.js";
import { constructSystemMessage } from "../agent/systemMessage.js";
import { processCommandFlags } from "../config/flagProcessor.js";
import { loadSettings } from "../config/settings.js";
import { t } from "../i18n/index.js";
import { setAgentId } from "../index.js";
import { toolPermissionManager } from "../permissions/permissionManager.js";
import {
  getService,
  initializeServices,
  SERVICE_NAMES,
  services,
} from "../services/index.js";
import { ToolPermissionServiceState } from "../services/ToolPermissionService.js";
import {
  AgentFileServiceState,
  ConfigServiceState,
  ModelServiceState,
} from "../services/types.js";
import {
  createSession,
  getCompleteStateSnapshot,
  getSessionPromptProfile,
  loadOrCreateSessionById,
} from "../session/index.js";
import { messageQueue } from "../stream/messageQueue.js";
import { stopAllBackgroundSubagents } from "../subagent/backgroundRuns.js";
import { telemetryService } from "../telemetry/telemetryService.js";
import { reportFailureTool } from "../tools/reportFailure.js";
import { runEnvironmentInstallSafe } from "../utils/environmentHandler.js";
import { gracefulExit, updateAgentMetadata } from "../utils/exit.js";
import { formatError } from "../utils/formatError.js";
import { logger } from "../utils/logger.js";
import { prependPrompt } from "../utils/promptProcessor.js";
import { readStdinSync } from "../utils/stdin.js";

import { ExtendedCommandOptions } from "./BaseCommandOptions.js";
import { renderServerStartupHelp } from "./serve.help.js";
import {
  attachBindErrorHandler,
  attachBrowserOriginGuard,
  checkAgentComplete,
  endServedSession,
  finishServedTurn,
  prepareServedPrompt,
  registerDiffRoute,
  registerServeTokenGate,
  registerSseEventRoute,
  removePartialAssistantMessage,
  serveTokenRefusal,
  shouldQueueInitialPrompt,
  startServedSession,
  streamServeResponse,
  titleServeSessionIfUntitled,
  type ServerState,
} from "./serve.helpers.js";

interface ServeOptions extends ExtendedCommandOptions {
  timeout?: string;
  port?: string;
  /** Interface to bind. Defaults to loopback; an unauthenticated server. */
  host?: string;
  /**
   * Token every request must present. Optional on loopback, mandatory on a
   * non-loopback `--host`: the server can post prompts and approve tool
   * permissions, so a reachable instance must not be anonymous.
   */
  token?: string;
  /** Storage identifier for remote sync */
  id?: string;
  /** Model rounds allowed per turn before the turn is cut short. */
  maxSteps?: number;
}

// eslint-disable-next-line max-statements
export async function serve(prompt?: string, options: ServeOptions = {}) {
  // Set agent ID for error reporting if provided
  setAgentId(options.id);

  // Check if prompt should come from stdin instead of parameter
  let actualPrompt = prompt;
  if (!prompt) {
    // Try to read from stdin (for piped input like: cat file | tnt serve)
    const stdinInput = readStdinSync();
    if (stdinInput) {
      actualPrompt = stdinInput;
    }
  }

  const timeoutSeconds = parseInt(options.timeout || "300", 10);
  const timeoutMs = timeoutSeconds * 1000;
  const port = parseInt(options.port || "8000", 10);

  // The token is resolved once, before anything binds: a non-loopback host
  // without one is refused rather than started quietly anonymous.
  const serveHost = options.host?.trim() || "127.0.0.1";
  const serveToken =
    options.token?.trim() || process.env.TNT_SERVE_TOKEN?.trim() || undefined;
  const tokenRefusal = serveTokenRefusal(serveHost, serveToken);
  if (tokenRefusal) {
    throw new Error(tokenRefusal);
  }

  // Environment install script will be deferred until after server startup to avoid blocking

  // Initialize services with tool permission overrides
  const { permissionOverrides, warnings } = processCommandFlags(
    options,
    loadSettings().defaultMode,
  );
  for (const warning of warnings) console.warn(warning);

  await initializeServices({
    options,
    toolPermissionOverrides: permissionOverrides,
    headless: true, // Skip onboarding in serve mode
  });

  // Get initialized services from the service container
  const [configState, modelState, permissionsState, agentFileState] =
    await Promise.all([
      getService<ConfigServiceState>(SERVICE_NAMES.CONFIG),
      getService<ModelServiceState>(SERVICE_NAMES.MODEL),
      getService<ToolPermissionServiceState>(SERVICE_NAMES.TOOL_PERMISSIONS),
      getService<AgentFileServiceState>(SERVICE_NAMES.AGENT_FILE),
    ]);

  if (!configState.config || !modelState.llmApi || !modelState.model) {
    throw new Error(t("serve.servicesUnavailable"));
  }

  const { config, llmApi, model } = {
    config: configState.config,
    llmApi: modelState.llmApi,
    model: modelState.model,
  };

  // Log configuration information
  const assistantName = config.name;
  const modelProvider = model.provider;
  const modelName = model.model;

  console.log(chalk.blue(t("serve.configHeader")));
  console.log(chalk.dim(t("serve.assistantLine", { name: assistantName })));
  console.log(
    chalk.dim(
      t("serve.modelLine", { provider: modelProvider, model: modelName }),
    ),
  );
  if (options.config) {
    console.log(chalk.dim(t("serve.configFileLine", { path: options.config })));
  }

  // Initialize session with system message
  // The stored profile is a string; an unknown one falls back to the default
  // rather than failing the session at startup.
  const storedProfile = getSessionPromptProfile();
  const systemMessage = await constructSystemMessage(
    permissionsState.currentMode,
    options.rule,
    undefined,
    true,
    storedProfile && isPromptProfile(storedProfile) ? storedProfile : undefined,
  );

  const initialHistory: ChatHistoryItem[] = [];
  if (systemMessage) {
    initialHistory.push({
      message: { role: "system" as const, content: systemMessage },
      contextItems: [],
    });
  }

  const trimmedId = options.id?.trim();
  const session =
    trimmedId && trimmedId.length > 0
      ? loadOrCreateSessionById(trimmedId, initialHistory)
      : createSession(initialHistory);
  // A server attached to an id that already carries a conversation is a resumed
  // session for the hooks, which is what SessionStart's source field is for.
  const resumedSession =
    Boolean(trimmedId) &&
    session.history.some((item) => item.message.role !== "system");

  // Align ChatHistoryService with server session and enable remote mode
  try {
    await services.chatHistory.initialize(session, false);
  } catch {
    // Fallback: continue even if service init fails; stream will still work with arrays
  }

  // Initialize server state
  const state: ServerState = {
    session,
    config,
    model,
    isProcessing: false,
    lastActivity: Date.now(),
    currentAbortController: null,
    serverRunning: true,
    pendingPermission: null,
  };

  const syncSessionHistory = () => {
    try {
      state.session.history = services.chatHistory.getHistory();
    } catch (e) {
      logger.debug(
        `Failed to sync session history from ChatHistoryService: ${formatError(e)}`,
      );
    }
  };

  const storageSyncService = services.storageSync;
  let storageSyncActive = await storageSyncService.startFromOptions({
    storageOption: options.id,
    accessToken: null,
    syncSessionHistory,
    getCompleteStateSnapshot: () =>
      getCompleteStateSnapshot(
        state.session,
        state.isProcessing,
        messageQueue.getQueueLength(),
        state.pendingPermission,
      ),
    isActive: () => state.serverRunning,
  });

  const stopStorageSync = () => {
    if (storageSyncActive) {
      storageSyncService.stop();
      storageSyncActive = false;
    }
  };

  // Record session start
  telemetryService.recordSessionStart();
  telemetryService.startActiveTime();
  await startServedSession(resumedSession, model?.model);

  const app = express();
  // The token gate sits ahead of every route: with one configured, even the
  // browser-origin guard never sees an anonymous request.
  if (serveToken) {
    registerServeTokenGate(app, serveToken);
  }
  // Browser-originated requests are rejected before anything else runs, so a
  // page in the user's browser can neither read the state nor post prompts.
  attachBrowserOriginGuard(app, port, options.host);
  app.use(express.json());

  // GET /state - Return the current state
  app.get("/state", (_req: Request, res: Response) => {
    state.lastActivity = Date.now();
    syncSessionHistory();
    const stateSnapshot = getCompleteStateSnapshot(
      state.session,
      state.isProcessing,
      messageQueue.getQueueLength(),
      state.pendingPermission,
    );
    res.json(stateSnapshot);
  });

  // GET /events - Stream the engine event contract as server-sent events.
  registerSseEventRoute(app, state);

  // POST /message - Queue a message and potentially interrupt
  app.post("/message", async (req: Request, res: Response) => {
    state.lastActivity = Date.now();

    const { message } = req.body;
    if (!message) {
      return res.status(400).json({ error: "Message field is required" });
    }

    // Queue the message
    await messageQueue.enqueueMessage(message);

    res.json({
      queued: true,
      position: messageQueue.getQueueLength(),
    });

    // Process messages if not already processing
    if (!state.isProcessing) {
      void processMessages(state, llmApi).catch((error) =>
        logger.error("Serve turn failed", error),
      );
    }
  });

  // POST /permission - Approve or reject pending tool permission
  app.post("/permission", async (req: Request, res: Response) => {
    state.lastActivity = Date.now();

    const { requestId, approved } = req.body;

    if (!state.pendingPermission) {
      return res.status(400).json({ error: "No pending permission request" });
    }

    if (state.pendingPermission.requestId !== requestId) {
      return res.status(400).json({ error: "Invalid request ID" });
    }

    // Remove the permission request message if it exists
    // Permission requests are handled separately in unified format

    // Send the permission response to the toolPermissionManager
    if (approved) {
      toolPermissionManager.approveRequest(requestId);
    } else {
      toolPermissionManager.rejectRequest(requestId);
    }

    // Clear pending permission state
    state.pendingPermission = null;

    res.json({
      success: true,
      approved,
    });
  });

  // POST /pause - Pause the current agent run (like pressing escape in TUI)
  app.post("/pause", async (_req: Request, res: Response) => {
    state.lastActivity = Date.now();

    // Background runs outlive turns; pausing ends them even between turns.
    const stoppedBackground = stopAllBackgroundSubagents();
    if (!state.isProcessing) {
      return res.json({
        success: stoppedBackground > 0,
        message:
          stoppedBackground > 0
            ? `Stopped ${stoppedBackground} background run(s)`
            : "No active processing to pause",
      });
    }

    // Abort the current processing
    if (state.currentAbortController) {
      state.currentAbortController.abort();
    }

    // Set isProcessing to false
    state.isProcessing = false;

    res.json({
      success: true,
      message: "Agent run paused",
    });
  });

  // GET /diff - Return git diff against main branch
  registerDiffRoute(app, state);

  // Track intervals for cleanup
  let inactivityChecker: NodeJS.Timeout | null = null;

  // POST /exit - Gracefully shut down the server
  app.post("/exit", async (_req: Request, res: Response) => {
    console.log(chalk.yellow(t("serve.exitRequested")));

    // Respond immediately before shutting down
    res.json({
      message: "Server shutting down",
      success: true,
    });

    // Set server running flag to false to stop processing
    state.serverRunning = false;
    stopStorageSync();

    // Abort any current processing
    if (state.currentAbortController) {
      state.currentAbortController.abort();
    }

    // Clean up intervals
    if (inactivityChecker) {
      clearInterval(inactivityChecker);
      inactivityChecker = null;
    }

    // Give a moment for the response to be sent
    const handleExitResponse = async () => {
      server.close(async () => {
        telemetryService.stopActiveTime();

        // Update metadata one final time before exiting (with completion flag)
        try {
          const history = services.chatHistory?.getHistory();
          await updateAgentMetadata({ history, isComplete: true });
        } catch (err) {
          logger.debug("Failed to update metadata (non-critical)", err as any);
        }

        // Every way out of the server is a session ending for the hooks, and it
        // is awaited before the exit: a command hook that archives the
        // transcript would otherwise be killed mid-run.
        await endServedSession("other");

        gracefulExit(0).catch((err) => {
          logger.error(`Graceful exit failed: ${formatError(err)}`);
          process.exit(1);
        });
      });
    };
    setTimeout(handleExitResponse, 100);
  });

  // Loopback by default: this server can post prompts, answer permission
  // requests and pause a run. Loopback access is already private to the
  // machine; reaching it from elsewhere is an explicit choice via --host, and
  // that choice requires the token above.
  const server = app.listen(port, serveHost, async () => {
    for (const line of renderServerStartupHelp(
      port,
      timeoutSeconds,
      Boolean(serveToken),
    )) {
      console.log(chalk.dim(line));
    }

    // Run environment install script after server startup
    void runEnvironmentInstallSafe();

    // If initial prompt provided, queue it for processing
    const initialPrompt = prependPrompt(
      agentFileState?.agentFile?.prompt,
      actualPrompt,
    );

    if (initialPrompt) {
      const existingHistory =
        (() => {
          try {
            return services.chatHistory.getHistory();
          } catch {
            return state.session.history;
          }
        })() ?? [];

      if (shouldQueueInitialPrompt(existingHistory, initialPrompt)) {
        logger.info(chalk.dim(t("serve.processingInitialPrompt")));
        await messageQueue.enqueueMessage(initialPrompt);
        void processMessages(state, llmApi).catch((error) =>
          logger.error("Serve turn failed", error),
        );
      } else {
        logger.info(chalk.dim(t("serve.skippingInitialPrompt")));
      }
    }
  });

  attachBindErrorHandler(server, options.host ?? "127.0.0.1", port);

  async function processMessages(state: ServerState, llmApi: any) {
    let processedMessage = false;
    while (state.serverRunning) {
      const queuedMessage = messageQueue.getNextMessage();
      if (!queuedMessage) {
        break;
      }

      const userMessage = queuedMessage.message;
      state.isProcessing = true;
      state.lastActivity = Date.now();
      processedMessage = true;

      // A UserPromptSubmit hook may refuse this prompt outright; the answer is
      // recorded as the assistant turn so the waiting client sees why nothing
      // happened, and the queue moves on.
      state.currentAbortController = new AbortController();
      const prepared = await prepareServedPrompt(userMessage, {
        model: state.model,
        signal: state.currentAbortController.signal,
      });
      if (state.currentAbortController.signal.aborted) {
        state.isProcessing = false;
        continue;
      }
      if (prepared.blocked) {
        const reason =
          prepared.blockReason ?? "blocked by UserPromptSubmit hook";
        logger.info("Served prompt blocked by a UserPromptSubmit hook");
        try {
          services.chatHistory.addAssistantMessage(reason);
        } catch {
          state.session.history.push({
            message: { role: "assistant", content: reason },
            contextItems: [],
          });
        }
        state.isProcessing = false;
        continue;
      }

      // Add user message via ChatHistoryService (single source of truth). A
      // `@path` in a served prompt means the same as it does in the TUI.
      const mentionItems = expandMentions(prepared.text).contextItems;
      try {
        services.chatHistory.addUserMessage(prepared.text, mentionItems);
      } catch {
        // Fallback to local array if service unavailable
        state.session.history.push({
          message: { role: "user", content: prepared.text },
          contextItems: mentionItems,
        });
      }

      try {
        // The controller created before the prompt hook serves the turn, so
        // /pause during the hook and during streaming hit the same signal.

        // Stream the response with interruption support
        const response = await streamServeResponse(
          state,
          llmApi,
          state.currentAbortController,
          options.maxSteps === undefined
            ? undefined
            : { maxSteps: options.maxSteps },
        );

        // Name the session from its first reply, like the other surfaces do.
        await titleServeSessionIfUntitled(
          state.session,
          response,
          llmApi,
          state.model,
        );

        // The turn ended by itself, which is what Stop means; an interruption
        // takes the abort path below and is not a stop the agent reached.
        await finishServedTurn(response);

        // No direct persistence here; ChatHistoryService handles persistence when appropriate

        state.lastActivity = Date.now();

        // Update metadata after successful agent turn
        try {
          const history = services.chatHistory?.getHistory();
          await updateAgentMetadata({
            history,
            isComplete: checkAgentComplete(history),
          });
        } catch (metadataErr) {
          logger.debug(
            "Failed to update metadata after turn (non-critical)",
            metadataErr as any,
          );
        }
      } catch (e: any) {
        if (e.name === "AbortError") {
          logger.debug("Response interrupted");
          removePartialAssistantMessage(state.session.history);
        } else {
          logger.error(`Error: ${formatError(e)}`);

          // Add error message via ChatHistoryService
          const errorMessage = `Error: ${formatError(e)}`;
          try {
            services.chatHistory.addAssistantMessage(errorMessage);
          } catch {
            state.session.history.push({
              message: { role: "assistant", content: errorMessage },
              contextItems: [],
            });
          }

          // Report failure to control plane (retries exhausted or non-retryable error)
          try {
            await reportFailureTool.run({
              errorMessage: formatError(e),
            });
          } catch (reportError) {
            logger.error(
              `Failed to report agent failure: ${formatError(reportError)}`,
            );
            // Don't block on reporting failure
          }
        }
      } finally {
        state.currentAbortController = null;
        state.isProcessing = false;
      }
    }

    if (
      processedMessage &&
      state.serverRunning &&
      messageQueue.getQueueLength() === 0
    ) {
      await storageSyncService.markAgentStatusUnread();
    }
  }

  // Check for inactivity and shutdown
  inactivityChecker = setInterval(() => {
    if (!state.isProcessing && Date.now() - state.lastActivity > timeoutMs) {
      console.log(
        chalk.yellow(
          t("serve.inactivityShutdown", { seconds: timeoutSeconds }),
        ),
      );
      state.serverRunning = false;
      stopStorageSync();
      server.close(async () => {
        telemetryService.stopActiveTime();

        // Update metadata one final time before exiting (with completion flag)
        try {
          const history = services.chatHistory?.getHistory();
          await updateAgentMetadata({ history, isComplete: true });
        } catch (err) {
          logger.debug("Failed to update metadata (non-critical)", err as any);
        }

        // Every way out of the server is a session ending for the hooks, and it
        // is awaited before the exit: a command hook that archives the
        // transcript would otherwise be killed mid-run.
        await endServedSession("other");

        gracefulExit(0).catch((err) => {
          logger.error(`Graceful exit failed: ${formatError(err)}`);
          process.exit(1);
        });
      });
      if (inactivityChecker) {
        clearInterval(inactivityChecker);
        inactivityChecker = null;
      }
    }
  }, 1000);

  // Handle graceful shutdown
  process.on("SIGINT", () => {
    console.log(chalk.yellow(t("serve.shuttingDown")));
    state.serverRunning = false;
    stopStorageSync();
    if (inactivityChecker) {
      clearInterval(inactivityChecker);
      inactivityChecker = null;
    }
    server.close(async () => {
      telemetryService.stopActiveTime();

      // Update metadata one final time before exiting (with completion flag)
      try {
        const history = services.chatHistory?.getHistory();
        await updateAgentMetadata({ history, isComplete: true });
      } catch (err) {
        logger.debug("Failed to update metadata (non-critical)", err as any);
      }

      await endServedSession("other");

      gracefulExit(0).catch((err) => {
        logger.error(`Graceful exit failed: ${formatError(err)}`);
        process.exit(1);
      });
    });
  });
}

import { ConfigHandler } from "core/config/ConfigHandler";
import { DataLogger } from "core/data/log";
import { EDIT_MODE_STREAM_ID } from "core/edit/constants";
import type { ModelDescription, Session } from "core";
import {
  FromCoreProtocol,
  FromWebviewProtocol,
  ToCoreProtocol,
} from "core/protocol";
import historyManager from "core/util/history";
import { ToWebviewFromCoreProtocol } from "core/protocol/coreWebview";
import { ToIdeFromWebviewOrCoreProtocol } from "core/protocol/ide";
import { ToIdeFromCoreProtocol } from "core/protocol/ideCore";
import { InProcessMessenger, Message } from "core/protocol/messenger";
import {
  CORE_TO_WEBVIEW_PASS_THROUGH,
  WEBVIEW_TO_CORE_PASS_THROUGH,
} from "core/protocol/passThrough";
import { stripImages } from "core/util/messageContent";
import * as vscode from "vscode";

import { ApplyManager } from "../apply";
import {
  readFimIdeSettings,
  updateFimIdeSettings,
} from "../autocomplete/fimVsCodeSettings";
import { VerticalDiffManager } from "../diff/vertical/manager";
import type { PermissionMode } from "../../../cli/src/permissions/types";
import { stopAllBackgroundSubagents } from "../../../cli/src/subagent/backgroundRuns";
import {
  compactVsCodeEngineHistory,
  startVsCodeEngineTurn,
  VSCODE_ENGINE_TOOLS,
  type VsCodeEngineTurn,
} from "../engine/VsCodeEngineHost";
import {
  executeHostCommand,
  listHostCommands,
  type HostCommandDeps,
} from "../commands/hostCommands";
import { listInstalledPlugins } from "../plugins/registerPluginContributions";
import { addCurrentSelectionToEdit } from "../quickEdit/AddCurrentSelection";
import EditDecorationManager from "../quickEdit/EditDecorationManager";
import { handleLLMError } from "../util/errorHandling";
import { showTutorial } from "../util/tutorial";
import { getExtensionUri } from "../util/vscode";
import { VsCodeIde } from "../VsCodeIde";
import { VsCodeWebviewProtocol } from "../webviewProtocol";

import { EngineTurnRegistry } from "./engineTurnRegistry";
import { VsCodeExtension } from "./VsCodeExtension";

type ToIdeOrWebviewFromCoreProtocol = ToIdeFromCoreProtocol &
  ToWebviewFromCoreProtocol;

/**
 * A shared messenger class between Core and Webview
 * so we don't have to rewrite some of the handlers
 */
export class VsCodeMessenger {
  /**
   * Pending and running engine operations by session. Registration happens
   * synchronously when a request arrives, so a stop pressed while config
   * loads still lands, and a concurrent request cannot overwrite the
   * running operation's handle.
   */
  private readonly engineTurns = new EngineTurnRegistry<
    VsCodeEngineTurn | { kind: "compaction" }
  >();

  onWebview<T extends keyof FromWebviewProtocol>(
    messageType: T,
    handler: (
      message: Message<FromWebviewProtocol[T][0]>,
    ) => Promise<FromWebviewProtocol[T][1]> | FromWebviewProtocol[T][1],
  ): void {
    void this.webviewProtocol.on(messageType, handler);
  }

  onCore<T extends keyof ToIdeOrWebviewFromCoreProtocol>(
    messageType: T,
    handler: (
      message: Message<ToIdeOrWebviewFromCoreProtocol[T][0]>,
    ) =>
      | Promise<ToIdeOrWebviewFromCoreProtocol[T][1]>
      | ToIdeOrWebviewFromCoreProtocol[T][1],
  ): void {
    this.inProcessMessenger.externalOn(messageType, handler);
  }

  /** The selected chat model as the engine host describes it. */
  private async loadChatModel(): Promise<ModelDescription> {
    const configHandler = await this.configHandlerPromise;
    const { config } = await configHandler.loadConfig();
    const llm = config?.selectedModelByRole.chat;
    if (!llm) {
      throw new Error("No chat model is selected.");
    }
    return {
      title: llm.title ?? llm.model,
      provider: llm.providerName,
      underlyingProviderName: llm.underlyingProviderName,
      model: llm.model,
      apiKey: llm.apiKey,
      apiBase: llm.apiBase,
      contextLength: (llm as { knownContextLength?: number })
        .knownContextLength,
      completionOptions: llm.completionOptions,
      requestOptions: llm.requestOptions,
      baseAgentSystemMessage: llm.baseAgentSystemMessage,
      basePlanSystemMessage: llm.basePlanSystemMessage,
      baseChatSystemMessage: llm.baseChatSystemMessage,
    };
  }

  onWebviewOrCore<T extends keyof ToIdeFromWebviewOrCoreProtocol>(
    messageType: T,
    handler: (
      message: Message<ToIdeFromWebviewOrCoreProtocol[T][0]>,
    ) =>
      | Promise<ToIdeFromWebviewOrCoreProtocol[T][1]>
      | ToIdeFromWebviewOrCoreProtocol[T][1],
  ): void {
    this.onWebview(messageType, handler);
    this.onCore(messageType, handler);
  }

  constructor(
    private readonly inProcessMessenger: InProcessMessenger<
      ToCoreProtocol,
      FromCoreProtocol
    >,
    private readonly webviewProtocol: VsCodeWebviewProtocol,
    private readonly ide: VsCodeIde,
    private readonly verticalDiffManagerPromise: Promise<VerticalDiffManager>,
    private readonly configHandlerPromise: Promise<ConfigHandler>,
    private readonly editDecorationManager: EditDecorationManager,
    private readonly context: vscode.ExtensionContext,
    private readonly vsCodeExtension: VsCodeExtension,
  ) {
    /** WEBVIEW ONLY LISTENERS **/
    this.onWebview("showFile", (msg) => {
      this.ide.openFile(msg.data.filepath);
    });

    this.onWebview("vscode/openMoveRightMarkdown", (msg) => {
      vscode.commands.executeCommand(
        "markdown.showPreview",
        vscode.Uri.joinPath(
          getExtensionUri(),
          "media",
          "move-chat-panel-right.md",
        ),
      );
    });

    this.onWebview("toggleDevTools", (msg) => {
      vscode.commands.executeCommand("tnt.viewLogs");
    });

    this.onWebview("plugins/list", () => listInstalledPlugins());

    this.onWebview("commands/list", () => ({
      commands: listHostCommands(),
    }));

    this.onWebview("commands/execute", async (msg) => {
      const deps: HostCommandDeps = {
        loadSession: (sessionId) => historyManager.load(sessionId),
        saveSession: (session) => historyManager.save(session),
        sessionExists: (sessionId) => historyManager.exists(sessionId),
        getConfigSummary: async () => {
          const configHandler = await this.configHandlerPromise;
          const { config } = await configHandler.loadConfig();
          if (!config) {
            return undefined;
          }
          const llm = config.selectedModelByRole.chat;
          return {
            modelTitle: llm?.title ?? llm?.model,
            model: llm?.model,
            provider: llm?.providerName,
            contextLength: llm?.contextLength,
            slashCommandNames: (config.slashCommands ?? []).map(
              (cmd) => cmd.name,
            ),
          };
        },
        workspaceRoot: vscode.workspace.workspaceFolders?.[0]?.uri.fsPath,
        toolNames: VSCODE_ENGINE_TOOLS.map((tool) => tool.name),
        uiLanguage: vscode.env.language,
        hostVersion: vscode.version,
      };
      return executeHostCommand(msg.data, deps);
    });

    this.onWebview("agent/runTurn", async (msg) => {
      // Claim the session synchronously, before any await: a stop pressed
      // while config loads must find this pending turn, and a second turn
      // for the same session must not overwrite the running one's handle.
      const claim = this.engineTurns.begin(msg.data.sessionId);
      if (!claim) {
        throw new Error(
          "A turn is already running for this session; stop it before starting another.",
        );
      }
      try {
        const model = await this.loadChatModel();

        let session: Session;
        try {
          session = historyManager.load(msg.data.sessionId);
        } catch {
          session = {
            sessionId: msg.data.sessionId,
            title: "TNT",
            workspaceDirectory: "",
            history: [],
          };
        }
        session.history = msg.data.history;
        session.chatModelTitle = model.title;
        session.mode = msg.data.agentMode as Session["mode"];

        if (claim.interruptRequested) {
          // Stopped before the engine started: no model call, no tools.
          // Persist what the user sent and report the interruption on the
          // event stream so the webview settles its stopping state.
          historyManager.save(session);
          const turnId = `turn-interrupted-${Date.now()}`;
          this.webviewProtocol.send("agent/event", {
            type: "turn.interrupted",
            reason: "user_abort",
            sessionId: session.sessionId,
            turnId,
            seq: 1,
            timestamp: Date.now(),
          });
          return { turnId, history: session.history };
        }

        const turn = await startVsCodeEngineTurn({
          session,
          model,
          mode: msg.data.mode as PermissionMode,
          agentMode: msg.data.agentMode,
          toolPolicies: msg.data.toolPolicies,
          toolGroups: msg.data.toolGroups,
          workspaceRoot: vscode.workspace.workspaceFolders?.[0]?.uri.fsPath,
          emit: (event) => {
            this.webviewProtocol.send("agent/event", event);
          },
        });
        // Attaching fires the interrupt at once if a stop landed between
        // the check above and the engine starting.
        claim.attach(turn, () => turn.controller.interrupt());

        try {
          await turn.controller.done;
        } catch {
          // The failure is already an event on the stream.
        } finally {
          session.history = turn.chatHistory.getHistory();
          historyManager.save(session);
        }

        return {
          turnId: turn.controller.turnId,
          history: session.history,
        };
      } finally {
        this.engineTurns.finish(claim);
      }
    });

    this.onWebview("agent/interruptTurn", (msg) => {
      // Pending entries record the intent; running turns interrupt now;
      // repeat stops keep firing. An unknown session is a no-op.
      this.engineTurns.interrupt(msg.data.sessionId);
      // Background runs are session-owned and outlive turns; an explicit
      // stop ends this session's runs whenever they were dispatched.
      stopAllBackgroundSubagents(msg.data.sessionId);
    });

    this.onWebview("agent/permissionResponse", (msg) => {
      const turn = this.engineTurns.operationFor(msg.data.sessionId);
      if (!turn || "kind" in turn) return;
      if (msg.data.approved) {
        turn.permissionManager.approveRequest(
          msg.data.requestId,
          msg.data.remember,
        );
      } else {
        turn.permissionManager.rejectRequest(msg.data.requestId);
      }
    });

    // Manual compaction runs on the shared engine - the same summarizer
    // and checkpoint as automatic compaction - instead of the legacy core
    // path, which read a possibly-unsaved session and swallowed failures.
    // It claims the session like a turn, so it cannot rewrite history a
    // running turn is reading, and a stop aborts the summary call.
    this.onWebview("conversation/compact", async (msg) => {
      const claim = this.engineTurns.begin(msg.data.sessionId);
      if (!claim) {
        throw new Error(
          "Cannot compact while a turn is running for this session; stop it first.",
        );
      }
      const abortController = new AbortController();
      try {
        const model = await this.loadChatModel();
        // Unlike a turn, compaction has no history in the request: the
        // persisted session is the input, and a missing one is an error
        // the caller must see, not a silent success.
        const session = historyManager.load(msg.data.sessionId);
        if (claim.interruptRequested) {
          throw new Error("Compaction was stopped before it started.");
        }
        claim.attach({ kind: "compaction" }, () => abortController.abort());
        const result = await compactVsCodeEngineHistory({
          session,
          model,
          mode: "default",
          agentMode: "agent",
          index: msg.data.index,
          abortController,
          workspaceRoot: vscode.workspace.workspaceFolders?.[0]?.uri.fsPath,
          emit: (event) => {
            this.webviewProtocol.send("agent/event", event);
          },
        });
        if (abortController.signal.aborted) {
          throw new Error("Compaction was stopped.");
        }
        session.history = result.history;
        session.chatModelTitle = model.title;
        historyManager.save(session);
        return result.abandoned
          ? "Compaction summary did not shrink the history; kept the original."
          : undefined;
      } finally {
        this.engineTurns.finish(claim);
      }
    });

    this.onWebview("reloadWindow", (msg) => {
      vscode.commands.executeCommand("workbench.action.reloadWindow");
    });
    this.onWebview("focusEditor", (msg) => {
      vscode.commands.executeCommand("workbench.action.focusActiveEditorGroup");
    });
    this.onWebview("toggleFullScreen", (msg) => {
      vscode.commands.executeCommand("tnt.openInNewWindow");
    });

    this.onWebview("acceptDiff", async ({ data: { filepath, streamId } }) => {
      await vscode.commands.executeCommand(
        "tnt.acceptDiff",
        filepath,
        streamId,
      );
    });

    this.onWebview("rejectDiff", async ({ data: { filepath, streamId } }) => {
      await vscode.commands.executeCommand(
        "tnt.rejectDiff",
        filepath,
        streamId,
      );
    });

    this.onWebview("applyToFile", async ({ data }) => {
      const [verticalDiffManager, configHandler] = await Promise.all([
        verticalDiffManagerPromise,
        configHandlerPromise,
      ]);

      const applyManager = new ApplyManager(
        this.ide,
        webviewProtocol,
        verticalDiffManager,
        configHandler,
      );

      await applyManager.applyToFile(data);
    });

    this.onWebview("showTutorial", async (msg) => {
      await showTutorial(this.ide);
    });

    this.onWebview(
      "overwriteFile",
      async ({ data: { prevFileContent, filepath } }) => {
        if (prevFileContent === null) {
          // TODO: Delete the file
          return;
        }

        await this.ide.openFile(filepath);

        // Get active text editor
        const editor = vscode.window.activeTextEditor;

        if (!editor) {
          vscode.window.showErrorMessage("No active editor to apply edits to");
          return;
        }

        editor.edit((builder) =>
          builder.replace(
            new vscode.Range(
              editor.document.positionAt(0),
              editor.document.positionAt(editor.document.getText().length),
            ),
            prevFileContent,
          ),
        );
      },
    );

    this.onWebview("insertAtCursor", async (msg) => {
      const editor = vscode.window.activeTextEditor;
      if (editor === undefined || !editor.selection) {
        return;
      }

      editor.edit((editBuilder) => {
        editBuilder.replace(
          new vscode.Range(editor.selection.start, editor.selection.end),
          msg.data.text,
        );
      });
    });
    this.onWebview("edit/addCurrentSelection", async (msg) => {
      const verticalDiffManager = await this.verticalDiffManagerPromise;
      await addCurrentSelectionToEdit({
        args: undefined,
        editDecorationManager,
        webviewProtocol: this.webviewProtocol,
        verticalDiffManager,
      });
    });
    this.onWebview("edit/sendPrompt", async (msg) => {
      const prompt = msg.data.prompt;
      const { start, end } = msg.data.range.range;
      const verticalDiffManager = await verticalDiffManagerPromise;

      const configHandler = await configHandlerPromise;
      const { config } = await configHandler.loadConfig();

      if (!config) {
        throw new Error("Edit: Failed to load config");
      }

      const model =
        config?.selectedModelByRole.edit ?? config?.selectedModelByRole.chat;

      if (!model) {
        throw new Error("No Edit or Chat model selected");
      }

      const fileAfterEdit = await verticalDiffManager.streamEdit({
        input: stripImages(prompt),
        llm: model,
        streamId: EDIT_MODE_STREAM_ID,
        range: new vscode.Range(
          new vscode.Position(start.line, start.character),
          new vscode.Position(end.line, end.character),
        ),
        rulesToInclude: config.rules,
        isApply: false,
      });

      // Log dev data
      await DataLogger.getInstance().logDevData({
        name: "editInteraction",
        data: {
          prompt: stripImages(prompt),
          completion: fileAfterEdit ?? "",
          modelProvider: model.underlyingProviderName,
          modelName: model.title ?? "",
          modelTitle: model.title ?? "",
          filepath: msg.data.range.filepath,
        },
      });

      return fileAfterEdit;
    });

    this.onWebview("edit/clearDecorations", async (msg) => {
      editDecorationManager.clear();
    });

    this.onWebview("session/share", async (msg) => {
      await vscode.commands.executeCommand(
        "tnt.shareSession",
        msg.data.sessionId,
      );
    });

    /** PASS THROUGH FROM WEBVIEW TO CORE AND BACK **/
    WEBVIEW_TO_CORE_PASS_THROUGH.filter(
      (messageType) => messageType !== "conversation/compact",
    ).forEach((messageType) => {
      this.onWebview(messageType, async (msg) => {
        return await this.inProcessMessenger.externalRequest(
          messageType,
          msg.data,
          msg.messageId,
        );
      });
    });

    /** PASS THROUGH FROM CORE TO WEBVIEW AND BACK **/
    CORE_TO_WEBVIEW_PASS_THROUGH.forEach((messageType) => {
      this.onCore(messageType, async (msg) => {
        return this.webviewProtocol.request(messageType, msg.data);
      });
    });

    /** CORE ONLY LISTENERS **/
    // None right now

    /** BOTH CORE AND WEBVIEW **/
    this.onWebviewOrCore("readRangeInFile", async (msg) => {
      return await vscode.workspace
        .openTextDocument(msg.data.filepath)
        .then((document) => {
          const start = new vscode.Position(0, 0);
          const end = new vscode.Position(5, 0);
          const range = new vscode.Range(start, end);

          const contents = document.getText(range);
          return contents;
        });
    });

    this.onWebviewOrCore("getIdeSettings", async (msg) => {
      return ide.getIdeSettings();
    });
    this.onWebview("fim/getSettings", async () => {
      return readFimIdeSettings();
    });
    this.onWebview("fim/updateSettings", async (msg) => {
      return updateFimIdeSettings(msg.data ?? {});
    });
    this.onWebviewOrCore("getDiff", async (msg) => {
      return ide.getDiff(msg.data.includeUnstaged);
    });
    this.onWebviewOrCore("getTerminalContents", async (msg) => {
      return ide.getTerminalContents();
    });
    this.onWebviewOrCore("getDebugLocals", async (msg) => {
      return ide.getDebugLocals(Number(msg.data.threadIndex));
    });
    this.onWebviewOrCore("getAvailableThreads", async (msg) => {
      return ide.getAvailableThreads();
    });
    this.onWebviewOrCore("getTopLevelCallStackSources", async (msg) => {
      return ide.getTopLevelCallStackSources(
        msg.data.threadIndex,
        msg.data.stackDepth,
      );
    });
    this.onWebviewOrCore("getWorkspaceDirs", async (msg) => {
      return ide.getWorkspaceDirs();
    });
    this.onWebviewOrCore("writeFile", async (msg) => {
      return ide.writeFile(msg.data.path, msg.data.contents);
    });
    this.onWebviewOrCore("showVirtualFile", async (msg) => {
      return ide.showVirtualFile(msg.data.name, msg.data.content);
    });
    this.onWebviewOrCore("openFile", async (msg) => {
      return ide.openFile(msg.data.path);
    });
    this.onWebviewOrCore("runCommand", async (msg) => {
      await ide.runCommand(msg.data.command);
    });
    this.onWebviewOrCore("getSearchResults", async (msg) => {
      return ide.getSearchResults(msg.data.query, msg.data.maxResults);
    });
    this.onWebviewOrCore("getFileResults", async (msg) => {
      return ide.getFileResults(msg.data.pattern, msg.data.maxResults);
    });
    this.onWebviewOrCore("subprocess", async (msg) => {
      return ide.subprocess(msg.data.command, msg.data.cwd);
    });
    this.onWebviewOrCore("getProblems", async (msg) => {
      return ide.getProblems(msg.data.filepath);
    });
    this.onWebviewOrCore("getBranch", async (msg) => {
      const { dir } = msg.data;
      return ide.getBranch(dir);
    });
    this.onWebviewOrCore("getOpenFiles", async (msg) => {
      return ide.getOpenFiles();
    });
    this.onWebviewOrCore("getCurrentFile", async () => {
      return ide.getCurrentFile();
    });
    this.onWebviewOrCore("getPinnedFiles", async (msg) => {
      return ide.getPinnedFiles();
    });
    this.onWebviewOrCore("showLines", async (msg) => {
      const { filepath, startLine, endLine } = msg.data;
      return ide.showLines(filepath, startLine, endLine);
    });
    this.onWebviewOrCore("showToast", (msg) => {
      this.ide.showToast(...msg.data);
    });
    this.onWebviewOrCore("saveFile", async (msg) => {
      return await ide.saveFile(msg.data.filepath);
    });
    this.onWebviewOrCore("readFile", async (msg) => {
      return await ide.readFile(msg.data.filepath);
    });
    this.onWebviewOrCore("openUrl", (msg) => {
      vscode.env.openExternal(vscode.Uri.parse(msg.data));
    });

    this.onWebviewOrCore("fileExists", async (msg) => {
      return await ide.fileExists(msg.data.filepath);
    });

    this.onWebviewOrCore("gotoDefinition", async (msg) => {
      return await ide.gotoDefinition(msg.data.location);
    });

    this.onWebviewOrCore("getReferences", async (msg) => {
      return await ide.getReferences(msg.data.location);
    });

    this.onWebviewOrCore("getDocumentSymbols", async (msg) => {
      return await ide.getDocumentSymbols(msg.data.textDocumentIdentifier);
    });

    this.onWebviewOrCore("getFileStats", async (msg) => {
      return await ide.getFileStats(msg.data.files);
    });

    this.onWebviewOrCore("getGitRootPath", async (msg) => {
      return await ide.getGitRootPath(msg.data.dir);
    });

    this.onWebviewOrCore("listDir", async (msg) => {
      return await ide.listDir(msg.data.dir);
    });

    this.onWebviewOrCore("getRepoName", async (msg) => {
      return await ide.getRepoName(msg.data.dir);
    });

    this.onWebviewOrCore("getTags", async (msg) => {
      return await ide.getTags(msg.data);
    });

    this.onWebviewOrCore("getIdeInfo", async (msg) => {
      return await ide.getIdeInfo();
    });

    this.onWebviewOrCore("isTelemetryEnabled", async (msg) => {
      return await ide.isTelemetryEnabled();
    });

    this.onWebviewOrCore("getUniqueId", async (msg) => {
      return await ide.getUniqueId();
    });

    this.onWebviewOrCore("reportError", async (msg) => {
      await handleLLMError(msg.data);
    });
  }
}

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
import {
  evictStalePermissionEngines,
  type PermissionEngine,
} from "core/permissions/engine";
import { isPermissionMode, type PermissionMode } from "core/permissions/types";

import {
  createVsCodePermissionEngine,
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
import { registerSettingsHost } from "../settings/registerSettings";
import { addCurrentSelectionToEdit } from "../quickEdit/AddCurrentSelection";
import EditDecorationManager from "../quickEdit/EditDecorationManager";
import { handleLLMError } from "../util/errorHandling";
import { showTutorial } from "../util/tutorial";
import { getExtensionUri } from "../util/vscode";
import { VsCodeIde } from "../VsCodeIde";
import { VsCodeWebviewProtocol } from "../webviewProtocol";

import { VsCodeExtension } from "./VsCodeExtension";

type ToIdeOrWebviewFromCoreProtocol = ToIdeFromCoreProtocol &
  ToWebviewFromCoreProtocol;

/**
 * A shared messenger class between Core and Webview
 * so we don't have to rewrite some of the handlers
 */
export class VsCodeMessenger {
  private readonly engineTurns = new Map<string, VsCodeEngineTurn>();
  /**
   * One permission engine per session, held across turns: approvals,
   * the auto denial tracker and the current mode are session state,
   * never shared with another GUI session.
   */
  private readonly permissionEngines = new Map<string, PermissionEngine>();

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

    // Unified settings channel (settings/get|update|reportLocalStorage +
    // settings/changed push), host-handled like plugins/list.
    registerSettingsHost({
      context,
      onWebview: (messageType, handler) => this.onWebview(messageType, handler),
      send: (messageType, data) => this.webviewProtocol.send(messageType, data),
    });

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
      const configHandler = await this.configHandlerPromise;
      const { config } = await configHandler.loadConfig();
      const llm = config?.selectedModelByRole.chat;
      if (!llm) {
        throw new Error("No chat model is selected.");
      }
      const model: ModelDescription = {
        title: llm.title ?? llm.model,
        provider: llm.providerName,
        underlyingProviderName: llm.underlyingProviderName,
        model: llm.model,
        apiKey: llm.apiKey,
        apiBase: llm.apiBase,
        contextLength: llm.contextLength,
        completionOptions: llm.completionOptions,
        requestOptions: llm.requestOptions,
        baseAgentSystemMessage: llm.baseAgentSystemMessage,
        basePlanSystemMessage: llm.basePlanSystemMessage,
        baseChatSystemMessage: llm.baseChatSystemMessage,
      };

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

      const mode: PermissionMode = isPermissionMode(msg.data.mode)
        ? msg.data.mode
        : "auto";
      const workspaceRoot = vscode.workspace.workspaceFolders?.[0]?.uri.fsPath;
      let permissionEngine = this.permissionEngines.get(session.sessionId);
      if (!permissionEngine) {
        permissionEngine = createVsCodePermissionEngine({
          sessionId: session.sessionId,
          mode,
          workspaceRoot,
          toolPolicies: msg.data.toolPolicies,
          toolGroups: msg.data.toolGroups,
        });
        this.permissionEngines.set(session.sessionId, permissionEngine);
        // Bound the map (audit #16): evict oldest idle session engines
        // (disposing their watchers) instead of growing forever.
        evictStalePermissionEngines(this.permissionEngines, 32, (sessionId) =>
          this.engineTurns.has(sessionId),
        );
      }

      const turn = await startVsCodeEngineTurn({
        session,
        model,
        mode,
        permissionEngine,
        agentMode: msg.data.agentMode,
        toolPolicies: msg.data.toolPolicies,
        toolGroups: msg.data.toolGroups,
        workspaceRoot,
        emit: (event) => {
          this.webviewProtocol.send("agent/event", event);
        },
      });

      this.engineTurns.set(session.sessionId, turn);
      try {
        await turn.controller.done;
      } catch {
        // The failure is already an event on the stream.
      } finally {
        session.history = turn.chatHistory.getHistory();
        historyManager.save(session);
        if (this.engineTurns.get(session.sessionId) === turn) {
          this.engineTurns.delete(session.sessionId);
        }
      }

      return {
        turnId: turn.controller.turnId,
        history: session.history,
      };
    });

    this.onWebview("agent/interruptTurn", (msg) => {
      const turn = this.engineTurns.get(msg.data.sessionId);
      // Settle pending prompts first so the engine is not left waiting
      // on an approval nobody will answer after the interrupt.
      turn?.permissionManager.cancelAll("aborted");
      turn?.controller.interrupt();
    });

    // Mode switches are live: the session engine re-resolves its table
    // immediately, so a mid-turn switch judges later tool calls under
    // the new mode (and resets the auto denial streak).
    this.onWebview("permissions/setMode", (msg) => {
      if (!isPermissionMode(msg.data.mode)) return;
      const sessionId = msg.data.sessionId;
      if (sessionId) {
        this.permissionEngines.get(sessionId)?.switchMode(msg.data.mode);
      } else {
        for (const engine of this.permissionEngines.values()) {
          engine.switchMode(msg.data.mode);
        }
      }
    });

    this.onWebview("agent/permissionResponse", (msg) => {
      const turn = this.engineTurns.get(msg.data.sessionId);
      if (!turn) return;
      const decision =
        msg.data.decision ??
        (msg.data.approved ? (msg.data.remember ? "session" : "once") : "deny");
      turn.permissionManager.answerRequest(msg.data.requestId, decision);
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
    WEBVIEW_TO_CORE_PASS_THROUGH.forEach((messageType) => {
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

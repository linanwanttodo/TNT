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
import * as path from "path";
import * as vscode from "vscode";

import { ApplyManager } from "../apply";
import {
  readFimIdeSettings,
  updateFimIdeSettings,
} from "../autocomplete/fimVsCodeSettings";
import { VerticalDiffManager } from "../diff/vertical/manager";
import type { PermissionMode } from "../../../cli/src/permissions/types";
import {
  startVsCodeEngineTurn,
  VSCODE_ENGINE_TOOLS,
  type VsCodeEngineTurn,
} from "../engine/VsCodeEngineHost";
import { globalDir } from "../../../cli/src/config/globalDir";
import {
  executeHostCommand,
  listHostCommands,
  type HostCommandDeps,
} from "../commands/hostCommands";
import { listInstalledPlugins } from "../plugins/registerPluginContributions";
import { createVsCodeWorkflowDispatch } from "../workflow/dispatch";
import { createEngineSubagentTurn } from "../workflow/engineDispatch";
import { VsCodeWorkflowHost } from "../workflow/host";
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
  private readonly workflowHost: VsCodeWorkflowHost;

  private async selectedChatModel(): Promise<ModelDescription> {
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
      contextLength: llm.contextLength,
      completionOptions: llm.completionOptions,
      requestOptions: llm.requestOptions,
      baseAgentSystemMessage: llm.baseAgentSystemMessage,
      basePlanSystemMessage: llm.basePlanSystemMessage,
      baseChatSystemMessage: llm.baseChatSystemMessage,
    };
  }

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
    this.workflowHost = new VsCodeWorkflowHost({
      dispatch: createVsCodeWorkflowDispatch(
        createEngineSubagentTurn({
          model: () => this.selectedChatModel(),
          workspaceRoot: () =>
            vscode.workspace.workspaceFolders?.[0]?.uri.fsPath,
        }),
      ),
      dirs: () => ({
        projectDir: path.join(
          vscode.workspace.workspaceFolders?.[0]?.uri.fsPath ?? process.cwd(),
          ".tnt",
          "workflows",
        ),
        globalDirPath: path.join(globalDir(), "workflows"),
      }),
      runsDir: () => path.join(globalDir(), "workflows", "runs"),
      push: (push) => {
        this.webviewProtocol.send("workflow/event", push);
      },
    });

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

    this.onWebview("workflow/list", () => this.workflowHost.list());

    this.onWebview("workflow/start", (msg) =>
      this.workflowHost.start(msg.data),
    );

    this.onWebview("workflow/confirmResponse", (msg) => {
      this.workflowHost.confirmResponse(msg.data.runId, msg.data.approved);
    });

    this.onWebview("workflow/stop", (msg) => {
      this.workflowHost.stop(msg.data.runId);
    });

    this.onWebview("workflow/savedManage", (msg) =>
      this.workflowHost.savedManage(msg.data),
    );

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
      const model = await this.selectedChatModel();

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

      const turn = await startVsCodeEngineTurn({
        session,
        model,
        mode: msg.data.mode as PermissionMode,
        agentMode: msg.data.agentMode,
        toolPolicies: msg.data.toolPolicies,
        toolGroups: msg.data.toolGroups,
        codeMode: msg.data.codeMode,
        workspaceRoot: vscode.workspace.workspaceFolders?.[0]?.uri.fsPath,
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
      this.engineTurns.get(msg.data.sessionId)?.controller.interrupt();
    });

    this.onWebview("agent/permissionResponse", (msg) => {
      const turn = this.engineTurns.get(msg.data.sessionId);
      if (!turn) return;
      if (msg.data.approved) {
        turn.permissionManager.approveRequest(
          msg.data.requestId,
          msg.data.remember,
        );
      } else {
        turn.permissionManager.rejectRequest(msg.data.requestId);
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
      // Callers may pass a workspace-relative path (workflow artifact
      // buttons do); Uri.parse cannot resolve those. Anchor relative
      // paths at a workspace folder, and only when they stay inside it.
      const requested = String(msg.data.path ?? "");
      if (/^[a-z][a-z0-9+.-]*:\/\//i.test(requested)) {
        return ide.openFile(requested);
      }
      if (path.isAbsolute(requested)) {
        return ide.openFile(vscode.Uri.file(requested).toString());
      }
      const folders = vscode.workspace.workspaceFolders ?? [];
      for (const folder of folders) {
        const root = path.resolve(folder.uri.fsPath);
        const candidate = path.resolve(root, requested);
        if (candidate.startsWith(root + path.sep)) {
          return ide.openFile(vscode.Uri.file(candidate).toString());
        }
      }
      throw new Error(
        `Refusing to open "${requested}": not inside a workspace folder.`,
      );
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

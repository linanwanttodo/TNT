import { randomUUID } from "crypto";

import * as fs from "fs";

import { ConfigHandler } from "core/config/ConfigHandler";
import { DataLogger } from "core/data/log";
import { EDIT_MODE_STREAM_ID } from "core/edit/constants";
import type { ILLM, ModelDescription, Session } from "core";
import {
  FromCoreProtocol,
  FromWebviewProtocol,
  ToCoreProtocol,
} from "core/protocol";
import { getContextUsage } from "core/context/contextUsageStore.js";
import historyManager from "core/util/history";
import { getSessionFilePath } from "core/util/paths";
import {
  defaultSessionLeaseStore,
  SESSION_LEASE_HEARTBEAT_MS,
  type SessionLeaseStore,
} from "core/util/sessionLease";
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
import {
  attachmentRefForPath,
  readAttachment,
  setAttachmentWorkspaceRoots,
} from "core/attachments/attachmentStore";
import * as vscode from "vscode";

import { prepareBundledAgent } from "../acp/bundled";
import { selectKernelLaunch } from "../acp/kernelSelection";
import { AcpHost } from "../acp/host";
import { discoverExternalAcpBackends } from "core/acp/externalDiscovery";
import {
  KernelRegistry,
  NATIVE_KERNEL_ID,
  type UserKernelConfig,
} from "../acp/kernels";
import { isStaleHistoryPrefix, isStaleTurnHistory } from "./sessionSaveGuard";
import { sessionOwnership } from "./sessionOwnership";
import { ApplyManager } from "../apply";
import {
  readAttachmentDataUrl,
  referenceAttachmentPath,
} from "../attachments/hostAttachments";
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
import { forgetSessionTeamState } from "core/session/index.js";
import { stopAllBackgroundSubagents } from "core/subagent/backgroundRuns";
import {
  compactVsCodeEngineHistory,
  configuredModelDescriptions,
  createVsCodePermissionEngine,
  startVsCodeEngineTurn,
  VSCODE_ENGINE_TOOLS,
  type VsCodeEngineTurn,
  type VsCodeManualCompactionResult,
} from "../engine/VsCodeEngineHost";
import { globalDir } from "core/util/globalDir";
import {
  optimizePromptText,
  polishVoiceText,
  suggestNextStep,
  transcribeSegment,
  type ComposerSideCallDeps,
} from "../composer/composerSideCalls";
import {
  executeHostCommand,
  listHostCommands,
  selectSessionModel,
  sessionToMarkdown,
  type HostCommandDeps,
} from "../commands/hostCommands";
import { listMarkdownSkills } from "core/config/markdown/loadMarkdownSkills";
import { createManagementService } from "../commands/managementData";
import { McpManager, PluginManager } from "../plugins/pluginManager";
import { SessionWorkGate } from "../commands/sessionWorkGate";
import { listInstalledPlugins } from "../plugins/registerPluginContributions";
import { SettingsService } from "core/settings/service";
import type { AdvisorSettings } from "core/advisor/advisorSelection";
import { registerSettingsHost } from "../settings/registerSettings";
import {
  checkoutAgentPanelBranch,
  createAgentPanelBranch,
  readAgentPanelBranches,
  readAgentPanelContext,
} from "../agentPanel/agentPanelGit";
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

import { LiveEditController } from "../liveEdit/LiveEditController";
import { EngineTurnRegistry } from "./engineTurnRegistry";
import { MeetingHostService } from "../meeting/host";
import { createNativeMeetingRunner } from "../meeting/nativeRunner";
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
  private readonly acpKernels: KernelRegistry;
  private readonly acpHost: AcpHost;
  /**
   * One permission engine per session, held across turns: approvals,
   * the auto denial tracker and the current mode are session state,
   * never shared with another GUI session.
   */
  private readonly permissionEngines = new Map<string, PermissionEngine>();
  private settingsModelsReloadPending = false;
  private settingsModelsReloadQueued = false;
  private readonly workflowHost: VsCodeWorkflowHost;

  /**
   * One live edit surface per ACP session. It renders streamed edit segments
   * in a shared editor state and is disposed when its turn settles.
   */
  private readonly liveEdits = new Map<string, LiveEditController>();

  private liveEditFor(sessionId: string): LiveEditController {
    let controller = this.liveEdits.get(sessionId);
    if (!controller) {
      controller = new LiveEditController({
        sessionId,
        workspaceRoot:
          vscode.workspace.workspaceFolders?.[0]?.uri.fsPath ?? process.cwd(),
        emitNotice: (message) => {
          this.webviewProtocol.send("agent/event", {
            type: "notice",
            message,
            sessionId,
            turnId: "live-edit",
            seq: 0,
            timestamp: Date.now(),
          } as never);
        },
      });
      this.liveEdits.set(sessionId, controller);
    }
    return controller;
  }

  private async finishLiveEditSession(sessionId: string): Promise<void> {
    const controller = this.liveEdits.get(sessionId);
    if (!controller) return;
    this.liveEdits.delete(sessionId);
    await controller.end();
    controller.dispose();
  }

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
      roles: llm.roles,
      contextLength: llm.contextLength,
      completionOptions: llm.completionOptions,
      requestOptions: llm.requestOptions,
      baseAgentSystemMessage: llm.baseAgentSystemMessage,
      basePlanSystemMessage: llm.basePlanSystemMessage,
      baseChatSystemMessage: llm.baseChatSystemMessage,
    };
  }

  /** In-flight composer side calls, abortable by webview message id. */
  private readonly composerAborts = new Map<string, AbortController>();
  /**
   * Turn/compaction mutual exclusion per session. Both rewrite the
   * stored history, and whichever saved last would silently win. Each
   * side acquires synchronously, before its first await: registering a
   * turn only once it starts left a window (config/model loading) in
   * which /compact saw no turn and ran concurrently with it.
   */
  private readonly sessionWork = new SessionWorkGate();

  /**
   * Cross-window writer lease identity for this extension host. Two
   * windows are two hosts sharing one sessions directory; the
   * in-memory SessionOwnership only arbitrates surfaces within this
   * host, so displaying/running/writing a session also requires the
   * on-disk lease (see core/util/sessionLease). Held leases are
   * heartbeated and reconciled against what the surfaces currently
   * display plus running turns.
   */
  private readonly leaseOwnerId = `${process.pid}:${randomUUID()}`;
  private leaseStore: SessionLeaseStore | undefined;
  private readonly heldLeases = new Set<string>();
  private leaseTimer: ReturnType<typeof setInterval> | undefined;

  /**
   * GUI saves that arrived while a turn was running on the session.
   * The host's turn-end save is authoritative for history; these are
   * applied metadata-only (title/mode/model) after it, so a slow
   * background save from the surface switching away cannot roll the
   * session back to its partial mid-stream copy.
   */
  private readonly deferredSaves = new Map<string, Session>();
  /** Host-final history per session, to recognize late stale saves. */
  private readonly finalizedTurns = new Map<
    string,
    { history: unknown; at: number }
  >();

  private leases(): SessionLeaseStore {
    if (!this.leaseStore) {
      this.leaseStore = defaultSessionLeaseStore();
    }
    return this.leaseStore;
  }

  private leaseConflictError(sessionId: string, pid: number): Error {
    return new Error(
      `Session ${sessionId} is open in another window (process ${pid}); ` +
        `refusing to write it here to avoid two writers overwriting ` +
        `each other. Close it there first.`,
    );
  }

  /** Acquires (or refreshes) this host's lease, refusing if foreign. */
  private ensureLease(sessionId: string): void {
    const result = this.leases().acquire(sessionId, this.leaseOwnerId);
    if (!result.ok) {
      throw this.leaseConflictError(sessionId, result.heldBy.pid);
    }
    this.heldLeases.add(sessionId);
    this.startLeaseHeartbeat();
  }

  /** Refuses when another host holds a live lease on the session. */
  private assertNoForeignLease(sessionId: string): void {
    const holder = this.leases().foreignHolder(sessionId, this.leaseOwnerId);
    if (holder) {
      throw this.leaseConflictError(sessionId, holder.pid);
    }
  }

  private startLeaseHeartbeat(): void {
    if (this.leaseTimer) {
      return;
    }
    this.leaseTimer = setInterval(() => {
      for (const sessionId of [...this.heldLeases]) {
        if (!this.leases().refresh(sessionId, this.leaseOwnerId)) {
          // Lease lost (expired during a long stall and taken over):
          // stop claiming it; the next gated operation will refuse.
          this.heldLeases.delete(sessionId);
        }
      }
      this.reconcileLeases();
    }, SESSION_LEASE_HEARTBEAT_MS);
    this.leaseTimer.unref?.();
  }

  /**
   * Releases leases for sessions the sidebar no longer displays and no
   * turn is running on (session switched, load rolled back), and picks
   * up leases for newly displayed sessions. Runs after gated operations
   * and on every heartbeat.
   */
  private reconcileLeases(): void {
    const desired = new Set<string>();
    const current = sessionOwnership.currentSessionOf();
    if (current) {
      desired.add(current);
    }
    for (const sessionId of this.engineTurns.keys()) {
      desired.add(sessionId);
    }
    for (const sessionId of [...this.heldLeases]) {
      if (!desired.has(sessionId)) {
        this.leases().release(sessionId, this.leaseOwnerId);
        this.heldLeases.delete(sessionId);
      }
    }
    for (const sessionId of desired) {
      if (!this.heldLeases.has(sessionId)) {
        const result = this.leases().acquire(sessionId, this.leaseOwnerId);
        if (result.ok) {
          this.heldLeases.add(sessionId);
          this.startLeaseHeartbeat();
        }
      }
    }
    if (this.heldLeases.size === 0 && this.leaseTimer) {
      clearInterval(this.leaseTimer);
      this.leaseTimer = undefined;
    }
  }

  /**
   * Applies a deferred/stale GUI save's metadata onto the current
   * on-disk session without touching its history.
   */
  private applySaveMetadata(sessionId: string, incoming: Session): void {
    if (!fs.existsSync(getSessionFilePath(sessionId))) {
      return; // Deleted meanwhile; do not resurrect it.
    }
    const current = historyManager.load(sessionId);
    if (incoming.title) {
      current.title = incoming.title;
    }
    if (incoming.mode !== undefined) {
      current.mode = incoming.mode;
    }
    if (incoming.chatModelTitle !== undefined) {
      current.chatModelTitle = incoming.chatModelTitle;
    }
    historyManager.save(current);
  }

  /**
   * Saves a turn's authoritative history and settles deferred/stale GUI
   * saves for the session. Shared by the native and external ACP paths.
   */
  private finalizeTurnSave(session: Session): void {
    historyManager.save(session);
    this.finalizedTurns.set(session.sessionId, {
      history: session.history,
      at: Date.now(),
    });
    if (this.finalizedTurns.size > 50) {
      const oldest = [...this.finalizedTurns.entries()].sort(
        (a, b) => a[1].at - b[1].at,
      )[0];
      if (oldest) {
        this.finalizedTurns.delete(oldest[0]);
      }
    }
    const deferred = this.deferredSaves.get(session.sessionId);
    if (deferred) {
      this.deferredSaves.delete(session.sessionId);
      this.applySaveMetadata(session.sessionId, deferred);
    }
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

  /**
   * Resolve a chat model as the engine host describes it. A session-scoped
   * operation prefers the model the session ran on when it is still
   * configured; otherwise the currently selected chat model answers.
   */
  private persistedAcpSessionId(sessionId: string): string | undefined {
    try {
      return historyManager.load(sessionId).acpSessionId;
    } catch {
      return undefined;
    }
  }

  private async loadChatModel(
    preferredTitle?: string | null,
    missingMessage = "No chat model is selected.",
  ): Promise<ModelDescription> {
    const configHandler = await this.configHandlerPromise;
    const { config } = await configHandler.loadConfig();
    const llm = preferredTitle
      ? selectSessionModel<ILLM>(
          config?.modelsByRole.chat ?? [],
          preferredTitle,
          config?.selectedModelByRole.chat ?? undefined,
        )
      : config?.selectedModelByRole.chat;
    if (!llm) {
      throw new Error(missingMessage);
    }
    return {
      title: llm.title ?? llm.model,
      provider: llm.providerName,
      underlyingProviderName: llm.underlyingProviderName,
      model: llm.model,
      apiKey: llm.apiKey,
      apiBase: llm.apiBase,
      roles: llm.roles,
      contextLength: llm.knownContextLength,
      completionOptions: llm.completionOptions,
      requestOptions: llm.requestOptions,
      baseAgentSystemMessage: llm.baseAgentSystemMessage,
      basePlanSystemMessage: llm.basePlanSystemMessage,
      baseChatSystemMessage: llm.baseChatSystemMessage,
    };
  }

  /**
   * The advisor section of the unified settings for the workspace. Read per
   * turn so a settings edit reaches the next turn without a reload.
   */
  private loadAdvisorSettings(): AdvisorSettings | undefined {
    try {
      return new SettingsService({
        globalDir: globalDir(),
        cwd: vscode.workspace.workspaceFolders?.[0]?.uri.fsPath,
      }).load().settings.advisor;
    } catch {
      return undefined;
    }
  }

  /**
   * Every configured model with its declared roles, for role-scoped tools
   * such as the Advisor reviewer.
   */
  private async loadConfiguredModels(): Promise<ModelDescription[]> {
    const configHandler = await this.configHandlerPromise;
    const { config } = await configHandler.loadConfig();
    if (!config) return [];
    return configuredModelDescriptions(config.modelsByRole);
  }

  /** Manual compaction through the shared engine, with host events. */
  private runEngineCompaction(options: {
    session: Session;
    model: ModelDescription;
    index?: number;
    instructions?: string;
    abortController: AbortController;
  }): Promise<VsCodeManualCompactionResult> {
    return compactVsCodeEngineHistory({
      session: options.session,
      model: options.model,
      mode: "default",
      agentMode: "agent",
      index: options.index,
      instructions: options.instructions,
      abortController: options.abortController,
      workspaceRoot: vscode.workspace.workspaceFolders?.[0]?.uri.fsPath,
      emit: (event) => {
        this.webviewProtocol.send("agent/event", event);
      },
    });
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
    const acpConfig = () => vscode.workspace.getConfiguration("tnt.acp");
    this.acpKernels = new KernelRegistry({
      // Machine scope already makes VS Code ignore workspace values for
      // these settings; reading only the global value is defense in
      // depth so a workspace .vscode/settings.json can never inject a
      // kernel command even if the scope declaration regresses.
      getUserKernels: () =>
        acpConfig().inspect<UserKernelConfig[]>("kernels")?.globalValue ?? [],
      getDisabledKernelIds: () =>
        acpConfig().inspect<string[]>("disabledKernels")?.globalValue ?? [],
      getDiscoverExternal: () =>
        acpConfig().inspect<boolean>("discoverExternal")?.globalValue ?? true,
      saveUserKernels: async (kernels) => {
        await acpConfig().update(
          "kernels",
          kernels,
          vscode.ConfigurationTarget.Global,
        );
      },
      saveDisabledKernelIds: async (ids) => {
        await acpConfig().update(
          "disabledKernels",
          ids,
          vscode.ConfigurationTarget.Global,
        );
      },
    });
    this.acpHost = new AcpHost({
      kernels: this.acpKernels,
      workspaceRoot: () => vscode.workspace.workspaceFolders?.[0]?.uri.fsPath,
      sendKernelStateChanged: (payload) => {
        this.webviewProtocol.send("acp/kernelStateChanged", payload);
      },
      onEditEvent: (sessionId, edit) => {
        this.liveEditFor(sessionId).onEditEvent(edit);
      },
      prepareBundledAgent: () => {
        const bundled = prepareBundledAgent({
          extensionPath: getExtensionUri().fsPath,
          storageDir: context.globalStorageUri.fsPath,
          extensionVersion:
            String(context.extension.packageJSON.version ?? "") || "0.0.0",
        });
        const pinnedVersion =
          vscode.workspace
            .getConfiguration("tnt.acp")
            .inspect<string>("kernelVersion")?.globalValue || undefined;
        return (
          selectKernelLaunch({
            globalDir: globalDir(),
            bundled,
            pinnedVersion,
          })?.launch ?? bundled
        );
      },
      onSessionOpened: (sessionId, _kernelId, acpSessionId) => {
        try {
          const session = historyManager.load(sessionId);
          if (session.acpSessionId !== acpSessionId) {
            session.acpSessionId = acpSessionId;
            historyManager.save(session);
          }
        } catch {
          // A session not saved yet gets the id stamped when the turn saves.
        }
      },
      onKernelLocked: (sessionId, kernelId) => {
        // Persist the lock on the session record so a reload/restart
        // rebinds this kernel instead of silently using native.
        try {
          const session = historyManager.load(sessionId);
          if (session.acpKernelId !== kernelId) {
            session.acpKernelId = kernelId;
            historyManager.save(session);
          }
        } catch {
          // The runTurn handler also stamps acpKernelId when it saves
          // the turn's history; a failure here must not break the turn.
        }
      },
    });
    context.subscriptions.push({
      dispose: () => this.acpHost.disposeAll(),
    });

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

    this.onWebview("plugins/list", () =>
      listInstalledPlugins(vscode.workspace.workspaceFolders?.[0]?.uri.fsPath),
    );

    // Plugin/MCP management against the shared CLI files. After a
    // mutating action the config reloads so contributions (commands,
    // skills, MCP servers) refresh in the pane without a window reload.
    const reloadAfterManage = async (mutated: boolean) => {
      if (!mutated) {
        return;
      }
      const configHandler = await this.configHandlerPromise;
      await configHandler.reloadConfig("Plugin/MCP management change");
    };
    this.onWebview("plugins/manage", async (msg) => {
      const manager = PluginManager.create(
        vscode.workspace.workspaceFolders?.[0]?.uri.fsPath,
      );
      const result = await manager.manage(msg.data);
      await reloadAfterManage(
        result.status === "ok" &&
          msg.data.action !== "search" &&
          msg.data.action !== "previewInstall",
      );
      return result;
    });
    this.onWebview("mcp/manage", async (msg) => {
      const manager = McpManager.create(
        vscode.workspace.workspaceFolders?.[0]?.uri.fsPath,
      );
      const result = await manager.manage(msg.data);
      await reloadAfterManage(
        result.status === "ok" &&
          msg.data.action !== "list" &&
          msg.data.action !== "search" &&
          msg.data.action !== "previewInstall",
      );
      return result;
    });

    this.onWebview("acp/listKernels", () => ({
      kernels: this.acpKernels.list(),
    }));

    this.onWebview("acp/openSession", (msg) =>
      this.acpHost.openSession(msg.data.sessionId, msg.data.kernelId, {
        locked: msg.data.locked,
        acpSessionId: this.persistedAcpSessionId(msg.data.sessionId),
      }),
    );

    this.onWebview("acp/setConfigOption", (msg) =>
      this.acpHost.setConfigOption(
        msg.data.sessionId,
        msg.data.configId,
        msg.data.value,
      ),
    );

    this.onWebview("acp/setMode", (msg) =>
      this.acpHost.setMode(msg.data.sessionId, msg.data.modeId),
    );

    this.onWebview("acp/closeSession", (msg) =>
      this.acpHost.closeSession(msg.data.sessionId),
    );

    this.onWebview("acp/manageKernel", async (msg) => ({
      kernels: await this.acpKernels.manage(msg.data),
    }));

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

    // Unified settings channel (settings/get|update|reportLocalStorage +
    // settings/changed push), host-handled like plugins/list.
    registerSettingsHost({
      context,
      onWebview: (messageType, handler) => this.onWebview(messageType, handler),
      send: (messageType, data) =>
        this.webviewProtocol.broadcast(messageType, data),
      // A model added/changed in settings must reach the picker and the
      // next turn without a window reload.
      onModelsChanged: () => {
        // The handler broadcast and the file watcher both report one
        // edit; coalesce them, but queue one more reload if another
        // edit lands mid-reload so the picker never goes stale.
        if (this.settingsModelsReloadPending) {
          this.settingsModelsReloadQueued = true;
          return;
        }
        this.settingsModelsReloadPending = true;
        const run = (): void => {
          void this.configHandlerPromise
            .then((configHandler) =>
              configHandler.reloadConfig("Settings models changed"),
            )
            .finally(() => {
              if (this.settingsModelsReloadQueued) {
                this.settingsModelsReloadQueued = false;
                run();
              } else {
                this.settingsModelsReloadPending = false;
              }
            });
        };
        run();
      },
    });

    this.onWebview("settings/openEditor", async (msg) => {
      await vscode.commands.executeCommand("tnt.openConfigPage", msg.data?.tab);
    });

    const agentPanelWorkspacePaths = () =>
      vscode.workspace.workspaceFolders?.map((folder) => folder.uri.fsPath) ??
      [];
    const agentPanelMachine = (): {
      kind: "local" | "remote";
      remoteName?: string;
    } => ({
      kind: vscode.env.remoteName ? "remote" : "local",
      remoteName: vscode.env.remoteName ?? undefined,
    });
    this.onWebview("agentPanel/context", async () =>
      readAgentPanelContext(
        agentPanelWorkspacePaths(),
        undefined,
        agentPanelMachine(),
      ),
    );
    this.onWebview("agentPanel/branches", async () =>
      readAgentPanelBranches(agentPanelWorkspacePaths()[0] ?? ""),
    );
    this.onWebview("agentPanel/checkoutBranch", async (msg) =>
      checkoutAgentPanelBranch(
        agentPanelWorkspacePaths()[0] ?? "",
        msg.data.name,
      ),
    );
    this.onWebview("agentPanel/createBranch", async (msg) =>
      createAgentPanelBranch(
        agentPanelWorkspacePaths()[0] ?? "",
        msg.data.name,
      ),
    );
    this.onWebview("agentPanel/selectMachine", async (msg) => {
      const id = msg.data.id;
      try {
        if (id === "connect") {
          await vscode.commands.executeCommand(
            "workbench.action.remote.showMenu",
          );
        } else if (id === "local" && vscode.env.remoteName) {
          await vscode.commands.executeCommand("workbench.action.remote.close");
        }
        return { ok: true };
      } catch (error) {
        return {
          ok: false,
          error: error instanceof Error ? error.message : String(error),
        };
      }
    });

    this.onWebview("scheduled/openEditor", async () => {
      await vscode.commands.executeCommand("tnt.openScheduledTasks");
    });

    const composerDeps = async (): Promise<ComposerSideCallDeps> => {
      const configHandler = await this.configHandlerPromise;
      const { config } = await configHandler.loadConfig();
      const selected = config?.selectedModelByRole;
      return {
        selectedModelByRole: {
          chat: selected?.chat ?? undefined,
          autocomplete: selected?.autocomplete ?? undefined,
          summarize: selected?.summarize ?? undefined,
          apply: selected?.apply ?? undefined,
          edit: selected?.edit ?? undefined,
        },
      };
    };

    this.onWebview("composer/transcribe", async (msg) =>
      transcribeSegment(
        await composerDeps(),
        msg.data.audioBase64,
        msg.data.mimeType,
      ),
    );

    // The webview's streamRequest posts "abort" with the stream's
    // message id when its AbortSignal fires. Core handles that for core
    // streams; composer side calls run here in the extension host, so
    // they need their own registry or Cancel never reached the model
    // call (it ran to the 60s timeout while billing tokens).
    // Capture the registry in a local: the streaming handlers below must
    // be `async function*` (there is no arrow-generator syntax), and the
    // webview protocol invokes handlers as bare functions, so `this`
    // inside them is undefined — `this.composerAborts` in their finally
    // threw a TypeError on every polish/optimize, discarding the result
    // and leaking the registry entry. Closures over this local are
    // immune to how the handler is invoked.
    const composerAborts = this.composerAborts;

    this.onWebview("abort", (msg) => {
      composerAborts.get(msg.messageId)?.abort();
    });

    const composerSignal = (
      messageId: string,
    ): { signal: AbortSignal; release: () => void } => {
      const controller = new AbortController();
      composerAborts.set(messageId, controller);
      return {
        signal: AbortSignal.any([
          controller.signal,
          AbortSignal.timeout(60_000),
        ]),
        // Only remove our own entry: if the id was somehow reused, the
        // newer call's controller must stay abortable.
        release: () => {
          if (composerAborts.get(messageId) === controller) {
            composerAborts.delete(messageId);
          }
        },
      };
    };

    this.onWebview("composer/polishVoice", async function* (msg) {
      const { signal, release } = composerSignal(msg.messageId);
      try {
        yield* polishVoiceText(await composerDeps(), msg.data.text, signal);
      } finally {
        release();
      }
    });

    this.onWebview("composer/optimizePrompt", async function* (msg) {
      const { signal, release } = composerSignal(msg.messageId);
      try {
        yield* optimizePromptText(
          await composerDeps(),
          msg.data.text,
          msg.data.mode,
          signal,
        );
      } finally {
        release();
      }
    });

    this.onWebview("composer/suggestNext", async (msg) =>
      suggestNextStep(
        await composerDeps(),
        msg.data.lastUserText,
        msg.data.lastAssistantText,
      ),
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
            models: (config.modelsByRole.chat ?? []).map((model) => ({
              title: model.title ?? model.model,
              model: model.model,
              provider: model.providerName,
            })),
            mcpServers: (config.mcpServerStatuses ?? []).map((server) => ({
              name: server.name,
              status: server.status,
            })),
          };
        },
        workspaceRoot: vscode.workspace.workspaceFolders?.[0]?.uri.fsPath,
        openFile: async (filePath) => {
          const document = await vscode.workspace.openTextDocument(
            vscode.Uri.file(filePath),
          );
          await vscode.window.showTextDocument(document, { preview: false });
        },
        toolNames: VSCODE_ENGINE_TOOLS.map((tool) => tool.name),
        uiLanguage: vscode.env.language,
        hostVersion: vscode.version,
        // Metadata index only: loading up to 200 full transcripts here
        // blocked the host on every /resume, /sessions and /subagents.
        // parentSessionId/subagentType are mirrored into the index on
        // save; entries written before that mirroring simply have no
        // parent link until the session is next saved.
        listSessions: () =>
          historyManager.list({ limit: 200 }).map((meta) => ({
            sessionId: meta.sessionId,
            title: meta.title,
            dateCreated: meta.dateCreated,
            parentSessionId: meta.parentSessionId,
            subagentType: meta.subagentType,
          })),
        listPlugins: () =>
          listInstalledPlugins(
            vscode.workspace.workspaceFolders?.[0]?.uri.fsPath,
          ),
        management: createManagementService({
          cwd:
            vscode.workspace.workspaceFolders?.[0]?.uri.fsPath ?? process.cwd(),
          listSkills: async () => {
            const view = await listMarkdownSkills(this.ide);
            return view.skills.map((skill) => ({
              name: skill.name,
              description: skill.description,
              scope: skill.scope,
              path: skill.uri.startsWith("file:")
                ? vscode.Uri.parse(skill.uri).fsPath
                : skill.uri,
            }));
          },
        }),
        listJobs: () =>
          [...this.engineTurns.keys()].map((sessionId) => ({
            id: sessionId,
            label: "Agent turn",
            status: "running",
          })),
        isTurnRunning: (sessionId) => this.sessionWork.isTurnRunning(sessionId),
        isCompacting: (sessionId) => this.sessionWork.isCompacting(sessionId),
        compactSession: async (session, instructions) => {
          // Acquire both gates synchronously, before the first await, and
          // refuse rather than queue: sessionWork counts turns that are
          // still loading config, and engineTurns lets a stop reach the
          // pending compaction.
          const releaseCompaction = this.sessionWork.tryAcquireCompaction(
            session.sessionId,
          );
          if (!releaseCompaction) {
            throw new Error(
              this.sessionWork.isCompacting(session.sessionId)
                ? "A compaction is already in progress for this session."
                : "Cannot compact while a turn is running for this session.",
            );
          }
          const claim = this.engineTurns.begin(session.sessionId);
          if (!claim) {
            releaseCompaction();
            throw new Error(
              "A turn is already running for this session; stop it before compacting.",
            );
          }
          const abortController = new AbortController();
          try {
            // Compact with the session's own model when it is still
            // configured, not whatever is selected right now.
            const model = await this.loadChatModel(
              session.chatModelTitle,
              "No chat model is selected, so there is nothing to compact with.",
            );
            if (claim.interruptRequested) {
              throw new Error("Compaction was stopped before it started.");
            }
            claim.attach({ kind: "compaction" }, () => abortController.abort());
            const result = await this.runEngineCompaction({
              session,
              model,
              // `/compact <instructions>` really reaches the summarizer
              // prompt; it used to be accepted and silently dropped.
              instructions,
              abortController,
            });
            if (abortController.signal.aborted) {
              throw new Error("Compaction was stopped.");
            }
            session.history = result.history;
            historyManager.save(session);
            return {
              historyLength: result.history.length,
              ...(result.abandoned ? { abandoned: true } : {}),
            };
          } finally {
            this.engineTurns.finish(claim);
            releaseCompaction();
          }
        },
        exportSession: async (session, format) => {
          const safeTitle =
            (session.title || "tnt-session")
              .replace(/[^\w\- ]+/g, "")
              .trim()
              .replace(/\s+/g, "-")
              .slice(0, 60) || "tnt-session";
          const uri = await vscode.window.showSaveDialog({
            defaultUri: vscode.Uri.file(
              `${safeTitle}.${format === "json" ? "json" : "md"}`,
            ),
            filters:
              format === "json"
                ? { "Session JSON": ["json"] }
                : { Markdown: ["md"] },
          });
          if (!uri) {
            return { cancelled: true as const };
          }
          const content =
            format === "json"
              ? JSON.stringify(
                  {
                    version: 1,
                    exportedAt: new Date().toISOString(),
                    session,
                  },
                  undefined,
                  2,
                )
              : sessionToMarkdown(session);
          await vscode.workspace.fs.writeFile(
            uri,
            Buffer.from(content, "utf8"),
          );
          return { path: uri.fsPath };
        },
      };
      return executeHostCommand(msg.data, deps);
    });

    this.onWebview("agent/runTurn", async (msg) => {
      const sessionId = msg.data.sessionId;
      // A turn runs on the displayed session, so record it as current
      // (this is what protects a fresh session that was never
      // history/load-ed).
      // Register before the first await: a stop pressed while config loads
      // must find this pending turn, /compact must see this turn while the
      // engine is still loading, and a second turn must not overwrite the
      // running one's handle. Released in the finally below, after the turn
      // history has been saved.
      const releaseTurn = this.sessionWork.tryAcquireTurn(sessionId);
      if (!releaseTurn) {
        throw new Error(
          "Compaction is in progress for this session. Wait for it to finish, then send your message again.",
        );
      }
      const claim = this.engineTurns.begin(sessionId);
      if (!claim) {
        releaseTurn();
        throw new Error(
          "A turn is already running for this session; stop it before starting another.",
        );
      }
      try {
        this.ensureLease(sessionId);
        sessionOwnership.noteDisplayed(sessionId);
        // Every chat turn runs on an ACP agent: the session's persisted
        // external kernel, or the bundled TNT kernel for a new session. A
        // failed bind is an explicit error, never a silent in-process fallback.
        let persistedKernelId: string | undefined;
        let persistedAcpSessionId: string | undefined;
        try {
          const persisted = historyManager.load(sessionId);
          persistedKernelId = persisted.acpKernelId;
          persistedAcpSessionId = persisted.acpSessionId;
        } catch {
          persistedKernelId = undefined;
        }
        if (!this.acpHost.hasExternalBinding(sessionId)) {
          await this.acpHost.openSession(
            sessionId,
            persistedKernelId ?? NATIVE_KERNEL_ID,
            {
              locked: Boolean(persistedKernelId),
              acpSessionId: persistedAcpSessionId,
            },
          );
        }
        if (this.acpHost.hasExternalBinding(sessionId)) {
          let externalSession: Session;
          try {
            externalSession = historyManager.load(sessionId);
          } catch {
            externalSession = {
              sessionId,
              title: "TNT",
              workspaceDirectory:
                vscode.workspace.workspaceFolders?.[0]?.uri.fsPath ?? "",
              history: [],
            };
          }
          if (claim.interruptRequested) {
            // Stopped while the persisted kernel was rebinding or before
            // the external prompt started: no prompt is sent.
            externalSession.history = msg.data.history;
            externalSession.mode = msg.data.agentMode as Session["mode"];
            this.finalizeTurnSave(externalSession);
            const turnId = `turn-interrupted-${Date.now()}`;
            this.webviewProtocol.send("agent/event", {
              type: "turn.interrupted",
              reason: "user_abort",
              sessionId: externalSession.sessionId,
              turnId,
              seq: 1,
              timestamp: Date.now(),
            });
            return { turnId, history: externalSession.history };
          }
          let result: { turnId: string; history: Session["history"] };
          try {
            result = await this.acpHost.runExternalTurn(
              sessionId,
              msg.data.history,
              (event) => {
                this.liveEditFor(sessionId).onEngineEvent(event);
                this.webviewProtocol.send("agent/event", event);
              },
              {
                ...(msg.data.mode ? { mode: msg.data.mode } : {}),
                ...(msg.data.agentMode === "plan" ? { mode: "plan" } : {}),
                ...(msg.data.modelTitle
                  ? { modelTitle: msg.data.modelTitle }
                  : {}),
              },
            );
          } finally {
            await this.finishLiveEditSession(sessionId);
          }
          externalSession.history = result.history;
          externalSession.acpKernelId =
            this.acpHost.bindingKernelId(sessionId) ??
            externalSession.acpKernelId;
          externalSession.acpSessionId =
            this.acpHost.bindingAcpSessionId(sessionId) ??
            externalSession.acpSessionId;
          externalSession.chatModelTitle =
            this.acpHost.bindingDisplayName(sessionId) ??
            externalSession.chatModelTitle;
          externalSession.mode = msg.data.agentMode as Session["mode"];
          this.finalizeTurnSave(externalSession);
          return { turnId: result.turnId, history: result.history };
        }
        throw new Error(
          `No ACP agent is bound to session ${sessionId}; reopen the session and try again.`,
        );
      } finally {
        this.engineTurns.finish(claim);
        releaseTurn();
        this.reconcileLeases();
      }
    });

    this.onWebview("agent/interruptTurn", (msg) => {
      const sessionId = msg.data.sessionId;
      // Settle a pending AskQuestion and pending approvals first, or the
      // interrupted turn stays parked on a card nobody will answer.
      const turn = this.engineTurns.operationFor(sessionId);
      if (turn && !("kind" in turn)) {
        turn.quiz.cancelAll(
          "AskQuestion was cancelled because the turn was interrupted.",
        );
        turn.permissionManager.cancelAll("aborted");
      }
      // Background runs are session-owned and outlive turns; an explicit
      // stop ends this session's runs whenever they were dispatched.
      stopAllBackgroundSubagents(sessionId);
      // External ACP turns live in the ACP host rather than the engine
      // registry; let it cancel the active prompt.
      if (this.acpHost.interrupt(sessionId)) {
        return;
      }
      // Pending entries record the intent; running turns interrupt now;
      // repeat stops keep firing. An unknown session is a no-op.
      this.engineTurns.interrupt(sessionId);
    });

    this.onWebview("agent/questionResponse", (msg) => {
      const turn = this.engineTurns.operationFor(msg.data.sessionId);
      if (!turn || "kind" in turn) return;
      if (msg.data.cancelled) {
        turn.quiz.cancel(msg.data.requestId);
      } else {
        turn.quiz.answer(
          msg.data.requestId,
          msg.data.answer ?? "",
          msg.data.isCustomAnswer ?? false,
          msg.data.answers,
        );
      }
    });

    // Mode switches are live: the session engine re-resolves its table
    // immediately, so a mid-turn switch judges later tool calls under
    // the new mode (and resets the auto denial streak).
    this.onWebview("permissions/setMode", (msg) => {
      if (!isPermissionMode(msg.data.mode)) return;
      const sessionId = msg.data.sessionId;
      if (sessionId && this.acpHost.hasExternalBinding(sessionId)) {
        void this.acpHost.setMode(sessionId, msg.data.mode).catch(() => {
          // External agents without mode support keep their own default.
        });
      }
      const target = sessionId
        ? this.permissionEngines.get(sessionId)
        : this.permissionEngines.size === 1
          ? [...this.permissionEngines.values()][0]
          : undefined;
      // Never broadcast a mode change across sessions: switching one
      // session to bypass/auto must not widen another open session.
      target?.switchMode(msg.data.mode);
    });

    this.onWebview("agent/permissionResponse", (msg) => {
      if (
        this.acpHost.resolvePermission(
          msg.data.sessionId,
          msg.data.requestId,
          msg.data.approved,
          msg.data.remember,
        )
      ) {
        return;
      }
      const turn = this.engineTurns.operationFor(msg.data.sessionId);
      if (!turn || "kind" in turn) return;
      const data = msg.data as typeof msg.data & {
        decision?: "once" | "session" | "always" | "deny" | "denyStop";
      };
      const decision =
        data.decision ??
        (msg.data.approved ? (msg.data.remember ? "session" : "once") : "deny");
      turn.permissionManager.answerRequest(msg.data.requestId, decision);
    });

    const meetingHost = new MeetingHostService({
      workspaceRoot: () => vscode.workspace.workspaceFolders?.[0]?.uri.fsPath,
      kernelSetting: () =>
        vscode.workspace.getConfiguration("tnt").get("acp.kernels"),
      getDiscoverExternal: () =>
        vscode.workspace
          .getConfiguration("tnt.acp")
          .inspect<boolean>("discoverExternal")?.globalValue ?? true,
      discoverExternal: () => discoverExternalAcpBackends(),
      nativeRunner: createNativeMeetingRunner({
        workspaceRoot: () => vscode.workspace.workspaceFolders?.[0]?.uri.fsPath,
        configuredModels: () => this.loadConfiguredModels(),
        advisorSettings: () => this.loadAdvisorSettings(),
        getModel: async () => {
          const configHandler = await this.configHandlerPromise;
          const { config } = await configHandler.loadConfig();
          const llm = config?.selectedModelByRole.chat;
          if (!llm) return undefined;
          return {
            title: llm.title ?? llm.model,
            provider: llm.providerName,
            underlyingProviderName: llm.underlyingProviderName,
            model: llm.model,
            apiKey: llm.apiKey,
            apiBase: llm.apiBase,
            roles: llm.roles,
            contextLength: llm.contextLength,
            completionOptions: llm.completionOptions,
            requestOptions: llm.requestOptions,
            baseAgentSystemMessage: llm.baseAgentSystemMessage,
            basePlanSystemMessage: llm.basePlanSystemMessage,
            baseChatSystemMessage: llm.baseChatSystemMessage,
          } as ModelDescription;
        },
      }),
      emit: (event) => {
        this.webviewProtocol.send("meeting/event", event);
      },
    });
    this.onWebview("meeting/getState", () => meetingHost.state());
    this.onWebview("meeting/create", (msg) => meetingHost.create(msg.data));
    this.onWebview("meeting/say", (msg) => meetingHost.say(msg.data.text));
    this.onWebview("meeting/review", () => meetingHost.review());
    this.onWebview("meeting/summarize", () => meetingHost.summarize());
    this.onWebview("meeting/stop", (msg) =>
      meetingHost.stop(msg.data.memberId),
    );
    this.onWebview("meeting/permission", (msg) =>
      meetingHost.answerPermission(msg.data.requestId, msg.data.optionId),
    );
    this.onWebview("meeting/mergePlan", (msg) =>
      meetingHost.mergePlan(msg.data.memberId),
    );
    this.onWebview("meeting/mergeApply", (msg) =>
      meetingHost.mergeApply(msg.data.memberId, msg.data.confirmed),
    );
    this.onWebview("meeting/processLog", (msg) =>
      meetingHost.processLog(msg.data.memberId),
    );

    // Manual compaction runs on the shared engine - the same summarizer
    // and checkpoint as automatic compaction - instead of the legacy core
    // path, which read a possibly-unsaved session and swallowed failures.
    // It claims the session like a turn, so it cannot rewrite history a
    // running turn is reading, and a stop aborts the summary call.
    this.onWebview("conversation/compact", async (msg) => {
      // Compact rewrites the session file on disk, so it runs on the
      // displayed session like save/runTurn.
      this.ensureLease(msg.data.sessionId);
      sessionOwnership.noteDisplayed(msg.data.sessionId);
      const releaseCompaction = this.sessionWork.tryAcquireCompaction(
        msg.data.sessionId,
      );
      if (!releaseCompaction) {
        throw new Error(
          this.sessionWork.isCompacting(msg.data.sessionId)
            ? "A compaction is already in progress for this session."
            : "Cannot compact while a turn is running for this session; stop it first.",
        );
      }
      const claim = this.engineTurns.begin(msg.data.sessionId);
      if (!claim) {
        releaseCompaction();
        throw new Error(
          "Cannot compact while a turn is running for this session; stop it first.",
        );
      }
      const abortController = new AbortController();
      try {
        // Unlike a turn, compaction has no history in the request: the
        // persisted session is the input, and a missing one is an error
        // the caller must see, not a silent success.
        const session = historyManager.load(msg.data.sessionId);
        const model = await this.loadChatModel(session.chatModelTitle);
        if (claim.interruptRequested) {
          throw new Error("Compaction was stopped before it started.");
        }
        claim.attach({ kind: "compaction" }, () => abortController.abort());
        const result = await this.runEngineCompaction({
          session,
          model,
          index: msg.data.index,
          abortController,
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
        releaseCompaction();
        this.reconcileLeases();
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

    // Attachment host protocol (core/protocol/ideWebview.ts). Errors throw
    // and surface in the webview as toasts / placeholder degradation.
    // Hash-less path refs may only read inside the store or a workspace
    // folder; registering the folders (refreshed per request, so folder
    // changes apply) also stops the store falling back to this process's
    // cwd, which is not the user's workspace.
    const registerAttachmentRoots = () =>
      setAttachmentWorkspaceRoots(
        (vscode.workspace.workspaceFolders ?? []).map(
          (folder) => folder.uri.fsPath,
        ),
      );
    registerAttachmentRoots();
    const attachmentStore = {
      attachmentRefForPath: (filePath: string) => {
        registerAttachmentRoots();
        return attachmentRefForPath(filePath);
      },
      readAttachment: (ref: Parameters<typeof readAttachment>[0]) => {
        registerAttachmentRoots();
        return readAttachment(ref);
      },
    };
    const attachmentRoots = () => {
      const roots = vscode.workspace.workspaceFolders?.map(
        (folder) => folder.uri.fsPath,
      );
      return roots && roots.length > 0 ? roots : undefined;
    };
    this.webviewProtocol.on(
      "attachments/referencePath",
      async (msg: Message<{ path: string }>) =>
        referenceAttachmentPath(msg.data, attachmentStore, attachmentRoots()),
    );
    this.webviewProtocol.on(
      "attachments/read",
      async (msg: Message<{ ref?: string; path?: string; mime?: string }>) =>
        readAttachmentDataUrl(msg.data, attachmentStore, attachmentRoots()),
    );

    /** PASS THROUGH FROM WEBVIEW TO CORE AND BACK **/
    WEBVIEW_TO_CORE_PASS_THROUGH.filter(
      (messageType) => messageType !== "conversation/compact",
    ).forEach((messageType) => {
      this.onWebview(messageType, async (msg) => {
        // The on-disk lease refuses sessions another window's host is
        // displaying or writing; the in-host registry tracks which
        // session the sidebar displays for lease reconciliation and the
        // stale-save guard.
        let rollbackLoad: (() => void) | undefined;
        if (messageType === "history/load") {
          const data = msg.data as { id?: string; purpose?: string };
          // Fetch-purpose loads (rename/export read a session without
          // opening it) must not claim "current".
          if (data?.id && data.purpose !== "fetch") {
            this.ensureLease(data.id);
            rollbackLoad = sessionOwnership.beginLoad(data.id).rollback;
          }
        } else if (messageType === "history/save") {
          const incoming = msg.data as Session;
          const sessionId = incoming?.sessionId;
          if (sessionId) {
            this.assertNoForeignLease(sessionId);
            if (this.engineTurns.has(sessionId)) {
              // A turn is running and the host will save the
              // authoritative history at its end. This GUI copy was
              // captured before that (switching away mid-stream,
              // title generation in between); forwarding it now or
              // letting it land after would roll the session back.
              // Defer it to a metadata-only apply after the turn.
              this.deferredSaves.set(sessionId, incoming);
              return undefined;
            }
            const finalized = this.finalizedTurns.get(sessionId);
            if (
              finalized &&
              sessionOwnership.currentSessionOf() !== sessionId &&
              isStaleHistoryPrefix(incoming.history, finalized.history)
            ) {
              // The same stale background save, landing after the
              // turn ended. Only its metadata (generated title etc.)
              // is still wanted; its history is not.
              this.applySaveMetadata(sessionId, incoming);
              return undefined;
            }
            // Hold the lease across the save itself (released by
            // reconcile when the sidebar no longer displays the
            // session, e.g. a rename-save of another session).
            this.ensureLease(sessionId);
          }
        } else if (messageType === "history/delete") {
          const sessionId = (msg.data as { id?: string })?.id;
          if (sessionId) {
            this.assertNoForeignLease(sessionId);
          }
        } else if (messageType === "history/clear") {
          const foreign = this.leases().listLive(this.leaseOwnerId);
          if (foreign.length > 0) {
            throw this.leaseConflictError(foreign[0].sessionId, foreign[0].pid);
          }
        }
        let result;
        try {
          result = await this.inProcessMessenger.externalRequest(
            messageType,
            msg.data,
            msg.messageId,
          );
        } catch (error) {
          // A failed display load must not leave a ghost current
          // session behind.
          rollbackLoad?.();
          this.reconcileLeases();
          throw error;
        }
        if (messageType === "history/load" && result == null) {
          rollbackLoad?.();
        }
        if (messageType === "history/delete") {
          const sessionId = (msg.data as { id?: string })?.id;
          if (sessionId) {
            sessionOwnership.forget(sessionId);
            this.deferredSaves.delete(sessionId);
            this.finalizedTurns.delete(sessionId);
            this.leases().release(sessionId, this.leaseOwnerId);
            this.heldLeases.delete(sessionId);
            forgetSessionTeamState(sessionId);
          }
        }
        if (messageType === "history/clear") {
          for (const sessionId of [...this.heldLeases]) {
            this.leases().release(sessionId, this.leaseOwnerId);
          }
          // Every session this window kept state for is going away.
          const closed = new Set([
            ...this.heldLeases,
            ...this.deferredSaves.keys(),
            ...this.finalizedTurns.keys(),
          ]);
          for (const sessionId of closed) {
            forgetSessionTeamState(sessionId);
          }
          this.heldLeases.clear();
          this.deferredSaves.clear();
          this.finalizedTurns.clear();
        }
        this.reconcileLeases();
        return result;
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

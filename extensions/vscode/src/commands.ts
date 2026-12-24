/* eslint-disable @typescript-eslint/naming-convention */
import * as fs from "node:fs";

import { ContextMenuConfig, ILLM, ModelInstaller } from "core";
import { CompletionProvider } from "core/autocomplete/CompletionProvider";
import { ConfigHandler } from "core/config/ConfigHandler";
import { EXTENSION_NAME } from "core/util/constants";
import { Core } from "core/core";
import { walkDirAsync } from "core/indexing/walkDir";
import { isModelInstaller } from "core/llm";
import { NextEditLoggingService } from "core/nextEdit/NextEditLoggingService";
import { startLocalLemonade } from "core/util/lemonadeHelper";
import { startLocalOllama } from "core/util/ollamaHelper";
import {
  getConfigJsonPath,
  getConfigYamlPath,
  setConfigFilePermissions,
} from "core/util/paths";
import * as vscode from "vscode";
import * as YAML from "yaml";

import { convertJsonToYamlConfig } from "../../../packages/config-yaml/dist";

import {
  getAutocompleteStatusBarDescription,
  getAutocompleteStatusBarTitle,
  getNextEditMenuItems,
  getStatusBarStatus,
  getStatusBarStatusFromQuickPickItemLabel,
  handleNextEditToggle,
  isNextEditToggleLabel,
  quickPickStatusText,
  setupStatusBar,
  StatusBarStatus,
} from "./autocomplete/statusBar";
import { TntConsoleWebviewViewProvider } from "./TntConsoleWebviewViewProvider";
import { TntAgentWebviewViewProvider } from "./TntAgentWebviewViewProvider";
import { processDiff } from "./diff/processDiff";
import {
  createDiagnosticActionHost,
  sendDiagnosticsToTnt,
} from "./diagnostics/diagnosticTnt";
import { generateCommitMessage } from "./scm/generateCommitMessage";
import { VerticalDiffManager } from "./diff/vertical/manager";
import EditDecorationManager from "./quickEdit/EditDecorationManager";
import { addCurrentSelectionToEdit } from "./quickEdit/AddCurrentSelection";
import { QuickEdit, QuickEditShowParams } from "./quickEdit/QuickEditQuickPick";
import {
  addCodeToContextFromRange,
  addEntireFileToContext,
  addHighlightedCodeToContext,
} from "./util/addCode";
import { Battery } from "./util/battery";
import { getMetaKeyLabel } from "./util/util";
import { openEditorAndRevealRange } from "./util/vscode";
import { VsCodeIde } from "./VsCodeIde";
import {
  decideOpenAgentWindow,
  SerialQueue,
  sessionOwnership,
  setActiveSurface,
} from "./agentWindow/agentWindowState";

let fullScreenPanel: vscode.WebviewPanel | undefined;
let settingsPanel: vscode.WebviewPanel | undefined;

/**
 * Single-writer registry shared by the IDE sidebar and the Agent window
 * (singleton lives in agentWindowState so VsCodeMessenger can enforce it
 * on session writes). Re-exported for existing importers.
 */
export { sessionOwnership };

/** Serializes Agent-window open/toggle so concurrent commands cannot
 * both pass the panel-open check and create two panels. */
const agentWindowQueue = new SerialQueue();

function focusGUI() {
  // The held panel reference is authoritative across windows:
  // tabGroups only enumerates the current window, so a panel moved to
  // an auxiliary window would look closed and get duplicated.
  if (fullScreenPanel) {
    fullScreenPanel.reveal();
  } else {
    // focus sidebar
    vscode.commands.executeCommand("tnt.tntAgentView.focus");
    // vscode.commands.executeCommand("workbench.action.focusAuxiliaryBar");
  }
}

function hideGUI() {
  if (fullScreenPanel) {
    fullScreenPanel.dispose();
  } else {
    // focus sidebar
    vscode.commands.executeCommand("workbench.action.closeAuxiliaryBar");
    // vscode.commands.executeCommand("workbench.action.toggleAuxiliaryBar");
  }
}

function waitForSidebarReady(
  sidebar: TntAgentWebviewViewProvider,
  timeout: number,
  interval: number,
): Promise<boolean> {
  return new Promise((resolve) => {
    const startTime = Date.now();

    const checkReadyState = () => {
      if (sidebar.isReady) {
        resolve(true);
      } else if (Date.now() - startTime >= timeout) {
        resolve(false); // Timed out
      } else {
        setTimeout(checkReadyState, interval);
      }
    };

    checkReadyState();
  });
}

// Copy everything over from extension.ts
const getCommandsMap: (
  ide: VsCodeIde,
  extensionContext: vscode.ExtensionContext,
  sidebar: TntAgentWebviewViewProvider,
  consoleView: TntConsoleWebviewViewProvider,
  configHandler: ConfigHandler,
  verticalDiffManager: VerticalDiffManager,
  battery: Battery,
  quickEdit: QuickEdit,
  core: Core,
  editDecorationManager: EditDecorationManager,
) => { [command: string]: (...args: any) => any } = (
  ide,
  extensionContext,
  sidebar,
  consoleView,
  configHandler,
  verticalDiffManager,
  battery,
  quickEdit,
  core,
  editDecorationManager,
) => {
  /**
   * Streams an inline edit to the vertical diff manager.
   *
   * This function retrieves the configuration, determines the appropriate model title,
   * increments the FTC count, and then streams an edit to the
   * vertical diff manager.
   *
   * @param  promptName - The key for the prompt in the context menu configuration.
   * @param  fallbackPrompt - The prompt to use if the configured prompt is not available.
   * @param  [range] - Optional. The range to edit if provided.
   * @returns
   */
  async function streamInlineEdit(
    promptName: keyof ContextMenuConfig,
    fallbackPrompt: string,
    range?: vscode.Range,
  ) {
    const { config } = await configHandler.loadConfig();
    if (!config) {
      throw new Error("Config not loaded");
    }

    const llm =
      config.selectedModelByRole.edit ?? config.selectedModelByRole.chat;

    if (!llm) {
      throw new Error("No edit or chat model selected");
    }

    void sidebar.webviewProtocol.request("incrementFtc", undefined);

    await verticalDiffManager.streamEdit({
      input:
        config.experimental?.contextMenuPrompts?.[promptName] ?? fallbackPrompt,
      llm,
      range,
      rulesToInclude: config.rules,
      isApply: false,
    });
  }

  return {
    "tnt.acceptDiff": async (newFileUri?: string, streamId?: string) => {
      void processDiff(
        "accept",
        sidebar,
        ide,
        core,
        verticalDiffManager,
        newFileUri,
        streamId,
      );
    },

    "tnt.rejectDiff": async (newFileUri?: string, streamId?: string) => {
      void processDiff(
        "reject",
        sidebar,
        ide,
        core,
        verticalDiffManager,
        newFileUri,
        streamId,
      );
    },
    "tnt.acceptVerticalDiffBlock": (fileUri?: string, index?: number) => {
      verticalDiffManager.acceptRejectVerticalDiffBlock(true, fileUri, index);
    },
    "tnt.rejectVerticalDiffBlock": (fileUri?: string, index?: number) => {
      verticalDiffManager.acceptRejectVerticalDiffBlock(false, fileUri, index);
    },
    "tnt.quickFix": async (range: vscode.Range, diagnosticMessage: string) => {
      const prompt = `Please explain the cause of this error and how to solve it: ${diagnosticMessage}`;

      addCodeToContextFromRange(range, sidebar.webviewProtocol, prompt);

      vscode.commands.executeCommand("tnt.tntAgentView.focus");
    },
    "tnt.fixWithTnt": async (arg?: unknown) => {
      const sent = await sendDiagnosticsToTnt(
        "fix",
        arg,
        createDiagnosticActionHost(sidebar, focusGUI, () =>
          waitForSidebarReady(sidebar, 5000, 100),
        ),
      );
      if (!sent) {
        void vscode.window.showInformationMessage(
          "TNT: no diagnostic found at the current selection.",
        );
      }
    },
    "tnt.addToTnt": async (arg?: unknown) => {
      const sent = await sendDiagnosticsToTnt(
        "add",
        arg,
        createDiagnosticActionHost(sidebar, focusGUI, () =>
          waitForSidebarReady(sidebar, 5000, 100),
        ),
      );
      if (!sent) {
        void vscode.window.showInformationMessage(
          "TNT: no diagnostic found at the current selection.",
        );
      }
    },
    "tnt.defaultQuickAction": async (args: QuickEditShowParams) => {
      vscode.commands.executeCommand("tnt.focusEdit", args);
    },
    "tnt.customQuickActionSendToChat": async (
      prompt: string,
      range: vscode.Range,
    ) => {
      addCodeToContextFromRange(range, sidebar.webviewProtocol, prompt);

      vscode.commands.executeCommand("tnt.tntAgentView.focus");
    },
    "tnt.customQuickActionStreamInlineEdit": async (
      prompt: string,
      range: vscode.Range,
    ) => {
      streamInlineEdit("docstring", prompt, range);
    },
    "tnt.codebaseForceReIndex": async () => {
      core.invoke("index/forceReIndex", undefined);
    },
    "tnt.rebuildCodebaseIndex": async () => {
      core.invoke("index/forceReIndex", { shouldClearIndexes: true });
    },
    "tnt.docsIndex": async () => {
      core.invoke("context/indexDocs", { reIndex: false });
    },
    "tnt.docsReIndex": async () => {
      core.invoke("context/indexDocs", { reIndex: true });
    },
    "tnt.focusContinueInput": async () => {
      const isContinueInputFocused = await sidebar.webviewProtocol.request(
        "isContinueInputFocused",
        undefined,
        false,
      );

      // This is a temporary fix—sidebar.webviewProtocol.request is blocking
      // when the GUI hasn't yet been setup and we should instead be
      // immediately throwing an error, or returning a Result object
      focusGUI();
      if (!sidebar.isReady) {
        const isReady = await waitForSidebarReady(sidebar, 5000, 100);
        if (!isReady) {
          return;
        }
      }

      const historyLength = await sidebar.webviewProtocol.request(
        "getWebviewHistoryLength",
        undefined,
        false,
      );

      if (isContinueInputFocused) {
        if (historyLength === 0) {
          hideGUI();
        } else {
          void sidebar.webviewProtocol?.request(
            "focusContinueInputWithNewSession",
            undefined,
            false,
          );
        }
      } else {
        focusGUI();
        sidebar.webviewProtocol?.request(
          "focusContinueInputWithNewSession",
          undefined,
          false,
        );
        void addHighlightedCodeToContext(sidebar.webviewProtocol);
      }
    },
    "tnt.focusContinueInputWithoutClear": async () => {
      const isContinueInputFocused = await sidebar.webviewProtocol.request(
        "isContinueInputFocused",
        undefined,
        false,
      );

      // This is a temporary fix—sidebar.webviewProtocol.request is blocking
      // when the GUI hasn't yet been setup and we should instead be
      // immediately throwing an error, or returning a Result object
      focusGUI();
      if (!sidebar.isReady) {
        const isReady = await waitForSidebarReady(sidebar, 5000, 100);
        if (!isReady) {
          return;
        }
      }

      if (isContinueInputFocused) {
        hideGUI();
      } else {
        focusGUI();

        sidebar.webviewProtocol?.request(
          "focusContinueInputWithoutClear",
          undefined,
        );

        void addHighlightedCodeToContext(sidebar.webviewProtocol);
      }
    },
    // QuickEditShowParams are passed from CodeLens, temp fix
    // until we update to new params specific to Edit
    "tnt.focusEdit": async (args?: QuickEditShowParams) => {
      focusGUI();
      sidebar.webviewProtocol?.request("focusEdit", undefined);
    },
    "tnt.addCurrentSelectionToEdit": async () => {
      focusGUI();
      await addCurrentSelectionToEdit({
        args: undefined,
        editDecorationManager,
        webviewProtocol: sidebar.webviewProtocol,
        verticalDiffManager,
      });
    },
    "tnt.exitEditMode": async () => {
      editDecorationManager.clear();
      void sidebar.webviewProtocol?.request("exitEditMode", undefined);
    },
    "tnt.writeCommentsForCode": async () => {
      streamInlineEdit(
        "comment",
        "Write comments for this code. Do not change anything about the code itself.",
      );
    },
    "tnt.writeDocstringForCode": async () => {
      void streamInlineEdit(
        "docstring",
        "Write a docstring for this code. Do not change anything about the code itself.",
      );
    },
    "tnt.fixCode": async () => {
      streamInlineEdit(
        "fix",
        "Fix this code. If it is already 100% correct, simply rewrite the code.",
      );
    },
    "tnt.optimizeCode": async () => {
      streamInlineEdit("optimize", "Optimize this code");
    },
    "tnt.fixGrammar": async () => {
      streamInlineEdit(
        "fixGrammar",
        "If there are any grammar or spelling mistakes in this writing, fix them. Do not make other large changes to the writing.",
      );
    },
    "tnt.clearConsole": async () => {
      consoleView.clearLog();
    },
    "tnt.viewLogs": async () => {
      vscode.commands.executeCommand("workbench.action.toggleDevTools");
    },
    "tnt.debugTerminal": async () => {
      const terminalContents = await ide.getTerminalContents();

      vscode.commands.executeCommand("tnt.tntAgentView.focus");

      sidebar.webviewProtocol?.request("userInput", {
        input: `I got the following error, can you please help explain how to fix it?\n\n${terminalContents.trim()}`,
      });
    },
    "tnt.hideInlineTip": () => {
      vscode.workspace
        .getConfiguration(EXTENSION_NAME)
        .update("showInlineTip", false, vscode.ConfigurationTarget.Global);
    },

    // Commands without keyboard shortcuts
    "tnt.addModel": () => {
      vscode.commands.executeCommand("tnt.tntAgentView.focus");
      sidebar.webviewProtocol?.request("addModel", undefined);
    },
    "tnt.newSession": () => {
      sidebar.webviewProtocol?.request("newSession", undefined);
    },

    "tnt.shareSession": async (sessionId: string | undefined) => {
      if (!sessionId) {
        sessionId = await sidebar.webviewProtocol?.request(
          "getCurrentSessionId",
          undefined,
        );
      }
      if (!sessionId) {
        void vscode.window.showErrorMessage(
          "No session ID found. Please start a new session first.",
        );
        return;
      }
      //let user select the destination folder
      const destinationFolder = await vscode.window.showOpenDialog({
        canSelectFolders: true,
        canSelectFiles: false,
        canSelectMany: false,
        openLabel: "Select Destination Folder",
      });
      if (!destinationFolder || destinationFolder.length === 0) {
        return;
      }

      try {
        // despite core.invoke not being async, we still need to await it, because the 'history/share' command is async
        // if not awaited, then errors will not be caught.
        await core.invoke("history/share", {
          id: sessionId,
          outputDir: destinationFolder[0].fsPath,
        });
      } catch (error) {
        const errorMessage = `Failed to save session: ${error instanceof Error ? error.message : String(error)}`;
        void vscode.window.showErrorMessage(errorMessage);
      }
    },
    "tnt.viewHistory": () => {
      vscode.commands.executeCommand("tnt.navigateTo", "/history", true);
    },
    "tnt.focusContinueSessionId": async (sessionId: string | undefined) => {
      if (!sessionId) {
        sessionId = await vscode.window.showInputBox({
          prompt: "Enter the Session ID",
        });
      }
      void sidebar.webviewProtocol?.request("focusContinueSessionId", {
        sessionId,
      });
    },
    "tnt.applyCodeFromChat": () => {
      void sidebar.webviewProtocol.request("applyCodeFromChat", undefined);
    },
    "tnt.openConfigPage": (tab?: string) => {
      // Settings open as an editor tab, singleton + reveal.
      const route = tab ? `/config?tab=${tab}` : "/config";
      if (settingsPanel) {
        settingsPanel.reveal();
        void sidebar.webviewProtocol.request(
          "navigateTo",
          { path: route, toggle: false },
          false,
          "settings",
        );
        return;
      }
      const panel = vscode.window.createWebviewPanel(
        "tnt.settings",
        "TNT Settings",
        vscode.ViewColumn.Active,
        { retainContextWhenHidden: true, enableScripts: true },
      );
      settingsPanel = panel;
      sidebar.webviewProtocol.attach(panel.webview, "settings", "sidebar");
      panel.webview.html = sidebar.getSidebarContent(
        extensionContext,
        panel,
        undefined,
        undefined,
        false,
        "sidebar",
        false,
        route,
      );
      panel.onDidDispose(
        () => {
          sidebar.webviewProtocol.detach("settings");
          if (settingsPanel === panel) settingsPanel = undefined;
        },
        null,
        extensionContext.subscriptions,
      );
    },
    "tnt.selectFilesAsContext": async (
      firstUri: vscode.Uri,
      uris: vscode.Uri[],
    ) => {
      if (uris === undefined) {
        throw new Error("No files were selected");
      }

      vscode.commands.executeCommand("tnt.tntAgentView.focus");

      for (const uri of uris) {
        // If it's a folder, add the entire folder contents recursively by using walkDir (to ignore ignored files)
        const isDirectory = await vscode.workspace.fs
          .stat(uri)
          ?.then((stat) => stat.type === vscode.FileType.Directory);
        if (isDirectory) {
          for await (const fileUri of walkDirAsync(uri.toString(), ide, {
            source: "vscode tnt.selectFilesAsContext command",
          })) {
            await addEntireFileToContext(
              vscode.Uri.parse(fileUri),
              sidebar.webviewProtocol,
              ide.ideUtils,
            );
          }
        } else {
          await addEntireFileToContext(
            uri,
            sidebar.webviewProtocol,
            ide.ideUtils,
          );
        }
      }
    },
    "tnt.logAutocompleteOutcome": (
      completionId: string,
      completionProvider: CompletionProvider,
    ) => {
      completionProvider.accept(completionId);
    },
    "tnt.logNextEditOutcomeAccept": (
      completionId: string,
      nextEditLoggingService: NextEditLoggingService,
    ) => {
      nextEditLoggingService.accept(completionId);
    },
    "tnt.logNextEditOutcomeReject": (
      completionId: string,
      nextEditLoggingService: NextEditLoggingService,
    ) => {
      nextEditLoggingService.reject(completionId);
    },
    "tnt.toggleTabAutocompleteEnabled": () => {
      const config = vscode.workspace.getConfiguration(EXTENSION_NAME);
      const enabled = config.get("enableTabAutocomplete");
      const pauseOnBattery = config.get<boolean>(
        "pauseTabAutocompleteOnBattery",
      );
      if (!pauseOnBattery || battery.isACConnected()) {
        config.update(
          "enableTabAutocomplete",
          !enabled,
          vscode.ConfigurationTarget.Global,
        );
      } else {
        if (enabled) {
          const paused = getStatusBarStatus() === StatusBarStatus.Paused;
          if (paused) {
            setupStatusBar(StatusBarStatus.Enabled);
          } else {
            config.update(
              "enableTabAutocomplete",
              false,
              vscode.ConfigurationTarget.Global,
            );
          }
        } else {
          setupStatusBar(StatusBarStatus.Paused);
          config.update(
            "enableTabAutocomplete",
            true,
            vscode.ConfigurationTarget.Global,
          );
        }
      }
    },
    "tnt.forceAutocomplete": async () => {
      // 1. Explicitly hide any existing suggestion. This clears VS Code's cache for the current position.
      await vscode.commands.executeCommand("editor.action.inlineSuggest.hide");

      // 2. Now trigger a new one. VS Code has no cached suggestion, so it's forced to call our provider.
      await vscode.commands.executeCommand(
        "editor.action.inlineSuggest.trigger",
      );
    },

    "tnt.openTabAutocompleteConfigMenu": async () => {
      const config = vscode.workspace.getConfiguration(EXTENSION_NAME);
      const quickPick = vscode.window.createQuickPick();

      const { config: tntConfig } = await configHandler.loadConfig();
      const autocompleteModels = tntConfig?.modelsByRole.autocomplete ?? [];
      const selected =
        tntConfig?.selectedModelByRole?.autocomplete?.title ?? undefined;

      // Toggle between Disabled, Paused, and Enabled
      const pauseOnBattery =
        config.get<boolean>("pauseTabAutocompleteOnBattery") &&
        !battery.isACConnected();
      const currentStatus = getStatusBarStatus();

      let targetStatus: StatusBarStatus | undefined;
      if (pauseOnBattery) {
        // Cycle from Disabled -> Paused -> Enabled
        targetStatus =
          currentStatus === StatusBarStatus.Paused
            ? StatusBarStatus.Enabled
            : currentStatus === StatusBarStatus.Disabled
              ? StatusBarStatus.Paused
              : StatusBarStatus.Disabled;
      } else {
        // Toggle between Disabled and Enabled
        targetStatus =
          currentStatus === StatusBarStatus.Disabled
            ? StatusBarStatus.Enabled
            : StatusBarStatus.Disabled;
      }

      const nextEditEnabled = config.get<boolean>("enableNextEdit") ?? false;

      quickPick.items = [
        {
          label: "$(gear) Open settings",
        },
        {
          label: "$(comment) Open chat",
          description: getMetaKeyLabel() + " + L",
        },
        {
          label: "$(screen-full) Open full screen chat",
          description:
            getMetaKeyLabel() + " + K, " + getMetaKeyLabel() + " + M",
        },
        {
          label: quickPickStatusText(targetStatus),
          description:
            getMetaKeyLabel() + " + K, " + getMetaKeyLabel() + " + A",
        },
        ...getNextEditMenuItems(currentStatus, nextEditEnabled),
        {
          kind: vscode.QuickPickItemKind.Separator,
          label: "Switch model",
        },
        ...autocompleteModels.map((model) => ({
          label: getAutocompleteStatusBarTitle(selected, model),
          description: getAutocompleteStatusBarDescription(selected, model),
        })),
      ];
      quickPick.onDidAccept(() => {
        const selectedOption = quickPick.selectedItems[0].label;
        const targetStatus =
          getStatusBarStatusFromQuickPickItemLabel(selectedOption);

        if (targetStatus !== undefined) {
          setupStatusBar(targetStatus);
          config.update(
            "enableTabAutocomplete",
            targetStatus === StatusBarStatus.Enabled,
            vscode.ConfigurationTarget.Global,
          );
        } else if (isNextEditToggleLabel(selectedOption)) {
          handleNextEditToggle(selectedOption, config);
        } else if (
          autocompleteModels.some((model) => model.title === selectedOption)
        ) {
          if (core.configHandler.currentProfile?.profileDescription.id) {
            core.invoke("config/updateSelectedModel", {
              profileId:
                core.configHandler.currentProfile?.profileDescription.id,
              role: "autocomplete",
              title: selectedOption,
            });
          }
        } else if (selectedOption === "$(comment) Open chat") {
          vscode.commands.executeCommand("tnt.focusContinueInput");
        } else if (selectedOption === "$(screen-full) Open full screen chat") {
          vscode.commands.executeCommand("tnt.openInNewWindow");
        } else if (selectedOption === "$(gear) Open settings") {
          vscode.commands.executeCommand("tnt.openConfigPage");
        }

        quickPick.dispose();
      });
      quickPick.show();
    },
    "tnt.navigateTo": (path: string, toggle: boolean) => {
      sidebar.webviewProtocol?.request("navigateTo", { path, toggle });
      focusGUI();
    },
    "tnt.startLocalOllama": () => {
      startLocalOllama(ide);
    },
    "tnt.startLocalLemonade": () => {
      startLocalLemonade(ide);
    },
    "tnt.installModel": async (
      modelName: string,
      llmProvider: ILLM | undefined,
    ) => {
      try {
        if (!isModelInstaller(llmProvider)) {
          const msg = llmProvider
            ? `LLM provider '${llmProvider.providerName}' does not support installing models`
            : "Missing LLM Provider";
          throw new Error(msg);
        }
        await installModelWithProgress(modelName, llmProvider);
      } catch (e) {
        const message = e instanceof Error ? e.message : String(e);
        vscode.window.showErrorMessage(
          `Failed to install '${modelName}': ${message}`,
        );
      }
    },
    "tnt.convertConfigJsonToConfigYaml": async () => {
      const configJson = fs.readFileSync(getConfigJsonPath(), "utf-8");
      const parsed = JSON.parse(configJson);
      const configYaml = convertJsonToYamlConfig(parsed);

      const configYamlPath = getConfigYamlPath();
      fs.writeFileSync(configYamlPath, YAML.stringify(configYaml));
      setConfigFilePermissions(configYamlPath);

      // Open config.yaml
      await openEditorAndRevealRange(
        vscode.Uri.file(configYamlPath),
        undefined,
        undefined,
        false,
      );

      void vscode.window
        .showInformationMessage(
          "Your config.json has been converted to the new config.yaml format. If you need to switch back to config.json, you can delete or rename config.yaml.",
          "Read the docs",
        )
        .then(async (selection) => {
          if (selection === "Read the docs") {
            await vscode.env.openExternal(vscode.Uri.parse(""));
          }
        });
    },
    "tnt.enterEnterpriseLicenseKey": async () => {
      const licenseKey = await vscode.window.showInputBox({
        prompt: "Enter your enterprise license key",
        password: true,
        ignoreFocusOut: true,
        placeHolder: "License key",
      });

      if (!licenseKey) {
        return;
      }

      try {
        const isValid = core.invoke("mdm/setLicenseKey", {
          licenseKey,
        });

        if (isValid) {
          void vscode.window.showInformationMessage(
            "Enterprise license key successfully validated and saved. Reloading window.",
          );
          await new Promise((resolve) => setTimeout(resolve, 1000));
          await vscode.commands.executeCommand("workbench.action.reloadWindow");
        } else {
          void vscode.window.showErrorMessage(
            "Invalid license key. Please check your license key and try again.",
          );
        }
      } catch (error) {
        void vscode.window.showErrorMessage(
          `Failed to set enterprise license key: ${error instanceof Error ? error.message : String(error)}`,
        );
      }
    },
    "tnt.toggleNextEditEnabled": async () => {
      const config = vscode.workspace.getConfiguration(EXTENSION_NAME);
      const tabAutocompleteEnabled = config.get<boolean>(
        "enableTabAutocomplete",
      );

      if (!tabAutocompleteEnabled) {
        vscode.window.showInformationMessage(
          "Please enable tab autocomplete first to use Next Edit",
        );
        return;
      }

      const nextEditEnabled = config.get<boolean>("enableNextEdit") ?? false;

      // updateNextEditState in VsCodeExtension.ts will handle the validation.
      config.update(
        "enableNextEdit",
        !nextEditEnabled,
        vscode.ConfigurationTarget.Global,
      );
    },
    "tnt.openAgentWindow": async () => {
      await requestAgentWindow(sidebar, extensionContext, "open");
    },
    "tnt.openEditorWindow": async () => {
      // Back to the IDE: close the Agent window panel (its onDidDispose
      // restores the sidebar protocol) and focus the sidebar chat.
      if (fullScreenPanel) {
        fullScreenPanel.dispose();
      }
      await vscode.commands.executeCommand("tnt.tntAgentView.focus");
    },
    "tnt.toggleAgentWindow": async () => {
      await requestAgentWindow(sidebar, extensionContext, "toggle");
    },
    // Backwards-compatible alias for the pre-Agent-window command id.
    "tnt.openInNewWindow": async () => {
      await requestAgentWindow(sidebar, extensionContext, "open");
    },
    "tnt.generateCommitMessage": async (arg?: unknown) => {
      await generateCommitMessage(configHandler, arg);
    },
    "tnt.forceNextEdit": async () => {
      // This is basically the same logic as forceAutocomplete.
      // I'm writing a new command KV pair here in case we diverge in features.

      await vscode.commands.executeCommand("editor.action.inlineSuggest.hide");

      await vscode.commands.executeCommand(
        "editor.action.inlineSuggest.trigger",
      );
    },
  };
};

/**
 * Open (or reveal) the Agent window.
 *
 * Form factor, per VS Code API limits: a webview panel moved into a real
 * auxiliary window (`workbench.action.copyEditorToNewWindow`, VS Code
 * >= 1.85). If that command is unavailable the panel stays as a full
 * editor-area tab in the main window — still usable, just not a separate
 * OS window. Extensions cannot create a custom native window, hide the
 * main window's chrome, or add title-bar buttons.
 *
 * Session handling: the current session transfers to the Agent window
 * (ownership registry) and the sidebar is moved to a fresh session, so
 * the same session file never has two writers. While the Agent window is
 * open the shared webview protocol points at it; closing it restores the
 * sidebar protocol and releases ownership.
 */
function requestAgentWindow(
  sidebar: TntAgentWebviewViewProvider,
  extensionContext: vscode.ExtensionContext,
  mode: "open" | "toggle",
): Promise<void> {
  // Queue every open/toggle: a second command issued while the first is
  // still awaiting the current session id (up to 3s) must observe the
  // panel the first creates and reveal it, not create a second panel
  // that hijacks the shared webview protocol.
  return agentWindowQueue.run(async () => {
    if (mode === "toggle" && fullScreenPanel) {
      fullScreenPanel.dispose();
      return;
    }
    await openAgentWindowOnce(sidebar, extensionContext);
  });
}

async function openAgentWindowOnce(
  sidebar: TntAgentWebviewViewProvider,
  extensionContext: vscode.ExtensionContext,
): Promise<void> {
  const action = decideOpenAgentWindow({
    // Panel reference, not a tab scan: tabGroups cannot see panels in
    // auxiliary windows (see focusGUI).
    panelOpen: !!fullScreenPanel,
    currentSessionId: undefined,
  });
  if (action.kind === "reveal") {
    fullScreenPanel?.reveal();
    return;
  }

  focusGUI();
  let sessionId: string | undefined;
  try {
    // The protocol request has no timeout; at startup (defaultWindow=agent)
    // the sidebar GUI may not be listening yet, so bound the wait and fall
    // back to a fresh Agent session instead of hanging.
    sessionId = await Promise.race([
      sidebar.webviewProtocol.request("getCurrentSessionId", undefined),
      new Promise<undefined>((resolve) =>
        setTimeout(() => resolve(undefined), 3000),
      ),
    ]);
  } catch {
    sessionId = undefined;
  }

  if (sessionId) {
    sessionOwnership.acquire(sessionId, "agentWindow", { transfer: true });
  }
  // Move the sidebar to a fresh session so it cannot overwrite the
  // session now owned by the Agent window.
  sessionOwnership.clearCurrent("sidebar");
  await vscode.commands.executeCommand("tnt.newSession");

  const panel = vscode.window.createWebviewPanel(
    "tnt.tntAgentView",
    "New Agent",
    vscode.ViewColumn.One,
    {
      retainContextWhenHidden: true,
      enableScripts: true,
    },
  );
  fullScreenPanel = panel;
  setActiveSurface("agentWindow");
  panel.iconPath = vscode.Uri.joinPath(
    extensionContext.extensionUri,
    "media",
    "sidebar-icon.png",
  );
  panel.webview.html = sidebar.getSidebarContent(
    extensionContext,
    panel,
    undefined,
    undefined,
    true,
    "agentWindow",
  );

  const sessionLoader = panel.onDidChangeViewState(() => {
    if (sessionId) {
      void vscode.commands.executeCommand(
        "tnt.focusContinueSessionId",
        sessionId,
      );
    }
    panel.reveal();
    sessionLoader.dispose();
  });

  panel.onDidDispose(
    () => {
      if (fullScreenPanel !== panel) {
        // A stale panel (superseded before the open queue existed, or
        // disposed twice) must not release ownership or steal the
        // protocol back from the panel that is actually current.
        return;
      }
      fullScreenPanel = undefined;
      setActiveSurface("sidebar");
      sessionOwnership.releaseAll("agentWindow");
      sidebar.resetWebviewProtocolWebview();
      void vscode.commands.executeCommand("tnt.focusContinueInput");
    },
    null,
    extensionContext.subscriptions,
  );

  try {
    await vscode.commands.executeCommand(
      "workbench.action.copyEditorToNewWindow",
    );
    await vscode.commands.executeCommand("workbench.action.closeAuxiliaryBar");
  } catch {
    // Auxiliary windows unavailable (old VS Code / web): the panel
    // remains a full editor-area tab. Not fatal, do not fake a window.
  }
}

async function installModelWithProgress(
  modelName: string,
  modelInstaller: ModelInstaller,
) {
  return vscode.window.withProgress(
    {
      location: vscode.ProgressLocation.Notification,
      title: `Installing model '${modelName}'`,
      cancellable: true,
    },
    async (windowProgress, token) => {
      let currentProgress: number = 0;
      const progressWrapper = (
        details: string,
        worked?: number,
        total?: number,
      ) => {
        let increment = 0;
        if (worked && total) {
          const progressValue = Math.round((worked / total) * 100);
          increment = progressValue - currentProgress;
          currentProgress = progressValue;
        }
        windowProgress.report({ message: details, increment });
      };
      const abortController = new AbortController();
      token.onCancellationRequested(() => {
        console.log(`Pulling ${modelName} model was cancelled`);
        abortController.abort();
      });
      await modelInstaller.installModel(
        modelName,
        abortController.signal,
        progressWrapper,
      );
    },
  );
}

export function registerAllCommands(
  context: vscode.ExtensionContext,
  ide: VsCodeIde,
  extensionContext: vscode.ExtensionContext,
  sidebar: TntAgentWebviewViewProvider,
  consoleView: TntConsoleWebviewViewProvider,
  configHandler: ConfigHandler,
  verticalDiffManager: VerticalDiffManager,
  battery: Battery,
  quickEdit: QuickEdit,
  core: Core,
  editDecorationManager: EditDecorationManager,
) {
  for (const [command, callback] of Object.entries(
    getCommandsMap(
      ide,
      extensionContext,
      sidebar,
      consoleView,
      configHandler,
      verticalDiffManager,
      battery,
      quickEdit,
      core,
      editDecorationManager,
    ),
  )) {
    context.subscriptions.push(
      vscode.commands.registerCommand(command, callback),
    );
  }
}

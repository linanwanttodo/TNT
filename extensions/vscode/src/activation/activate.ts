import * as fs from "node:fs";
import * as os from "node:os";
import * as path from "node:path";

import { setVersionPackageRoot } from "core/startup/version";
import { GlobalContext } from "core/util/GlobalContext";
import { getTntRcPath, getTsConfigPath } from "core/util/paths";
import * as vscode from "vscode";

import { VsCodeExtension } from "../extension/VsCodeExtension";
import { installIntegratedTerminal } from "../terminal/vscodeTerminal";
import { isUnsupportedPlatform } from "../util/util";

import { VsCodeContinueApi } from "./api";
import { setupSelectionHints } from "./SelectionHints";

export async function activateExtension(context: vscode.ExtensionContext) {
  setVersionPackageRoot(context.extensionPath);
  try {
    const { migrateLegacyStorage } = await import("core/storage/layout");
    const { getTntGlobalPath } = await import("core/util/paths");
    migrateLegacyStorage(getTntGlobalPath());
  } catch {
    // Best effort: readers keep legacy fallbacks if the move failed.
  }
  // Enforce the index and cache caps in the background (throttled daily in
  // core/storage/caps; a failure never blocks activation).
  void import("core/storage/caps")
    .then(async ({ maybeEnforceStorageCaps }) => {
      const { getTntGlobalPath } = await import("core/util/paths");
      await maybeEnforceStorageCaps(getTntGlobalPath());
    })
    .catch(() => undefined);
  const platformCheck = isUnsupportedPlatform();
  const globalContext = new GlobalContext();
  const hasShownUnsupportedPlatformWarning = globalContext.get(
    "hasShownUnsupportedPlatformWarning",
  );

  if (platformCheck.isUnsupported && !hasShownUnsupportedPlatformWarning) {
    const platformTarget = "windows-arm64";

    globalContext.update("hasShownUnsupportedPlatformWarning", true);
    void vscode.window.showInformationMessage(
      `TNT detected that you are using ${platformTarget}. Due to native dependencies, TNT may not be able to start`,
    );
  }

  // Add necessary files
  getTsConfigPath();
  getTntRcPath();

  // Register commands and providers
  setupSelectionHints(context);
  context.subscriptions.push(installIntegratedTerminal());

  const vscodeExtension = new VsCodeExtension(context);

  // ui.defaultWindow from the unified settings layers (user < project
  // < local), with the VS Code configuration as fallback: open the
  // Agent window on startup when it resolves to "agent".
  const { resolveDefaultWindowFromLayers } =
    await import("../agentWindow/agentWindowState");
  const readSettingsText = (filePath: string): string | undefined => {
    try {
      return fs.readFileSync(filePath, "utf8");
    } catch {
      return undefined;
    }
  };
  const workspaceRoot = vscode.workspace.workspaceFolders?.[0]?.uri.fsPath;
  const defaultWindow = resolveDefaultWindowFromLayers(
    [
      readSettingsText(path.join(os.homedir(), ".tnt", "settings.json")),
      workspaceRoot
        ? readSettingsText(path.join(workspaceRoot, ".tnt", "settings.json"))
        : undefined,
      workspaceRoot
        ? readSettingsText(
            path.join(workspaceRoot, ".tnt", "settings.local.json"),
          )
        : undefined,
    ],
    vscode.workspace.getConfiguration("tnt").get("defaultWindow"),
  );
  if (defaultWindow === "agent") {
    void vscode.commands.executeCommand("tnt.openAgentWindow");
  }

  // Load TNT configuration
  if (!context.globalState.get("hasBeenInstalled")) {
    void context.globalState.update("hasBeenInstalled", true);
  }

  // Register config.yaml schema by removing old entries and adding new one (uri.fsPath changes with each version)
  const yamlMatcher = ".tnt/**/*.yaml";
  const yamlConfig = vscode.workspace.getConfiguration("yaml");
  const yamlSchemas = yamlConfig.get<object>("schemas", {});

  const newPath = vscode.Uri.joinPath(
    context.extension.extensionUri,
    "config-yaml-schema.json",
  ).toString();

  try {
    await yamlConfig.update(
      "schemas",
      {
        ...yamlSchemas,
        [newPath]: [yamlMatcher],
      },
      vscode.ConfigurationTarget.Global,
    );
  } catch (error) {
    // The YAML extension registers `yaml.schemas`; without it this write is
    // refused. That is an environment gap, not an extension failure, so it is
    // logged at info level and activation continues.
    console.info(
      "TNT config.yaml schema not registered (YAML extension not installed); schema completion unavailable.",
      error,
    );
  }

  const api = new VsCodeContinueApi(vscodeExtension);
  const tntPublicApi = {
    registerCustomContextProvider: api.registerCustomContextProvider.bind(api),
  };

  // 'export' public api-surface
  // or entire extension for testing
  return process.env.NODE_ENV === "test"
    ? {
        ...tntPublicApi,
        extension: vscodeExtension,
      }
    : tntPublicApi;
}

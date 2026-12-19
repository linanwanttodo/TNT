import { getTntRcPath, getTsConfigPath } from "core/util/paths";
import * as vscode from "vscode";

import { VsCodeExtension } from "../extension/VsCodeExtension";
import { isUnsupportedPlatform } from "../util/util";

import { GlobalContext } from "core/util/GlobalContext";
import { VsCodeContinueApi } from "./api";
import { setupSelectionHints } from "./SelectionHints";

export async function activateExtension(context: vscode.ExtensionContext) {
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

  const vscodeExtension = new VsCodeExtension(context);

  // ui.defaultWindow (unified settings key; VS Code config fallback until
  // that channel lands on this branch): open the Agent window on startup.
  const { resolveDefaultWindow } = await import(
    "../agentWindow/agentWindowState"
  );
  if (
    resolveDefaultWindow(
      vscode.workspace.getConfiguration("tnt").get("defaultWindow"),
    ) === "agent"
  ) {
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

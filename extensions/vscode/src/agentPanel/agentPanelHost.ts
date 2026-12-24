import * as vscode from "vscode";

import type { TntAgentWebviewViewProvider } from "../TntAgentWebviewViewProvider";

let agentPanel: vscode.WebviewPanel | undefined;

export function isAgentPanelOpen(): boolean {
  return agentPanel !== undefined;
}

export function openAgentPanel(
  sidebar: TntAgentWebviewViewProvider,
  extensionContext: vscode.ExtensionContext,
): vscode.WebviewPanel {
  if (agentPanel) {
    agentPanel.reveal();
    return agentPanel;
  }
  const panel = vscode.window.createWebviewPanel(
    "tnt.agentPanel",
    "TNT Agent",
    vscode.ViewColumn.Active,
    { retainContextWhenHidden: true, enableScripts: true },
  );
  agentPanel = panel;
  panel.webview.html = sidebar.getSidebarContent(
    extensionContext,
    panel,
    undefined,
    undefined,
    false,
    false,
    undefined,
    "editor",
  );
  sidebar.webviewProtocol.attach(panel.webview, "agentPanel");
  panel.onDidChangeViewState(
    (event) => {
      if (event.webviewPanel.active) {
        sidebar.webviewProtocol.setActiveAgentRole("agentPanel");
      }
    },
    null,
    extensionContext.subscriptions,
  );
  panel.onDidDispose(
    () => {
      if (agentPanel === panel) {
        agentPanel = undefined;
      }
      sidebar.webviewProtocol.detach("agentPanel");
    },
    null,
    extensionContext.subscriptions,
  );
  return panel;
}

export function closeAgentPanel(): void {
  agentPanel?.dispose();
}

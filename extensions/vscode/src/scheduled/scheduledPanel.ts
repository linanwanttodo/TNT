import * as vscode from "vscode";

import type { TntAgentWebviewViewProvider } from "../TntAgentWebviewViewProvider";

export const SCHEDULED_PANEL_VIEW_TYPE = "tnt.scheduledTasks";
export const SCHEDULED_PANEL_ROUTE = "/scheduled";
export const SCHEDULED_PANEL_TITLE = "TNT Scheduled Tasks";

type ScheduledSidebar = Pick<
  TntAgentWebviewViewProvider,
  "webviewProtocol" | "getSidebarContent"
>;

/**
 * Opens the scheduled-tasks page in the editor area as a singleton tab,
 * mirroring the settings panel: one webview per window, reveal on repeat.
 * The page's data still goes straight through core/scheduled.
 */
export class ScheduledTasksPanel {
  private panel: vscode.WebviewPanel | undefined;

  constructor(
    private readonly deps: {
      extensionContext: vscode.ExtensionContext;
      sidebar: ScheduledSidebar;
    },
  ) {}

  open(): vscode.WebviewPanel {
    if (this.panel) {
      this.panel.reveal();
      return this.panel;
    }
    const panel = vscode.window.createWebviewPanel(
      SCHEDULED_PANEL_VIEW_TYPE,
      SCHEDULED_PANEL_TITLE,
      vscode.ViewColumn.Active,
      { retainContextWhenHidden: true, enableScripts: true },
    );
    this.panel = panel;
    const { sidebar, extensionContext } = this.deps;
    sidebar.webviewProtocol.attach(panel.webview, "scheduled");
    panel.webview.html = sidebar.getSidebarContent(
      extensionContext,
      panel,
      undefined,
      undefined,
      false,
      false,
      SCHEDULED_PANEL_ROUTE,
    );
    panel.onDidDispose(
      () => {
        sidebar.webviewProtocol.detach("scheduled");
        if (this.panel === panel) this.panel = undefined;
      },
      null,
      extensionContext.subscriptions,
    );
    return panel;
  }

  dispose(): void {
    this.panel?.dispose();
  }
}

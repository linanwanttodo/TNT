import { beforeEach, describe, expect, it, vi } from "vitest";
import * as vscode from "vscode";
import {
  SCHEDULED_PANEL_ROUTE,
  SCHEDULED_PANEL_TITLE,
  SCHEDULED_PANEL_VIEW_TYPE,
  ScheduledTasksPanel,
} from "./scheduledPanel";

vi.mock("vscode", () => ({
  window: { createWebviewPanel: vi.fn() },
  ViewColumn: { Active: -1 },
}));

function makeSidebar() {
  return {
    webviewProtocol: {
      attach: vi.fn(),
      detach: vi.fn(),
    },
    getSidebarContent: vi.fn(() => "<html>scheduled</html>"),
  };
}

function makePanel() {
  let dispose: (() => void) | undefined;
  const panel = {
    webview: { html: "" },
    reveal: vi.fn(),
    dispose: vi.fn(() => dispose?.()),
    onDidDispose: vi.fn((callback: () => void) => {
      dispose = callback;
      return { dispose: vi.fn() };
    }),
  };
  return panel;
}

describe("ScheduledTasksPanel", () => {
  beforeEach(() => {
    vi.mocked(vscode.window.createWebviewPanel).mockReset();
  });

  it("opens a singleton editor tab and detaches on close", () => {
    const sidebar = makeSidebar();
    const panel = makePanel();
    vi.mocked(vscode.window.createWebviewPanel).mockReturnValue(panel as never);
    const opener = new ScheduledTasksPanel({
      extensionContext: {
        subscriptions: [] as vscode.Disposable[],
      } as never,
      sidebar: sidebar as never,
    });

    opener.open();

    expect(vscode.window.createWebviewPanel).toHaveBeenCalledTimes(1);
    expect(vscode.window.createWebviewPanel).toHaveBeenCalledWith(
      SCHEDULED_PANEL_VIEW_TYPE,
      SCHEDULED_PANEL_TITLE,
      vscode.ViewColumn.Active,
      { retainContextWhenHidden: true, enableScripts: true },
    );
    expect(sidebar.webviewProtocol.attach).toHaveBeenCalledWith(
      panel.webview,
      "scheduled",
    );
    expect(sidebar.getSidebarContent).toHaveBeenCalledWith(
      expect.anything(),
      panel,
      undefined,
      undefined,
      false,
      false,
      SCHEDULED_PANEL_ROUTE,
    );
    expect(panel.webview.html).toBe("<html>scheduled</html>");

    opener.open();
    expect(vscode.window.createWebviewPanel).toHaveBeenCalledTimes(1);
    expect(panel.reveal).toHaveBeenCalledTimes(1);

    panel.dispose();
    expect(sidebar.webviewProtocol.detach).toHaveBeenCalledWith("scheduled");

    opener.open();
    expect(vscode.window.createWebviewPanel).toHaveBeenCalledTimes(2);
  });
});

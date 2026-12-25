import { describe, expect, it, vi } from "vitest";

vi.mock("vscode", () => ({}));
vi.mock("uuid", () => ({
  v4: () => `msg-${Math.random().toString(36).slice(2)}`,
}));
vi.mock("./util/errorHandling", () => ({
  handleLLMError: async () => false,
}));
vi.mock("./util/redactForLog", () => ({
  summarizeWebviewMessageForLog: () => "message",
  webviewErrorLogLine: () => "error",
}));

import { VsCodeWebviewProtocol } from "./webviewProtocol";

class FakeWebview {
  visible = true;
  posted: Array<{ messageType: string; data: any; messageId: string }> = [];
  private messageListeners: ((message: any) => void)[] = [];
  private viewStateListeners: (() => void)[] = [];

  postMessage(message: any): Promise<boolean> {
    this.posted.push(message);
    return Promise.resolve(true);
  }

  onDidReceiveMessage(listener: (message: any) => void) {
    this.messageListeners.push(listener);
    return { dispose: () => undefined };
  }

  onDidChangeViewState(listener: () => void) {
    this.viewStateListeners.push(listener);
    return { dispose: () => undefined };
  }

  setVisible(visible: boolean): void {
    this.visible = visible;
    for (const listener of this.viewStateListeners) {
      listener();
    }
  }

  receive(message: any): void {
    for (const listener of this.messageListeners) {
      listener(message);
    }
  }
}

function attachBoth() {
  const protocol = new VsCodeWebviewProtocol();
  const primary = new FakeWebview();
  const panel = new FakeWebview();
  protocol.attach(primary as any, "primary");
  protocol.attach(panel as any, "agentPanel");
  return { protocol, primary, panel };
}

describe("VsCodeWebviewProtocol", () => {
  it("gives every broadcast copy its own message id", () => {
    const { protocol, primary, panel } = attachBoth();
    protocol.send("navigateTo", { path: "/settings" });
    expect(primary.posted).toHaveLength(1);
    expect(panel.posted).toHaveLength(1);
    expect(primary.posted[0].messageId).not.toBe(panel.posted[0].messageId);
  });

  it("sends host requests to the active surface only", async () => {
    const { protocol, primary, panel } = attachBoth();
    protocol.setActiveAgentRole("agentPanel");
    const pending = protocol.request("session/title" as any, {} as any);
    expect(panel.posted).toHaveLength(1);
    expect(primary.posted).toHaveLength(0);
    panel.receive({
      messageType: "session/title",
      messageId: panel.posted[0].messageId,
      data: "title",
    });
    await expect(pending).resolves.toBe("title");
  });

  it("moves the active role when a hidden surface becomes visible", async () => {
    const { protocol, primary, panel } = attachBoth();
    panel.visible = false;
    panel.setVisible(false);
    panel.setVisible(true);
    const pending = protocol.request("session/title" as any, {} as any);
    expect(panel.posted).toHaveLength(1);
    expect(primary.posted).toHaveLength(0);
    panel.receive({
      messageType: "session/title",
      messageId: panel.posted[0].messageId,
      data: "title",
    });
    await pending;
  });

  it("falls back to the other attached surface when the active one is gone", async () => {
    const { protocol, primary, panel } = attachBoth();
    protocol.setActiveAgentRole("agentPanel");
    protocol.detach("agentPanel");
    const pending = protocol.request("session/title" as any, {} as any);
    expect(primary.posted).toHaveLength(1);
    primary.receive({
      messageType: "session/title",
      messageId: primary.posted[0].messageId,
      data: "fallback",
    });
    await expect(pending).resolves.toBe("fallback");
    expect(panel.posted).toHaveLength(0);
  });
});

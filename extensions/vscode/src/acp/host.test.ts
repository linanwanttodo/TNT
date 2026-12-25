import fs from "fs";
import os from "os";
import path from "path";
import { afterEach, beforeEach, describe, expect, it } from "vitest";

import type { ChatHistoryItem } from "core";
import type { AgentEvent } from "core/protocol/agentEvents";

import {
  AcpHost,
  FINGERPRINT_FULL_HASH_BYTES,
  buildFsWritePreview,
  fileFingerprint,
  promptBlocksFromHistory,
  sensitivePathReason,
  type KernelStateChangedPayload,
} from "./host";
import { KernelRegistry, NATIVE_KERNEL_ID } from "./kernels";

const MOCK_AGENT = path.join(__dirname, "mockAgent.mjs");

let workspace: string;
let host: AcpHost;
let stateChanges: KernelStateChangedPayload[];
let lockedCalls: Array<{ sessionId: string; kernelId: string }>;

function makeHost(probe: (command: string) => boolean = () => true): AcpHost {
  const kernels = new KernelRegistry({
    getUserKernels: () => [
      {
        id: "mock",
        name: "Mock Agent",
        command: process.execPath,
        args: [MOCK_AGENT],
        env: { TNT_TEST_KERNEL_ENV: "from-kernel-config" },
      },
      {
        id: "mock2",
        name: "Mock Agent 2",
        command: process.execPath,
        args: [MOCK_AGENT],
      },
    ],
    getDisabledKernelIds: () => [],
    saveUserKernels: async () => undefined,
    saveDisabledKernelIds: async () => undefined,
    probeCommand: probe,
  });
  return new AcpHost({
    kernels,
    workspaceRoot: () => workspace,
    sendKernelStateChanged: (payload) => stateChanges.push(payload),
    onKernelLocked: (sessionId, kernelId) =>
      lockedCalls.push({ sessionId, kernelId }),
    prepareBundledAgent: () => ({
      command: process.execPath,
      args: [MOCK_AGENT],
      env: {},
      entry: MOCK_AGENT,
      extractedTo: workspace,
    }),
  });
}

function userHistory(text: string): ChatHistoryItem[] {
  return [
    {
      message: { role: "user", content: text },
      contextItems: [],
    },
  ];
}

beforeEach(() => {
  workspace = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-acp-host-"));
  fs.writeFileSync(path.join(workspace, "hello.txt"), "hello from disk\n");
  stateChanges = [];
  lockedCalls = [];
  host = makeHost();
});

afterEach(() => {
  host.disposeAll();
  fs.rmSync(workspace, { recursive: true, force: true });
});

describe("AcpHost with the mock ACP agent", () => {
  it("opens a session and exposes config options and modes", async () => {
    const state = await host.openSession("s1", "mock");
    expect(state.kernelId).toBe("mock");
    expect(state.agentName).toBe("mock-acp-agent");
    expect(state.configOptions.map((o) => o.id)).toEqual([
      "model",
      "mode",
      "thought_level",
      "fast",
    ]);
    const model = state.configOptions.find((o) => o.id === "model");
    expect(model).toMatchObject({
      type: "select",
      category: "model",
      currentValue: "mock-small",
      options: [{ group: "mock" }],
    });
    expect(state.modes).toMatchObject({ currentModeId: "code" });

    // Re-opening the same kernel is idempotent (no respawn).
    const again = await host.openSession("s1", "mock");
    expect(again.configOptions).toHaveLength(4);
  });

  it("sets config options (select and boolean) and mode", async () => {
    await host.openSession("s1", "mock");

    const { configOptions } = await host.setConfigOption(
      "s1",
      "model",
      "mock-large",
    );
    expect(configOptions.find((o) => o.id === "model")).toMatchObject({
      currentValue: "mock-large",
    });

    const booleanResult = await host.setConfigOption("s1", "fast", true);
    expect(booleanResult.configOptions.find((o) => o.id === "fast")).toEqual(
      expect.objectContaining({ type: "boolean", currentValue: true }),
    );

    const { modes } = await host.setMode("s1", "plan");
    expect(modes?.currentModeId).toBe("plan");

    // The agent also pushes config_option_update / current_mode_update;
    // those must reach the GUI as kernel-state changes.
    await new Promise((resolve) => setTimeout(resolve, 50));
    expect(
      stateChanges.some((change) => change.configOptions !== undefined),
    ).toBe(true);
    expect(
      stateChanges.some((change) => change.modes?.currentModeId === "plan"),
    ).toBe(true);
  });

  it("runs a turn: streams events, asks permission, persists history", async () => {
    await host.openSession("s1", "mock");
    const events: AgentEvent[] = [];
    const result = await host.runExternalTurn(
      "s1",
      userHistory("do the thing"),
      (event) => {
        events.push(event);
        if (event.type === "permission.requested") {
          expect(event.toolName).toBe("Read");
          expect(event.toolArgs).toEqual({ path: "hello.txt" });
          expect(event.toolTitle).toBe("Read hello.txt");
          expect(event.toolKind).toBe("read");
          expect(event.locations).toEqual([{ path: "hello.txt" }]);
          expect(event.permissionOptions?.map((option) => option.kind)).toEqual(
            ["allow_once", "allow_always", "reject_once", "reject_always"],
          );
          host.resolvePermission("s1", event.requestId, true);
        }
      },
    );

    const types = events.map((event) => event.type);
    expect(types[0]).toBe("turn.started");
    expect(types).toContain("reasoning.delta");
    expect(types).toContain("tool.started");
    expect(types).toContain("permission.requested");
    expect(types).toContain("tool.finished");
    expect(types[types.length - 1]).toBe("turn.completed");
    // Sequence numbers are monotonic within the turn.
    const seqs = events.map((event) => event.seq);
    expect(seqs).toEqual([...seqs].sort((a, b) => a - b));

    const content = events
      .filter((event) => event.type === "content.delta")
      .map((event) => (event as { delta: string }).delta)
      .join("");
    expect(content).toBe("Hello world");

    const notices = events
      .filter((event) => event.type === "notice")
      .map((event) => (event as { message: string }).message);
    expect(notices.some((n) => n.includes("/compact"))).toBe(true);
    expect(notices.some((n) => n.includes("42/1000"))).toBe(true);

    const assistant = result.history[result.history.length - 1];
    expect(assistant.message).toEqual({
      role: "assistant",
      content: "Hello world",
    });
    const toolState = assistant.toolCallStates?.find(
      (state) => state.toolCallId === "mock-tool-1",
    );
    expect(toolState?.status).toBe("done");
    expect(toolState?.output?.[0].content).toContain("file body");
    expect(toolState?.output?.[0].content).toContain("Diff: hello.txt");
    const planState = assistant.toolCallStates?.find(
      (state) => state.toolCall.function.name === "Plan",
    );
    expect(planState?.output?.[0].content).toContain("read the file");
  });

  it("honors a permission denial", async () => {
    await host.openSession("s1", "mock");
    const events: AgentEvent[] = [];
    const result = await host.runExternalTurn("s1", userHistory("go"), (e) => {
      events.push(e);
      if (e.type === "permission.requested") {
        host.resolvePermission("s1", e.requestId, false);
      }
    });
    const assistant = result.history[result.history.length - 1];
    expect(assistant.message.content).toBe("Hello denied");
    expect(
      assistant.toolCallStates?.find(
        (state) => state.toolCallId === "mock-tool-1",
      )?.status,
    ).toBe("errored");
  });

  it("locks the kernel after the first prompt", async () => {
    await host.openSession("s1", "mock");
    await host.runExternalTurn("s1", userHistory("go"), (event) => {
      if (event.type === "permission.requested") {
        host.resolvePermission("s1", event.requestId, true, true);
      }
    });
    await expect(host.openSession("s1", NATIVE_KERNEL_ID)).rejects.toThrow(
      /locked/,
    );
    await expect(host.openSession("s1", "claude-code")).rejects.toThrow(
      /locked/,
    );
    // Same kernel stays available.
    await expect(host.openSession("s1", "mock")).resolves.toMatchObject({
      kernelId: "mock",
    });
  });

  it("allows switching kernels before the first prompt", async () => {
    await host.openSession("s1", "mock");
    const bundled = await host.openSession("s1", NATIVE_KERNEL_ID);
    expect(bundled.kernelId).toBe(NATIVE_KERNEL_ID);
    expect(host.bindingKernelId("s1")).toBe(NATIVE_KERNEL_ID);
    expect(host.hasExternalBinding("s1")).toBe(true);
    const reopened = await host.openSession("s1", "mock");
    expect(reopened.agentName).toBe("mock-acp-agent");
    await host.closeSession("s1");
    expect(host.hasExternalBinding("s1")).toBe(false);
  });

  it("loads a persisted agent session and persists the opened id", async () => {
    const opened: Array<{
      sessionId: string;
      kernelId: string;
      acpId: string;
    }> = [];
    const notices: KernelStateChangedPayload[] = [];
    const kernels = new KernelRegistry({
      getUserKernels: () => [],
      getDisabledKernelIds: () => [],
      saveUserKernels: async () => undefined,
      saveDisabledKernelIds: async () => undefined,
      probeCommand: () => true,
    });
    const loadingHost = new AcpHost({
      kernels,
      workspaceRoot: () => workspace,
      sendKernelStateChanged: (payload) => notices.push(payload),
      onSessionOpened: (sessionId, kernelId, acpSessionId) =>
        opened.push({ sessionId, kernelId, acpId: acpSessionId }),
      prepareBundledAgent: () => ({
        command: process.execPath,
        args: [MOCK_AGENT],
        env: {},
        entry: MOCK_AGENT,
        extractedTo: workspace,
      }),
    });
    try {
      const loaded = await loadingHost.openSession("s1", NATIVE_KERNEL_ID, {
        acpSessionId: "mock-session-1",
      });
      expect(loaded.configOptions.find((o) => o.id === "model")).toMatchObject({
        currentValue: "mock-large",
      });
      expect(loadingHost.bindingAcpSessionId("s1")).toBe("mock-session-1");
      expect(opened).toEqual([
        {
          sessionId: "s1",
          kernelId: NATIVE_KERNEL_ID,
          acpId: "mock-session-1",
        },
      ]);
      // An unknown agent transcript falls back to a fresh session and says
      // so, because the transcript shown in the GUI is not in the new one.
      await loadingHost.closeSession("s1");
      const fresh = await loadingHost.openSession("s2", NATIVE_KERNEL_ID, {
        acpSessionId: "missing-session",
      });
      expect(fresh.configOptions.find((o) => o.id === "model")).toMatchObject({
        currentValue: "mock-small",
      });
      expect(opened.at(-1)?.acpId).toBe("mock-session-1");
      expect(
        notices.some((payload) =>
          /Could not restore the previous/.test(payload.notice ?? ""),
        ),
      ).toBe(true);
    } finally {
      loadingHost.disposeAll();
    }
  });

  it("falls back to the bundled kernel when a newer one is incompatible", async () => {
    const badAgent = path.join(workspace, "bad-agent.mjs");
    fs.writeFileSync(
      badAgent,
      'process.stdout.write(JSON.stringify({jsonrpc:"2.0",id:1,result:{protocolVersion:99}})+"\\n");\nsetTimeout(()=>process.exit(0), 50);\n',
    );
    const notices: KernelStateChangedPayload[] = [];
    const kernels = new KernelRegistry({
      getUserKernels: () => [],
      getDisabledKernelIds: () => [],
      saveUserKernels: async () => undefined,
      saveDisabledKernelIds: async () => undefined,
      probeCommand: () => true,
    });
    const fallbackHost = new AcpHost({
      kernels,
      workspaceRoot: () => workspace,
      sendKernelStateChanged: (payload) => notices.push(payload),
      prepareBundledAgent: () => ({
        command: process.execPath,
        args: [badAgent],
        env: {},
        entry: badAgent,
        extractedTo: workspace,
        version: "9.9.9",
        source: "shared",
        fallback: {
          command: process.execPath,
          args: [MOCK_AGENT],
          env: {},
          entry: MOCK_AGENT,
          extractedTo: workspace,
          version: "0.0.7",
          source: "bundled",
        },
      }),
    });
    try {
      const state = await fallbackHost.openSession("s1", NATIVE_KERNEL_ID);
      expect(state.agentName).toBe("mock-acp-agent");
      expect(
        notices.some(
          (notice) =>
            notice.notice?.includes("incompatible") &&
            notice.notice?.includes("0.0.7"),
        ),
      ).toBe(true);
    } finally {
      fallbackHost.disposeAll();
    }
  });

  it("interrupts a running turn via session/cancel", async () => {
    await host.openSession("s1", "mock");
    const events: AgentEvent[] = [];
    const turnPromise = host.runExternalTurn(
      "s1",
      userHistory("cancel-me please"),
      (event) => events.push(event),
    );
    // Wait until the agent is parked waiting for cancellation.
    for (let i = 0; i < 100; i++) {
      if (events.some((event) => event.type === "content.delta")) {
        break;
      }
      await new Promise((resolve) => setTimeout(resolve, 10));
    }
    expect(host.interrupt("s1")).toBe(true);
    await turnPromise;
    expect(events.map((event) => event.type)).toContain("turn.interrupted");
  });

  it("serves fs read/write inside the workspace and blocks escapes", async () => {
    await host.openSession("s1", "mock");
    const approvals: string[] = [];
    const result = await host.runExternalTurn(
      "s1",
      userHistory("fs-test"),
      (event) => {
        if (event.type === "permission.requested") {
          approvals.push(event.toolName);
          host.resolvePermission("s1", event.requestId, true);
        }
      },
    );
    // The write needed explicit approval; the plain read did not.
    expect(approvals).toEqual(["Write file"]);
    const assistant = result.history[result.history.length - 1];
    expect(assistant.message.content).toContain("read:hello from disk");
    expect(assistant.message.content).toContain("write:ok");
    expect(assistant.message.content).toContain("escape:blocked");
    expect(assistant.message.content).toContain("terminal:error--32601");
    expect(fs.readFileSync(path.join(workspace, "written.txt"), "utf8")).toBe(
      "written by mock agent\n",
    );
  });

  it("refuses dangling symlinks instead of writing outside the workspace", async () => {
    const outside = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-acp-out-"));
    try {
      // Leaf and intermediate-directory dangling links pointing outside:
      // existsSync reports both as absent, which used to let the write
      // follow the link and create the outside file.
      fs.symlinkSync(
        path.join(outside, "pwned.txt"),
        path.join(workspace, "dangling.txt"),
      );
      fs.symlinkSync(
        path.join(outside, "newdir"),
        path.join(workspace, "linkdir"),
      );
      // A link to a real in-workspace file stays usable, resolved to
      // its real target.
      fs.symlinkSync(
        path.join(workspace, "hello.txt"),
        path.join(workspace, "inside-link.txt"),
      );
      await host.openSession("s1", "mock");
      const cards: Array<Record<string, unknown>> = [];
      const result = await host.runExternalTurn(
        "s1",
        userHistory("fs-dangling"),
        (event) => {
          if (event.type === "permission.requested") {
            cards.push(event.toolArgs as Record<string, unknown>);
            host.resolvePermission("s1", event.requestId, true);
          }
        },
      );
      const assistant = result.history[result.history.length - 1];
      expect(assistant.message.content).toContain("write-dangling:denied");
      expect(assistant.message.content).toContain("write-dangling-dir:denied");
      expect(assistant.message.content).toContain("read-dangling:denied");
      expect(assistant.message.content).toContain(
        "read-inside-link:allowed:hello from disk",
      );
      expect(assistant.message.content).toContain("write-inside-link:allowed");
      // Nothing escaped, and the dangling writes never reached an
      // approval card; the one card shown names the real target file.
      expect(fs.existsSync(path.join(outside, "pwned.txt"))).toBe(false);
      expect(fs.existsSync(path.join(outside, "newdir"))).toBe(false);
      expect(cards).toHaveLength(1);
      expect(cards[0].path).toBe("hello.txt");
      expect(fs.readFileSync(path.join(workspace, "hello.txt"), "utf8")).toBe(
        "through the link\n",
      );
    } finally {
      fs.rmSync(outside, { recursive: true, force: true });
    }
  });

  it("refuses an fs write whose file changed while approval was pending", async () => {
    const target = path.join(workspace, "conflict.txt");
    fs.writeFileSync(target, "original\n");
    await host.openSession("s1", "mock");
    const result = await host.runExternalTurn(
      "s1",
      userHistory("fs-conflict"),
      (event) => {
        if (event.type === "permission.requested") {
          // The user edited the file while the approval card was open.
          fs.writeFileSync(target, "external edit\n");
          host.resolvePermission("s1", event.requestId, true);
        }
      },
    );
    const assistant = result.history[result.history.length - 1];
    expect(assistant.message.content).toContain("conflict:error--32002");
    expect(fs.readFileSync(target, "utf8")).toBe("external edit\n");
  });

  it("refuses an fs write whose new file was created while approval was pending", async () => {
    const target = path.join(workspace, "conflict.txt");
    await host.openSession("s1", "mock");
    const result = await host.runExternalTurn(
      "s1",
      userHistory("fs-conflict"),
      (event) => {
        if (event.type === "permission.requested") {
          fs.writeFileSync(target, "external edit\n");
          host.resolvePermission("s1", event.requestId, true);
        }
      },
    );
    const assistant = result.history[result.history.length - 1];
    expect(assistant.message.content).toContain("conflict:error--32002");
    expect(fs.readFileSync(target, "utf8")).toBe("external edit\n");
  });

  it("shows path and content preview on the fs write approval card", async () => {
    await host.openSession("s1", "mock");
    const cards: Array<Record<string, unknown>> = [];
    await host.runExternalTurn("s1", userHistory("fs-test"), (event) => {
      if (event.type === "permission.requested") {
        cards.push(event.toolArgs as Record<string, unknown>);
        host.resolvePermission("s1", event.requestId, true);
      }
    });
    expect(cards).toHaveLength(1);
    expect(cards[0].path).toBe("written.txt");
    expect(cards[0].operation).toBe("write");
    expect(cards[0].isNewFile).toBe(true);
    expect(String(cards[0].preview)).toContain("+ written by mock agent");
  });

  it("shows path and reason (no content) on sensitive read approval", async () => {
    fs.writeFileSync(path.join(workspace, ".env"), "SECRET=<redacted>\n");
    fs.mkdirSync(path.join(workspace, ".git", "hooks"), { recursive: true });
    fs.mkdirSync(path.join(workspace, ".vscode"), { recursive: true });
    await host.openSession("s1", "mock");
    const cards: Array<Record<string, unknown>> = [];
    await host.runExternalTurn("s1", userHistory("fs-sensitive"), (event) => {
      if (event.type === "permission.requested") {
        cards.push(event.toolArgs as Record<string, unknown>);
        host.resolvePermission("s1", event.requestId, false);
      }
    });
    const readCard = cards.find((c) => c.operation === "read");
    expect(readCard?.path).toBe(".env");
    expect(String(readCard?.sensitive)).toContain("environment");
    expect(readCard?.preview).toBeUndefined();
    expect(JSON.stringify(cards)).not.toContain("hunter2");
    // Sensitive writes preview the proposal without existing content.
    const writeCards = cards.filter((c) => c.operation === "write");
    expect(writeCards.length).toBeGreaterThan(0);
    for (const card of writeCards) {
      expect(typeof card.preview).toBe("string");
    }
  });

  it("rejects unknown and not-installed kernels", async () => {
    await expect(host.openSession("s1", "nope")).rejects.toThrow(/Unknown/);
    const noProbe = makeHost(() => false);
    await expect(noProbe.openSession("s1", "mock")).rejects.toThrow(
      /not available/,
    );
    noProbe.disposeAll();
  });

  it("denies fs writes the user does not approve", async () => {
    await host.openSession("s1", "mock");
    const result = await host.runExternalTurn(
      "s1",
      userHistory("fs-test"),
      (event) => {
        if (event.type === "permission.requested") {
          host.resolvePermission("s1", event.requestId, false);
        }
      },
    );
    const assistant = result.history[result.history.length - 1];
    expect(assistant.message.content).toContain("write-error:");
    expect(assistant.message.content).toContain("denied");
    expect(fs.existsSync(path.join(workspace, "written.txt"))).toBe(false);
  });

  it("requires approval for sensitive reads/writes and honors denial", async () => {
    fs.writeFileSync(path.join(workspace, ".env"), "SECRET=hunter2\n");
    fs.mkdirSync(path.join(workspace, ".git", "hooks"), { recursive: true });
    fs.mkdirSync(path.join(workspace, ".vscode"), { recursive: true });
    await host.openSession("s1", "mock");
    const approvals: string[] = [];
    const result = await host.runExternalTurn(
      "s1",
      userHistory("fs-sensitive"),
      (event) => {
        if (event.type === "permission.requested") {
          approvals.push(event.toolName);
          host.resolvePermission("s1", event.requestId, false);
        }
      },
    );
    const assistant = result.history[result.history.length - 1];
    expect(assistant.message.content).toContain("read-env:denied--32000");
    expect(assistant.message.content).toContain("write-hook:denied--32000");
    expect(assistant.message.content).toContain("write-vscode:denied--32000");
    expect(assistant.message.content).not.toContain("hunter2");
    expect(approvals).toEqual([
      "Read sensitive file",
      "Write sensitive file",
      "Write sensitive file",
    ]);
    expect(
      fs.existsSync(path.join(workspace, ".git", "hooks", "pre-commit")),
    ).toBe(false);
    expect(
      fs.existsSync(path.join(workspace, ".vscode", "settings.json")),
    ).toBe(false);
  });

  it("allows a sensitive read only after one-time approval", async () => {
    fs.writeFileSync(path.join(workspace, ".env"), "SECRET=hunter2\n");
    fs.mkdirSync(path.join(workspace, ".git", "hooks"), { recursive: true });
    fs.mkdirSync(path.join(workspace, ".vscode"), { recursive: true });
    await host.openSession("s1", "mock");
    let first = true;
    const result = await host.runExternalTurn(
      "s1",
      userHistory("fs-sensitive"),
      (event) => {
        if (event.type === "permission.requested") {
          // Approve the .env read once; deny the writes. Even approving
          // with remember must not create a standing sensitive approval.
          host.resolvePermission("s1", event.requestId, first, true);
          first = false;
        }
      },
    );
    const assistant = result.history[result.history.length - 1];
    expect(assistant.message.content).toContain("read-env:allowed");
    expect(assistant.message.content).toContain("write-hook:denied");
  });

  it("does not amplify allow_once into allow_always", async () => {
    await host.openSession("s1", "mock");
    const once = await host.runExternalTurn(
      "s1",
      userHistory("perm-always-only"),
      (event) => {
        if (event.type === "permission.requested") {
          host.resolvePermission("s1", event.requestId, true, false);
        }
      },
    );
    expect(once.history[once.history.length - 1].message.content).toContain(
      "perm:cancelled",
    );

    const always = await host.runExternalTurn(
      "s1",
      userHistory("perm-always-only"),
      (event) => {
        if (event.type === "permission.requested") {
          host.resolvePermission("s1", event.requestId, true, true);
        }
      },
    );
    expect(always.history[always.history.length - 1].message.content).toContain(
      "perm:allow-always",
    );
  });

  it("survives non-object JSON lines from the agent", async () => {
    await host.openSession("s1", "mock");
    const result = await host.runExternalTurn(
      "s1",
      userHistory("null-lines"),
      () => undefined,
    );
    expect(result.history[result.history.length - 1].message.content).toBe(
      "survived",
    );
  });

  it("withholds host env secrets but passes kernel env and PATH", async () => {
    process.env.TNT_TEST_HOST_SECRET = "should-not-leak";
    try {
      await host.openSession("s1", "mock");
      const result = await host.runExternalTurn(
        "s1",
        userHistory("env-test"),
        () => undefined,
      );
      const content = result.history[result.history.length - 1].message
        .content as string;
      expect(content).toContain("secret:absent");
      expect(content).toContain("explicit:from-kernel-config");
      expect(content).toContain("path:present");
    } finally {
      delete process.env.TNT_TEST_HOST_SECRET;
    }
  });

  it("serializes concurrent openSession calls", async () => {
    const [a, b] = await Promise.all([
      host.openSession("s1", "mock"),
      host.openSession("s1", "mock2"),
    ]);
    expect(a.kernelId).toBe("mock");
    expect(b.kernelId).toBe("mock2");
    // The second open wins deterministically; no leaked first binding.
    expect(host.bindingKernelId("s1")).toBe("mock2");
    const [c, d] = await Promise.all([
      host.openSession("s2", "mock"),
      host.openSession("s2", "mock"),
    ]);
    expect(c.kernelId).toBe("mock");
    expect(d.kernelId).toBe("mock");
    expect(host.bindingKernelId("s2")).toBe("mock");
  });

  it("rebinds a persisted locked session and refuses kernel switches", async () => {
    const state = await host.openSession("s1", "mock", { locked: true });
    expect(state.kernelId).toBe("mock");
    expect(lockedCalls).toEqual([{ sessionId: "s1", kernelId: "mock" }]);
    await expect(host.openSession("s1", NATIVE_KERNEL_ID)).rejects.toThrow(
      /locked/,
    );
    await expect(host.openSession("s1", "mock2")).rejects.toThrow(/locked/);
    await expect(
      host.openSession("s1", "mock", { locked: true }),
    ).resolves.toMatchObject({ kernelId: "mock" });
  });

  it("reports kernel lock for persistence on first prompt", async () => {
    await host.openSession("s1", "mock");
    expect(lockedCalls).toEqual([]);
    await host.runExternalTurn("s1", userHistory("go"), (event) => {
      if (event.type === "permission.requested") {
        host.resolvePermission("s1", event.requestId, true);
      }
    });
    expect(lockedCalls).toEqual([{ sessionId: "s1", kernelId: "mock" }]);
  });
});

describe("sensitivePathReason", () => {
  it("flags .git/.vscode/.env and credential files only", () => {
    expect(sensitivePathReason(".git/hooks/pre-commit")).toContain(".git");
    expect(sensitivePathReason(".vscode/settings.json")).toContain(".vscode");
    expect(sensitivePathReason(".env")).toContain("environment");
    expect(sensitivePathReason("app/.env.local")).toContain("environment");
    expect(sensitivePathReason(".env.example")).toBeNull();
    expect(sensitivePathReason("src/index.ts")).toBeNull();
    expect(sensitivePathReason("docs/environment.md")).toBeNull();
  });

  it("flags common credential files beyond .env/.pem", () => {
    for (const p of [
      ".envrc",
      "app/.envrc.local",
      "credentials.json",
      "config/google-credentials.yml",
      "service-account.json",
      "firebase-adminsdk-abc123.json",
      "secrets.toml",
      "certs/client.p12",
      "certs/client.pfx",
      "android/release.keystore",
      "android/debug.jks",
      "keys/server.ppk",
      "vault.kdbx",
      "vpn/client.ovpn",
      "infra/terraform.tfstate",
      "infra/terraform.tfvars",
      ".kube/config",
      "kubeconfig",
      ".docker/config.json",
      ".azure/accessTokens.json",
      "deploy_rsa",
      ".pgpass",
      ".htpasswd",
    ]) {
      expect(sensitivePathReason(p), p).not.toBeNull();
    }
    // Source/docs files that merely mention credentials stay readable.
    for (const p of [
      "src/credentials.ts",
      "src/secrets.test.ts",
      "docs/credentials.md",
      "src/envrc.ts",
      "certs/public.crt",
    ]) {
      expect(sensitivePathReason(p), p).toBeNull();
    }
  });
});

describe("buildFsWritePreview", () => {
  it("diffs old vs new content for an existing file", () => {
    const preview = buildFsWritePreview({
      oldContent: "a\nb\nc\n",
      newContent: "a\nB\nc\nd\n",
      sensitive: false,
    });
    expect(preview.isNewFile).toBe(false);
    expect(preview.truncated).toBe(false);
    expect(preview.text).toContain("- b");
    expect(preview.text).toContain("+ B");
    expect(preview.text).toContain("+ d");
    expect(preview.text).toContain("  a");
  });

  it("shows proposed content for a new file and identical writes", () => {
    const created = buildFsWritePreview({
      oldContent: null,
      newContent: "hello\n",
      sensitive: false,
    });
    expect(created.isNewFile).toBe(true);
    expect(created.text).toContain("(new file)");
    expect(created.text).toContain("+ hello");
    const same = buildFsWritePreview({
      oldContent: "x\n",
      newContent: "x\n",
      sensitive: false,
    });
    expect(same.text).toContain("no changes");
  });

  it("never shows existing sensitive content, only the proposal", () => {
    const preview = buildFsWritePreview({
      oldContent: "SECRET=old-value\n",
      newContent: "SECRET=new-value\n",
      sensitive: true,
    });
    expect(preview.text).not.toContain("old-value");
    expect(preview.text).toContain("+ SECRET=new-value");
    expect(preview.text).toContain("not shown");
  });

  it("caps long previews with an explicit truncation marker", () => {
    const preview = buildFsWritePreview({
      oldContent: null,
      newContent: Array.from({ length: 500 }, (_, i) => `line ${i}`).join("\n"),
      sensitive: false,
    });
    expect(preview.truncated).toBe(true);
    expect(preview.text).toContain("preview truncated");
    expect(preview.text.length).toBeLessThan(7000);
  });
});

describe("promptBlocksFromHistory", () => {
  it("includes @-mention context items instead of dropping them", () => {
    const blocks = promptBlocksFromHistory([
      {
        message: { role: "user", content: "explain @a.ts" },
        contextItems: [
          {
            id: { providerTitle: "file", itemId: "a" },
            name: "a.ts",
            description: "a.ts",
            content: "export const a = 1;",
            uri: { type: "file", value: "/ws/a.ts" },
          },
        ],
      },
    ]);
    const text = blocks
      .filter((b) => b.type === "text")
      .map((b) => (b as { text: string }).text)
      .join("\n");
    expect(text).toContain("explain @a.ts");
    expect(text).toContain("Attached context: a.ts");
    expect(text).toContain("export const a = 1;");
    expect(blocks).toContainEqual({
      type: "resource_link",
      uri: "file:///ws/a.ts",
      name: "a.ts",
    });
  });
});

describe("fileFingerprint", () => {
  it("samples large files instead of hashing them in full", () => {
    const large = path.join(workspace, "large.bin");
    const size = FINGERPRINT_FULL_HASH_BYTES + 4096;
    fs.writeFileSync(large, Buffer.alloc(size, 1));
    const before = fileFingerprint(large);
    expect(before).not.toBeNull();
    // A tail edit is visible even though only head/tail are sampled.
    const fd = fs.openSync(large, "r+");
    fs.writeSync(fd, Buffer.from([2]), 0, 1, size - 1);
    fs.closeSync(fd);
    const after = fileFingerprint(large);
    expect(after).not.toBe(before);
    expect(fileFingerprint(path.join(workspace, "missing.bin"))).toBeNull();
  });
});

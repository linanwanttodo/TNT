import fs from "fs";
import os from "os";
import path from "path";
import { afterEach, beforeEach, describe, expect, it } from "vitest";

import type { ChatHistoryItem } from "core";
import type { AgentEvent } from "core/protocol/agentEvents";

import { AcpHost, type KernelStateChangedPayload } from "./host";
import { KernelRegistry, NATIVE_KERNEL_ID } from "./kernels";

const MOCK_AGENT = path.join(__dirname, "mockAgent.mjs");

let workspace: string;
let host: AcpHost;
let stateChanges: KernelStateChangedPayload[];

function makeHost(probe: (command: string) => boolean = () => true): AcpHost {
  const kernels = new KernelRegistry({
    getUserKernels: () => [
      {
        id: "mock",
        name: "Mock Agent",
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
    const native = await host.openSession("s1", NATIVE_KERNEL_ID);
    expect(native).toEqual({
      kernelId: NATIVE_KERNEL_ID,
      configOptions: [],
      modes: null,
    });
    expect(host.hasExternalBinding("s1")).toBe(false);
    const reopened = await host.openSession("s1", "mock");
    expect(reopened.agentName).toBe("mock-acp-agent");
    await host.closeSession("s1");
    expect(host.hasExternalBinding("s1")).toBe(false);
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
    const result = await host.runExternalTurn(
      "s1",
      userHistory("fs-test"),
      () => undefined,
    );
    const assistant = result.history[result.history.length - 1];
    expect(assistant.message.content).toContain("read:hello from disk");
    expect(assistant.message.content).toContain("write:ok");
    expect(assistant.message.content).toContain("escape:blocked");
    expect(assistant.message.content).toContain("terminal:error--32601");
    expect(
      fs.readFileSync(path.join(workspace, "written.txt"), "utf8"),
    ).toBe("written by mock agent\n");
  });

  it("rejects unknown and not-installed kernels", async () => {
    await expect(host.openSession("s1", "nope")).rejects.toThrow(/Unknown/);
    const noProbe = makeHost(() => false);
    await expect(noProbe.openSession("s1", "mock")).rejects.toThrow(
      /not available/,
    );
    noProbe.disposeAll();
  });
});

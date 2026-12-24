import path from "node:path";
import { fileURLToPath } from "node:url";

import { afterEach, describe, expect, it } from "vitest";

import { DapClient } from "./client";

const fixture = path.resolve(
  path.dirname(fileURLToPath(import.meta.url)),
  "fakeAdapter.mjs",
);

const clients: DapClient[] = [];

async function spawnClient(args: string[] = []): Promise<DapClient> {
  const client = await DapClient.spawn({
    name: "fake",
    command: process.execPath,
    args: [fixture, ...args],
    cwd: process.cwd(),
  });
  clients.push(client);
  return client;
}

afterEach(async () => {
  for (const client of clients.splice(0)) {
    await client.dispose().catch(() => undefined);
  }
});

describe("DapClient", () => {
  it("returns capabilities from initialize and rejects an unsupported request", async () => {
    const client = await spawnClient();
    const capabilities = await client.initialize({
      clientID: "tnt",
      adapterID: "fake",
      linesStartAt1: true,
    });
    expect(capabilities.supportsConfigurationDoneRequest).toBe(true);
    await expect(client.sendRequest("noSuchCommand")).rejects.toThrow(
      "Unsupported request: noSuchCommand",
    );
  });

  it("delivers events to subscribers and only to matching waiters", async () => {
    const client = await spawnClient();
    await client.initialize({});
    const launch = client.sendRequest("launch", {
      program: "/x.py",
      stopOnEntry: true,
    });
    const stoppedPromise = client.waitForEvent<{ reason: string }>(
      "stopped",
      (body) => body.reason === "entry",
      { timeoutMs: 2_000 },
    );
    await client.sendRequest("configurationDone");
    await launch;
    expect((await stoppedPromise).reason).toBe("entry");
  });

  it("fails pending requests when the adapter process dies", async () => {
    const client = await spawnClient(["--crash-on-start"]);
    await client.initialize({});
    await expect(
      client.sendRequest("launch", { program: "/x.py" }, { timeoutMs: 5_000 }),
    ).rejects.toThrow(/closed|exited/);
    expect(client.connectionError?.message ?? "").toContain("fake");
  });

  it("times out a request the adapter never answers", async () => {
    const client = await spawnClient(["--silent"]);
    await expect(
      client.sendRequest("initialize", {}, { timeoutMs: 100 }),
    ).rejects.toThrow("timed out after 100ms");
  });

  it("answers adapter-initiated requests it does not support with an error", async () => {
    const client = await spawnClient();
    const answerPromise = client.waitForEvent<{
      success: boolean;
      message?: string;
    }>("reverse-response", undefined, { timeoutMs: 2_000 });
    await client.initialize({});
    const answer = await answerPromise;
    expect(answer.success).toBe(false);
    expect(answer.message).toContain("Unsupported DAP request");
  });
});

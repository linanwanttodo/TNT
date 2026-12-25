import fs from "node:fs";
import os from "node:os";
import path from "node:path";

import { describe, expect, it } from "vitest";

import { ShellSession, type ShellRunResult } from "./shellSession.js";

async function waitFor(
  predicate: () => boolean,
  timeoutMs = 3000,
): Promise<void> {
  const started = Date.now();
  while (!predicate()) {
    if (Date.now() - started > timeoutMs) {
      throw new Error("condition was not met in time");
    }
    await new Promise((resolve) => setTimeout(resolve, 10));
  }
}

describe("ShellSession detach", () => {
  it("does not block the next command after detaching a long command", async () => {
    const root = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-shell-"));
    const session = new ShellSession(root);
    try {
      const token = {};
      let finish: ShellRunResult | undefined;
      const running = session.run("sleep 30", { timeoutMs: 20000, token });
      await waitFor(() => session.canDetach(token));
      const detached = session.detach(
        {
          onOutput: () => undefined,
          onFinish: (result) => {
            finish = result;
          },
        },
        token,
      );
      expect(detached).toBeDefined();
      const detachedResult = await running;
      expect(detachedResult.detached).toBe(true);

      const next = await session.run("echo after-detach", { timeoutMs: 5000 });
      expect(next.output).toContain("after-detach");
      expect(next.exitCode).toBe(0);

      expect(session.stopDetached(token)).toBe(true);
      expect(finish?.aborted).toBe(true);
    } finally {
      session.dispose();
      fs.rmSync(root, { recursive: true, force: true });
    }
  }, 15000);
});

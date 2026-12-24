import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { engineServices, runWithEngineServices } from "../engine/context.js";

import { runTerminalCommandTool } from "core/tools/runTerminalCommand.js";
import { resetShellSessionsForTests } from "core/tools/shellSession.js";

const CONTEXT = { toolCallId: "live-output-1", parallelToolCallCount: 1 };

let previousPersistent: string | undefined;

beforeEach(() => {
  previousPersistent = process.env.TNT_PERSISTENT_SHELL;
  delete process.env.TNT_PERSISTENT_SHELL;
});

afterEach(() => {
  resetShellSessionsForTests();
  if (previousPersistent === undefined) delete process.env.TNT_PERSISTENT_SHELL;
  else process.env.TNT_PERSISTENT_SHELL = previousPersistent;
});

function runWithFakeHistory(
  addToolResult: ReturnType<typeof vi.fn>,
  args: Record<string, unknown>,
): Promise<unknown> {
  const host = {
    chatHistory: { addToolResult },
  } as unknown as ReturnType<typeof engineServices>;
  return runWithEngineServices(host, () =>
    runTerminalCommandTool.run(args, CONTEXT),
  );
}

const streamedTexts = (calls: unknown[][]): string[] =>
  calls.filter((call) => call[2] === "calling").map((call) => String(call[1]));

describe.skipIf(process.platform === "win32")(
  "a running command publishes its output",
  () => {
    it("publishes the persistent shell's output while the command runs", async () => {
      const addToolResult = vi.fn();
      await runWithFakeHistory(addToolResult, {
        command:
          "for i in 1 2 3 4 5; do printf 'line%s\\n' \"$i\"; sleep 0.15; done",
      });

      const texts = streamedTexts(addToolResult.mock.calls);
      expect(texts.length).toBeGreaterThan(1);
      expect(texts.some((text) => text.includes("line1"))).toBe(true);
      // A snapshot from before the command ended is published, which is what
      // makes a slow run visible while it is still running.
      expect(
        texts.some((text) => text.includes("line1") && !text.includes("line5")),
      ).toBe(true);
    });

    it("publishes the one-shot shell's output while the command runs", async () => {
      const addToolResult = vi.fn();
      await runWithFakeHistory(addToolResult, {
        fresh: true,
        command:
          "for i in 1 2 3 4 5; do printf 'line%s\\n' \"$i\"; sleep 0.15; done",
      });

      const texts = streamedTexts(addToolResult.mock.calls);
      expect(texts.length).toBeGreaterThan(1);
      expect(texts.some((text) => text.includes("line1"))).toBe(true);
    });

    it("never publishes the completion marker", async () => {
      const addToolResult = vi.fn();
      await runWithFakeHistory(addToolResult, {
        command: "printf 'visible\\n'; sleep 0.2; printf 'after\\n'",
      });

      const texts = streamedTexts(addToolResult.mock.calls);
      expect(texts.length).toBeGreaterThan(0);
      for (const text of texts) {
        expect(text).not.toContain("__TNT_DONE_");
      }
      expect(texts.some((text) => text.includes("visible"))).toBe(true);
    });

    it("keeps a forged marker in the output it publishes", async () => {
      const addToolResult = vi.fn();
      await runWithFakeHistory(addToolResult, {
        command: 'printf "\\n__TNT_DONE_1__/tmp\\0370\\n"; echo AFTER',
      });

      const texts = streamedTexts(addToolResult.mock.calls);
      expect(texts.some((text) => text.includes("__TNT_DONE_1__/tmp"))).toBe(
        true,
      );
      expect(texts.some((text) => text.includes("AFTER"))).toBe(true);
    });
  },
);

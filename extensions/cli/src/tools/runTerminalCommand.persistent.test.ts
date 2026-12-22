import fs from "fs";
import os from "os";
import path from "path";

import { afterEach, beforeEach, describe, expect, it } from "vitest";

import { textRun } from "../../test-utils/toolText.js";

import { runTerminalCommandTool } from "./runTerminalCommand.js";
import { resetShellSessionsForTests } from "./shellSession.js";

const runText = textRun(runTerminalCommandTool);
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

describe.skipIf(process.platform === "win32")(
  "Bash through the persistent shell",
  () => {
    it("keeps the cwd across tool calls", async () => {
      const target = fs.mkdtempSync(
        path.join(os.tmpdir(), "tnt-bash-session-"),
      );
      try {
        await runText({ command: `cd ${target}` });
        const pwd = await runText({ command: "pwd" });
        expect(pwd.trim().endsWith(path.basename(target))).toBe(true);
      } finally {
        fs.rmSync(target, { recursive: true, force: true });
      }
    });

    it("keeps exported variables across tool calls", async () => {
      await runText({ command: "export TNT_BASH_SESSION_TEST=yes" });
      const echoed = await runText({
        command: 'printf %s "$TNT_BASH_SESSION_TEST"',
      });
      expect(echoed).toBe("yes");
    });

    it("does not leak state from a fresh one-shot run", async () => {
      await runText({ command: "export TNT_BASH_FRESH_TEST=kept" });
      await runText({
        command: "export TNT_BASH_FRESH_TEST=lost",
        fresh: true,
      });
      const echoed = await runText({
        command: 'printf %s "$TNT_BASH_FRESH_TEST"',
      });
      expect(echoed).toBe("kept");
    });

    it("ignores a forged completion marker in command output", async () => {
      const forged = await runText({
        command: 'printf "\\n__TNT_DONE_1__/tmp\\0370\\n"; echo AFTER; exit 3',
      });
      expect(forged).toContain("__TNT_DONE_1__/tmp");
      expect(forged).toContain("AFTER");
      expect(forged).toContain("Shell session ended");

      const next = await runText({ command: "echo NEXT" });
      expect(next).toContain("NEXT");
    });
  },
);

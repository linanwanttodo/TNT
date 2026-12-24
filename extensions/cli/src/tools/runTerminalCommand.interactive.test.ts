import { backgroundJobService } from "core/services/BackgroundJobService.js";
import { commandInputService } from "core/services/CommandInputService.js";
import type { CommandInputRequestedEvent } from "core/services/CommandInputService.js";
import { runTerminalCommandTool } from "core/tools/runTerminalCommand.js";
import { resetShellSessionsForTests } from "core/tools/shellSession.js";
import type { ToolRunOutcome } from "core/tools/types.js";
import { backgroundSignalManager } from "core/utils/backgroundSignalManager.js";
import { afterEach, beforeEach, describe, expect, it } from "vitest";

import { textRun } from "../../test-utils/toolText.js";

const runText = textRun(runTerminalCommandTool);
let previousPersistent: string | undefined;

beforeEach(() => {
  previousPersistent = process.env.TNT_PERSISTENT_SHELL;
  delete process.env.TNT_PERSISTENT_SHELL;
  commandInputService.cancelAll();
});

afterEach(() => {
  commandInputService.cancelAll();
  commandInputService.removeAllListeners();
  backgroundSignalManager.removeAllListeners("backgroundRequested");
  backgroundJobService.killAllJobs();
  resetShellSessionsForTests();
  if (previousPersistent === undefined) delete process.env.TNT_PERSISTENT_SHELL;
  else process.env.TNT_PERSISTENT_SHELL = previousPersistent;
});

/**
 * Stands in for the TUI composer: records the prompt the surface is asked to
 * show and answers it with the supplied line (or cancels it).
 */
function attachSurface(options: {
  answer?: string | ((request: CommandInputRequestedEvent) => string);
  cancel?: boolean;
  onRequest?: (request: CommandInputRequestedEvent) => void;
}): CommandInputRequestedEvent[] {
  const requests: CommandInputRequestedEvent[] = [];
  commandInputService.on("inputRequested", (request) => {
    requests.push(request);
    options.onRequest?.(request);
    setTimeout(() => {
      if (options.cancel) {
        commandInputService.cancelInput(request.requestId);
      } else {
        const value =
          typeof options.answer === "function"
            ? options.answer(request)
            : (options.answer ?? "y");
        commandInputService.answerInput(request.requestId, value);
      }
    }, 10);
  });
  return requests;
}

describe.skipIf(process.platform === "win32")(
  "Bash with interactive prompts",
  () => {
    it("shows a confirmation prompt on the surface and sends the answer back", async () => {
      const requests = attachSurface({ answer: "y" });
      const result = await runText({
        command:
          'printf "Proceed? [Y/n] "; read answer; printf "got:%s" "$answer"',
      });

      expect(requests).toHaveLength(1);
      expect(requests[0]).toMatchObject({
        prompt: "Proceed? [Y/n]",
        masked: false,
      });
      expect(result).toContain("Proceed? [Y/n]");
      expect(result).toContain("got:y");
    });

    it("works the same way through the one-shot shell", async () => {
      const requests = attachSurface({ answer: "n" });
      const result = await runText({
        fresh: true,
        command:
          'printf "Proceed? [Y/n] "; read answer; printf "got:%s" "$answer"',
      });

      expect(requests).toHaveLength(1);
      expect(requests[0].prompt).toBe("Proceed? [Y/n]");
      expect(result).toContain("got:n");
    });

    it("masks a password prompt and keeps the answer out of the result", async () => {
      const requests = attachSurface({ answer: "hunter2" });
      const result = await runText({
        command:
          'printf "Password: "; read secret; printf "len:%s" "${#secret}"',
      });

      expect(requests).toHaveLength(1);
      expect(requests[0]).toMatchObject({ masked: true });
      expect(requests[0].prompt).toBe("Password:");
      expect(result).toContain("len:7");
      expect(result).not.toContain("hunter2");
    });

    it("answers a password prompt in the one-shot shell too", async () => {
      const requests = attachSurface({ answer: "hunter2" });
      const result = await runText({
        fresh: true,
        command:
          'printf "Password: "; read secret; printf "len:%s" "${#secret}"',
      });

      expect(requests).toHaveLength(1);
      expect(requests[0]).toMatchObject({ masked: true });
      expect(result).toContain("len:7");
      expect(result).not.toContain("hunter2");
    });

    it("stops the command and reports cancellation when the surface cancels", async () => {
      attachSurface({ cancel: true });
      const outcomes: ToolRunOutcome[] = [];
      const result = await runTerminalCommandTool.run!(
        { command: 'printf "Password: "; read secret' },
        {
          toolCallId: "interactive-cancel",
          parallelToolCallCount: 1,
          reportOutcome: (outcome) => outcomes.push(outcome),
        },
      );

      expect(String(result)).toContain("Input cancelled");
      expect(outcomes[0]?.status).toBe("aborted");
    });

    it("reports a prompt with no surface instead of waiting for the timeout", async () => {
      const started = Date.now();
      const result = await runText({
        command: 'printf "Proceed? [Y/n] "; read answer',
      });

      expect(Date.now() - started).toBeLessThan(5_000);
      expect(result).toContain("no interactive surface");
      expect(result).toContain("Proceed? [Y/n]");
    });

    it("feeds the input parameter to the command without prompting", async () => {
      const requests = attachSurface({ answer: "unused" });
      const result = await runText({
        command: 'read answer; printf "got:%s" "$answer"',
        input: "y",
      });

      expect(requests).toHaveLength(0);
      expect(result).toContain("got:y");
    });

    it("feeds the input parameter in the one-shot shell too", async () => {
      const requests = attachSurface({ answer: "unused" });
      const result = await runText({
        fresh: true,
        command: 'read answer; printf "got:%s" "$answer"',
        input: "y",
      });

      expect(requests).toHaveLength(0);
      expect(result).toContain("got:y");
    });
  },
);

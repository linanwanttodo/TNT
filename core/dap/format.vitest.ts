import { describe, expect, it } from "vitest";

import {
  formatBreakpoints,
  formatEvaluation,
  formatOutcome,
  formatScopes,
  formatSessionList,
  formatStackFrames,
  formatSummary,
  formatVariableNodes,
} from "./format";
import type { DebugSessionSummary } from "./types";

const summary: DebugSessionSummary = {
  id: "debug-1",
  adapter: "debugpy",
  status: "stopped",
  cwd: "/work",
  program: "/work/app.py",
  stopReason: "breakpoint",
  location: {
    file: "/work/app.py",
    line: 12,
    column: 5,
    functionName: "compute",
  },
  breakpoints: [
    { file: "/work/app.py", line: 12, verified: true },
    { file: "/work/app.py", line: 40, verified: false, message: "no code" },
  ],
  startedAt: 0,
  outputBytes: 10,
};

describe("debug output formatting", () => {
  it("renders a session summary with location, reason and breakpoint counts", () => {
    const text = formatSummary(summary);
    expect(text).toContain("session debug-1: stopped");
    expect(text).toContain("adapter: debugpy");
    expect(text).toContain("location: /work/app.py:12:5 in compute");
    expect(text).toContain("reason: breakpoint");
    expect(text).toContain("breakpoints: 2 (1 verified, 1 pending)");
    expect(text).toContain("output: 10 bytes");
  });

  it("labels a breakpoint list and names the pending reason", () => {
    const text = formatBreakpoints(summary.breakpoints, "/work/app.py");
    expect(text).toContain("Breakpoints for /work/app.py:");
    expect(text).toContain("line 12: verified");
    expect(text).toContain("line 40: pending (no code)");
    expect(formatBreakpoints([], "/x.py")).toContain("(none)");
  });

  it("renders stack frames, scopes and a nested variable tree", () => {
    expect(
      formatStackFrames([
        {
          id: 7,
          name: "compute",
          source: { path: "/work/app.py" },
          line: 12,
          column: 5,
        },
      ]),
    ).toContain("#7 compute @ /work/app.py:12:5");
    expect(
      formatScopes([{ name: "Locals", variablesReference: 2000 }]),
    ).toContain("Locals: ref=2000");
    const tree = formatVariableNodes([
      {
        name: "items",
        value: "list",
        type: "list",
        reference: 2001,
        children: [{ name: "0", value: '"a"', reference: 0 }],
      },
    ]);
    expect(tree).toContain("items = list (list) [ref=2001]");
    expect(tree).toContain('  0 = "a"');
  });

  it("describes each way continue can end", () => {
    expect(
      formatOutcome(
        { state: "stopped", timedOut: false, summary },
        "Continue",
        30_000,
      ),
    ).toBe("Continue: stopped (breakpoint) at /work/app.py:12:5 in compute");
    expect(
      formatOutcome(
        {
          state: "exited",
          timedOut: false,
          summary: { ...summary, status: "exited", exitCode: 2 },
        },
        "Continue",
        30_000,
      ),
    ).toBe("Continue: program exited with code 2");
    expect(
      formatOutcome(
        { state: "running", timedOut: true, summary },
        "Continue",
        500,
      ),
    ).toBe("Continue: still running after 500ms (no stop event yet).");
    expect(
      formatOutcome(
        { state: "terminated", timedOut: false, summary },
        "Step over",
        30_000,
      ),
    ).toBe("Step over: debug session terminated");
  });

  it("reports the empty state and evaluates results with a type", () => {
    expect(formatSessionList([])).toBe("No debug session.");
    expect(formatEvaluation({ result: "42", type: "int" })).toBe(
      "Result: 42 (int)",
    );
    expect(formatEvaluation({ result: "hi" })).toBe("Result: hi");
  });
});

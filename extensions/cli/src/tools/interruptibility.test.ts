import fs from "fs";
import path from "path";

import { describe, expect, it } from "vitest";

import { ALL_BUILT_IN_TOOLS } from "core/tools/allBuiltIns.js";
import { runTerminalCommandTool } from "core/tools/runTerminalCommand.js";

const VALID = new Set(["signal", "self", "never"]);
const TOOLS_ROOT = path.join(process.cwd(), "src", "tools");

function sourceFiles(): string[] {
  const files: string[] = [];
  const walk = (dir: string): void => {
    for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
      const full = path.join(dir, entry.name);
      if (entry.isDirectory()) walk(full);
      else if (entry.name.endsWith(".ts") && !entry.name.endsWith(".test.ts"))
        files.push(full);
    }
  };
  walk(TOOLS_ROOT);
  return files;
}

describe("tool interruptibility contract", () => {
  it("declares how every built-in tool stops", () => {
    for (const tool of ALL_BUILT_IN_TOOLS) {
      expect(VALID.has(tool.interruptible), tool.name).toBe(true);
    }
  });

  it("does not ship a built-in literal without a declaration", () => {
    for (const file of sourceFiles()) {
      const source = fs.readFileSync(file, "utf-8");
      const builtIns = source.match(/isBuiltIn: true,/g)?.length ?? 0;
      const declarations =
        source.match(/interruptible: "(signal|self|never)",/g)?.length ?? 0;
      expect(
        declarations,
        path.relative(TOOLS_ROOT, file),
      ).toBeGreaterThanOrEqual(builtIns);
    }
  });

  it("makes every signal-declared tool check the run's signal", () => {
    for (const file of sourceFiles()) {
      if (file.endsWith("abort.ts")) continue;
      const source = fs.readFileSync(file, "utf-8");
      if (!source.includes('interruptible: "signal"')) continue;
      expect(
        /throwIfAborted\(|\.signal/.test(source),
        path.relative(TOOLS_ROOT, file),
      ).toBe(true);
    }
  });

  it("returns from a long command as soon as the run is aborted", async () => {
    const controller = new AbortController();
    controller.abort();

    const started = Date.now();
    const result = String(
      await runTerminalCommandTool.run(
        { command: "sleep 30" },
        {
          toolCallId: "abort-test",
          parallelToolCallCount: 1,
          signal: controller.signal,
        },
      ),
    );
    expect(result).toContain("the run reached its time limit");
    expect(Date.now() - started).toBeLessThan(1_000);
  });
});

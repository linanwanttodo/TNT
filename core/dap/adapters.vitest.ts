import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import os from "node:os";
import path from "node:path";

import { afterEach, describe, expect, it } from "vitest";

import {
  findExecutable,
  getDapAdapterConfigs,
  resolveDapAdapter,
  selectLaunchAdapter,
} from "./adapters";

const dirs: string[] = [];

function tempProject(config?: unknown): string {
  const dir = mkdtempSync(path.join(os.tmpdir(), "tnt-dap-config-"));
  dirs.push(dir);
  if (config !== undefined) {
    mkdirSync(path.join(dir, ".tnt"));
    writeFileSync(path.join(dir, ".tnt", "dap.json"), JSON.stringify(config));
  }
  return dir;
}

afterEach(() => {
  for (const dir of dirs.splice(0))
    rmSync(dir, { recursive: true, force: true });
});

describe("DAP adapter configuration", () => {
  it("ships debugpy, dlv, gdb and lldb-dap by default", () => {
    const configs = getDapAdapterConfigs(tempProject());
    expect(Object.keys(configs)).toEqual(
      expect.arrayContaining(["debugpy", "dlv", "gdb", "lldb-dap"]),
    );
    expect(configs.dlv.connectMode).toBe("tcp");
    expect(configs.debugpy.command).toBe("python3");
  });

  it("merges a project adapter over the shipped defaults", () => {
    const dir = tempProject({
      adapters: {
        fake: {
          command: process.execPath,
          args: ["adapter.js"],
          fileTypes: [".xyz"],
        },
        debugpy: { args: ["-m", "debugpy.adapter", "--log-to-stderr"] },
      },
    });
    const configs = getDapAdapterConfigs(dir);
    expect(configs.fake.command).toBe(process.execPath);
    expect(configs.fake.fileTypes).toEqual([".xyz"]);
    expect(configs.debugpy.command).toBe("python3");
    expect(configs.debugpy.args).toEqual([
      "-m",
      "debugpy.adapter",
      "--log-to-stderr",
    ]);
    expect(configs.debugpy.launchDefaults).toEqual({ justMyCode: true });
  });

  it("ignores an adapter entry without a command", () => {
    const dir = tempProject({ adapters: { broken: { args: ["x"] } } });
    expect(getDapAdapterConfigs(dir).broken).toBeUndefined();
  });

  it("resolves a configured adapter only when its command exists", () => {
    const dir = tempProject({
      adapters: {
        present: { command: process.execPath },
        absent: { command: "tnt-no-such-debug-adapter-binary" },
      },
    });
    expect(resolveDapAdapter("present", dir)?.resolvedCommand).toBe(
      process.execPath,
    );
    expect(resolveDapAdapter("absent", dir)).toBeNull();
    expect(resolveDapAdapter("unknown", dir)).toBeNull();
  });

  it("selects an adapter by file extension and reports a missing one by name", () => {
    const dir = tempProject({
      adapters: {
        present: { command: process.execPath, fileTypes: [".xyz"] },
        absent: {
          command: "tnt-no-such-debug-adapter-binary",
          fileTypes: [".qrs"],
        },
      },
    });
    const ok = selectLaunchAdapter(path.join(dir, "a.xyz"), dir);
    expect(ok.kind).toBe("adapter");
    const missing = selectLaunchAdapter(path.join(dir, "a.qrs"), dir);
    expect(missing).toEqual({
      kind: "unavailable",
      name: "absent",
      command: "tnt-no-such-debug-adapter-binary",
    });
    expect(selectLaunchAdapter(path.join(dir, "a.unknown"), dir).kind).toBe(
      "none",
    );
  });

  it("finds an executable by absolute path and refuses a missing one", () => {
    expect(findExecutable(process.execPath)).toBe(process.execPath);
    expect(findExecutable("tnt-no-such-debug-adapter-binary")).toBeNull();
  });
});

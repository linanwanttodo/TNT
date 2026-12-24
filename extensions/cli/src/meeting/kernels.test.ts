import fs from "fs";
import os from "os";
import path from "path";

import { afterEach, describe, expect, it, vi } from "vitest";

import { loadMeetingKernels } from "./kernels.js";

const dirs: string[] = [];
function tmpDir(prefix: string): string {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), prefix));
  dirs.push(dir);
  return dir;
}

function writeJson(file: string, value: unknown): void {
  fs.mkdirSync(path.dirname(file), { recursive: true });
  fs.writeFileSync(file, JSON.stringify(value));
}

function makeHome(options: { settings?: unknown; zed?: unknown } = {}) {
  const home = tmpDir("tnt-kernels-home-");
  if (options.settings !== undefined) {
    writeJson(path.join(home, ".tnt", "settings.json"), options.settings);
  }
  if (options.zed !== undefined) {
    writeJson(path.join(home, ".config", "zed", "settings.json"), options.zed);
  }
  return home;
}

afterEach(() => {
  vi.unstubAllEnvs();
  for (const dir of dirs.splice(0)) {
    fs.rmSync(dir, { recursive: true, force: true });
  }
});

describe("loadMeetingKernels", () => {
  it("appends discovered external backends after configured kernels", () => {
    vi.stubEnv("TNT_GLOBAL_DIR", "");
    const home = makeHome({
      settings: {
        acp: {
          kernels: [{ id: "mine", name: "Mine", command: "/usr/bin/mine" }],
        },
      },
      zed: {
        agent_servers: {
          "Zed Agent": { command: "/usr/bin/zed-agent", args: ["acp"] },
        },
      },
    });
    const cwd = tmpDir("tnt-kernels-cwd-");
    const { kernels, errors } = loadMeetingKernels(cwd, { homeDir: home });
    expect(errors).toEqual([]);
    expect(kernels.map((k) => k.id)).toEqual(["mine", "zed-agent"]);
    expect(kernels[1]).toMatchObject({
      name: "Zed Agent",
      command: "/usr/bin/zed-agent",
      source: "Zed",
    });
  });

  it("skips discovery when acp.discoverExternal is false", () => {
    vi.stubEnv("TNT_GLOBAL_DIR", "");
    const home = makeHome({
      settings: { acp: { discoverExternal: false } },
      zed: {
        agent_servers: {
          "Zed Agent": { command: "/usr/bin/zed-agent" },
        },
      },
    });
    const cwd = tmpDir("tnt-kernels-cwd-");
    const { kernels } = loadMeetingKernels(cwd, { homeDir: home });
    expect(kernels).toEqual([]);
  });

  it("lets project settings override the discovery switch", () => {
    vi.stubEnv("TNT_GLOBAL_DIR", "");
    const home = makeHome({
      settings: { acp: { discoverExternal: false } },
      zed: {
        agent_servers: {
          "Zed Agent": { command: "/usr/bin/zed-agent" },
        },
      },
    });
    const cwd = tmpDir("tnt-kernels-cwd-");
    writeJson(path.join(cwd, ".tnt", "settings.json"), {
      acp: { discoverExternal: true },
    });
    const { kernels } = loadMeetingKernels(cwd, { homeDir: home });
    expect(kernels.map((k) => k.id)).toEqual(["zed-agent"]);
  });

  it("reports malformed external configs without losing configured kernels", () => {
    vi.stubEnv("TNT_GLOBAL_DIR", "");
    const home = makeHome({
      settings: {
        acp: {
          kernels: [{ id: "mine", name: "Mine", command: "/usr/bin/mine" }],
        },
      },
    });
    fs.mkdirSync(path.join(home, ".config", "zed"), { recursive: true });
    fs.writeFileSync(
      path.join(home, ".config", "zed", "settings.json"),
      "{ broken",
    );
    const cwd = tmpDir("tnt-kernels-cwd-");
    const { kernels, errors } = loadMeetingKernels(cwd, { homeDir: home });
    expect(kernels.map((k) => k.id)).toEqual(["mine"]);
    expect(errors.some((e) => e.includes("invalid JSON"))).toBe(true);
  });
});

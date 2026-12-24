import fs from "fs";
import os from "os";
import path from "path";

import { afterEach, beforeEach, describe, expect, it } from "vitest";

import { uninstallCommand } from "./uninstall.js";

function seed(tmp: string): {
  root: string;
  home: string;
  installDir: string;
  binLink: string;
} {
  const root = path.join(tmp, ".tnt");
  const home = path.join(tmp, "home");
  const installDir = path.join(root, "cli", "package");
  const binLink = path.join(home, ".local", "bin", "tnt");
  fs.mkdirSync(path.join(installDir, "dist"), { recursive: true });
  fs.writeFileSync(path.join(installDir, "dist", "tnt.js"), "//");
  fs.mkdirSync(path.dirname(binLink), { recursive: true });
  fs.writeFileSync(binLink, "#!/usr/bin/env node");
  fs.mkdirSync(path.join(root, "sessions"), { recursive: true });
  fs.writeFileSync(path.join(root, "sessions", "s.jsonl"), "chat");
  fs.writeFileSync(path.join(root, "settings.json"), "{}");
  return { root, home, installDir, binLink };
}

describe("tnt uninstall command", () => {
  let tmp: string;
  let output: string[];
  const write = (text: string) => output.push(text);

  beforeEach(() => {
    tmp = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-uninstall-cli-"));
    output = [];
  });
  afterEach(() => {
    fs.rmSync(tmp, { recursive: true, force: true });
  });

  it("keeps data by default when confirmed", async () => {
    const { root, home, installDir, binLink } = seed(tmp);
    const outcome = await uninstallCommand({
      root,
      home,
      platform: "linux",
      env: {},
      write,
      isTTY: true,
      confirm: async () => "y",
    });
    expect(outcome.executed).toBe(true);
    expect(fs.existsSync(installDir)).toBe(false);
    expect(fs.existsSync(binLink)).toBe(false);
    expect(fs.existsSync(path.join(root, "sessions", "s.jsonl"))).toBe(true);
    expect(fs.existsSync(path.join(root, "settings.json"))).toBe(true);
    expect(output.join("\n")).toContain("Kept local data");
  });

  it("refuses without confirmation when stdin is not a TTY", async () => {
    const { root, home, installDir } = seed(tmp);
    const outcome = await uninstallCommand({
      root,
      home,
      platform: "linux",
      env: {},
      write,
      isTTY: false,
    });
    expect(outcome.needsConfirmation).toBe(true);
    expect(outcome.executed).toBe(false);
    expect(fs.existsSync(installDir)).toBe(true);
  });

  it("purges all data only after the second confirmation says delete", async () => {
    const { root, home } = seed(tmp);
    const answers = ["y", "nope"];
    const outcome = await uninstallCommand({
      root,
      home,
      platform: "linux",
      env: {},
      purge: true,
      write,
      isTTY: true,
      confirm: async () => answers.shift() ?? "",
      json: false,
    });
    expect(outcome.executed).toBe(false);
    expect(outcome.needsConfirmation).toBe(true);
    expect(fs.existsSync(root)).toBe(true);

    const answers2 = ["y", "delete"];
    const second = await uninstallCommand({
      root,
      home,
      platform: "linux",
      env: {},
      all: true,
      write,
      isTTY: true,
      confirm: async () => answers2.shift() ?? "",
    });
    expect(second.executed).toBe(true);
    expect(fs.existsSync(root)).toBe(false);
  });

  it("skips prompts with --yes and removes the whole state directory", async () => {
    const { root, home } = seed(tmp);
    const outcome = await uninstallCommand({
      root,
      home,
      platform: "linux",
      env: {},
      purge: true,
      yes: true,
      write,
    });
    expect(outcome.executed).toBe(true);
    expect(fs.existsSync(root)).toBe(false);
    expect(output.join("\n")).toContain("Purged all local data");
  });

  it("prints a JSON plan and result when asked", async () => {
    const { root, home } = seed(tmp);
    await uninstallCommand({
      root,
      home,
      platform: "linux",
      env: {},
      yes: true,
      json: true,
      write,
    });
    const parsed = JSON.parse(output.join("\n"));
    expect(parsed.plan.root).toBe(root);
    expect(parsed.result.removed.length).toBeGreaterThan(0);
  });
});

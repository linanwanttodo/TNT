import fs from "fs";
import os from "os";
import path from "path";

import { setLocale } from "core/i18n/index.js";
import { render } from "ink-testing-library";
import React from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { SkillsBrowser } from "./SkillsBrowser.js";

const tick = (ms = 100) => new Promise((resolve) => setTimeout(resolve, ms));

describe("SkillsBrowser", () => {
  let root: string;
  let projectDir: string;
  let previousCwd: string;
  let previousGlobalDir: string | undefined;
  let previousPluginsDir: string | undefined;
  let previousClaudePluginsDir: string | undefined;
  let onCancel: ReturnType<typeof vi.fn>;
  let onRun: ReturnType<typeof vi.fn>;

  function writeSkill(relativeDir: string, frontmatter: string): void {
    const dir = path.join(projectDir, relativeDir);
    fs.mkdirSync(dir, { recursive: true });
    fs.writeFileSync(
      path.join(dir, "SKILL.md"),
      `---\n${frontmatter}\n---\n\nBody\n`,
    );
  }

  beforeEach(() => {
    root = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-skills-browser-"));
    projectDir = path.join(root, "project");
    fs.mkdirSync(projectDir, { recursive: true });
    previousCwd = process.cwd();
    process.chdir(projectDir);
    previousGlobalDir = process.env.TNT_GLOBAL_DIR;
    previousPluginsDir = process.env.TNT_PLUGINS_DIR;
    previousClaudePluginsDir = process.env.TNT_CLAUDE_PLUGINS_DIR;
    process.env.TNT_GLOBAL_DIR = path.join(root, "global");
    process.env.TNT_PLUGINS_DIR = path.join(root, "plugins");
    process.env.TNT_CLAUDE_PLUGINS_DIR = path.join(root, "claude-plugins");
    writeSkill(".tnt/skills/demo", "name: demo\ndescription: Demo skill");
    writeSkill(
      ".tnt/skills/manual",
      "name: manual\ndescription: Only when asked\ndisable-model-invocation: true",
    );
    setLocale("en");
    onCancel = vi.fn();
    onRun = vi.fn();
  });

  afterEach(() => {
    process.chdir(previousCwd);
    if (previousGlobalDir === undefined) delete process.env.TNT_GLOBAL_DIR;
    else process.env.TNT_GLOBAL_DIR = previousGlobalDir;
    if (previousPluginsDir === undefined) delete process.env.TNT_PLUGINS_DIR;
    else process.env.TNT_PLUGINS_DIR = previousPluginsDir;
    if (previousClaudePluginsDir === undefined) {
      delete process.env.TNT_CLAUDE_PLUGINS_DIR;
    } else {
      process.env.TNT_CLAUDE_PLUGINS_DIR = previousClaudePluginsDir;
    }
    fs.rmSync(root, { recursive: true, force: true });
    vi.restoreAllMocks();
  });

  it("lists skills with scope, description and the explicit-only marker", async () => {
    const tree = render(<SkillsBrowser onCancel={onCancel} onRun={onRun} />);
    try {
      await tick();
      const frame = tree.lastFrame() ?? "";
      expect(frame).toContain("demo");
      expect(frame).toContain("Demo skill");
      expect(frame).toContain("workspace");
      expect(frame).toContain("manual");
      expect(frame).toContain("[explicit only]");
    } finally {
      tree.unmount();
    }
  });

  it("moves with the arrow keys and runs the selected skill on Enter", async () => {
    const tree = render(<SkillsBrowser onCancel={onCancel} onRun={onRun} />);
    try {
      await tick();
      tree.stdin.write("\x1b[B");
      await tick();
      tree.stdin.write("\r");
      await tick();

      expect(onRun).toHaveBeenCalledTimes(1);
      expect(onRun.mock.calls[0][0]).toContain('"manual"');
    } finally {
      tree.unmount();
    }
  });

  it("filters the list as the user types", async () => {
    const tree = render(<SkillsBrowser onCancel={onCancel} onRun={onRun} />);
    try {
      await tick();
      tree.stdin.write("man");
      await tick();

      const frame = tree.lastFrame() ?? "";
      expect(frame).toContain("manual");
      expect(frame).not.toContain("Demo skill");
    } finally {
      tree.unmount();
    }
  });

  it("toggles a skill with Space and refuses to run a disabled one", async () => {
    const tree = render(<SkillsBrowser onCancel={onCancel} onRun={onRun} />);
    try {
      await tick();
      tree.stdin.write(" ");
      await tick();
      await tick();

      expect(tree.lastFrame() ?? "").toContain("[disabled]");

      tree.stdin.write("\r");
      await tick();
      expect(onRun).not.toHaveBeenCalled();
      expect(tree.lastFrame() ?? "").toContain("is disabled");
    } finally {
      tree.unmount();
    }
  });

  it("closes on Escape", async () => {
    const tree = render(<SkillsBrowser onCancel={onCancel} onRun={onRun} />);
    try {
      await tick();
      tree.stdin.write("\x1b");
      await tick();
      expect(onCancel).toHaveBeenCalledTimes(1);
    } finally {
      tree.unmount();
    }
  });
});

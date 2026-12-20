import * as fs from "fs";
import * as os from "os";
import * as path from "path";

import { afterEach, beforeEach, describe, expect, it } from "vitest";

import { hasRtkGuidance, loadGlobalExternalRules } from "./externalRules.js";

describe("global external rules", () => {
  let home: string;

  beforeEach(() => {
    home = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-external-rules-"));
  });

  afterEach(() => {
    fs.rmSync(home, { recursive: true, force: true });
  });

  function write(rel: string, content: string): void {
    const file = path.join(home, rel);
    fs.mkdirSync(path.dirname(file), { recursive: true });
    fs.writeFileSync(file, content);
  }

  it("loads a global AGENTS.md and expands its @RTK.md include", () => {
    write(".codex/RTK.md", "Prefer `rtk <command>` for shell output.");
    write(".codex/AGENTS.md", "Global rules.\n\n@RTK.md\n");

    const rules = loadGlobalExternalRules(home);
    expect(rules).toHaveLength(1);
    expect(rules[0].text).toContain("Global rules.");
    expect(rules[0].text).toContain("Prefer `rtk <command>`");
    expect(hasRtkGuidance(rules.map((r) => r.text))).toBe(true);
  });

  it("loads a standalone RTK.md when no agent file references it", () => {
    write(".claude/RTK.md", "Use `rtk git status` instead of raw git.");

    const rules = loadGlobalExternalRules(home);
    expect(rules).toHaveLength(1);
    expect(rules[0].id).toContain("RTK.md");
  });

  it("deduplicates identical guidance installed for several agents", () => {
    write(".codex/AGENTS.md", "Same guidance.");
    write(".claude/CLAUDE.md", "Same guidance.");
    write(".gemini/GEMINI.md", "Different guidance.");

    const rules = loadGlobalExternalRules(home);
    expect(rules).toHaveLength(2);
  });

  it("returns nothing when no external files exist", () => {
    expect(loadGlobalExternalRules(home)).toEqual([]);
  });
});

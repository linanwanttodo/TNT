import fs from "fs";
import path from "path";
import { fileURLToPath } from "url";

import { HOOK_EVENT_NAMES } from "core/hooks/types.js";
import { describe, expect, it } from "vitest";

const srcDir = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
const coreDir = path.resolve(srcDir, "..", "..", "..", "core");

/**
 * Naming an event in `HOOK_EVENT_NAMES` is a promise that a plugin or a
 * settings file can hang a hook on it, so every name has to have a
 * `fire<Name>` wrapper in fireHook.ts and a caller outside the tests. The
 * compatibility-only names this file used to excuse are gone: the worktree
 * pair is fired by review, and the team pair was deleted with its concepts.
 */
function productionSources(dir: string): string[] {
  const found: string[] = [];
  for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
    const full = path.join(dir, entry.name);
    if (entry.isDirectory()) {
      if (entry.name !== "__mocks__") {
        found.push(...productionSources(full));
      }
    } else if (
      /\.tsx?$/.test(entry.name) &&
      !entry.name.includes(".test.") &&
      !entry.name.includes(".vitest.") &&
      !full.endsWith(path.join("hooks", "fireHook.ts")) &&
      !full.endsWith(path.join("hooks", "types.ts"))
    ) {
      found.push(full);
    }
  }
  return found;
}

describe("the hook events the CLI claims to support", () => {
  const fireHookSource = fs.readFileSync(
    path.join(coreDir, "hooks", "fireHook.ts"),
    "utf-8",
  );
  const sources = [...productionSources(srcDir), ...productionSources(coreDir)];

  it("walks enough production sources for the check to mean something", () => {
    expect(sources.length).toBeGreaterThan(100);
  });

  it("routes every declared event to a wrapper that something calls", () => {
    const inert = HOOK_EVENT_NAMES.filter((event) => {
      const declared = new RegExp(`export (?:async )?function fire${event}\\b`);
      if (!declared.test(fireHookSource)) return true;
      const called = new RegExp(`\\bfire${event}\\(`);
      return !sources.some((file) =>
        called.test(fs.readFileSync(file, "utf-8")),
      );
    });

    expect(inert).toEqual([]);
  });
});

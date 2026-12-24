import * as fs from "fs";
import * as os from "os";
import * as path from "path";

import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { maybePruneSubagentSessions } from "core/workflow/maintenance.js";

let root: string;
let markerPath: string;

beforeEach(() => {
  root = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-prune-"));
  markerPath = path.join(root, "workflows", ".last-subagent-prune");
});

afterEach(() => {
  fs.rmSync(root, { recursive: true, force: true });
});

describe("maybePruneSubagentSessions", () => {
  it("prunes once, then throttles for a day", () => {
    const prune = vi.fn();
    const now = 1_700_000_000_000;
    expect(
      maybePruneSubagentSessions({ now: () => now, markerPath, prune }),
    ).toBe(true);
    expect(prune).toHaveBeenCalledTimes(1);
    expect(
      maybePruneSubagentSessions({
        now: () => now + 60_000,
        markerPath,
        prune,
      }),
    ).toBe(false);
    expect(prune).toHaveBeenCalledTimes(1);
    expect(
      maybePruneSubagentSessions({
        now: () => now + 25 * 60 * 60 * 1000,
        markerPath,
        prune,
      }),
    ).toBe(true);
    expect(prune).toHaveBeenCalledTimes(2);
  });

  it("swallows prune failures and still marks the attempt", () => {
    const prune = vi.fn(() => {
      throw new Error("disk gone");
    });
    const now = 1_700_000_000_000;
    expect(
      maybePruneSubagentSessions({ now: () => now, markerPath, prune }),
    ).toBe(false);
    expect(
      maybePruneSubagentSessions({
        now: () => now + 60_000,
        markerPath,
        prune,
      }),
    ).toBe(false);
    expect(prune).toHaveBeenCalledTimes(1);
  });
});

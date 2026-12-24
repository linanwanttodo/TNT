import {
  runInWorkspaceScope,
  workspaceRoot,
} from "core/util/workspaceScope.js";
import { describe, expect, it } from "vitest";

describe("workspace scope", () => {
  it("isolates concurrent workspace roots", async () => {
    await Promise.all([
      runInWorkspaceScope("/tmp/first", async () => {
        await Promise.resolve();
        expect(workspaceRoot()).toBe("/tmp/first");
      }),
      runInWorkspaceScope("/tmp/second", async () => {
        expect(workspaceRoot()).toBe("/tmp/second");
      }),
    ]);
  });
});

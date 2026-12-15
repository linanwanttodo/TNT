import { describe, expect, it } from "vitest";

import { deniedByPermissionMode } from "./executionPermission";

const tool = (name: string, readonly: boolean) => ({
  readonly,
  function: { name },
});

describe("deniedByPermissionMode", () => {
  it("denies file edits in plan mode even when the interface offered them", () => {
    expect(
      deniedByPermissionMode(tool("editExistingFile", false), "plan"),
    ).toContain("Plan mode");
  });

  it("allows read-only tools in plan mode", () => {
    expect(deniedByPermissionMode(tool("readFile", true), "plan")).toBe(
      undefined,
    );
  });

  it("does not block edits in default, accept edits, auto, or bypass mode", () => {
    for (const mode of [
      "default",
      "acceptEdits",
      "auto",
      "bypassPermissions",
    ] as const) {
      expect(
        deniedByPermissionMode(tool("editExistingFile", false), mode),
      ).toBe(undefined);
    }
  });
});

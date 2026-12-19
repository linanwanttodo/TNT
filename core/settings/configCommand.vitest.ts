import { describe, expect, it, vi } from "vitest";

import { executeConfigCommand } from "./configCommand";

function ports() {
  const settings: Record<string, unknown> = {
    language: "zh-CN",
    permissions: { defaultMode: "plan" },
  };
  return {
    settings,
    load: () => ({
      settings,
      sources: { "permissions.defaultMode": { scope: "project" } },
    }),
    write: vi.fn((key: string, value: unknown) => {
      const parts = key.split(".");
      let cursor: any = settings;
      for (const part of parts.slice(0, -1)) cursor = cursor[part] ??= {};
      cursor[parts[parts.length - 1]] = value;
    }),
  };
}

describe("executeConfigCommand", () => {
  it("no args opens the panel", () => {
    expect(executeConfigCommand([], ports())).toEqual({ openPanel: true });
  });

  it("list shows values with source layers", () => {
    const output = executeConfigCommand(["list"], ports()).output!;
    expect(output).toContain("permissions.defaultMode = plan  [project]");
    expect(output).toContain("language = zh-CN  [default]");
  });

  it("set validates enums and writes to the chosen layer", () => {
    const p = ports();
    expect(
      executeConfigCommand(
        ["set", "permissions.defaultMode", "auto", "--layer", "local"],
        p,
      ).output,
    ).toContain("[local]");
    expect(p.write).toHaveBeenCalledWith(
      "permissions.defaultMode",
      "auto",
      "local",
    );
    expect(
      executeConfigCommand(["set", "permissions.defaultMode", "nope"], p)
        .output,
    ).toContain("expects one of");
  });

  it("set parses booleans and numbers", () => {
    const p = ports();
    executeConfigCommand(["set", "ui.codeWrap", "off"], p);
    expect(p.write).toHaveBeenCalledWith("ui.codeWrap", false, "user");
    executeConfigCommand(["set", "ui.fontSize", "16"], p);
    expect(p.write).toHaveBeenCalledWith("ui.fontSize", 16, "user");
  });
});

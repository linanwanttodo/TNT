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

describe("executeConfigCommand secret redaction (audit #20)", () => {
  it("get models/env never prints plaintext keys", () => {
    const settings: Record<string, unknown> = {
      models: [
        { name: "a", provider: "p", apiKey: "sk-plain-a" },
        { name: "b", provider: "p", apiKey: { $secret: "model:b" } },
        { name: "c", provider: "p", apiKey: { $env: "C_KEY" } },
      ],
      providers: { p: { apiKey: "sk-provider" } },
      env: { TOKEN: "env-secret", EMPTY: "" },
    };
    const p = {
      load: () => ({ settings }),
      write: vi.fn(),
    };
    const models = executeConfigCommand(["get", "models"], p).output!;
    expect(models).not.toContain("sk-plain-a");
    expect(models).toContain("********");
    expect(models).toContain("$secret");
    expect(models).toContain("$env");
    const env = executeConfigCommand(["get", "env"], p).output!;
    expect(env).not.toContain("env-secret");
    expect(env).toContain('"TOKEN":"********"');
    const providers = executeConfigCommand(["get", "providers"], p).output!;
    expect(providers).not.toContain("sk-provider");
    // Display redaction must not mutate the loaded settings.
    expect((settings.models as { apiKey: string }[])[0].apiKey).toBe(
      "sk-plain-a",
    );
  });

  it("get env.<key> dotted paths are masked like the whole env table", () => {
    const settings: Record<string, unknown> = {
      env: { MY_CUSTOM: "custom-secret", EMPTY: "" },
      mcpServers: { x: { env: { PLAIN_NAME: "nested-secret" } } },
      environment: "not-a-secret-table",
    };
    const p = { load: () => ({ settings }), write: vi.fn() };
    // Re-audit #20: this used to echo the plaintext value because only
    // the last segment was checked against secret-name patterns.
    const dotted = executeConfigCommand(["get", "env.MY_CUSTOM"], p).output!;
    expect(dotted).not.toContain("custom-secret");
    expect(dotted).toContain("env.MY_CUSTOM = ********");
    const nested = executeConfigCommand(
      ["get", "mcpServers.x.env.PLAIN_NAME"],
      p,
    ).output!;
    expect(nested).not.toContain("nested-secret");
    expect(nested).toContain("********");
    const wholeNested = executeConfigCommand(["get", "mcpServers"], p).output!;
    expect(wholeNested).not.toContain("nested-secret");
    // A merely similar segment name is not the env table.
    const similar = executeConfigCommand(["get", "environment"], p).output!;
    expect(similar).toContain("not-a-secret-table");
    // Empty env values stay visibly empty, as in the whole-table form.
    expect(executeConfigCommand(["get", "env.EMPTY"], p).output).toContain(
      "env.EMPTY = ",
    );
  });

  it("ui.submitWithCtrlEnter default is unified to true", () => {
    const output = executeConfigCommand(["get", "ui.submitWithCtrlEnter"], {
      load: () => ({ settings: {} }),
      write: vi.fn(),
    }).output!;
    expect(output).toContain("ui.submitWithCtrlEnter = true");
  });
});

import type { Tool } from "core/tools/types.js";
import { describe, expect, it } from "vitest";

import { checkToolPermission } from "core/permissions/toolPermissionChecker.js";
import { parseToolPattern } from "./permissionsYamlLoader.js";
import type { ToolCallRequest } from "core/permissions/types.js";

function permissionFor(rules: string[], call: ToolCallRequest): string {
  return checkToolPermission(call, {
    policies: rules.map((rule) => parseToolPattern(rule, "allow")),
  }).permission;
}

describe("CLI typed permission rules", () => {
  it("parses typed rules through the shared loader", () => {
    expect(parseToolPattern("command:git *", "allow")).toMatchObject({
      tool: "*",
      subject: "command",
      subjectPattern: "git *",
    });
    expect(parseToolPattern("path:src/**", "allow")).toMatchObject({
      tool: "*",
      subject: "path",
      subjectPattern: "src/**",
    });
    expect(parseToolPattern("domain:*.example.com", "allow")).toMatchObject({
      tool: "*",
      subject: "domain",
      subjectPattern: "*.example.com",
    });
  });

  it("matches command, path and domain rules through the CLI checker", () => {
    expect(
      permissionFor(["command:git *"], {
        name: "Bash",
        arguments: { command: "git status" },
      }),
    ).toBe("allow");
    expect(
      permissionFor(["command:git *"], {
        name: "Bash",
        arguments: { command: "git status && rm -rf /" },
      }),
    ).not.toBe("allow");
    expect(
      permissionFor(["path:src/**"], {
        name: "Write",
        arguments: { filepath: "src/new.ts" },
      }),
    ).toBe("allow");
    expect(
      permissionFor(["path:src/**"], {
        name: "Write",
        arguments: { filepath: "docs/readme.md" },
      }),
    ).toBe("ask");
    expect(
      permissionFor(["domain:*.example.com"], {
        name: "Fetch",
        arguments: { url: "https://api.example.com/v1" },
      }),
    ).toBe("allow");
    expect(
      permissionFor(["domain:*.example.com"], {
        name: "Fetch",
        arguments: { url: "https://evil.test/v1" },
      }),
    ).toBe("ask");
  });

  it("runs dynamic policy evaluation for tools outside the built-in catalog", () => {
    const pluginTool: Tool = {
      name: "mcp__srv__act",
      displayName: "act",
      description: "Plugin-provided action",
      parameters: { type: "object", properties: {} },
      isBuiltIn: false,
      interruptible: "self",
      evaluateToolCallPolicy: () => "disabled",
      run: async () => "ok",
    };
    const result = checkToolPermission(
      { name: pluginTool.name, arguments: {}, tool: pluginTool },
      { policies: [{ tool: "*", permission: "allow" }] },
    );
    expect(result.permission).toBe("exclude");
  });
});

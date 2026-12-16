import { describe, expect, it } from "vitest";

import type { Tool } from "../tools/types.js";

import { checkToolPermission } from "./permissionChecker.js";
import { parseToolPattern } from "./permissionsYamlLoader.js";
import type { ToolCallRequest, ToolPermissions } from "./types.js";

function permissionFor(rules: string[], call: ToolCallRequest): string {
  const permissions: ToolPermissions = {
    policies: rules.map((rule) => parseToolPattern(rule, "allow")),
  };
  return checkToolPermission(call, permissions).permission;
}

describe("typed permission rules", () => {
  it("parses the three subjects and keeps the tool form", () => {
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
    expect(parseToolPattern("Write(src/**)", "allow")).toMatchObject({
      tool: "Write",
      argumentMatches: { file_path: "src/**" },
    });
  });

  it("applies a command rule to Bash only", () => {
    expect(
      permissionFor(["command:git *"], {
        name: "Bash",
        arguments: { command: "git status" },
      }),
    ).toBe("allow");
    expect(
      permissionFor(["command:git *"], {
        name: "Bash",
        arguments: { command: "npm install" },
      }),
    ).toBe("ask");
    expect(
      permissionFor(["command:git *"], {
        name: "Read",
        arguments: { filepath: "git" },
      }),
    ).toBe("ask");
  });

  it("applies a path rule to every file tool", () => {
    expect(
      permissionFor(["path:src/**"], {
        name: "Edit",
        arguments: { file_path: "src/index.ts" },
      }),
    ).toBe("allow");
    expect(
      permissionFor(["path:src/**"], {
        name: "Write",
        arguments: { file_path: "src/new.ts" },
      }),
    ).toBe("allow");
    expect(
      permissionFor(["path:src/**"], {
        name: "Write",
        arguments: { file_path: "docs/readme.md" },
      }),
    ).toBe("ask");
  });

  it("runs the dynamic policy of a tool outside the built-in list", () => {
    const mcpTool = {
      name: "mcp__github__delete_repo",
      evaluateToolCallPolicy: () => "disabled",
    } as unknown as Tool;

    const result = checkToolPermission(
      { name: mcpTool.name, arguments: {}, tool: mcpTool },
      { policies: [parseToolPattern("*", "allow")] },
    );

    expect(result.permission).toBe("exclude");
  });

  it("applies a domain rule to Fetch and WebSearch", () => {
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
    expect(
      permissionFor(["domain:*.example.com"], {
        name: "WebSearch",
        arguments: { query: "x", domains: ["docs.example.com"] },
      }),
    ).toBe("allow");
  });
});

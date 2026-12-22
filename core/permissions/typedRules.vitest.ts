import { describe, expect, it } from "vitest";

import { applyOverlayPolicies } from "./engine";
import {
  checkToolPermission,
  TOOL_NARROWED_ALLOW_NOTICE,
} from "./permissionChecker";
import { parseToolPattern, ruleListsToPolicies } from "./rules";
import { policySearchIgnorePatterns } from "./searchIgnore";
import type { ToolCallRequest, ToolPermissions } from "./types";

function permissionFor(
  rules: string[],
  call: ToolCallRequest,
  permissions?: ToolPermissions,
): string {
  const table: ToolPermissions = permissions ?? {
    policies: rules.map((rule) => parseToolPattern(rule, "allow")),
  };
  return checkToolPermission(call, table).permission;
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
      argumentMatches: { filepath: "src/**" },
    });
    expect(() => parseToolPattern("path:", "allow")).toThrow(
      "Invalid tool pattern: path:",
    );
  });

  it("applies a command rule to Bash with segment safety", () => {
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
    expect(
      permissionFor(["command:git *"], {
        name: "Bash",
        arguments: { command: "git status && rm -rf /" },
      }),
    ).not.toBe("allow");

    const denyRm = { policies: ruleListsToPolicies({ deny: ["command:rm*"] }) };
    expect(
      checkToolPermission(
        { name: "Bash", arguments: { command: "echo ok && rm -rf build" } },
        denyRm,
      ).permission,
    ).toBe("exclude");
    expect(
      checkToolPermission(
        { name: "Bash", arguments: { command: "git status" } },
        denyRm,
      ).permission,
    ).toBe("ask");
  });

  it("applies a path rule to every file tool with boundary checks", () => {
    expect(
      permissionFor(["path:src/**"], {
        name: "Edit",
        arguments: { file_path: "src/index.ts" },
      }),
    ).toBe("allow");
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
      permissionFor(["path:src/**"], {
        name: "Write",
        arguments: { filepath: "src/../outside.ts" },
      }),
    ).toBe("ask");
    expect(
      permissionFor(["path:src/**"], {
        name: "Write",
        arguments: {},
      }),
    ).toBe("ask");

    const allowSrc = {
      policies: ruleListsToPolicies({ allow: ["path:src/**"] }),
    };
    const patch = (...files: string[]) =>
      ["*** Begin Patch", ...files, "*** End Patch"].join("\n");
    const twoFiles = patch(
      "*** Update File: src/a.ts",
      "*** Update File: docs/b.md",
    );
    expect(
      checkToolPermission(
        { name: "ApplyPatch", arguments: { patch: twoFiles } },
        allowSrc,
      ).permission,
    ).toBe("ask");
    expect(
      checkToolPermission(
        {
          name: "ApplyPatch",
          arguments: { patch: patch("*** Update File: src/a.ts") },
        },
        allowSrc,
      ).permission,
    ).toBe("allow");

    const denyDocs = {
      policies: ruleListsToPolicies({ deny: ["path:docs/**"] }),
    };
    expect(
      checkToolPermission(
        { name: "ApplyPatch", arguments: { patch: twoFiles } },
        denyDocs,
      ).permission,
    ).toBe("exclude");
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
        arguments: { url: "https://API.Example.COM/v1" },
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
        name: "Fetch",
        arguments: { url: "not a url" },
      }),
    ).toBe("ask");
    expect(
      permissionFor(["domain:*.example.com"], {
        name: "WebSearch",
        arguments: { query: "x", domains: ["docs.example.com"] },
      }),
    ).toBe("allow");
    expect(
      permissionFor(["domain:*.example.com"], {
        name: "WebSearch",
        arguments: {
          query: "x",
          domains: ["docs.example.com", "evil.test"],
        },
      }),
    ).toBe("ask");

    const denyEvil = {
      policies: ruleListsToPolicies({ deny: ["domain:evil.test"] }),
    };
    expect(
      checkToolPermission(
        {
          name: "WebSearch",
          arguments: { query: "x", domains: ["docs.example.com", "evil.test"] },
        },
        denyEvil,
      ).permission,
    ).toBe("exclude");
  });

  it("runs dynamic policies carried by MCP and plugin tools", () => {
    expect(
      checkToolPermission(
        {
          name: "mcp__srv__act",
          arguments: {},
          tool: { evaluateToolCallPolicy: () => "disabled" },
        },
        { policies: [{ tool: "*", permission: "allow" }] },
      ).permission,
    ).toBe("exclude");

    const narrowed = checkToolPermission(
      {
        name: "mcp__srv__read",
        arguments: {},
        tool: {
          readonly: true,
          evaluateToolCallPolicy: () => "allowedWithPermission",
        },
      },
      { policies: [{ tool: "*", permission: "allow" }] },
    );
    expect(narrowed.permission).toBe("ask");
    expect(narrowed.reason).toBe(TOOL_NARROWED_ALLOW_NOTICE);
  });

  it("does not let overlay catch-all matching treat typed rules as wildcards", () => {
    const base = [
      ...ruleListsToPolicies({ deny: ["path:secrets/**"] }),
      { tool: "*", permission: "ask" as const },
    ];
    const result = applyOverlayPolicies(base, [
      { tool: "*", permission: "allow" },
    ]);
    const permissions: ToolPermissions = { policies: result };
    expect(
      checkToolPermission(
        { name: "Read", arguments: { filepath: "secrets/key.txt" } },
        permissions,
      ).permission,
    ).toBe("exclude");
    expect(
      checkToolPermission(
        { name: "Read", arguments: { filepath: "src/a.ts" } },
        permissions,
      ).permission,
    ).toBe("allow");

    const disableWrite = applyOverlayPolicies(
      ruleListsToPolicies({ allow: ["path:src/**"] }),
      [{ tool: "Write", permission: "exclude" }],
    );
    expect(
      checkToolPermission(
        { name: "Write", arguments: { filepath: "src/a.ts" } },
        { policies: disableWrite },
      ).permission,
    ).toBe("exclude");
  });

  it("carries typed path excludes into search ignore globs", () => {
    expect(
      policySearchIgnorePatterns({
        policies: ruleListsToPolicies({
          deny: ["path:./secrets/**", "command:rm*"],
        }),
      }),
    ).toEqual(["secrets/**"]);
  });
});

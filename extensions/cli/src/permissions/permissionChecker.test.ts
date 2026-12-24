import fs from "fs";
import os from "os";
import path from "path";

import { workspaceRoot } from "core/permissions/workspacePath.js";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { ALL_BUILT_IN_TOOLS } from "core/tools/allBuiltIns.js";

import { DESTRUCTIVE_COMMAND_NOTICE } from "core/permissions/workspaceDestructiveCommands.js";
import {
  DANGEROUS_ALLOW_NOTICE,
  GIT_ALIAS_ALLOW_NOTICE,
  DOCUMENT_ONLY_MODE_DENIAL,
  TOOL_NARROWED_ALLOW_NOTICE,
  checkToolPermission,
  matchesArguments,
  matchesToolPattern,
} from "core/permissions/toolPermissionChecker.js";
import { ToolPermissions } from "core/permissions/types.js";

// Create a mock function for evaluateToolCallPolicy
const mockEvaluateToolCallPolicy = vi.fn();

// Create a mock Bash tool
const mockBashTool = {
  name: "Bash",
  displayName: "Bash",
  description: "Execute bash commands",
  parameters: {
    type: "object" as const,
    properties: {},
  },
  isBuiltIn: true,
  interruptible: "never",
  evaluateToolCallPolicy: mockEvaluateToolCallPolicy,
  run: vi.fn(),
};

const mockSearchEvaluateToolCallPolicy = vi.fn();

// A read-only tool whose own analysis can narrow an allow rule.
const mockSearchTool = {
  name: "Search",
  displayName: "Search",
  description: "Search file contents",
  parameters: {
    type: "object" as const,
    properties: {},
  },
  readonly: true,
  isBuiltIn: true,
  interruptible: "never",
  evaluateToolCallPolicy: mockSearchEvaluateToolCallPolicy,
  run: vi.fn(),
};

// Replace the array contents with our mock tools
ALL_BUILT_IN_TOOLS.length = 0;
ALL_BUILT_IN_TOOLS.push(mockBashTool as any, mockSearchTool as any);

describe("Permission Checker", () => {
  describe("matchesToolPattern", () => {
    it("should match exact tool names", () => {
      expect(matchesToolPattern("readFile", "readFile")).toBe(true);
      expect(matchesToolPattern("writeFile", "readFile")).toBe(false);
    });

    it("should match universal wildcard", () => {
      expect(matchesToolPattern("anyTool", "*")).toBe(true);
      expect(matchesToolPattern("readFile", "*")).toBe(true);
      expect(matchesToolPattern("", "*")).toBe(true);
    });

    it("should match prefix wildcards", () => {
      expect(
        matchesToolPattern("external_ide_getDiagnostics", "external_*"),
      ).toBe(true);
      expect(matchesToolPattern("external_filesystem_read", "external_*")).toBe(
        true,
      );
      expect(matchesToolPattern("builtin_readFile", "external_*")).toBe(false);
    });

    it("should match suffix wildcards", () => {
      expect(matchesToolPattern("readFile", "*File")).toBe(true);
      expect(matchesToolPattern("writeFile", "*File")).toBe(true);
      expect(matchesToolPattern("readData", "*File")).toBe(false);
    });

    it("should match complex wildcard patterns", () => {
      expect(matchesToolPattern("test_function_123", "test_*_123")).toBe(true);
      expect(matchesToolPattern("test_abc_123", "test_*_123")).toBe(true);
      expect(matchesToolPattern("test_function_456", "test_*_123")).toBe(false);
    });

    it("should handle empty strings", () => {
      expect(matchesToolPattern("", "")).toBe(true);
      expect(matchesToolPattern("tool", "")).toBe(false);
      expect(matchesToolPattern("", "tool")).toBe(false);
    });

    it("should handle special regex characters in patterns", () => {
      expect(matchesToolPattern("test.file", "test.file")).toBe(true);
      expect(matchesToolPattern("test_file", "test.file")).toBe(false);
      expect(matchesToolPattern("test[file]", "test[file]")).toBe(true);
      expect(matchesToolPattern("testa", "test[abc]")).toBe(false);
      expect(matchesToolPattern("test[abc]", "test[abc]")).toBe(true);
      expect(matchesToolPattern("test(abc)", "test(abc)")).toBe(true);
      expect(matchesToolPattern("test+plus", "test+plus")).toBe(true);
      expect(matchesToolPattern("test^caret", "test^caret")).toBe(true);
      expect(matchesToolPattern("test$dollar", "test$dollar")).toBe(true);
      expect(matchesToolPattern("test{brace}", "test{brace}")).toBe(true);
      expect(matchesToolPattern("test|pipe", "test|pipe")).toBe(true);
      expect(matchesToolPattern("test\\backslash", "test\\backslash")).toBe(
        true,
      );
    });

    it("should handle wildcard patterns with special regex characters", () => {
      expect(matchesToolPattern("test[abc].txt", "test[abc].*")).toBe(true);
      expect(matchesToolPattern("test[abc]_file", "test[abc].*")).toBe(false);
      expect(matchesToolPattern("external_tool[1]", "external_*")).toBe(true);
      expect(matchesToolPattern("file.test.txt", "*.test.*")).toBe(true);
      expect(matchesToolPattern("(tool)_name", "(tool)*")).toBe(true);
      expect(matchesToolPattern("tool+plus_extra", "tool+plus*")).toBe(true);
    });

    describe("Bash command patterns", () => {
      it("should match Bash command patterns with Bash tool", () => {
        expect(matchesToolPattern("Bash", "Bash(ls*)", { command: "ls" })).toBe(
          true,
        );
        expect(
          matchesToolPattern("Bash", "Bash(ls*)", { command: "ls -la" }),
        ).toBe(true);
        expect(
          matchesToolPattern("Bash", "Bash(ls*)", { command: "pwd" }),
        ).toBe(false);
      });

      it("should match Bash command patterns with Bash display name", () => {
        expect(
          matchesToolPattern("Bash", "Bash(git*)", { command: "git status" }),
        ).toBe(true);
        expect(
          matchesToolPattern("Bash", "Bash(git*)", { command: "git commit" }),
        ).toBe(true);
        expect(
          matchesToolPattern("Bash", "Bash(git*)", { command: "npm install" }),
        ).toBe(false);
      });

      it("should match exact Bash commands", () => {
        expect(matchesToolPattern("Bash", "Bash(ls)", { command: "ls" })).toBe(
          true,
        );
        expect(
          matchesToolPattern("Bash", "Bash(ls)", { command: "ls -la" }),
        ).toBe(false);
      });

      it("should not match Bash patterns for non-bash tools", () => {
        expect(matchesToolPattern("Read", "Bash(ls*)", { command: "ls" })).toBe(
          false,
        );
        expect(
          matchesToolPattern("Write", "Bash(git*)", { command: "git status" }),
        ).toBe(false);
      });

      it("should not match Bash patterns without command argument", () => {
        expect(matchesToolPattern("Bash", "Bash(ls*)", {})).toBe(false);
        expect(
          matchesToolPattern("Bash", "Bash(ls*)", { other: "value" }),
        ).toBe(false);
      });

      it("should handle complex Bash command patterns", () => {
        expect(
          matchesToolPattern("Bash", "Bash(npm*)", { command: "npm install" }),
        ).toBe(true);
        expect(
          matchesToolPattern("Bash", "Bash(npm*)", {
            command: "npm run build",
          }),
        ).toBe(true);
        expect(
          matchesToolPattern("Bash", "Bash(git*commit*)", {
            command: "git commit -m 'test'",
          }),
        ).toBe(true);
      });
    });
  });

  describe("matchesArguments", () => {
    it("should return true when no patterns provided", () => {
      expect(matchesArguments({ path: "/test.txt" })).toBe(true);
      expect(matchesArguments({})).toBe(true);
      expect(matchesArguments({ any: "value" }, undefined)).toBe(true);
    });

    it("should match exact argument values", () => {
      const args = { path: "/test.txt", mode: "read" };
      const patterns = { path: "/test.txt" };
      expect(matchesArguments(args, patterns)).toBe(true);

      const nonMatchingPatterns = { path: "/other.txt" };
      expect(matchesArguments(args, nonMatchingPatterns)).toBe(false);
    });

    it("should match wildcard argument patterns", () => {
      const args = { path: "/any/file.txt", mode: "write" };
      const patterns = { path: "*", mode: "write" };
      expect(matchesArguments(args, patterns)).toBe(true);

      const wildcardOnlyPatterns = { path: "*" };
      expect(matchesArguments(args, wildcardOnlyPatterns)).toBe(true);
    });

    it("should require all patterns to match", () => {
      const args = { path: "/test.txt", mode: "read", format: "json" };
      const allMatchingPatterns = { path: "/test.txt", mode: "read" };
      expect(matchesArguments(args, allMatchingPatterns)).toBe(true);

      const partialMatchingPatterns = { path: "/test.txt", mode: "write" };
      expect(matchesArguments(args, partialMatchingPatterns)).toBe(false);
    });

    it("should handle missing arguments", () => {
      const args = { path: "/test.txt" };
      const patternsRequiringMissing = { path: "/test.txt", mode: "read" };
      expect(matchesArguments(args, patternsRequiringMissing)).toBe(false);
    });

    it("should handle different data types", () => {
      const args = { count: 42, enabled: true, data: null, list: [1, 2, 3] };
      const patterns = { count: 42, enabled: true };
      expect(matchesArguments(args, patterns)).toBe(true);

      const mismatchedPatterns = { count: "42" }; // string vs number
      expect(matchesArguments(args, mismatchedPatterns)).toBe(false);
    });

    it("should handle complex object arguments with reference equality", () => {
      const configObj = { host: "localhost", port: 3000 };
      const optionsArray = ["verbose", "debug"];

      const args = {
        config: configObj,
        options: optionsArray,
      };
      const patterns = {
        config: configObj, // Same reference
        options: optionsArray, // Same reference
      };
      expect(matchesArguments(args, patterns)).toBe(true);

      const differentObjectPatterns = {
        config: { host: "localhost", port: 8080 }, // Different object
      };
      expect(matchesArguments(args, differentObjectPatterns)).toBe(false);

      const differentButEqualObjectPatterns = {
        config: { host: "localhost", port: 3000 }, // Different reference, same content
      };
      expect(matchesArguments(args, differentButEqualObjectPatterns)).toBe(
        false,
      );
    });

    describe("glob pattern matching", () => {
      it("should match glob patterns with asterisk wildcards", () => {
        const args = {
          command: "cd ../projects && ls",
          file_path: "/src/file.ts",
        };

        // Test command patterns
        expect(matchesArguments(args, { command: "cd*" })).toBe(true);
        expect(matchesArguments(args, { command: "*ls" })).toBe(true);
        expect(matchesArguments(args, { command: "*&&*" })).toBe(true);
        expect(matchesArguments(args, { command: "pwd*" })).toBe(false);

        // Test file path patterns
        expect(matchesArguments(args, { file_path: "*.ts" })).toBe(true);
        expect(matchesArguments(args, { file_path: "/src/*" })).toBe(true);
        expect(matchesArguments(args, { file_path: "**/file.ts" })).toBe(true);
        expect(matchesArguments(args, { file_path: "*.js" })).toBe(false);
      });

      it("should match glob patterns with question mark wildcards", () => {
        const args = { command: "git add", file: "test1.js" };

        expect(matchesArguments(args, { command: "git a?d" })).toBe(true);
        expect(matchesArguments(args, { command: "git a??d" })).toBe(false);
        expect(matchesArguments(args, { file: "test?.js" })).toBe(true);
        expect(matchesArguments(args, { file: "test??.js" })).toBe(false);
      });

      it("should match complex glob patterns", () => {
        const args = {
          command: "npm run test:unit",
          path: "/home/user/projects/myapp/src/utils/helper.ts",
        };

        expect(matchesArguments(args, { command: "npm * test:*" })).toBe(true);
        expect(matchesArguments(args, { command: "npm run *:unit" })).toBe(
          true,
        );
        expect(matchesArguments(args, { path: "**/src/**/*.ts" })).toBe(true);
        expect(
          matchesArguments(args, { path: "/home/*/projects/*/src/**" }),
        ).toBe(true);
        expect(matchesArguments(args, { command: "yarn *" })).toBe(false);
      });

      it("should escape special regex characters in glob patterns", () => {
        const args = {
          command: "echo 'test.pattern'",
          regex: "test[0-9]+",
          special: "file(1).txt",
        };

        // Literal dots, brackets, parentheses should match exactly
        expect(matchesArguments(args, { command: "*'test.pattern'*" })).toBe(
          true,
        );
        expect(matchesArguments(args, { regex: "test[0-9]+" })).toBe(true);
        expect(matchesArguments(args, { special: "file(1).txt" })).toBe(true);
        expect(matchesArguments(args, { special: "file(*).txt" })).toBe(true);

        // These should not match due to regex escaping
        expect(matchesArguments(args, { command: "*test_pattern*" })).toBe(
          false,
        );
        expect(matchesArguments(args, { regex: "test*" })).toBe(true); // * is wildcard, + is literal
      });

      it("should handle mixed exact and glob patterns", () => {
        const args = {
          tool: "bash",
          command: "cd projects && npm install",
          flag: "--verbose",
        };

        // Mix of exact and glob matching
        expect(
          matchesArguments(args, {
            tool: "bash", // exact match
            command: "cd*install", // glob match
            flag: "--verbose", // exact match
          }),
        ).toBe(true);

        expect(
          matchesArguments(args, {
            tool: "bash", // exact match
            command: "cd*test", // glob no match
            flag: "--verbose", // exact match
          }),
        ).toBe(false);
      });

      it("should convert non-string values to strings for pattern matching", () => {
        const args = {
          port: 3000,
          enabled: true,
          count: null,
          items: [1, 2, 3],
        };

        expect(matchesArguments(args, { port: "30*" })).toBe(true);
        expect(matchesArguments(args, { enabled: "tr*" })).toBe(true);
        expect(matchesArguments(args, { count: "*" })).toBe(true); // null -> ""
        expect(matchesArguments(args, { items: "*,*,*" })).toBe(true); // array toString

        expect(matchesArguments(args, { port: "40*" })).toBe(false);
        expect(matchesArguments(args, { enabled: "fa*" })).toBe(false);
      });

      it("should handle empty and undefined argument values", () => {
        const args = {
          empty: "",
          undef: undefined,
          zero: 0,
          false_val: false,
        };

        expect(matchesArguments(args, { empty: "*" })).toBe(true);
        expect(matchesArguments(args, { undef: "*" })).toBe(true); // undefined -> ""
        expect(matchesArguments(args, { zero: "*" })).toBe(true); // 0 -> "0"
        expect(matchesArguments(args, { false_val: "*" })).toBe(true); // false -> "false"

        expect(matchesArguments(args, { empty: "nonempty*" })).toBe(false);
        expect(matchesArguments(args, { zero: "1*" })).toBe(false);
      });
    });
  });

  describe("checkToolPermission", () => {
    it("should allow tools with allow permission", () => {
      const permissions: ToolPermissions = {
        policies: [{ tool: "readFile", permission: "allow" }],
      };

      const result = checkToolPermission(
        { name: "readFile", arguments: { path: "/test.txt" } },
        permissions,
      );

      expect(result.permission).toBe("allow");
      expect(result.matchedPolicy?.tool).toBe("readFile");
    });

    it("should ask for tools with ask permission", () => {
      const permissions: ToolPermissions = {
        policies: [{ tool: "writeFile", permission: "ask" }],
      };

      const result = checkToolPermission(
        {
          name: "writeFile",
          arguments: { path: "/test.txt", content: "hello" },
        },
        permissions,
      );

      expect(result.permission).toBe("ask");
      expect(result.matchedPolicy?.tool).toBe("writeFile");
    });

    it("should exclude tools with exclude permission", () => {
      const permissions: ToolPermissions = {
        policies: [{ tool: "runTerminalCommand", permission: "exclude" }],
      };

      const result = checkToolPermission(
        { name: "runTerminalCommand", arguments: { command: "rm -rf /" } },
        permissions,
      );

      expect(result.permission).toBe("exclude");
      expect(result.matchedPolicy?.tool).toBe("runTerminalCommand");
    });

    it("should match wildcard patterns", () => {
      const permissions: ToolPermissions = {
        policies: [
          { tool: "external_*", permission: "ask" },
          { tool: "*", permission: "allow" },
        ],
      };

      const externalResult = checkToolPermission(
        { name: "external_ide_getDiagnostics", arguments: {} },
        permissions,
      );
      expect(externalResult.permission).toBe("ask");
      expect(externalResult.matchedPolicy?.tool).toBe("external_*");

      const builtinResult = checkToolPermission(
        { name: "readFile", arguments: { path: "/test.txt" } },
        permissions,
      );
      expect(builtinResult.permission).toBe("allow");
      expect(builtinResult.matchedPolicy?.tool).toBe("*");
    });

    it("should match based on arguments", () => {
      const permissions: ToolPermissions = {
        policies: [
          {
            tool: "writeFile",
            permission: "exclude",
            argumentMatches: { path: "/sensitive.txt" },
          },
          { tool: "writeFile", permission: "allow" },
        ],
      };

      const sensitiveResult = checkToolPermission(
        {
          name: "writeFile",
          arguments: { path: "/sensitive.txt", content: "data" },
        },
        permissions,
      );
      expect(sensitiveResult.permission).toBe("exclude");

      const normalResult = checkToolPermission(
        {
          name: "writeFile",
          arguments: { path: "/normal.txt", content: "data" },
        },
        permissions,
      );
      expect(normalResult.permission).toBe("allow");
    });

    it("should fall back to ask when no policy matches", () => {
      const permissions: ToolPermissions = {
        policies: [{ tool: "specificTool", permission: "allow" }],
      };

      const result = checkToolPermission(
        { name: "unknownTool", arguments: {} },
        permissions,
      );

      expect(result.permission).toBe("ask");
    });

    it("lets a star rule listed first override every rule below it", () => {
      const permissions: ToolPermissions = {
        policies: [
          { tool: "*", permission: "allow" },
          { tool: "Write", permission: "exclude" },
        ],
      };

      // This is what makes a command-line allow-all override work. It also
      // means the star row has to be first: appending it produces a fallback.
      expect(
        checkToolPermission({ name: "Write", arguments: {} }, permissions)
          .permission,
      ).toBe("allow");
    });

    it("treats a star rule listed last as a fallback", () => {
      const permissions: ToolPermissions = {
        policies: [
          { tool: "Write", permission: "exclude" },
          { tool: "*", permission: "allow" },
        ],
      };

      expect(
        checkToolPermission({ name: "Write", arguments: {} }, permissions)
          .permission,
      ).toBe("exclude");
      expect(
        checkToolPermission({ name: "Read", arguments: {} }, permissions)
          .permission,
      ).toBe("allow");
    });

    it("should match Bash command patterns in checkToolPermission", () => {
      const permissions: ToolPermissions = {
        policies: [
          { tool: "Bash(ls*)", permission: "allow" },
          { tool: "Bash(git*)", permission: "ask" },
          { tool: "Bash", permission: "ask" }, // Fallback for other commands
        ],
      };

      // Should match "Bash(ls*)" pattern and allow
      const lsResult = checkToolPermission(
        { name: "Bash", arguments: { command: "ls -la" } },
        permissions,
      );
      expect(lsResult.permission).toBe("allow");
      expect(lsResult.matchedPolicy?.tool).toBe("Bash(ls*)");

      // Should match "Bash(git*)" pattern and ask
      const gitResult = checkToolPermission(
        { name: "Bash", arguments: { command: "git status" } },
        permissions,
      );
      expect(gitResult.permission).toBe("ask");
      expect(gitResult.matchedPolicy?.tool).toBe("Bash(git*)");

      // Should match general fallback for other commands
      const npmResult = checkToolPermission(
        { name: "Bash", arguments: { command: "npm install" } },
        permissions,
      );
      expect(npmResult.permission).toBe("ask");
      expect(npmResult.matchedPolicy?.tool).toBe("Bash");
    });

    it("should match argument patterns with glob patterns", () => {
      const permissions: ToolPermissions = {
        policies: [
          {
            tool: "Bash",
            permission: "exclude",
            argumentMatches: { command: "rm*" },
          },
          {
            tool: "Write",
            permission: "ask",
            argumentMatches: { file_path: "**/*.ts" },
          },
          {
            tool: "Write",
            permission: "allow",
          },
        ],
      };

      // Should exclude dangerous rm commands
      const rmResult = checkToolPermission(
        { name: "Bash", arguments: { command: "rm -rf /" } },
        permissions,
      );
      expect(rmResult.permission).toBe("exclude");
      expect(rmResult.matchedPolicy?.argumentMatches?.command).toBe("rm*");

      // Should ask for TypeScript files
      const tsResult = checkToolPermission(
        {
          name: "Write",
          arguments: { file_path: "/src/components/Button.ts" },
        },
        permissions,
      );
      expect(tsResult.permission).toBe("ask");
      expect(tsResult.matchedPolicy?.argumentMatches?.file_path).toBe(
        "**/*.ts",
      );

      // Should allow other file writes
      const jsResult = checkToolPermission(
        { name: "Write", arguments: { file_path: "/src/utils/helper.js" } },
        permissions,
      );
      expect(jsResult.permission).toBe("allow");
      expect(jsResult.matchedPolicy?.argumentMatches).toBeUndefined();
    });
  });

  describe("Hybrid Permission Model with Dynamic Evaluation", () => {
    beforeEach(() => {
      // Reset mock between tests
      mockEvaluateToolCallPolicy.mockClear();
    });

    describe("User has Bash in 'allow' mode", () => {
      const permissions: ToolPermissions = {
        policies: [
          { tool: "Bash", permission: "allow" },
          { tool: "*", permission: "ask" },
        ],
      };

      it("should allow safe commands (echo hello)", () => {
        mockEvaluateToolCallPolicy.mockReturnValue("allowedWithoutPermission");

        const result = checkToolPermission(
          { name: "Bash", arguments: { command: "echo hello" } },
          permissions,
        );

        expect(result.permission).toBe("allow"); // User preference wins
        expect(mockEvaluateToolCallPolicy).toHaveBeenCalledWith(
          "allowedWithoutPermission", // converted from "allow"
          { command: "echo hello" },
        );
      });

      it("should narrow a download command behind an allow rule (curl)", () => {
        mockEvaluateToolCallPolicy.mockReturnValue("allowedWithPermission");

        const result = checkToolPermission(
          { name: "Bash", arguments: { command: "curl https://example.com" } },
          permissions,
        );

        // The rule allowed Bash, not the program curl starts. A download can
        // write a file or pipe code into a shell, so the human still decides.
        expect(result.permission).toBe("ask");
        expect(result.reason).toBe(DANGEROUS_ALLOW_NOTICE);
        expect(mockEvaluateToolCallPolicy).toHaveBeenCalledWith(
          "allowedWithoutPermission", // converted from "allow"
          { command: "curl https://example.com" },
        );
      });

      it("should block dangerous commands despite user preference (eval)", () => {
        mockEvaluateToolCallPolicy.mockReturnValue("disabled");

        const result = checkToolPermission(
          { name: "Bash", arguments: { command: "eval 'echo safe'" } },
          permissions,
        );

        expect(result.permission).toBe("exclude"); // Security wins
        expect(mockEvaluateToolCallPolicy).toHaveBeenCalledWith(
          "allowedWithoutPermission", // converted from "allow"
          { command: "eval 'echo safe'" },
        );
      });

      it("should block sudo commands despite user preference", () => {
        mockEvaluateToolCallPolicy.mockReturnValue("disabled");

        const result = checkToolPermission(
          { name: "Bash", arguments: { command: "sudo rm -rf /" } },
          permissions,
        );

        expect(result.permission).toBe("exclude"); // Security wins
      });
    });

    describe("User has Bash in 'ask' mode (default)", () => {
      const permissions: ToolPermissions = {
        policies: [
          { tool: "Bash", permission: "ask" },
          { tool: "*", permission: "ask" },
        ],
      };

      it("should ask for safe commands based on user preference (echo)", () => {
        mockEvaluateToolCallPolicy.mockReturnValue("allowedWithoutPermission");

        const result = checkToolPermission(
          { name: "Bash", arguments: { command: "echo hello" } },
          permissions,
        );

        expect(result.permission).toBe("ask"); // User preference wins
        expect(mockEvaluateToolCallPolicy).toHaveBeenCalledWith(
          "allowedWithPermission", // converted from "ask"
          { command: "echo hello" },
        );
      });

      it("should ask for risky commands (curl)", () => {
        mockEvaluateToolCallPolicy.mockReturnValue("allowedWithPermission");

        const result = checkToolPermission(
          { name: "Bash", arguments: { command: "curl https://example.com" } },
          permissions,
        );

        expect(result.permission).toBe("ask"); // Both agree on "ask"
        expect(mockEvaluateToolCallPolicy).toHaveBeenCalledWith(
          "allowedWithPermission", // converted from "ask"
          { command: "curl https://example.com" },
        );
      });

      it("should block dangerous commands (eval)", () => {
        mockEvaluateToolCallPolicy.mockReturnValue("disabled");

        const result = checkToolPermission(
          { name: "Bash", arguments: { command: "eval 'echo safe'" } },
          permissions,
        );

        expect(result.permission).toBe("exclude"); // Security wins
        expect(mockEvaluateToolCallPolicy).toHaveBeenCalledWith(
          "allowedWithPermission", // converted from "ask"
          { command: "eval 'echo safe'" },
        );
      });

      it("should block rm -rf commands", () => {
        mockEvaluateToolCallPolicy.mockReturnValue("disabled");

        const result = checkToolPermission(
          { name: "Bash", arguments: { command: "rm -rf /tmp/important" } },
          permissions,
        );

        expect(result.permission).toBe("exclude"); // Security wins
      });
    });

    describe("User has Bash in 'exclude' mode", () => {
      const permissions: ToolPermissions = {
        policies: [{ tool: "Bash", permission: "exclude" }],
      };

      it("should always exclude regardless of dynamic evaluation", () => {
        // Even if dynamic evaluation would allow it
        mockEvaluateToolCallPolicy.mockReturnValue("allowedWithoutPermission");

        const result = checkToolPermission(
          { name: "Bash", arguments: { command: "echo hello" } },
          permissions,
        );

        expect(result.permission).toBe("exclude"); // User excluded the tool entirely
        // Exclude is final (audit #16): dynamic evaluation is not even
        // consulted, so it cannot widen the verdict.
        expect(mockEvaluateToolCallPolicy).not.toHaveBeenCalled();
      });
    });

    describe("Comprehensive command testing", () => {
      const permissions: ToolPermissions = {
        policies: [{ tool: "Bash", permission: "allow" }],
      };

      const testCases = [
        // Safe commands
        {
          command: "ls",
          dynamicResult: "allowedWithoutPermission",
          expected: "allow",
        },
        {
          command: "pwd",
          dynamicResult: "allowedWithoutPermission",
          expected: "allow",
        },
        {
          command: "date",
          dynamicResult: "allowedWithoutPermission",
          expected: "allow",
        },
        {
          command: "echo test",
          dynamicResult: "allowedWithoutPermission",
          expected: "allow",
        },
        {
          command: "git status",
          dynamicResult: "allowedWithoutPermission",
          expected: "allow",
        },

        // Risky commands (user preference wins when not disabled)
        {
          command: "npm install pkg",
          dynamicResult: "allowedWithPermission",
          expected: "allow",
        },
        {
          command: "rm file.txt",
          dynamicResult: "allowedWithPermission",
          expected: "allow",
        },

        // Commands that start another program are narrowed back to an ask
        {
          command: "curl https://api.example.com",
          dynamicResult: "allowedWithPermission",
          expected: "ask",
        },
        {
          command: "wget https://example.com/file",
          dynamicResult: "allowedWithPermission",
          expected: "ask",
        },
        {
          command: "python3 -c 'print(1)'",
          dynamicResult: "allowedWithPermission",
          expected: "ask",
        },
        {
          command: "npm run build",
          dynamicResult: "allowedWithPermission",
          expected: "ask",
        },

        // Dangerous commands (always blocked)
        {
          command: "sudo rm -rf /",
          dynamicResult: "disabled",
          expected: "exclude",
        },
        {
          command: "exec bash",
          dynamicResult: "disabled",
          expected: "exclude",
        },
        {
          command: "eval 'malicious code'",
          dynamicResult: "disabled",
          expected: "exclude",
        },
        { command: "rm -rf /", dynamicResult: "disabled", expected: "exclude" },
      ];

      testCases.forEach(({ command, dynamicResult, expected }) => {
        it(`should handle '${command}' correctly`, () => {
          mockEvaluateToolCallPolicy.mockReturnValue(dynamicResult);

          const result = checkToolPermission(
            { name: "Bash", arguments: { command } },
            permissions,
          );

          expect(result.permission).toBe(expected);
        });
      });
    });

    describe("Edge cases", () => {
      it("should handle tools without dynamic evaluation", () => {
        const permissions: ToolPermissions = {
          policies: [{ tool: "Read", permission: "allow" }],
        };

        const result = checkToolPermission(
          { name: "Read", arguments: { path: "/tmp/file.txt" } },
          permissions,
        );

        expect(result.permission).toBe("allow");
        expect(mockEvaluateToolCallPolicy).not.toHaveBeenCalled();
      });

      it("should use default 'ask' when no policy matches", () => {
        const permissions: ToolPermissions = {
          policies: [],
        };

        mockEvaluateToolCallPolicy.mockReturnValue("allowedWithPermission");

        const result = checkToolPermission(
          { name: "Bash", arguments: { command: "echo test" } },
          permissions,
        );

        expect(result.permission).toBe("ask"); // Default fallback, user preference wins
        expect(mockEvaluateToolCallPolicy).toHaveBeenCalledWith(
          "allowedWithPermission", // converted from default "ask"
          { command: "echo test" },
        );
      });

      it("should handle null/undefined arguments gracefully", () => {
        mockEvaluateToolCallPolicy.mockReturnValue("allowedWithPermission");

        const permissions: ToolPermissions = {
          policies: [{ tool: "Bash", permission: "allow" }],
        };

        const result = checkToolPermission(
          { name: "Bash", arguments: {} },
          permissions,
        );

        expect(result.permission).toBe("allow");
        expect(mockEvaluateToolCallPolicy).toHaveBeenCalledWith(
          "allowedWithoutPermission",
          {},
        );
      });

      it("should maintain matched policy information", () => {
        mockEvaluateToolCallPolicy.mockReturnValue("allowedWithoutPermission");

        const policy = { tool: "Bash", permission: "allow" as const };
        const permissions: ToolPermissions = {
          policies: [policy],
        };

        const result = checkToolPermission(
          { name: "Bash", arguments: { command: "ls" } },
          permissions,
        );

        expect(result.matchedPolicy).toBe(policy);
      });
    });
  });
});

describe("dangerous allow prefixes", () => {
  beforeEach(() => {
    mockEvaluateToolCallPolicy.mockReset();
  });

  const blanketAllow: ToolPermissions = {
    policies: [{ tool: "Bash", permission: "allow" }],
  };

  it("narrows an interpreter behind a blanket allow", () => {
    const result = checkToolPermission(
      { name: "Bash", arguments: { command: "python3 -c 'print(1)'" } },
      blanketAllow,
    );

    expect(result.permission).toBe("ask");
    expect(result.reason).toBe(DANGEROUS_ALLOW_NOTICE);
    expect(result.matchedPolicy?.tool).toBe("Bash");
  });

  it("narrows a shape rule written for the interpreter's first word", () => {
    // What runs inside python3 is unknown, so the shape rule no
    // longer matches the command at all (external audit #16): the
    // call falls back to asking, with no allow policy matched.
    const result = checkToolPermission(
      { name: "Bash", arguments: { command: "python3 tool.py" } },
      { policies: [{ tool: "Bash(python3*)", permission: "allow" }] },
    );

    expect(result.permission).toBe("ask");
    expect(result.matchedPolicy).toBeUndefined();
  });

  it("narrows a config-defined git call behind any allow", () => {
    // Neither the blanket allow, a git shape rule, nor the exact line
    // contains what the alias expands to.
    for (const policies of [
      blanketAllow,
      { policies: [{ tool: "Bash(git*)", permission: "allow" as const }] },
      {
        policies: [{ tool: "Bash(git wipe)", permission: "allow" as const }],
      },
    ]) {
      const result = checkToolPermission(
        { name: "Bash", arguments: { command: "git wipe" } },
        policies,
      );
      expect(result.permission).toBe("ask");
      expect(result.reason).toBe(GIT_ALIAS_ALLOW_NOTICE);
    }
    // The built-in spelling stays allowed, and the explicit bypass is the
    // one override that still answers for an alias.
    expect(
      checkToolPermission(
        { name: "Bash", arguments: { command: "git status" } },
        blanketAllow,
      ).permission,
    ).toBe("allow");
    expect(
      checkToolPermission(
        { name: "Bash", arguments: { command: "git wipe" } },
        {
          policies: [
            { tool: "*", permission: "allow", allowUnsafeCalls: true },
          ],
        },
      ).permission,
    ).toBe("allow");
  });

  it("keeps a plain command behind the same allow", () => {
    const result = checkToolPermission(
      { name: "Bash", arguments: { command: "ls -la" } },
      blanketAllow,
    );

    expect(result.permission).toBe("allow");
    expect(result.reason).toBeUndefined();
  });

  it("judges every segment of a chain", () => {
    const result = checkToolPermission(
      { name: "Bash", arguments: { command: "ls && python3 tool.py" } },
      blanketAllow,
    );

    expect(result.permission).toBe("ask");
  });

  it("env is not a read-only shortcut at all (audit #16)", () => {
    // `env` executes its argument, so it left the read-only list: the
    // call stays an ask and the read-only shortcut never fires.
    const result = checkToolPermission(
      { name: "Bash", arguments: { command: "env python3 -c 'print(1)'" } },
      { policies: [{ tool: "Bash", permission: "ask", readOnlyAllow: true }] },
    );

    expect(result.permission).toBe("ask");
    expect(result.reason).toBeUndefined();
  });

  it("leaves the explicit bypass rule alone", () => {
    const result = checkToolPermission(
      { name: "Bash", arguments: { command: "python3 tool.py" } },
      {
        policies: [{ tool: "*", permission: "allow", allowUnsafeCalls: true }],
      },
    );

    expect(result.permission).toBe("allow");
  });

  it("does not read another tool's arguments as a command", () => {
    const result = checkToolPermission(
      { name: "Search", arguments: { command: "python3 tool.py" } },
      { policies: [{ tool: "Search", permission: "allow" }] },
    );

    expect(result.permission).toBe("allow");
  });

  it("leaves a call without a command alone", () => {
    const result = checkToolPermission(
      { name: "Bash", arguments: {} },
      blanketAllow,
    );

    expect(result.permission).toBe("allow");
  });
});

describe("the destructive-command gate", () => {
  beforeEach(() => {
    mockEvaluateToolCallPolicy.mockReset();
  });

  const blanketAllow: ToolPermissions = {
    policies: [{ tool: "Bash", permission: "allow" }],
  };

  const destructive = [
    "git reset --hard",
    "git reset --hard HEAD~1",
    "git checkout -- src/app.ts",
    "git checkout .",
    "git clean -fd",
    "git restore src/app.ts",
    "git branch -D old-work",
    "git stash drop",
    "git push --force origin main",
    "git filter-branch --all",
    `rm -rf ${path.join(os.tmpdir(), "tnt-gate-outside")}`,
  ];

  it.each(destructive)("turns an allow rule into an ask for %s", (command) => {
    const result = checkToolPermission(
      { name: "Bash", arguments: { command } },
      blanketAllow,
    );

    // The rule allowed Bash, not this call: the human reads it again.
    expect(result.permission).toBe("ask");
    expect(result.reason).toBe(DESTRUCTIVE_COMMAND_NOTICE);
    expect(result.matchedPolicy?.tool).toBe("Bash");
  });

  it("keeps the explicit bypass override", () => {
    const result = checkToolPermission(
      { name: "Bash", arguments: { command: "git reset --hard" } },
      {
        policies: [{ tool: "*", permission: "allow", allowUnsafeCalls: true }],
      },
    );

    expect(result.permission).toBe("allow");
  });

  it("leaves a large reversible edit and an ordinary removal alone", () => {
    for (const command of [
      "git status",
      "git add .",
      "npm install pkg",
      "rm -rf node_modules",
      "rm file.txt",
    ]) {
      const result = checkToolPermission(
        { name: "Bash", arguments: { command } },
        blanketAllow,
      );
      expect(result.permission, command).toBe("allow");
    }
  });

  it("does not read another tool's arguments as a command", () => {
    const result = checkToolPermission(
      { name: "Search", arguments: { command: "git reset --hard" } },
      { policies: [{ tool: "Search", permission: "allow" }] },
    );

    expect(result.permission).toBe("allow");
  });
});

describe("read-only tool policy escalation", () => {
  beforeEach(() => {
    mockSearchEvaluateToolCallPolicy.mockReset();
  });

  const allowSearch: ToolPermissions = {
    policies: [{ tool: "Search", permission: "allow" }],
  };

  it("turns an allow into an ask when the tool says the call leaves its area", () => {
    mockSearchEvaluateToolCallPolicy.mockReturnValue("allowedWithPermission");

    const result = checkToolPermission(
      { name: "Search", arguments: { path: "/elsewhere" } },
      allowSearch,
    );

    expect(result.permission).toBe("ask");
    expect(result.reason).toBe(TOOL_NARROWED_ALLOW_NOTICE);
  });

  it("keeps an allow when the tool proves the call safe", () => {
    mockSearchEvaluateToolCallPolicy.mockReturnValue(
      "allowedWithoutPermission",
    );

    const result = checkToolPermission(
      { name: "Search", arguments: { path: "src" } },
      allowSearch,
    );

    expect(result.permission).toBe("allow");
    expect(result.reason).toBeUndefined();
  });

  it("keeps the tool's own refusal first", () => {
    mockSearchEvaluateToolCallPolicy.mockReturnValue("disabled");

    const result = checkToolPermission(
      { name: "Search", arguments: { path: "/elsewhere" } },
      allowSearch,
    );

    expect(result.permission).toBe("exclude");
  });

  it("does not widen a policy that already refuses the tool", () => {
    mockSearchEvaluateToolCallPolicy.mockReturnValue("allowedWithPermission");

    const result = checkToolPermission(
      { name: "Search", arguments: { path: "src" } },
      { policies: [{ tool: "Search", permission: "exclude" }] },
    );

    expect(result.permission).toBe("exclude");
  });

  it("leaves the explicit bypass rule alone", () => {
    mockSearchEvaluateToolCallPolicy.mockReturnValue("allowedWithPermission");

    const result = checkToolPermission(
      { name: "Search", arguments: { path: "/elsewhere" } },
      {
        policies: [{ tool: "*", permission: "allow", allowUnsafeCalls: true }],
      },
    );

    expect(result.permission).toBe("allow");
  });

  it("does not apply to a tool that is not read-only", () => {
    // Bash's own hook speaks about the command, not about a target root, and
    // an allow rule for a plain command still stands.
    mockEvaluateToolCallPolicy.mockReturnValue("allowedWithPermission");

    const result = checkToolPermission(
      { name: "Bash", arguments: { command: "echo hello" } },
      { policies: [{ tool: "Bash", permission: "allow" }] },
    );

    expect(result.permission).toBe("allow");
  });
});

describe("documentation-only policy", () => {
  const permissions: ToolPermissions = {
    policies: [
      { tool: "Write", permission: "allow", docsOnly: true },
      { tool: "Edit", permission: "allow", docsOnly: true },
      { tool: "MultiEdit", permission: "allow", docsOnly: true },
      { tool: "*", permission: "ask" },
    ],
  };

  it("should allow writing a documentation file", () => {
    const result = checkToolPermission(
      { name: "Write", arguments: { filepath: "docs/plan.md" } },
      permissions,
    );

    expect(result.permission).toBe("allow");
  });

  it("should refuse a source file and explain the refusal", () => {
    const result = checkToolPermission(
      { name: "Edit", arguments: { file_path: "src/index.ts" } },
      permissions,
    );

    expect(result.permission).toBe("exclude");
    expect(result.reason).toBe(DOCUMENT_ONLY_MODE_DENIAL);
  });

  it("should refuse an extension it does not recognise", () => {
    const result = checkToolPermission(
      { name: "MultiEdit", arguments: { file_path: "scripts/deploy.sh" } },
      permissions,
    );

    expect(result.permission).toBe("exclude");
  });

  it("should leave a call without a path to the tool", () => {
    const result = checkToolPermission(
      { name: "Write", arguments: {} },
      permissions,
    );

    expect(result.permission).toBe("allow");
  });

  it("should refuse a call that names no recognised file argument", () => {
    const result = checkToolPermission(
      { name: "Write", arguments: { path: "docs/plan.md", content: "x" } },
      permissions,
    );

    expect(result.permission).toBe("exclude");
    expect(result.reason).toBe(DOCUMENT_ONLY_MODE_DENIAL);
  });

  it("judges every path a patch names, not only an argument", () => {
    const permissions: ToolPermissions = {
      policies: [{ tool: "ApplyPatch", permission: "allow", docsOnly: true }],
    };
    const check = (patch: string) =>
      checkToolPermission(
        { name: "ApplyPatch", arguments: { patch } },
        permissions,
      );

    const docsOnlyPatch = [
      "*** Begin Patch",
      "*** Update File: docs/plan.md",
      "+# heading",
      "*** Add File: docs/notes.md",
      "+notes",
      "*** End Patch",
    ].join("\n");
    expect(check(docsOnlyPatch).permission).toBe("allow");

    const mixedPatch = [
      "*** Begin Patch",
      "*** Update File: docs/plan.md",
      "+# heading",
      "*** Update File: src/app.ts",
      "+export const x = 1;",
      "*** End Patch",
    ].join("\n");
    const result = check(mixedPatch);
    expect(result.permission).toBe("exclude");
    expect(result.reason).toBe(DOCUMENT_ONLY_MODE_DENIAL);
  });

  it("should not narrow write tools that omit the flag", () => {
    const result = checkToolPermission(
      { name: "Write", arguments: { filepath: "src/index.ts" } },
      { policies: [{ tool: "Write", permission: "allow" }] },
    );

    expect(result.permission).toBe("allow");
  });
});

describe("workspace-only policy", () => {
  const permissions: ToolPermissions = {
    policies: [
      { tool: "Write", permission: "allow", workspaceOnly: true },
      { tool: "Edit", permission: "allow", workspaceOnly: true },
      { tool: "*", permission: "ask" },
    ],
  };
  const outside = path.join(process.cwd(), "..", "tnt-elsewhere", "notes.md");

  it("leaves a write inside the workspace allowed", () => {
    const result = checkToolPermission(
      { name: "Write", arguments: { filepath: "docs/plan.md" } },
      permissions,
    );

    expect(result.permission).toBe("allow");
    expect(result.reason).toBeUndefined();
  });

  it("escalates a write that lands outside the workspace", () => {
    const result = checkToolPermission(
      { name: "Write", arguments: { filepath: outside, content: "x" } },
      permissions,
    );

    // Not a refusal: the human may well mean this write. The point is that a
    // policy that allows Write does not also get to decide where it goes.
    expect(result.permission).toBe("ask");
    expect(result.reason).toContain("Outside the workspace");
    expect(result.reason).toContain(outside);
    expect(result.reason).toContain(workspaceRoot());
  });

  it("escalates the file_path argument name as well", () => {
    const result = checkToolPermission(
      { name: "Edit", arguments: { file_path: outside } },
      permissions,
    );

    expect(result.permission).toBe("ask");
  });

  it("leaves a call without a path to the tool", () => {
    const result = checkToolPermission(
      { name: "Write", arguments: {} },
      permissions,
    );

    expect(result.permission).toBe("allow");
  });

  it("escalates a write through a symlink that leaves the workspace", () => {
    const outsideDir = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-outside-"));
    const link = path.join(
      process.cwd(),
      `.tnt-write-link-${process.pid}-${Date.now()}`,
    );
    try {
      fs.symlinkSync(outsideDir, link);
      const result = checkToolPermission(
        {
          name: "Write",
          arguments: { filepath: path.join(link, "notes.md"), content: "x" },
        },
        permissions,
      );

      expect(result.permission).toBe("ask");
    } finally {
      fs.rmSync(link, { force: true, recursive: true });
      fs.rmSync(outsideDir, { recursive: true, force: true });
    }
  });

  it("escalates a path it cannot name", () => {
    const result = checkToolPermission(
      { name: "Write", arguments: { content: "x" } },
      permissions,
    );

    expect(result.permission).toBe("ask");
    expect(result.reason).toContain("the path this call names");
  });

  it("escalates a patch whose last path leaves the workspace", () => {
    const patch = [
      "*** Begin Patch",
      "*** Update File: docs/plan.md",
      "+# heading",
      `*** Update File: ${outside}`,
      "+x",
      "*** End Patch",
    ].join("\n");

    const result = checkToolPermission(
      { name: "ApplyPatch", arguments: { patch } },
      {
        policies: [
          { tool: "ApplyPatch", permission: "allow", workspaceOnly: true },
        ],
      },
    );

    expect(result.permission).toBe("ask");
    expect(result.reason).toContain(outside);
  });

  it("leaves a patch that stays inside the workspace allowed", () => {
    const patch = [
      "*** Begin Patch",
      "*** Update File: docs/plan.md",
      "+# heading",
      "*** End Patch",
    ].join("\n");

    const result = checkToolPermission(
      { name: "ApplyPatch", arguments: { patch } },
      {
        policies: [
          { tool: "ApplyPatch", permission: "allow", workspaceOnly: true },
        ],
      },
    );

    expect(result.permission).toBe("allow");
  });

  it("escalates a patch it cannot read", () => {
    const result = checkToolPermission(
      { name: "ApplyPatch", arguments: { patch: "not a patch" } },
      {
        policies: [
          { tool: "ApplyPatch", permission: "allow", workspaceOnly: true },
        ],
      },
    );

    expect(result.permission).toBe("ask");
    expect(result.reason).toContain("the path this call names");
  });

  it("does not narrow write tools that omit the flag", () => {
    const result = checkToolPermission(
      { name: "Write", arguments: { filepath: outside } },
      { policies: [{ tool: "Write", permission: "allow" }] },
    );

    expect(result.permission).toBe("allow");
  });

  it("beats an allow rule a later policy would grant", () => {
    // First match wins, so a user rule without the flag that comes first is the
    // documented way to widen a run past the workspace.
    const widened: ToolPermissions = {
      policies: [
        { tool: "Write", permission: "allow" },
        { tool: "Write", permission: "allow", workspaceOnly: true },
      ],
    };
    const result = checkToolPermission(
      { name: "Write", arguments: { filepath: outside } },
      widened,
    );

    expect(result.permission).toBe("allow");
  });
});

/**
 * The rule layer a PreToolUse "allow" must pass through: the hook decision is
 * only a prompt waiver, so these checkToolPermission verdicts are what the
 * execution path consults on every call, hook or no hook. A command-scoped
 * deny refuses outright and a command-scoped ask escalates - neither is
 * something the hook may overwrite.
 */
describe("the rule layer a hook allow cannot bypass", () => {
  beforeEach(() => {
    mockEvaluateToolCallPolicy.mockImplementation(
      (basePolicy: string) => basePolicy,
    );
  });

  afterEach(() => {
    mockEvaluateToolCallPolicy.mockReset();
  });

  it("denies a command an explicit deny rule names", () => {
    const permissions: ToolPermissions = {
      policies: [
        { tool: "Bash(rm -rf dist)", permission: "exclude" },
        { tool: "*", permission: "allow" },
      ],
    };

    const result = checkToolPermission(
      { name: "Bash", arguments: { command: "rm -rf dist" } },
      permissions,
    );

    expect(result.permission).toBe("exclude");
  });

  it("keeps a command an ask rule names on the ask path", () => {
    const permissions: ToolPermissions = {
      policies: [
        { tool: "Bash(rm -rf dist)", permission: "ask" },
        { tool: "*", permission: "allow" },
      ],
    };

    const result = checkToolPermission(
      { name: "Bash", arguments: { command: "rm -rf dist" } },
      permissions,
    );

    expect(result.permission).toBe("ask");
  });

  it("still lets the star rule allow what no specific rule touched", () => {
    const permissions: ToolPermissions = {
      policies: [
        { tool: "Bash(rm -rf dist)", permission: "exclude" },
        { tool: "*", permission: "allow" },
      ],
    };

    const result = checkToolPermission(
      { name: "Bash", arguments: { command: "ls -la" } },
      permissions,
    );

    expect(result.permission).toBe("allow");
  });
});

describe("attachment store Read allowlist", () => {
  let dir: string;
  let previous: string | undefined;

  beforeEach(() => {
    dir = fs.realpathSync(
      fs.mkdtempSync(path.join(os.tmpdir(), "tnt-attachments-")),
    );
    previous = process.env.TNT_ATTACHMENTS_DIR;
    process.env.TNT_ATTACHMENTS_DIR = dir;
  });

  afterEach(() => {
    if (previous === undefined) {
      delete process.env.TNT_ATTACHMENTS_DIR;
    } else {
      process.env.TNT_ATTACHMENTS_DIR = previous;
    }
    fs.rmSync(dir, { recursive: true, force: true });
  });

  const askAll: ToolPermissions = {
    policies: [{ tool: "*", permission: "ask" }],
  };

  it("allows Read inside the attachment store without asking", () => {
    const image = path.join(dir, "ab", "abc.png");
    expect(
      checkToolPermission(
        { name: "Read", arguments: { filepath: image } },
        askAll,
      ).permission,
    ).toBe("allow");
  });

  it("does not extend the allowance to other tools or other paths", () => {
    const image = path.join(dir, "ab", "abc.png");
    expect(
      checkToolPermission(
        { name: "Write", arguments: { filepath: image } },
        askAll,
      ).permission,
    ).toBe("ask");
    expect(
      checkToolPermission(
        { name: "Read", arguments: { filepath: "/etc/passwd" } },
        askAll,
      ).permission,
    ).toBe("ask");
    // A traversal that leaves the store is outside it.
    expect(
      checkToolPermission(
        {
          name: "Read",
          arguments: { filepath: path.join(dir, "..", "secret.png") },
        },
        askAll,
      ).permission,
    ).toBe("ask");
  });

  it("still honours an explicit exclude of Read", () => {
    expect(
      checkToolPermission(
        {
          name: "Read",
          arguments: { filepath: path.join(dir, "ab", "abc.png") },
        },
        { policies: [{ tool: "Read", permission: "exclude" }] },
      ).permission,
    ).toBe("exclude");
  });
});

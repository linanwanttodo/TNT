import { generatePolicyRule } from "./policyWriter.js";

describe("policyWriter", () => {
  describe("generatePolicyRule", () => {
    it("scopes regular tools to the approved argument (audit #16)", () => {
      // A bare tool name would approve every future call, not this one.
      expect(generatePolicyRule("Read", { file_path: "/test" })).toBe(
        "Read(/test)",
      );
      expect(
        generatePolicyRule("Write", { file_path: "/test", content: "test" }),
      ).toBe("Write(/test)");
      expect(generatePolicyRule("List", { path: "/test" })).toBe("List(/test)");
      expect(generatePolicyRule("Search", { pattern: "test" })).toBe(
        "Search(test)",
      );
      expect(generatePolicyRule("Grep", { pattern: "test" })).toBe(
        "Grep(test)",
      );
    });

    it("should generate command-specific patterns for Bash tool", () => {
      expect(generatePolicyRule("Bash", { command: "ls -la" })).toBe(
        "Bash(ls*)",
      );
      expect(generatePolicyRule("Bash", { command: "git status" })).toBe(
        "Bash(git status*)",
      );
      expect(generatePolicyRule("Bash", { command: "npm install" })).toBe(
        "Bash(npm install*)",
      );
    });

    it("writes the whole line for a chain, not a prefix over it", () => {
      // Bash(ls*) used to be the result here, which granted every ls-shaped
      // command forever on the strength of one approval that also ran echo.
      expect(
        generatePolicyRule("Bash", { command: "ls -la && echo test" }),
      ).toBe("Bash(ls -la && echo test)");
      expect(
        generatePolicyRule("Bash", {
          command: "find . -name '*.ts' | head -10",
        }),
      ).toBe("Bash(find . -name '*.ts' | head -10)");
      expect(
        generatePolicyRule("Bash", { command: "  grep -r test .  " }),
      ).toBe("Bash(grep*)");
    });

    it("keeps a subcommand shape from reaching a sibling subcommand", () => {
      // Approving `git status` used to write Bash(git*), which the rule
      // matcher would then apply to `git push --force`. The shape carries the
      // subcommand, so status never speaks for push.
      expect(generatePolicyRule("Bash", { command: "git status" })).toBe(
        "Bash(git status*)",
      );
      expect(generatePolicyRule("Bash", { command: "npm run build" })).toBe(
        "Bash(npm run*)",
      );
    });

    it("writes the exact line when the command can do more than its name says", () => {
      // Bash(git*) here would grant git reset and git push on the strength of an
      // approval for one push, so the rule is the line the user read.
      expect(
        generatePolicyRule("Bash", { command: "git push origin main" }),
      ).toBe("Bash(git push origin main)");
      expect(generatePolicyRule("Bash", { command: "rm -rf build" })).toBe(
        "Bash(rm -rf build)",
      );
      expect(generatePolicyRule("Bash", { command: "npm publish" })).toBe(
        "Bash(npm publish)",
      );
      // An ordinary command still gets the reusable shape.
      expect(generatePolicyRule("Bash", { command: "git status" })).toBe(
        "Bash(git status*)",
      );
    });

    it("writes the exact line for a config-defined git call", () => {
      // Bash(git wipe*) would grant whatever the alias expands to next.
      expect(generatePolicyRule("Bash", { command: "git wipe --all" })).toBe(
        "Bash(git wipe --all)",
      );
      expect(
        generatePolicyRule("Bash", {
          command: "git -c alias.wipe=clean wipe",
        }),
      ).toBe("Bash(git -c alias.wipe=clean wipe)");
    });

    it("refuses to persist a rule when Bash has no command to scope", () => {
      expect(generatePolicyRule("Bash", {})).toBeUndefined();
      expect(generatePolicyRule("Bash", { command: "" })).toBeUndefined();
      expect(generatePolicyRule("Bash", { command: "   " })).toBeUndefined();
    });

    it("should use exact tool names without normalization", () => {
      expect(generatePolicyRule("bash", { command: "ls" })).toBeUndefined();
      expect(generatePolicyRule("BASH", { command: "pwd" })).toBeUndefined();
      expect(generatePolicyRule("read", { file_path: "/test" })).toBe(
        "read(/test)",
      );
      expect(
        generatePolicyRule("write", { file_path: "/test", content: "test" }),
      ).toBe("write(/test)");
    });
  });
});

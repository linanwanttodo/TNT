import { generatePolicyRule } from "./policyWriter.js";

describe("policyWriter verification", () => {
  it("scopes tools to the approved argument (audit #16)", () => {
    expect(generatePolicyRule("Edit", { filepath: "test.txt" })).toBe(
      "Edit(test.txt)",
    );
    expect(generatePolicyRule("Write", { filepath: "test.txt" })).toBe(
      "Write(test.txt)",
    );
    expect(generatePolicyRule("Read", { filepath: "test.txt" })).toBe(
      "Read(test.txt)",
    );

    // Test Bash tool with commands
    expect(generatePolicyRule("Bash", { command: "ls -la" })).toBe("Bash(ls*)");
  });

  it("should use exact tool names without case normalization", () => {
    expect(generatePolicyRule("edit", { filepath: "test.txt" })).toBe(
      "edit(test.txt)",
    );
    expect(generatePolicyRule("EDIT", { filepath: "test.txt" })).toBe(
      "EDIT(test.txt)",
    );
    expect(generatePolicyRule("Edit", { filepath: "test.txt" })).toBe(
      "Edit(test.txt)",
    );
  });
});

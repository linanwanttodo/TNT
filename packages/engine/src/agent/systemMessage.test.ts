import path from "path";
import { fileURLToPath } from "url";

import { beforeAll, describe, expect, it, vi } from "vitest";

// Use the actual implementation instead of the mocked one
vi.unmock("./systemMessage.js");
const { constructSystemMessage } = await import("./systemMessage.js");

const CLI_ROOT = path.resolve(
  path.dirname(fileURLToPath(import.meta.url)),
  "../../../../extensions/cli",
);
beforeAll(() => {
  process.chdir(CLI_ROOT);
});

// Mock the service container to avoid "No factory registered for service 'config'" error
vi.mock("../services/ServiceContainer.js", () => ({
  serviceContainer: {
    get: vi.fn().mockResolvedValue({ config: { rules: [] } }),
    set: vi.fn(),
  },
}));

// Mock processRule to avoid file system operations in tests
vi.mock("../config/hubLoader.js", () => ({
  processRule: vi
    .fn()
    .mockImplementation((spec: string) => Promise.resolve(spec)),
}));

const PLAN_MODE_STRING = "You are operating in _Plan Mode_";

describe("constructSystemMessage", () => {
  it("should return base system message with rules when additionalRules is provided", async () => {
    const rules = ["These are the rules for the assistant."];
    const result = await constructSystemMessage("default", rules);

    expect(result).toContain("You are an agent in TNT");
    expect(result).toContain('<context name="userRules">');
    expect(result).toContain(rules[0]);
    expect(result).toContain("</context>");
  });

  it("should return base system message with agent content when no rules but agent file exists", async () => {
    // The implementation checks for agent files like AGENTS.md which exists in this project
    const result = await constructSystemMessage("default");

    expect(result).toContain("You are an agent in TNT");
    expect(result).toContain('<context name="userRules">');
    expect(result).toContain("AGENTS.md");
  });

  it("should include base system message components", async () => {
    const result = await constructSystemMessage("default");

    expect(result).toContain("You are an agent in TNT");
    expect(result).toContain("<env>");
    expect(result).toContain('<context name="gitStatus">');
  });

  it("should keep emoji and decorative headings out of answers", async () => {
    const result = await constructSystemMessage("default");

    expect(result).toContain(
      "Use plain Markdown without emoji or decorative headings",
    );
    expect(result).toContain("or decorative headings");
  });

  it("should handle whitespace-only rules message", async () => {
    const result = await constructSystemMessage("default", ["   "]);

    expect(result).toContain("You are an agent in TNT");
    expect(result).toContain('<context name="userRules">');
  });

  it("should include working directory information", async () => {
    const result = await constructSystemMessage("default");

    expect(result).toContain("Working directory:");
    expect(result).toContain("<env>");
  });

  it("should include platform information", async () => {
    const result = await constructSystemMessage("default");

    expect(result).toContain("Platform:");
  });

  it("should include current date", async () => {
    const result = await constructSystemMessage("default");

    expect(result).toContain("Today's date:");
    expect(result).toContain(new Date().toISOString().split("T")[0]);
  });

  it("should format rules section correctly", async () => {
    const rulesMessage = "Rule 1: Do this\nRule 2: Do that";
    const result = await constructSystemMessage("default", [rulesMessage]);

    expect(result).toContain('<context name="userRules">');
    expect(result).toContain(rulesMessage);
    expect(result).toContain("</context>");
  });

  it("should handle multiline rules message", async () => {
    const rulesMessage = `Rule 1: First rule
Rule 2: Second rule
Rule 3: Third rule`;
    const result = await constructSystemMessage("default", [rulesMessage]);

    expect(result).toContain(rulesMessage);
    expect(result).toContain('<context name="userRules">');
    expect(result).toContain("</context>");
  });

  it("should handle special characters in rules message", async () => {
    const rulesMessage = "Rule with <special> characters & symbols!";
    const result = await constructSystemMessage("default", [rulesMessage]);

    expect(result).toContain(rulesMessage);
    expect(result).toContain('<context name="userRules">');
  });

  it("should handle very long rules message", async () => {
    const rulesMessage = "A".repeat(1000);
    const result = await constructSystemMessage("default", [rulesMessage]);

    expect(result).toContain(rulesMessage);
    expect(result).toContain('<context name="userRules">');
  });

  it("should combine rules and agent content when both are present", async () => {
    const rulesMessage = "These are the rules.";
    const result = await constructSystemMessage("default", [rulesMessage]);

    expect(result).toContain('<context name="userRules">');
    expect(result).toContain(rulesMessage);
    expect(result).toContain("AGENTS.md");
    expect(result).toContain("</context>");
  });

  it("should add headless mode instructions when headless is true", async () => {
    const result = await constructSystemMessage(
      "default",
      undefined,
      undefined,
      true,
    );

    expect(result).toContain("You are an agent in TNT");
    expect(result).toContain("IMPORTANT: You are running in headless mode");
    expect(result).toContain("Provide only the final answer");
    expect(result).toContain("Omit progress commentary and private reasoning");
  });

  it("should not add headless mode instructions when headless is false", async () => {
    const result = await constructSystemMessage(
      "default",
      undefined,
      undefined,
      false,
    );

    expect(result).toContain("You are an agent in TNT");
    expect(result).not.toContain("IMPORTANT: You are running in headless mode");
    expect(result).not.toContain("Provide only the final answer");
  });

  it("should not add headless mode instructions when headless is undefined", async () => {
    const result = await constructSystemMessage("default");

    expect(result).toContain("You are an agent in TNT");
    expect(result).not.toContain("IMPORTANT: You are running in headless mode");
    expect(result).not.toContain("Provide only the final answer");
  });

  it("should add JSON format instructions when format is json", async () => {
    const result = await constructSystemMessage("default", undefined, "json");

    expect(result).toContain("You are an agent in TNT");
    expect(result).toContain(
      "IMPORTANT: You are operating in JSON output mode",
    );
    expect(result).toContain("Your final response MUST be valid JSON");
    expect(result).toContain("JSON.parse()");
  });

  it("should add plan mode instructions when mode is plan", async () => {
    const result = await constructSystemMessage(
      "plan",
      undefined,
      undefined,
      false,
    );

    expect(result).toContain("You are an agent in TNT");
    expect(result).toContain(PLAN_MODE_STRING);
    expect(result).toContain(
      "which means that your goal is to help the user investigate their ideas",
    );
    expect(result).toContain("produce a plan before taking action");
    expect(result).toContain("may write documentation files");
    expect(result).toContain("must not change code or any other file");
    expect(result).toContain("Produce planning artifacts only");
  });

  it("should not add plan mode instructions when mode is not plan", async () => {
    const result = await constructSystemMessage(
      "default",
      undefined,
      undefined,
      false,
    );

    expect(result).toContain("You are an agent in TNT");
    expect(result).not.toContain(PLAN_MODE_STRING);
    expect(result).not.toContain(
      "which means that your goal is to help the user investigate their ideas",
    );
  });

  it("should not add plan mode instructions when mode is agent", async () => {
    const result = await constructSystemMessage("default");

    expect(result).toContain("You are an agent in TNT");
    expect(result).not.toContain(PLAN_MODE_STRING);
    expect(result).not.toContain(
      "which means that your goal is to help the user investigate their ideas",
    );
  });

  it("should include basic plan mode description", async () => {
    const result = await constructSystemMessage(
      "plan",
      undefined,
      undefined,
      false,
    );

    expect(result).toContain(PLAN_MODE_STRING);
    expect(result).toContain("may write documentation files");
    expect(result).toContain("must not change code");
  });

  it("should combine plan mode with headless mode instructions", async () => {
    const result = await constructSystemMessage(
      "plan",
      undefined,
      undefined,
      true,
    );

    expect(result).toContain("IMPORTANT: You are running in headless mode");
    expect(result).toContain(PLAN_MODE_STRING);
    expect(result).toContain(
      "which means that your goal is to help the user investigate their ideas",
    );
  });

  it("should combine plan mode with JSON format instructions", async () => {
    const result = await constructSystemMessage(
      "plan",
      undefined,
      "json",
      false,
    );

    expect(result).toContain(
      "IMPORTANT: You are operating in JSON output mode",
    );
    expect(result).toContain(PLAN_MODE_STRING);
    expect(result).toContain(
      "which means that your goal is to help the user investigate their ideas",
    );
  });
});

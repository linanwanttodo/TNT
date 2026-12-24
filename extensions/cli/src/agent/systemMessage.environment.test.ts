import { describe, expect, it, vi } from "vitest";

// The suite-wide mock of this module answers with one fixed string; the real
// composition is what is under test here.
vi.unmock("core/agent/systemMessage.js");

const modelState = {
  ready: true,
  model: { name: "deepseek", model: "deepseek-chat", provider: "openai" },
};

vi.mock("core/services/ServiceContainer.js", () => ({
  serviceContainer: {
    has: vi.fn(() => modelState.ready),
    getSync: vi.fn(() => ({ value: { model: modelState.model } })),
    get: vi.fn().mockResolvedValue({ config: { rules: [] } }),
    set: vi.fn(),
  },
}));
vi.mock("core/config/hubLoader.js", () => ({
  processRule: vi.fn((spec: string) => Promise.resolve(spec)),
}));
vi.mock("core/agent/markdownRules.js", () => ({
  getConfigYamlRules: vi.fn(async () => []),
  loadMarkdownRulesWithMetadata: vi.fn(() => []),
  managedRulesDir: vi.fn(() => ".tnt/rules"),
}));
vi.mock("core/plugins/loader.js", () => ({
  loadAllPlugins: vi.fn(() => ({ outputStyles: [] })),
  selectForcedOutputStyle: vi.fn(() => undefined),
}));
vi.mock("core/settings/settingsFiles.js", () => ({
  readSettingsString: vi.fn(() => undefined),
  readSettingsBoolean: vi.fn(() => undefined),
}));
vi.mock("core/prompt/environmentInfo.js", () => ({
  readMachineInfo: vi.fn(() => ({
    hostname: "tnt-test-host",
    os: "TestOS 1.0",
    battery: { percent: 55, state: "charging" },
  })),
}));

const { constructSystemMessage } = await import("core/agent/systemMessage.js");

describe("environment context for model and machine questions", () => {
  it("names the active model and provider in the environment block", async () => {
    modelState.ready = true;
    const message = await constructSystemMessage("default");
    const envBlock = message.slice(
      message.indexOf("<env>"),
      message.indexOf("</env>"),
    );

    expect(envBlock).toContain("Model: deepseek-chat (provider: openai)");
    // The model name is retrievable from the context the way an answer reads
    // it back: a plain "Model: <id>" line inside the environment block.
    expect(/^Model: deepseek-chat\b/m.test(envBlock)).toBe(true);
    expect(envBlock).toContain("Hostname: tnt-test-host");
    expect(envBlock).toContain("OS: TestOS 1.0");
    expect(envBlock).toContain("Battery: 55% (charging)");
  });

  it("omits the model line when no model service is ready", async () => {
    modelState.ready = false;
    try {
      const message = await constructSystemMessage("default");
      expect(message).not.toContain("Model:");
    } finally {
      modelState.ready = true;
    }
  });

  it("keeps machine facts out of the static spine", async () => {
    const { buildSystemMessageSections } =
      await import("core/agent/systemMessage.js");
    const sections = await buildSystemMessageSections("default");
    const statics = sections
      .filter((section) => !section.volatile)
      .map((section) => section.text)
      .join("");

    expect(statics).not.toContain("Model:");
    expect(statics).not.toContain("Battery:");
    expect(statics).not.toContain("Hostname:");
    expect(statics).not.toContain("Local time:");
    // The environment section itself is volatile, which is what lets the facts
    // change between turns without rebilling the cached prefix.
    expect(
      sections.find((section) => section.name === "environment")?.volatile,
    ).toBe(true);
  });
});

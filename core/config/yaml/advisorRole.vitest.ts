import type { AssistantUnrolled } from "@tnt/config-yaml";
import { describe, expect, it, vi } from "vitest";

vi.mock("../../tools", () => ({
  getBaseToolDefinitions: () => [],
}));
vi.mock("../../context/mcp/MCPManagerSingleton", () => ({
  MCPManagerSingleton: {
    getInstance: () => ({ setConnections: vi.fn() }),
  },
}));
vi.mock("../../context/mcp/json/loadJsonMcpConfigs", () => ({
  loadJsonMcpConfigs: async () => ({ mcpServers: [], errors: [] }),
}));
vi.mock("../loadContextProviders", () => ({
  loadConfigContextProviders: async () => ({ providers: [], errors: [] }),
}));
vi.mock("../../promptFiles/getPromptFiles", () => ({
  getAllPromptFiles: async () => [],
}));
vi.mock("../../plugins/pluginContributions", () => ({
  getPluginContributions: () => ({ commands: [], mcpServers: {} }),
  pluginCommandToSlashCommand: vi.fn(),
}));
vi.mock("../../llm/llms/TransformersJsEmbeddingsProvider", () => ({
  default: class {
    providerName = "transformers.js";
  },
}));
vi.mock("../../llm/llms", () => ({
  LLMClasses: [
    class MockOpenAI {
      static providerName = "openai";
      static defaultOptions = { completionOptions: { maxTokens: 2048 } };
      constructor(options: Record<string, unknown>) {
        Object.assign(this, options);
      }
    },
  ],
}));

import { configYamlToTntConfig } from "./loadYaml";

describe("configYamlToTntConfig model roles", () => {
  it("puts a model that declares only the advisor role in the advisor bucket", async () => {
    const unrolledAssistant = {
      name: "test-agent",
      version: "1.0.0",
      schema: "v1",
      models: [
        { name: "worker", provider: "openai", model: "gpt-4o", apiKey: "k" },
        {
          name: "reviewer",
          provider: "openai",
          model: "o3",
          apiKey: "k",
          roles: ["advisor"],
        },
      ],
    } as unknown as AssistantUnrolled;

    const { config, errors } = await configYamlToTntConfig({
      unrolledAssistant,
      ide: {} as never,
      ideInfo: { ideType: "cli" } as never,
      uniqueId: "test",
      llmLogger: {} as never,
    });

    expect(errors).toEqual([]);
    expect(config.modelsByRole.chat.map((model) => model.title)).toEqual([
      "worker",
    ]);
    expect(config.modelsByRole.advisor.map((model) => model.title)).toEqual([
      "reviewer",
    ]);
    expect(config.modelsByRole.advisor[0]?.roles).toEqual(["advisor"]);
  });
});

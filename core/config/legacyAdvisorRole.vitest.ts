import { afterAll, describe, expect, it, vi } from "vitest";

const previousGlobalDir = vi.hoisted(() => {
  const previous = process.env.TNT_GLOBAL_DIR;
  process.env.TNT_GLOBAL_DIR = `/tmp/tnt-legacy-config-test-${process.pid}`;
  return previous;
});

afterAll(() => {
  if (previousGlobalDir === undefined) {
    delete process.env.TNT_GLOBAL_DIR;
  } else {
    process.env.TNT_GLOBAL_DIR = previousGlobalDir;
  }
});

vi.mock("../util/GlobalContext", () => ({
  GlobalContext: class {
    get() {
      return undefined;
    }
    update() {}
    getSharedConfig() {
      return {};
    }
  },
}));
vi.mock("./json/loadRcConfigs", () => ({
  getWorkspaceRcConfigs: async () => [],
}));
vi.mock("./loadContextProviders", () => ({
  loadConfigContextProviders: async () => ({ providers: [], errors: [] }),
}));
vi.mock("../promptFiles/getPromptFiles", () => ({
  getAllPromptFiles: async () => [],
}));
vi.mock("../plugins/pluginContributions", () => ({
  getPluginContributions: () => ({ commands: [], mcpServers: {} }),
  pluginCommandToSlashCommand: vi.fn(),
}));
vi.mock("../context/mcp/MCPManagerSingleton", () => ({
  MCPManagerSingleton: {
    getInstance: () => ({ setConnections: vi.fn() }),
  },
}));
vi.mock("../context/mcp/json/loadJsonMcpConfigs", () => ({
  loadJsonMcpConfigs: async () => ({ mcpServers: [], errors: [] }),
}));
vi.mock("../context/providers/CustomContextProvider", () => ({
  default: class {},
}));
vi.mock("../llm/llms/CustomLLM", () => ({
  default: class {},
}));
vi.mock("../llm/llms/llm", () => ({
  LLMReranker: class {},
}));
vi.mock("../llm/llms/TransformersJsEmbeddingsProvider", () => ({
  default: class {
    providerName = "transformers.js";
  },
}));
vi.mock("../tools", () => ({
  getBaseToolDefinitions: () => [],
  serializeTool: (tool: unknown) => tool,
}));
vi.mock("../llm/llms", () => ({
  LLMClasses: [
    class MockOpenAI {
      static providerName = "openai";
      static defaultOptions = { completionOptions: { maxTokens: 2048 } };
      constructor(options: Record<string, unknown>) {
        Object.assign(this, options);
      }
    },
  ],
  llmFromDescription: async (desc: Record<string, unknown>) => ({
    ...desc,
    providerName: desc.provider,
  }),
}));

import { loadTntConfigFromJson } from "./load";

describe("loadTntConfigFromJson model roles", () => {
  it("puts a model that declares the advisor role in the advisor bucket", async () => {
    const ide = {
      getWorkspaceDirs: async () => [],
      readFile: async () => "",
      showToast: vi.fn(),
    };

    const { config, errors } = await loadTntConfigFromJson(
      ide as never,
      {} as never,
      { ideType: "cli" } as never,
      "test",
      {} as never,
      {
        models: [
          { title: "worker", provider: "openai", model: "gpt-4o" },
          {
            title: "reviewer",
            provider: "openai",
            model: "o3",
            roles: ["advisor"],
          },
        ],
      } as never,
    );

    expect(errors).toEqual([]);
    expect(config?.modelsByRole.advisor.map((model) => model.title)).toEqual([
      "reviewer",
    ]);
    expect(config?.modelsByRole.advisor[0]?.roles).toEqual(["advisor"]);
  });
});

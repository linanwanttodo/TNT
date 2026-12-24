import { setLocale } from "core/i18n/index.js";
import { beforeEach, describe, expect, it, vi } from "vitest";

const store = vi.hoisted(() => ({
  read: vi.fn(),
  add: vi.fn(),
  update: vi.fn(),
}));

const modelService = {
  getAvailableChatModels: vi.fn(),
  getCurrentModelIndex: vi.fn(),
  switchModel: vi.fn(),
  getModelInfo: vi.fn(),
  getState: vi.fn(),
};
const configService = {
  getState: vi.fn(() => ({ configPath: "/tmp/config.yaml" })),
};

vi.mock("./index.js", () => ({
  SERVICE_NAMES: { MODEL: "model", CONFIG: "config" },
  serviceContainer: { set: vi.fn() },
  services: {
    get model() {
      return modelService;
    },
    get config() {
      return configService;
    },
  },
}));

vi.mock("./modelConfigStore.js", () => ({
  readDeclaredModels: store.read,
  addDeclaredModel: store.add,
  updateDeclaredModel: store.update,
}));

vi.mock("core/config/modelSelection.js", () => ({
  defaultConfigPath: () => "/tmp/config.yaml",
  writeSelectedModelName: vi.fn(),
}));

import { applyProviderSetup } from "./modelCatalog.js";

const setup = {
  protocol: "openai-chat-completions",
  apiBase: "https://api.example.com/v1",
  apiKey: "sk-test",
  model: "gpt-4o",
};

function listed(...names: string[]) {
  return names.map((name, index) => ({
    provider: "openai",
    name,
    index,
  }));
}

describe("applying a provider setup from the add-model screen", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    setLocale("en");
    store.add.mockResolvedValue({});
    store.update.mockResolvedValue({});
    store.read.mockReturnValue([]);
    modelService.getCurrentModelIndex.mockReturnValue(0);
    modelService.switchModel.mockResolvedValue({
      llmApi: {},
      model: {},
      assistant: {},
    });
    modelService.getModelInfo.mockReturnValue({
      provider: "openai",
      name: "gpt-4o",
    });
  });

  it("adds a model that is not declared yet and switches to it", async () => {
    modelService.getAvailableChatModels.mockReturnValue(listed("gpt-4o"));

    const result = await applyProviderSetup(setup);

    expect(store.add).toHaveBeenCalledWith(
      expect.objectContaining({ name: "gpt-4o", model: "gpt-4o" }),
    );
    expect(store.update).not.toHaveBeenCalled();
    expect(modelService.switchModel).toHaveBeenCalledWith(0);
    expect(result).toEqual({ models: ["gpt-4o"], selected: "gpt-4o" });
  });

  // Re-running the wizard to correct a URL or key used to fail on the
  // duplicate name, and the failure was logged and the screen closed.
  it("updates an existing entry instead of failing on its name", async () => {
    store.read.mockReturnValue([
      { name: "gpt-4o", roles: ["edit"], contextLength: 32_000 },
    ]);
    modelService.getAvailableChatModels.mockReturnValue(listed("gpt-4o"));

    const result = await applyProviderSetup(setup);

    expect(store.update).toHaveBeenCalledWith(
      "gpt-4o",
      expect.objectContaining({
        model: "gpt-4o",
        provider: "openai",
        apiBase: "https://api.example.com/v1",
        apiKey: "sk-test",
        // Correcting the key keeps the other role and does not reset the
        // context length the entry already carried.
        roles: ["edit", "chat"],
      }),
    );
    expect(store.update.mock.calls[0]?.[1]).not.toHaveProperty("contextLength");
    expect(store.add).not.toHaveBeenCalled();
    expect(result.selected).toBe("gpt-4o");
  });

  it("registers a name typed twice only once", async () => {
    modelService.getAvailableChatModels.mockReturnValue(listed("gpt-4o"));

    await applyProviderSetup({ ...setup, model: "gpt-4o gpt-4o" });

    expect(store.add).toHaveBeenCalledTimes(1);
  });

  it("says the process did not pick the model up instead of closing quietly", async () => {
    modelService.getAvailableChatModels.mockReturnValue(listed("claude"));

    await expect(applyProviderSetup(setup)).rejects.toThrow(
      /Restart tnt to use the new model/,
    );
    expect(modelService.switchModel).not.toHaveBeenCalled();
  });
});

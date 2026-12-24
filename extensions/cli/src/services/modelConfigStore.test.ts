import fs from "fs";
import os from "os";
import path from "path";

import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

const state = vi.hoisted(() => ({ configPath: "" }));

vi.mock("./index.js", () => ({
  SERVICE_NAMES: {
    API_CLIENT: "apiClient",
    AGENT_FILE: "agentFile",
    TOOL_PERMISSIONS: "toolPermissions",
    MODEL: "model",
  },
  serviceContainer: {
    get: vi.fn().mockRejectedValue(new Error("services not loaded")),
    set: vi.fn(),
    reload: vi.fn(),
  },
  services: {
    model: {
      // applyProviderSetup now confirms the reload put the new entry in the
      // running list; the wizard cases below only check the YAML it wrote.
      getAvailableChatModels: vi.fn(() => [
        { name: "claude-sonnet-4-5", provider: "anthropic", index: 0 },
        { name: "gpt-4.1", provider: "openai", index: 1 },
        { name: "gpt-5.2", provider: "openai", index: 2 },
      ]),
      getCurrentModelIndex: vi.fn(() => 0),
      switchModel: vi.fn().mockResolvedValue({}),
      getModelInfo: vi.fn(() => ({ provider: "openai", name: "gpt-4.1" })),
    },
    config: {
      getState: () => ({ configPath: state.configPath }),
      reload: vi.fn(),
    },
  },
}));

vi.mock("core/config/index.js", () => ({
  createLlmApi: vi.fn(),
}));

import { applyProviderSetup } from "./modelCatalog.js";
import { addDeclaredModel, readDeclaredModels } from "./modelConfigStore.js";

describe("model config store", () => {
  beforeEach(() => {
    state.configPath = path.join(
      fs.mkdtempSync(path.join(os.tmpdir(), "tnt-models-")),
      "config.yaml",
    );
  });

  afterEach(() => {
    fs.rmSync(path.dirname(state.configPath), { recursive: true, force: true });
  });

  it("persists useResponsesApi so a Responses model keeps its API type", async () => {
    await addDeclaredModel({
      name: "gpt-5.2",
      model: "gpt-5.2",
      provider: "openai",
      apiBase: "https://api.openai.com/v1/",
      apiKey: "sk-test",
      roles: ["chat"],
      contextLength: 200_000,
      useResponsesApi: true,
    });

    const written = fs.readFileSync(state.configPath, "utf-8");
    expect(written).toContain("useResponsesApi: true");
    expect(readDeclaredModels(state.configPath)[0]?.useResponsesApi).toBe(true);
  });

  it("persists useResponsesApi false for a Chat Completions model", async () => {
    await addDeclaredModel({
      name: "gpt-4.1",
      model: "gpt-4.1",
      provider: "openai",
      apiBase: "https://api.openai.com/v1/",
      apiKey: "sk-test",
      roles: ["chat"],
      useResponsesApi: false,
    });

    const written = fs.readFileSync(state.configPath, "utf-8");
    expect(written).toContain("useResponsesApi: false");
    expect(readDeclaredModels(state.configPath)[0]?.useResponsesApi).toBe(
      false,
    );
  });

  it("leaves the flag out for providers without a Responses route", async () => {
    await addDeclaredModel({
      name: "claude-sonnet-4-5",
      model: "claude-sonnet-4-5",
      provider: "anthropic",
      apiBase: "https://api.anthropic.com/v1",
      apiKey: "sk-ant-test",
      roles: ["chat"],
    });

    const written = fs.readFileSync(state.configPath, "utf-8");
    expect(written).not.toContain("useResponsesApi");
  });

  it("writes the chosen API type when a model is added from the wizard", async () => {
    await applyProviderSetup({
      protocol: "openai-responses",
      apiBase: "https://api.openai.com/v1/",
      apiKey: "sk-test",
      model: "gpt-5.2",
    });

    const written = fs.readFileSync(state.configPath, "utf-8");
    expect(written).toContain("provider: openai");
    expect(written).toContain("useResponsesApi: true");
  });

  it("forces Chat Completions when that API type is chosen", async () => {
    await applyProviderSetup({
      protocol: "openai-chat-completions",
      apiBase: "https://api.openai.com/v1/",
      apiKey: "sk-test",
      model: "gpt-4.1",
    });

    const written = fs.readFileSync(state.configPath, "utf-8");
    expect(written).toContain("useResponsesApi: false");
  });

  it("does not write an OpenAI switch for Anthropic", async () => {
    await applyProviderSetup({
      protocol: "anthropic-messages",
      apiBase: "https://api.anthropic.com/v1",
      apiKey: "sk-ant-test",
      model: "claude-sonnet-4-5",
    });

    const written = fs.readFileSync(state.configPath, "utf-8");
    expect(written).toContain("provider: anthropic");
    expect(written).not.toContain("useResponsesApi");
  });
});

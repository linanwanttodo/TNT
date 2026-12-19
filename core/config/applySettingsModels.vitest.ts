import fs from "node:fs";
import os from "node:os";
import path from "node:path";

import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { createSharedSecretStore } from "../settings/sharedSecretStore.js";

import { applySettingsModelsToConfig } from "./applySettingsModels.js";
import { llmToSerializedModelDescription } from "./load.js";

// The provider registry pulls every adapter (and its optional SDKs) into
// the test process; a fake class keeps this test about the merge and
// serialization behaviour, which is what changed here.
vi.mock("../llm/llms", () => ({
  LLMClasses: [
    class FakeOpenAI {
      static providerName = "openai";
      static defaultOptions = {};
      title?: string;
      model: string;
      providerName = "openai";
      underlyingProviderName = "openai";
      apiKey?: string;
      apiBase?: string;
      sourceFile?: string;
      roles?: string[];
      constructor(options: Record<string, unknown>) {
        Object.assign(this, options);
        this.model = String(options.model);
      }
      getConfigurationStatus() {
        return "valid";
      }
    },
  ],
}));

const SECRET = "sk-apply-settings-secret-13579";

function fakeConfig() {
  const yamlModel = {
    title: "added-in-settings",
    model: "old-model",
    providerName: "openai",
    apiKey: "yaml-key",
    sourceFile: "config.yaml",
  };
  const other = {
    title: "other",
    model: "gpt-x",
    providerName: "openai",
    apiKey: "other-key",
    sourceFile: "config.yaml",
  };
  return {
    modelsByRole: {
      chat: [yamlModel, other],
      edit: [yamlModel],
      apply: [],
      summarize: [],
      autocomplete: [],
      embed: [],
      rerank: [],
      subagent: [],
      search: [],
    },
    selectedModelByRole: {},
    requestOptions: {},
  } as never;
}

describe("applySettingsModelsToConfig", () => {
  let globalDir: string;
  let cwd: string;

  beforeEach(() => {
    globalDir = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-apply-global-"));
    cwd = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-apply-cwd-"));
  });

  afterEach(() => {
    fs.rmSync(globalDir, { recursive: true, force: true });
    fs.rmSync(cwd, { recursive: true, force: true });
  });

  it("puts a settings model with a $secret key into the picker table", async () => {
    createSharedSecretStore(globalDir).store("model:added-in-settings", SECRET);
    fs.writeFileSync(
      path.join(globalDir, "settings.json"),
      JSON.stringify({
        model: "added-in-settings",
        models: [
          {
            name: "added-in-settings",
            provider: "openai",
            model: "gpt-settings",
            apiBase: "https://api.example.invalid/v1",
            apiKey: { $secret: "model:added-in-settings" },
          },
        ],
      }),
      "utf8",
    );
    const config = fakeConfig();
    const result = await applySettingsModelsToConfig(config, {
      ide: { getWorkspaceDirs: async () => [cwd] } as never,
      uniqueId: "test",
      llmLogger: {} as never,
      globalDir,
    });
    expect(result.warnings).toEqual([]);
    expect(result.defaultModelName).toBe("added-in-settings");

    const chat = (config as never as { modelsByRole: { chat: any[] } })
      .modelsByRole.chat;
    // Settings win by title: exactly one entry, and it is the settings one
    // carrying the resolved key host-side.
    const matches = chat.filter((m) => m.title === "added-in-settings");
    expect(matches).toHaveLength(1);
    expect(matches[0].model).toBe("gpt-settings");
    expect(matches[0].apiKey).toBe(SECRET);
    expect(matches[0].sourceFile).toBe("settings.json");
    expect(chat.some((m) => m.title === "other")).toBe(true);

    // Serialization for the webview must not carry the resolved secret,
    // while hasApiKey keeps the picker entry enabled.
    const serialized = llmToSerializedModelDescription(matches[0]);
    expect(serialized.apiKey).toBe("");
    expect(serialized.hasApiKey).toBe(true);
    expect(JSON.stringify(serialized)).not.toContain(SECRET);
  });

  it("warns instead of throwing on an unknown provider", async () => {
    fs.writeFileSync(
      path.join(globalDir, "settings.json"),
      JSON.stringify({
        models: [
          {
            name: "mystery",
            provider: "no-such-provider",
            model: "mystery-1",
            apiKey: "plain",
          },
        ],
      }),
      "utf8",
    );
    const config = fakeConfig();
    const result = await applySettingsModelsToConfig(config, {
      ide: { getWorkspaceDirs: async () => [cwd] } as never,
      uniqueId: "test",
      llmLogger: {} as never,
      globalDir,
    });
    expect(result.warnings.join(" ")).toContain("mystery");
    const chat = (config as never as { modelsByRole: { chat: any[] } })
      .modelsByRole.chat;
    expect(chat.some((m) => m.title === "mystery")).toBe(false);
  });
});

import fs from "fs";
import os from "os";
import path from "path";

import type { AssistantUnrolled } from "@tnt/config-yaml";
import { createSharedSecretStore } from "core/settings/sharedSecretStore.js";
import { afterAll, beforeEach, describe, expect, it, vi } from "vitest";

import { settingsPath } from "core/config/settings.js";
import { mergeSettingsModels } from "core/config/settingsModels.js";

describe("settings models in the CLI runtime table (I17)", () => {
  const previousHome = process.env.TNT_GLOBAL_DIR;
  let project: string;

  beforeEach(() => {
    process.env.TNT_GLOBAL_DIR = fs.mkdtempSync(
      path.join(os.tmpdir(), "tnt-settings-models-"),
    );
    project = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-project-"));
  });

  afterAll(() => {
    if (previousHome === undefined) {
      delete process.env.TNT_GLOBAL_DIR;
    } else {
      process.env.TNT_GLOBAL_DIR = previousHome;
    }
  });

  const writeSettings = (value: unknown) =>
    fs.writeFileSync(settingsPath(), JSON.stringify(value), "utf-8");

  const emptyConfig = (): AssistantUnrolled =>
    ({
      name: "Agent",
      version: "0.0.1",
      schema: "v1",
      models: [
        {
          name: "yaml-model",
          provider: "openai",
          model: "gpt-x",
          apiKey: "yaml-key",
        },
      ],
    }) as AssistantUnrolled;

  it("merges settings models with $env and provider-fallback keys", async () => {
    process.env.TNT_TEST_MODEL_KEY = "env-resolved-key";
    try {
      writeSettings({
        model: "settings-model",
        providers: {
          deepseek: {
            apiBase: "https://api.deepseek.example",
            apiKey: { $env: "TNT_TEST_MODEL_KEY" },
          },
        },
        models: [
          {
            name: "settings-model",
            provider: "deepseek",
            model: "deepseek-chat",
            roles: ["chat", "bogus-role"],
            contextLength: 128000,
          },
          {
            name: "plain-model",
            provider: "openai",
            model: "gpt-y",
            apiKey: "plain-key",
            apiBase: "https://api.openai.example",
          },
        ],
      });
      const merged = await mergeSettingsModels(emptyConfig(), project);
      const byName = new Map(merged.models?.map((m) => [m?.name, m]));
      expect(byName.get("yaml-model")?.apiKey).toBe("yaml-key");
      const settingsModel = byName.get("settings-model");
      expect(settingsModel).toMatchObject({
        provider: "deepseek",
        model: "deepseek-chat",
        apiBase: "https://api.deepseek.example",
        apiKey: "env-resolved-key",
        roles: ["chat"],
        contextLength: 128000,
      });
      expect(byName.get("plain-model")?.apiKey).toBe("plain-key");
    } finally {
      delete process.env.TNT_TEST_MODEL_KEY;
    }
  });

  it("settings entry wins over a same-name config.yaml model", async () => {
    writeSettings({
      models: [
        {
          name: "yaml-model",
          provider: "anthropic",
          model: "claude-x",
          apiKey: "settings-key",
        },
      ],
    });
    const merged = await mergeSettingsModels(emptyConfig(), project);
    expect(merged.models).toHaveLength(1);
    expect(merged.models?.[0]).toMatchObject({
      provider: "anthropic",
      model: "claude-x",
      apiKey: "settings-key",
    });
  });

  it("$secret model resolves its key from the shared secret store", async () => {
    createSharedSecretStore(process.env.TNT_GLOBAL_DIR!).store(
      "model:secret-model",
      "shared-secret-key",
    );
    writeSettings({
      models: [
        {
          name: "secret-model",
          provider: "openai",
          model: "gpt-z",
          apiKey: { $secret: "model:secret-model" },
        },
      ],
    });
    const merged = await mergeSettingsModels(emptyConfig(), project);
    const model = merged.models?.find((m) => m?.name === "secret-model");
    expect(model?.apiKey).toBe("shared-secret-key");
  });

  it("a $secret missing from the shared store is listed keyless with a warning", async () => {
    const warn = vi.spyOn(console, "warn").mockImplementation(() => {});
    try {
      writeSettings({
        models: [
          {
            name: "secret-model",
            provider: "openai",
            model: "gpt-z",
            apiKey: { $secret: "model:secret-model" },
          },
        ],
      });
      const merged = await mergeSettingsModels(emptyConfig(), project);
      const model = merged.models?.find((m) => m?.name === "secret-model");
      expect(model).toBeTruthy();
      expect(model?.apiKey).toBeUndefined();
      expect(warn.mock.calls.flat().join(" ")).toContain("$secret");
      expect(warn.mock.calls.flat().join(" ")).toContain("secret-model");
    } finally {
      warn.mockRestore();
    }
  });

  it("skips a settings model without provider/model, with a warning", async () => {
    const warn = vi.spyOn(console, "warn").mockImplementation(() => {});
    try {
      writeSettings({ models: [{ name: "broken" }] });
      const merged = await mergeSettingsModels(emptyConfig(), project);
      expect(merged.models?.map((m) => m?.name)).toEqual(["yaml-model"]);
      expect(warn.mock.calls.flat().join(" ")).toContain("broken");
    } finally {
      warn.mockRestore();
    }
  });
});

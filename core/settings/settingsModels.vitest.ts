import fs from "node:fs";
import os from "node:os";
import path from "node:path";

import type { AssistantUnrolled } from "@tnt/config-yaml";
import { afterEach, beforeEach, describe, expect, it } from "vitest";

import { SettingsService } from "./service";
import { mergeSettingsModelsIntoConfig } from "./settingsModels";
import { createSharedSecretStore } from "./sharedSecretStore";

const SECRET = "sk-settings-model-secret-9876543210";

describe("mergeSettingsModelsIntoConfig", () => {
  let globalDir: string;
  let cwd: string;

  beforeEach(() => {
    globalDir = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-sm-global-"));
    cwd = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-sm-cwd-"));
  });

  afterEach(() => {
    fs.rmSync(globalDir, { recursive: true, force: true });
    fs.rmSync(cwd, { recursive: true, force: true });
  });

  const writeSettings = (value: unknown) =>
    fs.writeFileSync(
      path.join(globalDir, "settings.json"),
      JSON.stringify(value),
      "utf8",
    );

  const baseConfig = (): AssistantUnrolled =>
    ({
      name: "Agent",
      models: [
        {
          name: "yaml-model",
          provider: "openai",
          model: "gpt-x",
          apiKey: "yaml-key",
        },
      ],
    }) as AssistantUnrolled;

  it("resolves a $secret key from the shared store", async () => {
    createSharedSecretStore(globalDir).store("model:added-in-settings", SECRET);
    writeSettings({
      model: "added-in-settings",
      models: [
        {
          name: "added-in-settings",
          provider: "deepseek",
          model: "deepseek-chat",
          apiBase: "https://api.deepseek.example",
          apiKey: { $secret: "model:added-in-settings" },
          roles: ["chat", "bogus"],
          contextLength: 128000,
        },
      ],
    });
    const result = await mergeSettingsModelsIntoConfig(baseConfig(), {
      globalDir,
      cwd,
    });
    expect(result.warnings).toEqual([]);
    expect(result.defaultModelName).toBe("added-in-settings");
    expect(result.settingsModelNames).toEqual(["added-in-settings"]);
    const model = result.config.models?.find(
      (m) => m?.name === "added-in-settings",
    );
    expect(model).toMatchObject({
      provider: "deepseek",
      model: "deepseek-chat",
      apiKey: SECRET,
      roles: ["chat"],
      contextLength: 128000,
      sourceFile: "settings.json",
    });
    // The config-file model survives alongside it.
    expect(result.config.models?.some((m) => m?.name === "yaml-model")).toBe(
      true,
    );
  });

  it("settings entry wins over a same-name config model", async () => {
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
    const result = await mergeSettingsModelsIntoConfig(baseConfig(), {
      globalDir,
      cwd,
    });
    expect(result.config.models).toHaveLength(1);
    expect(result.config.models?.[0]).toMatchObject({
      provider: "anthropic",
      apiKey: "settings-key",
    });
  });

  it("a missing $secret warns by name, lists the model keyless, leaks nothing", async () => {
    writeSettings({
      models: [
        {
          name: "keyless",
          provider: "openai",
          model: "gpt-z",
          apiKey: { $secret: "model:keyless" },
        },
      ],
    });
    const result = await mergeSettingsModelsIntoConfig(baseConfig(), {
      globalDir,
      cwd,
    });
    const model = result.config.models?.find((m) => m?.name === "keyless");
    expect(model).toBeTruthy();
    expect(model?.apiKey).toBeUndefined();
    expect(result.warnings.join(" ")).toContain("keyless");
    expect(result.warnings.join(" ")).not.toContain(SECRET);
  });

  it("removeModel clears the entry, the default, and reports its secret", () => {
    writeSettings({
      model: "added-in-settings",
      models: [
        {
          name: "added-in-settings",
          provider: "openai",
          model: "gpt-z",
          apiKey: { $secret: "model:added-in-settings" },
        },
        { name: "keep", provider: "openai", model: "gpt-y" },
      ],
    });
    const service = new SettingsService({ globalDir, cwd });
    expect(service.removeModel("added-in-settings")).toEqual({
      secretName: "model:added-in-settings",
    });
    const raw = JSON.parse(
      fs.readFileSync(path.join(globalDir, "settings.json"), "utf8"),
    );
    expect(raw.models.map((m: { name: string }) => m.name)).toEqual(["keep"]);
    expect(raw.model).toBeUndefined();
    expect(() => service.removeModel("added-in-settings")).toThrow(/not found/);
  });

  it("skips entries without provider/model and survives a malformed file", async () => {
    writeSettings({ models: [{ name: "broken" }] });
    const skipped = await mergeSettingsModelsIntoConfig(baseConfig(), {
      globalDir,
      cwd,
    });
    expect(skipped.config.models?.map((m) => m?.name)).toEqual(["yaml-model"]);
    expect(skipped.warnings.join(" ")).toContain("broken");

    fs.writeFileSync(path.join(globalDir, "settings.json"), "{oops", "utf8");
    const malformed = await mergeSettingsModelsIntoConfig(baseConfig(), {
      globalDir,
      cwd,
    });
    expect(malformed.config.models?.map((m) => m?.name)).toEqual([
      "yaml-model",
    ]);
  });
});

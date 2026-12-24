import { describe, expect, test } from "vitest";
import {
  configuredModelDescriptions,
  dedupeRoleModels,
  serializedModelCatalog,
} from "./modelCatalog";

function fakeLlm(overrides: Record<string, unknown>) {
  return {
    providerName: "deepseek",
    underlyingProviderName: "deepseek",
    model: "deepseek-chat",
    title: "deepseek",
    apiKey: "sk-secret",
    apiBase: "https://api.deepseek.com",
    sourceFile: "config.yaml",
    roles: ["chat"],
    capabilities: {},
    completionOptions: {},
    requestOptions: {},
    promptTemplates: {},
    getConfigurationStatus: () => "ok",
    ...overrides,
  } as never;
}

describe("model catalog", () => {
  test("keeps one entry per model and carries every role it sits in", () => {
    const shared = fakeLlm({ title: "shared" });
    const onlyApply = fakeLlm({ title: "apply-only", roles: ["apply"] });
    const catalog = serializedModelCatalog({
      chat: [shared],
      apply: [shared, onlyApply],
    });
    expect(catalog.map((model) => model.title)).toEqual([
      "shared",
      "apply-only",
    ]);
    expect(dedupeRoleModels({ chat: [shared], edit: [shared] })).toEqual([
      shared,
    ]);
  });

  test("never ships a settings model's resolved key to the webview", () => {
    const settingsModel = fakeLlm({
      title: "added",
      sourceFile: "settings.json",
    });
    const configModel = fakeLlm({ title: "from-yaml" });
    const catalog = serializedModelCatalog({
      chat: [settingsModel, configModel],
    });
    const added = catalog.find((model) => model.title === "added");
    expect(added?.apiKey).toBe("");
    expect(added?.hasApiKey).toBe(true);
    expect(catalog.find((model) => model.title === "from-yaml")?.apiKey).toBe(
      "sk-secret",
    );
  });

  test("host descriptions expose live fields for role-scoped tools", () => {
    const llm = fakeLlm({ title: "deepseek", contextLength: 128_000 });
    const descriptions = configuredModelDescriptions({
      chat: [llm],
      edit: [llm],
    });
    expect(descriptions).toHaveLength(1);
    expect(descriptions[0]).toMatchObject({
      title: "deepseek",
      provider: "deepseek",
      apiKey: "sk-secret",
    });
  });
});

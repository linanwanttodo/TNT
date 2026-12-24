import fs from "fs";
import os from "os";
import path from "path";

import { describe, expect, test } from "vitest";

import {
  mergeLegacyConfigModels,
  readLegacyConfigModels,
} from "./legacyConfigModels";

function tempGlobalDir(configYaml: string): string {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-legacy-models-"));
  fs.writeFileSync(path.join(dir, "config.yaml"), configYaml);
  return dir;
}

describe("mergeLegacyConfigModels", () => {
  test("brings models defined only in config.yaml into the settings view", () => {
    const dir = tempGlobalDir(`name: TNT
model: from-yaml
models:
  - name: cli-deepseek
    provider: deepseek
    model: deepseek-chat
`);
    const merged = mergeLegacyConfigModels<Record<string, unknown>>(
      { models: [{ name: "from-settings", provider: "openai" }] },
      dir,
    );
    expect(
      (merged.models as Array<{ name: string }>).map((model) => model.name),
    ).toEqual(["cli-deepseek", "from-settings"]);
    expect(merged.model).toBe("from-yaml");
  });

  test("settings entries win by name over config.yaml entries", () => {
    const dir = tempGlobalDir(`models:
  - name: deepseek
    provider: deepseek
    model: legacy-model
`);
    const merged = mergeLegacyConfigModels(
      {
        models: [
          { name: "deepseek", provider: "deepseek", model: "settings-model" },
        ],
      },
      dir,
    );
    expect(merged.models).toEqual([
      { name: "deepseek", provider: "deepseek", model: "settings-model" },
    ]);
  });

  test("missing config.yaml degrades to the settings entries", () => {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-legacy-none-"));
    expect(readLegacyConfigModels(dir)).toEqual({});
    const settings = { models: [{ name: "only" }], model: "only" };
    expect(mergeLegacyConfigModels(settings, dir)).toEqual(settings);
  });
});

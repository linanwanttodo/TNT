import { describe, expect, it } from "vitest";

import type { ModelConfig } from "@tnt/config-yaml";

import {
  ADVISOR_MODEL_ROLE,
  findAdvisorModel,
  isSameModel,
} from "./advisorModels.js";

function model(overrides: Partial<ModelConfig>): ModelConfig {
  return {
    name: "model",
    provider: "openai",
    model: "gpt-4o",
    ...overrides,
  } as ModelConfig;
}

describe("findAdvisorModel", () => {
  it("picks the model that declares the advisor role", () => {
    const reviewer = model({ name: "reviewer", roles: [ADVISOR_MODEL_ROLE] });
    const found = findAdvisorModel([
      null,
      model({ name: "chat", roles: ["chat"] }),
      reviewer,
    ]);

    expect(found).toBe(reviewer);
  });

  it("answers nothing when no model takes the role", () => {
    expect(
      findAdvisorModel([model({ roles: ["chat"] }), undefined]),
    ).toBeUndefined();
    expect(findAdvisorModel(undefined)).toBeUndefined();
  });
});

describe("isSameModel", () => {
  it("matches on the name an operator gave the entry", () => {
    expect(
      isSameModel(model({ name: "strong" }), model({ name: "strong" })),
    ).toBe(true);
    expect(
      isSameModel(model({ name: "strong" }), model({ name: "cheap" })),
    ).toBe(false);
  });

  it("falls back to the model id when there is no name", () => {
    expect(
      isSameModel(
        model({ name: "", model: "gpt-4o" }),
        model({ name: "", model: "gpt-4o" }),
      ),
    ).toBe(true);
    expect(
      isSameModel(
        model({ name: "", model: "gpt-4o" }),
        model({ name: "", model: "gpt-4o-mini" }),
      ),
    ).toBe(false);
  });

  it("treats a missing model as a different one", () => {
    expect(isSameModel(undefined, model({ name: "strong" }))).toBe(false);
  });
});

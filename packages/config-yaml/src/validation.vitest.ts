import { describe, expect, it } from "vitest";

import { isLikelyNonAutocompleteModel } from "./validation.js";

describe("isLikelyNonAutocompleteModel", () => {
  it("flags general instruct models", () => {
    expect(isLikelyNonAutocompleteModel("mistral-large")).toBe(true);
    expect(isLikelyNonAutocompleteModel("llama-3-instruct")).toBe(true);
    expect(isLikelyNonAutocompleteModel("Mistral-Small")).toBe(true);
  });

  it("exempts completion-trained variants", () => {
    expect(isLikelyNonAutocompleteModel("codestral-latest")).toBe(false);
    expect(isLikelyNonAutocompleteModel("deepseek-coder")).toBe(false);
    expect(isLikelyNonAutocompleteModel("mistral-coder-instruct")).toBe(false);
    expect(isLikelyNonAutocompleteModel("qwen2.5-coder")).toBe(false);
  });
});

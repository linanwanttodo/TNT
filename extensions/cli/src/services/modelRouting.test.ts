import { beforeEach, describe, expect, it, vi } from "vitest";

import { resolveRoleModel } from "core/services/modelRouting.js";
import type { ModelServiceState } from "core/services/types.js";

const findModelByRole = vi.hoisted(() => vi.fn());

vi.mock("core/services/ModelService.js", () => ({
  ModelService: class {
    static findModelByRole = findModelByRole;
  },
}));

const fallback = {
  model: { name: "main-model", model: "main" } as never,
  llmApi: {} as never,
};

const modelState = {
  assistant: { models: [] },
} as unknown as ModelServiceState;

beforeEach(() => {
  findModelByRole.mockReset();
});

describe("role model routing", () => {
  it("uses the configured role model and its client", () => {
    const roleModel = { name: "cheap-model", model: "cheap" };
    const roleApi = { id: "cheap-api" };
    findModelByRole.mockReturnValue({ model: roleModel, llmApi: roleApi });

    expect(resolveRoleModel("title", fallback, () => modelState)).toEqual({
      model: roleModel,
      llmApi: roleApi,
    });
    expect(findModelByRole).toHaveBeenCalledWith(modelState, "title");
  });

  it("falls back when the role has no model", () => {
    findModelByRole.mockReturnValue(null);
    expect(resolveRoleModel("classify", fallback, () => modelState)).toBe(
      fallback,
    );
  });

  it("does not route a role to the caller's own model", () => {
    findModelByRole.mockReturnValue({
      model: fallback.model,
      llmApi: fallback.llmApi,
    });
    expect(resolveRoleModel("summarize", fallback, () => modelState)).toBe(
      fallback,
    );
  });

  it("falls back when the model service is not ready", () => {
    findModelByRole.mockImplementation(() => {
      throw new Error("not initialized");
    });
    expect(resolveRoleModel("subagent", fallback, () => modelState)).toBe(
      fallback,
    );
  });

  it("falls back when reading the model state fails", () => {
    expect(
      resolveRoleModel("title", fallback, () => {
        throw new Error("not initialized");
      }),
    ).toBe(fallback);
    expect(findModelByRole).not.toHaveBeenCalled();
  });
});

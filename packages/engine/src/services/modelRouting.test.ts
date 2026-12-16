import { beforeEach, describe, expect, it, vi } from "vitest";

const findModelByRole = vi.hoisted(() => vi.fn());
vi.mock("./ModelService.js", () => ({ ModelService: { findModelByRole } }));
vi.mock("../engine/context.js", () => ({
  engineServices: () => ({ model: { getState: () => ({ models: [] }) } }),
}));

import { resolveRoleModel } from "./modelRouting.js";

const fallback = {
  model: { name: "main-model", model: "main" } as never,
  llmApi: {} as never,
};

beforeEach(() => {
  findModelByRole.mockReset();
});

describe("role model routing", () => {
  it("uses the configured role model and its client", () => {
    const roleModel = { name: "cheap-model", model: "cheap" };
    const roleApi = { id: "cheap-api" };
    findModelByRole.mockReturnValue({ model: roleModel, llmApi: roleApi });

    expect(resolveRoleModel("title", fallback)).toEqual({
      model: roleModel,
      llmApi: roleApi,
    });
    expect(findModelByRole).toHaveBeenCalledWith({ models: [] }, "title");
  });

  it("falls back when the role has no model", () => {
    findModelByRole.mockReturnValue(null);
    expect(resolveRoleModel("classify", fallback)).toBe(fallback);
  });

  it("does not route a role to the caller's own model", () => {
    findModelByRole.mockReturnValue({
      model: fallback.model,
      llmApi: fallback.llmApi,
    });
    expect(resolveRoleModel("summarize", fallback)).toBe(fallback);
  });

  it("falls back when the model service is not ready", () => {
    findModelByRole.mockImplementation(() => {
      throw new Error("not initialized");
    });
    expect(resolveRoleModel("subagent", fallback)).toBe(fallback);
  });
});

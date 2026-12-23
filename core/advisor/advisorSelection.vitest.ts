import { describe, expect, it } from "vitest";

import type { ModelConfig } from "@tnt/config-yaml";

import {
  configuredReviewerNames,
  findConfiguredModel,
  isAdvisorMode,
  selectAdvisorModel,
} from "./advisorSelection.js";

function model(overrides: Partial<ModelConfig>): ModelConfig {
  return {
    name: "model",
    provider: "openai",
    model: "gpt-4o",
    ...overrides,
  } as ModelConfig;
}

const session = model({ name: "session", model: "gpt-4o" });
const reviewer = model({
  name: "reviewer",
  model: "gpt-5",
  roles: ["advisor"],
});
const other = model({ name: "other", model: "gpt-4o-mini" });

describe("isAdvisorMode", () => {
  it("accepts only the three modes", () => {
    expect(isAdvisorMode("session")).toBe(true);
    expect(isAdvisorMode("model")).toBe(true);
    expect(isAdvisorMode("agent")).toBe(true);
    expect(isAdvisorMode("role")).toBe(false);
    expect(isAdvisorMode(undefined)).toBe(false);
  });
});

describe("findConfiguredModel", () => {
  it("matches the entry name, then the model id", () => {
    expect(findConfiguredModel([session, reviewer], "reviewer")).toBe(reviewer);
    expect(findConfiguredModel([session, reviewer], "gpt-5")).toBe(reviewer);
    expect(findConfiguredModel([session, reviewer], " REVIEWER ")).toBe(
      reviewer,
    );
  });

  it("answers nothing for an unknown or empty name", () => {
    expect(findConfiguredModel([session], "missing")).toBeUndefined();
    expect(findConfiguredModel([session], "   ")).toBeUndefined();
    expect(findConfiguredModel(undefined, "session")).toBeUndefined();
  });

  it("prefers the entry name over another entry's model id", () => {
    const named = model({ name: "gpt-4o", model: "internal-a" });
    expect(findConfiguredModel([session, named], "gpt-4o")).toBe(named);
  });
});

describe("selectAdvisorModel", () => {
  it("keeps the role model when no mode is set", () => {
    const selection = selectAdvisorModel({
      sessionModel: session,
      configuredModels: [session, reviewer],
    });

    expect(selection).toMatchObject({
      model: reviewer,
      source: "configured-role",
      separate: true,
    });
  });

  it("self-reviews when no mode and no role model exist", () => {
    const selection = selectAdvisorModel({
      sessionModel: session,
      configuredModels: [session, other],
    });

    expect(selection).toMatchObject({
      model: session,
      source: "session",
      separate: false,
    });
  });

  it("follows the session model in session mode, ignoring the role", () => {
    const selection = selectAdvisorModel({
      sessionModel: session,
      configuredModels: [session, reviewer],
      settings: { mode: "session" },
    });

    expect(selection).toMatchObject({
      model: session,
      source: "session",
      separate: false,
    });
    expect(selection?.fallback).toBeUndefined();
  });

  it("uses the named model in model mode", () => {
    const selection = selectAdvisorModel({
      sessionModel: session,
      configuredModels: [session, reviewer, other],
      settings: { mode: "model", model: "other" },
    });

    expect(selection).toMatchObject({
      model: other,
      source: "explicit",
      separate: true,
      requested: "other",
    });
  });

  it("falls back to the session model when the named model is missing", () => {
    const selection = selectAdvisorModel({
      sessionModel: session,
      configuredModels: [session, reviewer],
      settings: { mode: "model", model: "gone" },
    });

    expect(selection).toMatchObject({
      model: session,
      source: "session",
      separate: false,
      fallback: "model-missing",
      requested: "gone",
    });
  });

  it("reports the missing name when model mode names nothing", () => {
    const selection = selectAdvisorModel({
      sessionModel: session,
      configuredModels: [session],
      settings: { mode: "model" },
    });

    expect(selection).toMatchObject({
      model: session,
      fallback: "model-missing",
    });
    expect(selection?.requested).toBeUndefined();
  });

  it("treats a named model that is the session model as no second opinion", () => {
    const selection = selectAdvisorModel({
      sessionModel: session,
      configuredModels: [session],
      settings: { mode: "model", model: "session" },
    });

    expect(selection).toMatchObject({
      model: session,
      source: "explicit",
      separate: false,
    });
  });

  it("takes the model the agent names in agent mode", () => {
    const selection = selectAdvisorModel({
      sessionModel: session,
      configuredModels: [session, reviewer],
      settings: { mode: "agent" },
      agentModel: "reviewer",
    });

    expect(selection).toMatchObject({
      model: reviewer,
      source: "agent-picked",
      separate: true,
      requested: "reviewer",
    });
  });

  it("falls back when the agent names an unknown model", () => {
    const selection = selectAdvisorModel({
      sessionModel: session,
      configuredModels: [session, reviewer],
      settings: { mode: "agent" },
      agentModel: "ghost",
    });

    expect(selection).toMatchObject({
      model: session,
      source: "session",
      fallback: "agent-model-missing",
      requested: "ghost",
    });
  });

  it("keeps the default choice when the agent names no model", () => {
    const selection = selectAdvisorModel({
      sessionModel: session,
      configuredModels: [session, reviewer],
      settings: { mode: "agent" },
    });

    expect(selection).toMatchObject({
      model: reviewer,
      source: "configured-role",
    });
  });

  it("lets the named model win over the role model", () => {
    const selection = selectAdvisorModel({
      sessionModel: session,
      configuredModels: [session, reviewer, other],
      settings: { mode: "model", model: "other" },
    });

    expect(selection?.model).toBe(other);
    expect(selection?.source).toBe("explicit");
  });

  it("answers nothing when there is no model at all", () => {
    expect(selectAdvisorModel({})).toBeNull();
    expect(
      selectAdvisorModel({
        sessionModel: null,
        configuredModels: [other],
        settings: { mode: "session" },
      }),
    ).toBeNull();
  });

  it("can still review with a named model when the session has none", () => {
    const selection = selectAdvisorModel({
      sessionModel: null,
      configuredModels: [other],
      settings: { mode: "model", model: "other" },
    });

    expect(selection).toMatchObject({
      model: other,
      source: "explicit",
      separate: true,
    });
  });
});

describe("configuredReviewerNames", () => {
  it("lists the configured reviewer names once, falling back to the model id", () => {
    expect(
      configuredReviewerNames([
        session,
        reviewer,
        model({ name: "", model: "gpt-4o-mini" }),
        reviewer,
        null,
      ]),
    ).toEqual(["session", "reviewer", "gpt-4o-mini"]);
  });

  it("lists no reviewer names when nothing is configured", () => {
    expect(configuredReviewerNames(undefined)).toEqual([]);
    expect(configuredReviewerNames([null])).toEqual([]);
  });
});

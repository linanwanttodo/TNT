import { beforeEach, describe, expect, it, vi } from "vitest";

const store = vi.hoisted(() => ({
  selections: undefined as
    Record<string, Record<string, string | null>> | undefined,
  writes: [] as Record<string, unknown>[],
}));

vi.mock("../util/GlobalContext", () => ({
  GlobalContext: class {
    get(key: string) {
      return key === "selectedModelsByProfileId" ? store.selections : undefined;
    }
    update(key: string, value: unknown) {
      if (key === "selectedModelsByProfileId") {
        store.writes.push(value as Record<string, unknown>);
      }
    }
  },
}));

import { rectifySelectedModelsFromGlobalContext } from "./selectedModels";

const PROFILE = "local";

const ROLES = [
  "chat",
  "edit",
  "apply",
  "summarize",
  "embed",
  "rerank",
  "autocomplete",
  "title",
  "classify",
  "subagent",
  "search",
  "advisor",
  "commitMessage",
] as const;

function model(title: string) {
  return {
    title,
    model: title,
    providerName: "openai",
    getConfigurationStatus: () => "valid",
  };
}

function config(byRole: Partial<Record<string, ReturnType<typeof model>[]>>) {
  const modelsByRole: Record<string, unknown[]> = {};
  const selectedModelByRole: Record<string, unknown> = {};
  for (const role of ROLES) {
    modelsByRole[role] = byRole[role] ?? [];
    selectedModelByRole[role] = null;
  }
  return { modelsByRole, selectedModelByRole } as never;
}

function rectify(
  loaded: ReturnType<typeof config>,
  selection?: Record<string, string | null>,
  settingsDefaultModel?: string,
) {
  store.selections = selection ? { [PROFILE]: selection } : undefined;
  return rectifySelectedModelsFromGlobalContext(
    loaded,
    PROFILE,
    settingsDefaultModel,
  );
}

function chosen(result: ReturnType<typeof rectify>, role: string) {
  return result.selectedModelByRole[role as "chat"]?.title ?? null;
}

function recordWrites() {
  return store.writes.at(-1) as Record<string, Record<string, string | null>>;
}

beforeEach(() => {
  store.selections = undefined;
  store.writes = [];
});

describe("rectifySelectedModelsFromGlobalContext: summarize role", () => {
  it("uses the first model tagged for the role when nothing was picked", () => {
    const strong = model("strong");
    const cheap = model("cheap");

    const result = rectify(
      config({ chat: [strong], summarize: [cheap, strong] }),
    );

    expect(chosen(result, "summarize")).toBe("cheap");
    expect(chosen(result, "chat")).toBe("strong");
  });

  it("keeps the role empty when no model carries it", () => {
    const strong = model("strong");

    const result = rectify(config({ chat: [strong] }));

    expect(chosen(result, "summarize")).toBeNull();
    expect(chosen(result, "chat")).toBe("strong");
  });

  it("honors a saved summarize selection over the first tagged model", () => {
    const first = model("first");
    const picked = model("picked");

    const result = rectify(config({ summarize: [first, picked] }), {
      summarize: "picked",
    });

    expect(chosen(result, "summarize")).toBe("picked");
  });

  it("falls back to the first tagged model when the saved name is unknown", () => {
    const first = model("first");
    const second = model("second");

    const result = rectify(config({ summarize: [first, second] }), {
      summarize: "removed-model",
    });

    expect(chosen(result, "summarize")).toBe("first");
    expect(recordWrites()[PROFILE].summarize).toBe("first");
  });

  it("records the resolved summarize model back into the profile", () => {
    const cheap = model("cheap");

    rectify(config({ summarize: [cheap] }));

    expect(recordWrites()[PROFILE].summarize).toBe("cheap");
  });
});

describe("rectifySelectedModelsFromGlobalContext: chat role", () => {
  it("prefers the settings default over the saved chat record", () => {
    const saved = model("saved");
    const fromSettings = model("from-settings");

    const result = rectify(
      config({ chat: [saved, fromSettings] }),
      { chat: "saved" },
      "from-settings",
    );

    expect(chosen(result, "chat")).toBe("from-settings");
  });

  it("ignores a settings default that is not configured", () => {
    const saved = model("saved");
    const first = model("first");

    const result = rectify(
      config({ chat: [first, saved] }),
      { chat: "saved" },
      "gone-model",
    );

    expect(chosen(result, "chat")).toBe("saved");
  });

  it("uses the saved chat record before the first chat model", () => {
    const first = model("first");
    const saved = model("saved");

    const result = rectify(config({ chat: [first, saved] }), { chat: "saved" });

    expect(chosen(result, "chat")).toBe("saved");
  });

  it("uses the first chat model when neither setting names one", () => {
    const first = model("first");
    const second = model("second");

    const result = rectify(config({ chat: [first, second] }));

    expect(chosen(result, "chat")).toBe("first");
  });
});

describe("rectifySelectedModelsFromGlobalContext: same chain for edit and apply", () => {
  it("resolves edit and apply through the same saved-selection-then-first chain", () => {
    const first = model("first");
    const picked = model("picked");

    const result = rectify(
      config({ edit: [first, picked], apply: [picked, first] }),
      { edit: "picked", apply: "first" },
    );

    expect(chosen(result, "edit")).toBe("picked");
    expect(chosen(result, "apply")).toBe("first");
  });
});

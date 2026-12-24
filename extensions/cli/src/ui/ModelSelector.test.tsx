import { setLocale } from "core/i18n/index.js";
import { render } from "ink-testing-library";
import React from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";

const mocks = vi.hoisted(() => ({
  getAvailableChatModels: vi.fn(),
  getCurrentModelIndex: vi.fn(),
}));

vi.mock("../services/index.js", () => ({
  services: {
    model: {
      getAvailableChatModels: mocks.getAvailableChatModels,
      getCurrentModelIndex: mocks.getCurrentModelIndex,
    },
  },
}));

import {
  pressUntil,
  pressUntilMet,
  until,
} from "../../test-utils/renderPress.js";

import { ModelSelector } from "./ModelSelector.js";

async function waitForLoaded(tree: ReturnType<typeof render>): Promise<void> {
  await until(() => (tree.lastFrame() ?? "").includes("Add a model"), 20_000);
  expect(tree.lastFrame()).toContain("Add a model");
}

describe("ModelSelector", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    setLocale("en");
  });

  it("offers Add model instead of an error box when no models exist", async () => {
    mocks.getAvailableChatModels.mockReturnValue([]);
    mocks.getCurrentModelIndex.mockReturnValue(-1);
    const onAdd = vi.fn();

    const tree = render(
      <ModelSelector onSelect={vi.fn()} onAdd={onAdd} onCancel={vi.fn()} />,
    );
    await waitForLoaded(tree);

    expect(tree.lastFrame()).not.toContain("Error");
    expect(tree.lastFrame()).toContain("➤ Add a model");

    await pressUntilMet(tree, "\r", () => onAdd.mock.calls.length > 0);

    expect(onAdd).toHaveBeenCalledTimes(1);
    tree.unmount();
  });

  it("keeps Add model reachable when models are already configured", async () => {
    mocks.getAvailableChatModels.mockReturnValue([
      { provider: "openai", name: "gpt-4.1", index: 0 },
      { provider: "anthropic", name: "claude-sonnet-4-5", index: 1 },
    ]);
    mocks.getCurrentModelIndex.mockReturnValue(0);
    const onAdd = vi.fn();

    const tree = render(
      <ModelSelector onSelect={vi.fn()} onAdd={onAdd} onCancel={vi.fn()} />,
    );
    await waitForLoaded(tree);

    const frame = tree.lastFrame() ?? "";
    expect(frame.indexOf("Add a model")).toBeLessThan(frame.indexOf("gpt-4.1"));
    expect(frame).toContain("➤ gpt-4.1");

    await pressUntil(tree, "\u001B[A", (next) =>
      next.includes("➤ Add a model"),
    );
    await pressUntilMet(tree, "\r", () => onAdd.mock.calls.length > 0);

    expect(onAdd).toHaveBeenCalledTimes(1);
    tree.unmount();
  });
});

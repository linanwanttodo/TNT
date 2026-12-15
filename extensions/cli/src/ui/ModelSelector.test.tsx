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

import { setLocale } from "../i18n/index.js";

import { ModelSelector } from "./ModelSelector.js";

async function flush(): Promise<void> {
  await new Promise((resolve) => setTimeout(resolve, 20));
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
    await flush();

    const frame = tree.lastFrame();
    expect(frame).not.toContain("Error");
    expect(frame).toContain("Add a model");

    tree.stdin.write("\r");
    await flush();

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
    await flush();

    const frame = tree.lastFrame() ?? "";
    expect(frame).toContain("Add a model");
    expect(frame.indexOf("Add a model")).toBeLessThan(frame.indexOf("gpt-4.1"));

    tree.stdin.write("\u001B[A");
    await flush();
    tree.stdin.write("\r");
    await flush();

    expect(onAdd).toHaveBeenCalledTimes(1);
    tree.unmount();
  });
});

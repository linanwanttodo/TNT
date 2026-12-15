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

import { ModelSelector } from "./ModelSelector.js";

async function flush(): Promise<void> {
  await new Promise((resolve) => setTimeout(resolve, 20));
}

describe("ModelSelector", () => {
  beforeEach(() => {
    vi.clearAllMocks();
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
});

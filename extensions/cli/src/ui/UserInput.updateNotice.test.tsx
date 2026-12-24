import { render } from "ink-testing-library";
import React from "react";
import { beforeAll, describe, expect, it, vi } from "vitest";

import { serviceContainer } from "core/services/ServiceContainer.js";
import { SERVICE_NAMES, UpdateStatus } from "core/services/types.js";

import { KeypressProvider } from "./contexts/KeypressContext.js";
import { UserInput } from "./UserInput.js";

/**
 * Update notices moved from the composer footer to the intro banner, so the
 * footer row stays the same whether or not an update is pending.
 */

const tick = (ms = 150) => new Promise((resolve) => setTimeout(resolve, ms));

const updateState = (patch: Record<string, unknown>) => ({
  autoUpdate: false,
  isAutoUpdate: false,
  status: UpdateStatus.IDLE,
  message: "Update available: v0.1.0",
  progress: null,
  error: null,
  isUpdateAvailable: false,
  latestVersion: null,
  currentVersion: "0.0.5",
  ...patch,
});

async function renderInput() {
  const tree = render(
    <KeypressProvider>
      <UserInput
        onSubmit={vi.fn()}
        inputMode={true}
        isWaitingForResponse={false}
        assistant={{} as any}
      />
    </KeypressProvider>,
  );
  await tick();
  return tree;
}

describe("composer footer update notice", () => {
  beforeAll(() => {
    vi.spyOn(console, "error").mockImplementation(() => {});
  });

  it("omits an available update from the footer row", async () => {
    serviceContainer.set(
      SERVICE_NAMES.UPDATE,
      updateState({ isUpdateAvailable: true, latestVersion: "0.1.0" }),
    );

    const tree = await renderInput();
    try {
      const footer = (tree.lastFrame() ?? "").split("\n").at(-1) ?? "";
      expect(footer).not.toContain("Update available");
      expect(footer).not.toContain("v0.1.0");
    } finally {
      tree.unmount();
    }
  });

  it("omits an in-progress update from the footer row", async () => {
    serviceContainer.set(
      SERVICE_NAMES.UPDATE,
      updateState({
        status: UpdateStatus.UPDATING,
        progress: 42,
        latestVersion: "0.1.0",
      }),
    );

    const tree = await renderInput();
    try {
      const frame = tree.lastFrame() ?? "";
      expect(frame).not.toContain("Updating");
      expect(frame).not.toContain("42%");
    } finally {
      tree.unmount();
      serviceContainer.set(SERVICE_NAMES.UPDATE, updateState({}));
    }
  });
});

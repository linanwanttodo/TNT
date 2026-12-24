import { render } from "ink-testing-library";
import React from "react";
import { afterEach, describe, expect, it, vi } from "vitest";

import type { UpdateServiceState } from "../services/types.js";
import { UpdateStatus } from "../services/types.js";
import { getVersion } from "../startup/version.js";

import { IntroMessage } from "./IntroMessage.js";

const update = vi.hoisted(() => ({ current: null as any }));

vi.mock("./hooks/useTerminalSize.js", () => ({
  useTerminalSize: () => ({ columns: 80, rows: 24, isResizing: false }),
}));

vi.mock("./hooks/useService.js", () => ({
  useServices: () => ({
    services: { update: update.current, model: { model: null } },
  }),
  useService: () => ({ state: "ready", value: { model: null }, error: null }),
}));

function frameOf(element: React.ReactElement): string {
  const tree = render(element);
  try {
    return tree.lastFrame() ?? "";
  } finally {
    tree.unmount();
  }
}

afterEach(() => {
  vi.unstubAllEnvs();
});

function updateState(patch: Partial<UpdateServiceState>): UpdateServiceState {
  return {
    autoUpdate: false,
    isAutoUpdate: false,
    status: UpdateStatus.IDLE,
    message: "TNT v0.0.5",
    progress: null,
    error: null,
    isUpdateAvailable: false,
    latestVersion: null,
    currentVersion: "0.0.5",
    ...patch,
  };
}

describe("IntroMessage update line", () => {
  it("renders the available update under the startup banner", () => {
    update.current = updateState({
      isUpdateAvailable: true,
      latestVersion: "0.1.0",
    });
    vi.stubEnv("NO_COLOR", "");

    const frame = frameOf(<IntroMessage />);
    // The banner prints the package version, which moves with a release bump.
    const bannerAt = frame.indexOf(`TNT CLI v${getVersion()}`);
    const updateAt = frame.indexOf("Update available: v0.0.5 -> v0.1.0");

    expect(bannerAt).toBeGreaterThanOrEqual(0);
    expect(updateAt).toBeGreaterThan(bannerAt);
  });

  it("leaves the banner clean when no update is available", () => {
    update.current = updateState({});

    const frame = frameOf(<IntroMessage />);

    expect(frame).not.toContain("Update available");
  });
});

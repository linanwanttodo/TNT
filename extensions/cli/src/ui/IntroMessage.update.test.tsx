import type { UpdateServiceState } from "core/services/types.js";
import { UpdateStatus } from "core/services/types.js";
import { getVersion } from "core/startup/version.js";
import { render } from "ink-testing-library";
import React from "react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { IntroMessage } from "./IntroMessage.js";

const update = vi.hoisted(() => ({ current: null as any }));
const terminal = vi.hoisted(() => ({ columns: 80 }));

vi.mock("./hooks/useTerminalSize.js", () => ({
  useTerminalSize: () => ({
    columns: terminal.columns,
    rows: 24,
    isResizing: false,
  }),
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
  terminal.columns = 80;
  vi.unstubAllEnvs();
});

function centerOf(line: string): number {
  const text = line.trim();
  return line.indexOf(text) + text.length / 2;
}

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
    const bannerAt = frame.indexOf(`TNT CLI v${getVersion()}`);
    const updateAt = frame.indexOf("Update available: v0.0.5 -> v0.1.0");

    expect(bannerAt).toBeGreaterThanOrEqual(0);
    expect(updateAt).toBeGreaterThan(bannerAt);
  });

  it("centers the update line under the banner", () => {
    update.current = updateState({
      isUpdateAvailable: true,
      latestVersion: "0.1.0",
    });
    vi.stubEnv("NO_COLOR", "");
    terminal.columns = 60;

    const frame = frameOf(<IntroMessage />);
    const lines = frame.split("\n");
    const updateLine =
      lines.find((line) => line.includes("Update available")) ?? "";

    expect(updateLine).not.toBe("");
    expect(Math.abs(centerOf(updateLine) - 30)).toBeLessThanOrEqual(1);
    expect(lines.every((line) => line.trimEnd().length <= 60)).toBe(true);
  });

  it("leaves the banner clean when no update is available", () => {
    update.current = updateState({});

    const frame = frameOf(<IntroMessage />);

    expect(frame).not.toContain("Update available");
  });
});

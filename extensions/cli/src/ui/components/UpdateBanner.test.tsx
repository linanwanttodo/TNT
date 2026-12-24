import { render } from "ink-testing-library";
import React from "react";
import { afterEach, beforeEach, describe, expect, it } from "vitest";

import { setLocale } from "../../i18n/index.js";
import type { UpdateServiceState } from "../../services/types.js";
import { UpdateStatus } from "../../services/types.js";

import { UpdateBanner } from "./UpdateBanner.js";

function state(patch: Partial<UpdateServiceState>): UpdateServiceState {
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

function frameOf(element: React.ReactElement): string {
  const tree = render(element);
  try {
    return tree.lastFrame() ?? "";
  } finally {
    tree.unmount();
  }
}

beforeEach(() => {
  setLocale("en");
});

afterEach(() => {
  setLocale("en");
});

describe("UpdateBanner", () => {
  it("is silent when the installed version is current", () => {
    const frame = frameOf(
      <UpdateBanner state={state({ status: UpdateStatus.IDLE })} />,
    );

    expect(frame.trim()).toBe("");
  });

  it("announces both versions when an update is available", () => {
    const frame = frameOf(
      <UpdateBanner
        state={state({
          isUpdateAvailable: true,
          latestVersion: "0.1.0",
          message: "Update available: v0.1.0",
        })}
      />,
    );

    expect(frame).toContain("Update available: v0.0.5 -> v0.1.0");
  });

  it("shows progress and a bar while the update installs", () => {
    const frame = frameOf(
      <UpdateBanner
        state={state({
          status: UpdateStatus.UPDATING,
          progress: 42,
          latestVersion: "0.1.0",
          message: "Updating to v0.1.0",
        })}
      />,
    );

    expect(frame).toContain("Updating v0.0.5 -> v0.1.0");
    expect(frame).toContain("42%");
    expect(frame).toContain("█");
    expect(frame).toContain("░");
    expect(frame).toContain("restarting when it finishes");
  });

  it("tells the reader how to restart when the update completes", () => {
    const frame = frameOf(
      <UpdateBanner
        state={state({
          status: UpdateStatus.UPDATED,
          progress: 100,
          latestVersion: "0.1.0",
          message: "Updated to v0.1.0",
        })}
      />,
    );

    expect(frame).toContain("Updated v0.0.5 -> v0.1.0");
    expect(frame).toContain("exit and reopen tnt");
  });

  it("reports a failed update with its reason", () => {
    const frame = frameOf(
      <UpdateBanner
        state={state({
          status: UpdateStatus.ERROR,
          latestVersion: "0.1.0",
          message: "Update failed",
          error: new Error("network unreachable"),
        })}
      />,
    );

    expect(frame).toContain("Update failed: network unreachable");
  });

  it("speaks Chinese when the locale is zh-CN", () => {
    setLocale("zh-CN");

    expect(
      frameOf(
        <UpdateBanner
          state={state({ isUpdateAvailable: true, latestVersion: "0.1.0" })}
        />,
      ),
    ).toContain("有可用更新：v0.0.5 -> v0.1.0");

    expect(
      frameOf(
        <UpdateBanner
          state={state({
            status: UpdateStatus.UPDATED,
            latestVersion: "0.1.0",
          })}
        />,
      ),
    ).toContain("重启后生效");
  });
});

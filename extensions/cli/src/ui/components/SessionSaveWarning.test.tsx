import { render } from "ink-testing-library";
import React from "react";
import { afterEach, describe, expect, it } from "vitest";

(
  globalThis as unknown as { IS_REACT_ACT_ENVIRONMENT: boolean }
).IS_REACT_ACT_ENVIRONMENT = true;

import {
  clearLastSessionSaveFailure,
  recordSessionSaveFailure,
} from "../../session/saveStatus.js";

import { SessionSaveWarning } from "./SessionSaveWarning.js";

function frameOf(element: React.ReactElement): string {
  const tree = render(element);
  const frame = tree.lastFrame() ?? "";
  tree.unmount();
  return frame;
}

describe("SessionSaveWarning", () => {
  afterEach(() => {
    clearLastSessionSaveFailure();
  });

  it("renders nothing when the last save succeeded", () => {
    expect(frameOf(<SessionSaveWarning />)).toBe("");
  });

  it("shows the save failure reason in the status bar", () => {
    recordSessionSaveFailure(new Error("ENOSPC: no space left on device"));

    const frame = frameOf(<SessionSaveWarning />);

    expect(frame).toContain("Save failed");
    expect(frame).toContain("ENOSPC: no space left on device");
  });

  it("truncates a long failure reason", () => {
    recordSessionSaveFailure(new Error("x".repeat(120)));

    const frame = frameOf(<SessionSaveWarning />);

    expect(frame).toContain("...");
    expect(frame).not.toContain("x".repeat(120));
  });
});

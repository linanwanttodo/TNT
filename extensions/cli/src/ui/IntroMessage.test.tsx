import { render } from "ink-testing-library";
import React from "react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { IntroMessage } from "./IntroMessage.js";

const terminal = vi.hoisted(() => ({ columns: 80 }));

vi.mock("./hooks/useTerminalSize.js", () => ({
  useTerminalSize: () => ({
    columns: terminal.columns,
    rows: 24,
    isResizing: false,
  }),
}));

afterEach(() => {
  terminal.columns = 80;
  vi.unstubAllEnvs();
});

function frameOf(element: React.ReactElement): string | undefined {
  const tree = render(element);
  const frame = tree.lastFrame();
  tree.unmount();
  return frame;
}

function centerOf(line: string): number {
  const text = line.trim();
  return line.indexOf(text) + text.length / 2;
}

describe("IntroMessage", () => {
  it("renders the brand plate", () => {
    vi.stubEnv("NO_COLOR", "");
    const frame = frameOf(<IntroMessage />) ?? "";
    expect(frame).toContain("██████");
    expect(frame).not.toContain("Tip:");
  });

  it("leaves Org, Config and Model to the status bar", () => {
    const frame = frameOf(<IntroMessage />) ?? "";

    // Only the version, model and help pointer stay in the header.
    expect(frame).toContain("TNT CLI v");
    expect(frame).toContain("/help");
    expect(frame).not.toContain("Directory:");
    expect(frame).not.toContain("GitHub:");
    expect(frame).not.toContain("Org:");
    expect(frame).not.toContain("Config:");
    expect(frame).not.toContain("Loading...");
  });

  it("centers the wordmark and the lines under it at eighty columns", () => {
    vi.stubEnv("NO_COLOR", "");
    terminal.columns = 80;
    const frame = frameOf(<IntroMessage />) ?? "";
    const lines = frame.split("\n");
    const logo = lines.find((line) => line.includes("███████")) ?? "";
    const version = lines.find((line) => line.includes("TNT CLI v")) ?? "";
    const help = lines.find((line) => line.includes("Send /help")) ?? "";

    expect(logo).not.toBe("");
    expect(Math.abs(centerOf(logo) - 40)).toBeLessThanOrEqual(1);
    expect(Math.abs(centerOf(version) - 40)).toBeLessThanOrEqual(1);
    expect(Math.abs(centerOf(help) - 40)).toBeLessThanOrEqual(1);
  });

  it("keeps the centered wordmark on one line at sixty columns", () => {
    vi.stubEnv("NO_COLOR", "");
    terminal.columns = 60;
    const frame = frameOf(<IntroMessage />) ?? "";
    const plain = frame.replace(/\u001b\[[0-9;]*m/g, "");
    const lines = plain.split("\n");
    const logo = lines.find((line) => line.includes("███████")) ?? "";

    expect(logo).not.toBe("");
    expect(Math.abs(centerOf(logo) - 30)).toBeLessThanOrEqual(1);
    expect(lines.every((line) => line.trimEnd().length <= 60)).toBe(true);
  });

  it("degrades to the compact wordmark on a very narrow terminal", () => {
    vi.stubEnv("NO_COLOR", "");
    terminal.columns = 24;
    const frame = frameOf(<IntroMessage />) ?? "";
    const plain = frame.replace(/\u001b\[[0-9;]*m/g, "");
    const lines = plain.split("\n");

    expect(frame).toContain("▀██▀ █▄ █ ▀██▀");
    expect(frame).not.toContain("███████");
    expect(lines.every((line) => line.trimEnd().length <= 24)).toBe(true);
  });
});

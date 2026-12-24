import { render } from "ink-testing-library";
import React from "react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { BrandBanner } from "./BrandBanner.js";

const terminal = vi.hoisted(() => ({ columns: 80 }));

vi.mock("../hooks/useTerminalSize.js", () => ({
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

function frameOf(element: React.ReactElement): string {
  const tree = render(element);
  try {
    return tree.lastFrame() ?? "";
  } finally {
    tree.unmount();
  }
}

describe("BrandBanner", () => {
  it("draws the wordmark, the name and the version", () => {
    // The shell that runs the suite may export NO_COLOR; the plate is the
    // colour path, so the test asks for it explicitly.
    vi.stubEnv("NO_COLOR", "");
    const frame = frameOf(<BrandBanner version="1.2.3" />);
    // Bare header: wordmark, version, model and the help pointer only.
    expect(frame).toContain("███████  ██   ██  ███████");
    expect(frame).toContain("TNT CLI v1.2.3");
    expect(frame).toContain("Send /help for help information.");
    expect(frame).not.toContain("╭");
    expect(frame).not.toContain("Directory:");
  });

  it("centers the wordmark over the version line", () => {
    vi.stubEnv("NO_COLOR", "");
    const frame = frameOf(<BrandBanner version="1.2.3" />);
    const lines = frame.split("\n");
    const logo = lines.find((line) => line.includes("███████")) ?? "";
    const version = lines.find((line) => line.includes("TNT CLI v")) ?? "";

    const centerOf = (line: string): number => {
      const text = line.trim();
      return line.indexOf(text) + text.length / 2;
    };

    expect(Math.abs(centerOf(logo) - centerOf(version))).toBeLessThanOrEqual(1);
  });

  it("switches to the compact wordmark when the terminal is narrow", () => {
    vi.stubEnv("NO_COLOR", "");
    terminal.columns = 24;
    const frame = frameOf(<BrandBanner version="1.2.3" />);

    expect(frame).toContain("▀██▀ █▄ █ ▀██▀");
    expect(frame).not.toContain("███████");
    expect(frame).toContain("TNT CLI v1.2.3");
  });

  it("keeps every wordmark row intact at sixty columns", () => {
    vi.stubEnv("NO_COLOR", "");
    terminal.columns = 60;
    const frame = frameOf(<BrandBanner version="1.2.3" />);

    expect(frame).toContain("███████  ██   ██  ███████");
    expect(frame).toContain(" █████   ███  ██   █████");
    expect(frame).toContain("  ███    ██ █ ██    ███");
    expect(frame).toContain("  ███    ██  ███    ███");
  });
});

import { summarizeUsage, type UsageRecord } from "core/usage/usageSummary";
import { fireEvent, screen, waitFor } from "@testing-library/react";
import { describe, expect, test } from "vitest";
import { MockIdeMessenger } from "../../../context/MockIdeMessenger";
import { setLanguage } from "../../../i18n";
import { renderWithProviders } from "../../../util/test/render";
import { UsageSection } from "./UsageSection";

function at(day: string, hour = 12): number {
  const [year, month, date] = day.split("-").map(Number);
  return new Date(year, month - 1, date, hour).getTime();
}

function rec(overrides: Partial<UsageRecord> = {}): UsageRecord {
  return {
    timestamp: at("2026-12-24"),
    sessionId: "abcdef1234567890",
    model: "claude-sonnet",
    inputTokens: 1000,
    outputTokens: 500,
    cacheReadTokens: 100,
    cacheWriteTokens: 0,
    cost: 0.42,
    currency: "USD",
    ...overrides,
  };
}

describe("UsageSection", () => {
  test("renders daily totals, heatmap, sessions and model detail", async () => {
    const summary = summarizeUsage(
      [
        rec(),
        rec({
          timestamp: at("2026-12-23"),
          sessionId: "session-b",
          model: "gpt-5",
          cost: 1.25,
          inputTokens: 2000,
          outputTokens: 1000,
        }),
        rec({
          timestamp: at("2026-12-20"),
          sessionId: "abcdef1234567890",
          model: "local-model",
          cost: 0,
          unpriced: true,
        }),
      ],
      { now: at("2026-12-24"), windowDays: 371 },
    );
    const messenger = new MockIdeMessenger();
    messenger.responses["usage/getStats"] = summary;
    await renderWithProviders(<UsageSection />, {
      mockIdeMessenger: messenger,
    });

    await screen.findByText("Usage & Stats");
    expect(screen.getByText("6k")).toBeTruthy();
    expect(screen.getByText("$1.67")).toBeTruthy();
    expect(screen.getByTestId("usage-heatmap")).toBeTruthy();
    expect(screen.getByText("claude-sonnet")).toBeTruthy();

    const sessionButtons = screen
      .getAllByRole("button")
      .filter((button) => /^[>v]/.test(button.textContent ?? ""));
    expect(sessionButtons[0].textContent).toContain("session-");
    expect(sessionButtons[1].textContent).toContain("abcdef12...");

    fireEvent.click(sessionButtons[1]);
    await screen.findByText("Session detail");
    expect(screen.getAllByText("local-model").length).toBeGreaterThan(1);

    fireEvent.click(screen.getByRole("button", { name: /Cost/ }));
    await waitFor(() => {
      const reordered = screen
        .getAllByRole("button")
        .filter((button) => /^[>v]/.test(button.textContent ?? ""));
      expect(reordered[0].textContent).toContain("abcdef12...");
    });
  });

  test("shows an empty state when nothing was recorded", async () => {
    const messenger = new MockIdeMessenger();
    messenger.responses["usage/getStats"] = summarizeUsage([], {
      now: at("2026-12-24"),
      windowDays: 371,
    });
    await renderWithProviders(<UsageSection />, {
      mockIdeMessenger: messenger,
    });
    await screen.findByText(/No usage recorded yet/);
    expect(screen.queryByTestId("usage-heatmap")).toBeNull();
  });

  test("renders Chinese copy", async () => {
    setLanguage("zh");
    const messenger = new MockIdeMessenger();
    messenger.responses["usage/getStats"] = summarizeUsage([rec()], {
      now: at("2026-12-24"),
      windowDays: 371,
    });
    await renderWithProviders(<UsageSection />, {
      mockIdeMessenger: messenger,
    });
    await screen.findByText("用量与统计");
    setLanguage("en");
  });
});

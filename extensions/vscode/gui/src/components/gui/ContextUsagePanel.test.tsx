import { act, fireEvent, screen, waitFor } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { renderWithProviders } from "../../util/test/render";
import { sessionSlice } from "../../redux/slices/sessionSlice";
import { setSettingsMirror } from "../../util/settingsMirror";
import { ContextUsagePanel } from "./ContextUsagePanel";

describe("ContextUsagePanel", () => {
  it("shows the token breakdown and closes completely on minus", async () => {
    const onClose = vi.fn();
    const { store } = await renderWithProviders(
      <ContextUsagePanel onClose={onClose} />,
    );

    act(() => {
      store.dispatch(sessionSlice.actions.setContextPercentage(0.189));
      store.dispatch(
        sessionSlice.actions.setTokenBreakdown({
          systemPrompt: 2100,
          tools: 11400,
          mcp: 7500,
          skills: 7700,
          conversation: 63300,
          used: 94500,
          available: 500000,
          contextLength: 500000,
        }),
      );
    });

    expect(await screen.findByText("Context Usage")).toBeInTheDocument();
    expect(screen.getByText("19% Full")).toBeInTheDocument();
    expect(screen.getByText("Tool definitions")).toBeInTheDocument();
    expect(screen.getByText("11.4K")).toBeInTheDocument();

    // Minus closes the panel outright (the parent unmounts it); there is
    // no collapsed summary bar left above the composer.
    fireEvent.click(screen.getByTitle("Close context usage"));
    expect(onClose).toHaveBeenCalledTimes(1);
  });

  it("shows window, remaining and cache, and writes a new window", async () => {
    setSettingsMirror({ context: { contextWindow: 400_000 } }, [], {}, []);
    const { store, ideMessenger } = await renderWithProviders(
      <ContextUsagePanel />,
    );
    const request = vi.spyOn(ideMessenger, "request");
    act(() => {
      store.dispatch(
        sessionSlice.actions.setContextUsage({
          contextWindow: 400_000,
          systemPrompt: 1_000,
          tools: 5_000,
          mcp: 0,
          skills: 0,
          conversation: 4_000,
          messageCount: 2,
          used: 10_000,
          remaining: 390_000,
          usedPercent: 2.5,
          remainingPercent: 97.5,
          measuredPromptTokens: 10_500,
          cacheReadTokens: 8_000,
          cacheWriteTokens: 500,
          cacheHitRate: 8_000 / 10_500,
        }),
      );
    });

    expect(await screen.findByText("Context window")).toBeInTheDocument();
    expect(screen.getByText("400K tokens")).toBeInTheDocument();
    expect(screen.getByText("Remaining")).toBeInTheDocument();
    expect(screen.getByText("390K (97.5%)")).toBeInTheDocument();
    expect(screen.getByText("8K read / 500 write (76.2%)")).toBeInTheDocument();

    const input = screen.getByLabelText(
      "Context window (tokens)",
    ) as HTMLInputElement;
    fireEvent.change(input, { target: { value: "600000" } });
    fireEvent.click(screen.getByText("Apply"));
    await waitFor(() =>
      expect(request).toHaveBeenCalledWith("settings/update", {
        key: "context.contextWindow",
        value: 600000,
        layer: "user",
      }),
    );
    expect(
      await screen.findByText("Context window updated."),
    ).toBeInTheDocument();
  });

  it("rejects a window outside the allowed range without writing", async () => {
    setSettingsMirror({}, [], {}, []);
    const { ideMessenger, store } = await renderWithProviders(
      <ContextUsagePanel />,
    );
    act(() => {
      store.dispatch(sessionSlice.actions.setContextPercentage(0));
    });
    const request = vi.spyOn(ideMessenger, "request");
    const input = screen.getByLabelText(
      "Context window (tokens)",
    ) as HTMLInputElement;
    fireEvent.change(input, { target: { value: "10" } });
    fireEvent.click(screen.getByText("Apply"));
    expect(
      await screen.findByText(
        "Context window must be an integer between 1024 and 10000000 tokens.",
      ),
    ).toBeInTheDocument();
    expect(request).not.toHaveBeenCalledWith(
      "settings/update",
      expect.anything(),
    );
  });
});

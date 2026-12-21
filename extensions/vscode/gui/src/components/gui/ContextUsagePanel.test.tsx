import { act, fireEvent, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { renderWithProviders } from "../../util/test/render";
import { sessionSlice } from "../../redux/slices/sessionSlice";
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
});

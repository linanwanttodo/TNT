import { act, screen, waitFor } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { MockIdeMessenger } from "../../context/MockIdeMessenger";
import { newSession } from "../../redux/slices/sessionSlice";
import { setTabs } from "../../redux/slices/tabsSlice";
import { setupStore } from "../../redux/store";
import { renderWithProviders } from "../../util/test/render";
import { TabBar } from "./TabBar";

async function renderTabBar(messenger = new MockIdeMessenger()) {
  const store = setupStore({ ideMessenger: messenger });
  const rendered = await renderWithProviders(<TabBar />, {
    store,
    mockIdeMessenger: messenger,
  });
  // Seed after mount so startup listeners cannot replace the session.
  await act(async () => {
    store.dispatch(
      newSession({
        sessionId: "session-1",
        title: "Session one",
        workspaceDirectory: "",
        history: [
          {
            message: { role: "user", content: "hello" },
            contextItems: [],
          } as never,
        ],
      }),
    );
    store.dispatch(
      setTabs([
        {
          id: "tab-1",
          title: "Session one",
          isActive: true,
          sessionId: "session-1",
        },
      ]),
    );
  });
  return { ...rendered, store, messenger };
}

describe("TabBar", () => {
  it("does not reload the session when the active tab is clicked", async () => {
    const messenger = new MockIdeMessenger();
    const request = vi.spyOn(messenger, "request");
    const { user } = await renderTabBar(messenger);
    request.mockClear();

    await user.click(screen.getByText("Session one"));

    expect(
      request.mock.calls.filter(([type]) => type === "history/load"),
    ).toEqual([]);
    expect(
      request.mock.calls.filter(([type]) => type === "history/save"),
    ).toEqual([]);
  });

  it("saves the current session before closing the last tab", async () => {
    const messenger = new MockIdeMessenger();
    const request = vi.spyOn(messenger, "request");
    const { user, store, container } = await renderTabBar(messenger);
    request.mockClear();

    await user.click(container.querySelector(".agent-tab-close")!);

    await waitFor(() => {
      expect(store.getState().session.id).not.toBe("session-1");
    });
    expect(
      request.mock.calls.filter(([type]) => type === "history/save"),
    ).toHaveLength(1);
    expect(store.getState().session.history).toEqual([]);
  });

  it("keeps the last tab open and reports the error when saving fails", async () => {
    const messenger = new MockIdeMessenger();
    const original = messenger.request.bind(messenger);
    messenger.request = (async (type: never, data: never) => {
      if (type === "history/save") {
        return { status: "error", error: "disk full", done: true };
      }
      return original(type, data);
    }) as typeof messenger.request;
    const { user, store, container } = await renderTabBar(messenger);

    await user.click(container.querySelector(".agent-tab-close")!);

    expect(await screen.findByRole("alert")).toBeTruthy();
    expect(store.getState().session.id).toBe("session-1");
    expect(store.getState().tabs.tabs).toHaveLength(1);
    expect(screen.getByText("Session one")).toBeTruthy();
  });
});

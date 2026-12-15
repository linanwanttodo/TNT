import { act, screen } from "@testing-library/react";
import { sessionSlice } from "../../../redux/slices/sessionSlice";
import { renderWithProviders } from "../../../util/test/render";
import { getElementByText } from "../../../util/test/utils";
import { Chat } from "../Chat";

test("compaction summaries stay out of the transcript", async () => {
  const { store } = await renderWithProviders(<Chat />);

  await act(async () => {
    store.dispatch(
      sessionSlice.actions.newSession({
        sessionId: "session-1",
        title: "Compacted",
        history: [
          {
            message: { role: "user", content: "old question" },
            contextItems: [],
          },
          {
            message: { role: "assistant", content: "old answer" },
            contextItems: [],
            conversationSummary: "SUMMARY_MARKER",
          },
        ],
      } as any),
    );
  });

  await getElementByText("old answer");
  expect(screen.queryByText(/Context compacted/)).toBeNull();
  expect(screen.queryByText(/SUMMARY_MARKER/)).toBeNull();
});

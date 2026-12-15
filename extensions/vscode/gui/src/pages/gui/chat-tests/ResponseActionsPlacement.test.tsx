import { act } from "@testing-library/react";
import { sessionSlice } from "../../../redux/slices/sessionSlice";
import { renderWithProviders } from "../../../util/test/render";
import { getElementByText } from "../../../util/test/utils";
import { Chat } from "../Chat";

function toolCallStates() {
  return ["t1", "t2", "t3"].map((id, index) => ({
    toolCallId: id,
    toolCall: {
      id,
      type: "function" as const,
      function: { name: "read_file", arguments: "{}" },
    },
    status: "done" as const,
    parsedArgs: { filepath: `file-${index}.ts` },
  }));
}

test("collapses tool actions above the turn and keeps one actions row after it", async () => {
  const { store } = await renderWithProviders(<Chat />);

  await act(async () => {
    store.dispatch(
      sessionSlice.actions.newSession({
        sessionId: "session-1",
        title: "Placement",
        history: [
          {
            message: { role: "user", content: "first question" },
            contextItems: [],
          },
          {
            message: { role: "assistant", content: "first answer" },
            contextItems: [],
            toolCallStates: toolCallStates(),
          },
          {
            message: { role: "user", content: "second question" },
            contextItems: [],
          },
          {
            message: { role: "assistant", content: "final answer" },
            contextItems: [],
          },
        ],
      } as any),
    );
  });

  await getElementByText("final answer");

  const turns = [...document.querySelectorAll(".agent-turn")];
  expect(turns).toHaveLength(2);

  const actions = document.querySelectorAll(".agent-message-actions");
  expect(actions).toHaveLength(2);

  const firstMessage = turns[0].querySelector(".agent-message-assistant");
  expect(firstMessage?.firstElementChild?.className).toContain(
    "agent-tool-group",
  );

  const header = firstMessage?.querySelector(".agent-group-header");
  expect(header?.getAttribute("aria-expanded")).toBe("false");
  expect(header?.textContent).toContain("Read 3 files");
  expect(
    firstMessage?.querySelector(".agent-tool-group-body")?.className,
  ).toContain("max-h-0");

  expect(
    firstMessage!.compareDocumentPosition(actions[0]) &
      Node.DOCUMENT_POSITION_FOLLOWING,
  ).toBeTruthy();
});

import { act, fireEvent } from "@testing-library/react";
import { sessionSlice } from "../../../redux/slices/sessionSlice";
import { renderWithProviders } from "../../../util/test/render";
import { getElementByText } from "../../../util/test/utils";
import { Chat } from "../Chat";

function toolState(
  id: string,
  name: string,
  status: string,
  parsedArgs: Record<string, unknown>,
) {
  return {
    toolCallId: id,
    toolCall: {
      id,
      type: "function" as const,
      function: { name, arguments: JSON.stringify(parsedArgs) },
    },
    status,
    parsedArgs,
    output: [{ name: "Tool Result", description: "", content: `${id} output` }],
  };
}

test("consecutive tool steps collapse into one aggregate line with thinking", async () => {
  const { store } = await renderWithProviders(<Chat />);

  await act(async () => {
    store.dispatch(
      sessionSlice.actions.newSession({
        sessionId: "session-agg",
        title: "Aggregation",
        history: [
          {
            message: { role: "user", content: "look around" },
            contextItems: [],
          },
          {
            message: { role: "assistant", content: "I'll orient myself." },
            contextItems: [],
          },
          {
            message: { role: "assistant", content: "" },
            contextItems: [],
            reasoning: {
              text: "Check the branches first.",
              active: false,
              startAt: 1_000,
              endAt: 1_000 + 216_000,
            },
            toolCallStates: [
              toolState("t1", "read_file", "done", { filepath: "a.ts" }),
              toolState("t2", "ls", "done", { dirPath: "src" }),
            ],
          },
          {
            message: { role: "tool", content: "t1 output", toolCallId: "t1" },
            contextItems: [],
          },
          {
            message: { role: "assistant", content: "" },
            contextItems: [],
            toolCallStates: [
              toolState("t3", "run_terminal_command", "done", {
                command: "git branch",
              }),
              toolState("t4", "run_terminal_command", "errored", {
                command: "git nope",
              }),
            ],
          },
          {
            message: { role: "assistant", content: "Done looking." },
            contextItems: [],
          },
        ],
      } as any),
    );
  });

  await getElementByText("Done looking.");

  const headers = [...document.querySelectorAll(".agent-group-header")];
  expect(headers).toHaveLength(1);
  expect(headers[0].textContent).toContain(
    "Thought for 3m 36s, read 1 file, listed 1 directory, ran 2 shell commands",
  );
  const failed = headers[0].querySelector(".agent-group-failed");
  expect(failed?.textContent).toBe("1 failed");

  // Expanding reveals the thinking text and every call's detail row.
  fireEvent.click(headers[0]);
  expect(headers[0].getAttribute("aria-expanded")).toBe("true");
  expect(document.body.textContent).toContain("Check the branches first.");
  expect(document.body.textContent).toContain("git branch");
  expect(document.body.textContent).toContain("git nope");
});

test("assistant text between tool steps splits the aggregate", async () => {
  const { store } = await renderWithProviders(<Chat />);

  await act(async () => {
    store.dispatch(
      sessionSlice.actions.newSession({
        sessionId: "session-split",
        title: "Split",
        history: [
          {
            message: { role: "user", content: "go" },
            contextItems: [],
          },
          {
            message: { role: "assistant", content: "" },
            contextItems: [],
            toolCallStates: [
              toolState("t1", "run_terminal_command", "done", {
                command: "one",
              }),
              toolState("t2", "run_terminal_command", "done", {
                command: "two",
              }),
            ],
          },
          {
            message: { role: "assistant", content: "Halfway there." },
            contextItems: [],
          },
          {
            message: { role: "assistant", content: "" },
            contextItems: [],
            toolCallStates: [
              toolState("t3", "grep_search", "done", { query: "x" }),
              toolState("t4", "run_terminal_command", "calling", {
                command: "three",
              }),
            ],
          },
        ],
      } as any),
    );
  });

  await getElementByText("Halfway there.");

  const headers = [...document.querySelectorAll(".agent-group-header")];
  expect(headers).toHaveLength(2);
  expect(headers[0].textContent).toContain("Ran 2 shell commands");
  // A running call keeps the line in present tense with live counts.
  expect(headers[1].textContent).toContain(
    "Searching for 1 pattern, running 1 shell command",
  );
});

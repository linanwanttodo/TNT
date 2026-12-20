import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { TodoToolCard } from "./TodoToolCard";
import {
  latestTodoDetails,
  parseTodoPayload,
  stripTodoPayload,
} from "./todoPayload";

function todoState(content: string | undefined, status = "done") {
  return {
    toolCallId: "todo-1",
    toolCall: {
      id: "todo-1",
      type: "function",
      function: { name: "Todo", arguments: "{}" },
    },
    status,
    parsedArgs: { action: "list" },
    output:
      content === undefined
        ? undefined
        : [{ name: "Tool Result", description: "", content }],
  } as any;
}

const PAYLOAD = JSON.stringify({
  action: "toggle",
  todos: [
    { id: 1, text: "读代码", done: true },
    { id: 2, text: "写卡片", done: false },
    { id: 3, text: "跑测试", done: false },
  ],
  nextId: 4,
});

describe("todo payload parsing", () => {
  it("parses the tnt-todo payload after the human text", () => {
    const details = parseTodoPayload(
      `Current todo list:\n[x] #1: 读代码\n\ntnt-todo:${PAYLOAD}`,
    );
    expect(details?.action).toBe("toggle");
    expect(details?.todos).toHaveLength(3);
    expect(details?.nextId).toBe(4);
  });

  it("rejects malformed payloads instead of throwing", () => {
    expect(parseTodoPayload("tnt-todo:{not json")).toBeUndefined();
    expect(parseTodoPayload('tnt-todo:{"action":"list"}')).toBeUndefined();
    expect(
      parseTodoPayload('tnt-todo:{"action":"bogus","todos":[],"nextId":1}'),
    ).toBeUndefined();
    expect(
      parseTodoPayload(
        'tnt-todo:{"action":"list","todos":[{"id":"1","text":"x","done":false}],"nextId":2}',
      ),
    ).toBeUndefined();
    expect(parseTodoPayload("no marker here")).toBeUndefined();
    expect(parseTodoPayload(undefined)).toBeUndefined();
  });

  it("takes the latest parseable payload and strips the marker tail", () => {
    const older = `a\n\ntnt-todo:${JSON.stringify({ action: "add", todos: [], nextId: 1 })}`;
    const newer = `b\n\ntnt-todo:${PAYLOAD}`;
    expect(
      latestTodoDetails([older, "tnt-todo:{broken", newer])?.todos,
    ).toHaveLength(3);
    expect(stripTodoPayload(newer)).toBe("b");
    expect(stripTodoPayload("plain")).toBe("plain");
  });
});

describe("TodoToolCard", () => {
  it("renders the checklist with progress and done state", () => {
    render(
      <TodoToolCard toolCallState={todoState(`done\n\ntnt-todo:${PAYLOAD}`)} />,
    );
    expect(screen.getByText("1/3")).toBeTruthy();
    expect(screen.getByText("读代码")).toBeTruthy();
    expect(screen.getByText("写卡片")).toBeTruthy();
    const doneItem = screen.getByText("读代码").closest("li");
    expect(doneItem?.getAttribute("data-done")).toBe("true");
    expect(screen.getByRole("progressbar").getAttribute("aria-valuenow")).toBe(
      "1",
    );
    // The raw payload never reaches the transcript.
    expect(screen.queryByText(/tnt-todo/)).toBeNull();
  });

  it("collapses and expands from the header", () => {
    render(
      <TodoToolCard toolCallState={todoState(`x\n\ntnt-todo:${PAYLOAD}`)} />,
    );
    fireEvent.click(screen.getByRole("button", { name: /collapse todo/i }));
    expect(screen.queryByText("写卡片")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: /expand todo/i }));
    expect(screen.getByText("写卡片")).toBeTruthy();
  });

  it("degrades to the stripped text on a malformed payload", () => {
    render(
      <TodoToolCard
        toolCallState={todoState("Added todo #1: 读代码\n\ntnt-todo:{broken")}
      />,
    );
    expect(screen.getByText("Added todo #1: 读代码")).toBeTruthy();
    expect(screen.queryByText(/broken/)).toBeNull();
  });

  it("shows the pending item text while the call is still running", () => {
    const state = todoState(undefined, "calling");
    state.parsedArgs = { action: "add", text: "写卡片" };
    render(<TodoToolCard toolCallState={state} />);
    expect(screen.getByText("写卡片")).toBeTruthy();
  });

  it("shows an empty state and payload errors", () => {
    const payload = JSON.stringify({
      action: "toggle",
      todos: [],
      nextId: 1,
      error: "#9 not found",
    });
    render(
      <TodoToolCard toolCallState={todoState(`x\n\ntnt-todo:${payload}`)} />,
    );
    expect(screen.getByText("0/0")).toBeTruthy();
    expect(screen.getByText("#9 not found")).toBeTruthy();
  });
});

import { fireEvent, render, screen } from "@testing-library/react";
import { ToolCallState } from "core";
import { describe, expect, it, vi } from "vitest";
import { ChildToolCalls } from "./ChildToolCalls";

vi.mock("./ToolPermissionActions", () => ({
  ToolPermissionActions: ({ toolCallId }: { toolCallId: string }) => (
    <div data-testid="permission-actions">{toolCallId}</div>
  ),
}));

function child(
  name: string,
  status: ToolCallState["status"],
  extra: Partial<ToolCallState> = {},
): ToolCallState {
  return {
    toolCallId: `code-1-${name}`,
    toolCall: {
      id: `code-1-${name}`,
      type: "function",
      function: { name, arguments: "{}" },
    },
    status,
    parsedArgs: { filepath: "a.ts" },
    output: [
      { name: "Tool Result", description: "result", content: `${name} body` },
    ],
    ...extra,
  } as ToolCallState;
}

describe("ChildToolCalls", () => {
  it("aggregates script calls into one expandable summary line", () => {
    render(
      <ChildToolCalls
        childToolCallStates={[
          child("Read", "done"),
          child("Search", "canceled"),
        ]}
      />,
    );

    expect(screen.getByText(/2 script calls · 1 denied/)).toBeTruthy();
    expect(screen.queryByTestId("child-tool-row")).toBeNull();

    fireEvent.click(screen.getByText(/2 script calls/));
    expect(screen.getAllByTestId("child-tool-row")).toHaveLength(2);
    expect(screen.getByText("Read")).toBeTruthy();

    // Per-call detail expands beneath its row.
    fireEvent.click(screen.getByText("Read"));
    expect(screen.getByText("Read body")).toBeTruthy();
  });

  it("forces the list open while a child waits on permission", () => {
    render(
      <ChildToolCalls
        childToolCallStates={[
          child("Read", "generated", {
            policy: "allowedWithPermission",
            permissionRequestId: "req-1",
          }),
        ]}
      />,
    );

    expect(screen.getByTestId("child-tool-row")).toBeTruthy();
    expect(screen.getByTestId("permission-actions").textContent).toBe(
      "code-1-Read",
    );
  });
});

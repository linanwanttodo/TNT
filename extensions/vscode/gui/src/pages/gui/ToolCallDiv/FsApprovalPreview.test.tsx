import { render, screen } from "@testing-library/react";
import { ToolCallState } from "core";
import { describe, expect, it } from "vitest";
import { FsApprovalPreview, fsApprovalArgs } from "./FsApprovalPreview";

function stateWithArgs(parsedArgs: unknown): ToolCallState {
  return { parsedArgs } as ToolCallState;
}

describe("FsApprovalPreview", () => {
  it("renders path and diff preview for a write approval", () => {
    render(
      <FsApprovalPreview
        toolCallState={stateWithArgs({
          path: "src/app.ts",
          operation: "write",
          bytes: 42,
          preview: "- old line\n+ new line",
          previewTruncated: false,
          isNewFile: false,
        })}
      />,
    );
    expect(screen.getByText("src/app.ts")).toBeTruthy();
    expect(screen.getByText(/- old line/)).toBeTruthy();
    expect(screen.getByText(/\+ new line/)).toBeTruthy();
  });

  it("renders path and sensitive reason for a sensitive read", () => {
    render(
      <FsApprovalPreview
        toolCallState={stateWithArgs({
          path: ".env",
          operation: "read",
          sensitive: "environment file (may hold secrets)",
        })}
      />,
    );
    expect(screen.getByText(".env")).toBeTruthy();
    expect(screen.getByText(/Sensitive file: environment/)).toBeTruthy();
    expect(
      screen.getByText(/will receive this file's contents/),
    ).toBeTruthy();
  });

  it("renders nothing for non-fs tool args", () => {
    expect(fsApprovalArgs(stateWithArgs({ command: "ls" }))).toBeNull();
    expect(fsApprovalArgs(stateWithArgs(undefined))).toBeNull();
    const { container } = render(
      <FsApprovalPreview toolCallState={stateWithArgs({ command: "ls" })} />,
    );
    expect(container.textContent).toBe("");
  });
});

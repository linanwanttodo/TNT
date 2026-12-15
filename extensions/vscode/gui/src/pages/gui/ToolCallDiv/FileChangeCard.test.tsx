import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { IdeMessengerContext } from "../../../context/IdeMessenger";
import { FileChangeCard } from "./FileChangeCard";

function renderCard(ui: React.ReactElement) {
  return render(
    <IdeMessengerContext.Provider value={{ post: vi.fn() } as any}>
      {ui}
    </IdeMessengerContext.Provider>,
  );
}

describe("FileChangeCard", () => {
  it("shows the file path and an addition count for a created file", () => {
    renderCard(
      <FileChangeCard
        mode="create"
        filepath="src/new.ts"
        changes={"line one\nline two\n"}
      />,
    );

    expect(screen.getByText("src/new.ts")).toBeTruthy();
    expect(screen.getByText("+2")).toBeTruthy();
  });

  it("stays collapsed until the header is clicked", () => {
    renderCard(
      <FileChangeCard mode="edit" filepath="src/app.ts" changes={"a\nb"} />,
    );

    expect(screen.queryByText("a")).toBeNull();
    fireEvent.click(
      screen.getByRole("button", { name: /expand file changes/i }),
    );
    expect(screen.getByText("a")).toBeTruthy();
    expect(screen.getByText("b")).toBeTruthy();
  });

  it("dims placeholder lines instead of counting them as additions", () => {
    renderCard(
      <FileChangeCard
        mode="edit"
        filepath="src/app.ts"
        changes={
          "// ... existing code ...\nconst a = 1;\n// ... rest of code ..."
        }
      />,
    );

    expect(screen.getByText("+1")).toBeTruthy();
  });
});

describe("FileChangeCard apply state", () => {
  const state = (status: "streaming" | "done") => ({
    status,
    filepath: "src/app.ts",
    streamId: "stream-1",
    toolCallId: "tool-1",
    numDiffs: 1,
  });

  it("shows progress and a cancel control while applying", () => {
    const post = vi.fn();
    render(
      <IdeMessengerContext.Provider value={{ post } as any}>
        <FileChangeCard
          mode="edit"
          filepath="src/app.ts"
          changes={"a"}
          applyState={state("streaming") as any}
        />
      </IdeMessengerContext.Provider>,
    );

    expect(screen.getByText("Applying")).toBeTruthy();
    fireEvent.click(screen.getByTestId("apply-cancel-button"));
    expect(post).toHaveBeenCalledWith("rejectDiff", {
      filepath: "src/app.ts",
      streamId: "stream-1",
    });
  });

  it("offers accept and reject once the diff is ready", () => {
    const post = vi.fn();
    render(
      <IdeMessengerContext.Provider value={{ post } as any}>
        <FileChangeCard
          mode="edit"
          filepath="src/app.ts"
          changes={"a"}
          applyState={state("done") as any}
        />
      </IdeMessengerContext.Provider>,
    );

    fireEvent.click(screen.getByTestId("codeblock-toolbar-accept"));
    expect(post).toHaveBeenCalledWith("acceptDiff", {
      filepath: "src/app.ts",
      streamId: "stream-1",
    });
    fireEvent.click(screen.getByTestId("codeblock-toolbar-reject"));
    expect(post).toHaveBeenCalledWith("rejectDiff", {
      filepath: "src/app.ts",
      streamId: "stream-1",
    });
  });
});

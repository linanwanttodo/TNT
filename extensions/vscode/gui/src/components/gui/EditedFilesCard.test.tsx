import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { IdeMessengerContext } from "../../context/IdeMessenger";
import { EditedFile } from "../../util/collectEditedFiles";
import { EditedFilesCard } from "./EditedFilesCard";

const files: EditedFile[] = [
  {
    path: "extensions/vscode/gui/src/pages/gui/Chat.tsx",
    added: 17,
    removed: 6,
    diff: [{ type: "added", line: "const card = true;" }],
  },
  {
    path: "extensions/vscode/gui/src/styles/agent-pane.css",
    added: 19,
    removed: 3,
    diff: [{ type: "removed", line: "old-rule: 0;" }],
  },
];

function renderCard(items: EditedFile[] = files) {
  const ideMessenger = { post: vi.fn() };
  render(
    <IdeMessengerContext.Provider value={ideMessenger as any}>
      <EditedFilesCard files={items} />
    </IdeMessengerContext.Provider>,
  );
  return ideMessenger;
}

describe("EditedFilesCard", () => {
  it("summarises how many files were edited with their diff counts", () => {
    renderCard();

    expect(screen.getByText("Edited 2 files")).toBeTruthy();
    expect(screen.getByText("Chat.tsx")).toBeTruthy();
    expect(screen.getByText("agent-pane.css")).toBeTruthy();
    expect(screen.getByText("+17")).toBeTruthy();
    expect(screen.getByText("-6")).toBeTruthy();
    expect(screen.getByText("+19")).toBeTruthy();
    expect(screen.getByText("-3")).toBeTruthy();
  });

  it("shows the combined totals in the view changes footer", () => {
    renderCard();

    const footer = screen.getByRole("button", { name: /view changes/i });
    expect(footer.textContent).toContain("+36");
    expect(footer.textContent).toContain("-9");
  });

  it("expands the card to show each file's changed lines", () => {
    renderCard();

    expect(screen.queryByText("const card = true;")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: /view changes/i }));
    expect(screen.getByText("const card = true;")).toBeTruthy();
    expect(screen.getByText("old-rule: 0;")).toBeTruthy();
  });

  it("opens a file when its row is clicked", () => {
    const ideMessenger = renderCard();

    fireEvent.click(screen.getByText("Chat.tsx"));
    expect(ideMessenger.post).toHaveBeenCalledWith("openFile", {
      path: files[0].path,
    });
  });

  it("renders nothing when there are no edits", () => {
    const { container } = render(
      <IdeMessengerContext.Provider value={{ post: vi.fn() } as any}>
        <EditedFilesCard files={[]} />
      </IdeMessengerContext.Provider>,
    );
    expect(container.textContent).toBe("");
  });
});

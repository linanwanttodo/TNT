import { fireEvent, screen, waitFor } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { renderWithProviders } from "../../util/test/render";
import { ComposerActions } from "./ComposerActions";

function fakeEditor(initial: string) {
  let text = initial;
  const docFor = (value: string) => ({
    type: "doc",
    content: [{ type: "paragraph", content: [{ type: "text", text: value }] }],
  });
  const textOf = (doc: any): string =>
    (doc?.content ?? [])
      .map((block: any) =>
        (block.content ?? []).map((node: any) => node.text ?? "").join(""),
      )
      .join("\n");
  return {
    getText: () => text,
    getJSON: () => docFor(text),
    commands: {
      setContent: (next: string | object) => {
        text = typeof next === "string" ? next : textOf(next);
      },
      insertContent: (next: string | object) => {
        // Plain-text insertion passes JSON text nodes, never an HTML
        // string; the fake flattens nodes back to text.
        const flatten = (nodes: any): string =>
          (Array.isArray(nodes) ? nodes : [nodes])
            .map(
              (node: any) =>
                node.text ??
                (node.type === "paragraph" ? "\n" : "") +
                  flatten(node.content ?? []),
            )
            .join("");
        text += typeof next === "string" ? next : flatten(next);
      },
      focus: () => true,
    },
    state: { selection: { from: text.length } },
    chain: () => ({
      focus: () => ({ insertContentAt: () => ({ run: () => true }) }),
    }),
    __getText: () => text,
  };
}

const baseProps = {
  isMainInput: true,
  isInEdit: false,
  mode: "agent",
  onSend: vi.fn(),
  sendDisabled: false,
  sendTooltip: "Send (Enter)",
};

describe("ComposerActions", () => {
  it("empty composer shows the voice button, content shows send", async () => {
    const { rerender } = await renderWithProviders(
      <ComposerActions
        {...baseProps}
        editor={fakeEditor("") as never}
        editorEmpty
      />,
    );
    expect(screen.getByTestId("voice-input-button")).toBeInTheDocument();
    expect(screen.queryByTestId("submit-input-button")).toBeNull();

    rerender(
      <ComposerActions
        {...baseProps}
        editor={fakeEditor("hello") as never}
        editorEmpty={false}
      />,
    );
    expect(screen.getByTestId("submit-input-button")).toBeInTheDocument();
    expect(screen.queryByTestId("voice-input-button")).toBeNull();
    expect(screen.getByTestId("optimize-prompt-button")).toBeInTheDocument();
  });

  it("optimize streams a replacement and undo restores the original", async () => {
    const editor = fakeEditor("fix bug");
    await renderWithProviders(
      <ComposerActions
        {...baseProps}
        editor={editor as never}
        editorEmpty={false}
      />,
    );
    fireEvent.click(screen.getByTestId("optimize-prompt-button"));
    await waitFor(() => expect(editor.__getText()).toContain("fix bug"));
    await waitFor(() =>
      expect(screen.getByLabelText("Restore original")).toBeInTheDocument(),
    );
    expect(editor.__getText()).not.toBe("fix bug");
    fireEvent.click(screen.getByLabelText("Restore original"));
    expect(editor.__getText()).toBe("fix bug");
  });

  it("undo does not overwrite input typed after the rewrite landed", async () => {
    const editor = fakeEditor("fix bug");
    await renderWithProviders(
      <ComposerActions
        {...baseProps}
        editor={editor as never}
        editorEmpty={false}
      />,
    );
    fireEvent.click(screen.getByTestId("optimize-prompt-button"));
    await waitFor(() =>
      expect(screen.getByLabelText("Restore original")).toBeInTheDocument(),
    );
    const optimized = editor.__getText();
    expect(optimized).not.toBe("fix bug");
    // User keeps typing on top of the rewrite, then hits undo: the new
    // input must survive instead of being replaced by the original.
    editor.commands.insertContent(" and also add tests");
    fireEvent.click(screen.getByLabelText("Restore original"));
    expect(editor.__getText()).toBe(`${optimized} and also add tests`);
    await waitFor(() => expect(screen.getByRole("alert")).toBeInTheDocument());
  });

  it("voice click degrades with a hint when capture is unavailable", async () => {
    await renderWithProviders(
      <ComposerActions
        {...baseProps}
        editor={fakeEditor("") as never}
        editorEmpty
      />,
    );
    fireEvent.click(screen.getByTestId("voice-input-button"));
    await waitFor(() => expect(screen.getByRole("alert")).toBeInTheDocument());
  });
});

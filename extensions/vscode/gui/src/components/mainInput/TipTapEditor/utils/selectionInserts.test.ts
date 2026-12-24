import { Editor } from "@tiptap/core";
import Document from "@tiptap/extension-document";
import Image from "@tiptap/extension-image";
import Paragraph from "@tiptap/extension-paragraph";
import Text from "@tiptap/extension-text";
import { RangeInFileWithContents } from "core";
import { afterEach, describe, expect, test } from "vitest";
import { CodeFence } from "../extensions/CodeFence";
import { processEditorContent } from "./processEditorContent";
import {
  fileReferencesText,
  insertFileReferences,
  insertHighlightedCode,
  insertInlineImage,
  selectionCodeFenceNode,
} from "./selectionInserts";

const editors: Editor[] = [];

afterEach(() => {
  for (const editor of editors.splice(0)) {
    editor.destroy();
  }
});

function createEditor() {
  const editor = new Editor({
    extensions: [
      Document,
      Paragraph,
      Text,
      CodeFence,
      Image.configure({
        inline: true,
        HTMLAttributes: { class: "agent-inline-image" },
      }),
    ],
    content: "",
  });
  editors.push(editor);
  return editor;
}

const selectedRange: RangeInFileWithContents = {
  filepath: "file:///workspace/src/demo.ts",
  contents: "const x = 1;\nconsole.log(x);",
  range: {
    start: { line: 9, character: 0 },
    end: { line: 10, character: 0 },
  },
};

describe("composer body insertions", () => {
  test("a highlighted selection becomes an editable code fence in the body", () => {
    const editor = createEditor();
    expect(
      insertHighlightedCode(editor, selectedRange, ["file:///workspace"]),
    ).toBe(true);

    const json = editor.getJSON();
    const fence = json.content?.find((node) => node.type === CodeFence.name);
    expect(fence).toBeDefined();
    expect(fence?.attrs?.language).toBe("ts");
    expect(fence?.attrs?.pathLabel).toBe("src/demo.ts");
    expect(fence?.attrs?.startLine).toBe(9);
    expect(fence?.attrs?.endLine).toBe(10);
    expect(fence?.content?.[0]?.text).toBe(selectedRange.contents);

    // The inserted content is normal editable text, not an atom chip.
    let textPos: number | undefined;
    editor.state.doc.descendants((node, pos) => {
      if (node.isText && node.text?.includes("const x = 1;")) {
        textPos = pos;
        return false;
      }
      return true;
    });
    expect(textPos).toBeTypeOf("number");
    editor.view.dispatch(
      editor.state.tr.insertText("// edited in place\n", textPos!),
    );
    expect(editor.getText()).toContain("// edited in place\nconst x = 1;");

    const result = processEditorContent(editor.getJSON());
    expect(result.parts).toEqual([
      {
        type: "text",
        text: "\n```ts src/demo.ts (10-11)\n// edited in place\nconst x = 1;\nconsole.log(x);\n```\n",
      },
    ]);
  });

  test("the same selection is not inserted twice", () => {
    const editor = createEditor();
    expect(
      insertHighlightedCode(editor, selectedRange, ["file:///workspace"]),
    ).toBe(true);
    expect(
      insertHighlightedCode(editor, selectedRange, ["file:///workspace"]),
    ).toBe(false);
    const fences = editor
      .getJSON()
      .content?.filter((node) => node.type === CodeFence.name);
    expect(fences?.length).toBe(1);
  });

  test("selectionCodeFenceNode keeps metadata and text content", () => {
    const node = selectionCodeFenceNode(selectedRange, ["file:///workspace"]);
    expect(node.type).toBe(CodeFence.name);
    expect(node.attrs?.filePath).toBe("file:///workspace/src/demo.ts");
    expect(node.content?.[0]?.text).toBe(selectedRange.contents);
  });

  test("file references insert as editable body text", () => {
    const editor = createEditor();
    const items = [
      { type: "file" as const, fullPath: "/repo/a.ts", name: "a.ts" },
      { type: "folder" as const, fullPath: "/repo/src", name: "src" },
    ];
    expect(fileReferencesText(items)).toBe("@/repo/a.ts @/repo/src");
    insertFileReferences(editor, items);
    expect(editor.getText()).toBe("@/repo/a.ts @/repo/src ");
    expect(editor.getJSON().content?.[0]?.type).toBe("paragraph");
  });

  test("pasted/picked images insert inline in the body, not as a chip", () => {
    const editor = createEditor();
    insertInlineImage(editor, "data:image/png;base64,AAAA");
    const json = editor.getJSON();
    const paragraph = json.content?.[0];
    expect(paragraph?.type).toBe("paragraph");
    expect(
      paragraph?.content?.some(
        (node) =>
          node.type === "image" &&
          node.attrs?.src === "data:image/png;base64,AAAA",
      ),
    ).toBe(true);
    const parts = processEditorContent(json).parts;
    expect(parts).toEqual([
      { type: "imageUrl", imageUrl: { url: "data:image/png;base64,AAAA" } },
    ]);
  });
});

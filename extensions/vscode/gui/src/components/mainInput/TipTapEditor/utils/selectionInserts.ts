import { Editor, JSONContent } from "@tiptap/core";
import { AddToChatPayload, RangeInFileWithContents } from "core";
import { getUriDescription } from "core/util/uri";
import { CodeFence } from "../extensions";

/**
 * Builds the editable code-fence node for a highlighted selection. The node
 * text stays ordinary editable text in the composer body; the surrounding
 * path/language metadata is derived from the source range.
 */
export function selectionCodeFenceNode(
  rif: RangeInFileWithContents,
  workspacePaths: string[] = window.workspacePaths ?? [],
): JSONContent {
  const { extension, relativePathOrBasename } = getUriDescription(
    rif.filepath,
    workspacePaths,
  );
  return {
    type: CodeFence.name,
    attrs: {
      language: extension,
      filePath: rif.filepath,
      pathLabel: relativePathOrBasename,
      startLine: rif.range.start.line,
      endLine: rif.range.end.line,
    },
    content: rif.contents.length ? [{ type: "text", text: rif.contents }] : [],
  };
}

export function hasSelectionCodeFence(
  editor: Editor,
  rif: RangeInFileWithContents,
): boolean {
  let found = false;
  editor.state.doc.descendants((node) => {
    if (
      node.type.name === CodeFence.name &&
      node.attrs.filePath === rif.filepath &&
      node.attrs.startLine === rif.range.start.line &&
      node.attrs.endLine === rif.range.end.line
    ) {
      found = true;
      return false;
    }
    return true;
  });
  return found;
}

export function insertHighlightedCode(
  editor: Editor,
  rif: RangeInFileWithContents,
  workspacePaths: string[] = window.workspacePaths ?? [],
): boolean {
  if (hasSelectionCodeFence(editor, rif)) {
    return false;
  }
  editor
    .chain()
    .focus()
    .insertContent([
      selectionCodeFenceNode(rif, workspacePaths),
      { type: "paragraph" },
    ])
    .run();
  return true;
}

export function fileReferencesText(data: AddToChatPayload["data"]): string {
  return data.map((item) => `@${item.fullPath}`).join(" ");
}

export function insertFileReferences(
  editor: Editor,
  data: AddToChatPayload["data"],
): void {
  const text = fileReferencesText(data);
  if (!text) {
    return;
  }
  editor
    .chain()
    .focus()
    .insertContent([{ type: "text", text: `${text} ` }])
    .run();
}

/**
 * Inserts a pasted/picked image as an inline image node in the composer body
 * (never as a top attachment chip).
 */
export function insertInlineImage(
  editor: Editor,
  dataUrl: string,
  pos?: number,
): void {
  const node = editor.schema.nodes.image.create({ src: dataUrl });
  const at = pos ?? editor.state.selection.from;
  editor.view.dispatch(editor.state.tr.insert(at, node));
}

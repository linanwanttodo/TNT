import { mergeAttributes, Node } from "@tiptap/core";

export interface CodeFenceAttributes {
  language: string;
  filePath: string;
  pathLabel: string;
  startLine: number;
  endLine: number;
}

export function codeFenceHeader(attrs: Partial<CodeFenceAttributes>): string {
  const language = attrs.language ?? "";
  const pathLabel = attrs.pathLabel ?? "";
  const startLine = attrs.startLine ?? 0;
  const endLine = attrs.endLine ?? 0;
  if (!pathLabel) {
    return language;
  }
  const range = `(${startLine + 1}-${endLine + 1})`;
  return language
    ? `${language} ${pathLabel} ${range}`
    : `${pathLabel} ${range}`;
}

/**
 * Editable code block inserted into the composer body for a highlighted
 * selection. Unlike the atom code-block chip, its text is ordinary editable
 * ProseMirror content; processEditorContent turns it back into a fenced code
 * block message part on send.
 */
export const CodeFence = Node.create({
  name: "codeFence",

  group: "block",

  content: "text*",

  marks: "",

  code: true,

  defining: true,

  selectable: true,

  addAttributes() {
    return {
      language: {
        default: "",
        parseHTML: (element) => element.getAttribute("data-language") ?? "",
      },
      filePath: {
        default: "",
        parseHTML: (element) => element.getAttribute("data-file-path") ?? "",
      },
      pathLabel: {
        default: "",
        parseHTML: (element) => element.getAttribute("data-path-label") ?? "",
      },
      startLine: {
        default: 0,
        parseHTML: (element) =>
          Number.parseInt(element.getAttribute("data-start-line") ?? "0", 10),
      },
      endLine: {
        default: 0,
        parseHTML: (element) =>
          Number.parseInt(element.getAttribute("data-end-line") ?? "0", 10),
      },
    };
  },

  parseHTML() {
    return [{ tag: "pre[data-code-fence]" }];
  },

  renderHTML({ node, HTMLAttributes }) {
    const attrs = node.attrs as CodeFenceAttributes;
    return [
      "pre",
      mergeAttributes(
        {
          "data-code-fence": "",
          "data-header": codeFenceHeader(attrs),
          class: "agent-code-fence",
        },
        HTMLAttributes,
      ),
      ["code", {}, 0],
    ];
  },

  addKeyboardShortcuts() {
    return {
      Enter: () => {
        if (!this.editor.isActive(this.name)) {
          return false;
        }
        return this.editor.commands.newlineInCode();
      },
    };
  },
});

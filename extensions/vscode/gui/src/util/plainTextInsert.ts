/**
 * Build TipTap/ProseMirror JSON nodes for plain text.
 *
 * `insertContent(string)` parses the string as HTML, so model output
 * containing `<tag>`-like text would be turned into formatting or
 * dropped. Passing JSON text nodes inserts the characters verbatim.
 * Newlines become paragraph breaks (the composer schema has no
 * hard-break node).
 */
export type PlainTextNode =
  | { type: "text"; text: string }
  | { type: "paragraph"; content?: { type: "text"; text: string }[] };

export function plainTextNodes(text: string): PlainTextNode[] {
  if (!text) {
    return [];
  }
  const lines = text.split("\n");
  const nodes: PlainTextNode[] = [];
  lines.forEach((line, index) => {
    if (index === 0) {
      if (line) {
        nodes.push({ type: "text", text: line });
      }
    } else {
      nodes.push(
        line
          ? { type: "paragraph", content: [{ type: "text", text: line }] }
          : { type: "paragraph" },
      );
    }
  });
  return nodes;
}

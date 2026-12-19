/**
 * Prompt-optimize document handling.
 *
 * The optimizer rewrites plain text, but the composer document is not
 * plain text: it carries @mentions, images and other atom nodes that a
 * `setContent(streamedText)` replacement silently destroyed. So the
 * draft is flattened to text with a placeholder token standing in for
 * each non-text node, and the optimized text is rebuilt into a document
 * with the original nodes re-inserted at their placeholders. A node
 * whose placeholder the model dropped is appended at the end rather
 * than lost; a duplicated placeholder keeps only its first placement.
 */

export interface ComposerDocNode {
  type: string;
  text?: string;
  attrs?: Record<string, unknown>;
  content?: ComposerDocNode[];
  [key: string]: unknown;
}

interface PreservedNode {
  node: ComposerDocNode;
  /** Direct child of the doc (e.g. a code block) vs inline in a paragraph. */
  block: boolean;
}

export interface FlattenedDraft {
  /** Text to send to the optimizer, placeholders included. */
  text: string;
  preserved: PreservedNode[];
  /**
   * Per-draft random tag inside every placeholder (`⟦<nonce>:<index>⟧`).
   * A bare `⟦0⟧` placeholder collided with the same literal typed by the
   * user: on rebuild the literal was consumed as a placeholder (node
   * misplaced, literal text lost). The nonce is chosen to not occur in
   * the draft's own text, so only placeholders we emitted can match.
   */
  placeholderNonce: string;
}

function collectText(node: ComposerDocNode, out: string[]): void {
  if (node.text) {
    out.push(node.text);
  }
  node.content?.forEach((child) => collectText(child, out));
}

function pickNonce(doc: ComposerDocNode): string {
  const texts: string[] = [];
  collectText(doc, texts);
  const haystack = texts.join("\n");
  for (;;) {
    const nonce = Math.random().toString(36).slice(2, 10).padEnd(8, "0");
    if (!haystack.includes(`⟦${nonce}:`)) {
      return nonce;
    }
  }
}

export function flattenDraft(doc: ComposerDocNode): FlattenedDraft {
  const preserved: PreservedNode[] = [];
  const placeholderNonce = pickNonce(doc);
  const placeholderFor = (node: ComposerDocNode, block: boolean): string => {
    const index = preserved.length;
    preserved.push({ node, block });
    return `⟦${placeholderNonce}:${index}⟧`;
  };

  const inlineText = (node: ComposerDocNode): string => {
    if (node.type === "text") {
      return node.text ?? "";
    }
    if (node.content && node.content.length > 0) {
      return node.content.map(inlineText).join("");
    }
    // Mention, image, hard break, ...: an atom the text rewrite must
    // carry through untouched.
    return placeholderFor(node, false);
  };

  const blocks = (doc.content ?? []).map((child) => {
    if (child.type === "paragraph") {
      return (child.content ?? []).map(inlineText).join("");
    }
    if (child.type === "text") {
      return child.text ?? "";
    }
    return placeholderFor(child, true);
  });

  return { text: blocks.join("\n"), preserved, placeholderNonce };
}

/**
 * Rebuild a composer document from optimized text, re-inserting the
 * preserved nodes. Returns a TipTap/ProseMirror JSON doc suitable for
 * `editor.commands.setContent`. Only placeholders carrying this draft's
 * nonce are substituted; lookalike literals (e.g. a user-typed `⟦0⟧`)
 * pass through as plain text.
 */
export function rebuildDraft(
  optimized: string,
  flattened: Pick<FlattenedDraft, "preserved" | "placeholderNonce">,
): ComposerDocNode {
  const { preserved, placeholderNonce } = flattened;
  // Nonce is [0-9a-z] by construction, safe to interpolate.
  const placeholderRe = new RegExp(`⟦${placeholderNonce}:(\\d+)⟧`, "g");
  const placed = new Set<number>();
  const blocks: ComposerDocNode[] = [];
  let paragraph: ComposerDocNode[] = [];

  const flushParagraph = () => {
    blocks.push(
      paragraph.length > 0
        ? { type: "paragraph", content: paragraph }
        : { type: "paragraph" },
    );
    paragraph = [];
  };
  const pushText = (text: string) => {
    const lines = text.split("\n");
    lines.forEach((line, index) => {
      if (index > 0) {
        flushParagraph();
      }
      if (line) {
        paragraph.push({ type: "text", text: line });
      }
    });
  };
  const pushPreserved = (index: number) => {
    const entry = preserved[index];
    if (!entry || placed.has(index)) {
      return;
    }
    placed.add(index);
    if (entry.block) {
      if (paragraph.length > 0) {
        flushParagraph();
      }
      blocks.push(entry.node);
    } else {
      paragraph.push(entry.node);
    }
  };

  let lastIndex = 0;
  for (const match of optimized.matchAll(placeholderRe)) {
    pushText(optimized.slice(lastIndex, match.index));
    pushPreserved(Number(match[1]));
    lastIndex = match.index + match[0].length;
  }
  pushText(optimized.slice(lastIndex));

  // Anything the model dropped goes back at the end: moved, never lost.
  preserved.forEach((_, index) => {
    if (!placed.has(index)) {
      if (paragraph.length > 0 && !preserved[index].block) {
        paragraph.push({ type: "text", text: " " });
      }
      pushPreserved(index);
    }
  });

  if (paragraph.length > 0 || blocks.length === 0) {
    flushParagraph();
  }
  return { type: "doc", content: blocks };
}


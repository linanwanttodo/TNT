/**
 * Text helpers for the HTML session export.
 *
 * Everything the export carries comes from a transcript, so every string is
 * untrusted: assistant text can hold markup, shell output holds escape
 * sequences, and a preview has to be cut on terminal cells rather than code
 * points or a CJK title overflows the column it was sized for.
 */

import stringWidth from "string-width";

const HTML_ESCAPES: Record<string, string> = {
  "&": "&amp;",
  "<": "&lt;",
  ">": "&gt;",
  '"': "&quot;",
  "'": "&#39;",
};

/** Escapes the five characters that would otherwise open markup. */
export function escapeHtml(text: string): string {
  return text.replace(/[&<>"']/g, (character) => HTML_ESCAPES[character]);
}

/** Columns the text takes on a terminal, counting a CJK character as two. */
export function displayWidth(text: string): number {
  return stringWidth(text);
}

/**
 * Cuts text to `columns` terminal cells, marking the cut with `...`.
 *
 * A preview cut by code points overflows its column as soon as the text is
 * CJK, so the budget is counted in cells.
 */
export function truncateToWidth(text: string, columns: number): string {
  if (columns <= 0) {
    return "";
  }
  if (displayWidth(text) <= columns) {
    return text;
  }
  const marker = columns > 3 ? "..." : "";
  const budget = columns - marker.length;
  let used = 0;
  let cut = "";
  for (const character of text) {
    const width = stringWidth(character);
    if (used + width > budget) {
      break;
    }
    cut += character;
    used += width;
  }
  return `${cut}${marker}`;
}

/** Splits on any newline convention, dropping one trailing empty line. */
export function splitLines(text: string): string[] {
  const lines = text.split(/\r\n|\r|\n/);
  if (lines.length > 1 && lines[lines.length - 1] === "") {
    lines.pop();
  }
  return lines;
}

/** One line of text, with runs of whitespace collapsed the way a picker does. */
export function singleLine(text: string): string {
  return text.replace(/\s+/gu, " ").trim();
}

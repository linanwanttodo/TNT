/**
 * Finds the math in prose and renders it.
 *
 * Every span the parser cannot render completely is copied back with its
 * dollars, and code - fenced blocks, inline spans, escaped dollars - is never
 * examined. The scan is one left-to-right pass, so a long narration costs one
 * pass over its bytes and nothing more.
 */

import { renderLatex } from "./latex.js";

interface MathSpan {
  value: string;
  end: number;
}

/**
 * An inline span is worth converting only when it carries a LaTeX construct or
 * a math operator. Plain `$5`, `$HOME` and `$x$` are far more often prose or
 * shell than math, so they keep their dollars. Display `$$...$$` is
 * unambiguous and always converts.
 */
function isInlineMathCandidate(content: string): boolean {
  if (content.includes("`")) return false;
  if (!/[\\^_{}=+\-*/<>|()[\]]/.test(content)) return false;
  if (/^[\d\s.,+\-*/=<>|()]+$/.test(content)) return false;
  return true;
}

interface Fence {
  run: number;
  start: number;
}

/** A fence at the backtick index `index`, if that index opens a code line. */
function fenceAt(text: string, index: number): Fence | undefined {
  let start = index;
  let indentation = 0;
  while (start > 0 && text[start - 1] === " " && indentation < 4) {
    start -= 1;
    indentation += 1;
  }
  if (indentation > 3) {
    return undefined;
  }
  if (start !== 0 && text[start - 1] !== "\n") {
    return undefined;
  }
  let run = 0;
  while (text[index + run] === "`") {
    run += 1;
  }
  return run >= 3 ? { run, start } : undefined;
}

/** Copies an opening fence, its body and its closing fence, or to end of text. */
function skipFencedCode(text: string, start: number): number {
  const opening = fenceAt(text, start);
  if (opening === undefined) {
    return start + 1;
  }
  const openingEnd = text.indexOf("\n", start);
  if (openingEnd < 0) {
    return text.length;
  }
  let position = openingEnd + 1;
  while (position < text.length) {
    let line = position;
    while (line < text.length && text[line] === " ") {
      line += 1;
    }
    const closing = text[line] === "`" ? fenceAt(text, line) : undefined;
    if (closing !== undefined && closing.run >= opening.run) {
      const lineEnd = text.indexOf("\n", position);
      const rest = text.slice(
        closing.start + closing.run,
        lineEnd < 0 ? text.length : lineEnd,
      );
      if (/^[ \t]*$/.test(rest)) {
        return lineEnd < 0 ? text.length : lineEnd + 1;
      }
    }
    const lineEnd = text.indexOf("\n", position);
    if (lineEnd < 0) {
      return text.length;
    }
    position = lineEnd + 1;
  }
  return text.length;
}

/**
 * Copies a backtick run and, when it has a matching closing run on the same
 * line, the span between them. An unmatched run is ordinary text.
 */
function skipInlineCode(text: string, start: number): number {
  let run = 0;
  while (text[start + run] === "`") {
    run += 1;
  }
  let position = start + run;
  while (position < text.length) {
    const character = text[position];
    if (character === "\n") {
      return start + run;
    }
    if (character === "`") {
      let closing = 0;
      while (text[position + closing] === "`") {
        closing += 1;
      }
      if (closing === run) {
        return position + closing;
      }
      position += closing;
      continue;
    }
    position += 1;
  }
  return start + run;
}

function renderMathSpan(text: string, start: number): MathSpan | undefined {
  const display = text[start + 1] === "$";
  const openLength = display ? 2 : 1;
  const contentStart = start + openLength;
  if (contentStart >= text.length) {
    return undefined;
  }
  if (!display && /[\s$]/.test(text[contentStart] ?? "")) {
    return undefined;
  }

  let end: number;
  if (display) {
    const closing = text.indexOf("$$", contentStart);
    if (closing < 0) {
      return undefined;
    }
    end = closing;
  } else {
    let position = contentStart;
    while (
      position < text.length &&
      text[position] !== "$" &&
      text[position] !== "\n"
    ) {
      position += 1;
    }
    if (position >= text.length || text[position] !== "$") {
      return undefined;
    }
    end = position;
  }

  if (end === contentStart) {
    return undefined;
  }
  if (!display && /\s/.test(text[end - 1] ?? "")) {
    return undefined;
  }

  const content = text.slice(contentStart, end);
  if (!display && !isInlineMathCandidate(content)) {
    return undefined;
  }
  const value = renderLatex(content);
  if (value === undefined) {
    return undefined;
  }
  return { value, end: end + openLength };
}

/**
 * Renders the math spans of a prose string and leaves everything else as it
 * was: fenced code, inline code, escaped dollars, currency amounts and any
 * expression outside the subset are copied byte for byte.
 */
export function renderLatexInText(text: string): string {
  if (!text.includes("$")) {
    return text;
  }

  let output = "";
  let index = 0;
  while (index < text.length) {
    const character = text[index] ?? "";
    if (character === "`" && fenceAt(text, index) !== undefined) {
      const end = skipFencedCode(text, index);
      output += text.slice(index, end);
      index = end;
      continue;
    }
    if (character === "`") {
      const end = skipInlineCode(text, index);
      output += text.slice(index, end);
      index = end;
      continue;
    }
    if (character === "\\" && text[index + 1] === "$") {
      output += "\\$";
      index += 2;
      continue;
    }
    if (character === "$") {
      const span = renderMathSpan(text, index);
      if (span !== undefined) {
        output += span.value;
        index = span.end;
        continue;
      }
    }
    output += character;
    index += 1;
  }
  return output;
}

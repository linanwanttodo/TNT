import { LATIN1_FALLBACK, type FontDecoder } from "./pdfFonts.js";
import { PDF_DELIMITERS, PDF_WHITESPACE, ValueParser } from "./pdfValue.js";

type ContentToken =
  | { kind: "string"; value: Buffer }
  | { kind: "name"; value: string }
  | { kind: "number"; value: number }
  | { kind: "array"; value: ContentToken[] }
  | { kind: "operator"; value: string }
  | { kind: "other" };

interface TokenResult {
  token: ContentToken;
  pos: number;
}

function skipContentWhitespace(text: string, start: number): number {
  let pos = start;
  while (pos < text.length) {
    const code = text.charCodeAt(pos);
    if (PDF_WHITESPACE.has(code)) {
      pos++;
      continue;
    }
    if (code === 0x25) {
      while (
        pos < text.length &&
        text.charCodeAt(pos) !== 0x0a &&
        text.charCodeAt(pos) !== 0x0d
      ) {
        pos++;
      }
      continue;
    }
    break;
  }
  return pos;
}

function readDictToken(text: string, start: number): TokenResult {
  let pos = start + 2;
  let depth = 1;
  while (pos < text.length && depth > 0) {
    if (text.startsWith("<<", pos)) {
      depth++;
      pos += 2;
    } else if (text.startsWith(">>", pos)) {
      depth--;
      pos += 2;
    } else if (text[pos] === "(") {
      const parser = new ValueParser(text, pos);
      parser.parseLiteralString();
      pos = parser.pos;
    } else {
      pos++;
    }
  }
  return { token: { kind: "other" }, pos };
}

function readArrayToken(text: string, start: number): TokenResult {
  let pos = start + 1;
  const items: ContentToken[] = [];
  for (;;) {
    pos = skipContentWhitespace(text, pos);
    if (pos >= text.length) break;
    if (text[pos] === "]") {
      pos++;
      break;
    }
    const item = readContentToken(text, pos);
    items.push(item.token);
    pos = item.pos;
  }
  return { token: { kind: "array", value: items }, pos };
}

function readContentToken(text: string, start: number): TokenResult {
  const pos = skipContentWhitespace(text, start);
  if (pos >= text.length) return { token: { kind: "other" }, pos };
  const ch = text[pos];
  if (ch === "(") {
    const parser = new ValueParser(text, pos);
    return {
      token: { kind: "string", value: parser.parseLiteralString() },
      pos: parser.pos,
    };
  }
  if (ch === "<") {
    if (text[pos + 1] === "<") return readDictToken(text, pos);
    const parser = new ValueParser(text, pos);
    return {
      token: { kind: "string", value: parser.parseHexString() },
      pos: parser.pos,
    };
  }
  if (ch === "[") return readArrayToken(text, pos);
  if (ch === "/") {
    let end = pos + 1;
    while (
      end < text.length &&
      !PDF_WHITESPACE.has(text.charCodeAt(end)) &&
      !PDF_DELIMITERS.has(text.charCodeAt(end))
    ) {
      end++;
    }
    return {
      token: { kind: "name", value: text.slice(pos + 1, end) },
      pos: end,
    };
  }
  if (PDF_DELIMITERS.has(ch.charCodeAt(0))) {
    return { token: { kind: "other" }, pos: pos + 1 };
  }
  return readContentWord(text, pos);
}

function readContentWord(text: string, start: number): TokenResult {
  let pos = start;
  while (
    pos < text.length &&
    !PDF_WHITESPACE.has(text.charCodeAt(pos)) &&
    !PDF_DELIMITERS.has(text.charCodeAt(pos))
  ) {
    pos++;
  }
  const word = text.slice(start, pos);
  if (!word) return { token: { kind: "other" }, pos: pos + 1 };
  if (/^[+-]?(?:\d+\.?\d*|\.\d+)$/.test(word)) {
    return { token: { kind: "number", value: Number(word) }, pos };
  }
  return { token: { kind: "operator", value: word }, pos };
}

function tokenizeContent(text: string): ContentToken[] {
  const tokens: ContentToken[] = [];
  let pos = 0;
  while (pos < text.length) {
    const next = readContentToken(text, pos);
    tokens.push(next.token);
    pos = next.pos;
  }
  return tokens;
}

interface TextState {
  out: string;
  pending: "" | " " | "\n";
  font: FontDecoder;
  fontSize: number;
  lastX?: number;
  lastY?: number;
}

function emitText(state: TextState, value: string): void {
  if (!value) return;
  if (state.pending === "\n") {
    if (state.out.length > 0 && !state.out.endsWith("\n")) state.out += "\n";
  } else if (
    state.pending === " " &&
    state.out.length > 0 &&
    !state.out.endsWith(" ") &&
    !state.out.endsWith("\n")
  ) {
    state.out += " ";
  }
  state.pending = "";
  state.out += value;
}

function showBytes(state: TextState, bytes: Buffer): void {
  emitText(state, state.font.decode(bytes));
}

function handleFont(
  state: TextState,
  stack: ContentToken[],
  fonts: Map<string, FontDecoder>,
): void {
  const nameToken = stack[stack.length - 2];
  const sizeToken = stack[stack.length - 1];
  if (sizeToken?.kind === "number") state.fontSize = Math.abs(sizeToken.value);
  if (nameToken?.kind === "name") {
    const font = fonts.get(nameToken.value);
    if (font) state.font = font;
  }
}

function handleTJ(state: TextState, stack: ContentToken[]): void {
  const operand = stack[stack.length - 1];
  if (operand?.kind !== "array") return;
  for (const item of operand.value) {
    if (item.kind === "string") showBytes(state, item.value);
    else if (item.kind === "number" && item.value <= -120) {
      if (state.pending === "") state.pending = " ";
    }
  }
}

function handleMove(
  position: "td" | "tm",
  state: TextState,
  stack: ContentToken[],
): void {
  if (position === "td") {
    const tx = stack[stack.length - 2];
    const ty = stack[stack.length - 1];
    if (tx?.kind !== "number" || ty?.kind !== "number") return;
    if (Math.abs(ty.value) > 0.01) state.pending = "\n";
    else if (tx.value > state.fontSize * 0.6 && state.pending === "") {
      state.pending = " ";
    }
    return;
  }
  const f = stack[stack.length - 1];
  const e = stack[stack.length - 2];
  if (f?.kind === "number") {
    if (state.lastY !== undefined && Math.abs(f.value - state.lastY) > 0.01) {
      state.pending = "\n";
    } else if (
      e?.kind === "number" &&
      state.lastX !== undefined &&
      e.value - state.lastX > state.fontSize * 0.6 &&
      state.pending === ""
    ) {
      state.pending = " ";
    }
    state.lastY = f.value;
  }
  if (e?.kind === "number") state.lastX = e.value;
}

function dispatchOperator(
  state: TextState,
  operator: string,
  stack: ContentToken[],
  fonts: Map<string, FontDecoder>,
): void {
  if (operator === "Tf") {
    handleFont(state, stack, fonts);
  } else if (operator === "Tj") {
    const operand = stack[stack.length - 1];
    if (operand?.kind === "string") showBytes(state, operand.value);
  } else if (operator === "'" || operator === '"') {
    state.pending = "\n";
    const operand = stack[stack.length - 1];
    if (operand?.kind === "string") showBytes(state, operand.value);
  } else if (operator === "TJ") {
    handleTJ(state, stack);
  } else if (operator === "Td" || operator === "TD") {
    handleMove("td", state, stack);
  } else if (operator === "Tm") {
    handleMove("tm", state, stack);
  } else if (operator === "T*") {
    state.pending = "\n";
  }
}

function cleanExtractedText(out: string): string {
  return out
    .replace(/\r\n?/g, "\n")
    .split("\n")
    .map((line) => line.replace(/[ \t]+/g, " ").trim())
    .join("\n")
    .replace(
      /([\u2e80-\u9fff\uf900-\ufaff\uff00-\uffef]) (?=[\u2e80-\u9fff\uf900-\ufaff\uff00-\uffef])/g,
      "$1",
    )
    .replace(/\n{3,}/g, "\n\n")
    .trim();
}

export function extractStreamText(
  content: Buffer,
  fonts: Map<string, FontDecoder>,
): string {
  const text = content.toString("latin1");
  const state: TextState = {
    out: "",
    pending: "",
    font: LATIN1_FALLBACK,
    fontSize: 12,
  };
  const stack: ContentToken[] = [];
  for (const token of tokenizeContent(text)) {
    if (token.kind !== "operator") {
      stack.push(token);
      continue;
    }
    if (
      token.value === "true" ||
      token.value === "false" ||
      token.value === "null"
    ) {
      stack.push({ kind: "other" });
      continue;
    }
    dispatchOperator(state, token.value, stack, fonts);
    stack.length = 0;
  }
  return cleanExtractedText(state.out);
}

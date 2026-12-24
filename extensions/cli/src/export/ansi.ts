/**
 * Terminal escape sequences to HTML, for the parts of a session that were
 * written for a terminal: tool output, diffs and logs.
 *
 * The conversion keeps what a reader needs (colour, bold, dim, italic,
 * underline, reverse video, OSC 8 links) and drops everything else, because an
 * exported page is read outside a terminal and an unhandled cursor movement or
 * window-title sequence would otherwise arrive as mojibake.
 */

import ansiRegex from "ansi-regex";

import { escapeHtml } from "./text.js";

/** The sixteen system colours, as a dark terminal renders them. */
export const ANSI_COLORS = [
  "#000000",
  "#cd3131",
  "#0dbc79",
  "#e5e510",
  "#2472c8",
  "#bc3fbc",
  "#11a8cd",
  "#e5e5e5",
  "#666666",
  "#f14c4c",
  "#23d18b",
  "#f5f543",
  "#3b8eea",
  "#d670d6",
  "#29b8db",
  "#ffffff",
];

interface AnsiStyle {
  fg: string | null;
  bg: string | null;
  bold: boolean;
  dim: boolean;
  italic: boolean;
  underline: boolean;
  inverse: boolean;
}

interface EscapeRead {
  consumed: number;
  /** `undefined` keeps the current link, `null` closes it. */
  link?: string | null;
}

const ESCAPE = "\u001b";
const BELL = "\u0007";

/** `38;5;202` and `38;2;10;20;30` both resolve to a CSS colour. */
export function color256ToHex(index: number): string {
  if (index < 0) {
    return ANSI_COLORS[0];
  }
  if (index < 16) {
    return ANSI_COLORS[index];
  }
  if (index < 232) {
    const cube = index - 16;
    const component = (value: number) => (value === 0 ? 0 : 55 + value * 40);
    const toHex = (value: number) =>
      component(value).toString(16).padStart(2, "0");
    return `#${toHex(Math.floor(cube / 36))}${toHex(
      Math.floor((cube % 36) / 6),
    )}${toHex(cube % 6)}`;
  }
  if (index > 255) {
    return ANSI_COLORS[15];
  }
  const gray = 8 + (index - 232) * 10;
  const hex = gray.toString(16).padStart(2, "0");
  return `#${hex}${hex}${hex}`;
}

function createStyle(): AnsiStyle {
  return {
    fg: null,
    bg: null,
    bold: false,
    dim: false,
    italic: false,
    underline: false,
    inverse: false,
  };
}

function resetStyle(style: AnsiStyle): void {
  style.fg = null;
  style.bg = null;
  style.bold = false;
  style.dim = false;
  style.italic = false;
  style.underline = false;
  style.inverse = false;
}

function readExtendedColor(
  params: number[],
  index: number,
): { color: string | null; consumed: number } {
  const mode = params[index + 1];
  if (mode === 5 && params.length > index + 2) {
    return { color: color256ToHex(params[index + 2]), consumed: 2 };
  }
  if (mode === 2 && params.length > index + 4) {
    const [r, g, b] = [params[index + 2], params[index + 3], params[index + 4]];
    const clamp = (value: number) =>
      Math.min(255, Math.max(0, Number.isFinite(value) ? value : 0));
    return {
      color: `rgb(${clamp(r)},${clamp(g)},${clamp(b)})`,
      consumed: 4,
    };
  }
  return { color: null, consumed: 0 };
}

function applySgr(params: string, style: AnsiStyle): void {
  const codes =
    params === ""
      ? [0]
      : params.split(";").map((part) => {
          const value = Number.parseInt(part, 10);
          return Number.isFinite(value) ? value : 0;
        });
  let index = 0;
  while (index < codes.length) {
    const code = codes[index];
    if (code === 0) {
      resetStyle(style);
    } else if (code === 1) {
      style.bold = true;
    } else if (code === 2) {
      style.dim = true;
    } else if (code === 3) {
      style.italic = true;
    } else if (code === 4) {
      style.underline = true;
    } else if (code === 7) {
      style.inverse = true;
    } else if (code === 21 || code === 22) {
      style.bold = false;
      style.dim = false;
    } else if (code === 23) {
      style.italic = false;
    } else if (code === 24) {
      style.underline = false;
    } else if (code === 27) {
      style.inverse = false;
    } else if (code >= 30 && code <= 37) {
      style.fg = ANSI_COLORS[code - 30];
    } else if (code === 38) {
      const read = readExtendedColor(codes, index);
      style.fg = read.color;
      index += read.consumed;
    } else if (code === 39) {
      style.fg = null;
    } else if (code >= 40 && code <= 47) {
      style.bg = ANSI_COLORS[code - 40];
    } else if (code === 48) {
      const read = readExtendedColor(codes, index);
      style.bg = read.color;
      index += read.consumed;
    } else if (code === 49) {
      style.bg = null;
    } else if (code >= 90 && code <= 97) {
      style.fg = ANSI_COLORS[code - 90 + 8];
    } else if (code >= 100 && code <= 107) {
      style.bg = ANSI_COLORS[code - 100 + 8];
    }
    index += 1;
  }
}

function styleDeclaration(style: AnsiStyle): string {
  const declarations: string[] = [];
  const fg = style.inverse ? (style.bg ?? "var(--surface)") : style.fg;
  const bg = style.inverse ? (style.fg ?? "var(--text)") : style.bg;
  if (fg) {
    declarations.push(`color:${fg}`);
  }
  if (bg) {
    declarations.push(`background-color:${bg}`);
  }
  if (style.bold) {
    declarations.push("font-weight:600");
  }
  if (style.dim) {
    declarations.push("opacity:0.65");
  }
  if (style.italic) {
    declarations.push("font-style:italic");
  }
  if (style.underline) {
    declarations.push("text-decoration:underline");
  }
  return declarations.join(";");
}

/** Only these schemes are kept; a `javascript:` link in output is dropped. */
function safeLink(url: string): string | null {
  return /^(https?:\/\/|mailto:)/i.test(url) ? url : null;
}

function readOsc(text: string, start: number): EscapeRead {
  let index = start + 2;
  let body = "";
  while (index < text.length) {
    const character = text.charAt(index);
    if (character === BELL) {
      return { consumed: index - start + 1, ...oscLink(body) };
    }
    if (character === ESCAPE && text.charAt(index + 1) === "\\") {
      return { consumed: index - start + 2, ...oscLink(body) };
    }
    body += character;
    index += 1;
  }
  return { consumed: text.length - start };
}

function oscLink(body: string): { link?: string | null } {
  if (!body.startsWith("8;")) {
    return {};
  }
  const rest = body.slice(2);
  const separator = rest.indexOf(";");
  const url = separator >= 0 ? rest.slice(separator + 1) : "";
  return { link: url === "" ? null : safeLink(url) };
}

function readCsi(text: string, start: number, style: AnsiStyle): EscapeRead {
  let index = start + 2;
  let params = "";
  while (index < text.length) {
    const character = text.charAt(index);
    const code = text.charCodeAt(index);
    if (code >= 0x40 && code <= 0x7e) {
      if (character === "m") {
        applySgr(params, style);
      }
      return { consumed: index - start + 1 };
    }
    params += character;
    index += 1;
  }
  return { consumed: text.length - start };
}

function readEscape(text: string, start: number, style: AnsiStyle): EscapeRead {
  const next = text.charAt(start + 1);
  if (next === "[") {
    return readCsi(text, start, style);
  }
  if (next === "]") {
    return readOsc(text, start);
  }
  if (next === "") {
    return { consumed: 1 };
  }
  return { consumed: 2 };
}

/** Control characters that never carry text; a tab and a newline do. */
function isDroppedControl(code: number): boolean {
  return (code < 0x20 && code !== 0x09 && code !== 0x0a) || code === 0x7f;
}

function renderRun(raw: string, style: AnsiStyle, link: string | null): string {
  const escaped = escapeHtml(raw);
  const declaration = styleDeclaration(style);
  const inner = declaration
    ? `<span style="${declaration}">${escaped}</span>`
    : escaped;
  return link
    ? `<a href="${escapeHtml(link)}" rel="noreferrer noopener">${inner}</a>`
    : inner;
}

/** Removes every escape sequence, leaving the text a preview can show. */
export function stripAnsi(text: string): string {
  return text.replace(ansiRegex(), "");
}

/** Converts terminal escape sequences to inline-styled HTML. */
export function ansiToHtml(text: string): string {
  if (!text) {
    return "";
  }
  const style = createStyle();
  const chunks: string[] = [];
  let link: string | null = null;
  let runStart = 0;
  let index = 0;

  const flush = (end: number): void => {
    if (end > runStart) {
      chunks.push(renderRun(text.slice(runStart, end), style, link));
    }
  };

  while (index < text.length) {
    const code = text.charCodeAt(index);
    if (text.charAt(index) === ESCAPE) {
      flush(index);
      const read = readEscape(text, index, style);
      if (read.link !== undefined) {
        link = read.link;
      }
      index += read.consumed;
      runStart = index;
      continue;
    }
    if (isDroppedControl(code)) {
      flush(index);
      index += 1;
      runStart = index;
      continue;
    }
    index += 1;
  }
  flush(text.length);
  return chunks.join("");
}

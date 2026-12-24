/**
 * A small Markdown reader for the HTML export.
 *
 * The export has to render assistant text without a network request and without
 * pulling a parser into the bundle, so this covers the blocks a conversation
 * actually contains: fenced code, headings, lists, quotes, rules and paragraphs,
 * plus inline code, emphasis, strikethrough and http(s) links.
 *
 * Every input is escaped before any pattern runs, and the only HTML this module
 * emits is the markup it builds itself, so transcript text cannot inject an
 * element.
 */

import { stripAnsi } from "./ansi.js";
import { diffLineClass, looksLikeDiff } from "./diff.js";
import { escapeHtml, splitLines } from "./text.js";

/** Stands in for a rendered code span while emphasis and links run. */
const CODE_TOKEN = "\u0001";

const FENCE = /^\s{0,3}(`{3,}|~{3,})\s*([\w+.-]*)\s*$/;
const HEADING = /^\s{0,3}(#{1,6})\s+(.*?)\s*#*\s*$/;
const RULE = /^\s{0,3}([-*_])(?:\s*\1){2,}\s*$/;
const QUOTE = /^\s{0,3}>\s?/;
const BULLET = /^\s{0,3}[-*+]\s+/;
const ORDERED = /^\s{0,3}\d+[.)]\s+/;

/** The inline half of the reader, over one already-parsed block of text. */
export function renderInline(raw: string): string {
  const codes: string[] = [];
  const withoutControls = raw.replace(/[\u0000-\u0008]/g, "");
  const withTokens = withoutControls.replace(
    /`([^`\n]+)`/g,
    (_all, code: string) => {
      codes.push(`<code>${escapeHtml(code)}</code>`);
      return `${CODE_TOKEN}${codes.length - 1}${CODE_TOKEN}`;
    },
  );

  let text = escapeHtml(withTokens);
  text = text.replace(/\*\*([^*\n]+)\*\*/g, "<strong>$1</strong>");
  text = text.replace(/(^|[^*])\*([^*\n]+)\*/g, "$1<em>$2</em>");
  text = text.replace(/~~([^~\n]+)~~/g, "<del>$1</del>");
  text = text.replace(
    /\[([^\]\n]+)\]\((https?:\/\/[^\s)]+)\)/g,
    (_all, label: string, url: string) =>
      `<a href="${url}" rel="noreferrer noopener" target="_blank">${label}</a>`,
  );
  text = text.replace(
    new RegExp(`${CODE_TOKEN}(\\d+)${CODE_TOKEN}`, "g"),
    (_all, index: string) => codes[Number(index)] ?? "",
  );
  return text;
}

/** One diff, coloured line by line rather than as whole-text markup. */
export function renderDiffLines(code: string): string {
  return code
    .split("\n")
    .map((line) => {
      const lineClass = diffLineClass(line);
      const escaped = escapeHtml(stripAnsi(line));
      return lineClass
        ? `<span class="${lineClass}">${escaped}</span>`
        : escaped;
    })
    .join("\n");
}

function renderCodeBlock(code: string, language: string): string {
  const name = language.toLowerCase();
  const isDiff = name === "diff" || name === "patch" || looksLikeDiff(code);
  if (isDiff) {
    return `<pre class="code diff"><code>${renderDiffLines(code)}</code></pre>`;
  }
  const attribute = name ? ` class="language-${escapeHtml(name)}"` : "";
  return `<pre class="code"><code${attribute}>${escapeHtml(code)}</code></pre>`;
}

function startsBlock(line: string): boolean {
  return (
    FENCE.test(line) ||
    HEADING.test(line) ||
    RULE.test(line) ||
    QUOTE.test(line) ||
    BULLET.test(line) ||
    ORDERED.test(line)
  );
}

function readFence(
  lines: string[],
  start: number,
  marker: string,
  language: string,
): [string, number] {
  const body: string[] = [];
  let index = start + 1;
  while (index < lines.length) {
    const line = lines[index];
    if (
      line.trim().length >= marker.length &&
      line.trim().startsWith(marker.charAt(0)) &&
      /^(`{3,}|~{3,})\s*$/.test(line.trim())
    ) {
      index += 1;
      break;
    }
    body.push(line);
    index += 1;
  }
  return [renderCodeBlock(body.join("\n"), language), index];
}

function readQuote(lines: string[], start: number): [string, number] {
  const body: string[] = [];
  let index = start;
  while (index < lines.length && QUOTE.test(lines[index])) {
    body.push(lines[index].replace(QUOTE, ""));
    index += 1;
  }
  return [`<blockquote>${renderMarkdown(body.join("\n"))}</blockquote>`, index];
}

function readList(
  lines: string[],
  start: number,
  tag: "ul" | "ol",
): [string, number] {
  const pattern = tag === "ul" ? BULLET : ORDERED;
  const items: string[] = [];
  let index = start;
  while (index < lines.length) {
    const line = lines[index];
    const match = pattern.exec(line);
    if (match) {
      items.push(`<li>${renderInline(line.slice(match[0].length))}</li>`);
      index += 1;
      continue;
    }
    // A wrapped line continues the item above it; a new block ends the list.
    if (line.trim() !== "" && !startsBlock(line) && items.length > 0) {
      const last = items.length - 1;
      items[last] = items[last].replace(
        /<\/li>$/,
        ` ${renderInline(line.trim())}</li>`,
      );
      index += 1;
      continue;
    }
    break;
  }
  return [`<${tag}>${items.join("")}</${tag}>`, index];
}

function readParagraph(lines: string[], start: number): [string, number] {
  const body: string[] = [];
  let index = start;
  while (index < lines.length) {
    const line = lines[index];
    if (line.trim() === "" || (body.length > 0 && startsBlock(line))) {
      break;
    }
    body.push(line.trim());
    index += 1;
  }
  return [`<p>${renderInline(body.join(" "))}</p>`, index];
}

/** Renders Markdown text as escaped HTML blocks. */
export function renderMarkdown(text: string): string {
  const lines = splitLines(text);
  const blocks: string[] = [];
  let index = 0;

  while (index < lines.length) {
    const line = lines[index];
    if (line.trim() === "") {
      index += 1;
      continue;
    }

    const fence = FENCE.exec(line);
    if (fence) {
      const [html, next] = readFence(lines, index, fence[1], fence[2]);
      blocks.push(html);
      index = next;
      continue;
    }

    const heading = HEADING.exec(line);
    if (heading) {
      const level = heading[1].length;
      blocks.push(`<h${level}>${renderInline(heading[2])}</h${level}>`);
      index += 1;
      continue;
    }

    if (RULE.test(line)) {
      blocks.push("<hr>");
      index += 1;
      continue;
    }

    if (QUOTE.test(line)) {
      const [html, next] = readQuote(lines, index);
      blocks.push(html);
      index = next;
      continue;
    }

    if (BULLET.test(line) || ORDERED.test(line)) {
      const [html, next] = readList(
        lines,
        index,
        BULLET.test(line) ? "ul" : "ol",
      );
      blocks.push(html);
      index = next;
      continue;
    }

    const [html, next] = readParagraph(lines, index);
    blocks.push(html);
    index = next;
  }

  return blocks.join("\n");
}

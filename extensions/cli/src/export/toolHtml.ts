/**
 * One tool call as a card: what was called, with what, and what came back.
 *
 * A finished call collapses its input and its output, because the transcript of
 * a long session is mostly tool output and an archive that prints all of it is
 * unreadable. A long output is cut at a fixed number of lines and says how many
 * it hid, keeping the rest one click away so nothing is lost.
 */

import { t } from "core/i18n/index.js";
import type { ToolCallState, ToolStatus } from "core/index.js";

import { getToolDisplayName } from "core/tools/registry.js";

import { ansiToHtml } from "./ansi.js";
import { diffLineClass, looksLikeDiff } from "./diff.js";
import { escapeHtml, singleLine, splitLines, truncateToWidth } from "./text.js";

/** Output past this many lines is folded, with the count of hidden lines. */
export const MAX_OUTPUT_LINES = 120;

/** Arguments that describe a call best, most specific first. */
const DESCRIPTION_KEYS = [
  "command",
  "file_path",
  "path",
  "pattern",
  "url",
  "query",
  "prompt",
  "text",
  "name",
];

function badge(className: string, label: string): string {
  return `<span class="badge ${className}">${escapeHtml(label)}</span>`;
}

/**
 * A call that did not finish cleanly says so on the row; a finished call needs
 * no badge, because its presence in the transcript is the report.
 */
function badgeFor(status: ToolStatus): string {
  switch (status) {
    case "errored":
      return badge("error", t("session.htmlToolFailed"));
    case "canceled":
      return badge("canceled", t("session.htmlToolCanceled"));
    case "calling":
      return badge("pending", t("session.htmlToolUnfinished"));
    case "generating":
    case "generated":
      return badge("pending", t("session.htmlToolUnfinished"));
    default:
      return "";
  }
}

/** Drops the session workspace prefix, so a row shows the path inside it. */
function workspaceRelative(value: string, workspaceRoot?: string): string {
  if (!workspaceRoot) {
    return value;
  }
  const root = workspaceRoot.replace(/[\\/]+$/, "");
  if (value === root) {
    return ".";
  }
  return value.startsWith(`${root}/`) || value.startsWith(`${root}\\`)
    ? value.slice(root.length + 1)
    : value;
}

/** One short, single-line description of what the call acted on. */
export function describeToolCall(
  args: unknown,
  workspaceRoot?: string,
): string {
  if (!args || typeof args !== "object") {
    return "";
  }
  const record = args as Record<string, unknown>;
  let value: unknown;
  for (const key of DESCRIPTION_KEYS) {
    if (key in record) {
      value = record[key];
      break;
    }
  }
  if (value === undefined) {
    value = Object.values(record)[0];
  }
  if (value === undefined || value === null) {
    return "";
  }
  const line = singleLine(
    typeof value === "string" ? value : JSON.stringify(value),
  );
  return truncateToWidth(workspaceRelative(line, workspaceRoot), 90);
}

/** Pretty arguments, falling back to the streamed JSON when none were parsed. */
function inputText(state: ToolCallState): string {
  const parsed = state.parsedArgs ?? state.processedArgs;
  if (parsed && typeof parsed === "object" && Object.keys(parsed).length > 0) {
    try {
      return JSON.stringify(parsed, null, 2);
    } catch {
      return String(parsed);
    }
  }
  const raw = state.toolCall.function.arguments;
  if (!raw) {
    return "";
  }
  try {
    return JSON.stringify(JSON.parse(raw), null, 2);
  } catch {
    return raw;
  }
}

/** Output text with the terminal colours or the diff shape it arrived in. */
export function renderToolOutput(text: string): string {
  if (looksLikeDiff(text)) {
    return text
      .split("\n")
      .map((line) => {
        const lineClass = diffLineClass(line);
        const html = ansiToHtml(line);
        return lineClass ? `<span class="${lineClass}">${html}</span>` : html;
      })
      .join("\n");
  }
  return ansiToHtml(text);
}

function renderOutputBody(text: string, maxLines: number): string {
  const lines = splitLines(text);
  if (lines.length <= maxLines) {
    return `<pre class="ansi">${renderToolOutput(text)}</pre>`;
  }
  const hidden = lines.length - maxLines;
  const head = renderToolOutput(lines.slice(0, maxLines).join("\n"));
  const rest = renderToolOutput(lines.slice(maxLines).join("\n"));
  return [
    `<pre class="ansi">${head}</pre>`,
    "<details>",
    `<summary>${escapeHtml(
      t("session.htmlShowRest", { lines: String(hidden) }),
    )}</summary>`,
    `<pre class="ansi">${rest}</pre>`,
    "</details>",
  ].join("");
}

function outputText(state: ToolCallState): string {
  const parts = (state.output ?? [])
    .map((item) => item.content)
    .filter((content) => content.trim() !== "");
  return parts.join("\n");
}

export interface ToolCardOptions {
  maxOutputLines?: number;
  /** Paths inside this directory are shown relative to it. */
  workspaceRoot?: string;
  /** Nested composite calls stop drawing past this depth. */
  depth?: number;
}

/** Renders one call, its input, its output and any calls it made itself. */
export function renderToolCard(
  state: ToolCallState,
  options: ToolCardOptions = {},
): string {
  const maxLines = options.maxOutputLines ?? MAX_OUTPUT_LINES;
  const depth = options.depth ?? 0;
  const name = getToolDisplayName(state.toolCall.function.name);
  const arg = describeToolCall(state.parsedArgs, options.workspaceRoot);
  const output = outputText(state);
  const lines = splitLines(output);
  const truncated = lines.length > maxLines;
  const input = inputText(state);
  const classes = ["tool", state.status === "errored" ? "errored" : ""]
    .filter(Boolean)
    .join(" ");

  const parts: string[] = [
    `<section class="${classes}">`,
    '<div class="tool-head">',
    `<span class="tool-name">${escapeHtml(name)}</span>`,
    arg ? `<span class="tool-arg">${escapeHtml(arg)}</span>` : "",
    badgeFor(state.status),
    truncated
      ? `<span class="badge">${escapeHtml(
          t("session.htmlTruncated", {
            lines: String(lines.length - maxLines),
          }),
        )}</span>`
      : "",
    "</div>",
  ];

  if (input) {
    parts.push(
      '<div class="tool-body"><details>',
      `<summary>${escapeHtml(t("session.htmlInput"))}</summary>`,
      `<pre class="ansi">${ansiToHtml(input)}</pre>`,
      "</details></div>",
    );
  }

  if (output) {
    parts.push(
      '<div class="tool-body"><details>',
      `<summary>${escapeHtml(t("session.htmlOutput"))}</summary>`,
      renderOutputBody(output, maxLines),
      "</details></div>",
    );
  }

  if (depth < 2 && state.childToolCallStates?.length) {
    const nested = state.childToolCallStates
      .map((child) =>
        renderToolCard(child, {
          maxOutputLines: maxLines,
          workspaceRoot: options.workspaceRoot,
          depth: depth + 1,
        }),
      )
      .join("");
    parts.push(
      '<div class="tool-body"><details>',
      `<summary>${escapeHtml(
        t("session.htmlNestedCalls", {
          count: String(state.childToolCallStates.length),
        }),
      )}</summary>`,
      nested,
      "</details></div>",
    );
  }

  parts.push("</section>");
  return parts.join("");
}

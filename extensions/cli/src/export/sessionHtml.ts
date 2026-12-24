/**
 * A session as one static HTML page.
 *
 * The reader is someone who was not at the terminal: they want the turns in
 * order, the tool calls with their output one click away, and the entries that
 * are not ordinary turns - a compaction, the summary of a branch the
 * conversation left - marked as what they are instead of passing for speech.
 *
 * `renderSessionBody` produces the page content and `renderSessionHtml` wraps it
 * in the document; the split keeps a structure snapshot small enough to read.
 */

import { getLocale, t } from "core/i18n/index.js";
import type { ChatHistoryItem, MessageContent, Session } from "core/index.js";

import { BRANCH_SUMMARY_PREAMBLE } from "../compaction/branchSummary.js";
import { messageIdOf } from "core/session/tree.js";
import { splitServedPrompt } from "core/utils/promptNotes.js";
import { extractThinkingContent } from "../utils/thinkingTags.js";

import { ansiToHtml, stripAnsi } from "./ansi.js";
import { renderMarkdown } from "./markdown.js";
import { renderDocument } from "./template.js";
import { escapeHtml, singleLine, truncateToWidth } from "./text.js";
import { renderToolCard } from "./toolHtml.js";

export interface SessionHtmlOptions {
  /** Export time, recorded in the header; defaults to now. */
  exportedAt?: Date;
  /**
   * Entries the session tree marked as a branch summary. Without it the
   * summary is still recognised by the preamble it is stored with.
   */
  branchSummaryIds?: ReadonlySet<string>;
  maxOutputLines?: number;
}

interface RenderContext {
  branchSummaryIds?: ReadonlySet<string>;
  maxOutputLines?: number;
  workspaceRoot?: string;
}

/** The words a stored message carries, with placeholders for attachments. */
export function textOfContent(content: MessageContent): string {
  if (typeof content === "string") {
    return content;
  }
  if (!Array.isArray(content)) {
    return "";
  }
  let images = 0;
  return content
    .map((part) => {
      if (part.type === "text") {
        return part.text;
      }
      if (part.type === "imageUrl") {
        images += 1;
        return `[Image #${images}]`;
      }
      if (part.type === "audio") {
        return "[Audio]";
      }
      if (part.type === "attachment") {
        if (part.attachment.kind === "image") {
          images += 1;
          return part.attachment.name
            ? `[Image: ${part.attachment.name}]`
            : `[Image #${images}]`;
        }
        return part.attachment.name
          ? `[File: ${part.attachment.name}]`
          : "[File]";
      }
      return "";
    })
    .join("");
}

/** What the user typed, falling back to stripping the harness notes. */
function userTurnText(item: ChatHistoryItem): string {
  if (item.userText) {
    return item.userText;
  }
  return splitServedPrompt(textOfContent(item.message.content)).userText;
}

function isBranchSummary(
  item: ChatHistoryItem,
  context: RenderContext,
): boolean {
  const id = messageIdOf(item);
  if (id && context.branchSummaryIds?.has(id)) {
    return true;
  }
  if (item.message.role !== "assistant") {
    return false;
  }
  return textOfContent(item.message.content).startsWith(
    BRANCH_SUMMARY_PREAMBLE,
  );
}

function branchSummaryBody(item: ChatHistoryItem): string {
  const text = textOfContent(item.message.content);
  const body = text.startsWith(BRANCH_SUMMARY_PREAMBLE)
    ? text.slice(BRANCH_SUMMARY_PREAMBLE.length)
    : text;
  return body.trim();
}

function chipList(item: ChatHistoryItem): string {
  const names = (item.contextItems ?? [])
    .filter((contextItem) => contextItem.hidden !== true)
    .map((contextItem) => contextItem.name)
    .filter((name) => typeof name === "string" && name.trim() !== "");
  if (names.length === 0) {
    return "";
  }
  const chips = names
    .map((name) => `<span class="chip">${escapeHtml(name)}</span>`)
    .join("");
  return `<div class="chips">${chips}</div>`;
}

function reasoningText(item: ChatHistoryItem): string {
  const stored = item.reasoning?.text ?? "";
  if (stored.trim() !== "") {
    return stored;
  }
  const content = textOfContent(item.message.content);
  return item.message.role === "assistant"
    ? (extractThinkingContent(content).thinking ?? "")
    : "";
}

function thinkingBlock(text: string): string {
  if (text.trim() === "") {
    return "";
  }
  return [
    '<details class="thinking">',
    `<summary>${escapeHtml(t("session.htmlThinking"))}</summary>`,
    `<pre class="ansi">${escapeHtml(stripAnsi(text))}</pre>`,
    "</details>",
  ].join("");
}

function compactionCard(item: ChatHistoryItem, index: number): string {
  const summary = item.conversationSummary?.trim() ?? "";
  const body = summary
    ? [
        "<details>",
        `<summary>${escapeHtml(t("session.htmlCompactionSummary"))}</summary>`,
        `<div class="prose">${renderMarkdown(summary)}</div>`,
        "</details>",
      ].join("")
    : "";
  return [
    `<section class="turn compaction" id="m-${index}">`,
    `<div class="boundary">${escapeHtml(t("session.htmlCompaction"))}</div>`,
    body,
    "</section>",
  ].join("");
}

function branchSummaryCard(item: ChatHistoryItem, index: number): string {
  const body = branchSummaryBody(item);
  return [
    `<section class="branch-summary" id="m-${index}">`,
    `<div class="who">${escapeHtml(t("session.htmlBranchSummary"))}</div>`,
    `<details><summary>${escapeHtml(
      t("session.htmlBranchSummaryHint"),
    )}</summary>`,
    `<div class="prose">${renderMarkdown(body)}</div>`,
    "</details>",
    "</section>",
  ].join("");
}

function userCard(item: ChatHistoryItem, index: number): string {
  const text = userTurnText(item);
  return [
    `<section class="turn user" id="m-${index}">`,
    `<div class="who">${escapeHtml(t("session.htmlYou"))}</div>`,
    `<div class="plain">${escapeHtml(text)}</div>`,
    chipList(item),
    "</section>",
  ].join("");
}

function assistantCard(item: ChatHistoryItem, context: RenderContext): string {
  const content = textOfContent(item.message.content);
  const cleaned = extractThinkingContent(content).cleanedText.trim();
  const thought = reasoningText(item);
  const tools = (item.toolCallStates ?? [])
    .map((state) =>
      renderToolCard(state, {
        maxOutputLines: context.maxOutputLines,
        workspaceRoot: context.workspaceRoot,
      }),
    )
    .join("");
  return [
    '<div class="turn assistant">',
    `<div class="who">${escapeHtml(t("session.htmlAssistant"))}</div>`,
    thinkingBlock(thought),
    cleaned ? `<div class="prose">${renderMarkdown(cleaned)}</div>` : "",
    tools,
    "</div>",
  ].join("");
}

function toolMessageCard(item: ChatHistoryItem, index: number): string {
  const content = textOfContent(item.message.content);
  const label = t("session.htmlToolResult");
  return [
    `<section class="turn" id="m-${index}">`,
    `<div class="who">${escapeHtml(label)}</div>`,
    content.trim() ? `<pre class="ansi">${ansiToHtml(content)}</pre>` : "",
    "</section>",
  ].join("");
}

function systemCard(item: ChatHistoryItem, index: number): string {
  return [
    `<section class="turn system" id="m-${index}">`,
    `<div class="plain">${escapeHtml(textOfContent(item.message.content))}</div>`,
    "</section>",
  ].join("");
}

function renderItem(
  item: ChatHistoryItem,
  index: number,
  context: RenderContext,
): string {
  if (item.hidden) {
    return "";
  }
  if (item.conversationSummary || item.compactionCheckpoint) {
    return compactionCard(item, index);
  }
  if (isBranchSummary(item, context)) {
    return branchSummaryCard(item, index);
  }
  switch (item.message.role) {
    case "user":
      return userCard(item, index);
    case "assistant":
      return assistantCard(item, context);
    case "tool":
      return toolMessageCard(item, index);
    default:
      return systemCard(item, index);
  }
}

function metaRow(label: string, value: string): string {
  return `<span><b>${escapeHtml(label)}</b> ${escapeHtml(value)}</span>`;
}

function header(
  session: Session,
  options: SessionHtmlOptions,
  exportedAt: Date,
): string {
  const meta = [
    metaRow(t("session.htmlWorkspace"), session.workspaceDirectory ?? ""),
    session.chatModelTitle
      ? metaRow(t("session.htmlModel"), session.chatModelTitle)
      : "",
    metaRow(
      t("session.htmlMessages"),
      String(session.history.filter((item) => item.hidden !== true).length),
    ),
    metaRow(t("session.htmlExported"), exportedAt.toISOString()),
    session.usage?.totalCost
      ? metaRow(t("session.htmlCost"), `$${session.usage.totalCost.toFixed(4)}`)
      : "",
    metaRow(t("session.htmlSessionId"), session.sessionId),
  ]
    .filter(Boolean)
    .join("");
  return [
    '<header class="hero">',
    `<h1>${escapeHtml(session.title || t("session.htmlUntitled"))}</h1>`,
    `<div class="meta">${meta}</div>`,
    '<div class="controls">',
    `<button type="button" id="expand-all">${escapeHtml(
      t("session.htmlExpandAll"),
    )}</button>`,
    `<button type="button" id="collapse-all">${escapeHtml(
      t("session.htmlCollapseAll"),
    )}</button>`,
    "</div>",
    "</header>",
  ].join("");
}

function tableOfContents(session: Session, context: RenderContext): string {
  const entries: string[] = [];
  session.history.forEach((item, index) => {
    if (item.hidden) {
      return;
    }
    if (item.conversationSummary || item.compactionCheckpoint) {
      entries.push(
        `<li><a href="#m-${index}">${escapeHtml(
          t("session.htmlCompaction"),
        )}</a></li>`,
      );
      return;
    }
    if (isBranchSummary(item, context)) {
      entries.push(
        `<li><a href="#m-${index}">${escapeHtml(
          t("session.htmlBranchSummary"),
        )}</a></li>`,
      );
      return;
    }
    if (item.message.role === "user") {
      const preview = truncateToWidth(singleLine(userTurnText(item)), 48);
      entries.push(
        `<li><a href="#m-${index}">${escapeHtml(
          preview || t("session.htmlEmptyTurn"),
        )}</a></li>`,
      );
    }
  });
  if (entries.length === 0) {
    return "";
  }
  return [
    '<nav class="toc">',
    `<h2>${escapeHtml(t("session.htmlContents"))}</h2>`,
    `<ol>${entries.join("")}</ol>`,
    "</nav>",
  ].join("");
}

/** The page content: header, contents, turns and footer. */
export function renderSessionBody(
  session: Session,
  options: SessionHtmlOptions = {},
): string {
  const context: RenderContext = {
    branchSummaryIds: options.branchSummaryIds,
    maxOutputLines: options.maxOutputLines,
    workspaceRoot: session.workspaceDirectory,
  };
  const exportedAt = options.exportedAt ?? new Date();
  const turns = session.history
    .map((item, index) => renderItem(item, index, context))
    .join("");
  const footer = escapeHtml(
    t("session.htmlFooter", {
      when: exportedAt.toISOString().slice(0, 10),
    }),
  );
  return [
    '<div class="shell">',
    header(session, options, exportedAt),
    tableOfContents(session, context),
    `<main>${turns}</main>`,
    `<footer>${footer}</footer>`,
    "</div>",
  ].join("\n");
}

/** The whole document, ready to write to disk. */
export function renderSessionHtml(
  session: Session,
  options: SessionHtmlOptions = {},
): string {
  return renderDocument({
    lang: getLocale(),
    title: session.title || t("session.htmlUntitled"),
    body: renderSessionBody(session, options),
  });
}

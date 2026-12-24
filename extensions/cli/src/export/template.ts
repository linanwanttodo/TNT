/**
 * The shell of an exported session: one HTML document that opens with no
 * network and no assets beside it.
 *
 * The stylesheet follows the TNT surface (flat colours, one accent, semantic
 * error and success colours, no gradients) and carries a dark and a light
 * palette so the page reads the same on either. Collapsing is native
 * `<details>`, so the page still works with scripts disabled; the only script
 * is the pair of buttons that open or close everything.
 */

import { escapeHtml } from "./text.js";

export const EXPORT_CSS = `
:root {
  color-scheme: light dark;
  --bg: #ffffff;
  --surface: #f6f6f8;
  --surface-strong: #ececf0;
  --text: #17171b;
  --text-dim: #5c5c68;
  --line: #dcdce3;
  --accent: #0b6bcb;
  --ok: #1a7f37;
  --err: #b42318;
  --warn: #96690f;
  --code-bg: #f3f3f6;
  --add-bg: #e4f4e9;
  --del-bg: #fdeaea;
  --mono: ui-monospace, SFMono-Regular, "SF Mono", Menlo, Consolas,
    "Liberation Mono", monospace;
  --sans: -apple-system, BlinkMacSystemFont, "Segoe UI", "Noto Sans",
    "PingFang SC", "Microsoft YaHei", Roboto, Helvetica, Arial, sans-serif;
}
@media (prefers-color-scheme: dark) {
  :root {
    --bg: #131315;
    --surface: #1b1b1f;
    --surface-strong: #252529;
    --text: #e8e8ec;
    --text-dim: #9c9ca8;
    --line: #33333b;
    --accent: #6aa4f0;
    --ok: #4ec27a;
    --err: #f07a72;
    --warn: #d8ab4a;
    --code-bg: #19191d;
    --add-bg: #16301f;
    --del-bg: #33191b;
  }
}
* { box-sizing: border-box; }
html { -webkit-text-size-adjust: 100%; }
body {
  margin: 0;
  background: var(--bg);
  color: var(--text);
  font: 15px/1.6 var(--sans);
}
a { color: var(--accent); }
code, pre, .mono { font-family: var(--mono); font-size: 13px; }
code { background: var(--code-bg); border-radius: 4px; padding: 0.1em 0.35em; }
pre.code {
  margin: 0.6em 0;
  padding: 10px 12px;
  background: var(--code-bg);
  border: 1px solid var(--line);
  border-radius: 8px;
  overflow-x: auto;
  white-space: pre;
  tab-size: 4;
}
pre.code code { background: none; padding: 0; }
.diff-add { background: var(--add-bg); display: inline-block; width: 100%; }
.diff-del { background: var(--del-bg); display: inline-block; width: 100%; }
.diff-hunk { color: var(--accent); display: inline-block; width: 100%; }
.diff-meta { color: var(--text-dim); display: inline-block; width: 100%; }
.shell {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: 24px;
  max-width: 1080px;
  margin: 0 auto;
  padding: 28px 20px 80px;
}
@media (min-width: 1040px) {
  .shell { grid-template-columns: 240px minmax(0, 1fr); align-items: start; }
}
.hero { grid-column: 1 / -1; border-bottom: 1px solid var(--line); padding-bottom: 16px; }
.hero h1 { margin: 0 0 8px; font-size: 24px; line-height: 1.3; }
.meta { display: flex; flex-wrap: wrap; gap: 6px 18px; color: var(--text-dim); font-size: 13px; }
.meta span { white-space: nowrap; overflow: hidden; text-overflow: ellipsis; max-width: 100%; }
.meta b { color: var(--text); font-weight: 600; }
.controls { display: flex; gap: 8px; margin-top: 12px; }
.controls button {
  font: inherit;
  font-size: 13px;
  color: var(--text);
  background: var(--surface);
  border: 1px solid var(--line);
  border-radius: 6px;
  padding: 4px 10px;
  cursor: pointer;
}
.controls button:hover { background: var(--surface-strong); }
.controls button:focus-visible { outline: 2px solid var(--accent); outline-offset: 1px; }
.toc { position: sticky; top: 20px; font-size: 13px; max-height: calc(100vh - 40px); overflow: auto; }
.toc h2 { font-size: 12px; text-transform: uppercase; letter-spacing: 0.08em; color: var(--text-dim); margin: 0 0 8px; }
.toc ol { list-style: none; margin: 0; padding: 0; }
.toc li { margin-bottom: 6px; }
.toc a { color: var(--text-dim); text-decoration: none; display: block; }
.toc a:hover, .toc a:focus-visible { color: var(--accent); }
@media (max-width: 1039px) {
  .toc { position: static; max-height: none; border-bottom: 1px solid var(--line); padding-bottom: 12px; }
  .toc ol { columns: 2; column-gap: 20px; }
}
main { min-width: 0; display: flex; flex-direction: column; gap: 14px; }
.turn { border: 1px solid var(--line); border-radius: 10px; padding: 12px 14px; background: var(--bg); }
.turn.user { border-left: 3px solid var(--accent); background: var(--surface); }
.turn.assistant { border-left: 3px solid var(--line); }
.turn.system { color: var(--text-dim); font-size: 13px; border-style: dashed; }
.who { font-size: 12px; text-transform: uppercase; letter-spacing: 0.08em; color: var(--text-dim); margin-bottom: 6px; }
.plain { white-space: pre-wrap; word-break: break-word; }
.turn p { margin: 0.5em 0; }
.turn p:first-child { margin-top: 0; }
.turn ul, .turn ol { margin: 0.5em 0; padding-left: 1.4em; }
.turn blockquote { margin: 0.5em 0; padding-left: 12px; border-left: 2px solid var(--line); color: var(--text-dim); }
.turn h1, .turn h2, .turn h3, .turn h4, .turn h5, .turn h6 { margin: 0.8em 0 0.4em; line-height: 1.3; }
.turn h1 { font-size: 20px; } .turn h2 { font-size: 18px; } .turn h3 { font-size: 16px; }
.chips { display: flex; flex-wrap: wrap; gap: 6px; margin-top: 8px; }
.chip {
  font-size: 12px;
  color: var(--text-dim);
  background: var(--surface-strong);
  border-radius: 999px;
  padding: 2px 8px;
  font-family: var(--mono);
}
details { border-radius: 8px; }
details > summary { cursor: pointer; color: var(--text-dim); font-size: 13px; }
details > summary:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; }
.badge {
  display: inline-block;
  font-size: 11px;
  line-height: 1.5;
  padding: 0 6px;
  border-radius: 999px;
  border: 1px solid var(--line);
  color: var(--text-dim);
}
.badge.error { color: var(--err); border-color: var(--err); }
.badge.canceled, .badge.pending { color: var(--warn); border-color: var(--warn); }
.badge.summary { color: var(--accent); border-color: var(--accent); }
.tool { border: 1px solid var(--line); border-radius: 8px; padding: 8px 10px; margin: 8px 0; background: var(--surface); }
.tool-head { display: flex; flex-wrap: wrap; align-items: baseline; gap: 8px; font-size: 13px; }
.tool-name { font-family: var(--mono); font-weight: 600; }
.tool-arg { font-family: var(--mono); color: var(--text-dim); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; max-width: 100%; }
.tool.errored { border-color: var(--err); }
.tool-body { margin-top: 6px; }
.tool-body > details > summary { font-family: var(--mono); }
pre.ansi {
  margin: 0.4em 0;
  padding: 8px 10px;
  background: var(--surface-strong);
  border-radius: 6px;
  overflow-x: auto;
  white-space: pre-wrap;
  word-break: break-word;
}
.thinking pre.ansi { color: var(--text-dim); }
.branch-summary { border: 1px solid var(--accent); border-radius: 10px; padding: 10px 12px; }
.branch-summary .who { color: var(--accent); }
.boundary { display: flex; align-items: center; gap: 10px; color: var(--text-dim); font-size: 12px; }
.boundary::before, .boundary::after { content: ""; flex: 1; border-top: 1px dashed var(--line); }
footer { grid-column: 1 / -1; color: var(--text-dim); font-size: 12px; border-top: 1px solid var(--line); padding-top: 12px; }
@media print {
  .controls, .toc { display: none; }
  .shell { grid-template-columns: minmax(0, 1fr); padding: 0; }
  .turn, .tool { break-inside: avoid; }
}
`;

export const EXPORT_JS = `
(function () {
  function setAll(open) {
    var nodes = document.querySelectorAll("details");
    for (var index = 0; index < nodes.length; index += 1) {
      nodes[index].open = open;
    }
  }
  var expand = document.getElementById("expand-all");
  var collapse = document.getElementById("collapse-all");
  if (expand) expand.addEventListener("click", function () { setAll(true); });
  if (collapse) collapse.addEventListener("click", function () { setAll(false); });
})();
`;

export interface DocumentParts {
  /** Document language, e.g. `en` or `zh-CN`. */
  lang: string;
  title: string;
  body: string;
}

/** Wraps rendered content in the one-file document. */
export function renderDocument(parts: DocumentParts): string {
  const title = escapeHtml(parts.title);
  return [
    "<!DOCTYPE html>",
    `<html lang="${escapeHtml(parts.lang)}">`,
    "<head>",
    '<meta charset="utf-8">',
    '<meta name="viewport" content="width=device-width, initial-scale=1">',
    '<meta name="referrer" content="no-referrer">',
    `<title>${title}</title>`,
    `<style>${EXPORT_CSS}</style>`,
    "</head>",
    "<body>",
    parts.body,
    `<script>${EXPORT_JS}</script>`,
    "</body>",
    "</html>",
    "",
  ].join("\n");
}

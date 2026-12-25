import * as fs from "fs";
import * as path from "path";

import { PdfError, extractPdfText, parsePageSelection } from "./pdfText.js";
import {
  fitNumberedLines,
  getReadFileMaxChars,
  getReadFileMaxLines,
  numberLines,
} from "./readFormat.js";
import { formatToolError } from "./toolOutput.js";
import type { ToolRunContext } from "./types.js";

const MAX_PDF_BYTES = 64 * 1024 * 1024;
export const MAX_PDF_PAGES_PER_CALL = 20;

export function isPdfFile(filepath: string): boolean {
  let stat: fs.Stats;
  try {
    stat = fs.statSync(filepath);
  } catch {
    return false;
  }
  if (!stat.isFile()) return false;
  if (path.extname(filepath).toLowerCase() === ".pdf") return true;
  try {
    const fd = fs.openSync(filepath, "r");
    try {
      const header = Buffer.alloc(5);
      const read = fs.readSync(fd, header, 0, 5, 0);
      return read === 5 && header.toString("latin1") === "%PDF-";
    } finally {
      fs.closeSync(fd);
    }
  } catch {
    return false;
  }
}

function pageRangeLabel(pages: number[]): string {
  if (pages.length === 0) return "";
  const parts: string[] = [];
  let start = pages[0];
  let previous = pages[0];
  for (let i = 1; i <= pages.length; i++) {
    const page = pages[i];
    if (page === previous + 1) {
      previous = page;
      continue;
    }
    parts.push(start === previous ? `${start}` : `${start}-${previous}`);
    start = page;
    previous = page;
  }
  return parts.join(",");
}

/**
 * PDFs carry their text in a binary graph rather than as plain bytes, so they
 * bypass the text reader. Each page is labelled and every page without a text
 * layer says so, because a scanned page that returns silence looks like an
 * empty page instead of a recovery step.
 */
export function readPdfFile(
  filepath: string,
  pagesArg: string | number | undefined,
  context?: ToolRunContext,
): string {
  let size: number;
  try {
    size = fs.statSync(filepath).size;
  } catch {
    return formatToolError({
      what: `file does not exist: ${filepath}`,
      why: "there is nothing at that path to read",
      nextStep:
        "check the path, or find the file with Glob and read the path it returns",
    });
  }
  if (size > MAX_PDF_BYTES) {
    return formatToolError({
      what: `PDF is too large to read: ${filepath} (${(size / (1024 * 1024)).toFixed(1)} MB)`,
      why: `the Reader keeps whole PDFs under ${MAX_PDF_BYTES / (1024 * 1024)} MB in memory while extracting pages`,
      nextStep:
        "split it with a PDF tool (for example `qpdf --split-pages`) and read the smaller files",
    });
  }
  let doc: ReturnType<typeof extractPdfText>;
  let selected: number[];
  try {
    doc = extractPdfText(fs.readFileSync(filepath));
    if (doc.pageCount === 0) {
      return formatToolError({
        what: `${filepath} has no pages`,
        why: "the PDF page tree could not be read, so there is no page text to return",
        nextStep:
          "check the file opens in a PDF viewer, or convert it to text first",
      });
    }
    selected = parsePageSelection(pagesArg, doc.pageCount);
  } catch (error) {
    if (error instanceof PdfError) {
      return formatToolError({
        what: `cannot read ${filepath}: ${error.message}`,
        why: error.hint ?? "the PDF could not be parsed as a text document",
        nextStep:
          error.hint ??
          "open the file in a viewer to confirm it is valid, or convert it to text first",
      });
    }
    throw error;
  }

  const capped = selected.slice(0, MAX_PDF_PAGES_PER_CALL);
  const omittedPages = selected.slice(MAX_PDF_PAGES_PER_CALL);
  const emptyPages: number[] = [];
  const lines: string[] = [];
  for (const page of capped) {
    lines.push(`[Page ${page}]`);
    const text = doc.pages[page - 1] ?? "";
    if (!text.trim()) {
      emptyPages.push(page);
      lines.push("(no text layer on this page)");
      continue;
    }
    for (const line of text.split("\n")) lines.push(line);
  }

  if (emptyPages.length === capped.length) {
    return formatToolError({
      what: `${filepath} has no extractable text in page(s) ${pageRangeLabel(capped)}`,
      why: "the selected pages have no text layer, which is typical for scanned or image-only PDFs",
      nextStep:
        "render the pages to images (for example `pdftoppm -png -r 150 input.pdf page`) and Read the images, or OCR them with `tesseract page-1.png stdout`, then read the OCR text",
    });
  }

  const parallelCount = context?.parallelToolCallCount ?? 1;
  const maxLines = Math.floor(getReadFileMaxLines() / parallelCount);
  const maxChars = Math.floor(
    getReadFileMaxChars(context?.contextWindow) / parallelCount,
  );
  const headerFor = (lastShown: number) =>
    `Content of ${filepath} (pages ${pageRangeLabel(capped)} of ${doc.pageCount}, lines 1-${lastShown} of ${lines.length}):`;
  const resumePage = (lineIndex: number): number => {
    const marker = /^\[Page (\d+)\]$/.exec(lines[lineIndex] ?? "");
    if (marker) return Number(marker[1]);
    for (let i = lineIndex; i >= 0; i--) {
      const hit = /^\[Page (\d+)\]$/.exec(lines[i] ?? "");
      if (hit) return Number(hit[1]);
    }
    return capped[0];
  };
  const suffixFor = (lastShown: number) => {
    const notes: string[] = [];
    if (lastShown < lines.length) {
      const resume = resumePage(lastShown - 1);
      notes.push(
        `[Truncated: ${lines.length - lastShown} line(s) omitted to stay within the ${maxChars.toLocaleString()}-character and ${maxLines.toLocaleString()}-line limits, showing lines up to ${lastShown} of ${lines.length}. Resume with pages="${resume}-${capped[capped.length - 1]}".]`,
      );
    }
    if (omittedPages.length > 0) {
      notes.push(
        `[Truncated: pages ${pageRangeLabel(omittedPages)} omitted to stay within ${MAX_PDF_PAGES_PER_CALL} pages per call. Resume with pages="${pageRangeLabel(omittedPages)}".]`,
      );
    }
    if (emptyPages.length > 0) {
      notes.push(
        `[Note: page(s) ${pageRangeLabel(emptyPages)} have no text layer (likely scanned images); render them to images or run OCR to read them.]`,
      );
    }
    return notes.length ? `\n\n${notes.join("\n")}` : "";
  };

  const limitedLines = lines.slice(0, maxLines);
  const kept = fitNumberedLines({
    lines: limitedLines,
    firstLine: 1,
    maxChars,
    headerFor,
    suffixFor,
  });
  const lastShown = kept.length;
  const body = kept.length ? numberLines(kept, 1) : "";
  return `${headerFor(lastShown)}\n${body}${suffixFor(lastShown)}`;
}

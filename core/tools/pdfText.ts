import { extractStreamText } from "./pdfContent.js";
import { buildFontDecoder, type FontDecoder } from "./pdfFonts.js";
import { decodeStream } from "./pdfStream.js";
import {
  PDF_WHITESPACE,
  ValueParser,
  dictOf,
  isName,
  resolveObject,
  resolveValue,
  type PdfDict,
  type PdfObject,
  type PdfValue,
} from "./pdfValue.js";

/**
 * Minimal PDF text extractor for the Read tool. It reads the embedded text
 * layer (content streams + font encodings) without a PDF library: object
 * discovery, FlateDecode, object streams, page-tree traversal, ToUnicode
 * CMaps, and the text-showing operators. A scanned page has no text layer and
 * produces no text, which is what tells the caller to recover with OCR.
 */

export class PdfError extends Error {
  constructor(
    message: string,
    readonly hint?: string,
  ) {
    super(message);
    this.name = "PdfError";
  }
}

export function pdfError(message: string, hint?: string): PdfError {
  return new PdfError(message, hint);
}

const MAX_STREAM_BYTES = 128 * 1024 * 1024;

function skipBytes(text: string, start: number): number {
  let pos = start;
  while (pos < text.length && PDF_WHITESPACE.has(text.charCodeAt(pos))) pos++;
  return pos;
}

function streamEnd(
  value: PdfValue,
  buffer: Buffer,
  text: string,
  dataStart: number,
): number {
  const dict = dictOf(value);
  const declared =
    dict && typeof dict.Length === "number" ? dict.Length : undefined;
  const endstream = text.indexOf("endstream", dataStart);
  const fallback = endstream === -1 ? buffer.length : endstream;
  if (
    declared === undefined ||
    declared < 0 ||
    dataStart + declared > buffer.length
  ) {
    return fallback;
  }
  const declaredEnd = dataStart + declared;
  if (endstream === -1) return declaredEnd;
  // A declared length that overshoots the endstream marker (a damaged file)
  // would swallow the following objects; the marker is the better boundary.
  return endstream < declaredEnd ? endstream : declaredEnd;
}

function scanObjects(text: string, buffer: Buffer): Map<number, PdfObject> {
  const objects = new Map<number, PdfObject>();
  const pattern = /(\d+)\s+(\d+)\s+obj\b/g;
  let match: RegExpExecArray | null;
  while ((match = pattern.exec(text))) {
    const num = Number(match[1]);
    const parser = new ValueParser(text, pattern.lastIndex);
    const value = parser.parseValue();
    const pos = skipBytes(text, parser.pos);
    if (!text.startsWith("stream", pos)) {
      objects.set(num, { value });
      const endobj = text.indexOf("endobj", pos);
      pattern.lastIndex = endobj === -1 ? pos : endobj + 6;
      continue;
    }
    let dataStart = pos + "stream".length;
    if (text[dataStart] === "\r") dataStart++;
    if (text[dataStart] === "\n") dataStart++;
    const dataEnd = streamEnd(value, buffer, text, dataStart);
    objects.set(num, { value, stream: buffer.subarray(dataStart, dataEnd) });
    const endobj = text.indexOf("endobj", dataEnd);
    pattern.lastIndex =
      endobj === -1 ? Math.min(buffer.length, dataEnd + 9) : endobj + 6;
  }
  return objects;
}

function parseObjStm(
  content: string,
  first: number,
  count: number,
  objects: Map<number, PdfObject>,
): void {
  const header = content.slice(0, first).trim().split(/\s+/);
  for (let i = 0; i < count; i++) {
    const num = Number(header[i * 2]);
    const offset = Number(header[i * 2 + 1]);
    const nextOffset =
      i + 1 < count ? Number(header[(i + 1) * 2 + 1]) : content.length - first;
    if (
      !Number.isInteger(num) ||
      !Number.isInteger(offset) ||
      !Number.isInteger(nextOffset) ||
      objects.has(num)
    ) {
      continue;
    }
    const start = first + offset;
    if (start < 0 || start >= content.length) continue;
    const slice = content.slice(
      start,
      Math.min(first + nextOffset, content.length),
    );
    try {
      objects.set(num, { value: new ValueParser(slice, 0).parseValue() });
    } catch {
      // A damaged compressed object must not sink the rest of the file.
    }
  }
}

function expandObjectStreams(objects: Map<number, PdfObject>): void {
  const objectStreams = [...objects.values()].filter(
    (object) =>
      object.stream !== undefined &&
      isName(dictOf(object.value)?.Type, "ObjStm"),
  );
  for (const objectStream of objectStreams) {
    const dict = dictOf(objectStream.value) as PdfDict;
    const count = typeof dict.N === "number" ? dict.N : 0;
    const first = typeof dict.First === "number" ? dict.First : 0;
    if (count <= 0 || count > 100_000) continue;
    const decoded = decodeStream(objectStream);
    if (decoded.length === 0 || decoded.length > MAX_STREAM_BYTES) continue;
    const content = decoded.toString("latin1");
    if (first > content.length) continue;
    parseObjStm(content, first, count, objects);
  }
}

interface PageInfo {
  dict: PdfDict;
  resources: PdfDict | undefined;
}

function collectPages(objects: Map<number, PdfObject>): PageInfo[] {
  const pages: PageInfo[] = [];
  const catalog = [...objects.values()].find((object) =>
    isName(dictOf(object.value)?.Type, "Catalog"),
  );
  const catalogDict = dictOf(catalog?.value);
  const visited = new Set<number>();
  const walk = (
    value: PdfValue | undefined,
    inherited: PdfDict | undefined,
  ): void => {
    if (!value) return;
    if (
      typeof value === "object" &&
      !Array.isArray(value) &&
      !(value instanceof Buffer) &&
      "ref" in value
    ) {
      const ref = (value as { ref: number }).ref;
      if (visited.has(ref)) return;
      visited.add(ref);
    }
    const dict = dictOf(resolveValue(objects, value));
    if (!dict) return;
    const resources =
      dictOf(resolveValue(objects, dict.Resources)) ?? inherited;
    if (isName(dict.Type, "Page")) {
      pages.push({ dict, resources });
      return;
    }
    if (Array.isArray(dict.Kids)) {
      for (const kid of dict.Kids) walk(kid, resources);
    }
  };
  if (catalogDict?.Pages) walk(catalogDict.Pages, undefined);
  if (pages.length > 0) return pages;
  // A damaged page tree still leaves /Type /Page objects; object number order
  // is the file's own order.
  const ordered = [...objects.entries()].sort((a, b) => a[0] - b[0]);
  for (const [, object] of ordered) {
    const dict = dictOf(object.value);
    if (isName(dict?.Type, "Page")) {
      pages.push({
        dict: dict!,
        resources: dictOf(resolveValue(objects, dict!.Resources)),
      });
    }
  }
  return pages;
}

function pageContent(page: PageInfo, objects: Map<number, PdfObject>): Buffer {
  const contents = page.dict.Contents;
  if (!contents) return Buffer.alloc(0);
  const parts: Buffer[] = [];
  for (const item of Array.isArray(contents) ? contents : [contents]) {
    const object = resolveObject(objects, item);
    if (object?.stream) parts.push(decodeStream(object), Buffer.from("\n"));
  }
  return Buffer.concat(parts);
}

function pageFonts(
  page: PageInfo,
  objects: Map<number, PdfObject>,
): Map<string, FontDecoder> {
  const fonts = new Map<string, FontDecoder>();
  const fontDict = dictOf(resolveValue(objects, page.resources?.Font));
  if (!fontDict) return fonts;
  for (const [name, value] of Object.entries(fontDict)) {
    fonts.set(name, buildFontDecoder(objects, value));
  }
  return fonts;
}

export interface PdfExtractResult {
  pageCount: number;
  pages: string[];
}

/**
 * Extracts the text layer of each page. Encrypted PDFs cannot be read without
 * the key and are refused with a recovery step rather than returned as noise.
 */
export function extractPdfText(buffer: Buffer): PdfExtractResult {
  if (buffer.subarray(0, 5).toString("latin1") !== "%PDF-") {
    throw pdfError("file is not a PDF (missing %PDF- header)");
  }
  const text = buffer.toString("latin1");
  if (
    /\/Encrypt\s*\d+\s+\d+\s+R/.test(text) ||
    /trailer[\s\S]{0,200}\/Encrypt\b/.test(text)
  ) {
    throw pdfError(
      "PDF is encrypted",
      "decrypt it first (for example `qpdf --decrypt input.pdf output.pdf`), then read the copy",
    );
  }
  const objects = scanObjects(text, buffer);
  expandObjectStreams(objects);
  const pages = collectPages(objects);
  const extracted = pages.map((page) => {
    const content = pageContent(page, objects);
    return content.length
      ? extractStreamText(content, pageFonts(page, objects))
      : "";
  });
  return { pageCount: extracted.length, pages: extracted };
}

function parsePagePiece(piece: string, pageCount: number): number[] {
  const range = /^(\d+)(?:\s*-\s*(\d+))?$/.exec(piece);
  if (!range) {
    throw pdfError(
      `invalid pages value "${piece}"`,
      'use page numbers and ranges, such as "1", "2-4", or "1-2,5"',
    );
  }
  const start = Number(range[1]);
  const end = range[2] ? Number(range[2]) : start;
  if (end < start) {
    throw pdfError(
      `invalid pages range "${piece}"`,
      "the end page must be at or after the start page",
    );
  }
  if (start < 1 || end > pageCount) {
    throw pdfError(
      `pages ${piece} are outside this ${pageCount}-page PDF`,
      `read a range within pages 1-${pageCount}`,
    );
  }
  const selected: number[] = [];
  for (let page = start; page <= end; page++) selected.push(page);
  return selected;
}

/**
 * Parses a `pages` argument: a single page ("2"), a range ("1-3"), or a
 * comma-separated list of both ("1-2,5"). Returns sorted, unique, 1-based
 * page numbers; an empty spec means every page.
 */
export function parsePageSelection(spec: unknown, pageCount: number): number[] {
  const all = () => Array.from({ length: pageCount }, (_, index) => index + 1);
  if (spec === undefined || spec === null || spec === "") return all();
  const text = String(spec).trim();
  if (!text) return all();
  const selected = new Set<number>();
  for (const part of text.split(",")) {
    const piece = part.trim();
    if (!piece) continue;
    for (const page of parsePagePiece(piece, pageCount)) selected.add(page);
  }
  return selected.size === 0 ? all() : [...selected].sort((a, b) => a - b);
}

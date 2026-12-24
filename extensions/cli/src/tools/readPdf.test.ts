import * as fs from "node:fs";
import * as os from "node:os";
import * as path from "node:path";
import * as zlib from "node:zlib";

import { readFileTool } from "core/tools/readFile.js";
import { afterEach, beforeEach, describe, expect, it } from "vitest";

import { textRun } from "../../test-utils/toolText.js";

const run = textRun(readFileTool);

let dir: string;
let originalCharCap: string | undefined;

function streamObject(content: string): string {
  const compressed = zlib.deflateSync(Buffer.from(content, "latin1"));
  return `<< /Length ${compressed.length} /Filter /FlateDecode >>\nstream\n${compressed.toString("latin1")}\nendstream`;
}

function buildPdf(contents: string[], trailer = ""): Buffer {
  const objects: string[] = [
    "<< /Type /Catalog /Pages 2 0 R >>",
    "",
    "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>",
  ];
  const kids: string[] = [];
  for (const content of contents) {
    const pageNum = objects.length + 1;
    kids.push(`${pageNum} 0 R`);
    objects.push(
      `<< /Type /Page /Parent 2 0 R /Resources << /Font << /F1 3 0 R >> >> /Contents ${pageNum + 1} 0 R >>`,
    );
    objects.push(streamObject(content));
  }
  objects[1] = `<< /Type /Pages /Kids [${kids.join(" ")}] /Count ${kids.length} >>`;
  let body = "%PDF-1.4\n";
  objects.forEach((object, index) => {
    body += `${index + 1} 0 obj\n${object}\nendobj\n`;
  });
  body += `trailer\n<< /Size ${objects.length + 1} /Root 1 0 R ${trailer}>>\n%%EOF\n`;
  return Buffer.from(body, "latin1");
}

function write(name: string, buffer: Buffer): string {
  const file = path.join(dir, name);
  fs.writeFileSync(file, buffer);
  return file;
}

beforeEach(() => {
  dir = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-read-pdf-"));
  originalCharCap = process.env.TNT_READ_FILE_MAX_OUTPUT_CHARS;
});

afterEach(() => {
  fs.rmSync(dir, { recursive: true, force: true });
  if (originalCharCap === undefined) {
    delete process.env.TNT_READ_FILE_MAX_OUTPUT_CHARS;
  } else {
    process.env.TNT_READ_FILE_MAX_OUTPUT_CHARS = originalCharCap;
  }
});

describe("Read on a PDF", () => {
  it("labels each page and numbers its text lines", async () => {
    const file = write(
      "doc.pdf",
      buildPdf([
        "BT /F1 12 Tf (First page text) Tj ET",
        "BT /F1 12 Tf (Second page text) Tj ET",
      ]),
    );

    const output = await run({ filepath: file });

    expect(output).toContain("pages 1-2 of 2");
    expect(output).toContain("[Page 1]");
    expect(output).toContain("First page text");
    expect(output).toContain("[Page 2]");
    expect(output).toContain("Second page text");
    expect(output).toMatch(/\n1\t\[Page 1\]/);
  });

  it("reads only the requested pages", async () => {
    const file = write(
      "doc.pdf",
      buildPdf([
        "BT /F1 12 Tf (one) Tj ET",
        "BT /F1 12 Tf (two) Tj ET",
        "BT /F1 12 Tf (three) Tj ET",
      ]),
    );

    const output = await run({ filepath: file, pages: "3" });

    expect(output).toContain("pages 3 of 3");
    expect(output).toContain("three");
    expect(output).not.toContain(" one");
    expect(output).not.toContain(" two");
  });

  it("caps one call at 20 pages and says how to resume", async () => {
    const file = write(
      "long.pdf",
      buildPdf(
        Array.from(
          { length: 22 },
          (_, index) => `BT /F1 12 Tf (page-content-${index + 1}) Tj ET`,
        ),
      ),
    );

    const output = await run({ filepath: file });

    expect(output).toContain("page-content-20");
    expect(output).not.toContain("page-content-21");
    expect(output).toContain("pages 21-22 omitted");
    expect(output).toContain('Resume with pages="21-22"');
  });

  it("reports a scanned PDF with an OCR recovery step", async () => {
    const file = write(
      "scan.pdf",
      buildPdf(["q 100 0 0 100 72 600 cm /Im0 Do Q"]),
    );

    const output = await run({ filepath: file });

    expect(output).toContain("no extractable text");
    expect(output).toContain("scanned");
    expect(output).toContain("OCR");
  });

  it("notes an empty page beside readable ones", async () => {
    const file = write(
      "mixed.pdf",
      buildPdf([
        "BT /F1 12 Tf (readable) Tj ET",
        "q 100 0 0 100 72 600 cm /Im0 Do Q",
      ]),
    );

    const output = await run({ filepath: file });

    expect(output).toContain("readable");
    expect(output).toContain("no text layer");
    expect(output).toContain("likely scanned images");
  });

  it("reports an encrypted PDF instead of returning noise", async () => {
    const file = write(
      "locked.pdf",
      buildPdf(["BT /F1 12 Tf (hidden) Tj ET"], "/Encrypt 9 0 R "),
    );

    const output = await run({ filepath: file });

    expect(output).toContain("encrypted");
    expect(output).toContain("decrypt");
  });

  it("truncates oversized page text and points at the resume range", async () => {
    process.env.TNT_READ_FILE_MAX_OUTPUT_CHARS = "200";
    const longLine = Array.from({ length: 40 }, (_, i) => `word${i}`).join(" ");
    const file = write(
      "big.pdf",
      buildPdf([
        `BT /F1 12 Tf (${longLine}) Tj 0 -14 Td (${longLine}) Tj ET`,
        `BT /F1 12 Tf (${longLine}) Tj ET`,
      ]),
    );

    const output = await run({ filepath: file });

    expect(output).toContain("[Truncated:");
    expect(output).toContain("Resume with pages=");
  });

  it("rejects a page outside the document", async () => {
    const file = write("doc.pdf", buildPdf(["BT /F1 12 Tf (x) Tj ET"]));

    const output = await run({ filepath: file, pages: "4" });

    expect(output).toContain("outside this 1-page PDF");
  });
});

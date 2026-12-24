import * as zlib from "node:zlib";

import {
  PdfError,
  extractPdfText,
  parsePageSelection,
} from "core/tools/pdfText.js";
import { describe, expect, it } from "vitest";

function pdfFromObjects(objects: string[], trailer = ""): Buffer {
  let body = "%PDF-1.4\n";
  objects.forEach((object, index) => {
    body += `${index + 1} 0 obj\n${object}\nendobj\n`;
  });
  body += `trailer\n<< /Size ${objects.length + 1} /Root 1 0 R ${trailer}>>\n%%EOF\n`;
  return Buffer.from(body, "latin1");
}

function streamObject(content: string, extra = ""): string {
  const compressed = zlib.deflateSync(Buffer.from(content, "latin1"));
  return `<< /Length ${compressed.length} /Filter /FlateDecode ${extra} >>\nstream\n${compressed.toString("latin1")}\nendstream`;
}

function textPdf(pageContents: string[]): Buffer {
  const kids: string[] = [];
  const objects: string[] = [
    "<< /Type /Catalog /Pages 2 0 R >>",
    "",
    "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>",
  ];
  for (const content of pageContents) {
    const pageNum = objects.length + 1;
    kids.push(`${pageNum} 0 R`);
    objects.push(
      `<< /Type /Page /Parent 2 0 R /Resources << /Font << /F1 3 0 R >> >> /Contents ${pageNum + 1} 0 R >>`,
    );
    objects.push(streamObject(content));
  }
  objects[1] = `<< /Type /Pages /Kids [${kids.join(" ")}] /Count ${kids.length} >>`;
  return pdfFromObjects(objects);
}

describe("extractPdfText", () => {
  it("reads text per page across a multi-page file", () => {
    const buffer = textPdf([
      "BT /F1 12 Tf 72 720 Td (Hello PDF) Tj ET",
      "BT /F1 12 Tf 72 720 Td [(Second) -250 (page)] TJ ET",
    ]);

    const result = extractPdfText(buffer);

    expect(result.pageCount).toBe(2);
    expect(result.pages[0]).toContain("Hello PDF");
    expect(result.pages[1]).toContain("Second page");
  });

  it("returns empty text for a page with no text layer", () => {
    const buffer = textPdf([
      "BT /F1 12 Tf (Readable) Tj ET",
      "q 100 0 0 100 72 600 cm /Im0 Do Q",
    ]);

    const result = extractPdfText(buffer);

    expect(result.pages[0]).toBe("Readable");
    expect(result.pages[1]).toBe("");
  });

  it("decodes ToUnicode CMaps for CID fonts", () => {
    const cmap = `/CIDInit /ProcSet findresource begin
12 dict begin
begincmap
/CMapName /Test def
1 begincodespacerange
<0000> <FFFF>
endcodespacerange
2 beginbfchar
<0048> <0048>
<0069> <0069>
endbfchar
1 beginbfrange
<0020> <0022> <0020>
endbfrange
endcmap
end
end`;
    const content = zlib.deflateSync(
      Buffer.from("BT /F1 12 Tf <0020004800690021> Tj ET", "latin1"),
    );
    const objects = [
      "<< /Type /Catalog /Pages 2 0 R >>",
      "<< /Type /Pages /Kids [6 0 R] /Count 1 >>",
      "<< /Type /Page /Parent 2 0 R /Resources << /Font << /F1 5 0 R >> >> /Contents 4 0 R >>",
      `<< /Length ${content.length} /Filter /FlateDecode >>\nstream\n${content.toString("latin1")}\nendstream`,
      "<< /Type /Font /Subtype /Type0 /BaseFont /Test /Encoding /Identity-H /ToUnicode 6 0 R >>",
      streamObject(cmap),
    ];

    const result = extractPdfText(pdfFromObjects(objects));

    expect(result.pages[0]).toBe("Hi!");
  });

  it("reads objects held inside an object stream", () => {
    const inner =
      "<< /Type /Page /Parent 2 0 R /Resources << /Font << /F1 5 0 R >> >> /Contents 4 0 R >>";
    const header = `6 0 `;
    const contentOffset = header.length;
    const objStm = zlib.deflateSync(Buffer.from(`${header}${inner}`, "latin1"));
    const content = zlib.deflateSync(
      Buffer.from("BT /F1 12 Tf (Compressed object page) Tj ET", "latin1"),
    );
    const objects = [
      "<< /Type /Catalog /Pages 2 0 R >>",
      "<< /Type /Pages /Kids [6 0 R] /Count 1 >>",
      `<< /Type /ObjStm /N 1 /First ${contentOffset} /Filter /FlateDecode /Length ${objStm.length} >>\nstream\n${objStm.toString("latin1")}\nendstream`,
      `<< /Length ${content.length} /Filter /FlateDecode >>\nstream\n${content.toString("latin1")}\nendstream`,
      "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
    ];

    const result = extractPdfText(pdfFromObjects(objects));

    expect(result.pages[0]).toBe("Compressed object page");
  });

  it("refuses encrypted PDFs with a recovery step", () => {
    const buffer = pdfFromObjects(
      [
        "<< /Type /Catalog /Pages 2 0 R >>",
        "<< /Type /Pages /Kids [] /Count 0 >>",
      ],
      "/Encrypt 9 0 R ",
    );

    expect(() => extractPdfText(buffer)).toThrow(PdfError);
    try {
      extractPdfText(buffer);
    } catch (error) {
      expect((error as PdfError).hint).toContain("decrypt");
    }
  });

  it("rejects a file without a PDF header", () => {
    expect(() => extractPdfText(Buffer.from("not a pdf"))).toThrow(/not a PDF/);
  });
});

describe("parsePageSelection", () => {
  it("defaults to every page", () => {
    expect(parsePageSelection(undefined, 3)).toEqual([1, 2, 3]);
  });

  it("parses numbers, ranges and comma lists", () => {
    expect(parsePageSelection(2, 5)).toEqual([2]);
    expect(parsePageSelection("2-4", 5)).toEqual([2, 3, 4]);
    expect(parsePageSelection("1,3-4", 5)).toEqual([1, 3, 4]);
    expect(parsePageSelection("3,1,3", 5)).toEqual([1, 3]);
  });

  it("refuses values outside the document", () => {
    expect(() => parsePageSelection("0", 3)).toThrow(/outside/);
    expect(() => parsePageSelection("2-9", 3)).toThrow(/outside/);
    expect(() => parsePageSelection("abc", 3)).toThrow(/invalid/);
  });
});

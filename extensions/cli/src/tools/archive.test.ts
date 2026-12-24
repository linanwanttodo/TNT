import * as fs from "node:fs";
import * as os from "node:os";
import * as path from "node:path";
import * as zlib from "node:zlib";

import { archiveTool } from "core/tools/archive.js";
import JSZip from "jszip";
import { afterEach, beforeEach, describe, expect, it } from "vitest";

let dir: string;
const createdTempFiles: string[] = [];

beforeEach(() => {
  dir = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-archive-test-"));
});

afterEach(() => {
  fs.rmSync(dir, { recursive: true, force: true });
  for (const file of createdTempFiles.splice(0)) {
    try {
      fs.rmSync(path.dirname(file), { recursive: true, force: true });
    } catch {
      // The temp dir may already be gone.
    }
  }
});

async function writeZip(name: string, files: Record<string, string | Buffer>) {
  const zip = new JSZip();
  for (const [entry, content] of Object.entries(files)) {
    zip.file(entry, content);
  }
  const data = await zip.generateAsync({ type: "nodebuffer" });
  const file = path.join(dir, name);
  fs.writeFileSync(file, data);
  return file;
}

function tarHeader(name: string, size: number, type = "0"): Buffer {
  const header = Buffer.alloc(512);
  header.write(name, 0, 100, "utf8");
  header.write("0000644\0", 100, "ascii");
  header.write("0000000\0", 108, "ascii");
  header.write("0000000\0", 116, "ascii");
  header.write(`${size.toString(8).padStart(11, "0")}\0`, 124, "ascii");
  header.write("00000000000\0", 136, "ascii");
  header.write("        ", 148, "ascii");
  header.write(type, 156, "ascii");
  header.write("ustar\0", 257, "ascii");
  header.write("00", 263, "ascii");
  let checksum = 0;
  for (const byte of header) checksum += byte;
  header.write(`${checksum.toString(8).padStart(6, "0")}\0 `, 148, "ascii");
  return header;
}

function writeTarGz(name: string, files: Record<string, string | Buffer>) {
  const blocks: Buffer[] = [];
  for (const [entry, content] of Object.entries(files)) {
    const data = Buffer.isBuffer(content) ? content : Buffer.from(content);
    blocks.push(tarHeader(entry, data.length));
    blocks.push(data);
    const padding = (512 - (data.length % 512)) % 512;
    if (padding) blocks.push(Buffer.alloc(padding));
  }
  blocks.push(Buffer.alloc(1024));
  const file = path.join(dir, name);
  fs.writeFileSync(file, zlib.gzipSync(Buffer.concat(blocks)));
  return file;
}

const run = async (args: any) => {
  const result = await archiveTool.run!(args);
  return typeof result === "string" ? result : result.content;
};

describe("Archive", () => {
  it("lists zip entries with sizes", async () => {
    const file = await writeZip("sample.zip", {
      "src/hello.txt": "hello world",
      "data.bin": Buffer.from([1, 2, 3, 4]),
    });

    const output = await run({ filepath: file, action: "list" });

    expect(output).toContain("zip, 3 total");
    expect(output).toContain("src/hello.txt (11 B");
    expect(output).toContain("data.bin (4 B");
  });

  it("extracts a text entry inline", async () => {
    const file = await writeZip("sample.zip", {
      "docs/readme.md": "# Title\nbody text\n",
    });

    const output = await run({
      filepath: file,
      action: "extract",
      entry: "docs/readme.md",
    });

    expect(output).toContain("# Title");
    expect(output).toContain("body text");
  });

  it("writes a binary entry to a temp directory outside the workspace", async () => {
    const file = await writeZip("sample.zip", {
      "img/pixel.png": Buffer.from([0x89, 0x50, 0x4e, 0x47, 0, 1, 2, 3]),
    });

    const output = await run({
      filepath: file,
      action: "extract",
      entry: "img/pixel.png",
    });

    const match = / to (.+?)\. The workspace was not modified/.exec(output);
    expect(match).not.toBeNull();
    const saved = match![1];
    createdTempFiles.push(saved);
    expect(saved.startsWith(os.tmpdir())).toBe(true);
    expect(fs.existsSync(saved)).toBe(true);
    expect(fs.readFileSync(saved)).toEqual(
      Buffer.from([0x89, 0x50, 0x4e, 0x47, 0, 1, 2, 3]),
    );
  });

  it("keeps a traversal entry name inside the temp directory", () => {
    const name = "../../escape.txt";
    const data = Buffer.from([0, 1, 2, 3]);
    const nameBytes = Buffer.from(name, "utf8");
    const local = Buffer.alloc(30);
    local.writeUInt32LE(0x04034b50, 0);
    local.writeUInt16LE(20, 4);
    local.writeUInt16LE(0, 6);
    local.writeUInt16LE(0, 8);
    local.writeUInt32LE(data.length, 18);
    local.writeUInt32LE(data.length, 22);
    local.writeUInt16LE(nameBytes.length, 26);
    const central = Buffer.alloc(46);
    central.writeUInt32LE(0x02014b50, 0);
    central.writeUInt16LE(20, 4);
    central.writeUInt16LE(20, 6);
    central.writeUInt16LE(0, 10);
    central.writeUInt32LE(data.length, 20);
    central.writeUInt32LE(data.length, 24);
    central.writeUInt16LE(nameBytes.length, 28);
    central.writeUInt32LE(0, 42);
    const localPart = Buffer.concat([local, nameBytes, data]);
    const centralPart = Buffer.concat([central, nameBytes]);
    const eocd = Buffer.alloc(22);
    eocd.writeUInt32LE(0x06054b50, 0);
    eocd.writeUInt16LE(1, 8);
    eocd.writeUInt16LE(1, 10);
    eocd.writeUInt32LE(centralPart.length, 12);
    eocd.writeUInt32LE(localPart.length, 16);
    const file = path.join(dir, "evil.zip");
    fs.writeFileSync(file, Buffer.concat([localPart, centralPart, eocd]));

    return run({
      filepath: file,
      action: "extract",
      entry: "../../escape.txt",
    }).then((output) => {
      const match = / to (.+?)\. The workspace was not modified/.exec(output);
      expect(match).not.toBeNull();
      const saved = match![1];
      createdTempFiles.push(saved);
      expect(path.basename(saved)).toBe("escape.txt");
      expect(saved.startsWith(os.tmpdir())).toBe(true);
      expect(fs.existsSync(path.join(dir, "escape.txt"))).toBe(false);
    });
  });

  it("lists and extracts from a tar.gz archive", async () => {
    const file = writeTarGz("bundle.tar.gz", {
      "src/app.ts": "export const app = 1;\n",
      "bin/tool.bin": Buffer.from([0, 1, 2, 3]),
    });

    const list = await run({ filepath: file });
    expect(list).toContain("tar.gz, 2 total");
    expect(list).toContain("src/app.ts");

    const text = await run({
      filepath: file,
      action: "extract",
      entry: "src/app.ts",
    });
    expect(text).toContain("export const app = 1;");
  });

  it("names the missing entry and points at the listing", async () => {
    const file = await writeZip("sample.zip", { "a.txt": "a" });

    const output = await run({
      filepath: file,
      action: "extract",
      entry: "missing.txt",
    });

    expect(output).toContain("not in the archive");
    expect(output).toContain('action="list"');
  });

  it("refuses unsupported formats instead of guessing", async () => {
    const file = path.join(dir, "notes.txt");
    fs.writeFileSync(file, "plain text");

    const output = await run({ filepath: file });

    expect(output).toContain("unsupported archive format");
  });

  it("asks for an entry path when extracting nothing", async () => {
    const file = await writeZip("sample.zip", { "a.txt": "a" });

    const output = await run({ filepath: file, action: "extract" });

    expect(output).toContain("needs an entry path");
  });
});

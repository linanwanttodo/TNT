import * as zlib from "node:zlib";

import { describe, expect, it } from "vitest";

import {
  ArchiveError,
  extractArchiveEntry,
  listArchiveEntries,
} from "./archiveReader.js";

function makeZip(
  name: string,
  compressed: Buffer,
  declaredSize: number,
  method: number,
): Buffer {
  const nameBytes = Buffer.from(name, "utf8");
  const local = Buffer.alloc(30);
  local.writeUInt32LE(0x04034b50, 0);
  local.writeUInt16LE(20, 4);
  local.writeUInt16LE(0, 6);
  local.writeUInt16LE(method, 8);
  local.writeUInt32LE(0, 14);
  local.writeUInt32LE(compressed.length, 18);
  local.writeUInt32LE(declaredSize, 22);
  local.writeUInt16LE(nameBytes.length, 26);
  local.writeUInt16LE(0, 28);

  const central = Buffer.alloc(46);
  central.writeUInt32LE(0x02014b50, 0);
  central.writeUInt16LE(20, 4);
  central.writeUInt16LE(20, 6);
  central.writeUInt16LE(0, 8);
  central.writeUInt16LE(method, 10);
  central.writeUInt32LE(0, 16);
  central.writeUInt32LE(compressed.length, 20);
  central.writeUInt32LE(declaredSize, 24);
  central.writeUInt16LE(nameBytes.length, 28);
  central.writeUInt16LE(0, 30);
  central.writeUInt16LE(0, 32);
  central.writeUInt32LE(0, 42);

  const directoryOffset = local.length + nameBytes.length + compressed.length;
  const directory = Buffer.concat([central, nameBytes]);

  const eocd = Buffer.alloc(22);
  eocd.writeUInt32LE(0x06054b50, 0);
  eocd.writeUInt16LE(1, 10);
  eocd.writeUInt16LE(1, 8);
  eocd.writeUInt32LE(directory.length, 12);
  eocd.writeUInt32LE(directoryOffset, 16);

  return Buffer.concat([local, nameBytes, compressed, directory, eocd]);
}

describe("archiveReader limits", () => {
  it("refuses a zip entry whose inflated size exceeds the extraction cap", () => {
    const inflated = Buffer.alloc(1024 * 1024, 0x61);
    const compressed = zlib.deflateRawSync(inflated);
    const zip = makeZip("bomb.txt", compressed, 10, 8);
    expect(() => extractArchiveEntry(zip, "zip", "bomb.txt", 1024)).toThrow(
      ArchiveError,
    );
  });

  it("extracts a normal deflated entry within the cap", () => {
    const content = Buffer.from("hello archive\n");
    const zip = makeZip(
      "note.txt",
      zlib.deflateRawSync(content),
      content.length,
      8,
    );
    expect(extractArchiveEntry(zip, "zip", "note.txt", 1024).toString()).toBe(
      "hello archive\n",
    );
  });

  it("refuses a truncated tar entry instead of losing it", () => {
    const header = Buffer.alloc(512);
    header.write("truncated.txt", 0, "latin1");
    header.write("00000004000\0", 124, "latin1");
    header[156] = "0".charCodeAt(0);
    const tar = Buffer.concat([header, Buffer.alloc(64)]);
    expect(() => listArchiveEntries(tar, "tar")).toThrow(ArchiveError);
  });

  it("lists a well-formed tar entry", () => {
    const content = Buffer.from("data");
    const header = Buffer.alloc(512);
    header.write("file.txt", 0, "latin1");
    header.write("00000000004\0", 124, "latin1");
    header[156] = "0".charCodeAt(0);
    const tar = Buffer.concat([header, content, Buffer.alloc(512)]);
    const entries = listArchiveEntries(tar, "tar");
    expect(entries).toHaveLength(1);
    expect(entries[0].name).toBe("file.txt");
    expect(entries[0].size).toBe(4);
  });
});

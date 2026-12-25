import * as path from "node:path";
import * as zlib from "node:zlib";

/**
 * Small archive reader for zip and tar (gzip-compressed or plain). The zip
 * path reads the central directory and inflates one entry with zlib, and the
 * tar path walks the 512-byte headers, including GNU/PAX long names; neither
 * needs a third-party archive library or a subprocess.
 */

export type ArchiveFormat = "zip" | "tar" | "tar.gz";

export interface ArchiveEntry {
  name: string;
  size: number;
  compressedSize: number;
  directory: boolean;
  modified?: string;
}

export class ArchiveError extends Error {
  constructor(
    message: string,
    readonly hint?: string,
  ) {
    super(message);
    this.name = "ArchiveError";
  }
}

export function archiveError(message: string, hint?: string): ArchiveError {
  return new ArchiveError(message, hint);
}

const ZIP_LOCAL_SIGNATURE = 0x04034b50;
const ZIP_CENTRAL_SIGNATURE = 0x02014b50;
const ZIP_EOCD_SIGNATURE = 0x06054b50;

/** Hard ceiling on any decompressed stream, independent of declared sizes. */
export const MAX_DECOMPRESSED_BYTES = 256 * 1024 * 1024;

interface ZipRecord extends ArchiveEntry {
  method: number;
  localOffset: number;
  flags: number;
}

function decodeZipName(bytes: Buffer, utf8Flag: boolean): string {
  if (utf8Flag) return bytes.toString("utf8");
  try {
    return new TextDecoder("utf-8", { fatal: true }).decode(bytes);
  } catch {
    return bytes.toString("latin1");
  }
}

function readZipDirectory(buffer: Buffer): ZipRecord[] {
  const minOffset = Math.max(0, buffer.length - 65_557);
  let eocd = -1;
  for (let offset = buffer.length - 22; offset >= minOffset; offset--) {
    if (buffer.readUInt32LE(offset) === ZIP_EOCD_SIGNATURE) {
      eocd = offset;
      break;
    }
  }
  if (eocd === -1) {
    throw archiveError("zip end-of-central-directory record was not found");
  }
  const entryCount = buffer.readUInt16LE(eocd + 10);
  const directorySize = buffer.readUInt32LE(eocd + 12);
  const directoryOffset = buffer.readUInt32LE(eocd + 16);
  if (
    entryCount === 0xffff ||
    directoryOffset === 0xffffffff ||
    directorySize === 0xffffffff
  ) {
    throw archiveError(
      "ZIP64 archives are not supported by this reader",
      "use `unzip -l` and `unzip -p` in Bash for this archive",
    );
  }
  if (directoryOffset + directorySize > buffer.length) {
    throw archiveError("zip central directory points past the end of the file");
  }
  const records: ZipRecord[] = [];
  let offset = directoryOffset;
  for (let i = 0; i < entryCount; i++) {
    if (offset + 46 > buffer.length) break;
    if (buffer.readUInt32LE(offset) !== ZIP_CENTRAL_SIGNATURE) break;
    const flags = buffer.readUInt16LE(offset + 8);
    const method = buffer.readUInt16LE(offset + 10);
    const dosTime = buffer.readUInt16LE(offset + 12);
    const dosDate = buffer.readUInt16LE(offset + 14);
    const compressedSize = buffer.readUInt32LE(offset + 20);
    const size = buffer.readUInt32LE(offset + 24);
    const nameLength = buffer.readUInt16LE(offset + 28);
    const extraLength = buffer.readUInt16LE(offset + 30);
    const commentLength = buffer.readUInt16LE(offset + 32);
    const localOffset = buffer.readUInt32LE(offset + 42);
    const nameBytes = buffer.subarray(offset + 46, offset + 46 + nameLength);
    const name = decodeZipName(nameBytes, (flags & 0x800) !== 0);
    const year = ((dosDate >> 9) & 0x7f) + 1980;
    const month = (dosDate >> 5) & 0x0f;
    const day = dosDate & 0x1f;
    const hour = (dosTime >> 11) & 0x1f;
    const minute = (dosTime >> 5) & 0x3f;
    records.push({
      name,
      size,
      compressedSize,
      directory: name.endsWith("/"),
      method,
      localOffset,
      flags,
      modified:
        month >= 1 && day >= 1
          ? `${year}-${String(month).padStart(2, "0")}-${String(day).padStart(2, "0")} ${String(hour).padStart(2, "0")}:${String(minute).padStart(2, "0")}`
          : undefined,
    });
    offset += 46 + nameLength + extraLength + commentLength;
  }
  return records;
}

function readZipEntry(
  buffer: Buffer,
  record: ZipRecord,
  maxBytes?: number,
): Buffer {
  if (record.flags & 0x1) {
    throw archiveError(
      `entry "${record.name}" is encrypted`,
      "unlock the archive first, or extract it with `unzip` in Bash",
    );
  }
  if (record.localOffset + 30 > buffer.length) {
    throw archiveError(
      `entry "${record.name}" points past the end of the file`,
    );
  }
  if (buffer.readUInt32LE(record.localOffset) !== ZIP_LOCAL_SIGNATURE) {
    throw archiveError(`entry "${record.name}" has no valid local file header`);
  }
  const nameLength = buffer.readUInt16LE(record.localOffset + 26);
  const extraLength = buffer.readUInt16LE(record.localOffset + 28);
  const dataStart = record.localOffset + 30 + nameLength + extraLength;
  const compressed = buffer.subarray(
    dataStart,
    dataStart + record.compressedSize,
  );
  const limit = Math.min(
    maxBytes ?? MAX_DECOMPRESSED_BYTES,
    MAX_DECOMPRESSED_BYTES,
  );
  if (record.method === 0) {
    if (compressed.length > limit) {
      throw archiveError(
        `entry "${record.name}" is too large to extract (${compressed.length} bytes)`,
        "extract it with `unzip -p` or `tar -xOf` in Bash and inspect only the part you need",
      );
    }
    return Buffer.from(compressed);
  }
  if (record.method === 8) {
    let inflated: Buffer;
    try {
      inflated = zlib.inflateRawSync(compressed, {
        maxOutputLength: limit,
      });
    } catch (error) {
      throw archiveError(
        `entry "${record.name}" could not be inflated: ${error instanceof Error ? error.message : String(error)}`,
        "the entry is corrupt or expands past the extraction limit; extract it with `unzip -p` in Bash",
      );
    }
    if (inflated.length > limit) {
      throw archiveError(
        `entry "${record.name}" is too large to extract (${inflated.length} bytes)`,
        "extract it with `unzip -p` or `tar -xOf` in Bash and inspect only the part you need",
      );
    }
    return inflated;
  }
  throw archiveError(
    `entry "${record.name}" uses unsupported zip compression method ${record.method}`,
    "extract it with `unzip` in Bash",
  );
}

function isTarHeaderBlock(block: Buffer): boolean {
  if (block.length < 512) return false;
  let nonZero = 0;
  for (let i = 0; i < 512; i++) {
    if (block[i] !== 0) nonZero++;
  }
  return nonZero > 0;
}

function readTarNumber(field: Buffer): number {
  if (field[0] & 0x80) {
    // GNU base-256 encoding for large sizes.
    let value = 0;
    for (let i = 1; i < field.length; i++) {
      value = value * 256 + field[i];
      if (!Number.isFinite(value)) break;
    }
    return value;
  }
  const text = field.toString("latin1").replace(/\0.*$/, "").trim();
  if (!text) return 0;
  const parsed = Number.parseInt(text, 8);
  return Number.isFinite(parsed) ? parsed : 0;
}

function parsePaxRecords(data: Buffer): Map<string, string> {
  const fields = new Map<string, string>();
  let offset = 0;
  while (offset < data.length) {
    const space = data.indexOf(0x20, offset);
    if (space === -1) break;
    const length = Number(data.subarray(offset, space).toString("latin1"));
    if (!Number.isFinite(length) || length <= 0) break;
    const record = data.subarray(space + 1, offset + length);
    const text = record.toString("utf8").replace(/\n$/, "");
    const equals = text.indexOf("=");
    if (equals !== -1) {
      fields.set(text.slice(0, equals), text.slice(equals + 1));
    }
    offset += length;
  }
  return fields;
}

interface TarRecord extends ArchiveEntry {
  localOffset: number;
  dataOffset: number;
}

function gunzipTarInput(compressed: Buffer, maxBytes?: number): Buffer {
  if (
    compressed.length < 2 ||
    compressed[0] !== 0x1f ||
    compressed[1] !== 0x8b
  ) {
    return compressed;
  }
  const limit = Math.min(
    maxBytes ?? MAX_DECOMPRESSED_BYTES,
    MAX_DECOMPRESSED_BYTES,
  );
  try {
    return zlib.gunzipSync(compressed, { maxOutputLength: limit });
  } catch (error) {
    throw archiveError(
      `gzip stream could not be decompressed: ${error instanceof Error ? error.message : String(error)}`,
      "the stream is corrupt or expands past the archive limit; extract it with `tar -xOf` in Bash",
    );
  }
}

function readTarDirectory(compressed: Buffer, maxBytes?: number): TarRecord[] {
  const buffer = gunzipTarInput(compressed, maxBytes);
  const records: TarRecord[] = [];
  let offset = 0;
  let pendingLongName: string | undefined;
  let pendingPaxPath: string | undefined;
  while (offset + 512 <= buffer.length) {
    const header = buffer.subarray(offset, offset + 512);
    if (!isTarHeaderBlock(header)) {
      const next = buffer.subarray(
        offset,
        Math.min(offset + 1024, buffer.length),
      );
      if (!isTarHeaderBlock(next)) break;
      offset += 512;
      continue;
    }
    const nameField = header
      .subarray(0, 100)
      .toString("latin1")
      .replace(/\0.*$/, "");
    const prefix = header
      .subarray(345, 500)
      .toString("latin1")
      .replace(/\0.*$/, "");
    const size = readTarNumber(header.subarray(124, 136));
    const mtime = readTarNumber(header.subarray(136, 148));
    const typeflag = String.fromCharCode(header[156] || 0x30);
    const dataOffset = offset + 512;
    const padded = Math.ceil(Math.max(0, size) / 512) * 512;
    if (dataOffset + padded > buffer.length) {
      throw archiveError(
        `tar entry "${nameField}" is truncated`,
        "the archive ends before the entry does; re-download or re-create it",
      );
    }
    const dataLength = Math.max(0, Math.min(size, buffer.length - dataOffset));

    if (typeflag === "L" || typeflag === "K") {
      pendingLongName =
        typeflag === "L"
          ? buffer
              .subarray(dataOffset, dataOffset + dataLength)
              .toString("utf8")
              .replace(/\0.*$/, "")
          : pendingLongName;
      offset = dataOffset + padded;
      continue;
    }
    if (typeflag === "x") {
      const pax = parsePaxRecords(
        buffer.subarray(dataOffset, dataOffset + dataLength),
      );
      if (pax.has("path")) pendingPaxPath = pax.get("path");
      offset = dataOffset + padded;
      continue;
    }
    if (typeflag === "g") {
      offset = dataOffset + padded;
      continue;
    }
    const name =
      pendingPaxPath ??
      pendingLongName ??
      (prefix ? `${prefix}/${nameField}` : nameField);
    pendingLongName = undefined;
    pendingPaxPath = undefined;
    const directory = typeflag === "5";
    records.push({
      name,
      size: dataLength,
      compressedSize: 0,
      directory,
      localOffset: dataOffset,
      dataOffset,
      modified: mtime > 0 ? new Date(mtime * 1000).toISOString() : undefined,
    });
    offset = dataOffset + padded;
  }
  return records;
}

export function detectArchiveFormat(
  filepath: string,
  buffer: Buffer,
): ArchiveFormat | undefined {
  const lower = filepath.toLowerCase();
  if (buffer.length >= 4 && buffer.readUInt32LE(0) === ZIP_LOCAL_SIGNATURE) {
    return "zip";
  }
  if (buffer.length >= 2 && buffer[0] === 0x1f && buffer[1] === 0x8b) {
    return "tar.gz";
  }
  if (lower.endsWith(".zip")) return "zip";
  if (lower.endsWith(".tar.gz") || lower.endsWith(".tgz")) return "tar.gz";
  if (lower.endsWith(".tar")) return "tar";
  if (
    buffer.length >= 263 &&
    buffer.subarray(257, 262).toString("latin1") === "ustar"
  ) {
    return "tar";
  }
  return undefined;
}

export function listArchiveEntries(
  buffer: Buffer,
  format: ArchiveFormat,
): ArchiveEntry[] {
  if (format === "zip") {
    return readZipDirectory(buffer).map(
      ({ name, size, compressedSize, directory, modified }) => ({
        name,
        size,
        compressedSize,
        directory,
        modified,
      }),
    );
  }
  return readTarDirectory(buffer, MAX_DECOMPRESSED_BYTES).map(
    ({ name, size, compressedSize, directory, modified }) => ({
      name,
      size,
      compressedSize,
      directory,
      modified,
    }),
  );
}

export function extractArchiveEntry(
  buffer: Buffer,
  format: ArchiveFormat,
  entryName: string,
  maxBytes?: number,
): Buffer {
  const wanted = entryName.replace(/^\.\//, "");
  if (format === "zip") {
    const records = readZipDirectory(buffer);
    const record = records.find(
      (candidate) => candidate.name === entryName || candidate.name === wanted,
    );
    if (!record) {
      throw archiveError(`entry "${entryName}" is not in the archive`);
    }
    if (record.directory) {
      throw archiveError(`"${entryName}" is a directory, not a file`);
    }
    if (maxBytes !== undefined && record.size > maxBytes) {
      throw archiveError(
        `entry "${entryName}" is too large to extract (${record.size} bytes)`,
        "extract it with `unzip -p` or `tar -xOf` in Bash and inspect only the part you need",
      );
    }
    return readZipEntry(buffer, record, maxBytes);
  }
  const raw = gunzipTarInput(buffer, MAX_DECOMPRESSED_BYTES);
  const records = readTarDirectory(raw);
  const record = records.find(
    (candidate) =>
      !candidate.directory &&
      (candidate.name === entryName || candidate.name === wanted),
  );
  if (!record) {
    throw archiveError(`entry "${entryName}" is not in the archive`);
  }
  if (maxBytes !== undefined && record.size > maxBytes) {
    throw archiveError(
      `entry "${entryName}" is too large to extract (${record.size} bytes)`,
      "extract it with `unzip -p` or `tar -xOf` in Bash and inspect only the part you need",
    );
  }
  return Buffer.from(
    raw.subarray(record.dataOffset, record.dataOffset + record.size),
  );
}

/** A temp path for a binary entry; the workspace is never touched. */
export function safeTempEntryName(entryName: string): string {
  const base = path.basename(entryName.replace(/\\/g, "/"));
  const cleaned = base.replace(/[^\w.\-]+/g, "_").replace(/^\.+/, "");
  return cleaned || "entry";
}

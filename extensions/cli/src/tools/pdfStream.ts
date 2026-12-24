import * as zlib from "node:zlib";

import {
  isNameLike,
  type PdfDict,
  type PdfObject,
  type PdfValue,
} from "./pdfValue.js";

function normalizeFilters(filter: PdfValue | undefined): string[] {
  if (!filter) return [];
  if (Array.isArray(filter)) {
    const names: string[] = [];
    for (const item of filter) {
      if (isNameLike(item)) names.push(item.name);
    }
    return names;
  }
  if (isNameLike(filter)) return [filter.name];
  return [];
}

function inflate(data: Buffer): Buffer {
  try {
    return zlib.inflateSync(data);
  } catch {
    try {
      return zlib.inflateRawSync(data);
    } catch {
      return zlib.inflateSync(data, {
        finishFlush: zlib.constants.Z_SYNC_FLUSH,
      });
    }
  }
}

function decodeAsciiHex(data: Buffer): Buffer {
  const hex = data
    .toString("latin1")
    .replace(/>.*$/s, "")
    .replace(/[^0-9a-fA-F]/g, "");
  return Buffer.from(hex.length % 2 ? `${hex}0` : hex, "hex");
}

function decodeAscii85(data: Buffer): Buffer {
  const text = data.toString("latin1").replace(/\s/g, "");
  const end = text.indexOf("~>");
  const body = (end === -1 ? text : text.slice(0, end)).replace(/^<~/, "");
  const out: number[] = [];
  let tuple: number[] = [];
  for (const ch of body) {
    if (ch === "z" && tuple.length === 0) {
      out.push(0, 0, 0, 0);
      continue;
    }
    const code = ch.charCodeAt(0) - 33;
    if (code < 0 || code > 84) continue;
    tuple.push(code);
    if (tuple.length === 5) {
      const value = tuple.reduce((total, digit) => total * 85 + digit, 0);
      out.push(
        (value >>> 24) & 0xff,
        (value >>> 16) & 0xff,
        (value >>> 8) & 0xff,
        value & 0xff,
      );
      tuple = [];
    }
  }
  if (tuple.length > 0) {
    const count = tuple.length;
    while (tuple.length < 5) tuple.push(84);
    const value = tuple.reduce((total, digit) => total * 85 + digit, 0);
    const bytes = [
      (value >>> 24) & 0xff,
      (value >>> 16) & 0xff,
      (value >>> 8) & 0xff,
      value & 0xff,
    ];
    out.push(...bytes.slice(0, count - 1));
  }
  return Buffer.from(out);
}

function predictorByte(
  type: number,
  row: Buffer,
  previous: Buffer,
  index: number,
  bytesPerPixel: number,
): number {
  const left = index >= bytesPerPixel ? row[index - bytesPerPixel] : 0;
  const up = previous[index] ?? 0;
  const upLeft =
    index >= bytesPerPixel ? (previous[index - bytesPerPixel] ?? 0) : 0;
  if (type === 1) return (row[index] + left) & 0xff;
  if (type === 2) return (row[index] + up) & 0xff;
  if (type === 3) return (row[index] + Math.floor((left + up) / 2)) & 0xff;
  if (type === 4) {
    const p = left + up - upLeft;
    const pa = Math.abs(p - left);
    const pb = Math.abs(p - up);
    const pc = Math.abs(p - upLeft);
    const prediction = pa <= pb && pa <= pc ? left : pb <= pc ? up : upLeft;
    return (row[index] + prediction) & 0xff;
  }
  return row[index];
}

function applyPredictor(data: Buffer, parms: PdfDict): Buffer {
  const predictor = typeof parms.Predictor === "number" ? parms.Predictor : 1;
  if (predictor < 10) return data;
  const columns = typeof parms.Columns === "number" ? parms.Columns : 1;
  const colors = typeof parms.Colors === "number" ? parms.Colors : 1;
  const bits =
    typeof parms.BitsPerComponent === "number" ? parms.BitsPerComponent : 8;
  const bytesPerPixel = Math.max(1, Math.ceil((colors * bits) / 8));
  const rowLength = Math.ceil((columns * colors * bits) / 8) + 1;
  const out: Buffer[] = [];
  let previous = Buffer.alloc(rowLength - 1);
  for (let offset = 0; offset + 1 <= data.length; offset += rowLength) {
    const type = data[offset];
    const source = data.subarray(
      offset + 1,
      Math.min(offset + rowLength, data.length),
    );
    const row = Buffer.alloc(rowLength - 1);
    source.copy(row);
    for (let i = 0; i < row.length; i++) {
      row[i] = predictorByte(type, row, previous, i, bytesPerPixel);
    }
    out.push(row);
    previous = row;
  }
  return Buffer.concat(out);
}

export function decodeStream(obj: PdfObject): Buffer {
  const dict = obj.value;
  if (!obj.stream) return Buffer.alloc(0);
  if (typeof dict !== "object" || Array.isArray(dict) || dict === null) {
    return obj.stream;
  }
  const filters = normalizeFilters((dict as PdfDict).Filter);
  let data = obj.stream;
  for (const filter of filters) {
    try {
      if (filter === "FlateDecode" || filter === "Fl") {
        data = inflate(data);
      } else if (filter === "ASCIIHexDecode" || filter === "AHx") {
        data = decodeAsciiHex(data);
      } else if (filter === "ASCII85Decode" || filter === "A85") {
        data = decodeAscii85(data);
      } else {
        return Buffer.alloc(0);
      }
    } catch {
      return Buffer.alloc(0);
    }
    const parms = (dict as PdfDict).DecodeParms;
    if (parms && !Array.isArray(parms) && typeof parms === "object") {
      data = applyPredictor(data, parms as PdfDict);
    }
  }
  return data;
}

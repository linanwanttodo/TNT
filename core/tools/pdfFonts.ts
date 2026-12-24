import { decodeStream } from "./pdfStream.js";
import {
  dictOf,
  isName,
  isNameLike,
  resolveObject,
  resolveValue,
  type PdfDict,
  type PdfObject,
  type PdfValue,
} from "./pdfValue.js";

export interface FontDecoder {
  codeLength: number;
  decode(bytes: Buffer): string;
}

interface ToUnicodeMap {
  map: Map<string, string>;
  codeLength: number;
}

const GLYPH_NAMES: Record<string, string> = {
  space: " ",
  exclam: "!",
  quotedbl: '"',
  numbersign: "#",
  dollar: "$",
  percent: "%",
  ampersand: "&",
  quotesingle: "'",
  parenleft: "(",
  parenright: ")",
  asterisk: "*",
  plus: "+",
  comma: ",",
  hyphen: "-",
  period: ".",
  slash: "/",
  zero: "0",
  one: "1",
  two: "2",
  three: "3",
  four: "4",
  five: "5",
  six: "6",
  seven: "7",
  eight: "8",
  nine: "9",
  colon: ":",
  semicolon: ";",
  less: "<",
  equal: "=",
  greater: ">",
  question: "?",
  at: "@",
  bracketleft: "[",
  backslash: "\\",
  bracketright: "]",
  asciicircum: "^",
  underscore: "_",
  grave: "`",
  braceleft: "{",
  bar: "|",
  braceright: "}",
  asciitilde: "~",
  quoteleft: "\u2018",
  quoteright: "\u2019",
  quotedblleft: "\u201c",
  quotedblright: "\u201d",
  endash: "\u2013",
  emdash: "\u2014",
  bullet: "\u2022",
  ellipsis: "\u2026",
  fi: "fi",
  fl: "fl",
  ff: "ff",
  ffi: "ffi",
  ffl: "ffl",
  nbspace: " ",
};

const CP1252: Record<number, number> = {
  0x80: 0x20ac,
  0x82: 0x201a,
  0x83: 0x0192,
  0x84: 0x201e,
  0x85: 0x2026,
  0x86: 0x2020,
  0x87: 0x2021,
  0x88: 0x02c6,
  0x89: 0x2030,
  0x8a: 0x0160,
  0x8b: 0x2039,
  0x8c: 0x0152,
  0x8e: 0x017d,
  0x91: 0x2018,
  0x92: 0x2019,
  0x93: 0x201c,
  0x94: 0x201d,
  0x95: 0x2022,
  0x96: 0x2013,
  0x97: 0x2014,
  0x98: 0x02dc,
  0x99: 0x2122,
  0x9a: 0x0161,
  0x9b: 0x203a,
  0x9c: 0x0153,
  0x9e: 0x017e,
  0x9f: 0x0178,
};

function glyphNameToUnicode(name: string): string | undefined {
  if (name.length === 1) return name;
  if (GLYPH_NAMES[name]) return GLYPH_NAMES[name];
  const uni = /^uni([0-9A-Fa-f]{4})$/.exec(name);
  if (uni) return String.fromCharCode(parseInt(uni[1], 16));
  const u = /^u([0-9A-Fa-f]{4,6})$/.exec(name);
  if (u) return String.fromCodePoint(parseInt(u[1], 16));
  return undefined;
}

function winAnsiChar(byte: number): string {
  return String.fromCharCode(CP1252[byte] ?? byte);
}

function decodeUtf16Be(hex: string): string {
  const bytes = Buffer.from(hex.length % 2 ? `${hex}0` : hex, "hex");
  let out = "";
  for (let i = 0; i + 1 < bytes.length; i += 2) {
    out += String.fromCharCode((bytes[i] << 8) | bytes[i + 1]);
  }
  if (bytes.length === 1) out += String.fromCharCode(bytes[0]);
  return out;
}

function codeKey(code: number, width: number): string {
  return code.toString(16).toUpperCase().padStart(width, "0");
}

function parseCodeSpaces(text: string): number {
  let codeLength = 1;
  const pattern = /begincodespacerange([\s\S]*?)endcodespacerange/g;
  let match: RegExpExecArray | null;
  while ((match = pattern.exec(text))) {
    const pair = /<([0-9A-Fa-f]+)>\s*<([0-9A-Fa-f]+)>/.exec(match[1]);
    if (pair) codeLength = Math.max(1, Math.ceil(pair[1].length / 2));
  }
  return codeLength;
}

function parseBfChar(
  text: string,
  map: Map<string, string>,
  currentCodeLength: number,
): number {
  let codeLength = currentCodeLength;
  const blocks = /beginbfchar([\s\S]*?)endbfchar/g;
  let match: RegExpExecArray | null;
  while ((match = blocks.exec(text))) {
    const pairRe = /<([0-9A-Fa-f]+)>\s*<([0-9A-Fa-f]*)>/g;
    let pair: RegExpExecArray | null;
    while ((pair = pairRe.exec(match[1]))) {
      codeLength = Math.max(codeLength, Math.ceil(pair[1].length / 2));
      map.set(pair[1].toUpperCase(), decodeUtf16Be(pair[2]));
    }
  }
  return codeLength;
}

function addRangeMap(
  map: Map<string, string>,
  lo: number,
  hi: number,
  width: number,
  target: string,
): void {
  const isArray = target.startsWith("[");
  const items = isArray
    ? [...target.matchAll(/<([0-9A-Fa-f]*)>/g)].map((item) => item[1])
    : [];
  const baseBytes = isArray
    ? Buffer.alloc(0)
    : Buffer.from(target.length % 2 ? `${target}0` : target, "hex");
  for (let code = lo; code <= hi; code++) {
    let value: string;
    if (isArray) {
      const item = items[code - lo];
      if (item === undefined) break;
      value = decodeUtf16Be(item);
    } else {
      const bytes = Buffer.from(baseBytes);
      let carry = code - lo;
      for (let i = bytes.length - 1; i >= 0 && carry > 0; i--) {
        const next = bytes[i] + carry;
        bytes[i] = next & 0xff;
        carry = next >> 8;
      }
      value = decodeUtf16Be(bytes.toString("hex"));
    }
    map.set(codeKey(code, width), value);
  }
}

function parseBfRange(
  text: string,
  map: Map<string, string>,
  currentCodeLength: number,
): number {
  let codeLength = currentCodeLength;
  const blocks = /beginbfrange([\s\S]*?)endbfrange/g;
  let match: RegExpExecArray | null;
  while ((match = blocks.exec(text))) {
    const rangeRe =
      /<([0-9A-Fa-f]+)>\s*<([0-9A-Fa-f]+)>\s*(?:<([0-9A-Fa-f]*)>|\[([\s\S]*?)\])/g;
    let range: RegExpExecArray | null;
    while ((range = rangeRe.exec(match[1]))) {
      const lo = parseInt(range[1], 16);
      const hi = parseInt(range[2], 16);
      codeLength = Math.max(codeLength, Math.ceil(range[1].length / 2));
      if (hi < lo || hi - lo > 65_535) continue;
      addRangeMap(
        map,
        lo,
        hi,
        range[1].length,
        range[4] === undefined ? (range[3] ?? "") : `[${range[4]}]`,
      );
    }
  }
  return codeLength;
}

function parseToUnicode(data: Buffer): ToUnicodeMap {
  const text = data.toString("latin1");
  const map = new Map<string, string>();
  let codeLength = parseCodeSpaces(text);
  codeLength = parseBfChar(text, map, codeLength);
  codeLength = parseBfRange(text, map, codeLength);
  return { map, codeLength };
}

function parseDifferences(
  encodingDict: PdfDict,
  objects: Map<number, PdfObject>,
): Map<number, string> {
  const differences = new Map<number, string>();
  const diffs = resolveValue(objects, encodingDict.Differences);
  if (Array.isArray(diffs)) {
    let code = 0;
    for (const item of diffs) {
      if (typeof item === "number") {
        code = item;
      } else if (isNameLike(item)) {
        const ch = glyphNameToUnicode(item.name);
        if (ch !== undefined) differences.set(code, ch);
        code++;
      }
    }
  }
  return differences;
}

export function buildFontDecoder(
  objects: Map<number, PdfObject>,
  fontValue: PdfValue | undefined,
): FontDecoder {
  const fontDict = dictOf(resolveValue(objects, fontValue));
  let toUnicode: ToUnicodeMap | undefined;
  let codeLength = 1;
  let differences = new Map<number, string>();
  if (fontDict) {
    if (isName(fontDict.Subtype, "Type0")) codeLength = 2;
    const toUnicodeObj = resolveObject(objects, fontDict.ToUnicode);
    if (toUnicodeObj?.stream) {
      toUnicode = parseToUnicode(decodeStream(toUnicodeObj));
      codeLength = toUnicode.codeLength;
    }
    const encodingDict = dictOf(resolveValue(objects, fontDict.Encoding));
    if (encodingDict) {
      differences = parseDifferences(encodingDict, objects);
    }
  }
  return {
    codeLength,
    decode(bytes: Buffer): string {
      let out = "";
      for (let i = 0; i < bytes.length; i += codeLength) {
        const chunk = bytes.subarray(i, i + codeLength);
        if (chunk.length === 0) break;
        const mapped = toUnicode?.map.get(chunk.toString("hex").toUpperCase());
        if (mapped !== undefined) {
          out += mapped;
        } else if (codeLength === 1) {
          out += differences.get(chunk[0]) ?? winAnsiChar(chunk[0]);
        } else {
          // A CID glyph with no ToUnicode entry has no known character; a
          // replacement marker keeps the position without inventing letters.
          out += "\ufffd";
        }
      }
      return out;
    },
  };
}

export const LATIN1_FALLBACK: FontDecoder = {
  codeLength: 1,
  decode(bytes: Buffer): string {
    let out = "";
    for (const byte of bytes) out += winAnsiChar(byte);
    return out;
  },
};

export type PdfName = { name: string };
export type PdfRef = { ref: number };
export type PdfValue =
  number | boolean | null | Buffer | PdfName | PdfRef | PdfValue[] | PdfDict;
export interface PdfDict {
  [key: string]: PdfValue;
}

export interface PdfObject {
  value: PdfValue;
  stream?: Buffer;
}

export const PDF_WHITESPACE = new Set([0x00, 0x09, 0x0a, 0x0c, 0x0d, 0x20]);
export const PDF_DELIMITERS = new Set([
  0x28, 0x29, 0x3c, 0x3e, 0x5b, 0x5d, 0x7b, 0x7d, 0x2f, 0x25,
]);

export function isNameLike(value: unknown): value is PdfName {
  return (
    typeof value === "object" &&
    value !== null &&
    "name" in (value as PdfName) &&
    typeof (value as PdfName).name === "string"
  );
}

export function isName(value: unknown, name: string): boolean {
  return isNameLike(value) && value.name === name;
}

export function dictOf(value: PdfValue | undefined): PdfDict | undefined {
  if (
    value &&
    typeof value === "object" &&
    !Array.isArray(value) &&
    !(value instanceof Buffer) &&
    !isNameLike(value) &&
    !("ref" in value)
  ) {
    return value as PdfDict;
  }
  return undefined;
}

export function resolveValue(
  objects: Map<number, PdfObject>,
  value: PdfValue | undefined,
): PdfValue | undefined {
  if (
    value &&
    typeof value === "object" &&
    !Array.isArray(value) &&
    !(value instanceof Buffer) &&
    "ref" in value
  ) {
    return objects.get((value as PdfRef).ref)?.value;
  }
  return value;
}

export function resolveObject(
  objects: Map<number, PdfObject>,
  value: PdfValue | undefined,
): PdfObject | undefined {
  if (
    value &&
    typeof value === "object" &&
    !Array.isArray(value) &&
    !(value instanceof Buffer) &&
    "ref" in value
  ) {
    return objects.get((value as PdfRef).ref);
  }
  return undefined;
}

export class ValueParser {
  constructor(
    private readonly text: string,
    public pos: number,
  ) {}

  private skipWhitespaceAndComments(): void {
    while (this.pos < this.text.length) {
      const code = this.text.charCodeAt(this.pos);
      if (PDF_WHITESPACE.has(code)) {
        this.pos++;
        continue;
      }
      if (code === 0x25) {
        while (
          this.pos < this.text.length &&
          this.text.charCodeAt(this.pos) !== 0x0a &&
          this.text.charCodeAt(this.pos) !== 0x0d
        ) {
          this.pos++;
        }
        continue;
      }
      break;
    }
  }

  parseValue(): PdfValue {
    this.skipWhitespaceAndComments();
    if (this.pos >= this.text.length) return null;
    const ch = this.text[this.pos];
    if (ch === "<") {
      return this.text[this.pos + 1] === "<"
        ? this.parseDict()
        : this.parseHexString();
    }
    if (ch === "[") return this.parseArray();
    if (ch === "(") return this.parseLiteralString();
    if (ch === "/") return this.parseName();
    if (ch === "]") {
      this.pos++;
      return null;
    }
    return this.parseNumberOrKeyword();
  }

  private parseDict(): PdfDict {
    this.pos += 2;
    const dict: PdfDict = {};
    while (this.pos < this.text.length) {
      this.skipWhitespaceAndComments();
      if (this.text.startsWith(">>", this.pos)) {
        this.pos += 2;
        break;
      }
      if (this.text[this.pos] !== "/") {
        this.pos++;
        continue;
      }
      const key = this.parseName().name;
      if (this.text.startsWith(">>", this.pos)) {
        dict[key] = null;
        continue;
      }
      dict[key] = this.parseValue();
    }
    return dict;
  }

  private parseArray(): PdfValue[] {
    this.pos++;
    const items: PdfValue[] = [];
    while (this.pos < this.text.length) {
      this.skipWhitespaceAndComments();
      if (this.text[this.pos] === "]") {
        this.pos++;
        break;
      }
      items.push(this.parseValue());
    }
    return items;
  }

  private parseName(): PdfName {
    this.pos++;
    let name = "";
    while (this.pos < this.text.length) {
      const code = this.text.charCodeAt(this.pos);
      if (PDF_WHITESPACE.has(code) || PDF_DELIMITERS.has(code)) break;
      if (code === 0x23 && this.pos + 2 < this.text.length) {
        const hex = this.text.slice(this.pos + 1, this.pos + 3);
        if (/^[0-9a-fA-F]{2}$/.test(hex)) {
          name += String.fromCharCode(parseInt(hex, 16));
          this.pos += 3;
          continue;
        }
      }
      name += this.text[this.pos];
      this.pos++;
    }
    return { name };
  }

  private decodeEscape(esc: string): { byte?: number; skip?: boolean } {
    const simple: Record<string, number> = {
      n: 0x0a,
      r: 0x0d,
      t: 0x09,
      b: 0x08,
      f: 0x0c,
    };
    if (esc in simple) return { byte: simple[esc] };
    if (esc === "\n") return { skip: true };
    if (esc === "\r") {
      if (this.text[this.pos] === "\n") this.pos++;
      return { skip: true };
    }
    if (esc >= "0" && esc <= "7") {
      let octal = esc;
      this.pos++;
      for (let i = 0; i < 2; i++) {
        const next = this.text[this.pos];
        if (next >= "0" && next <= "7") {
          octal += next;
          this.pos++;
        } else break;
      }
      return { byte: parseInt(octal, 8) & 0xff };
    }
    return { byte: esc.charCodeAt(0) & 0xff };
  }

  parseLiteralString(): Buffer {
    this.pos++;
    const bytes: number[] = [];
    let depth = 1;
    while (this.pos < this.text.length) {
      const ch = this.text[this.pos];
      if (ch === "\\") {
        this.pos++;
        if (this.pos >= this.text.length) break;
        const escaped = this.decodeEscape(this.text[this.pos]);
        if (escaped.skip) {
          this.pos++;
          continue;
        }
        if (escaped.byte !== undefined) bytes.push(escaped.byte);
        this.pos++;
        continue;
      }
      if (ch === "(") {
        depth++;
      } else if (ch === ")") {
        depth--;
        this.pos++;
        if (depth === 0) break;
        bytes.push(0x29);
        continue;
      }
      bytes.push(this.text.charCodeAt(this.pos) & 0xff);
      this.pos++;
    }
    return Buffer.from(bytes);
  }

  parseHexString(): Buffer {
    this.pos++;
    let hex = "";
    while (this.pos < this.text.length && this.text[this.pos] !== ">") {
      const ch = this.text[this.pos++];
      if (/[0-9a-fA-F]/.test(ch)) hex += ch;
    }
    if (this.text[this.pos] === ">") this.pos++;
    if (hex.length % 2 === 1) hex += "0";
    return Buffer.from(hex, "hex");
  }

  private parseNumberOrKeyword(): PdfValue {
    const start = this.pos;
    while (this.pos < this.text.length) {
      const code = this.text.charCodeAt(this.pos);
      if (PDF_WHITESPACE.has(code) || PDF_DELIMITERS.has(code)) break;
      this.pos++;
    }
    const token = this.text.slice(start, this.pos);
    if (token === "true") return true;
    if (token === "false") return false;
    if (token === "null") return null;
    if (!/^[+-]?(?:\d+\.?\d*|\.\d+)$/.test(token)) return null;
    const value = Number(token);
    if (!Number.isInteger(value)) return value;
    return this.tryReference(value);
  }

  private tryReference(value: number): number | PdfRef {
    const saved = this.pos;
    this.skipWhitespaceAndComments();
    const genStart = this.pos;
    while (this.pos < this.text.length && /[0-9]/.test(this.text[this.pos])) {
      this.pos++;
    }
    if (this.pos > genStart) {
      const gen = Number(this.text.slice(genStart, this.pos));
      this.skipWhitespaceAndComments();
      const next = this.text[this.pos + 1];
      const boundary =
        !next ||
        PDF_WHITESPACE.has(next.charCodeAt(0)) ||
        PDF_DELIMITERS.has(next.charCodeAt(0));
      if (this.text[this.pos] === "R" && Number.isInteger(gen) && boundary) {
        this.pos++;
        return { ref: value };
      }
    }
    this.pos = saved;
    return value;
  }
}

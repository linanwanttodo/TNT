/**
 * The Debug Adapter Protocol carries JSON messages as `Content-Length` framed
 * byte blocks over a stream:
 *
 *   Content-Length: 119\r\n\r\n{"seq":1,"type":"request",...}
 *
 * The parser has to survive two things a real adapter does: split a message
 * across chunks at any byte, and print non-protocol text to the same stream
 * (a banner, a warning). Junk is skipped and reported rather than thrown, so
 * one stray line does not end a session.
 */

const HEADER_TERMINATOR = "\r\n\r\n";
const HEADER_TOKEN = "content-length:";
const MAX_JUNK_BYTES = 16_384;

export function encodeDapMessage(message: unknown): Buffer {
  const body = Buffer.from(JSON.stringify(message), "utf8");
  return Buffer.concat([
    Buffer.from(`Content-Length: ${body.length}\r\n\r\n`, "ascii"),
    body,
  ]);
}

export class DapFramer {
  #buffer: Buffer = Buffer.alloc(0);
  #skipped: string[] = [];

  /** Bytes that were dropped because they were not a framed message. */
  get skipped(): readonly string[] {
    return this.#skipped;
  }

  push(chunk: Buffer): void {
    this.#buffer =
      this.#buffer.length === 0 ? chunk : Buffer.concat([this.#buffer, chunk]);
  }

  /**
   * Reads the next complete message body, or undefined when the buffered bytes
   * do not yet hold one. Non-protocol bytes before a header are discarded and
   * recorded in `skipped`.
   */
  next(): string | undefined {
    for (;;) {
      if (!this.#alignToHeader()) return undefined;
      const headerEnd = this.#buffer.indexOf(HEADER_TERMINATOR);
      if (headerEnd < 0) {
        // A header that is still arriving is not junk: only a buffer with no
        // header token at its start is dropped, and a header itself is small
        // enough that a long wait means the stream stalled, not that the
        // bytes are garbage.
        if (this.#buffer.length > MAX_JUNK_BYTES && !this.#startsWithHeader()) {
          this.#dropAll();
        }
        return undefined;
      }
      const header = this.#buffer.subarray(0, headerEnd).toString("ascii");
      const length = parseContentLength(header);
      if (length === undefined) {
        this.#skipped.push(header);
        this.#dropHeader(headerEnd + HEADER_TERMINATOR.length);
        continue;
      }
      const bodyStart = headerEnd + HEADER_TERMINATOR.length;
      if (this.#buffer.length < bodyStart + length) {
        // A large response (variables, scopes) arrives in many chunks: the
        // bytes so far are a valid partial body and must be kept, however
        // big they get.
        return undefined;
      }
      const body = this.#buffer
        .subarray(bodyStart, bodyStart + length)
        .toString("utf8");
      this.#buffer = this.#buffer.subarray(bodyStart + length);
      return body;
    }
  }

  /**
   * True when the buffered bytes already begin with a header line.
   */
  #startsWithHeader(): boolean {
    if (this.#buffer.length < HEADER_TOKEN.length) {
      const head = this.#buffer.toString("latin1").toLowerCase();
      return HEADER_TOKEN.startsWith(head);
    }
    return this.#buffer
      .subarray(0, HEADER_TOKEN.length)
      .toString("latin1")
      .toLowerCase()
      .startsWith(HEADER_TOKEN);
  }

  /**
   * Drops leading bytes up to the next `content-length:` token. Returns false
   * when the buffer holds no header start yet and more bytes must arrive.
   */
  #alignToHeader(): boolean {
    if (this.#buffer.length === 0) return false;
    const scan = this.#buffer
      .subarray(0, Math.min(this.#buffer.length, MAX_JUNK_BYTES))
      .toString("latin1")
      .toLowerCase();
    const at = scan.indexOf(HEADER_TOKEN);
    if (at === 0) return true;
    if (at < 0) {
      if (scan.length < HEADER_TOKEN.length && HEADER_TOKEN.startsWith(scan)) {
        return false;
      }
      if (this.#buffer.length >= MAX_JUNK_BYTES) this.#dropAll();
      return false;
    }
    this.#skipped.push(this.#buffer.subarray(0, at).toString("utf8"));
    this.#buffer = this.#buffer.subarray(at);
    return true;
  }

  #dropHeader(bytes: number): void {
    this.#buffer = this.#buffer.subarray(bytes);
  }

  #dropAll(): void {
    this.#skipped.push(this.#buffer.toString("utf8").slice(0, 200));
    this.#buffer = Buffer.alloc(0);
  }
}

function parseContentLength(header: string): number | undefined {
  for (const line of header.split(/\r?\n/)) {
    const match = /^content-length\s*:\s*(\d+)\s*$/i.exec(line);
    if (match) {
      const length = Number(match[1]);
      return Number.isSafeInteger(length) && length >= 0 ? length : undefined;
    }
  }
  return undefined;
}

/**
 * The shared board peer replicas synchronize through.
 *
 * Only conclusions cross between replicas: a replica's tool calls, dead ends
 * and raw output stay in its own child session, and what it posts here is the
 * finding it is willing to stand behind. That is what keeps the context bill
 * additive instead of multiplicative - with N replicas each carrying every
 * other replica's process, the board would cost N times N transcripts.
 *
 * Two caps make the bill predictable before a run starts. One message is
 * capped in bytes, and a snapshot carries only the latest conclusion per
 * replica, so what one replica reads from the others is at most
 * (replicas - 1) capped messages no matter how many rounds ran. Superseded
 * conclusions stay on the board for the record and for the accounting, but
 * they are not re-sent.
 */

export type PeerBoardEntryKind = "conclusion" | "failure";

export interface PeerBoardEntry {
  /** Replica index, 0-based. The lead never posts; it only reads. */
  from: number;
  /** Round the entry was produced in, 1-based. */
  round: number;
  kind: PeerBoardEntryKind;
  content: string;
  /** UTF-8 bytes of `content` as stored, after any truncation. */
  bytes: number;
  /** True when the posted text exceeded the per-message cap and was cut. */
  truncated: boolean;
}

export interface PeerBoardPostResult {
  accepted: boolean;
  truncated: boolean;
  /** Why a post was refused, when it was. Refusals are counted, not hidden. */
  reason?: "empty" | "board-full";
}

export interface PeerBoardStats {
  messages: number;
  /** Bytes stored across every entry, superseded ones included. */
  storedBytes: number;
  truncatedMessages: number;
  droppedMessages: number;
  messageCapBytes: number;
  /**
   * The most board bytes any one replica can be handed in a snapshot:
   * every other replica's latest conclusion, each at the cap. Headers are
   * a few dozen bytes per entry on top of this.
   */
  snapshotByteBound: number;
}

const TRUNCATION_MARKER = "\n[truncated at the board message cap]";

/** UTF-8 byte length without allocating an encoded copy per check. */
export function utf8Bytes(text: string): number {
  let bytes = 0;
  for (const char of text) {
    const code = char.codePointAt(0) ?? 0;
    bytes += code < 0x80 ? 1 : code < 0x800 ? 2 : code < 0x10000 ? 3 : 4;
  }
  return bytes;
}

/**
 * Cut text to a byte budget on a code-point boundary. Slicing by UTF-16 code
 * units would split surrogate pairs and hand the next replica replacement
 * characters where an emoji or a rare CJK character used to be.
 */
export function truncateToBytes(
  text: string,
  maxBytes: number,
): { text: string; truncated: boolean } {
  if (utf8Bytes(text) <= maxBytes) {
    return { text, truncated: false };
  }
  const budget = Math.max(0, maxBytes - utf8Bytes(TRUNCATION_MARKER));
  let used = 0;
  let cut = 0;
  for (const char of text) {
    const size = utf8Bytes(char);
    if (used + size > budget) {
      break;
    }
    used += size;
    cut += char.length;
  }
  return { text: text.slice(0, cut) + TRUNCATION_MARKER, truncated: true };
}

export class PeerBoard {
  private readonly entries: PeerBoardEntry[] = [];
  private dropped = 0;

  constructor(
    private readonly options: {
      replicas: number;
      messageCapBytes: number;
      /** Total entries the board will hold; posts past it are refused. */
      maxMessages: number;
    },
  ) {}

  post(entry: {
    from: number;
    round: number;
    kind: PeerBoardEntryKind;
    content: string;
  }): PeerBoardPostResult {
    const content = entry.content.trim();
    if (!content) {
      this.dropped += 1;
      return { accepted: false, truncated: false, reason: "empty" };
    }
    if (this.entries.length >= this.options.maxMessages) {
      this.dropped += 1;
      return { accepted: false, truncated: false, reason: "board-full" };
    }
    const capped = truncateToBytes(content, this.options.messageCapBytes);
    this.entries.push({
      from: entry.from,
      round: entry.round,
      kind: entry.kind,
      content: capped.text,
      bytes: utf8Bytes(capped.text),
      truncated: capped.truncated,
    });
    return { accepted: true, truncated: capped.truncated };
  }

  /** Every entry, oldest first. A copy: callers cannot rewrite the board. */
  all(): PeerBoardEntry[] {
    return [...this.entries];
  }

  /**
   * The latest entry each replica has posted, by replica index. A failure
   * notice after a conclusion replaces it as the latest word from that
   * replica, which is the honest state for the next round to read.
   */
  latestByReplica(): Map<number, PeerBoardEntry> {
    const latest = new Map<number, PeerBoardEntry>();
    for (const entry of this.entries) {
      latest.set(entry.from, entry);
    }
    return latest;
  }

  /**
   * What one replica reads before its next round: the latest conclusion (or
   * failure notice) from every other replica, never its own - it is handed
   * its own previous conclusion separately, and echoing it through the board
   * would bill the same bytes twice.
   */
  snapshotFor(replica: number): string {
    const lines: string[] = [];
    for (const [from, entry] of [...this.latestByReplica()].sort(
      (a, b) => a[0] - b[0],
    )) {
      if (from === replica) {
        continue;
      }
      const label =
        entry.kind === "failure"
          ? `peer-${from + 1} failed in round ${entry.round}`
          : `peer-${from + 1} conclusion (round ${entry.round})`;
      lines.push(`[${label}]\n${entry.content}`);
    }
    return lines.join("\n\n");
  }

  /** What the lead reads: the latest word from every replica. */
  snapshotForLead(): string {
    const lines: string[] = [];
    for (const [from, entry] of [...this.latestByReplica()].sort(
      (a, b) => a[0] - b[0],
    )) {
      const label =
        entry.kind === "failure"
          ? `peer-${from + 1} failed in round ${entry.round}`
          : `peer-${from + 1} conclusion (round ${entry.round})`;
      lines.push(`[${label}]\n${entry.content}`);
    }
    return lines.join("\n\n");
  }

  stats(): PeerBoardStats {
    return {
      messages: this.entries.length,
      storedBytes: this.entries.reduce((sum, entry) => sum + entry.bytes, 0),
      truncatedMessages: this.entries.filter((entry) => entry.truncated).length,
      droppedMessages: this.dropped,
      messageCapBytes: this.options.messageCapBytes,
      snapshotByteBound:
        Math.max(0, this.options.replicas - 1) * this.options.messageCapBytes,
    };
  }
}

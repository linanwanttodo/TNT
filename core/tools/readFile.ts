import * as fs from "fs";
import * as path from "path";

import { throwIfFileIsSecurityConcern } from "../indexing/ignore.js";
import { throwIfAborted } from "./abort.js";
import { formatToolArgument } from "./formatters.js";
import { Tool, ToolResult, ToolRunContext } from "./types.js";
import { TntError, TntErrorReason } from "../util/errors.js";

import {
  envOrScaledOutputChars,
  parseEnvNumber,
} from "../util/truncateOutput.js";

import { markFileAsSeen } from "./fileState.js";
import { autoOrientImage } from "./imageCompression.js";
import { formatToolError } from "./toolOutput.js";
import {
  currentSessionToolResultCache,
  formatToolResultCacheMiss,
  parseToolResultUri,
  type ToolResultCache,
} from "./toolResultCache.js";
import {
  isWorkspaceFileServiceActive,
  readWorkspaceTextFile,
} from "./workspaceFiles.js";

// Output truncation defaults. 25k chars ≈ 6k tokens, and it is also the
// session's inline tool-result budget (see toolOutput.ts): a larger cap here
// would not reach the model anyway, because the stream layer replaces an
// oversized result with a head preview - losing the end of the section and
// the note that says how to continue. Aligning the two keeps the cut where
// this tool can name it and offer the next range.
const DEFAULT_READ_FILE_MAX_CHARS = 25000;
const DEFAULT_READ_FILE_MAX_LINES = 5000;

function getReadFileMaxChars(contextWindow?: number): number {
  return envOrScaledOutputChars(
    process.env.TNT_READ_FILE_MAX_OUTPUT_CHARS,
    DEFAULT_READ_FILE_MAX_CHARS,
    contextWindow,
  );
}

function getReadFileMaxLines(): number {
  return parseEnvNumber(
    process.env.TNT_READ_FILE_MAX_OUTPUT_LINES,
    DEFAULT_READ_FILE_MAX_LINES,
  );
}

/**
 * Every returned line carries its own number, because a citation the user cannot
 * check is not evidence: `path:line` asks the reader to open that line, and an
 * unnumbered dump makes that a guess.
 */
/**
 * Costs `digits(n) + 1` bytes per line: measured on a 2000-line file, +9.57%
 * (92,889 -> 101,782 bytes). The refusal below is still judged on the raw content
 * so no file that used to be readable becomes refused; instead the numbered text
 * is trimmed to the same character cap, which is what sends a saturated read
 * roughly that 9.6% shorter than it would otherwise be.
 */
function missingFileError(filepath: string, cache?: ToolResultCache): TntError {
  const cached = cache?.lookup(filepath);
  if (cached?.status === "evicted") {
    return new TntError(
      TntErrorReason.Unspecified,
      formatToolResultCacheMiss({
        ref: filepath,
        evicted: cached.evicted,
        cacheDir: cache?.directory,
      }),
    );
  }
  return new TntError(
    TntErrorReason.Unspecified,
    formatToolError({
      what: `file does not exist: ${filepath}`,
      why: "there is nothing at that path to read",
      nextStep:
        "check the path, or find the file with Glob and read the path it returns",
    }),
  );
}

function numberLines(lines: string[], firstLine: number): string {
  return lines.map((line, i) => `${firstLine + i}\t${line}`).join("\n");
}

/**
 * The lines whose numbered rendering fits `maxChars` once the header named by
 * `headerFor` is counted too - the cap applied to what is actually sent, not to
 * what was on disk. Lines go from the tail, so the section a caller asked for is
 * answered from its beginning.
 *
 * The last line is never dropped: one numbered line longer than the cap is what
 * the raw-content refusal above is for, and an empty answer would read as an
 * empty file.
 */
function fitNumberedLines(options: {
  lines: string[];
  firstLine: number;
  maxChars: number;
  headerFor: (lastShown: number) => string;
  suffixFor?: (lastShown: number) => string;
}): string[] {
  const { lines, firstLine, maxChars, headerFor, suffixFor } = options;
  const sizes = lines.map(
    (line, index) =>
      String(firstLine + index).length + 1 /* the tab */ + line.length,
  );

  let kept = lines.length;
  let bodyLength =
    sizes.reduce((total, size) => total + size, 0) + Math.max(0, kept - 1);

  while (
    kept > 1 &&
    headerFor(firstLine + kept - 1).length +
      1 /* the newline between header and body */ +
      bodyLength +
      (suffixFor ? suffixFor(firstLine + kept - 1).length : 0) >
      maxChars
  ) {
    bodyLength -= sizes[kept - 1] + 1;
    kept--;
  }

  return lines.slice(0, kept);
}

/**
 * The section a call asked for, clamped to the file. One-sided input is refused
 * by asking for both ends: half a range would read to the end of the file, which
 * is the oversized answer the range exists to avoid.
 */
export function readRange(
  args: {
    start_line?: number;
    end_line?: number;
    offset?: number;
    limit?: number;
  },
  lineCount: number,
): { start: number; end: number } | null {
  const start = Number(args.start_line);
  const end = Number(args.end_line);
  const offset = Number(args.offset);
  const limit = Number(args.limit);
  const hasRange = Number.isFinite(start) || Number.isFinite(end);
  const hasOffsetLimit = Number.isFinite(offset) || Number.isFinite(limit);
  // `offset`/`limit` is the spelling other agent tools use, and a model that
  // sends it here used to have it silently ignored and got the whole file (or
  // a refusal) instead of the section it asked for. Both spellings name the
  // same section; sending both is ambiguous, so it is refused rather than
  // resolved by whichever happens to be read first.
  if (hasRange && hasOffsetLimit) {
    throw new TntError(
      TntErrorReason.Unspecified,
      formatToolError({
        what: "start_line/end_line and offset/limit were both given",
        why: "they name the same section two ways, so honouring one would silently ignore the other",
        nextStep: "send only one of the two spellings",
      }),
    );
  }
  if (hasOffsetLimit) {
    const first = Number.isFinite(offset) ? Math.floor(offset) : 1;
    if (first < 1) {
      throw new TntError(
        TntErrorReason.Unspecified,
        formatToolError({
          what: `offset ${args.offset} is not a line in the file`,
          why: "offset counts from 1, like start_line",
          nextStep: "pass offset 1 for the first line",
        }),
      );
    }
    if (Number.isFinite(limit) && limit < 1) {
      throw new TntError(
        TntErrorReason.Unspecified,
        formatToolError({
          what: `limit ${args.limit} asks for no lines`,
          why: "limit is a count of lines to return",
          nextStep:
            "pass a limit of at least 1, or omit it to read to the size cap",
        }),
      );
    }
    if (first > lineCount) {
      throw new TntError(
        TntErrorReason.Unspecified,
        formatToolError({
          what: `offset ${first} is past the end of a ${lineCount}-line file`,
          nextStep: `read a section within lines 1-${lineCount}, or search the file with Search`,
        }),
      );
    }
    // No limit means "from offset to the size cap": the fit below cuts the
    // section and its note names the line to continue from, so an open-ended
    // offset cannot produce the oversized answer a half range once could.
    const last = Number.isFinite(limit)
      ? Math.min(first + Math.floor(limit) - 1, lineCount)
      : lineCount;
    return { start: first, end: last };
  }
  if (!hasRange) return null;
  if (!Number.isFinite(start) || !Number.isFinite(end) || end < start) {
    throw new TntError(
      TntErrorReason.Unspecified,
      formatToolError({
        what: "start_line and end_line must both be given, with end_line at or after start_line",
        why: "half a range would read to the end of the file, which is the oversized answer the range exists to avoid",
        nextStep: "give both ends, or use offset with an optional limit",
      }),
    );
  }
  if (start < 1) {
    throw new TntError(
      TntErrorReason.Unspecified,
      formatToolError({
        what: `start_line ${args.start_line} is not a line in the file`,
        why: "start_line counts from 1",
        nextStep: "pass start_line 1 for the first line",
      }),
    );
  }
  if (start > lineCount) {
    throw new TntError(
      TntErrorReason.Unspecified,
      formatToolError({
        what: `start_line ${start} is past the end of a ${lineCount}-line file`,
        nextStep: `read a section within lines 1-${lineCount}, or search the file with Search`,
      }),
    );
  }
  return {
    start: Math.floor(start),
    end: Math.min(Math.floor(end), lineCount),
  };
}

/**
 * What a cut section owes the model: how many lines were left out and the
 * exact call that continues. The header already states the bounds shown, but
 * bounds alone do not say the answer was cut by the size cap rather than by
 * the range that was asked for, nor where to resume.
 */
function truncationNote(options: {
  lastShown: number;
  requestedEnd: number;
  lineCount: number;
  maxChars: number;
}): string {
  const { lastShown, requestedEnd, lineCount, maxChars } = options;
  if (lastShown >= requestedEnd) return "";
  const omitted = requestedEnd - lastShown;
  return (
    `\n\n[Truncated: ${omitted.toLocaleString()} line(s) omitted to stay ` +
    `within the ${maxChars.toLocaleString()}-character limit, showing lines ` +
    `up to ${lastShown} of ${lineCount}. Resume with ` +
    `start_line=${lastShown + 1}, end_line=${requestedEnd}.]`
  );
}

// Read state is tracked with what the file looked like at the time, so a write
// can tell an unchanged file from one edited outside TNT. See fileState.ts.

const IMAGE_MIME_BY_EXTENSION: Record<string, string> = {
  ".png": "image/png",
  ".jpg": "image/jpeg",
  ".jpeg": "image/jpeg",
  ".webp": "image/webp",
  ".gif": "image/gif",
};

/** Base64 grows by a third; 3 MB of bytes stays under the inline request cap. */
const MAX_INLINE_IMAGE_BYTES = 3 * 1024 * 1024;

/**
 * Images are perception, not text: return their bytes so the host can attach
 * them to the conversation. The text limits below do not apply, and a file too
 * large for one request is refused with the size rather than cut.
 */
async function imageResult(
  filepath: string,
): Promise<ToolResult | string | undefined> {
  const mimeType =
    IMAGE_MIME_BY_EXTENSION[path.extname(filepath).toLowerCase()];
  if (!mimeType) return undefined;
  let size: number;
  try {
    size = fs.statSync(filepath).size;
  } catch {
    return undefined;
  }
  if (size > MAX_INLINE_IMAGE_BYTES) {
    return formatToolError({
      what: `image is too large to read inline: ${filepath} (${(
        size /
        (1024 * 1024)
      ).toFixed(1)} MB)`,
      why: "the inline limit is 3 MB, because base64 grows the bytes by a third against the request cap",
      nextStep: "crop or resize the image first, then read the smaller file",
    });
  }
  try {
    const data = fs.readFileSync(filepath);
    const oriented =
      mimeType === "image/jpeg"
        ? await autoOrientImage(data)
        : { buffer: data, corrected: false, orientation: 1 as const };
    if (oriented.buffer.length > MAX_INLINE_IMAGE_BYTES) {
      return formatToolError({
        what: `image is too large to read inline after orientation: ${filepath} (${(
          oriented.buffer.length /
          (1024 * 1024)
        ).toFixed(1)} MB)`,
        why: "the inline limit is 3 MB, because base64 grows the bytes by a third against the request cap",
        nextStep: "crop or resize the image first, then read the smaller file",
      });
    }
    const orientationNote = oriented.corrected
      ? ` Auto-oriented from EXIF orientation ${oriented.orientation}.`
      : oriented.note
        ? ` ${oriented.note}`
        : "";
    return {
      content: `Read ${filepath} (${mimeType}, ${oriented.buffer.length} bytes).${orientationNote}`,
      images: [{ mimeType, data: oriented.buffer.toString("base64") }],
    };
  } catch {
    return undefined;
  }
}

export const readFileTool: Tool = {
  name: "Read",
  displayName: "Read",
  description: `Read the contents of a file at the specified path, with each line numbered.
One call returns at most ${DEFAULT_READ_FILE_MAX_LINES} lines or about ${DEFAULT_READ_FILE_MAX_CHARS} characters (the character cap scales with the model's context window); a larger file is refused rather than cut, so pass start_line and end_line (or offset and limit) to read the section you need instead of guessing at the whole file. When a section is cut by the size limit the result says how many lines were omitted and which line to continue from.
Image files (png, jpg, jpeg, webp, gif) are returned as image content so a vision model can look at them; start_line and end_line apply to text only.
Do not read a file back just to confirm an edit landed: the edit would have failed if it did not apply, and the file's state is tracked for you.`,
  parameters: {
    type: "object",
    required: ["filepath"],
    properties: {
      filepath: {
        type: "string",
        description: "The path to the file to read",
      },
      start_line: {
        type: "number",
        description: `First line of the section to read, counting from 1 (requires end_line)`,
      },
      end_line: {
        type: "number",
        description: "Last line of the section to read, inclusive",
      },
      offset: {
        type: "number",
        description:
          "First line of the section to read, counting from 1 (alternative spelling of start_line; do not combine with start_line/end_line)",
      },
      limit: {
        type: "number",
        description:
          "How many lines to read from offset (omit to read up to the size limit)",
      },
    },
  },
  readonly: true,
  isBuiltIn: true,
  interruptible: "signal",
  preprocess: async (args) => {
    let { filepath } = args;
    if (filepath.startsWith("./")) {
      filepath = filepath.slice(2);
    }
    throwIfFileIsSecurityConcern(filepath);
    return {
      args,
      preview: [
        {
          type: "text",
          content: `Will read ${formatToolArgument(filepath)}`,
        },
      ],
    };
  },
  run: async (
    args: {
      filepath: string;
      start_line?: number;
      end_line?: number;
      offset?: number;
      limit?: number;
    },
    context?: ToolRunContext,
  ): Promise<ToolResult | string> => {
    throwIfAborted(context?.signal);
    try {
      let { filepath } = args;
      if (filepath.startsWith("./")) {
        filepath = filepath.slice(2);
      }

      // A cached tool result can be recalled by its id (`tnt-result://<id>`)
      // as well as by the path its spill note named. Reference it before
      // resolving so the entry's idle clock restarts, and answer an evicted
      // id with the recovery hint instead of a plain missing-file error.
      const resultCache = currentSessionToolResultCache();
      const referencedId = parseToolResultUri(filepath);
      if (referencedId !== undefined) {
        const cached = resultCache?.touch(filepath);
        if (cached?.status === "found") {
          filepath = cached.filePath;
        } else {
          throw new TntError(
            TntErrorReason.Unspecified,
            formatToolResultCacheMiss({
              ref: args.filepath,
              evicted:
                cached?.status === "evicted" ? cached.evicted : undefined,
              cacheDir: resultCache?.directory,
            }),
          );
        }
      }

      // Also enforced here, not only in `preprocess`: `preprocess` has one caller
      // (`stream/streamChatResponse.helpers.ts`) and shell mode already calls a tool's
      // `run()` directly, so the check cannot be load-bearing where it was.
      throwIfFileIsSecurityConcern(filepath);

      const image = await imageResult(filepath);
      if (image) {
        return image;
      }

      if (!isWorkspaceFileServiceActive() && !fs.existsSync(filepath)) {
        throw missingFileError(filepath, resultCache);
      }
      let read: Awaited<ReturnType<typeof readWorkspaceTextFile>>;
      try {
        read = await readWorkspaceTextFile(filepath);
      } catch (error) {
        if (!isWorkspaceFileServiceActive() && !fs.existsSync(filepath)) {
          throw missingFileError(filepath, resultCache);
        }
        throw error;
      }
      // Reading a cached result counts as a reference: it restarts the idle
      // clock and protects the entry from the next eviction pass.
      resultCache?.touch(filepath);
      const realPath = read.realPath;
      const content = read.content;

      // A binary file decoded as text is noise that still costs the session
      // its full length, and editing from it would corrupt the bytes. Images
      // were handled above; anything else with NUL bytes is refused by name.
      if (content.includes("\u0000")) {
        throw new TntError(
          TntErrorReason.Unspecified,
          formatToolError({
            what: `${filepath} is a binary file, not text`,
            why: "its contents contain NUL bytes, so a text read would return undecodable noise",
            nextStep:
              "inspect it with Bash (for example `file` or a hex dump of the part you need) instead of Read",
          }),
        );
      }

      // Divide limits by parallel tool call count to avoid context overflow
      const parallelCount = context?.parallelToolCallCount ?? 1;
      const baseMaxLines = getReadFileMaxLines();
      const baseMaxChars = getReadFileMaxChars(context?.contextWindow);
      const maxLines = Math.floor(baseMaxLines / parallelCount);
      const maxChars = Math.floor(baseMaxChars / parallelCount);
      const allLines = content.split("\n");
      const lineCount = allLines.length;
      const charCount = content.length;

      const range = readRange(args, lineCount);
      if (range) {
        const section = allLines.slice(range.start - 1, range.end);
        const headerFor = (lastShown: number) =>
          `Content of ${filepath} (lines ${range.start}-${lastShown} of ${lineCount}):`;
        const suffixFor = (lastShown: number) =>
          truncationNote({
            lastShown,
            requestedEnd: range.end,
            lineCount,
            maxChars,
          });
        const kept = fitNumberedLines({
          lines: section,
          firstLine: range.start,
          maxChars,
          headerFor,
          suffixFor,
        });
        // The stamp is the whole file: the edit guard asks whether the file moved
        // since it was read, which a section read answers as well as all of it.
        markFileAsSeen(realPath);
        const lastShown = range.start + kept.length - 1;
        return `${headerFor(lastShown)}\n${numberLines(
          kept,
          range.start,
        )}${suffixFor(lastShown)}`;
      }

      if (charCount > maxChars || lineCount > maxLines) {
        // Include note about single-tool limit when parallel calls reduce the limit
        const parallelNote =
          parallelCount > 1
            ? ` (Note: limit reduced due to ${parallelCount} parallel tool calls. Single-tool limit: ${baseMaxChars.toLocaleString()} characters or ${baseMaxLines.toLocaleString()} lines.)`
            : "";

        throw new TntError(
          TntErrorReason.FileTooLarge,
          formatToolError({
            what: `file is too large to read whole: ${filepath} (${charCount.toLocaleString()} characters, ${lineCount.toLocaleString()} lines)`,
            why: `one call returns at most ${maxChars.toLocaleString()} characters or ${maxLines.toLocaleString()} lines.${parallelNote}`,
            nextStep: `read a section with start_line and end_line (for example start_line=1, end_line=${Math.min(lineCount, 500)}), or search within it with Search, instead of shell commands`,
          }),
        );
      }

      // The whole-file header states no bounds, so it stays the plain one unless
      // the numbered body has to give lines back - then the bounds sentence the
      // section read already uses says how much of the file is in the answer.
      const headerFor = (lastShown: number) =>
        lastShown === lineCount
          ? `Content of ${filepath}:`
          : `Content of ${filepath} (lines 1-${lastShown} of ${lineCount}):`;
      const suffixFor = (lastShown: number) =>
        truncationNote({
          lastShown,
          requestedEnd: lineCount,
          lineCount,
          maxChars,
        });
      const kept = fitNumberedLines({
        lines: allLines,
        firstLine: 1,
        maxChars,
        headerFor,
        suffixFor,
      });

      // Remember the file and its stamp on disk for the edit tools
      markFileAsSeen(realPath);

      return `${headerFor(kept.length)}\n${numberLines(kept, 1)}${suffixFor(
        kept.length,
      )}`;
    } catch (error) {
      if (error instanceof TntError) {
        throw error;
      }
      throw new Error(
        formatToolError({
          what: `reading ${args.filepath} failed`,
          why: error instanceof Error ? error.message : String(error),
          nextStep:
            "check that the path is a readable file (List shows a directory's entries), then retry",
        }),
      );
    }
  },
};

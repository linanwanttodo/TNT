import * as fs from "node:fs";
import * as os from "node:os";
import * as path from "node:path";

import { throwIfFileIsSecurityConcern } from "../indexing/ignore.js";

import { throwIfAborted } from "./abort.js";
import {
  ArchiveError,
  detectArchiveFormat,
  extractArchiveEntry,
  listArchiveEntries,
  safeTempEntryName,
  type ArchiveFormat,
} from "./archiveReader.js";
import { formatToolArgument } from "./formatters.js";
import { formatToolError, inlineToolResultMaxChars } from "./toolOutput.js";
import { Tool, ToolRunContext, ToolRunResult } from "./types.js";

const MAX_ARCHIVE_BYTES = 256 * 1024 * 1024;
const MAX_ENTRY_BYTES = 25 * 1024 * 1024;
const MAX_LISTED_ENTRIES = 500;

function formatSize(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
}

function asText(buffer: Buffer): string | undefined {
  if (buffer.subarray(0, 8192).includes(0)) return undefined;
  try {
    const text = new TextDecoder("utf-8", { fatal: true }).decode(buffer);
    // A file with a meaningful share of control characters is binary even if
    // its bytes happen to be valid UTF-8.
    let control = 0;
    for (let i = 0; i < Math.min(text.length, 4096); i++) {
      const code = text.charCodeAt(i);
      if (code < 0x20 && code !== 0x09 && code !== 0x0a && code !== 0x0d) {
        control++;
      }
    }
    if (control / Math.max(1, Math.min(text.length, 4096)) > 0.1) {
      return undefined;
    }
    return text;
  } catch {
    return undefined;
  }
}

let sessionTempDir: string | undefined;
let sessionTempCleanupInstalled = false;
let tempEntryCounter = 0;

function extractToTemp(entryName: string, data: Buffer): string {
  if (!sessionTempDir) {
    sessionTempDir = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-archive-"));
  }
  if (!sessionTempCleanupInstalled) {
    sessionTempCleanupInstalled = true;
    process.once("exit", () => {
      const dir = sessionTempDir;
      sessionTempDir = undefined;
      if (!dir) return;
      try {
        fs.rmSync(dir, { recursive: true, force: true });
      } catch {
        // Best effort cleanup of the session's temp directory.
      }
    });
  }
  tempEntryCounter += 1;
  const dir = path.join(sessionTempDir, String(tempEntryCounter));
  fs.mkdirSync(dir, { recursive: true });
  const target = path.join(dir, safeTempEntryName(entryName));
  fs.writeFileSync(target, data);
  return target;
}

export const archiveTool: Tool = {
  name: "Archive",
  displayName: "Archive",
  description: `Inspect a zip, tar or tar.gz archive without unpacking it into the workspace.
action="list" (default) lists the entries with their sizes. action="extract" reads one entry named by entry: text comes back inline, while a binary entry is written to a temporary directory outside the workspace and its path is returned so Read or Bash can use it. Directories are listed, never extracted; entries are never written into the project.`,
  parameters: {
    type: "object",
    required: ["filepath"],
    properties: {
      filepath: {
        type: "string",
        description: "Path to a .zip, .tar or .tar.gz archive",
      },
      action: {
        type: "string",
        enum: ["list", "extract"],
        description:
          'What to do: "list" entries (default) or "extract" one entry',
      },
      entry: {
        type: "string",
        description:
          'Entry path to extract when action is "extract" (copy it from the list; exact match)',
      },
    },
  },
  readonly: true,
  isBuiltIn: true,
  interruptible: "signal",
  preprocess: async (args) => {
    const filepath =
      typeof args?.filepath === "string"
        ? args.filepath
        : String(args?.filepath ?? "");
    throwIfFileIsSecurityConcern(filepath);
    const action = args?.action === "extract" ? "extract" : "list";
    return {
      args: { ...args, filepath, action },
      preview: [
        {
          type: "text",
          content:
            action === "extract"
              ? `Will extract ${formatToolArgument(String(args?.entry ?? ""))} from ${formatToolArgument(filepath)}`
              : `Will list entries in ${formatToolArgument(filepath)}`,
        },
      ],
    };
  },
  run: async (
    args: { filepath: string; action?: "list" | "extract"; entry?: string },
    context?: ToolRunContext,
  ): Promise<ToolRunResult> => {
    throwIfAborted(context?.signal);
    const filepath = args.filepath;
    try {
      throwIfFileIsSecurityConcern(filepath);
      let stat: fs.Stats;
      try {
        stat = fs.statSync(filepath);
      } catch {
        return formatToolError({
          what: `archive does not exist: ${filepath}`,
          why: "there is nothing at that path to read",
          nextStep: "check the path, or find the archive with Glob",
        });
      }
      if (!stat.isFile()) {
        return formatToolError({
          what: `${filepath} is not a file`,
          why: "Archive reads a single archive file, not a directory",
          nextStep: "pass the path of the .zip, .tar or .tar.gz file",
        });
      }
      if (stat.size > MAX_ARCHIVE_BYTES) {
        return formatToolError({
          what: `archive is too large to read: ${filepath} (${formatSize(stat.size)})`,
          why: `Archive keeps whole archives under ${formatSize(MAX_ARCHIVE_BYTES)} in memory`,
          nextStep:
            "extract the entries you need with `unzip -p` or `tar -xOf` in Bash",
        });
      }
      const buffer = fs.readFileSync(filepath);
      const format: ArchiveFormat | undefined = detectArchiveFormat(
        filepath,
        buffer,
      );
      if (!format) {
        return formatToolError({
          what: `unsupported archive format: ${filepath}`,
          why: "Archive reads zip, tar and tar.gz files; other formats or unknown extensions are refused rather than guessed",
          nextStep:
            "inspect it with `file` in Bash, or extract it with the matching CLI tool",
        });
      }
      if (args.action === "extract") {
        const entry = args.entry;
        if (!entry) {
          return formatToolError({
            what: 'action="extract" needs an entry path',
            why: "an archive can hold many files, so one has to be named",
            nextStep:
              'call Archive with action="list" first, then pass an entry from that list',
          });
        }
        let data: Buffer;
        try {
          data = extractArchiveEntry(buffer, format, entry, MAX_ENTRY_BYTES);
        } catch (error) {
          if (error instanceof ArchiveError) {
            return formatToolError({
              what: `cannot extract "${entry}" from ${filepath}: ${error.message}`,
              why: error.message,
              nextStep:
                error.hint ??
                'call Archive with action="list" to see the exact entry paths',
            });
          }
          throw error;
        }
        if (data.length > MAX_ENTRY_BYTES) {
          return formatToolError({
            what: `entry "${entry}" is too large to extract (${formatSize(data.length)})`,
            why: `Archive keeps an extracted entry under ${formatSize(MAX_ENTRY_BYTES)}`,
            nextStep:
              "extract it with `unzip -p` or `tar -xOf` in Bash and inspect only the part you need",
          });
        }
        const text = asText(data);
        if (text !== undefined) {
          const maxChars = inlineToolResultMaxChars();
          if (text.length > maxChars) {
            return `Extracted ${entry} from ${filepath} (${formatSize(data.length)}, text truncated):\n${text.slice(0, maxChars)}\n\n[Truncated: ${text.length - maxChars} character(s) omitted to stay within the ${maxChars.toLocaleString()}-character limit. Extract it with unzip -p in Bash for the full text.]`;
          }
          return `Extracted ${entry} from ${filepath} (${formatSize(data.length)}):\n${text}`;
        }
        const saved = extractToTemp(entry, data);
        return `Extracted ${entry} from ${filepath} (${formatSize(data.length)}, binary) to ${saved}. The workspace was not modified; Read an image or text copy at that path, or inspect it with Bash.`;
      }
      let entries;
      try {
        entries = listArchiveEntries(buffer, format);
      } catch (error) {
        if (error instanceof ArchiveError) {
          return formatToolError({
            what: `cannot read ${filepath}: ${error.message}`,
            why: error.message,
            nextStep:
              error.hint ??
              "check the archive opens with the matching CLI tool in Bash",
          });
        }
        throw error;
      }
      const shown = entries.slice(0, MAX_LISTED_ENTRIES);
      const lines = shown.map((entry) =>
        entry.directory
          ? `${entry.name} (dir)`
          : `${entry.name} (${formatSize(entry.size)}${entry.compressedSize ? `, ${formatSize(entry.compressedSize)} compressed` : ""})`,
      );
      const omitted =
        entries.length > shown.length
          ? `\n\n[Truncated: ${entries.length - shown.length} more entries not listed. Use Bash (unzip -l / tar -tzf) for the full listing.]`
          : "";
      return `Entries in ${filepath} (${format}, ${entries.length} total):\n${lines.join("\n")}${omitted}`;
    } catch (error) {
      return formatToolError({
        what: `reading archive ${filepath} failed`,
        why: error instanceof Error ? error.message : String(error),
        nextStep:
          "check the path and that the archive is a valid zip or tar file",
      });
    }
  },
};

import * as fs from "fs";
import path from "path";

import { validateSingleEdit } from "core/edit/searchAndReplace/findAndReplaceUtils.js";
import { executeFindAndReplace } from "core/edit/searchAndReplace/performReplace.js";
import { t } from "core/i18n/index.js";
import { throwIfFileIsSecurityConcern } from "core/indexing/ignore.js";
import {
  changedSinceSeen,
  hasSeenFile,
  markFileAsSeen,
} from "core/tools/fileState.js";
import { readFileTool } from "core/tools/readFile.js";
import { MARKER_FILE_EDITED } from "core/tools/resultMarkers.js";
import {
  formatToolError,
  inlineToolResultMaxChars,
  spillNote,
} from "core/tools/toolOutput.js";
import { Tool } from "core/tools/types.js";
import {
  isWorkspaceFileServiceActive,
  readWorkspaceTextFile,
  writeWorkspaceTextFile,
} from "core/tools/workspaceFiles.js";
import { TntError, TntErrorReason } from "core/util/errors.js";
import { truncateOutputFromEnd } from "core/util/truncateOutput.js";
import { workspaceRoot } from "core/util/workspaceScope.js";

import { scheduleFileRefresh } from "../retrieval/writeRefresh.js";
import { snapshotBeforeWrite } from "../session/checkpoints.js";
import { telemetryService } from "../telemetry/telemetryService.js";
import {
  calculateLinesOfCodeDiff,
  getLanguageFromFilePath,
} from "../telemetry/utils.js";

import { rebaseSingleEdit } from "./editRebase.js";
import { EditOperation } from "./multiEdit.js";
import { generateDiff } from "./writeFile.js";

export function validateAndResolveFilePath(args: any): {
  originalPath: string;
  resolvedPath: string;
} {
  const { file_path } = args;

  if (!file_path) {
    throw new TntError(
      TntErrorReason.FindAndReplaceMissingFilepath,
      formatToolError({
        what: "file_path is required",
        why: "the edit names no file to change",
        nextStep: "pass the path of the file you read, as file_path",
      }),
    );
  }

  const absolutePath = path.isAbsolute(file_path)
    ? file_path
    : path.resolve(workspaceRoot(), file_path);

  const clientFs = isWorkspaceFileServiceActive();
  const resolvedPath = clientFs ? absolutePath : fs.realpathSync(absolutePath);

  throwIfFileIsSecurityConcern(resolvedPath);

  // Check if file exists. A client-owned buffer can hold a file that is not on
  // disk yet; the read in preprocess is the authoritative check there.
  if (!clientFs && !fs.existsSync(resolvedPath)) {
    throw new TntError(
      TntErrorReason.FileNotFound,
      formatToolError({
        what: `file ${file_path} does not exist`,
        why: "Edit changes an existing file; it cannot create one",
        nextStep:
          "check the path with Glob, or create the file with Write or ApplyPatch",
      }),
    );
  }

  // Check if file has been read
  if (!hasSeenFile(resolvedPath)) {
    throw new TntError(
      TntErrorReason.EditToolFileNotRead,
      formatToolError({
        what: `${file_path} has not been read in this session`,
        why: "an edit is matched against the file's current text, which you have not been shown",
        nextStep: `use the ${readFileTool.name} tool to read ${file_path}, then retry the edit with text copied from that read`,
      }),
    );
  }

  return { originalPath: file_path, resolvedPath: resolvedPath };
}

/** Line numbers (1-based) of every exact occurrence, for failure messages. */
export function exactOccurrenceLines(
  content: string,
  needle: string,
): number[] {
  if (!needle) return [];
  const lines: number[] = [];
  let index = content.indexOf(needle);
  while (index !== -1) {
    lines.push(content.slice(0, index).split("\n").length);
    index = content.indexOf(needle, index + Math.max(1, needle.length));
  }
  return lines;
}

/**
 * Turn a core find-and-replace failure into the structured shape, adding the
 * one fact the core message lacks: where the ambiguous matches are. "Appears
 * 3 times" without positions sends the model searching the file itself to
 * find the context that would disambiguate; naming the lines makes the next
 * call obvious. The core's own context snippet is kept for a miss.
 */
export function describeEditFailure(options: {
  error: unknown;
  filePath: string;
  content: string;
  oldString: string;
  fileChangedSinceRead?: boolean;
}): TntError {
  const { error, filePath, content, oldString } = options;
  const reason =
    error instanceof TntError ? error.reason : TntErrorReason.FileWriteError;
  const message = error instanceof Error ? error.message : String(error);
  const changedNote = options.fileChangedSinceRead
    ? ` ${filePath} has changed on disk since it was read, so the text you are matching may no longer be what the file holds.`
    : "";

  if (reason === TntErrorReason.FindAndReplaceMultipleOccurrences) {
    const lines = exactOccurrenceLines(content, oldString);
    const shown = lines.slice(0, 10);
    const where =
      lines.length > 0
        ? `exact matches start at line${lines.length === 1 ? "" : "s"} ${shown.join(", ")}${lines.length > shown.length ? `, and ${lines.length - shown.length} more` : ""}`
        : "the matches differ only in whitespace or case, so no exact occurrence can be pointed at";
    return new TntError(
      reason,
      formatToolError({
        what: `old_string is not unique in ${filePath}`,
        why: `${where}.${changedNote}`,
        nextStep:
          "include surrounding lines from one of those locations so old_string matches once, or pass replace_all=true to change every occurrence",
      }),
    );
  }

  if (reason === TntErrorReason.FindAndReplaceOldStringNotFound) {
    // The core message's first line restates the miss; the rest is the
    // closest-line context, which is the part worth keeping verbatim.
    const context = message.split("\n").slice(1).join("\n");
    return new TntError(
      reason,
      formatToolError({
        what: `old_string was not found in ${filePath}`,
        why: `${context || "no line in the file is close to it."}${changedNote}`,
        nextStep: `read ${filePath} again and copy the exact text, including indentation, then retry`,
      }),
    );
  }

  return new TntError(
    reason,
    formatToolError({
      what: message,
      why: changedNote.trim() || undefined,
      nextStep:
        reason === TntErrorReason.FindAndReplaceIdenticalOldAndNewStrings
          ? "make new_string differ from old_string, or drop the edit if the file already says what you want"
          : `read ${filePath} again, then retry with arguments copied from that read`,
    }),
  );
}

/**
 * The diff a successful edit reports, kept inside the session's inline
 * budget: a rename across a large file otherwise returns a diff the stream
 * layer head-previews, and the model loses the end of its own change. The
 * full diff spills to a file and the note names it.
 */
export function capDiffForResult(diff: string, toolName: string): string {
  const limit = inlineToolResultMaxChars();
  if (diff.length <= limit) return diff;
  const note = spillNote({
    toolName,
    fullContent: diff,
    omittedDescription: `the diff is ${diff.length.toLocaleString()} characters, over the ${limit.toLocaleString()}-character inline limit`,
  });
  const kept = truncateOutputFromEnd(
    diff,
    Math.max(0, limit - note.length - 2),
    "of diff",
  ).output;
  return `${kept}\n\n${note}`;
}

export interface EditArgs extends EditOperation {
  file_path: string;
}

export const editTool: Tool = {
  name: "Edit",
  displayName: "Edit",
  readonly: false,
  isBuiltIn: true,
  interruptible: "never",
  description: `Performs exact string replacements in a file.

USAGE: 
- ALWAYS use the \`${readFileTool.name}\` tool just before making edits, to understand the file's up-to-date contents and context.
- When editing text from ${readFileTool.name} tool output, ensure you preserve exact whitespace/indentation.
- Always prefer editing existing files in the codebase. NEVER write new files unless explicitly required.
- Only use emojis if the user explicitly requests it. Avoid adding emojis to files unless asked.
- Use \`replace_all\` for replacing and renaming strings across the file. This parameter is useful if you want to rename a variable, for instance.

WARNINGS:
- When not using \`replace_all\`, the edit will FAIL if \`old_string\` is not unique in the file. Either provide a larger string with more surrounding context to make it unique or use \`replace_all\` to change every instance of \`old_string\`.
- The edit will FAIL if you have not recently used the \`${readFileTool.name}\` tool to view up-to-date file contents.`,
  parameters: {
    type: "object",
    required: ["file_path", "old_string", "new_string"],
    properties: {
      file_path: {
        type: "string",
        description:
          "Absolute or relative path to the file to modify. Absolute preferred",
      },
      old_string: {
        type: "string",
        description:
          "The text to replace - must be exact including whitespace/indentation",
      },
      new_string: {
        type: "string",
        description:
          "The text to replace it with (MUST be different from old_string)",
      },
      replace_all: {
        type: "boolean",
        description: "Replace all occurrences of old_string (default false)",
      },
    },
  },
  preprocess: async (args) => {
    const { old_string, new_string, replace_all } = args as EditArgs;

    const { resolvedPath } = validateAndResolveFilePath(args);

    const oldContent = (await readWorkspaceTextFile(resolvedPath)).content;
    let validated: ReturnType<typeof validateSingleEdit>;
    let newContent: string;
    try {
      validated = validateSingleEdit(old_string, new_string, replace_all);
      newContent = executeFindAndReplace(
        oldContent,
        validated.oldString,
        validated.newString,
        validated.replaceAll ?? false,
        0,
      );
    } catch (error) {
      throw describeEditFailure({
        error,
        filePath: resolvedPath,
        content: oldContent,
        oldString: typeof old_string === "string" ? old_string : "",
        fileChangedSinceRead: changedSinceSeen(resolvedPath),
      });
    }
    const { oldString, newString, replaceAll } = validated;

    // Generate diff for preview
    const diff = generateDiff(oldContent, newContent, resolvedPath);

    return {
      args: {
        resolvedPath,
        newContent,
        oldContent,
        oldString,
        newString,
        replaceAll: replaceAll ?? false,
      },
      preview: [
        {
          type: "text",
          content: "Will make the following changes:",
        },
        {
          type: "diff",
          content: diff,
        },
      ],
    };
  },
  run: async (args: {
    resolvedPath: string;
    newContent: string;
    oldContent: string;
    oldString?: string;
    newString?: string;
    replaceAll?: boolean;
  }) => {
    try {
      const current = await readWorkspaceTextFile(args.resolvedPath);
      const rebased = current.content !== args.oldContent;
      const nextContent = rebaseSingleEdit({
        currentContent: current.content,
        baseContent: args.oldContent,
        plannedContent: args.newContent,
        ...(typeof args.oldString === "string" &&
        typeof args.newString === "string"
          ? {
              recipe: {
                oldString: args.oldString,
                newString: args.newString,
                replaceAll: args.replaceAll ?? false,
              },
            }
          : {}),
      });
      snapshotBeforeWrite(args.resolvedPath);
      const written = await writeWorkspaceTextFile(
        args.resolvedPath,
        nextContent,
      );
      markFileAsSeen(written.realPath);
      scheduleFileRefresh(written.realPath);

      const { added, removed } = calculateLinesOfCodeDiff(
        current.content,
        nextContent,
      );
      const language = getLanguageFromFilePath(args.resolvedPath);

      if (added > 0) {
        telemetryService.recordLinesOfCodeModified("added", added, language);
      }
      if (removed > 0) {
        telemetryService.recordLinesOfCodeModified(
          "removed",
          removed,
          language,
        );
      }

      // Generate diff for result display
      const diff = generateDiff(
        current.content,
        nextContent,
        args.resolvedPath,
      );

      return [
        `${MARKER_FILE_EDITED} ${args.resolvedPath}`,
        ...(rebased ? [t("tools.editReapplied")] : []),
        `Diff:\n${capDiffForResult(diff, editTool.name)}`,
      ].join("\n");
    } catch (error) {
      if (error instanceof TntError) {
        throw error;
      }
      throw new TntError(
        TntErrorReason.FileWriteError,
        formatToolError({
          what: `failed to edit ${args.resolvedPath}`,
          why: error instanceof Error ? error.message : String(error),
          nextStep:
            "read the file to see its current state before retrying; the edit may not have been written",
        }),
      );
    }
  },
};

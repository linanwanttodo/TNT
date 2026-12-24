import { t } from "../i18n/index.js";
import { throwIfFileIsSecurityConcern } from "../indexing/ignore.js";
import { changedSinceSeen, markFileAsSeen } from "./fileState.js";
import { MARKER_FILE_CREATED } from "./resultMarkers.js";
import { formatToolError } from "./toolOutput.js";
import { Tool, ToolCallPreview } from "./types.js";
import {
  isWorkspaceFileServiceActive,
  readWorkspaceTextFileIfExists,
  writeWorkspaceTextFile,
} from "./workspaceFiles.js";
import { TntError, TntErrorReason } from "../util/errors.js";
import { truncateOutputFromEnd } from "../util/truncateOutput.js";
import { createTwoFilesPatch } from "diff";

import { scheduleFileRefresh } from "../retrieval/writeRefresh.js";
import { snapshotBeforeWrite } from "../session/checkpoints.js";
import { telemetryService } from "../telemetry/telemetryService.js";
import {
  calculateLinesOfCodeDiff,
  getLanguageFromFilePath,
} from "../telemetry/utils.js";

export function generateDiff(
  oldContent: string,
  newContent: string,
  filePath: string,
): string {
  return createTwoFilesPatch(
    filePath,
    filePath,
    oldContent,
    newContent,
    undefined,
    undefined,
    { context: 3 },
  );
}

export const writeFileTool: Tool = {
  name: "Write",
  displayName: "Write",
  description: `Write content to a file at the specified path, replacing the file's whole contents.
To change part of an existing file, prefer Edit: it sends the difference, leaves the rest alone, and refuses the change if the file moved since it was read. To change several files at once, prefer ApplyPatch: one call covers the set and one approval covers the call. Use this for a new file or when every line is being rewritten.`,
  parameters: {
    type: "object",
    required: ["filepath", "content"],
    properties: {
      filepath: {
        type: "string",
        description: "The path to the file to write",
      },
      content: {
        type: "string",
        description: "The content to write to the file",
      },
    },
  },
  readonly: false,
  isBuiltIn: true,
  interruptible: "never",
  preprocess: async (args) => {
    const filepath = args?.filepath;
    const content = args?.content ?? "";
    if (typeof filepath !== "string") {
      throw new Error(
        formatToolError({
          what: "Write needs a filepath",
          why: "the path names the file to write",
          nextStep:
            'pass filepath as a string relative to the workspace root, such as "src/index.ts"',
        }),
      );
    }
    if (typeof content !== "string") {
      throw new Error(
        formatToolError({
          what: "Write needs content as a string",
          why: "the whole new file contents are written as text",
          nextStep:
            "pass content as one string; for an edit of part of a file use Edit instead",
        }),
      );
    }
    throwIfFileIsSecurityConcern(filepath);
    try {
      const existing = await readWorkspaceTextFileIfExists(filepath);
      if (existing) {
        const oldContent = existing.content;

        const diff = createTwoFilesPatch(
          args.filepath,
          args.filepath,
          oldContent,
          content,
          undefined,
          undefined,
          { context: 2 },
        );

        return {
          args,
          preview: [
            {
              type: "text",
              content: "Preview of changes:",
            },
            {
              type: "diff",
              content: diff,
            },
          ],
        };
      }
    } catch {
      // do nothing
    }
    const lines: string[] = content.split("\n");
    const previewLines = lines.slice(0, 3);

    const preview: ToolCallPreview[] = [
      {
        type: "text",
        content: "New file content:",
      },
      ...previewLines.map((line) => ({
        type: "text" as const,
        content: line || " ",
        paddingLeft: 2,
      })),
    ];
    if (lines.length > 3) {
      preview.push({
        type: "text",
        content: `... (${lines.length - 3} more lines)`,
      });
    }

    return {
      args: {
        filepath,
        content,
      },
      preview,
    };
  },
  run: async (args: { filepath: string; content: string }): Promise<string> => {
    try {
      // Also enforced here, not only in `preprocess`: shell mode and any
      // serve/SDK route call a tool's `run()` directly, so the refusal cannot
      // live only on the preprocessing hook.
      throwIfFileIsSecurityConcern(args.filepath);

      // Read existing file content if it exists
      const existing = await readWorkspaceTextFileIfExists(args.filepath);
      const oldContent = existing?.content ?? "";

      // Write has no read requirement of its own, so this only fires when the
      // model did read the file - and what it read is no longer there. A
      // client-owned buffer has no reliable disk mtime to compare.
      if (!isWorkspaceFileServiceActive() && changedSinceSeen(args.filepath)) {
        const content = truncateOutputFromEnd(
          oldContent,
          4000,
          "current file content",
        ).output;
        throw new TntError(
          TntErrorReason.EditToolFileNotRead,
          t("tools.writeChangedSinceSeen", {
            path: args.filepath,
            content,
          }),
        );
      }

      // Write new content
      snapshotBeforeWrite(args.filepath);
      const written = await writeWorkspaceTextFile(args.filepath, args.content);
      markFileAsSeen(written.realPath);
      scheduleFileRefresh(written.realPath);

      // Track lines of code changes if file existed before
      if (oldContent) {
        const { added, removed } = calculateLinesOfCodeDiff(
          oldContent,
          args.content,
        );
        const language = getLanguageFromFilePath(args.filepath);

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
        const diff = generateDiff(oldContent, args.content, args.filepath);

        return `Successfully wrote to file: ${args.filepath}\nDiff:\n${diff}`;
      } else {
        // New file creation - count all lines as added
        const lineCount = args.content.split("\n").length;
        const language = getLanguageFromFilePath(args.filepath);

        telemetryService.recordLinesOfCodeModified(
          "added",
          lineCount,
          language,
        );

        return `${MARKER_FILE_CREATED}: ${args.filepath}`;
      }
    } catch (error) {
      if (error instanceof TntError) {
        throw error;
      }
      throw new TntError(
        TntErrorReason.FileWriteError,
        formatToolError({
          what: `writing to file failed: ${args.filepath}`,
          why: error instanceof Error ? error.message : String(error),
          nextStep:
            "check the path and its parent directory with List or Glob, then retry Write with a valid path",
        }),
      );
    }
  },
};

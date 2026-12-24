import { validateMultiEdit } from "core/edit/searchAndReplace/multiEditValidation.js";
import { executeMultiFindAndReplace } from "core/edit/searchAndReplace/performReplace.js";
import { t } from "core/i18n/index.js";
import { changedSinceSeen } from "core/tools/fileState.js";
import { markFileAsSeen } from "core/tools/fileState.js";
import { readFileTool } from "core/tools/readFile.js";
import { MARKER_FILE_EDITED } from "core/tools/resultMarkers.js";
import { formatToolError } from "core/tools/toolOutput.js";
import { Tool } from "core/tools/types.js";
import {
  readWorkspaceTextFile,
  writeWorkspaceTextFile,
} from "core/tools/workspaceFiles.js";
import { TntError, TntErrorReason } from "core/util/errors.js";

import { scheduleFileRefresh } from "../retrieval/writeRefresh.js";
import { snapshotBeforeWrite } from "../session/checkpoints.js";
import { telemetryService } from "../telemetry/telemetryService.js";
import {
  calculateLinesOfCodeDiff,
  getLanguageFromFilePath,
} from "../telemetry/utils.js";

import {
  capDiffForResult,
  describeEditFailure,
  editTool,
  validateAndResolveFilePath,
} from "./edit.js";
import { rebaseMultiEdit, type RebaseEditOperation } from "./editRebase.js";
import { generateDiff } from "./writeFile.js";

export interface EditOperation {
  old_string: string;
  new_string: string;
  replace_all?: boolean;
}

export interface MultiEditArgs {
  file_path: string;
  edits: EditOperation[];
}

export const multiEditTool: Tool = {
  name: "MultiEdit",
  displayName: "MultiEdit",
  readonly: false,
  isBuiltIn: true,
  interruptible: "never",
  description: `Use this tool to make multiple edits to a single file in one operation. It allows you to perform multiple find-and-replace operations efficiently. 
Prefer this tool over the ${editTool.name} tool when you need to make multiple edits to the same file.

To make multiple edits to a file, provide the following:
1. file_path: The absolute path to the file to modify. Relative paths can also be used (resolved against cwd) but absolute is preferred
2. edits: An array of edit operations to perform, where each edit contains:
   - old_string: The text to replace (must match the file contents exactly, including all whitespace/indentation)
   - new_string: The edited text to replace the old_string
   - replace_all: Replace all occurrences of old_string. This parameter is optional and defaults to false.

IMPORTANT:
- Files may be modified between tool calls by users, linters, etc, so always make all edits in one tool call where possible. For example, do not only edit imports if there are other changes in the file, as unused imports may be removed by a linter between tool calls.
- All edits are applied in sequence, in the order they are provided
- Each edit operates on the result of the previous edit, so plan your edits carefully to avoid conflicts between sequential operations
- Edits are atomic - all edits must be valid for the operation to succeed - if any edit fails, none will be applied
- This tool is ideal when you need to make several changes to different parts of the same file

CRITICAL REQUIREMENTS:
1. ALWAYS use the ${readFileTool.name} tool just before making edits, to understand the file's up-to-date contents and context
2. When making edits:
- Ensure all edits result in idiomatic, correct code
- Do not leave the code in a broken state
- Always use absolute file paths (starting with /)
- Only use emojis if the user explicitly requests it. Avoid adding emojis to files unless asked.
- Use replace_all for replacing and renaming strings across the file. This parameter is useful if you want to rename a variable for instance.
- Empty old_string can be used to insert content at the beginning of a file

WARNINGS:
- If earlier edits affect the text that later edits are trying to find, files can become mangled
- The tool will fail if edits.old_string doesn't match the file contents exactly (including whitespace)
- The tool will fail if edits.old_string and edits.new_string are the same - they MUST be different
- The tool will fail if you have not used the ${readFileTool.name} tool to read the file in this session
- The tool will fail if the file does not exist - it cannot create new files
- This tool cannot create new files - the file must already exist`,
  parameters: {
    type: "object",
    required: ["file_path", "edits"],
    properties: {
      file_path: {
        type: "string",
        description:
          "Absolute or relative path to the file to modify. Absolute preferred",
      },
      edits: {
        type: "array",
        description:
          "Array of edit operations to perform sequentially on the file",
        items: {
          type: "object",
          required: ["old_string", "new_string"],
          properties: {
            old_string: {
              type: "string",
              description:
                "The text to replace (exact match including whitespace/indentation)",
            },
            new_string: {
              type: "string",
              description:
                "The text to replace it with. MUST be different than old_string.",
            },
            replace_all: {
              type: "boolean",
              description:
                "Replace all occurrences of old_string (default false) in the file",
            },
          },
        },
      },
    },
  },
  preprocess: async (args) => {
    const { resolvedPath } = validateAndResolveFilePath(args);

    const currentContent = (await readWorkspaceTextFile(resolvedPath)).content;
    let edits: ReturnType<typeof validateMultiEdit>["edits"] = [];
    let newContent: string;
    try {
      edits = validateMultiEdit(args).edits;
      newContent = executeMultiFindAndReplace(currentContent, edits);
    } catch (error) {
      // The core names the failing edit by index; that edit's old_string is
      // the one whose occurrences are worth locating. Positions are against
      // the file as read, since earlier edits in the call shift later lines.
      const message = error instanceof Error ? error.message : "";
      const indexMatch = message.match(/index (\d+)/i);
      const failing =
        (indexMatch ? edits?.[Number(indexMatch[1])] : undefined) ??
        args.edits?.[0];
      const described = describeEditFailure({
        error,
        filePath: resolvedPath,
        content: currentContent,
        oldString:
          typeof failing?.old_string === "string" ? failing.old_string : "",
        fileChangedSinceRead: changedSinceSeen(resolvedPath),
      });
      throw new TntError(
        described.reason,
        indexMatch
          ? described.message.replace(
              /^Error: /,
              `Error: edit at index ${indexMatch[1]} failed - `,
            )
          : described.message,
      );
    }

    // Generate diff for preview
    const diff = generateDiff(currentContent, newContent, resolvedPath);

    return {
      args: {
        file_path: resolvedPath,
        newContent,
        originalContent: currentContent,
        editCount: edits.length,
        edits,
      },
      preview: [
        {
          type: "text",
          content: `Will apply ${edits.length} edit${edits.length === 1 ? "" : "s"} to ${resolvedPath}:`,
        },
        {
          type: "diff",
          content: diff,
        },
      ],
    };
  },
  run: async (args: {
    file_path: string;
    newContent: string;
    originalContent: string;
    editCount: number;
    edits?: RebaseEditOperation[];
  }) => {
    try {
      const current = await readWorkspaceTextFile(args.file_path);
      const rebased = current.content !== args.originalContent;
      const nextContent = rebaseMultiEdit({
        currentContent: current.content,
        baseContent: args.originalContent,
        plannedContent: args.newContent,
        ...(args.edits ? { edits: args.edits } : {}),
      });
      snapshotBeforeWrite(args.file_path);
      const written = await writeWorkspaceTextFile(args.file_path, nextContent);
      markFileAsSeen(written.realPath);
      scheduleFileRefresh(written.realPath);

      const { added, removed } = calculateLinesOfCodeDiff(
        current.content,
        nextContent,
      );
      const language = getLanguageFromFilePath(args.file_path);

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
      const diff = generateDiff(current.content, nextContent, args.file_path);

      return [
        `${MARKER_FILE_EDITED} ${args.file_path} with ${args.editCount} edit${args.editCount === 1 ? "" : "s"}`,
        ...(rebased ? [t("tools.editReapplied")] : []),
        `Diff:\n${capDiffForResult(diff, multiEditTool.name)}`,
      ].join("\n");
    } catch (error) {
      if (error instanceof TntError) {
        throw error;
      }
      throw new TntError(
        TntErrorReason.FileWriteError,
        formatToolError({
          what: `failed to edit ${args.file_path}`,
          why: error instanceof Error ? error.message : String(error),
          nextStep:
            "read the file to see its current state before retrying; the edits are atomic, so none of them was written",
        }),
      );
    }
  },
};

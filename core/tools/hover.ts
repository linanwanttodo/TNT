import fs from "fs";
import path from "path";

import { formatToolError } from "./toolOutput.js";
import { NO_LANGUAGE_SERVER_GUIDANCE } from "../lsp/messages.js";
import { Tool } from "./types.js";
import { workspaceRoot as currentWorkspaceRoot } from "../util/workspaceScope.js";

import { getLspManager } from "../lsp/manager.js";

/**
 * Reads what a language server says about a position: a type signature, a doc
 * comment, or both. Paired with FindSymbol it closes the loop a coding agent
 * needs, from "where is this declared" to "what does it take".
 */
export const hoverTool: Tool = {
  name: "Hover",
  displayName: "Hover",
  description: `Read the type signature or documentation a language server reports for a position in a file.
Use it after FindSymbol to see what a symbol expects. Positions are counted from 1, as they appear in an editor.
Returns nothing when the project has no language server configured.`,
  parameters: {
    type: "object",
    required: ["file_path", "line", "character"],
    properties: {
      file_path: {
        type: "string",
        description: "Path to the file, absolute or relative to the project",
      },
      line: {
        type: "number",
        description: "Line number, counting from 1",
      },
      character: {
        type: "number",
        description: "Column number, counting from 1",
      },
    },
  },
  readonly: true,
  isBuiltIn: true,
  interruptible: "never",
  run: async ({
    file_path,
    line,
    character,
  }: {
    file_path: string;
    line: number;
    character: number;
  }): Promise<string> => {
    if (typeof file_path !== "string" || !file_path.trim()) {
      return formatToolError({
        what: "Hover needs a file_path argument.",
        why: "the hover is looked up in one file",
        nextStep: "pass file_path as a string relative to the workspace root",
      });
    }
    if (
      !Number.isInteger(line) ||
      !Number.isInteger(character) ||
      line < 1 ||
      character < 1
    ) {
      return formatToolError({
        what: "Hover needs a line and a character, both counting from 1.",
        why: "hover is looked up at one position",
        nextStep: "pass line and character as whole numbers starting at 1",
      });
    }
    const absolute = path.resolve(currentWorkspaceRoot(), file_path);
    if (!fs.existsSync(absolute)) {
      return formatToolError({
        what: `No such file: ${file_path}`,
        why: "there is no file at that path to hover over",
        nextStep:
          "check the path with Glob or List and pass the path it returns",
      });
    }

    const manager = getLspManager();
    const running = await manager.ensureStarted(
      currentWorkspaceRoot(),
      absolute,
    );
    if (running === 0) {
      return NO_LANGUAGE_SERVER_GUIDANCE;
    }

    const description = await manager.hoverAt(absolute, line, character);
    if (!description) {
      return `Nothing to show at ${file_path}:${line}:${character}.`;
    }
    return `${file_path}:${line}:${character}\n${description}`;
  },
};

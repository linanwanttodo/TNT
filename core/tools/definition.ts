import fs from "fs";
import path from "path";

import { formatToolError } from "./toolOutput.js";
import { NO_LANGUAGE_SERVER_GUIDANCE } from "../lsp/messages.js";
import { Tool } from "./types.js";
import { workspaceRoot as currentWorkspaceRoot } from "../util/workspaceScope.js";

import { getLspManager } from "../lsp/manager.js";

import { describeLspUri } from "./lspLocations.js";

const MAX_LOCATIONS = 50;

type DefinitionKind = "definition" | "implementation";

/**
 * Where the symbol at a position is declared, or which implementations the
 * language server knows. FindSymbol answers "where is this name declared"
 * without a position; this answers the same question for the exact position
 * the model is looking at, including interface implementations.
 */
export const definitionTool: Tool = {
  name: "Definition",
  displayName: "Definition",
  description: `Ask the project's language servers where the symbol at a position is defined, or which implementations exist.
Use it after reading a call site when FindSymbol's name search is too broad. Positions are counted from 1, as they appear in an editor.
Returns nothing when the project has no language server configured.`,
  parameters: {
    type: "object",
    required: ["file_path", "line", "character", "kind"],
    properties: {
      file_path: {
        type: "string",
        description: "Path to the file, absolute or relative to the project",
      },
      line: { type: "number", description: "Line number, counting from 1" },
      character: {
        type: "number",
        description: "Column number, counting from 1",
      },
      kind: {
        type: "string",
        enum: ["definition", "implementation"],
        description:
          '"definition" for the declaration, "implementation" for implementations',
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
    kind,
  }: {
    file_path: string;
    line: number;
    character: number;
    kind: DefinitionKind;
  }): Promise<string> => {
    if (kind !== "definition" && kind !== "implementation") {
      return formatToolError({
        what: 'Definition kind must be "definition" or "implementation".',
        why: "kind selects the declaration site or the implementations",
        nextStep: 'pass kind as "definition" or "implementation"',
      });
    }
    if (typeof file_path !== "string" || !file_path.trim()) {
      return formatToolError({
        what: "Definition needs a file_path argument.",
        why: "the symbol is looked up from one file and position",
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
        what: "Definition needs a line and a character, both counting from 1.",
        why: "the symbol is looked up at one position",
        nextStep: "pass line and character as whole numbers starting at 1",
      });
    }
    const absolute = path.resolve(currentWorkspaceRoot(), file_path);
    if (!fs.existsSync(absolute)) {
      return formatToolError({
        what: `No such file: ${file_path}`,
        why: "there is no file at that path to look up a definition",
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

    const locations = await manager.definitionAt(
      absolute,
      line,
      character,
      kind,
    );
    if (locations.length === 0) {
      return `No ${kind} found at ${file_path}:${line}:${character}. The language server may not index this project yet.`;
    }

    const shown = locations.slice(0, MAX_LOCATIONS);
    const lines = shown.map((location) => {
      const start = location.range?.start;
      if (typeof start?.line !== "number") {
        return describeLspUri(location.uri);
      }
      return `${describeLspUri(location.uri)}:${start.line + 1}:${(start.character ?? 0) + 1}`;
    });
    const cut =
      locations.length > shown.length
        ? `\n[showing ${shown.length} of ${locations.length}]`
        : "";
    return `${locations.length} ${kind}(s) for ${file_path}:${line}:${character}:\n${lines.join("\n")}${cut}`;
  },
};

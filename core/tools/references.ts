import fs from "fs";
import path from "path";

import { formatToolError } from "./toolOutput.js";
import { NO_LANGUAGE_SERVER_GUIDANCE } from "../lsp/messages.js";
import { Tool } from "./types.js";
import { workspaceRoot as currentWorkspaceRoot } from "../util/workspaceScope.js";

import { getLspManager } from "../lsp/manager.js";

import { describeLspUri } from "./lspLocations.js";

const MAX_REFERENCES = 50;

/**
 * Every use of a symbol, which is the question a text search cannot answer:
 * the same name in another scope is not a reference, and an alias is.
 */
export const referencesTool: Tool = {
  name: "References",
  displayName: "References",
  description: `Ask the project's language servers for every reference to the symbol at a position.
Use this to find call sites, imports and other uses after FindSymbol gives you the declaration. Positions are counted from 1, as they appear in an editor.
Returns nothing when the project has no language server configured.`,
  parameters: {
    type: "object",
    required: ["file_path", "line", "character"],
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
      include_declaration: {
        type: "boolean",
        description: "Whether the declaration itself is included; default true",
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
    include_declaration,
  }: {
    file_path: string;
    line: number;
    character: number;
    include_declaration?: boolean;
  }): Promise<string> => {
    if (typeof file_path !== "string" || !file_path.trim()) {
      return formatToolError({
        what: "References needs a file_path argument.",
        why: "references are looked up from one position",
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
        what: "References needs a line and a character, both counting from 1.",
        why: "references are looked up at one position",
        nextStep: "pass line and character as whole numbers starting at 1",
      });
    }
    const absolute = path.resolve(currentWorkspaceRoot(), file_path);
    if (!fs.existsSync(absolute)) {
      return formatToolError({
        what: `No such file: ${file_path}`,
        why: "there is no file at that path to search references",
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

    const locations = await manager.referencesAt(
      absolute,
      line,
      character,
      include_declaration !== false,
    );
    if (locations.length === 0) {
      return `No references found at ${file_path}:${line}:${character}. The language server may not index this project yet, or the symbol has no uses.`;
    }

    const shown = locations.slice(0, MAX_REFERENCES);
    const lines = shown.map((location) => {
      const start = location.range?.start;
      if (typeof start?.line !== "number") {
        return describeLspUri(location.uri);
      }
      return `${describeLspUri(location.uri)}:${start.line + 1}:${(start.character ?? 0) + 1}`;
    });
    const cut =
      locations.length > shown.length
        ? `\n[showing ${shown.length} of ${locations.length}; move the position closer to the declaration for the rest]`
        : "";
    return `${locations.length} reference(s) to the symbol at ${file_path}:${line}:${character}:\n${lines.join("\n")}${cut}`;
  },
};

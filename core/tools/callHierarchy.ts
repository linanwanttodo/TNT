import fs from "fs";
import path from "path";

import { formatToolError } from "./toolOutput.js";
import { NO_LANGUAGE_SERVER_GUIDANCE } from "../lsp/messages.js";
import { Tool } from "./types.js";
import { workspaceRoot as currentWorkspaceRoot } from "../util/workspaceScope.js";

import { getLspManager } from "../lsp/manager.js";

import { describeLspUri } from "./lspLocations.js";

const MAX_CALLS = 50;

type Direction = "incoming" | "outgoing";

/**
 * The callers of a symbol, or what it calls. This is the edge a symbol lookup
 * and a text search both miss: it is the server's graph, not a name match.
 */
export const callHierarchyTool: Tool = {
  name: "CallHierarchy",
  displayName: "Call Hierarchy",
  description: `Ask the project's language servers which functions call a symbol, or which functions it calls.
Use it after FindSymbol to walk the call graph in either direction. Positions are counted from 1, as they appear in an editor.
Returns nothing when the project has no language server configured or the server has no call-hierarchy support.`,
  parameters: {
    type: "object",
    required: ["file_path", "line", "character", "direction"],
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
      direction: {
        type: "string",
        enum: ["incoming", "outgoing"],
        description:
          "incoming for callers of the symbol, outgoing for what it calls",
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
    direction,
  }: {
    file_path: string;
    line: number;
    character: number;
    direction: Direction;
  }): Promise<string> => {
    if (direction !== "incoming" && direction !== "outgoing") {
      return formatToolError({
        what: 'CallHierarchy direction must be "incoming" or "outgoing".',
        why: "direction selects which side of the call graph to list",
        nextStep: 'pass direction as "incoming" or "outgoing"',
      });
    }
    if (typeof file_path !== "string" || !file_path.trim()) {
      return formatToolError({
        what: "CallHierarchy needs a file_path argument.",
        why: "the call site's file and position identify the symbol",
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
        what: "CallHierarchy needs a line and a character, both counting from 1.",
        why: "a call hierarchy is looked up at one position",
        nextStep: "pass line and character as whole numbers starting at 1",
      });
    }
    const absolute = path.resolve(currentWorkspaceRoot(), file_path);
    if (!fs.existsSync(absolute)) {
      return formatToolError({
        what: `No such file: ${file_path}`,
        why: "there is no file at that path to look up calls",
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

    const hierarchy = await manager.callHierarchyAt(
      absolute,
      line,
      character,
      direction,
    );
    if (!hierarchy) {
      return `The language server could not build a call hierarchy at ${file_path}:${line}:${character}. It may not support call hierarchies, or may not have indexed this file yet.`;
    }
    if (hierarchy.sites.length === 0) {
      return `${hierarchy.symbol} (${direction}) has no ${direction === "incoming" ? "callers" : "calls"}.`;
    }

    const shown = hierarchy.sites.slice(0, MAX_CALLS);
    const lines = shown.map((site) => {
      const where =
        typeof site.line === "number"
          ? `${describeLspUri(site.uri)}:${site.line}:${site.character ?? 1}`
          : describeLspUri(site.uri);
      return `${where} ${site.name}`;
    });
    const cut =
      hierarchy.sites.length > shown.length
        ? `\n[showing ${shown.length} of ${hierarchy.sites.length}]`
        : "";
    return `${hierarchy.symbol} (${direction}):\n${lines.join("\n")}${cut}`;
  },
};

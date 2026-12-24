import fs from "fs";
import path from "path";

import { formatToolError } from "./toolOutput.js";
import { NO_LANGUAGE_SERVER_GUIDANCE } from "../lsp/messages.js";
import { Tool } from "./types.js";
import { workspaceRoot as currentWorkspaceRoot } from "../util/workspaceScope.js";

import type { LspDiagnostic } from "../lsp/client.js";
import { getLspManager } from "../lsp/manager.js";

const SEVERITY_NAMES = ["error", "warning", "info", "hint"];

/** One diagnostic as the model reads it: file:line:column severity source. */
export function formatDiagnostic(
  filePath: string,
  diagnostic: LspDiagnostic,
): string {
  const start = (
    diagnostic.range as { start?: { line?: number; character?: number } }
  )?.start;
  const where =
    typeof start?.line === "number"
      ? `${start.line + 1}:${(start.character ?? 0) + 1}`
      : "?";
  const severity = SEVERITY_NAMES[(diagnostic.severity ?? 1) - 1] ?? "error";
  const source = diagnostic.source ? ` [${diagnostic.source}]` : "";
  return `${filePath}:${where} ${severity}${source}: ${diagnostic.message}`;
}

/**
 * Lets the model check its own edit against a plugin's language server instead
 * of guessing whether the change is sound. The result is written for the model,
 * not for the terminal, so it stays plain text.
 */
export const diagnosticsTool: Tool = {
  name: "Diagnostics",
  displayName: "Diagnostics",
  description: `Run the project's language servers over one file and return their diagnostics.
Use it after changing code to see errors and warnings before reporting the work as done.
Returns nothing useful when the project has no language server configured.`,
  parameters: {
    type: "object",
    required: ["file_path"],
    properties: {
      file_path: {
        type: "string",
        description:
          "Path to the file to check, absolute or relative to the project",
      },
    },
  },
  readonly: true,
  isBuiltIn: true,
  interruptible: "never",
  run: async ({ file_path }: { file_path: string }): Promise<string> => {
    if (typeof file_path !== "string" || !file_path.trim()) {
      return formatToolError({
        what: "Diagnostics needs a file_path argument.",
        why: "diagnostics are reported per file",
        nextStep: "pass file_path as a string relative to the workspace root",
      });
    }
    const absolute = path.resolve(currentWorkspaceRoot(), file_path);
    if (!fs.existsSync(absolute)) {
      return formatToolError({
        what: `No such file: ${file_path}`,
        why: "there is no file at that path to check",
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

    const diagnostics = await manager.collectDiagnostics(absolute);
    if (diagnostics.length === 0) {
      return `No diagnostics for ${file_path}.`;
    }

    const lines = diagnostics.map((diagnostic) =>
      formatDiagnostic(file_path, diagnostic),
    );
    return `${diagnostics.length} diagnostic(s) for ${file_path}:\n${lines.join("\n")}`;
  },
};

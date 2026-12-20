import fs from "fs";
import path from "path";

import { projectDocFiles } from "../../../agent/projectDocs.js";
import { env } from "../../../config/env.js";
import {
  isMemoryEnabled,
  setMemoryEnabled,
} from "../../../utils/memoryState.js";
import type { SlashCommandResult } from "../types.js";

import { cwdOf, type ManagementDeps } from "./managementHelpers.js";

// ---------------------------------------------------------------------------
// /memory
// ---------------------------------------------------------------------------

interface MemoryFile {
  label: string;
  path: string;
  kind: "memory" | "instructions";
}

function memoryFiles(deps: ManagementDeps): MemoryFile[] {
  const cwd = cwdOf(deps);
  const files: MemoryFile[] = [
    {
      label: "global memory",
      path: path.join(env.continueHome, "TNT.md"),
      kind: "memory",
    },
    {
      label: "project memory",
      path: path.join(cwd, ".tnt", "TNT.md"),
      kind: "memory",
    },
  ];
  for (const file of projectDocFiles(cwd).files) {
    files.push({
      label: "project instructions",
      path: file,
      kind: "instructions",
    });
  }
  return files;
}

export function handleMemory(
  args: string[] = [],
  deps: ManagementDeps = {},
): SlashCommandResult {
  const sub = (args[0] ?? "list").trim().toLowerCase();
  if (sub === "enable" || sub === "disable") {
    setMemoryEnabled(sub === "enable");
    return {
      output:
        sub === "enable"
          ? "Memory enabled: TNT.md files are injected into the system prompt."
          : "Memory disabled: TNT.md files stay on disk but are not injected.",
      localOnly: true,
    };
  }
  const files = memoryFiles(deps);
  if (sub === "show") {
    const selector = (args[1] ?? "").trim();
    const index = Number.parseInt(selector, 10);
    const file =
      Number.isInteger(index) && index >= 1
        ? files[index - 1]
        : files.find(
            (entry) =>
              entry.path === selector || path.basename(entry.path) === selector,
          );
    if (!file) {
      return {
        output: `No memory file matches "${selector}". Run /memory list first.`,
        localOnly: true,
      };
    }
    if (!fs.existsSync(file.path)) {
      return {
        output: `${file.path} does not exist yet. Create it to add ${file.label}.`,
        localOnly: true,
      };
    }
    const content = fs.readFileSync(file.path, "utf-8");
    const shown =
      content.length > 4000
        ? `${content.slice(0, 4000)}\n… (truncated, ${content.length} chars total)`
        : content;
    return {
      output: `${file.path} (${file.label}):\n\n${shown}\n\nEdit it at that path with your editor.`,
      localOnly: true,
    };
  }
  const lines = files.map((file, index) => {
    let detail = "not present";
    try {
      const stat = fs.statSync(file.path);
      const content = fs.readFileSync(file.path, "utf-8");
      const firstLine =
        content.split("\n").find((line) => line.trim() !== "") ?? "";
      detail = `${stat.size} bytes, ${content.split("\n").length} lines — ${firstLine.slice(0, 80)}`;
    } catch {
      // Absent is a state worth showing, with the path to create.
    }
    return `  ${index + 1}. ${file.path} [${file.label}] ${detail}`;
  });
  return {
    output: [
      `Memory injection: ${isMemoryEnabled() ? "enabled" : "disabled"} (/memory enable|disable)`,
      ...lines,
      "Show: /memory show <number>. Edit the file at its path; there is no in-CLI editor.",
    ].join("\n"),
    localOnly: true,
  };
}

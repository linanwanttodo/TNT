import fs from "fs";
import path from "path";
import { fileURLToPath } from "url";

import { describe, expect, it } from "vitest";

/**
 * The VS Code host and the CLI host are meant to depend only on `core/`, but
 * the shared agent kernel has not moved there yet: `extensions/vscode/src`
 * imports CLI engine modules (the turn controller, built-in tools, permission
 * tables, hooks, system-message assembly, MCP service and protocol events) by
 * relative path. esbuild bundles those sources, so without this guard and the
 * host typecheck a CLI-internal rename can break the extension silently.
 *
 * This is a ratchet, not an approval list. The ledger below records the exact
 * current import edges as module path -> importer file -> count, measured
 * 2026-12-20. It may only shrink as A1-根治 moves the shared kernel into
 * `core/` (or `packages/`): moving one module to `core/` deletes its entry
 * here, and any new CLI import, new importer or extra import of an existing
 * module fails the guard. The reverse direction (CLI sources importing the VS
 * Code extension) is held at zero.
 *
 * The companion typecheck config (`tsconfig.host.json`) compiles these CLI
 * sources as part of the VS Code program so their types are checked too.
 */
const SRC_ROOT = path.dirname(fileURLToPath(import.meta.url));
const VSCODE_ROOT = path.resolve(SRC_ROOT, "..");
const REPO_ROOT = path.resolve(VSCODE_ROOT, "..", "..");
const CLI_SRC = path.join(REPO_ROOT, "extensions", "cli", "src");

const RELATIVE_IMPORT =
  /(?:from\s+|import\s*\(\s*|require\s*\(\s*|import\s+)["'](\.{1,2}\/[^"']+)["']/g;
const RESOLVE_EXTENSIONS = ["", ".ts", ".tsx", ".d.ts", ".js", ".json"];

const ALLOWED_CLI_IMPORTS: Record<string, Record<string, number>> = {
  "agent/systemMessage": { "src/engine/VsCodeEngineHost.ts": 2 },
  "agent/systemMessageSections": { "src/engine/VsCodeEngineHost.ts": 1 },
  "compaction/index": { "src/engine/VsCodeEngineHost.ts": 1 },
  "config/env": {
    "src/commands/managementData.ts": 1,
    "src/plugins/pluginManager.ts": 1,
  },
  "config/globalDir": { "src/extension/VsCodeMessenger.ts": 1 },
  "config/mcpConfig": {
    "src/engine/VsCodeEngineHost.ts": 1,
    "src/plugins/pluginManager.ts": 1,
  },
  "config/settings": { "src/commands/managementData.ts": 1 },
  "config/settingsFiles": {
    "src/commands/managementData.ts": 1,
    "src/plugins/pluginManager.ts": 1,
  },
  "engine/context": { "src/engine/VsCodeEngineHost.ts": 2 },
  "hooks/HookService": { "src/engine/VsCodeEngineHost.ts": 1 },
  "hooks/fireHook": { "src/engine/VsCodeEngineHost.ts": 1 },
  "hooks/hookConfig": { "src/commands/managementData.ts": 1 },
  "hooks/types": { "src/commands/managementData.ts": 1 },
  "mcp/marketplace": { "src/plugins/pluginManager.ts": 1 },
  "permissions/defaultPolicies": { "src/engine/VsCodeEngineHost.ts": 1 },
  "permissions/permissionManager": { "src/engine/VsCodeEngineHost.ts": 1 },
  "permissions/types": {
    "src/engine/VsCodeEngineHost.ts": 1,
    "src/extension/VsCodeMessenger.ts": 1,
  },
  "plugins/discover": { "src/plugins/pluginManager.ts": 1 },
  "plugins/installCounts": { "src/plugins/pluginManager.ts": 1 },
  "plugins/loader": {
    "src/commands/managementData.ts": 1,
    "src/plugins/pluginManager.test.ts": 1,
    "src/plugins/pluginManager.ts": 1,
    "src/plugins/registerPluginContributions.ts": 1,
  },
  "plugins/marketplaceCommand": { "src/plugins/pluginManager.ts": 1 },
  "plugins/marketplaceManager": { "src/plugins/pluginManager.ts": 1 },
  "plugins/marketplaceRegistry": { "src/plugins/pluginManager.ts": 1 },
  "plugins/marketplaceTypes": { "src/plugins/pluginManager.ts": 1 },
  "plugins/pluginEnablementActions": {
    "src/commands/managementData.ts": 1,
    "src/plugins/pluginManager.ts": 1,
  },
  "plugins/pluginInstall": { "src/plugins/pluginManager.ts": 1 },
  "protocol/events": {
    "src/engine/VsCodeEngineHost.test.ts": 1,
    "src/engine/VsCodeEngineHost.ts": 1,
  },
  "services/MCPService": { "src/engine/VsCodeEngineHost.ts": 1 },
  "services/QuizService": { "src/engine/VsCodeEngineHost.ts": 1 },
  "session/controller": { "src/engine/VsCodeEngineHost.ts": 1 },
  "stream/summarizeWithEngine": { "src/engine/VsCodeEngineHost.ts": 1 },
  "subagent/agentState": { "src/commands/managementData.ts": 1 },
  "subagent/backgroundRuns": { "src/extension/VsCodeMessenger.ts": 1 },
  "subagent/builtInAgents": { "src/commands/managementData.ts": 1 },
  "subagent/markdownAgents": { "src/commands/managementData.ts": 1 },
  "tools/applyPatch": { "src/engine/VsCodeEngineHost.ts": 1 },
  "tools/askQuestion": { "src/engine/VsCodeEngineHost.ts": 1 },
  "tools/astSearch": { "src/engine/VsCodeEngineHost.ts": 1 },
  "tools/browser": { "src/engine/VsCodeEngineHost.ts": 1 },
  "tools/builtInToolNames": { "src/engine/VsCodeEngineHost.test.ts": 1 },
  "tools/callHierarchy": { "src/engine/VsCodeEngineHost.ts": 1 },
  "tools/checkBackgroundJob": { "src/engine/VsCodeEngineHost.ts": 1 },
  "tools/codebaseSearch": { "src/engine/VsCodeEngineHost.ts": 1 },
  "tools/completion": { "src/engine/VsCodeEngineHost.ts": 1 },
  "tools/computer": { "src/engine/VsCodeEngineHost.ts": 1 },
  "tools/definition": { "src/engine/VsCodeEngineHost.ts": 1 },
  "tools/deleteFile": { "src/engine/VsCodeEngineHost.ts": 1 },
  "tools/diagnostics": { "src/engine/VsCodeEngineHost.ts": 1 },
  "tools/documentSymbol": { "src/engine/VsCodeEngineHost.ts": 1 },
  "tools/edit": { "src/engine/VsCodeEngineHost.ts": 1 },
  "tools/fetch": { "src/engine/VsCodeEngineHost.ts": 1 },
  "tools/findSymbol": { "src/engine/VsCodeEngineHost.ts": 1 },
  "tools/globFiles": { "src/engine/VsCodeEngineHost.ts": 1 },
  "tools/hover": { "src/engine/VsCodeEngineHost.ts": 1 },
  "tools/importGraph": { "src/engine/VsCodeEngineHost.ts": 1 },
  "tools/listFiles": { "src/engine/VsCodeEngineHost.ts": 1 },
  "tools/mcp": { "src/engine/VsCodeEngineHost.ts": 1 },
  "tools/multiEdit": { "src/engine/VsCodeEngineHost.ts": 1 },
  "tools/notebookEdit": { "src/engine/VsCodeEngineHost.ts": 1 },
  "tools/planMode": { "src/engine/VsCodeEngineHost.ts": 1 },
  "tools/readFile": { "src/engine/VsCodeEngineHost.ts": 1 },
  "tools/references": { "src/engine/VsCodeEngineHost.ts": 1 },
  "tools/runTerminalCommand": { "src/engine/VsCodeEngineHost.ts": 1 },
  "tools/searchCode": { "src/engine/VsCodeEngineHost.ts": 1 },
  "tools/selection/search": { "src/engine/VsCodeEngineHost.ts": 1 },
  "tools/skills": { "src/engine/VsCodeEngineHost.ts": 1 },
  "tools/stableOrder": { "src/engine/VsCodeEngineHost.ts": 1 },
  "tools/subagent": { "src/engine/VsCodeEngineHost.ts": 1 },
  "tools/subagentControls": { "src/engine/VsCodeEngineHost.ts": 1 },
  "tools/todo": { "src/engine/VsCodeEngineHost.ts": 1 },
  "tools/toolsConfig": { "src/engine/VsCodeEngineHost.ts": 1 },
  "tools/types": { "src/engine/VsCodeEngineHost.ts": 1 },
  "tools/uploadArtifact": { "src/engine/VsCodeEngineHost.ts": 1 },
  "tools/viewDiff": { "src/engine/VsCodeEngineHost.ts": 1 },
  "tools/webSearch": { "src/engine/VsCodeEngineHost.ts": 1 },
  "tools/writeChecklist": { "src/engine/VsCodeEngineHost.ts": 1 },
  "tools/writeFile": { "src/engine/VsCodeEngineHost.ts": 1 },
  "utils/memoryState": { "src/commands/managementData.ts": 1 },
  "utils/skillsState": { "src/commands/managementData.ts": 1 },
  "utils/urlGuard": { "src/plugins/pluginManager.ts": 1 },
  "utils/workspaceScope": { "src/engine/VsCodeEngineHost.ts": 1 },
};

const SKIP_DIRECTORIES = new Set([
  "node_modules",
  "dist",
  "out",
  "build",
  "coverage",
]);

function toPosix(file: string): string {
  return file.split(path.sep).join("/");
}

function sourceFiles(dir: string, found: string[] = []): string[] {
  for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
    if (SKIP_DIRECTORIES.has(entry.name)) continue;
    const full = path.join(dir, entry.name);
    if (entry.isDirectory()) {
      sourceFiles(full, found);
    } else if (/\.tsx?$/.test(entry.name) && !entry.name.endsWith(".d.ts")) {
      found.push(full);
    }
  }
  return found;
}

function resolveRelativeImport(
  fromFile: string,
  specifier: string,
): string | undefined {
  if (!specifier.startsWith(".")) return undefined;
  const base = path.resolve(path.dirname(fromFile), specifier);
  for (const extension of RESOLVE_EXTENSIONS) {
    const candidate = base + extension;
    if (fs.existsSync(candidate) && fs.statSync(candidate).isFile()) {
      return candidate;
    }
  }
  return undefined;
}

function cliImportMap(): Record<string, Record<string, number>> {
  const map: Record<string, Record<string, number>> = {};

  for (const file of sourceFiles(SRC_ROOT)) {
    const source = fs.readFileSync(file, "utf8");
    for (const match of source.matchAll(RELATIVE_IMPORT)) {
      const resolved = resolveRelativeImport(file, match[1]);
      if (!resolved || !resolved.startsWith(CLI_SRC + path.sep)) continue;

      const modulePath = toPosix(path.relative(CLI_SRC, resolved)).replace(
        /\.(d\.ts|tsx?|js|json)$/,
        "",
      );
      const importer = toPosix(path.relative(VSCODE_ROOT, file));
      const importers = (map[modulePath] ??= {});
      importers[importer] = (importers[importer] ?? 0) + 1;
    }
  }

  return map;
}

function reverseImports(): string[] {
  const offenders: string[] = [];

  for (const file of sourceFiles(CLI_SRC)) {
    const source = fs.readFileSync(file, "utf8");
    for (const match of source.matchAll(RELATIVE_IMPORT)) {
      // A reverse edge is a violation even if the target no longer resolves,
      // so check the lexical path rather than probing the filesystem.
      const resolved = path.resolve(path.dirname(file), match[1]);
      if (
        resolved === VSCODE_ROOT ||
        resolved.startsWith(VSCODE_ROOT + path.sep)
      ) {
        offenders.push(
          `${toPosix(path.relative(CLI_SRC, file))} -> ${match[1]}`,
        );
      }
    }
  }

  return offenders;
}

describe("the VS Code host dependency boundary with the CLI", () => {
  const observed = cliImportMap();

  it("scans a real tree of host sources", () => {
    expect(sourceFiles(SRC_ROOT).length).toBeGreaterThan(60);
    expect(Object.keys(observed).length).toBeGreaterThan(0);
  });

  it("adds no CLI import beyond the frozen ledger", () => {
    const added: string[] = [];

    for (const [modulePath, importers] of Object.entries(observed)) {
      const allowed = ALLOWED_CLI_IMPORTS[modulePath];
      if (!allowed) {
        added.push(
          `${modulePath} (new module, imported by ${Object.keys(importers).join(", ")})`,
        );
        continue;
      }
      for (const [importer, count] of Object.entries(importers)) {
        const recorded = allowed[importer] ?? 0;
        if (count > recorded) {
          added.push(
            `${modulePath} <- ${importer} (${count} imports, ${recorded} recorded)`,
          );
        }
      }
    }

    expect(added).toEqual([]);
  });

  it("keeps no stale entry in the frozen ledger", () => {
    const stale: string[] = [];

    for (const [modulePath, importers] of Object.entries(ALLOWED_CLI_IMPORTS)) {
      const actual = observed[modulePath];
      if (!actual) {
        stale.push(`${modulePath} (no longer imported)`);
        continue;
      }
      for (const [importer, count] of Object.entries(importers)) {
        const now = actual[importer] ?? 0;
        if (now < count) {
          stale.push(
            `${modulePath} <- ${importer} (${count} recorded, ${now} now)`,
          );
        }
      }
    }

    expect(stale).toEqual([]);
  });

  it("keeps the reverse direction from the CLI to the extension at zero", () => {
    // Guards the guard: an empty CLI scan would report no offenders.
    expect(sourceFiles(CLI_SRC).length).toBeGreaterThan(1000);
    expect(reverseImports()).toEqual([]);
  });

  it("keeps the host boundary docs pointing at the frozen ledger", () => {
    const docs = [
      "docs/CLIENTS.md",
      "docs/cli/architecture.mdx",
      "docs/zh/cli/architecture.mdx",
    ];
    const read = (relative: string) =>
      fs.readFileSync(path.join(REPO_ROOT, relative), "utf8");

    for (const relative of docs) {
      expect(read(relative), relative).toContain("hostBoundary.test.ts");
    }
    expect(read("docs/CLIENTS.md")).not.toContain(
      "Do not import `extensions/cli` from `extensions/vscode` or the reverse.",
    );
    expect(read("docs/cli/architecture.mdx")).not.toContain(
      "it does not import the CLI loop",
    );
    expect(read("docs/zh/cli/architecture.mdx")).not.toContain(
      "它不导入 CLI 的循环",
    );
  });
});

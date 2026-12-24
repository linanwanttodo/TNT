import fs from "fs";
import path from "path";

import { isProjectTrusted } from "../settings/trust.js";
import { writeFileAtomically } from "../util/atomicWrite.js";
import { env } from "../util/env.js";
import { globalDir } from "../util/globalDir.js";
import { logger } from "../util/log.js";
import { workspaceRoot } from "../util/workspaceScope.js";

/**
 * MCP server definitions live in mcp.json, separate from models and rules.
 * Each file is `{ "mcpServers": { "<name>": { command, args, env } } }`; the
 * user file loads first and a trusted project file overrides a server with the
 * same name. The root `.mcp.json` is the Claude-compatible project file and is
 * read-only here, like the `.claude/settings.json` layer.
 */
export function mcpJsonPaths(cwd: string = workspaceRoot()): string[] {
  const files = [path.join(env.continueHome, "mcp.json")];
  if (isProjectTrusted(cwd, globalDir())) {
    files.push(path.join(cwd, ".tnt", "mcp.json"));
    files.push(path.join(cwd, ".mcp.json"));
  }
  return files;
}

export function readMcpJsonFile(file: string): Record<string, unknown> | null {
  try {
    if (!fs.existsSync(file)) return null;
    const parsed: unknown = JSON.parse(fs.readFileSync(file, "utf-8"));
    if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) {
      logger.warn("Invalid mcp.json structure", { path: file });
      return null;
    }
    const servers = (parsed as Record<string, unknown>).mcpServers;
    if (!servers || typeof servers !== "object" || Array.isArray(servers)) {
      logger.warn("mcp.json has no mcpServers object", { path: file });
      return null;
    }
    return servers as Record<string, unknown>;
  } catch (error) {
    logger.warn("Failed to load mcp.json", { error, path: file });
    return null;
  }
}

/**
 * Every configured server, keyed by name; a later file replaces an earlier one
 * per name rather than replacing the whole file.
 */
export function loadMcpJsonServers(
  cwd: string = workspaceRoot(),
  options: { includeDisabled?: boolean } = {},
): Array<Record<string, unknown> & { name: string }> {
  const merged = new Map<string, Record<string, unknown> & { name: string }>();

  for (const file of mcpJsonPaths(cwd)) {
    const servers = readMcpJsonFile(file);
    if (!servers) continue;
    for (const [name, config] of Object.entries(servers)) {
      if (!config || typeof config !== "object" || Array.isArray(config)) {
        logger.warn("Ignoring a non-object MCP server entry", { file, name });
        continue;
      }
      merged.set(name, { ...(config as Record<string, unknown>), name });
    }
  }

  const servers = [...merged.values()];
  // A `disabled: true` entry stays in the file so `/mcp enable` can bring it
  // back, but nothing connects to it: the loader is the one place every
  // consumer (MCPService, the selector) reads through.
  return options.includeDisabled
    ? servers
    : servers.filter((server) => server.disabled !== true);
}

/** The mcp.json files TNT writes to; `.mcp.json` stays read-only. */
function writableMcpJsonPaths(cwd: string): string[] {
  return mcpJsonPaths(cwd).filter(
    (file) => path.basename(file) !== ".mcp.json",
  );
}

export type McpServerEditResult =
  | { status: "done"; path: string }
  | { status: "missing" }
  | { status: "read-only"; path: string };

/**
 * Rewrites one server entry in every writable file that declares it. The whole document is re-serialized atomically, so a failed
 * write leaves the previous file (and every other server) untouched.
 */
function editMcpServer(
  name: string,
  cwd: string,
  edit: (servers: Record<string, unknown>) => void,
): McpServerEditResult {
  const declaring = mcpJsonPaths(cwd).filter((file) => {
    const servers = readMcpJsonFile(file);
    return servers !== null && name in servers;
  });
  if (declaring.length === 0) return { status: "missing" };

  const writable = writableMcpJsonPaths(cwd);
  // `.mcp.json` outranks every writable file, so while it declares the
  // server no writable edit changes what loads; say so instead of writing
  // a change that would silently not take effect.
  const readOnly = declaring.find((file) => !writable.includes(file));
  if (readOnly) return { status: "read-only", path: readOnly };

  // Every declaring layer is edited: removing only the top copy would let
  // the next layer's entry resurface on the following load. All new
  // contents are computed before any file is written, and if a write
  // fails partway the files already written are restored from their
  // original bytes — a half-edited stack would resurrect the server
  // from the layer that was not reached.
  const planned = declaring.map((target) => {
    const original = fs.readFileSync(target, "utf-8");
    const document = JSON.parse(original) as Record<string, unknown>;
    const servers = { ...(document.mcpServers as Record<string, unknown>) };
    edit(servers);
    document.mcpServers = servers;
    return {
      target,
      original,
      next: `${JSON.stringify(document, null, 2)}\n`,
    };
  });
  const written: typeof planned = [];
  try {
    for (const plan of planned) {
      writeFileAtomically(plan.target, plan.next);
      written.push(plan);
    }
  } catch (error) {
    for (const plan of written.reverse()) {
      try {
        writeFileAtomically(plan.target, plan.original);
      } catch {
        // Best effort: the original error is the one to report.
      }
    }
    throw error;
  }
  return { status: "done", path: declaring[declaring.length - 1] };
}

/** Removes a server from the writable mcp.json that declares it. */
export function removeMcpServer(
  name: string,
  cwd: string = workspaceRoot(),
): McpServerEditResult {
  return editMcpServer(name, cwd, (servers) => {
    delete servers[name];
  });
}

/**
 * Marks a server disabled (or clears the mark). Enabling deletes the key
 * rather than writing `disabled: false`, so the file returns to the shape
 * other clients write.
 */
export function setMcpServerDisabled(
  name: string,
  disabled: boolean,
  cwd: string = workspaceRoot(),
): McpServerEditResult {
  return editMcpServer(name, cwd, (servers) => {
    const entry = servers[name];
    if (!entry || typeof entry !== "object" || Array.isArray(entry)) return;
    const next = { ...(entry as Record<string, unknown>) };
    if (disabled) {
      next.disabled = true;
    } else {
      delete next.disabled;
    }
    servers[name] = next;
  });
}

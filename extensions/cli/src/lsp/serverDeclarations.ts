import path from "path";

import {
  hasRootMarkers,
  parseLspServerDeclaration,
  resolveLspCommand,
  type LspServerDeclaration,
} from "core/lsp/config.js";
import { loadAllPlugins } from "core/plugins/loader.js";

import type { LspClient, LspServerConfig } from "./client.js";

export interface RunningServer {
  name: string;
  client: LspClient;
  declaration: LspServerDeclaration;
  lastUsedAt: number;
}

const DEFAULT_IDLE_TIMEOUT_MS = 5 * 60_000;

export function configuredIdleTimeoutMs(): number {
  const raw = Number(process.env.TNT_LSP_IDLE_TIMEOUT_MS);
  return Number.isFinite(raw) && raw > 0 ? raw : DEFAULT_IDLE_TIMEOUT_MS;
}

/** Whether a declaration serves this file, by extension or file name. */
export function declarationSupportsFile(
  declaration: LspServerDeclaration,
  filePath: string,
): boolean {
  const map = declaration.extensionToLanguage;
  if (!map || Object.keys(map).length === 0) return true;
  const extension = path.extname(filePath).toLowerCase();
  const base = path.basename(filePath).toLowerCase();
  for (const key of Object.keys(map)) {
    const normalized = key.toLowerCase();
    if (normalized.startsWith(".")) {
      if (normalized === extension) return true;
    } else if (normalized === base || normalized === extension.slice(1)) {
      return true;
    }
  }
  return false;
}

/** A declared server together with the fields TNT reads beyond spawning it. */
interface ResolvedDeclaration {
  declaration: LspServerDeclaration;
  config: LspServerConfig;
}

/**
 * A plugin declares its servers as manifest data, so every field is validated
 * before a process is spawned: a malformed entry is skipped and named rather
 * than run.
 */
export function toResolvedDeclaration(
  raw: unknown,
): ResolvedDeclaration | null {
  const declaration = parseLspServerDeclaration(raw);
  if (!declaration) return null;
  return {
    declaration,
    config: {
      command: declaration.command,
      args: declaration.args,
      env: declaration.env,
      initializationOptions: declaration.initializationOptions,
      settings: declaration.settings,
      extensionToLanguage: declaration.extensionToLanguage,
    },
  };
}

export interface LspServerStatus {
  name: string;
  plugin: string;
  command: string;
  args: string[];
  rootMarkers: string[];
  extensions: string[];
  /** The workspace holds one of the server's root markers (or it declared none). */
  applicable: boolean;
  /** The command resolves from the project's bins or PATH. */
  installed: boolean;
  running: boolean;
  /** Was started for this workspace and reclaimed after sitting idle. */
  reclaimed: boolean;
  installHint?: string;
}

/**
 * What every declared server would do in this workspace, for `/lsp`: whether
 * its root markers match, whether its binary is installed, and whether it is
 * already running or was reclaimed after sitting idle. Nothing is started.
 */
export function describeServerStatuses(
  rootPath: string,
  running: ReadonlySet<string>,
  reclaimed: ReadonlySet<string>,
): LspServerStatus[] {
  const statuses: LspServerStatus[] = [];
  for (const server of loadAllPlugins().lspServers) {
    const resolved = toResolvedDeclaration(server.config);
    if (!resolved) continue;
    const { declaration } = resolved;
    const applicable =
      declaration.rootMarkers.length === 0 ||
      hasRootMarkers(rootPath, declaration.rootMarkers);
    statuses.push({
      name: server.name,
      plugin: server.plugin,
      command: declaration.command,
      args: declaration.args,
      rootMarkers: declaration.rootMarkers,
      extensions: Object.keys(declaration.extensionToLanguage ?? {}),
      applicable,
      installed: resolveLspCommand(declaration.command, rootPath) !== null,
      running: running.has(server.name),
      reclaimed: reclaimed.has(server.name),
      installHint: declaration.installHint,
    });
  }
  return statuses;
}

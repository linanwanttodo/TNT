import fs from "fs";
import path from "path";
import { pathToFileURL } from "url";

import { hasRootMarkers, resolveLspCommand } from "core/lsp/config.js";
import { loadAllPlugins } from "core/plugins/loader.js";
import { logger } from "core/util/log.js";
import { workspaceRoot as currentWorkspaceRoot } from "core/util/workspaceScope.js";

import { LspClient, LspDiagnostic } from "./client.js";
import {
  flattenDocumentSymbols,
  normalizeCallHierarchy,
  normalizeCompletion,
  normalizeLocations,
  renderHover,
  type LspCompletionItem,
} from "./normalize.js";
import {
  configuredIdleTimeoutMs,
  declarationSupportsFile,
  describeServerStatuses,
  toResolvedDeclaration,
  type LspServerStatus,
  type RunningServer,
} from "./serverDeclarations.js";

export { COMPLETION_KINDS } from "./normalize.js";
export type { LspCompletionItem } from "./normalize.js";

const DIAGNOSTIC_TIMEOUT_MS = 3_000;
const POLL_INTERVAL_MS = 50;

/**
 * The subset of the LSP symbol shape the CLI reads. A server may answer with
 * SymbolInformation or WorkspaceSymbol; both carry a location and a name.
 */
export interface LspSymbol {
  name: string;
  kind?: number;
  containerName?: string;
  location?: {
    uri?: string;
    range?: { start?: { line?: number; character?: number } };
  };
}

export interface LspLocation {
  uri?: string;
  range?: { start?: { line?: number; character?: number } };
}

export interface LspCallSite {
  name: string;
  uri?: string;
  /** Line counting from 1, as an editor shows it. */
  line?: number;
  /** Column counting from 1. */
  character?: number;
}

export interface LspCallHierarchy {
  symbol: string;
  direction: "incoming" | "outgoing";
  sites: LspCallSite[];
}

export interface LspDocumentSymbol {
  name: string;
  kind?: number;
  /** Nesting level; a top-level declaration is 0. */
  depth: number;
  line?: number;
  character?: number;
}

/**
 * Keeps plugin language servers alive for a workspace and remembers the last
 * diagnostics each one published. Servers start lazily on the first request so
 * a session that never asks pays nothing for them.
 */
export class LspManager {
  private readonly servers = new Map<string, RunningServer>();
  private readonly diagnostics = new Map<string, LspDiagnostic[]>();
  private readonly reclaimed = new Set<string>();
  private starting: Promise<void> | null = null;
  private rootPath: string | null = null;
  private idleTimer: NodeJS.Timeout | null = null;
  private readonly idleTimeoutMs: number;

  constructor(idleTimeoutMs: number = configuredIdleTimeoutMs()) {
    this.idleTimeoutMs = idleTimeoutMs;
  }

  /**
   * Start the declared servers this workspace needs. Without a file that is
   * every applicable server (the workspace-symbol query needs them all);
   * with a file only the servers whose declaration covers that file start.
   * Nothing is spawned for a server that is already running.
   */
  async ensureStarted(rootPath: string, filePath?: string): Promise<number> {
    this.rootPath = rootPath;
    if (this.starting) await this.starting;
    this.starting = this.startEligible(rootPath, filePath).finally(() => {
      this.starting = null;
    });
    await this.starting;
    if (!filePath) return this.servers.size;
    const absolute = path.resolve(filePath);
    return [...this.servers.values()].filter((server) =>
      declarationSupportsFile(server.declaration, absolute),
    ).length;
  }

  private async startEligible(
    rootPath: string,
    filePath?: string,
  ): Promise<void> {
    const absolute = filePath ? path.resolve(filePath) : undefined;
    const declared = loadAllPlugins().lspServers;
    // typescript-language-server and the native `tsc --lsp` speak the same
    // language; prefer the former when both binaries exist rather than
    // paying for two TypeScript servers.
    const preferTypescriptLs = declared.some((server) => {
      if (!server.name.endsWith("-typescript-language-server")) return false;
      const parsed = toResolvedDeclaration(server.config);
      return (
        parsed !== null &&
        resolveLspCommand(parsed.declaration.command, rootPath) !== null
      );
    });
    for (const server of declared) {
      if (this.servers.has(server.name)) continue;
      const resolved = toResolvedDeclaration(server.config);
      if (!resolved) {
        logger.warn(
          `Skipping language server ${server.name}: no usable command`,
        );
        continue;
      }
      if (preferTypescriptLs && server.name.endsWith("-typescript-native")) {
        continue;
      }
      const { declaration, config } = resolved;
      if (
        declaration.rootMarkers.length > 0 &&
        !hasRootMarkers(rootPath, declaration.rootMarkers)
      ) {
        continue;
      }
      if (absolute && !declarationSupportsFile(declaration, absolute)) {
        continue;
      }
      const executable = resolveLspCommand(declaration.command, rootPath);
      if (!executable) {
        logger.warn(
          `Language server ${server.name} is not installed (${declaration.command})${declaration.installHint ? `: ${declaration.installHint}` : ""}`,
        );
        continue;
      }
      try {
        const client = await LspClient.start(
          { ...config, command: executable },
          {
            rootPath,
            onDiagnostics: (uri, published) => {
              this.diagnostics.set(uri, published);
            },
            onServerError: (message) => {
              logger.warn(`Language server ${server.name}: ${message}`);
              this.servers.delete(server.name);
            },
          },
        );
        this.servers.set(server.name, {
          name: server.name,
          client,
          declaration,
          lastUsedAt: Date.now(),
        });
        this.reclaimed.delete(server.name);
      } catch (error) {
        logger.warn(
          `Language server ${server.name} did not start: ${(error as Error).message}`,
        );
      }
    }
  }

  /** The running servers that serve this file; starts them on first use. */
  private async clientsForFile(absolute: string): Promise<RunningServer[]> {
    const root = this.rootPath ?? path.dirname(absolute);
    await this.ensureStarted(root, absolute);
    return [...this.servers.values()].filter((server) =>
      declarationSupportsFile(server.declaration, absolute),
    );
  }

  private touch(entries: RunningServer[]): RunningServer[] {
    const now = Date.now();
    for (const entry of entries) entry.lastUsedAt = now;
    if (entries.length > 0) this.scheduleIdleSweep();
    return entries;
  }

  private scheduleIdleSweep(): void {
    if (this.idleTimer || this.idleTimeoutMs <= 0) return;
    const arm = () => {
      this.idleTimer = setTimeout(() => {
        this.idleTimer = null;
        void this.sweepIdle();
      }, this.idleTimeoutMs);
      this.idleTimer.unref?.();
    };
    arm();
  }

  /**
   * Stop servers that have not been asked anything for the idle window. They
   * remain declared, so the next matching request starts a fresh one.
   */
  async sweepIdle(): Promise<string[]> {
    const now = Date.now();
    const idle = [...this.servers.values()].filter(
      (server) => now - server.lastUsedAt >= this.idleTimeoutMs,
    );
    for (const server of idle) {
      this.servers.delete(server.name);
      this.reclaimed.add(server.name);
      await server.client.dispose().catch(() => {});
    }
    if (this.servers.size > 0) this.scheduleIdleSweep();
    return idle.map((server) => server.name);
  }

  describeServers(rootPath: string): LspServerStatus[] {
    return describeServerStatuses(
      rootPath,
      new Set(this.servers.keys()),
      this.reclaimed,
    );
  }

  runningServers(): string[] {
    return [...this.servers.keys()].sort();
  }

  /**
   * Asks for the completions a server offers at a position. The answer may be
   * a list or a list wrapper, and servers are free to return either.
   */
  async completionAt(
    filePath: string,
    line: number,
    character: number,
  ): Promise<LspCompletionItem[]> {
    const absolute = path.resolve(filePath);
    let text: string;
    try {
      text = fs.readFileSync(absolute, "utf-8");
    } catch {
      return [];
    }
    const entries = this.touch(await this.clientsForFile(absolute));
    const clients = entries.map((entry) => entry.client);
    for (const client of clients) {
      client.openOrUpdate(absolute, text);
      try {
        const answer = await client.request("textDocument/completion", {
          textDocument: { uri: pathToFileURL(absolute).toString() },
          position: { line: line - 1, character: character - 1 },
        });
        const items = normalizeCompletion(answer);
        if (items.length > 0) return items;
      } catch {
        continue;
      }
    }
    return [];
  }

  /**
   * Reads the signature a server reports for a position. The document is opened
   * first, since a server is not obliged to answer for a file it never saw.
   */
  async hoverAt(
    filePath: string,
    line: number,
    character: number,
  ): Promise<string | null> {
    const absolute = path.resolve(filePath);
    let text: string;
    try {
      text = fs.readFileSync(absolute, "utf-8");
    } catch {
      return null;
    }
    const entries = this.touch(await this.clientsForFile(absolute));
    const clients = entries.map((entry) => entry.client);
    for (const client of clients) {
      client.openOrUpdate(absolute, text);
      try {
        const answer = await client.request("textDocument/hover", {
          textDocument: { uri: pathToFileURL(absolute).toString() },
          // LSP positions are zero-based; callers count from one.
          position: { line: line - 1, character: character - 1 },
        });
        const rendered = renderHover(answer);
        if (rendered) return rendered;
      } catch {
        continue;
      }
    }
    return null;
  }

  /**
   * Asks every running server for symbols matching a query and merges the
   * answers. One server failing does not hide another's results.
   */
  async findSymbols(query: string): Promise<LspSymbol[]> {
    const trimmed = query.trim();
    if (!trimmed) return [];
    const entries = this.touch([...this.servers.values()]);
    const clients = entries.map((entry) => entry.client);
    const answers = await Promise.all(
      clients.map(async (client) => {
        try {
          return (await client.request("workspace/symbol", {
            query: trimmed,
          })) as LspSymbol[] | null;
        } catch {
          return null;
        }
      }),
    );
    const symbols: LspSymbol[] = [];
    for (const answer of answers) {
      if (Array.isArray(answer)) symbols.push(...answer);
    }
    return symbols;
  }

  /**
   * Every place a server reports for the symbol at a position. Each server is
   * tried until one answers with references; a server that does not index the
   * project answers with nothing, which is not the same as no references.
   */
  async referencesAt(
    filePath: string,
    line: number,
    character: number,
    includeDeclaration = true,
  ): Promise<LspLocation[]> {
    const absolute = path.resolve(filePath);
    let text: string;
    try {
      text = fs.readFileSync(absolute, "utf-8");
    } catch {
      return [];
    }
    const entries = this.touch(await this.clientsForFile(absolute));
    const clients = entries.map((entry) => entry.client);
    for (const client of clients) {
      client.openOrUpdate(absolute, text);
      try {
        const answer = await client.request("textDocument/references", {
          textDocument: { uri: pathToFileURL(absolute).toString() },
          position: { line: line - 1, character: character - 1 },
          context: { includeDeclaration },
        });
        if (Array.isArray(answer) && answer.length > 0) {
          return answer as LspLocation[];
        }
      } catch {
        continue;
      }
    }
    return [];
  }

  /**
   * The call hierarchy around a position. The protocol needs two requests -
   * prepare, then incoming or outgoing for the prepared item - so a server that
   * supports neither yields null rather than a misleading empty list.
   */
  async callHierarchyAt(
    filePath: string,
    line: number,
    character: number,
    direction: "incoming" | "outgoing",
  ): Promise<LspCallHierarchy | null> {
    const absolute = path.resolve(filePath);
    let text: string;
    try {
      text = fs.readFileSync(absolute, "utf-8");
    } catch {
      return null;
    }
    const entries = this.touch(await this.clientsForFile(absolute));
    const clients = entries.map((entry) => entry.client);
    for (const client of clients) {
      client.openOrUpdate(absolute, text);
      try {
        const prepared = await client.request(
          "textDocument/prepareCallHierarchy",
          {
            textDocument: { uri: pathToFileURL(absolute).toString() },
            position: { line: line - 1, character: character - 1 },
          },
        );
        const item = Array.isArray(prepared) ? prepared[0] : undefined;
        if (!item || typeof item !== "object") {
          continue;
        }
        const answer = await client.request(
          direction === "incoming"
            ? "callHierarchy/incomingCalls"
            : "callHierarchy/outgoingCalls",
          { item },
        );
        return normalizeCallHierarchy(item, answer, direction);
      } catch {
        continue;
      }
    }
    return null;
  }

  /**
   * The definition or implementation of the symbol at a position. A server may
   * answer with Location, Location[], or LocationLink[]; all three become the
   * same shape so callers do not have to know which dialect answered.
   */
  async definitionAt(
    filePath: string,
    line: number,
    character: number,
    kind: "definition" | "implementation",
  ): Promise<LspLocation[]> {
    const absolute = path.resolve(filePath);
    let text: string;
    try {
      text = fs.readFileSync(absolute, "utf-8");
    } catch {
      return [];
    }
    const entries = this.touch(await this.clientsForFile(absolute));
    const clients = entries.map((entry) => entry.client);
    for (const client of clients) {
      client.openOrUpdate(absolute, text);
      try {
        const answer = await client.request(
          kind === "definition"
            ? "textDocument/definition"
            : "textDocument/implementation",
          {
            textDocument: { uri: pathToFileURL(absolute).toString() },
            position: { line: line - 1, character: character - 1 },
          },
        );
        const locations = normalizeLocations(answer);
        if (locations.length > 0) {
          return locations;
        }
      } catch {
        continue;
      }
    }
    return [];
  }

  /**
   * The declarations in one file. Servers answer with either a hierarchical
   * DocumentSymbol tree or a flat SymbolInformation list; both become the same
   * depth-tagged outline.
   */
  async documentSymbols(filePath: string): Promise<LspDocumentSymbol[]> {
    const absolute = path.resolve(filePath);
    let text: string;
    try {
      text = fs.readFileSync(absolute, "utf-8");
    } catch {
      return [];
    }
    const entries = this.touch(await this.clientsForFile(absolute));
    const clients = entries.map((entry) => entry.client);
    for (const client of clients) {
      client.openOrUpdate(absolute, text);
      try {
        const answer = await client.request("textDocument/documentSymbol", {
          textDocument: { uri: pathToFileURL(absolute).toString() },
        });
        if (Array.isArray(answer) && answer.length > 0) {
          return flattenDocumentSymbols(answer);
        }
      } catch {
        continue;
      }
    }
    return [];
  }

  /**
   * Opens a document in every running server and waits a bounded time for the
   * diagnostics. A server that never answers yields the empty list rather than
   * blocking the caller.
   */
  async collectDiagnostics(filePath: string): Promise<LspDiagnostic[]> {
    const absolute = path.resolve(filePath);
    const uri = pathToFileURL(absolute).toString();
    const entries = this.touch(await this.clientsForFile(absolute));
    const clients = entries.map((entry) => entry.client);
    if (clients.length === 0) return [];

    this.diagnostics.delete(uri);
    let text: string;
    try {
      text = fs.readFileSync(absolute, "utf-8");
    } catch {
      return [];
    }
    for (const client of clients) {
      // A repeated didOpen is a protocol error, so a second request for the
      // same file is sent as a change instead.
      client.openOrUpdate(absolute, text);
    }

    const deadline = Date.now() + DIAGNOSTIC_TIMEOUT_MS;
    while (Date.now() < deadline) {
      const published = this.diagnostics.get(uri);
      if (published) return published;
      await new Promise((resolve) => setTimeout(resolve, POLL_INTERVAL_MS));
    }
    return this.diagnostics.get(uri) ?? [];
  }

  /**
   * The exit-time counterpart of dispose: a process that is going away cannot
   * await a protocol shutdown, and a language server left running would outlive
   * the session that started it.
   */
  stopAllNow(): void {
    if (this.idleTimer) {
      clearTimeout(this.idleTimer);
      this.idleTimer = null;
    }
    const clients = [...this.servers.values()].map((entry) => entry.client);
    this.servers.clear();
    this.diagnostics.clear();
    this.reclaimed.clear();
    for (const client of clients) {
      client.killNow();
    }
  }

  async dispose(): Promise<void> {
    if (this.idleTimer) {
      clearTimeout(this.idleTimer);
      this.idleTimer = null;
    }
    const clients = [...this.servers.values()].map((entry) => entry.client);
    this.servers.clear();
    this.diagnostics.clear();
    this.reclaimed.clear();
    await Promise.all(
      clients.map((client) => client.dispose().catch(() => {})),
    );
  }
}

const managers = new Map<string, LspManager>();
let exitCleanupRegistered = false;

export function getLspManager(
  rootPath: string = currentWorkspaceRoot(),
): LspManager {
  const root = path.resolve(rootPath);
  let manager = managers.get(root);
  if (!manager) {
    manager = new LspManager();
    managers.set(root, manager);
    if (!exitCleanupRegistered) {
      exitCleanupRegistered = true;
      process.once("exit", () => {
        for (const active of managers.values()) active.stopAllNow();
      });
    }
  }
  return manager;
}

export async function disposeLspManager(
  rootPath: string = currentWorkspaceRoot(),
): Promise<void> {
  const root = path.resolve(rootPath);
  const manager = managers.get(root);
  if (!manager) return;
  await manager.dispose();
  if (managers.get(root) === manager) managers.delete(root);
}

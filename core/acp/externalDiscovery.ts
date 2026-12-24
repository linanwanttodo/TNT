/**
 * Discover ACP backends configured by other local tools.
 *
 * Zed, JetBrains Air, the legacy `~/.jetbrains` directory and Android
 * Studio all store ACP agents under an `agent_servers` (or `agentServers`)
 * map of display name to `{ command, args?, env? }`. The shapes are close
 * enough that one parser covers them; each source only differs in where
 * the file lives and how it is labelled.
 *
 * Reads are strictly read-only: TNT never writes to or rewrites another
 * tool's configuration. A missing file is normal, an unreadable or
 * malformed file is reported in `warnings` and skipped, and the remaining
 * sources still load.
 */

import fs from "fs";
import os from "os";
import path from "path";

import type { KernelConfig } from "../meeting/node/kernels.js";

export type ExternalAcpSourceId =
  "zed" | "jetbrains-air" | "jetbrains-legacy" | "android-studio";

export interface ExternalAcpSourceDefinition {
  id: ExternalAcpSourceId;
  label: string;
  /** Candidate settings files, relative to the user's home directory. */
  relativePaths: ReadonlyArray<readonly string[]>;
}

export const EXTERNAL_ACP_SOURCES: readonly ExternalAcpSourceDefinition[] = [
  {
    id: "zed",
    label: "Zed",
    relativePaths: [[".config", "zed", "settings.json"]],
  },
  {
    id: "jetbrains-air",
    label: "JetBrains Air",
    relativePaths: [[".config", "JetBrains", "Air", "acp.json"]],
  },
  {
    id: "jetbrains-legacy",
    label: "JetBrains (legacy)",
    relativePaths: [[".jetbrains", "acp.json"]],
  },
  {
    id: "android-studio",
    label: "Android Studio",
    relativePaths: [[".android", "studio", "agent", "acp.json"]],
  },
];

export interface DiscoveredExternalBackend {
  name: string;
  command: string;
  args?: string[];
  env?: Record<string, string>;
  source: ExternalAcpSourceId;
  sourceLabel: string;
  sourcePath: string;
}

export interface ExternalDiscoveryOptions {
  /** Defaults to the current user's home directory. */
  homeDir?: string;
  /** Restrict the scan to these sources; defaults to every source. */
  sources?: readonly ExternalAcpSourceId[];
}

export interface ExternalDiscoveryResult {
  backends: DiscoveredExternalBackend[];
  warnings: string[];
  /** Existing files that were parsed (a missing file is not listed). */
  files: string[];
}

/**
 * Strip `//` and block comments plus trailing commas from JSON with
 * comments (Zed's settings file). String contents are preserved verbatim.
 * Returns the input with comments replaced by spaces/newlines so offsets
 * stay stable enough for JSON.parse error messages to be readable.
 */
export function stripJsonComments(input: string): string {
  let out = "";
  let index = 0;
  let inString = false;
  while (index < input.length) {
    const char = input[index];
    const next = input[index + 1];
    if (inString) {
      out += char;
      if (char === "\\" && index + 1 < input.length) {
        out += next;
        index += 2;
        continue;
      }
      if (char === '"') inString = false;
      index += 1;
      continue;
    }
    if (char === '"') {
      inString = true;
      out += char;
      index += 1;
      continue;
    }
    if (char === "/" && next === "/") {
      while (index < input.length && input[index] !== "\n") {
        out += " ";
        index += 1;
      }
      continue;
    }
    if (char === "/" && next === "*") {
      out += "  ";
      index += 2;
      while (index < input.length) {
        if (input[index] === "*" && input[index + 1] === "/") {
          out += "  ";
          index += 2;
          break;
        }
        out += input[index] === "\n" ? "\n" : " ";
        index += 1;
      }
      continue;
    }
    out += char;
    index += 1;
  }
  return stripTrailingCommas(out);
}

function stripTrailingCommas(input: string): string {
  let out = "";
  let inString = false;
  for (let index = 0; index < input.length; index += 1) {
    const char = input[index];
    if (inString) {
      out += char;
      if (char === "\\" && index + 1 < input.length) {
        out += input[index + 1];
        index += 1;
      } else if (char === '"') {
        inString = false;
      }
      continue;
    }
    if (char === '"') {
      inString = true;
      out += char;
      continue;
    }
    if (char === ",") {
      let cursor = index + 1;
      while (cursor < input.length && /\s/.test(input[cursor])) cursor += 1;
      if (input[cursor] === "}" || input[cursor] === "]") continue;
    }
    out += char;
  }
  return out;
}

function parseAgentServers(
  document: unknown,
  source: ExternalAcpSourceDefinition,
  sourcePath: string,
  warnings: string[],
): DiscoveredExternalBackend[] {
  if (!document || typeof document !== "object" || Array.isArray(document)) {
    warnings.push(`${sourcePath}: settings root must be a JSON object.`);
    return [];
  }
  const record = document as Record<string, unknown>;
  const raw = record.agent_servers ?? record.agentServers;
  if (raw === undefined || raw === null) return [];
  if (typeof raw !== "object" || Array.isArray(raw)) {
    warnings.push(`${sourcePath}: agent_servers must be an object.`);
    return [];
  }
  const backends: DiscoveredExternalBackend[] = [];
  for (const [rawName, rawEntry] of Object.entries(
    raw as Record<string, unknown>,
  )) {
    const name = rawName.trim();
    if (!name) continue;
    if (!rawEntry || typeof rawEntry !== "object" || Array.isArray(rawEntry)) {
      warnings.push(
        `${sourcePath}: entry "${rawName}" must be an object; skipped.`,
      );
      continue;
    }
    const entry = rawEntry as Record<string, unknown>;
    if (entry.command === undefined) continue;
    if (typeof entry.command !== "string" || !entry.command.trim()) {
      warnings.push(
        `${sourcePath}: entry "${rawName}" needs a non-empty command; skipped.`,
      );
      continue;
    }
    const args = entry.args;
    if (
      args !== undefined &&
      (!Array.isArray(args) || args.some((arg) => typeof arg !== "string"))
    ) {
      warnings.push(
        `${sourcePath}: entry "${rawName}" args must be an array of strings; skipped.`,
      );
      continue;
    }
    const env = entry.env;
    if (
      env !== undefined &&
      (typeof env !== "object" ||
        env === null ||
        Array.isArray(env) ||
        Object.values(env).some((value) => typeof value !== "string"))
    ) {
      warnings.push(
        `${sourcePath}: entry "${rawName}" env must be an object of string values; skipped.`,
      );
      continue;
    }
    backends.push({
      name,
      command: entry.command.trim(),
      ...(Array.isArray(args) && args.length > 0
        ? { args: [...(args as string[])] }
        : {}),
      ...(env &&
      typeof env === "object" &&
      Object.keys(env as Record<string, string>).length > 0
        ? { env: { ...(env as Record<string, string>) } }
        : {}),
      source: source.id,
      sourceLabel: source.label,
      sourcePath,
    });
  }
  return backends;
}

export function discoverExternalAcpBackends(
  options: ExternalDiscoveryOptions = {},
): ExternalDiscoveryResult {
  const home = options.homeDir ?? os.homedir();
  const allowed = options.sources ? new Set(options.sources) : undefined;
  const backends: DiscoveredExternalBackend[] = [];
  const warnings: string[] = [];
  const files: string[] = [];

  for (const source of EXTERNAL_ACP_SOURCES) {
    if (allowed && !allowed.has(source.id)) continue;
    for (const relative of source.relativePaths) {
      const sourcePath = path.join(home, ...relative);
      let text: string;
      try {
        text = fs.readFileSync(sourcePath, "utf8");
      } catch (error) {
        if (
          error &&
          typeof error === "object" &&
          (error as NodeJS.ErrnoException).code === "ENOENT"
        ) {
          continue;
        }
        warnings.push(`${sourcePath}: could not be read; skipped.`);
        continue;
      }
      let document: unknown;
      try {
        document = JSON.parse(stripJsonComments(text));
      } catch {
        warnings.push(`${sourcePath}: invalid JSON; skipped.`);
        continue;
      }
      files.push(sourcePath);
      backends.push(
        ...parseAgentServers(document, source, sourcePath, warnings),
      );
    }
  }

  return { backends: dedupeDiscoveredBackends(backends), warnings, files };
}

/** Deduplicate by display name plus command, keeping the first source. */
export function dedupeDiscoveredBackends(
  backends: readonly DiscoveredExternalBackend[],
): DiscoveredExternalBackend[] {
  const seen = new Set<string>();
  const unique: DiscoveredExternalBackend[] = [];
  for (const backend of backends) {
    const key = `${backend.name.trim().toLowerCase()}\u0000${backend.command.trim()}`;
    if (seen.has(key)) continue;
    seen.add(key);
    unique.push(backend);
  }
  return unique;
}

export function kernelIdFromName(name: string): string {
  const slug = name
    .trim()
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, "-")
    .replace(/^-+|-+$/g, "");
  return slug || "external";
}

function kernelDedupeKey(name: string, command: string): string {
  return `${name.trim().toLowerCase()}\u0000${command.trim()}`;
}

export interface MergeDiscoveredOptions {
  configured: readonly KernelConfig[];
  discovered: readonly DiscoveredExternalBackend[];
  /** Ids owned by built-in kernels; discovered ids never reuse them. */
  reservedIds?: readonly string[];
}

/**
 * Append discovered backends after the configured ones. A discovered
 * entry whose name+command matches a configured kernel is dropped; a
 * duplicate among discovered entries is dropped too. Ids are slugged from
 * the display name and suffixed when they collide.
 */
export function mergeDiscoveredKernels(options: MergeDiscoveredOptions): {
  kernels: KernelConfig[];
} {
  const configuredKeys = new Set(
    options.configured.map((kernel) =>
      kernelDedupeKey(kernel.name, kernel.command),
    ),
  );
  const takenIds = new Set<string>([
    ...(options.reservedIds ?? []),
    ...options.configured.map((kernel) => kernel.id),
  ]);
  const added: KernelConfig[] = [];
  for (const backend of dedupeDiscoveredBackends(options.discovered)) {
    if (configuredKeys.has(kernelDedupeKey(backend.name, backend.command))) {
      continue;
    }
    const base = kernelIdFromName(backend.name);
    let id = base;
    let suffix = 2;
    while (takenIds.has(id)) {
      id = `${base}-${suffix}`;
      suffix += 1;
    }
    takenIds.add(id);
    configuredKeys.add(kernelDedupeKey(backend.name, backend.command));
    added.push({
      id,
      name: backend.name,
      command: backend.command,
      ...(backend.args && backend.args.length > 0
        ? { args: [...backend.args] }
        : {}),
      ...(backend.env && Object.keys(backend.env).length > 0
        ? { env: { ...backend.env } }
        : {}),
      source: backend.sourceLabel,
    });
  }
  return { kernels: [...options.configured, ...added] };
}

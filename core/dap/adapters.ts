import * as fs from "node:fs";
import * as path from "node:path";

/**
 * Which debug adapters TNT knows how to start, and how a program picks one.
 *
 * An adapter is located by its command on PATH; nothing is downloaded. The
 * shipped table covers the four adapters people already have installed when
 * they debug from a terminal. A project can add or override entries in
 * `.tnt/dap.json` (or `~/.tnt/dap.json`) with the same shape:
 *
 *   { "adapters": { "my-adapter": { "command": "node", "args": ["adapter.js"] } } }
 */

export type DapConnectMode = "stdio" | "tcp";

export interface DapAdapterConfig {
  command: string;
  args?: string[];
  connectMode?: DapConnectMode;
  languages?: string[];
  fileTypes?: string[];
  launchDefaults?: Record<string, unknown>;
  attachDefaults?: Record<string, unknown>;
  /** Config shipped without an end-to-end run against a real adapter. */
  unverified?: boolean;
}

export interface ResolvedDapAdapter extends DapAdapterConfig {
  name: string;
  args: string[];
  connectMode: DapConnectMode;
  languages: string[];
  fileTypes: string[];
  launchDefaults: Record<string, unknown>;
  attachDefaults: Record<string, unknown>;
  resolvedCommand: string;
}

export const DEFAULT_DAP_ADAPTERS: Record<string, DapAdapterConfig> = {
  debugpy: {
    command: "python3",
    args: ["-m", "debugpy.adapter"],
    languages: ["python"],
    fileTypes: [".py"],
    launchDefaults: { justMyCode: true },
  },
  dlv: {
    command: "dlv",
    args: ["dap", "--listen=127.0.0.1:${port}"],
    connectMode: "tcp",
    languages: ["go"],
    fileTypes: [".go"],
    launchDefaults: { mode: "debug" },
  },
  gdb: {
    command: "gdb",
    args: ["--interpreter=dap", "--quiet"],
    languages: ["c", "cpp", "rust"],
    fileTypes: [".c", ".cc", ".cpp", ".h", ".hpp", ".rs"],
    unverified: true,
  },
  "lldb-dap": {
    command: "lldb-dap",
    languages: ["c", "cpp", "rust", "swift"],
    fileTypes: [".c", ".cc", ".cpp", ".h", ".hpp", ".rs", ".swift"],
    unverified: true,
  },
};

export interface AdapterOverrides {
  adapters?: Record<string, DapAdapterConfig>;
  [name: string]: unknown;
}

function normalizeConfig(
  value: unknown,
): Partial<DapAdapterConfig> | undefined {
  if (!value || typeof value !== "object") return undefined;
  const raw = value as Record<string, unknown>;
  const strings = (input: unknown): string[] | undefined =>
    Array.isArray(input)
      ? input.filter((entry): entry is string => typeof entry === "string")
      : undefined;
  const record = (input: unknown): Record<string, unknown> | undefined =>
    input && typeof input === "object" && !Array.isArray(input)
      ? { ...(input as Record<string, unknown>) }
      : undefined;
  const connectMode =
    raw.connectMode === "tcp" || raw.connectMode === "stdio"
      ? raw.connectMode
      : undefined;
  const partial: Partial<DapAdapterConfig> = {
    ...(typeof raw.command === "string" && raw.command.length > 0
      ? { command: raw.command }
      : {}),
    ...(strings(raw.args) ? { args: strings(raw.args) } : {}),
    ...(connectMode ? { connectMode } : {}),
    ...(strings(raw.languages) ? { languages: strings(raw.languages) } : {}),
    ...(strings(raw.fileTypes) ? { fileTypes: strings(raw.fileTypes) } : {}),
    ...(record(raw.launchDefaults)
      ? { launchDefaults: record(raw.launchDefaults) }
      : {}),
    ...(record(raw.attachDefaults)
      ? { attachDefaults: record(raw.attachDefaults) }
      : {}),
  };
  return Object.keys(partial).length > 0 ? partial : undefined;
}

function readOverrides(
  file: string,
): Record<string, Partial<DapAdapterConfig>> {
  let parsed: AdapterOverrides;
  try {
    parsed = JSON.parse(fs.readFileSync(file, "utf8")) as AdapterOverrides;
  } catch {
    return {};
  }
  const source =
    parsed && typeof parsed === "object" && parsed.adapters
      ? parsed.adapters
      : (parsed as Record<string, unknown>);
  const result: Record<string, Partial<DapAdapterConfig>> = {};
  for (const [name, value] of Object.entries(source ?? {})) {
    const config = normalizeConfig(value);
    if (config) result[name] = config;
  }
  return result;
}

function configFiles(cwd: string): string[] {
  const files = [path.join(cwd, ".tnt", "dap.json")];
  const home = process.env.HOME;
  if (home) files.unshift(path.join(home, ".tnt", "dap.json"));
  return files;
}

export function getDapAdapterConfigs(
  cwd: string,
): Record<string, DapAdapterConfig> {
  let adapters: Record<string, DapAdapterConfig> = { ...DEFAULT_DAP_ADAPTERS };
  for (const file of configFiles(cwd)) {
    if (!fs.existsSync(file)) continue;
    const overrides = readOverrides(file);
    for (const [name, config] of Object.entries(overrides)) {
      const merged = { ...adapters[name], ...config };
      if (merged.command) adapters[name] = merged;
    }
  }
  return adapters;
}

export function findExecutable(
  command: string,
  pathEnv: string = process.env.PATH ?? "",
): string | null {
  if (command.includes("/") || command.includes("\\")) {
    return isExecutable(command) ? path.resolve(command) : null;
  }
  for (const dir of pathEnv.split(path.delimiter)) {
    if (!dir) continue;
    const candidate = path.join(dir, command);
    if (isExecutable(candidate)) return candidate;
  }
  return null;
}

function isExecutable(file: string): boolean {
  try {
    fs.accessSync(file, fs.constants.X_OK);
    return fs.statSync(file).isFile();
  } catch {
    return false;
  }
}

export function resolveDapAdapter(
  name: string,
  cwd: string,
): ResolvedDapAdapter | null {
  const configs = getDapAdapterConfigs(cwd);
  const config = configs[name];
  if (!config) return null;
  const resolvedCommand = findExecutable(config.command);
  if (!resolvedCommand) return null;
  return {
    name,
    ...config,
    args: config.args ?? [],
    connectMode: config.connectMode ?? "stdio",
    languages: config.languages ?? [],
    fileTypes: config.fileTypes ?? [],
    launchDefaults: config.launchDefaults ?? {},
    attachDefaults: config.attachDefaults ?? {},
    resolvedCommand,
  };
}

export function getAvailableAdapterNames(cwd: string): string[] {
  return Object.keys(getDapAdapterConfigs(cwd)).filter((name) =>
    resolveDapAdapter(name, cwd),
  );
}

export type AdapterSelection =
  | { kind: "adapter"; adapter: ResolvedDapAdapter }
  | { kind: "unavailable"; name: string; command: string }
  | { kind: "none" };

export function selectLaunchAdapter(
  program: string,
  cwd: string,
  explicit?: string,
): AdapterSelection {
  const configs = getDapAdapterConfigs(cwd);
  if (explicit) {
    const config = configs[explicit];
    if (!config) return { kind: "none" };
    const adapter = resolveDapAdapter(explicit, cwd);
    return adapter
      ? { kind: "adapter", adapter }
      : { kind: "unavailable", name: explicit, command: config.command };
  }
  const extension = path.extname(program).toLowerCase();
  const byExtension = Object.keys(configs).filter((name) =>
    (configs[name].fileTypes ?? []).includes(extension),
  );
  const candidates = extension
    ? byExtension
    : Object.keys(configs).filter((name) => name === "dlv");
  for (const name of candidates) {
    const adapter = resolveDapAdapter(name, cwd);
    if (adapter) return { kind: "adapter", adapter };
  }
  const missing = candidates[0];
  if (missing) {
    return {
      kind: "unavailable",
      name: missing,
      command: configs[missing].command,
    };
  }
  return { kind: "none" };
}

export function selectAttachAdapter(
  cwd: string,
  explicit?: string,
): AdapterSelection {
  const configs = getDapAdapterConfigs(cwd);
  const names = explicit ? [explicit] : Object.keys(configs);
  for (const name of names) {
    const config = configs[name];
    if (!config) continue;
    const adapter = resolveDapAdapter(name, cwd);
    if (adapter) return { kind: "adapter", adapter };
    if (explicit) {
      return { kind: "unavailable", name, command: config.command };
    }
  }
  return { kind: "none" };
}

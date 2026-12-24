import fs from "fs";
import path from "path";

/**
 * The on-disk layout of the state directory (`~/.tnt`, or `TNT_GLOBAL_DIR`).
 *
 * Every persistent file the agent writes belongs to exactly one category so
 * `tnt storage`, the VS Code settings page and the caps all agree on what a
 * given directory holds. The canonical subdirectories are:
 *
 *   sessions/  conversations, trash, sidecars
 *   index/     code index, repo maps
 *   cache/     disposable downloads and spilled tool output
 *   logs/      logs, dev data, audit trail
 *   models/    downloaded local models (voice)
 *
 * Older releases scattered a few of these across the state root (`.utils`,
 * `tool-output`, `repo-map`, `.utils/voice-models`). `migrateLegacyStorage`
 * moves them into the canonical place once; readers that can meet a legacy
 * file before the migration ran are listed in `LEGACY_READ_PATHS`.
 */

export type StorageCategoryId =
  | "sessions"
  | "index"
  | "cache"
  | "logs"
  | "models"
  | "plugins"
  | "config"
  | "install"
  | "other";

export interface StorageCategoryDef {
  id: StorageCategoryId;
  label: string;
  description: string;
  /** Whether `tnt storage --clean <id>` / the GUI may delete it. */
  deletable: boolean;
}

export const STORAGE_CATEGORIES: readonly StorageCategoryDef[] = [
  {
    id: "sessions",
    label: "Sessions",
    description: "Conversations, trash, sidecars and input history",
    deletable: true,
  },
  {
    id: "index",
    label: "Index",
    description: "Code index, embeddings cache and repo maps",
    deletable: true,
  },
  {
    id: "cache",
    label: "Cache",
    description: "Disposable downloads and spilled tool output",
    deletable: true,
  },
  {
    id: "logs",
    label: "Logs",
    description: "Logs, dev data and the audit trail",
    deletable: true,
  },
  {
    id: "models",
    label: "Models",
    description: "Downloaded local models (voice)",
    deletable: true,
  },
  {
    id: "plugins",
    label: "Plugins",
    description: "Plugins, skills, agents, rules and team memory",
    deletable: true,
  },
  {
    id: "config",
    label: "Config",
    description: "Settings, models, credentials references and rules",
    deletable: true,
  },
  {
    id: "install",
    label: "Install",
    description: "Installed CLI program (use `tnt uninstall` to remove)",
    deletable: false,
  },
  {
    id: "other",
    label: "Other",
    description: "Files not yet assigned to a category",
    deletable: false,
  },
] as const;

export const STORAGE_CATEGORY_IDS: readonly StorageCategoryId[] =
  STORAGE_CATEGORIES.map((category) => category.id);

/** Top-level entry name -> category. Unknown entries fall into `other`. */
const ENTRY_CATEGORIES: Record<string, StorageCategoryId> = {
  sessions: "sessions",
  trash: "sessions",
  backups: "sessions",
  attachments: "sessions",
  "tool-results": "sessions",
  "cache-breaks": "sessions",
  "block-overflow": "sessions",
  "subagent-runs.json": "sessions",
  "input_history.json": "sessions",
  "input_history.jsonl": "sessions",

  index: "index",
  "repo-map": "index",
  "code-mode": "index",

  cache: "cache",
  "tool-output": "cache",

  logs: "logs",
  dev_data: "logs",
  audit: "logs",

  models: "models",

  plugins: "plugins",
  skills: "plugins",
  agents: "plugins",
  commands: "plugins",
  prompts: "plugins",
  rules: "plugins",
  teams: "plugins",
  memory: "plugins",
  themes: "plugins",

  ".tntrc.json": "config",
  ".tntignore": "config",
  ".continueignore": "config",
  ".continuerc.json": "config",
  ".migrations": "config",
  ".onboarding_complete": "config",
  ".retention-state.json": "config",
  ".storage-caps-state.json": "config",
  ".env": "config",
  ".local": "config",
  ".staging": "config",
  TNT: "config",
  "TNT.md": "config",
  automations: "config",
  "automations.json": "config",
  "config.ts": "config",
  "config.yaml": "config",
  "config.json": "config",
  "mcp.json": "config",
  mcpServers: "config",
  out: "config",
  "package.json": "config",
  "permissions.yaml": "config",
  "settings.json": "config",
  "trusted-projects.json": "config",
  "tsconfig.json": "config",
  types: "config",
  "webui-projects.json": "config",
  "webui-providers.json": "config",
  "webui-token": "config",
  workflows: "config",
  autonomous: "config",
  scheduled: "config",
  "zcode-home": "config",

  cli: "install",
};

/** Prefix rules for entries whose family shares a name stem (backups etc.). */
const ENTRY_PREFIX_CATEGORIES: {
  prefix: string;
  category: StorageCategoryId;
}[] = [
  { prefix: "config.yaml.bak", category: "config" },
  { prefix: "config.json.bak", category: "config" },
];

export function classifyRelativePath(
  relativePath: string,
): StorageCategoryId | null {
  const normalized = relativePath
    .split(path.sep)
    .join("/")
    .replace(/^\.\//, "")
    .replace(/\/+$/, "");
  if (!normalized) return null;
  // `.utils` itself is a mixed root (voice models live inside it on older
  // installs); its children classify individually.
  if (normalized === ".utils") return null;
  if (normalized.startsWith(".utils/")) {
    return normalized === ".utils/voice-models" ||
      normalized.startsWith(".utils/voice-models/")
      ? "models"
      : "cache";
  }
  const first = normalized.split("/")[0];
  const direct = ENTRY_CATEGORIES[first];
  if (direct) return direct;
  for (const rule of ENTRY_PREFIX_CATEGORIES) {
    if (first.startsWith(rule.prefix)) return rule.category;
  }
  return "other";
}

export interface LegacyMove {
  from: string;
  to: string;
}

/**
 * One-time consolidation moves. Each source is an old scattered location and
 * each destination the canonical directory the code now writes to. Order
 * matters: `.utils` is moved last, after its voice models were taken out.
 */
export const LEGACY_STORAGE_MOVES: readonly LegacyMove[] = [
  { from: ".utils/voice-models", to: "models/voice" },
  { from: "repo-map", to: "index/repo-map" },
  { from: "tool-output", to: "cache/tool-output" },
  { from: ".utils", to: "cache/utils" },
];

export interface StorageMigrationResult {
  moved: LegacyMove[];
  skipped: { move: LegacyMove; reason: string }[];
  errors: { move: LegacyMove; message: string }[];
}

function movePath(source: string, destination: string): void {
  fs.mkdirSync(path.dirname(destination), { recursive: true });
  try {
    fs.renameSync(source, destination);
  } catch (error) {
    if ((error as NodeJS.ErrnoException).code !== "EXDEV") throw error;
    fs.cpSync(source, destination, { recursive: true, dereference: false });
    fs.rmSync(source, { recursive: true, force: true });
  }
}

/**
 * Move legacy top-level data into the canonical subdirectories. Idempotent
 * and best-effort: a missing source or an existing destination is skipped,
 * and a failure leaves the legacy path readable through the fallbacks.
 */
export function migrateLegacyStorage(root: string): StorageMigrationResult {
  const result: StorageMigrationResult = {
    moved: [],
    skipped: [],
    errors: [],
  };
  for (const move of LEGACY_STORAGE_MOVES) {
    const source = path.join(root, move.from);
    const destination = path.join(root, move.to);
    let exists = false;
    try {
      fs.lstatSync(source);
      exists = true;
    } catch {
      exists = false;
    }
    if (!exists) continue;
    if (fs.existsSync(destination)) {
      result.skipped.push({
        move,
        reason: "destination already exists",
      });
      continue;
    }
    // Do not swallow voice models into the cache when their own move was
    // skipped because `models/voice` already existed.
    if (
      move.from === ".utils" &&
      fs.existsSync(path.join(root, ".utils", "voice-models"))
    ) {
      result.skipped.push({
        move,
        reason: "legacy voice models are still present",
      });
      continue;
    }
    try {
      movePath(source, destination);
      result.moved.push(move);
    } catch (error) {
      result.errors.push({
        move,
        message: error instanceof Error ? error.message : String(error),
      });
    }
  }
  return result;
}

export function storageConfigFiles(root: string): string[] {
  return [path.join(root, "settings.json"), path.join(root, "config.yaml")];
}

/** Canonical cache directory for downloaded tools (`~/.tnt/cache/utils`). */
export function storageUtilsDir(root: string): string {
  return path.join(root, "cache", "utils");
}

/**
 * Voice model directory. Reads prefer the canonical location but still find
 * the legacy `.utils/voice-models` tree when the one-time migration has not
 * run yet (for example in a host process started before the upgrade).
 */
export function storageVoiceModelsDir(
  root: string,
  options: { forRead?: boolean } = {},
): string {
  const canonical = path.join(root, "models", "voice");
  if (options.forRead) {
    const legacy = path.join(root, ".utils", "voice-models");
    if (!fs.existsSync(canonical) && fs.existsSync(legacy)) return legacy;
  }
  return canonical;
}

/** Repo map cache directory for the CLI agent's workspace map. */
export function storageRepoMapDir(
  root: string,
  options: { forRead?: boolean } = {},
): string {
  const canonical = path.join(root, "index", "repo-map");
  if (options.forRead) {
    const legacy = path.join(root, "repo-map");
    if (!fs.existsSync(canonical) && fs.existsSync(legacy)) return legacy;
  }
  return canonical;
}

export function storageToolOutputDir(root: string): string {
  return path.join(root, "cache", "tool-output");
}

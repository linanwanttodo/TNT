import readline from "readline";

import {
  collectStorageUsage,
  deleteStorageCategories,
  formatStorageBytes,
  maybeEnforceStorageCaps,
  migrateLegacyStorage,
  STORAGE_CATEGORIES,
  STORAGE_CATEGORY_IDS,
  type DeleteStorageCategoriesResult,
  type StorageCategoryId,
  type StorageUsageReport,
} from "core/storage/index.js";
import { globalDir } from "core/util/globalDir.js";
import { logger } from "core/util/log.js";

/**
 * `tnt storage` - category-by-category disk usage for the state directory,
 * with `--clean <categories>` to delete selected categories after
 * confirmation. Shares its classifier with the caps and the VS Code settings
 * page (core/storage).
 */

export interface StorageOptions {
  clean?: string;
  yes?: boolean;
  json?: boolean;
  root?: string;
  env?: Record<string, string | undefined>;
  now?: number;
  write?: (text: string) => void;
  confirm?: (question: string) => Promise<string>;
  isTTY?: boolean;
}

export interface StorageOutcome {
  report: StorageUsageReport;
  cleaned: boolean;
  needsConfirmation: boolean;
  deleteResult?: DeleteStorageCategoriesResult;
}

export function formatStorageReport(report: StorageUsageReport): string {
  const lines: string[] = [];
  lines.push(`TNT storage: ${report.root}`);
  lines.push(`Total: ${formatStorageBytes(report.totalBytes)}`);
  lines.push("");
  const width = Math.max(...report.categories.map((c) => c.label.length), 8);
  for (const category of report.categories) {
    if (category.sizeBytes === 0 && category.fileCount === 0) continue;
    const size = formatStorageBytes(category.sizeBytes).padStart(10);
    const files = `(${category.fileCount} files)`;
    const cap =
      category.maxBytes === undefined
        ? ""
        : `  cap ${formatStorageBytes(category.maxBytes)}` +
          (category.sizeBytes > category.maxBytes ? "  OVER CAP" : "");
    lines.push(`  ${category.label.padEnd(width)}  ${size}  ${files}${cap}`);
    lines.push(
      `  ${" ".repeat(width)}  ${category.description}` +
        (category.paths.length > 0 ? `  [${category.paths.join(", ")}]` : ""),
    );
  }
  lines.push("");
  lines.push("Config files:");
  for (const file of report.configFiles) lines.push(`  ${file}`);
  lines.push("");
  lines.push(
    "Caps: index " +
      `${formatStorageBytes(report.limits.indexMaxBytes)} (${report.limitSources.index}), ` +
      `cache ${formatStorageBytes(report.limits.cacheMaxBytes)} (${report.limitSources.cache})`,
  );
  lines.push(
    'Change caps in settings.json: "storage": { "indexMaxBytes": ..., "cacheMaxBytes": ... } ' +
      "or TNT_INDEX_MAX_BYTES / TNT_CACHE_MAX_BYTES.",
  );
  if (report.warnings.length > 0) {
    lines.push("");
    lines.push("Warnings:");
    for (const warning of report.warnings) lines.push(`  - ${warning}`);
  }
  lines.push("");
  lines.push(
    "Delete categories with: tnt storage --clean <sessions,index,cache,logs,models,plugins,config|all>",
  );
  return lines.join("\n");
}

function parseCleanSelection(raw: string): {
  categories: StorageCategoryId[];
  error?: string;
} {
  const tokens = raw
    .split(/[,\s]+/)
    .map((token) => token.trim().toLowerCase())
    .filter(Boolean);
  if (tokens.length === 0) {
    return { categories: [], error: "no categories named for --clean" };
  }
  if (tokens.includes("all")) {
    return {
      categories: STORAGE_CATEGORIES.filter(
        (category) => category.deletable,
      ).map((category) => category.id),
    };
  }
  const categories: StorageCategoryId[] = [];
  for (const token of tokens) {
    if (!(STORAGE_CATEGORY_IDS as readonly string[]).includes(token)) {
      return {
        categories: [],
        error: `unknown storage category: ${token} (expected ${STORAGE_CATEGORY_IDS.join(", ")})`,
      };
    }
    const definition = STORAGE_CATEGORIES.find((c) => c.id === token)!;
    if (!definition.deletable) {
      return {
        categories: [],
        error: `storage category "${token}" cannot be deleted here`,
      };
    }
    if (!categories.includes(definition.id)) categories.push(definition.id);
  }
  return { categories };
}

async function prompt(question: string): Promise<string> {
  const rl = readline.createInterface({
    input: process.stdin,
    output: process.stderr,
  });
  try {
    return await new Promise<string>((resolve) =>
      rl.question(question, resolve),
    );
  } finally {
    rl.close();
  }
}

export async function storageCommand(
  options: StorageOptions = {},
): Promise<StorageOutcome> {
  const root = options.root ?? globalDir();
  const write = options.write ?? ((text: string) => console.log(text));
  const report = await collectStorageUsage(root, {
    env: options.env,
    now: options.now,
  });
  const outcome: StorageOutcome = {
    report,
    cleaned: false,
    needsConfirmation: false,
  };

  if (!options.clean) {
    write(
      options.json
        ? JSON.stringify(report, null, 2)
        : formatStorageReport(report),
    );
    return outcome;
  }

  const selection = parseCleanSelection(options.clean);
  if (selection.error) {
    write(selection.error);
    return outcome;
  }
  const selected = report.categories.filter((category) =>
    selection.categories.includes(category.id),
  );
  const selectedBytes = selected.reduce(
    (sum, category) => sum + category.sizeBytes,
    0,
  );
  const selectionText = selected
    .map(
      (category) =>
        `${category.id} (${formatStorageBytes(category.sizeBytes)}, ${category.fileCount} files)`,
    )
    .join(", ");

  if (!options.yes) {
    const interactive =
      !options.json && (options.isTTY ?? Boolean(process.stdin.isTTY));
    if (!interactive) {
      outcome.needsConfirmation = true;
      write(formatStorageReport(report));
      write(
        `\nRefusing to delete ${selectionText} without confirmation: ` +
          "stdin is not a TTY. Re-run with --yes to delete it.",
      );
      return outcome;
    }
    write(formatStorageReport(report));
    const answer = await (options.confirm ?? prompt)(
      `\nDelete ${selectionText} (${formatStorageBytes(selectedBytes)})? [y/N] `,
    );
    if (!/^y(es)?$/i.test(answer.trim())) {
      outcome.needsConfirmation = true;
      write("Aborted; nothing was changed.");
      return outcome;
    }
  }

  const result = deleteStorageCategories(root, selection.categories);
  outcome.cleaned = true;
  outcome.deleteResult = result;
  const after = await collectStorageUsage(root, {
    env: options.env,
    now: options.now,
  });
  if (options.json) {
    write(JSON.stringify({ deleted: result, usage: after }, null, 2));
    return outcome;
  }
  write(
    `Deleted ${selection.categories.join(", ")}: ` +
      `${formatStorageBytes(result.freedBytes)} freed; ` +
      `now ${formatStorageBytes(after.totalBytes)} total.`,
  );
  for (const error of result.errors) {
    write(`  error: ${error.path}: ${error.message}`);
  }
  return outcome;
}

/**
 * Automatic cap enforcement, scheduled off the startup path like retention:
 * at most once a day, off with TNT_STORAGE_CAPS=off. Failures are logged and
 * never block the session.
 */
export function scheduleAutoStorageCaps(): void {
  setImmediate(() => {
    void (async () => {
      const result = await maybeEnforceStorageCaps(globalDir());
      if (!result.ran || !result.report) return;
      const report = result.report;
      if (report.actions.length > 0) {
        logger.info(
          `Storage caps: removed ${report.actions.length} entr(ies), ` +
            `freed ${formatStorageBytes(report.freedBytes)}.` +
            (report.degraded
              ? " The code index was dropped and needs reindexing."
              : "") +
            " Raise storage.indexMaxBytes / storage.cacheMaxBytes in settings.json to keep more.",
        );
      }
      for (const warning of report.warnings)
        logger.warn(`Storage caps: ${warning}`);
    })().catch((error: unknown) => {
      logger.debug(
        `Storage cap enforcement failed: ${
          error instanceof Error ? error.message : String(error)
        }`,
      );
    });
  });
}

/** Move legacy scattered state paths into the canonical layout (once). */
export function migrateStorageLayout(): void {
  try {
    migrateLegacyStorage(globalDir());
  } catch {
    // Best effort: readers keep legacy fallbacks if the move failed.
  }
}

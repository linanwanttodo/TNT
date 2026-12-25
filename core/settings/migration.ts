import fs from "fs";
import path from "path";

import * as YAML from "yaml";

import { writeFileAtomically } from "../util/atomicWrite";

import { normalizeLanguage, normalizeSettingsLayer } from "./merge";
import { validateSettingsLayer } from "./schema";
import { readSettingsFileSafe } from "./service";
import { isProjectExplicitlyTrusted, isRegularFile } from "./trust";

/**
 * One-time migration into unified settings (design §3.1/§3.2): config.yaml /
 * config.json models, globalContext sharedConfig + selections, *-state.json
 * toggles and multi-profile files converge into <globalDir>/settings.json.
 *
 * Idempotent via a marker file, backed up before writing, self-checked
 * after writing, rolled back on failure. Existing settings values always
 * win; migration only fills gaps.
 *
 * Deviation from design §3.1.5: legacy files are kept in place, NOT renamed
 * with a .migrated suffix. Core still reads config.yaml during the dual-read
 * window, so renaming would break the fallback; deletion/renaming is S4.
 */

export interface MigrationReport {
  status: "migrated" | "already" | "nothing" | "failed";
  backupDir?: string;
  migratedKeys: string[];
  dropped: string[];
  warnings: string[];
  plaintextSecretModels: string[];
  error?: string;
}

const MARKER_RELATIVE = path.join(".migrations", "unified-settings-v1.json");
const PROFILE_DIRS = ["assistants", "agents", "configs"] as const;
const STATE_FILES = [
  "memory-state.json",
  "commands-state.json",
  "skills-state.json",
  "subagents-state.json",
] as const;

function isRecord(value: unknown): value is Record<string, unknown> {
  return !!value && typeof value === "object" && !Array.isArray(value);
}

function readYamlSafe(file: string): Record<string, unknown> | null {
  try {
    const parsed: unknown = YAML.parse(fs.readFileSync(file, "utf-8"));
    return isRecord(parsed) ? parsed : null;
  } catch {
    return null;
  }
}

function mtimeMs(file: string): number {
  try {
    return fs.statSync(file).mtimeMs;
  } catch {
    return 0;
  }
}

function timestamp(now: Date): string {
  const pad = (n: number) => String(n).padStart(2, "0");
  return (
    `${now.getFullYear()}${pad(now.getMonth() + 1)}${pad(now.getDate())}` +
    `-${pad(now.getHours())}${pad(now.getMinutes())}${pad(now.getSeconds())}`
  );
}

interface MigrationContext {
  target: Record<string, unknown>;
  migratedKeys: Set<string>;
  dropped: string[];
  warnings: string[];
  plaintextSecretModels: string[];
}

/** Fill-only merge: existing values win, objects merge key-by-key. */
function fillValue(
  ctx: MigrationContext,
  target: Record<string, unknown>,
  key: string,
  value: unknown,
  topKey: string,
): void {
  if (value === undefined) return;
  const existing = target[key];
  if (existing === undefined) {
    target[key] = value;
    ctx.migratedKeys.add(topKey);
    return;
  }
  if (isRecord(existing) && isRecord(value)) {
    for (const [subKey, subValue] of Object.entries(value)) {
      fillValue(ctx, existing, subKey, subValue, topKey);
    }
  }
  // Scalars/arrays already present win outright.
}

function fillTop(ctx: MigrationContext, key: string, value: unknown): void {
  fillValue(ctx, ctx.target, key, value, key);
}

/** Models fill by name: existing entries win, new names append in order. */
function fillModels(
  ctx: MigrationContext,
  models: Record<string, unknown>[],
): void {
  if (models.length === 0) return;
  const existing = Array.isArray(ctx.target.models)
    ? (ctx.target.models as Record<string, unknown>[])
    : [];
  const names = new Set(existing.map((entry) => entry.name));
  let added = false;
  for (const model of models) {
    if (names.has(model.name)) continue;
    existing.push(model);
    names.add(model.name);
    added = true;
  }
  if (added || ctx.target.models === undefined) {
    ctx.target.models = existing;
    if (added) ctx.migratedKeys.add("models");
  }
}

/**
 * Convert config-file model entries to settings models. `title` (legacy
 * config.json) becomes `name`; unknown keys are preserved. Plaintext
 * apiKeys are kept as-is (moving them to a keychain needs user consent)
 * and reported.
 */
function convertModels(
  ctx: MigrationContext,
  rawModels: unknown,
  sourceLabel: string,
): Record<string, unknown>[] {
  if (!Array.isArray(rawModels)) return [];
  const models: Record<string, unknown>[] = [];
  for (const entry of rawModels) {
    if (!isRecord(entry)) {
      ctx.warnings.push(`${sourceLabel}: skipped a non-object model entry`);
      continue;
    }
    const name =
      typeof entry.name === "string"
        ? entry.name
        : typeof entry.title === "string"
          ? entry.title
          : undefined;
    if (!name) {
      ctx.warnings.push(`${sourceLabel}: skipped a model without a name`);
      continue;
    }
    const model: Record<string, unknown> = { ...entry, name };
    delete model.title;
    if (typeof model.apiKey === "string" && model.apiKey) {
      ctx.plaintextSecretModels.push(name);
    }
    models.push(model);
  }
  return models;
}

/** Write rules/prompts entries as Markdown files; never overwrite. */
function writeMarkdownEntries(
  ctx: MigrationContext,
  globalDir: string,
  kind: "rules" | "prompts",
  entries: unknown,
  sourceLabel: string,
): void {
  if (!Array.isArray(entries)) return;
  const dir = path.join(globalDir, kind);
  entries.forEach((entry, index) => {
    let name: string | undefined;
    let content: string | undefined;
    if (typeof entry === "string") {
      content = entry;
      name = `${path.basename(sourceLabel, path.extname(sourceLabel))}-${kind.slice(0, -1)}-${index + 1}`;
    } else if (isRecord(entry)) {
      name = typeof entry.name === "string" ? entry.name : undefined;
      const body = entry.content ?? entry.prompt ?? entry.rule;
      content = typeof body === "string" ? body : undefined;
      if (!content && typeof entry.uses === "string") {
        ctx.dropped.push(
          `${sourceLabel}: ${kind}[${index}] (uses: ${entry.uses})`,
        );
        return;
      }
    }
    if (!name || !content) {
      ctx.dropped.push(`${sourceLabel}: ${kind}[${index}]`);
      return;
    }
    const safeName = name.replace(/[^A-Za-z0-9._-]+/g, "-");
    let file = path.join(dir, `${safeName}.md`);
    let suffix = 2;
    while (fs.existsSync(file)) {
      file = path.join(dir, `${safeName}-${suffix}.md`);
      suffix += 1;
    }
    fs.mkdirSync(dir, { recursive: true });
    fs.writeFileSync(file, content.endsWith("\n") ? content : `${content}\n`);
    ctx.migratedKeys.add(kind);
  });
}

/** sharedConfig (globalContext) -> ui/autocomplete/indexing/telemetry. */
function migrateSharedConfig(
  ctx: MigrationContext,
  sharedConfig: Record<string, unknown>,
): void {
  const ui: Record<string, unknown> = {};
  for (const key of [
    "fontSize",
    "codeWrap",
    "showSessionTabs",
    "codeBlockToolbarPosition",
    "displayRawMarkdown",
    "showChatScrollbar",
    "continueAfterToolRejection",
    "disableSessionTitles",
  ]) {
    if (sharedConfig[key] !== undefined) ui[key] = sharedConfig[key];
  }
  if (Object.keys(ui).length > 0) fillTop(ctx, "ui", ui);

  const autocomplete: Record<string, unknown> = {};
  if (sharedConfig.useAutocompleteCache !== undefined) {
    autocomplete.useCache = sharedConfig.useAutocompleteCache;
  }
  if (sharedConfig.useAutocompleteMultilineCompletions !== undefined) {
    autocomplete.multiline = sharedConfig.useAutocompleteMultilineCompletions;
  }
  if (sharedConfig.disableAutocompleteInFiles !== undefined) {
    autocomplete.disableInFiles = sharedConfig.disableAutocompleteInFiles;
  }
  if (sharedConfig.modelTimeout !== undefined) {
    autocomplete.timeout = sharedConfig.modelTimeout;
  }
  if (sharedConfig.debounceDelay !== undefined) {
    autocomplete.debounce = sharedConfig.debounceDelay;
  }
  if (Object.keys(autocomplete).length > 0) {
    fillTop(ctx, "autocomplete", autocomplete);
  }

  if (typeof sharedConfig.disableIndexing === "boolean") {
    fillTop(ctx, "indexing", { enabled: !sharedConfig.disableIndexing });
  }
  if (typeof sharedConfig.allowAnonymousTelemetry === "boolean") {
    fillTop(ctx, "telemetry", {
      enabled: sharedConfig.allowAnonymousTelemetry,
    });
  }

  // Dead experimental switches do not enter the schema (design §2.2).
  for (const key of [
    "useChromiumForDocsCrawling",
    "readResponseTTS",
    "promptPath",
    "enableExperimentalTools",
    "onlyUseSystemMessageTools",
    "codebaseToolCallingOnly",
    "enableStaticContextualization",
  ]) {
    if (sharedConfig[key] !== undefined) {
      ctx.dropped.push(`sharedConfig.${key}`);
    }
  }
}

function writeMarker(globalDir: string, marker: Record<string, unknown>): void {
  const file = path.join(globalDir, MARKER_RELATIVE);
  fs.mkdirSync(path.dirname(file), { recursive: true });
  writeFileAtomically(file, `${JSON.stringify(marker, null, 2)}\n`);
}

const REPORT_RELATIVE = path.join(
  ".migrations",
  "unified-settings-v1-report.json",
);

function chmodQuiet(file: string, mode: number): void {
  try {
    fs.chmodSync(file, mode);
  } catch {
    // Filesystems without chmod must not fail the migration.
  }
}

/**
 * Persist the migration report (audit #15: it used to be returned to a
 * caller that discarded it). The report can name plaintext-secret models,
 * so it is written 0600 next to the marker.
 */
function writeReport(globalDir: string, report: MigrationReport): void {
  try {
    const file = path.join(globalDir, REPORT_RELATIVE);
    fs.mkdirSync(path.dirname(file), { recursive: true });
    writeFileAtomically(file, `${JSON.stringify(report, null, 2)}\n`);
    chmodQuiet(file, 0o600);
  } catch {
    // Report persistence is best-effort; the return value still carries it.
  }
}

/** Collect regular profile files under <base>/{assistants,agents,configs}. */
function collectProfileFiles(base: string): string[] {
  const found: string[] = [];
  for (const dir of PROFILE_DIRS) {
    const profileDir = path.join(base, dir);
    try {
      // Symlinked profile dirs and non-regular entries (dangling
      // links, directories named *.yaml) are never followed or read
      // (external audit I6).
      if (!fs.lstatSync(profileDir).isDirectory()) continue;
      for (const entry of fs.readdirSync(profileDir)) {
        if (!/\.ya?ml$/i.test(entry)) continue;
        const file = path.join(profileDir, entry);
        if (isRegularFile(file)) found.push(file);
      }
    } catch {
      // Directory absent: no profiles there.
    }
  }
  return found.sort();
}

/** Source files whose mtime decides whether a failed migration retries. */
function migrationSourceFiles(
  globalDir: string,
  cwd: string,
  fixedSources: string[],
): string[] {
  const sourceFiles = [...fixedSources];
  for (const base of [globalDir, path.join(cwd, ".tnt")]) {
    for (const dir of PROFILE_DIRS) {
      try {
        for (const entry of fs.readdirSync(path.join(base, dir))) {
          if (/\.ya?ml$/i.test(entry)) {
            sourceFiles.push(path.join(base, dir, entry));
          }
        }
      } catch {
        // Absent profile dir: nothing to watch.
      }
    }
  }
  return sourceFiles;
}

function retryAfterFailedMarker(
  priorMarker: Record<string, unknown>,
  sourceFiles: string[],
): boolean {
  const failedAt =
    typeof priorMarker.at === "string"
      ? Date.parse(priorMarker.at)
      : Number.NaN;
  return (
    Number.isNaN(failedAt) ||
    sourceFiles.some((file) => mtimeMs(file) > failedAt)
  );
}

function stringEntries(value: unknown): string[] {
  return Array.isArray(value)
    ? value.filter((entry): entry is string => typeof entry === "string")
    : [];
}

/** Surface the persisted first-run report instead of discarding it. */
function loadPriorReport(
  globalDir: string,
  priorMarker: Record<string, unknown>,
  markerPath: string,
  report: MigrationReport,
): void {
  const priorReport = readSettingsFileSafe(
    path.join(globalDir, REPORT_RELATIVE),
  );
  if (priorReport) {
    report.migratedKeys = stringEntries(priorReport.migratedKeys);
    report.dropped = stringEntries(priorReport.dropped);
    report.warnings = stringEntries(priorReport.warnings);
    report.plaintextSecretModels = stringEntries(
      priorReport.plaintextSecretModels,
    );
    if (typeof priorReport.backupDir === "string") {
      report.backupDir = priorReport.backupDir;
    }
  }
  if (priorMarker.status === "failed") {
    report.warnings.push(
      `previous migration failed (${String(priorMarker.error ?? "unknown error")}); ` +
        "fix the reported problem (migration then retries automatically) " +
        `or delete ${markerPath} to retry now`,
    );
  }
}

function applyProfileTrustGate(
  report: MigrationReport,
  cwd: string,
  globalProfileFiles: string[],
  projectProfileFiles: string[],
  projectTrusted: boolean,
): string[] {
  if (projectTrusted) {
    return [...globalProfileFiles, ...projectProfileFiles];
  }
  for (const file of projectProfileFiles) {
    report.dropped.push(
      `${path.relative(cwd, file)}: skipped, project is not trusted (models/rules/prompts are not promoted to user settings)`,
    );
  }
  if (projectProfileFiles.length > 0) {
    report.warnings.push(
      `skipped ${projectProfileFiles.length} untrusted project profile(s) under ${path.join(cwd, ".tnt")}; trust the project and delete the migration marker to migrate them`,
    );
  }
  return globalProfileFiles;
}

function createMigrationContext(
  existingRaw: Record<string, unknown> | null,
  existingNormalized: Record<string, unknown>,
  report: MigrationReport,
  settingsNeedsNormalization: boolean,
): MigrationContext {
  const ctx: MigrationContext = {
    target: { ...existingNormalized },
    migratedKeys: new Set(),
    dropped: report.dropped,
    warnings: report.warnings,
    plaintextSecretModels: report.plaintextSecretModels,
  };
  if (settingsNeedsNormalization) {
    // Alias normalization of the user's own settings (locale -> language,
    // enabledPlugins array -> object, ...) is an equivalent rewrite.
    for (const key of Object.keys(existingNormalized)) {
      if (
        JSON.stringify(existingRaw?.[key]) !==
        JSON.stringify(existingNormalized[key])
      ) {
        ctx.migratedKeys.add(key);
      }
    }
  }
  return ctx;
}

function copyBackupFiles(
  backupDir: string,
  backupSources: { source: string; name: string }[],
): void {
  fs.mkdirSync(backupDir, { recursive: true });
  // Backups can contain plaintext apiKeys: owner-only dir and files.
  chmodQuiet(backupDir, 0o700);
  for (const { source, name } of backupSources) {
    try {
      if (fs.statSync(source).isFile()) {
        const dest = path.join(backupDir, name);
        fs.copyFileSync(source, dest);
        chmodQuiet(dest, 0o600);
      }
    } catch {
      // Absent source: nothing to back up.
    }
  }
}

function migrateConfigFiles(
  ctx: MigrationContext,
  report: MigrationReport,
  globalDir: string,
  files: readonly (readonly [string, string])[],
): { configModel?: string; configModelMtime: number } {
  let configModel: string | undefined;
  let configModelMtime = 0;
  for (const [file, label] of files) {
    if (!fs.existsSync(file)) continue;
    const parsed =
      label === "config.yaml" ? readYamlSafe(file) : readSettingsFileSafe(file);
    if (!parsed) {
      report.warnings.push(`${label}: could not parse, skipped`);
      continue;
    }
    fillModels(ctx, convertModels(ctx, parsed.models, label));
    if (isRecord(parsed.providers)) {
      fillTop(ctx, "providers", parsed.providers);
      for (const [name, provider] of Object.entries(parsed.providers)) {
        if (isRecord(provider) && typeof provider.apiKey === "string") {
          report.plaintextSecretModels.push(`providers.${name}`);
        }
      }
    }
    if (configModel === undefined && typeof parsed.model === "string") {
      configModel = parsed.model;
      configModelMtime = mtimeMs(file);
    }
    writeMarkdownEntries(ctx, globalDir, "rules", parsed.rules, label);
    writeMarkdownEntries(ctx, globalDir, "prompts", parsed.prompts, label);
    for (const key of Object.keys(parsed)) {
      if (!["models", "providers", "model", "rules", "prompts"].includes(key)) {
        report.dropped.push(`${label}: ${key}`);
      }
    }
  }
  return { configModel, configModelMtime };
}

function collectModelRoles(
  ctx: MigrationContext,
  byProfile: Record<string, unknown>,
): string | undefined {
  let chatRoleModel: string | undefined;
  const modelRoles: Record<string, string> = {};
  for (const selections of Object.values(byProfile)) {
    if (!isRecord(selections)) continue;
    for (const [role, name] of Object.entries(selections)) {
      if (typeof name !== "string" || !name) continue;
      if (role === "chat") {
        chatRoleModel ??= name;
      } else if (modelRoles[role] === undefined) {
        modelRoles[role] = name;
      }
    }
  }
  if (Object.keys(modelRoles).length > 0) {
    fillTop(ctx, "modelRoles", modelRoles);
  }
  return chatRoleModel;
}

function migrateGlobalContext(
  ctx: MigrationContext,
  report: MigrationReport,
  globalContextPath: string,
): { cliSelectedModel?: string; chatRoleModel?: string } {
  if (!fs.existsSync(globalContextPath)) return {};
  const globalContext = readSettingsFileSafe(globalContextPath);
  if (!globalContext) {
    report.warnings.push("globalContext.json: could not parse, skipped");
    return {};
  }
  if (isRecord(globalContext.sharedConfig)) {
    migrateSharedConfig(ctx, globalContext.sharedConfig);
  }
  const cliSelectedModel =
    typeof globalContext.cliSelectedModel === "string"
      ? globalContext.cliSelectedModel
      : undefined;
  const chatRoleModel = isRecord(globalContext.selectedModelsByProfileId)
    ? collectModelRoles(ctx, globalContext.selectedModelsByProfileId)
    : undefined;
  return { cliSelectedModel, chatRoleModel };
}

function migrateStateFiles(ctx: MigrationContext, globalDir: string): void {
  const memoryState = readSettingsFileSafe(
    path.join(globalDir, "memory-state.json"),
  );
  if (memoryState && typeof memoryState.enabled === "boolean") {
    fillTop(ctx, "memory", { enabled: memoryState.enabled });
  }
  for (const [file, key] of [
    ["commands-state.json", "commands"],
    ["skills-state.json", "skills"],
  ] as const) {
    const state = readSettingsFileSafe(path.join(globalDir, file));
    if (state && Array.isArray(state.disabled)) {
      fillTop(ctx, key, {
        disabled: state.disabled.filter(
          (entry): entry is string => typeof entry === "string",
        ),
      });
    }
  }
  const subagentsState = readSettingsFileSafe(
    path.join(globalDir, "subagents-state.json"),
  );
  if (subagentsState && isRecord(subagentsState.agents)) {
    fillTop(ctx, "subagents", subagentsState.agents);
  }
}

function migrateProfileFile(
  ctx: MigrationContext,
  report: MigrationReport,
  globalDir: string,
  cwd: string,
  file: string,
): void {
  const parsed = readYamlSafe(file);
  const label = path.relative(
    file.startsWith(globalDir) ? globalDir : cwd,
    file,
  );
  if (!parsed) {
    report.warnings.push(`${label}: could not parse, skipped`);
    return;
  }
  const profileName = path.basename(file, path.extname(file));
  const models = convertModels(ctx, parsed.models, label);
  const existingNames = new Set(
    (Array.isArray(ctx.target.models)
      ? (ctx.target.models as Record<string, unknown>[])
      : []
    ).map((entry) => entry.name),
  );
  for (const model of models) {
    if (existingNames.has(model.name)) {
      let renamed = `${model.name} (${profileName})`;
      let suffix = 2;
      while (existingNames.has(renamed)) {
        renamed = `${model.name} (${profileName} ${suffix})`;
        suffix += 1;
      }
      report.warnings.push(
        `${label}: model "${model.name}" already exists, migrated as "${renamed}"`,
      );
      // Keep the plaintext report pointing at the final name.
      const plainIndex = report.plaintextSecretModels.lastIndexOf(
        model.name as string,
      );
      if (plainIndex >= 0) report.plaintextSecretModels[plainIndex] = renamed;
      model.name = renamed;
    }
    existingNames.add(model.name);
  }
  fillModels(ctx, models);
  writeMarkdownEntries(ctx, globalDir, "rules", parsed.rules, label);
  writeMarkdownEntries(ctx, globalDir, "prompts", parsed.prompts, label);
  for (const key of Object.keys(parsed)) {
    if (!["models", "rules", "prompts"].includes(key)) {
      report.dropped.push(`${label}: ${key}`);
    }
  }
}

function writeMigratedSettings(
  ctx: MigrationContext,
  report: MigrationReport,
  globalDir: string,
  settingsPath: string,
): void {
  const expectedModelCount = Array.isArray(ctx.target.models)
    ? ctx.target.models.length
    : 0;
  fs.mkdirSync(globalDir, { recursive: true });
  writeFileAtomically(settingsPath, `${JSON.stringify(ctx.target, null, 2)}\n`);
  try {
    fs.chmodSync(settingsPath, 0o600);
  } catch {
    // Best effort on filesystems without chmod.
  }

  const reread = readSettingsFileSafe(settingsPath);
  if (!reread) throw new Error("self-check: settings.json unreadable");
  const validated = validateSettingsLayer(
    normalizeSettingsLayer(reread),
    "user",
  );
  // Per-field degradation is not a migration failure (external audit
  // I7): one bad field (e.g. a pre-existing ui.fontSize string) used
  // to fail the whole migration, roll back every migrated value and
  // park a failed marker. The loader already drops bad fields
  // individually, so keep the migrated values and warn per field.
  // Only structural damage (unreadable file above) fails the check.
  for (const error of validated.errors) {
    report.warnings.push(
      `self-check: settings field ${error.key || "(root)"} will be ignored when loaded: ${error.message}`,
    );
  }
  const actualModelCount = validated.settings.models?.length ?? 0;
  if (actualModelCount !== expectedModelCount) {
    report.warnings.push(
      `self-check: ${expectedModelCount - actualModelCount} model entr${expectedModelCount - actualModelCount === 1 ? "y" : "ies"} ` +
        "will be ignored when loaded (see field warnings above)",
    );
  }
}

function hasBaseLegacySources(args: {
  globalDir: string;
  configYamlPath: string;
  configJsonPath: string;
  configTsPath: string;
  globalContextPath: string;
}): boolean {
  return (
    fs.existsSync(args.configYamlPath) ||
    fs.existsSync(args.configJsonPath) ||
    fs.existsSync(args.configTsPath) ||
    fs.existsSync(args.globalContextPath) ||
    STATE_FILES.some((file) => fs.existsSync(path.join(args.globalDir, file)))
  );
}

function onlyUntrustedProjectProfiles(args: {
  projectTrusted: boolean;
  projectProfileFiles: string[];
  globalProfileFiles: string[];
  hasBaseLegacySources: boolean;
  settingsNeedsNormalization: boolean;
}): boolean {
  return (
    !args.projectTrusted &&
    args.projectProfileFiles.length > 0 &&
    !args.hasBaseLegacySources &&
    args.globalProfileFiles.length === 0 &&
    !args.settingsNeedsNormalization
  );
}

function rollbackSettings(
  backupDir: string,
  settingsPath: string,
  existingRaw: Record<string, unknown> | null,
): void {
  try {
    const backedUp = path.join(backupDir, "settings.json");
    if (fs.existsSync(backedUp)) {
      fs.copyFileSync(backedUp, settingsPath);
    } else if (
      fs.existsSync(settingsPath) &&
      fs.statSync(settingsPath).isFile() &&
      existingRaw === null
    ) {
      fs.rmSync(settingsPath, { force: true });
    }
  } catch {
    // Rollback is best-effort; the original error is what matters.
  }
}

const MIGRATION_LOCK_FILE = ".migrations/unified-settings.lock";
const MIGRATION_LOCK_STALE_MS = 5 * 60 * 1000;

/**
 * Takes the cross-process migration lock, or undefined when another live
 * process holds it. Two windows starting together on first run would
 * otherwise both migrate and race on the same backup directory and settings
 * file; the loser simply tries again on its next launch.
 */
function acquireMigrationLock(globalDir: string): (() => void) | undefined {
  const lockPath = path.join(globalDir, MIGRATION_LOCK_FILE);
  try {
    fs.mkdirSync(path.dirname(lockPath), { recursive: true });
  } catch {
    return undefined;
  }
  for (let attempt = 0; attempt < 2; attempt++) {
    try {
      const fd = fs.openSync(lockPath, "wx", 0o600);
      try {
        fs.writeSync(fd, `${process.pid} ${Date.now()}\n`);
      } finally {
        fs.closeSync(fd);
      }
      return () => {
        try {
          fs.rmSync(lockPath, { force: true });
        } catch {
          // A lock left behind is stale after the timeout above.
        }
      };
    } catch (error) {
      if ((error as NodeJS.ErrnoException).code !== "EEXIST") {
        return undefined;
      }
      try {
        const age = Date.now() - fs.statSync(lockPath).mtimeMs;
        if (age < MIGRATION_LOCK_STALE_MS) {
          return undefined;
        }
        fs.rmSync(lockPath, { force: true });
      } catch {
        return undefined;
      }
    }
  }
  return undefined;
}

export function migrateUnifiedSettings(opts: {
  homeDir?: string;
  globalDir: string;
  cwd?: string;
  now?: Date;
  /** Defaults to the explicit trust grant check keyed on globalDir. */
  isProjectTrusted?: (cwd: string) => boolean;
}): MigrationReport {
  const release = acquireMigrationLock(opts.globalDir);
  if (!release) {
    return {
      status: "already",
      migratedKeys: [],
      dropped: [],
      warnings: [
        "another process is migrating unified settings; retrying on the next launch",
      ],
      plaintextSecretModels: [],
    };
  }
  try {
    return runUnifiedSettingsMigration(opts);
  } finally {
    release();
  }
}

function runUnifiedSettingsMigration(opts: {
  homeDir?: string;
  globalDir: string;
  cwd?: string;
  now?: Date;
  /** Defaults to the explicit trust grant check keyed on globalDir. */
  isProjectTrusted?: (cwd: string) => boolean;
}): MigrationReport {
  const { globalDir } = opts;
  const cwd = opts.cwd ?? process.cwd();
  const now = opts.now ?? new Date();
  const report: MigrationReport = {
    status: "nothing",
    migratedKeys: [],
    dropped: [],
    warnings: [],
    plaintextSecretModels: [],
  };

  const markerPath = path.join(globalDir, MARKER_RELATIVE);
  const settingsPath = path.join(globalDir, "settings.json");
  const configYamlPath = path.join(globalDir, "config.yaml");
  const configJsonPath = path.join(globalDir, "config.json");
  const configTsPath = path.join(globalDir, "config.ts");
  const globalContextPath = path.join(globalDir, "index", "globalContext.json");

  // Idempotency: a migrated/nothing marker stops a re-run. A failed
  // marker no longer blocks forever (external audit I7): migration
  // retries automatically once any source file changed after the
  // failure (the user fixed the field/file that broke it). With no
  // source change it stays parked instead of re-backing-up and
  // re-failing on every launch; deleting the marker forces a retry.
  const priorMarker = readSettingsFileSafe(markerPath);
  let retryAfterFailure = false;
  if (priorMarker?.status === "failed") {
    retryAfterFailure = retryAfterFailedMarker(
      priorMarker,
      migrationSourceFiles(globalDir, cwd, [
        settingsPath,
        configYamlPath,
        configJsonPath,
        configTsPath,
        globalContextPath,
        ...STATE_FILES.map((file) => path.join(globalDir, file)),
      ]),
    );
    if (retryAfterFailure) {
      report.warnings.push(
        `retrying unified settings migration after a previous failure (${String(priorMarker.error ?? "unknown error")})`,
      );
    }
  }
  if (priorMarker && !retryAfterFailure) {
    report.status = "already";
    loadPriorReport(globalDir, priorMarker, markerPath, report);
    return report;
  }

  const globalProfileFiles = collectProfileFiles(globalDir);
  const projectProfileFiles = collectProfileFiles(path.join(cwd, ".tnt"));
  // Trust gate (audit #15): a cloned repo's profiles carry models (with
  // apiBase/apiKey), rules and prompts. Promoting them into the user
  // layer requires an explicit trust grant for the current project
  // contents — the vacuous "nothing to trust" case is not consent.
  const projectTrusted =
    opts.isProjectTrusted?.(cwd) ?? isProjectExplicitlyTrusted(cwd, globalDir);
  const profileFiles = applyProfileTrustGate(
    report,
    cwd,
    globalProfileFiles,
    projectProfileFiles,
    projectTrusted,
  );

  const existingRaw = readSettingsFileSafe(settingsPath);
  const existingNormalized = existingRaw
    ? (normalizeSettingsLayer(existingRaw) as Record<string, unknown>)
    : {};
  const settingsNeedsNormalization =
    existingRaw !== null &&
    JSON.stringify(existingRaw) !== JSON.stringify(existingNormalized);

  const baseLegacySources = hasBaseLegacySources({
    globalDir,
    configYamlPath,
    configJsonPath,
    configTsPath,
    globalContextPath,
  });
  const hasLegacySource =
    baseLegacySources ||
    profileFiles.length > 0 ||
    projectProfileFiles.length > 0 ||
    settingsNeedsNormalization;

  if (fs.existsSync(settingsPath) && existingRaw === null) {
    // Existing settings.json is malformed (or not an object): a
    // read-modify-write from an empty base would destroy it (audit
    // #15/#20). Refuse, keep the file byte-for-byte, and write no
    // marker so migration retries once the user fixes the file.
    report.status = "failed";
    report.error = `existing settings file is malformed, refusing to overwrite: ${settingsPath}`;
    report.warnings.push(report.error);
    writeReport(globalDir, report);
    return report;
  }

  if (
    onlyUntrustedProjectProfiles({
      projectTrusted,
      projectProfileFiles,
      globalProfileFiles,
      hasBaseLegacySources: baseLegacySources,
      settingsNeedsNormalization,
    })
  ) {
    // Nothing user-owned to migrate and the project profiles are gated:
    // do not create settings.json and do not write the marker, so the
    // migration can still run after the user trusts the project.
    writeReport(globalDir, report);
    return report;
  }

  if (!hasLegacySource) {
    // Write the marker even for "nothing" so later startups do not rescan
    // the filesystem for legacy sources on every launch.
    try {
      writeMarker(globalDir, {
        version: 1,
        status: "nothing",
        at: now.toISOString(),
      });
    } catch {
      // Marker is an optimization here; failing to write it is not fatal.
    }
    writeReport(globalDir, report);
    return report;
  }

  // Backup before touching anything.
  const backupDir = path.join(globalDir, "backups", timestamp(now));
  const backupSources: { source: string; name: string }[] = [
    { source: configYamlPath, name: "config.yaml" },
    { source: configJsonPath, name: "config.json" },
    { source: globalContextPath, name: "globalContext.json" },
    { source: settingsPath, name: "settings.json" },
    ...STATE_FILES.map((file) => ({
      source: path.join(globalDir, file),
      name: file,
    })),
  ];

  const ctx = createMigrationContext(
    existingRaw,
    existingNormalized,
    report,
    settingsNeedsNormalization,
  );

  try {
    copyBackupFiles(backupDir, backupSources);
    report.backupDir = backupDir;

    if (fs.existsSync(configTsPath)) {
      report.warnings.push(
        "config.ts is executable configuration and cannot be migrated automatically; move its models/settings into settings.json manually, then delete config.ts",
      );
    }

    // --- config.yaml / config.json (same pipeline, yaml wins) -----------
    const { configModel, configModelMtime } = migrateConfigFiles(
      ctx,
      report,
      globalDir,
      [
        [configYamlPath, "config.yaml"],
        [configJsonPath, "config.json"],
      ],
    );

    // --- globalContext ----------------------------------------------------
    const { cliSelectedModel, chatRoleModel } = migrateGlobalContext(
      ctx,
      report,
      globalContextPath,
    );

    // Default model: config `model:` vs cliSelectedModel conflict resolves
    // by file mtime; the GUI chat-role selection is the last fallback.
    let defaultModel = configModel ?? cliSelectedModel ?? chatRoleModel;
    if (configModel && cliSelectedModel && configModel !== cliSelectedModel) {
      const cliWins = mtimeMs(globalContextPath) > configModelMtime;
      defaultModel = cliWins ? cliSelectedModel : configModel;
      report.warnings.push(
        `default model conflict: config model "${configModel}" vs cliSelectedModel "${cliSelectedModel}"; kept "${defaultModel}" (newer file)`,
      );
    }
    if (defaultModel) fillTop(ctx, "model", defaultModel);

    // --- *-state.json -----------------------------------------------------
    migrateStateFiles(ctx, globalDir);

    // --- multi-profile files ----------------------------------------------
    for (const file of profileFiles) {
      migrateProfileFile(ctx, report, globalDir, cwd, file);
    }

    if (report.plaintextSecretModels.length > 0) {
      report.warnings.push(
        `plaintext apiKey kept in user settings for: ${report.plaintextSecretModels.join(", ")}; consider moving them to {"$secret": "name"} or {"$env": "NAME"}`,
      );
    }

    // --- write + self-check -------------------------------------------------
    writeMigratedSettings(ctx, report, globalDir, settingsPath);

    report.migratedKeys = [...ctx.migratedKeys].sort();
    report.status = "migrated";
    writeMarker(globalDir, {
      version: 1,
      status: "migrated",
      at: now.toISOString(),
      backupDir,
      migratedKeys: report.migratedKeys,
      dropped: report.dropped,
      warnings: report.warnings,
      plaintextSecretModels: report.plaintextSecretModels,
    });
    writeReport(globalDir, report);
    return report;
  } catch (error) {
    // Roll back settings.json from the backup (or remove the file we
    // created), record the failure, and keep running on legacy paths.
    // Markdown rules/prompts already written are kept: they never
    // overwrote anything and are harmless without the migration.
    const message = error instanceof Error ? error.message : String(error);
    rollbackSettings(backupDir, settingsPath, existingRaw);
    report.status = "failed";
    report.error = message;
    report.migratedKeys = [...ctx.migratedKeys].sort();
    try {
      writeMarker(globalDir, {
        version: 1,
        status: "failed",
        at: now.toISOString(),
        backupDir,
        error: message,
        dropped: report.dropped,
        warnings: report.warnings,
      });
    } catch {
      // Cannot even write the marker; report still carries the failure.
    }
    writeReport(globalDir, report);
    return report;
  }
}

const GUI_PREF_FIELDS: Record<string, "boolean" | "string"> = {
  submitWithCtrlEnter: "boolean",
  newMessages: "string",
  queuedMessages: "string",
  usageSummary: "string",
};

/**
 * Merge GUI localStorage preferences into user settings, fill-only
 * (design §3.1.3). Surviving agentSettingsPrefs fields land in ui.*;
 * dead switches are reported as ignored. Idempotent.
 */
export function mergeGuiLocalStoragePrefs(opts: {
  globalDir: string;
  homeDir?: string;
  cwd?: string;
  prefs: {
    language?: string;
    fontSize?: number;
    agentSettingsPrefs?: Record<string, unknown>;
  };
}): { applied: string[]; ignored: string[] } {
  const applied: string[] = [];
  const ignored: string[] = [];
  const settingsPath = path.join(opts.globalDir, "settings.json");

  let current: Record<string, unknown> = {};
  if (fs.existsSync(settingsPath)) {
    const parsed = readSettingsFileSafe(settingsPath);
    if (parsed === null) {
      // Malformed settings: refuse to clobber, report everything ignored.
      if (opts.prefs.language !== undefined) ignored.push("language");
      if (opts.prefs.fontSize !== undefined) ignored.push("ui.fontSize");
      for (const key of Object.keys(opts.prefs.agentSettingsPrefs ?? {})) {
        ignored.push(`agentSettingsPrefs.${key}`);
      }
      return { applied, ignored };
    }
    current = parsed;
  }
  const normalized = normalizeSettingsLayer(current) as Record<string, unknown>;
  const ui = isRecord(normalized.ui) ? { ...normalized.ui } : {};
  let uiChanged = false;

  if (typeof opts.prefs.language === "string" && opts.prefs.language) {
    if (normalized.language === undefined) {
      const language = normalizeLanguage(opts.prefs.language);
      normalized.language = language;
      normalized.locale = language;
      applied.push("language");
    }
  }
  if (typeof opts.prefs.fontSize === "number") {
    if (ui.fontSize === undefined) {
      ui.fontSize = opts.prefs.fontSize;
      uiChanged = true;
      applied.push("ui.fontSize");
    }
  }
  for (const [key, value] of Object.entries(
    opts.prefs.agentSettingsPrefs ?? {},
  )) {
    const expectedType = GUI_PREF_FIELDS[key];
    if (!expectedType || typeof value !== expectedType) {
      ignored.push(`agentSettingsPrefs.${key}`);
      continue;
    }
    if (ui[key] === undefined) {
      ui[key] = value;
      uiChanged = true;
      applied.push(`ui.${key}`);
    }
  }

  if (applied.length > 0) {
    if (uiChanged) normalized.ui = ui;
    fs.mkdirSync(opts.globalDir, { recursive: true });
    writeFileAtomically(
      settingsPath,
      `${JSON.stringify(normalized, null, 2)}\n`,
    );
    try {
      fs.chmodSync(settingsPath, 0o600);
    } catch {
      // Best effort.
    }
  }
  return { applied, ignored };
}

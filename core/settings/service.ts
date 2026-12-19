import fs from "fs";
import os from "os";
import path from "path";

import { writeFileAtomically } from "../util/atomicWrite";

import {
  diffSettingsKeys,
  mergeSettingsLayers,
  normalizeSettingsLayer,
  settingsLayerDescriptors,
  type SettingsLayerDescriptor,
} from "./merge";
import {
  validateSettingsLayer,
  type SettingsModel,
  type TntSettings,
} from "./schema";
import {
  parseDotEnv,
  resolveApiKeyValue,
  type SecretStorePort,
} from "./secrets";
import {
  isProjectTrusted as coreIsProjectTrusted,
  projectConfigFiles,
} from "./trust";
import {
  assertSafeSettingsKey,
  assertSafeSettingsValue,
  assertSettingsWriteAllowed,
  type SettingsWriteChannel,
} from "./writePolicy";

/**
 * The single settings service (design §4): layered discovery with the trust
 * gate, per-field validation, unified merge, atomic writes that preserve
 * unknown keys, watch with field-level diffs, and model key resolution.
 * CLI, VS Code host and the permission engine are all consumers of this.
 */

export interface SettingsLoadError {
  path: string;
  key: string;
  message: string;
}

export interface SettingsLoadResult {
  settings: TntSettings;
  errors: SettingsLoadError[];
  /** Layers whose file existed and parsed, lowest precedence first. */
  layers: { descriptor: SettingsLayerDescriptor; settings: TntSettings }[];
}

export type SettingsWriteLayer = "user" | "project" | "local";

export interface SettingsServiceOptions {
  homeDir?: string;
  globalDir: string;
  cwd?: string;
  secretStore?: SecretStorePort;
  /** Defaults to the core trust gate keyed on globalDir. */
  isProjectTrusted?: (cwd: string) => boolean;
}

/**
 * A JSON parse failure reduced to position only. V8 messages embed a
 * source snippet ("Unexpected token 's', \"sk-...\" is not valid JSON"),
 * and a settings file is exactly where apiKeys live, so the raw message
 * must never reach an error surface or a log (external audit G5).
 */
export function safeJsonErrorMessage(error: unknown): string {
  const raw = error instanceof Error ? error.message : String(error);
  const position = raw.match(
    /at position (\d+)(?: \(line (\d+) column (\d+)\))?/,
  );
  if (position) {
    const [, pos, line, column] = position;
    return line
      ? `invalid JSON at position ${pos} (line ${line} column ${column})`
      : `invalid JSON at position ${pos}`;
  }
  return "invalid JSON";
}

/** Read a settings JSON file; null when missing or malformed. */
export function readSettingsFileSafe(
  filePath: string,
): Record<string, unknown> | null {
  try {
    if (!fs.existsSync(filePath)) return null;
    const parsed: unknown = JSON.parse(fs.readFileSync(filePath, "utf-8"));
    if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) {
      return null;
    }
    return parsed as Record<string, unknown>;
  } catch {
    return null;
  }
}

function setDotPath(
  target: Record<string, unknown>,
  key: string,
  value: unknown,
): void {
  // Throws on __proto__/constructor/prototype segments (audit #15).
  const parts = assertSafeSettingsKey(key);
  let cursor: Record<string, unknown> = target;
  for (const part of parts.slice(0, -1)) {
    const next = cursor[part];
    if (!next || typeof next !== "object" || Array.isArray(next)) {
      cursor[part] = {};
    }
    cursor = cursor[part] as Record<string, unknown>;
  }
  const last = parts[parts.length - 1];
  if (value === undefined) delete cursor[last];
  else cursor[last] = value;
}

/**
 * Read-modify-write one value in a settings file, preserving unknown keys.
 * `key` is a dot path ("ui.fontSize"); undefined deletes. Throws rather
 * than overwriting a malformed existing file.
 */
export function writeSettingsFileValue(
  filePath: string,
  key: string,
  value: unknown,
  opts?: { mode?: number },
): void {
  writeSettingsFileValues(filePath, { [key]: value }, opts);
}

export function writeSettingsFileValues(
  filePath: string,
  patch: Record<string, unknown>,
  opts?: { mode?: number },
): void {
  for (const [key, value] of Object.entries(patch)) {
    assertSafeSettingsKey(key);
    assertSafeSettingsValue(key, value);
  }
  let current: Record<string, unknown> = {};
  if (fs.existsSync(filePath)) {
    const parsed = readSettingsFileSafe(filePath);
    if (parsed === null) {
      throw new Error(
        `Refusing to overwrite malformed settings file: ${filePath}`,
      );
    }
    current = parsed;
  }
  for (const [key, value] of Object.entries(patch)) {
    setDotPath(current, key, value);
  }
  fs.mkdirSync(path.dirname(filePath), { recursive: true });
  writeFileAtomically(filePath, `${JSON.stringify(current, null, 2)}\n`);
  if (opts?.mode !== undefined) {
    try {
      fs.chmodSync(filePath, opts.mode);
    } catch {
      // Filesystems that reject chmod must not fail the write.
    }
  }
}

export class SettingsService {
  private readonly homeDir: string;
  private readonly globalDir: string;
  private readonly cwd: string;
  private readonly secretStore?: SecretStorePort;
  private readonly trustCheck: (cwd: string) => boolean;
  private cached: TntSettings | null = null;

  constructor(opts: SettingsServiceOptions) {
    this.homeDir = opts.homeDir ?? os.homedir();
    this.globalDir = opts.globalDir;
    this.cwd = opts.cwd ?? process.cwd();
    this.secretStore = opts.secretStore;
    this.trustCheck =
      opts.isProjectTrusted ??
      ((cwd) => coreIsProjectTrusted(cwd, this.globalDir));
  }

  /** All six layers, lowest precedence first. */
  layers(): SettingsLayerDescriptor[] {
    return settingsLayerDescriptors({
      homeDir: this.homeDir,
      globalDir: this.globalDir,
      cwd: this.cwd,
      sep: path.sep,
    });
  }

  /** Layers that may apply now: untrusted projects get user layers only. */
  effectiveLayers(): SettingsLayerDescriptor[] {
    const all = this.layers();
    if (this.trustCheck(this.cwd)) return all;
    return all.filter((layer) => layer.scope === "user");
  }

  load(): SettingsLoadResult {
    const errors: SettingsLoadError[] = [];
    const layers: SettingsLoadResult["layers"] = [];

    for (const descriptor of this.effectiveLayers()) {
      if (!fs.existsSync(descriptor.path)) continue;
      let raw: unknown;
      try {
        raw = JSON.parse(fs.readFileSync(descriptor.path, "utf-8"));
      } catch (error) {
        errors.push({
          path: descriptor.path,
          key: "",
          // Position only: the raw parser message can embed file
          // contents, including apiKeys (external audit G5).
          message: safeJsonErrorMessage(error),
        });
        continue;
      }
      const normalized = normalizeSettingsLayer(raw);
      const validated = validateSettingsLayer(normalized, descriptor.scope);
      for (const error of validated.errors) {
        errors.push({ path: descriptor.path, ...error });
      }
      layers.push({ descriptor, settings: validated.settings });
    }

    const settings = mergeSettingsLayers(
      layers.map((layer) => ({
        kind: layer.descriptor.kind,
        settings: layer.settings,
      })),
    );
    this.cached = settings;
    return { settings, errors, layers };
  }

  get(): TntSettings {
    return this.cached ?? this.load().settings;
  }

  private writeTarget(layer: SettingsWriteLayer): string {
    switch (layer) {
      case "user":
        return path.join(this.globalDir, "settings.json");
      case "project":
        return path.join(this.cwd, ".tnt", "settings.json");
      case "local":
        return path.join(this.cwd, ".tnt", "settings.local.json");
    }
  }

  /**
   * Project/local writes land inside a checkout that may have been
   * cloned with crafted links (external audit I5): `.tnt` or the target
   * file itself can be a symlink to anywhere on disk, and the atomic
   * writer deliberately resolves symlinks, so without this guard a GUI
   * preference write overwrites the link target outside the workspace.
   * Reject any symlinked/non-directory `.tnt`, any symlinked or
   * non-regular target, and any realpath that escapes the workspace.
   * The project (committable) layer additionally requires trust when
   * the checkout carries other project config: writing into an
   * untrusted repo that ships hooks/MCP/profiles must not happen from a
   * preference toggle. A checkout whose only project config is the
   * target file itself stays writable, so creating and then editing
   * your own project settings does not deadlock on a trust grant that
   * can only be recorded over existing contents.
   */
  private assertProjectLayerWriteSafe(
    layer: "project" | "local",
    target: string,
  ): void {
    let workspaceRoot: string;
    try {
      workspaceRoot = fs.realpathSync(this.cwd);
    } catch {
      workspaceRoot = path.resolve(this.cwd);
    }
    const withinWorkspace = (candidate: string): boolean =>
      candidate === workspaceRoot ||
      candidate.startsWith(`${workspaceRoot}${path.sep}`);

    const tntDir = path.join(this.cwd, ".tnt");
    try {
      const dirStat = fs.lstatSync(tntDir);
      if (dirStat.isSymbolicLink() || !dirStat.isDirectory()) {
        throw new Error(
          `refusing to write ${layer} settings: ${tntDir} is not a real directory inside the workspace`,
        );
      }
      if (!withinWorkspace(fs.realpathSync(tntDir))) {
        throw new Error(
          `refusing to write ${layer} settings: ${tntDir} resolves outside the workspace`,
        );
      }
    } catch (error) {
      if ((error as { code?: string }).code !== "ENOENT") throw error;
      // Absent .tnt is created by the write, inside the workspace.
    }

    try {
      const targetStat = fs.lstatSync(target);
      if (targetStat.isSymbolicLink() || !targetStat.isFile()) {
        throw new Error(
          `refusing to write ${layer} settings: ${target} is not a regular file inside the workspace`,
        );
      }
      if (!withinWorkspace(fs.realpathSync(target))) {
        throw new Error(
          `refusing to write ${layer} settings: ${target} resolves outside the workspace`,
        );
      }
    } catch (error) {
      if ((error as { code?: string }).code !== "ENOENT") throw error;
    }

    if (layer === "project" && !this.trustCheck(this.cwd)) {
      const others = projectConfigFiles(this.cwd).filter(
        (file) => path.resolve(file) !== path.resolve(target),
      );
      if (others.length > 0) {
        throw new Error(
          "refusing to write project settings: this project is not trusted " +
            `(it carries project config such as ${path.relative(this.cwd, others[0])}); ` +
            "trust the project first, or write to the user/local layer",
        );
      }
    }
  }

  /**
   * Write one value (dot-path key) to a writable layer; user layer by
   * default, never a compatibility layer. User layer file is chmod 0600.
   */
  writeValue(
    key: string,
    value: unknown,
    opts?: { layer?: SettingsWriteLayer; channel?: SettingsWriteChannel },
  ): void {
    this.update({ [key]: value }, opts);
  }

  update(
    patch: Record<string, unknown>,
    opts?: { layer?: SettingsWriteLayer; channel?: SettingsWriteChannel },
  ): void {
    const layer = opts?.layer ?? "user";
    // Policy first (audit #15): GUI-channel allowlist, prototype-pollution
    // rejection, no plaintext apiKey / env in committable layers. A throw
    // here means nothing was written.
    for (const [key, value] of Object.entries(patch)) {
      assertSettingsWriteAllowed({
        key,
        value,
        layer,
        channel: opts?.channel ?? "internal",
      });
    }
    const target = this.writeTarget(layer);
    if (layer === "project" || layer === "local") {
      this.assertProjectLayerWriteSafe(layer, target);
    }
    writeSettingsFileValues(target, patch, {
      mode: layer === "user" ? 0o600 : undefined,
    });
    this.load();
  }

  /**
   * Watch layer files and their directories (so creation is seen too).
   * 150ms debounce; the callback fires only when merged settings change.
   * Returns an unsubscribe function.
   */
  watch(
    cb: (settings: TntSettings, changedKeys: string[]) => void,
  ): () => void {
    let previous = this.get();
    let timer: ReturnType<typeof setTimeout> | null = null;
    let closed = false;

    const schedule = (): void => {
      if (closed) return;
      if (timer) clearTimeout(timer);
      timer = setTimeout(() => {
        timer = null;
        if (closed) return;
        const loaded = this.load();
        if (loaded.errors.length > 0) {
          // Validation errors (e.g. a malformed permissions.deny entry)
          // must be visible, never silently dropped (audit #15).
          console.error(
            "[tnt settings] load errors:",
            loaded.errors
              .map((e) => `${e.path} ${e.key}: ${e.message}`)
              .join("; "),
          );
        }
        const next = loaded.settings;
        const changedKeys = diffSettingsKeys(previous, next);
        if (changedKeys.length === 0) return;
        previous = next;
        cb(next, changedKeys);
      }, 150);
    };

    const watchers: fs.FSWatcher[] = [];
    const watchPath = (target: string): void => {
      try {
        if (!fs.existsSync(target)) return;
        const watcher = fs.watch(target, schedule);
        watcher.on("error", () => undefined);
        watchers.push(watcher);
      } catch {
        // Watching is best-effort; a missing path is picked up via its
        // parent directory watch.
      }
    };

    const dirs = new Set<string>([this.homeDir, this.cwd]);
    for (const layer of this.layers()) {
      watchPath(layer.path);
      dirs.add(path.dirname(layer.path));
    }
    for (const dir of dirs) watchPath(dir);

    return () => {
      closed = true;
      if (timer) clearTimeout(timer);
      for (const watcher of watchers) watcher.close();
    };
  }

  /**
   * Resolve a model's apiKey, falling back to the shared provider entry
   * (providers.<provider>.apiKey; apiBase fallback is a plain settings
   * lookup for the caller). $env resolution order (design §2.4):
   * process.env > <globalDir>/.env > <cwd>/.tnt/.env > <cwd>/.env.
   * `envFiles`, when given, replaces the three default files (highest
   * precedence first).
   */
  async resolveModelApiKey(
    model: SettingsModel,
    envFiles?: string[],
  ): Promise<string | undefined> {
    const settings = this.get();
    const provider =
      model.provider !== undefined
        ? settings.providers?.[model.provider]
        : undefined;
    const value = model.apiKey ?? provider?.apiKey;
    if (value === undefined) return undefined;

    const files = envFiles ?? [
      path.join(this.globalDir, ".env"),
      path.join(this.cwd, ".tnt", ".env"),
      path.join(this.cwd, ".env"),
    ];
    const env: Record<string, string | undefined> = {};
    // Lowest precedence first so higher sources overwrite.
    for (const file of [...files].reverse()) {
      try {
        if (fs.existsSync(file)) {
          Object.assign(env, parseDotEnv(fs.readFileSync(file, "utf-8")));
        }
      } catch {
        // An unreadable .env must not break key resolution.
      }
    }
    for (const [key, entry] of Object.entries(process.env)) {
      if (entry !== undefined) env[key] = entry;
    }

    return resolveApiKeyValue(value, {
      env,
      secretStore: this.secretStore,
    });
  }
}

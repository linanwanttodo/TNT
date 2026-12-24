import { mergeLegacyConfigModels } from "core/settings/legacyConfigModels";
import type { ToCoreFromWebviewProtocol } from "core/protocol/coreWebview";
// Relative (not "core/...") so this module's unit tests run without the
// extension's node_modules core alias installed.
import { assertSettingsWriteAllowed } from "../../../../core/settings/writePolicy";

/**
 * Host-side handlers for the unified-settings webview channel
 * (`settings/get`, `settings/update`, `settings/reportLocalStorage`).
 *
 * This module is deliberately free of `vscode` imports: the service and
 * migration functions arrive through injected ports so the handler logic
 * is unit-testable with mocks. The only core import is the leaf write
 * policy (pure functions, no Node) so the GUI allowlist enforced here is
 * byte-identical to the one the service enforces. The wiring that
 * constructs the real `SettingsService` lives in `registerSettings.ts`.
 */

export type SettingsWriteLayer = "user" | "project" | "local";

export interface SettingsLoadErrorLike {
  path?: string;
  key?: string;
  message?: string;
}

/** Structural subset of core's SettingsService (sync or async both fit). */
export interface SettingsPayloadLike {
  settings: Record<string, unknown>;
  errors?: (string | SettingsLoadErrorLike)[];
  sources?: Record<string, unknown>;
  layerInfos?: unknown[];
}

export interface SettingsServiceLike {
  load(): SettingsPayloadLike | Promise<SettingsPayloadLike>;
  get(): Record<string, unknown> | Promise<Record<string, unknown>>;
  writeValue(
    key: string,
    value: unknown,
    opts?: { layer?: SettingsWriteLayer; channel?: "gui" | "internal" },
  ): void | Promise<void>;
  watch(
    cb: (
      settings: Record<string, unknown>,
      changedKeys: string[],
      sources?: Record<string, unknown>,
    ) => void,
  ): () => void;
  /**
   * Dedicated model channels (core SettingsService): validate first,
   * then commit only the target entry. Optional so older test doubles
   * still type-check; handlers throw a clear error when absent.
   */
  prepareModelSecret?(modelName: string):
    | {
        secretName: string;
        layer: SettingsWriteLayer;
        alreadySecretRef: boolean;
      }
    | Promise<{
        secretName: string;
        layer: SettingsWriteLayer;
        alreadySecretRef: boolean;
      }>;
  commitModelSecret?(
    modelName: string,
    secretName: string,
  ): void | Promise<void>;
  prepareAddModel?(
    model: ToCoreFromWebviewProtocol["settings/addModel"][0]["model"],
  ):
    | { entry: Record<string, unknown>; secretName: string }
    | Promise<{ entry: Record<string, unknown>; secretName: string }>;
  commitAddModel?(
    model: ToCoreFromWebviewProtocol["settings/addModel"][0]["model"],
    secretName?: string,
  ): void | Promise<void>;
  removeModel?(
    modelName: string,
  ): { secretName?: string } | Promise<{ secretName?: string }>;
}

export type ReportLocalStoragePayload =
  ToCoreFromWebviewProtocol["settings/reportLocalStorage"][0];

export interface SettingsHandlersDeps {
  service: SettingsServiceLike;
  globalDir: string;
  /** core/settings/migration `mergeGuiLocalStoragePrefs`. */
  mergeGuiLocalStoragePrefs: (opts: {
    globalDir: string;
    prefs: ReportLocalStoragePayload;
  }) =>
    | { applied: string[]; ignored: string[] }
    | Promise<{ applied: string[]; ignored: string[] }>;
  /**
   * Resolves when the one-time unified-settings migration has finished
   * (successfully or not). Handlers await it so the first read/write never
   * races the migration; activation itself never blocks on it.
   */
  ready?: Promise<unknown>;
  /**
   * Push `settings/changed` to the webview. Called after our own writes so
   * the GUI mirror converges even if the file watcher misses/coalesces the
   * change; duplicates from the watcher are harmless (mirror assignment).
   */
  broadcast?: (
    settings: Record<string, unknown>,
    changedKeys: string[],
    sources?: Record<string, unknown>,
    layers?: unknown[],
    errors?: string[],
  ) => void;
  /** Store a secret host-side; value must never be returned to webview. */
  setSecret?: (name: string, value: string) => Promise<void> | void;
  /** Roll back a just-stored secret when the settings commit fails. */
  deleteSecret?: (name: string) => Promise<void> | void;
  log?: (message: string, error?: unknown) => void;
}

export interface SettingsHandlers {
  getSettings(): Promise<ToCoreFromWebviewProtocol["settings/get"][1]>;
  updateSettings(
    data: ToCoreFromWebviewProtocol["settings/update"][0],
  ): Promise<ToCoreFromWebviewProtocol["settings/update"][1]>;
  reportLocalStorage(
    data: ReportLocalStoragePayload,
  ): Promise<ToCoreFromWebviewProtocol["settings/reportLocalStorage"][1]>;
  setSecret(
    data: ToCoreFromWebviewProtocol["settings/setSecret"][0],
  ): Promise<ToCoreFromWebviewProtocol["settings/setSecret"][1]>;
  saveModelSecret(
    data: ToCoreFromWebviewProtocol["settings/saveModelSecret"][0],
  ): Promise<ToCoreFromWebviewProtocol["settings/saveModelSecret"][1]>;
  addModel(
    data: ToCoreFromWebviewProtocol["settings/addModel"][0],
  ): Promise<ToCoreFromWebviewProtocol["settings/addModel"][1]>;
  deleteModel(
    data: ToCoreFromWebviewProtocol["settings/deleteModel"][0],
  ): Promise<ToCoreFromWebviewProtocol["settings/deleteModel"][1]>;
}

/**
 * Back-compat alias: plaintext apiKeys become `{ $plaintext: true }`
 * markers (never the value), env/secret-shaped strings are masked.
 * Prefer redactSettingsForWebview in new code.
 */
export function maskPlaintextKeys(
  settings: Record<string, unknown>,
): Record<string, unknown> {
  return redactSettingsForWebview(settings);
}

function formatLoadErrors(
  errors: (string | SettingsLoadErrorLike)[] | undefined,
): string[] | undefined {
  if (!errors || errors.length === 0) {
    return undefined;
  }
  return errors.map((error) => {
    if (typeof error === "string") {
      return error;
    }
    const where = [error.path, error.key].filter(Boolean).join(" ");
    return where
      ? `${where}: ${error.message ?? ""}`.trim()
      : (error.message ?? "unknown settings error");
  });
}

export const REDACTED_SECRET = "********";

/** Lowercase, drop separators: `X-Api-Key`/`x_api_key`/`xApiKey` → `xapikey`. */
function normalizeKeyName(key: string): string {
  return key.toLowerCase().replace(/[^a-z0-9]/g, "");
}

const SECRET_KEY_NAMES = new Set([
  "apikey",
  "xapikey",
  "apisecret",
  "accesskey",
  "secretkey",
  "privatekey",
  "encryptionkey",
  "signingkey",
  "token",
  "accesstoken",
  "refreshtoken",
  "idtoken",
  "authtoken",
  "sessiontoken",
  "bearertoken",
  "secret",
  "clientsecret",
  "appsecret",
  "webhooksecret",
  "password",
  "passwd",
  "pwd",
  "authorization",
  "auth",
  "credential",
  "credentials",
  "cookie",
  "setcookie",
  "connectionstring",
  "databaseurl",
]);

/**
 * Is this settings key name secret-shaped? Covers the plain names above
 * plus compounds (`openaiApiKey`, `githubToken`, `myClientSecret`,
 * `access_token`, `X-Api-Key`) via suffix/containment rules. Deliberately
 * not a bare `auth`/`key` substring: `author`, `monkey`, `maxTokens` and
 * friends must keep flowing to the GUI. `$env`/`$secret` reference keys
 * name a secret rather than holding one, so they never match.
 */
function isSecretKeyName(key: string): boolean {
  if (key.startsWith("$")) return false;
  const name = normalizeKeyName(key);
  if (SECRET_KEY_NAMES.has(name)) return true;
  if (name.includes("apikey")) return true;
  return /(token|secret|password|passwd|privatekey)$/.test(name);
}

/** Header bags: names like `X-Custom-Auth` are secret-shaped there. */
function isSecretHeaderName(key: string): boolean {
  if (isSecretKeyName(key)) return true;
  const name = normalizeKeyName(key);
  return name.includes("auth") || name.endsWith("key");
}

const HEADER_BAG_KEYS = new Set([
  "headers",
  "extraheaders",
  "requestheaders",
  "customheaders",
  "defaultheaders",
]);

const SENSITIVE_QUERY_PARAMS = new Set([
  "key",
  "apikey",
  "accesskey",
  "accesstoken",
  "refreshtoken",
  "idtoken",
  "token",
  "secret",
  "clientsecret",
  "password",
  "passwd",
  "auth",
  "authorization",
  "signature",
  "sig",
  "credential",
  "xapikey",
]);

/**
 * Mask credentials embedded in a URL string value (`apiBase` and friends
 * can carry `?key=...` / `?access_token=...` or `user:pass@` userinfo).
 * Non-URL strings and URLs without sensitive parts pass through untouched.
 */
function redactUrlCredentials(value: string): string {
  if (!value.includes("://")) return value;
  let url: URL;
  try {
    url = new URL(value);
  } catch {
    // Unparseable but URL-shaped: mask sensitive query params textually.
    return value.replace(
      /([?&](?:key|api[-_]?key|access[-_]?token|token|secret|password|auth|signature|sig)=)[^&#\s]*/gi,
      `$1${REDACTED_SECRET}`,
    );
  }
  let changed = false;
  if (url.password) {
    url.password = REDACTED_SECRET;
    changed = true;
  }
  for (const param of [...url.searchParams.keys()]) {
    if (SENSITIVE_QUERY_PARAMS.has(normalizeKeyName(param))) {
      url.searchParams.set(param, REDACTED_SECRET);
      changed = true;
    }
  }
  return changed ? url.toString() : value;
}

/**
 * Deep-clone settings for the webview with plaintext secrets masked
 * (audit #15: settings/get used to ship every plaintext apiKey and env
 * value into the webview). $env/$secret references pass through — they
 * name a secret, they are not one. `env` values are masked wholesale;
 * the GUI only needs the key names. Secret-shaped key names beyond
 * `apiKey` (`accessToken`, `X-Api-Key` headers, `clientSecret`, …),
 * string leaves nested under a secret-shaped key, `Bearer …` values and
 * credentials embedded in URL strings are masked too. The masked
 * placeholder must never be written back: the GUI write allowlist
 * rejects models/providers/env.
 */
export function redactSettingsForWebview(
  settings: Record<string, unknown>,
): Record<string, unknown> {
  const visit = (
    node: unknown,
    key: string,
    ctx: { inEnv: boolean; inHeaders: boolean; underSecret: boolean },
  ): unknown => {
    if (typeof node === "string") {
      if (node.length === 0) return node;
      if (!ctx.inEnv && /^apiKey$/i.test(key)) {
        // Typed marker, not a fake key: the GUI shows "plaintext, move to
        // secret" and must never write this back.
        return { $plaintext: true };
      }
      if (
        ctx.inEnv ||
        ctx.underSecret ||
        isSecretKeyName(key) ||
        (ctx.inHeaders && isSecretHeaderName(key)) ||
        /^bearer\s+\S/i.test(node)
      ) {
        return REDACTED_SECRET;
      }
      return redactUrlCredentials(node);
    }
    if (Array.isArray(node)) return node.map((entry) => visit(entry, key, ctx));
    if (node && typeof node === "object") {
      const out: Record<string, unknown> = {};
      for (const [childKey, childValue] of Object.entries(
        node as Record<string, unknown>,
      )) {
        out[childKey] = visit(childValue, childKey, {
          inEnv: ctx.inEnv || normalizeKeyName(key) === "env",
          inHeaders:
            ctx.inHeaders || HEADER_BAG_KEYS.has(normalizeKeyName(key)),
          // A secret-shaped key holding an object (not a $env/$secret ref,
          // whose `$`-keys are exempt) masks its string leaves too.
          underSecret:
            ctx.underSecret ||
            (isSecretKeyName(key) && !childKey.startsWith("$")),
        });
      }
      return out;
    }
    return node;
  };
  return visit(settings, "", {
    inEnv: false,
    inHeaders: false,
    underSecret: false,
  }) as Record<string, unknown>;
}

export function createSettingsHandlers(
  deps: SettingsHandlersDeps,
): SettingsHandlers {
  const { service, broadcast, log } = deps;

  async function awaitReady(): Promise<void> {
    if (!deps.ready) {
      return;
    }
    try {
      await deps.ready;
    } catch (error) {
      // Migration failure must not break the settings channel; the service
      // still serves whatever layers exist on disk.
      log?.("unified settings migration failed", error);
    }
  }

  async function payload(changedKeys: string[]) {
    const loaded = await service.load();
    // Models defined only in the CLI's config.yaml join the settings view so
    // every surface lists the same catalog the runtime table uses.
    const mergedSettings = mergeLegacyConfigModels(
      loaded.settings,
      deps.globalDir,
    );
    const redacted = redactSettingsForWebview(mergedSettings);
    const formatted = formatLoadErrors(loaded.errors);
    // Load errors ride the broadcast too: a corrupt settings file must
    // be visible in the UI, not only in the return value of the call
    // that happened to trigger the push (re-audit #20).
    broadcast?.(
      redacted,
      changedKeys,
      loaded.sources,
      loaded.layerInfos,
      formatted,
    );
    return {
      settings: redacted,
      sources: loaded.sources as never,
      layers: loaded.layerInfos as never,
      ...(formatted ? { errors: formatted } : {}),
    };
  }

  return {
    async getSettings() {
      await awaitReady();
      const loaded = await service.load();
      const formatted = formatLoadErrors(loaded.errors);
      return {
        settings: redactSettingsForWebview(
          mergeLegacyConfigModels(loaded.settings, deps.globalDir),
        ),
        sources: loaded.sources as never,
        layers: loaded.layerInfos as never,
        ...(formatted ? { errors: formatted } : {}),
      };
    },

    async updateSettings(data) {
      await awaitReady();
      const layer = data.layer ?? "user";
      // GUI-channel allowlist (audit #15): rejects __proto__ paths,
      // permissions.allow/hooks/env/models/... and plaintext keys in
      // project/local layers before anything is written. The service
      // re-checks with channel:"gui" as defense in depth. Model/secret
      // writes go through the dedicated validated handlers below.
      assertSettingsWriteAllowed({
        key: data.key,
        value: data.value,
        layer,
        channel: "gui",
      });
      await service.writeValue(data.key, data.value, {
        layer,
        channel: "gui",
      });
      const loaded = await service.load();
      const redacted = redactSettingsForWebview(loaded.settings);
      const formatted = formatLoadErrors(loaded.errors);
      broadcast?.(
        redacted,
        [data.key],
        loaded.sources,
        loaded.layerInfos,
        formatted,
      );
      return {
        settings: redacted,
        sources: loaded.sources as never,
        layers: loaded.layerInfos as never,
        ...(formatted ? { errors: formatted } : {}),
      };
    },

    async reportLocalStorage(data) {
      await awaitReady();
      const result = await deps.mergeGuiLocalStoragePrefs({
        globalDir: deps.globalDir,
        prefs: data,
      });
      // The merge writes the settings file directly; reload so the mirror
      // (and the service cache) reflects it immediately.
      const loaded = await service.load();
      if (result.applied.length > 0) {
        broadcast?.(
          redactSettingsForWebview(loaded.settings),
          result.applied,
          loaded.sources,
          loaded.layerInfos,
          formatLoadErrors(loaded.errors),
        );
      }
      return result;
    },

    async setSecret(data) {
      await awaitReady();
      if (!deps.setSecret) throw new Error("Secret storage is unavailable");
      const name = data.name.trim();
      if (!name || !data.value)
        throw new Error("Secret name and value are required");
      await deps.setSecret(name, data.value);
      return { stored: true as const };
    },

    async saveModelSecret(data) {
      await awaitReady();
      const modelName = data.modelName?.trim();
      if (!modelName || !data.value) {
        throw new Error("Model name and API key are required");
      }
      if (
        !deps.setSecret ||
        !service.prepareModelSecret ||
        !service.commitModelSecret
      ) {
        throw new Error("Model secret storage is unavailable");
      }
      // Validate (model exists in a writable layer, file parses) BEFORE
      // storing anything, so a bad target never leaves a half-save.
      const prepared = await service.prepareModelSecret(modelName);
      await deps.setSecret(prepared.secretName, data.value);
      try {
        await service.commitModelSecret(modelName, prepared.secretName);
      } catch (error) {
        // Roll back the orphan secret unless the model already pointed
        // at this name (then the new value is the intended update).
        let rollbackNote = "";
        if (!prepared.alreadySecretRef && deps.deleteSecret) {
          try {
            await deps.deleteSecret(prepared.secretName);
            rollbackNote = " The stored secret was rolled back.";
          } catch {
            rollbackNote =
              " Rolling back the stored secret also failed; it is not referenced by any model.";
          }
        }
        throw new Error(
          `API key was not saved for model "${modelName}": ${
            error instanceof Error ? error.message : String(error)
          }.${rollbackNote}`,
        );
      }
      return {
        ...(await payload(["models"])),
        secretName: prepared.secretName,
      };
    },

    async addModel(data) {
      await awaitReady();
      if (!service.prepareAddModel || !service.commitAddModel) {
        throw new Error("Adding models is unavailable");
      }
      const apiKey = data.apiKey?.trim() ? data.apiKey : undefined;
      if (apiKey && !deps.setSecret) {
        throw new Error("Secret storage is unavailable");
      }
      // Full validation + duplicate check before storing the secret.
      const prepared = await service.prepareAddModel(data.model);
      if (apiKey) {
        await deps.setSecret!(prepared.secretName, apiKey);
      }
      try {
        await service.commitAddModel(
          data.model,
          apiKey ? prepared.secretName : undefined,
        );
      } catch (error) {
        let rollbackNote = "";
        if (apiKey && deps.deleteSecret) {
          try {
            await deps.deleteSecret(prepared.secretName);
            rollbackNote = " The stored secret was rolled back.";
          } catch {
            rollbackNote =
              " Rolling back the stored secret also failed; it is not referenced by any model.";
          }
        }
        throw new Error(
          `Model was not added: ${
            error instanceof Error ? error.message : String(error)
          }.${rollbackNote}`,
        );
      }
      return {
        ...(await payload(["models"])),
        modelName: String(prepared.entry.name),
        ...(apiKey ? { secretName: prepared.secretName } : {}),
      };
    },

    async deleteModel(data) {
      await awaitReady();
      const modelName = data.modelName?.trim();
      if (!modelName) throw new Error("Model name is required");
      if (!service.removeModel) {
        throw new Error("Deleting settings models is unavailable");
      }
      const removed = await service.removeModel(modelName);
      if (removed.secretName && deps.deleteSecret) {
        // The entry is already gone; a failed secret cleanup leaves an
        // unreferenced value in the store, which must not fail the
        // deletion the user asked for.
        try {
          await deps.deleteSecret(removed.secretName);
        } catch {
          log?.(
            `could not delete the stored secret for removed model "${modelName}"`,
          );
        }
      }
      return {
        ...(await payload(["models", "model"])),
        modelName,
      };
    },
  };
}

/**
 * Adapt the extension's encrypted SecretStorage stub to core's secret-store
 * port. Keys are namespaced with `tnt.secret.` so settings `$secret`
 * references never collide with other extension secrets. `store`/`set`/
 * `delete` are provided alongside the port's `get` for write-side callers
 * (e.g. a future "move apiKey into secret storage" UI).
 */
export interface SecretStorageLike {
  get(key: string): Promise<string | undefined>;
  store(key: string, value: string): Promise<void>;
  delete(key: string): Promise<void>;
}

export const SECRET_KEY_PREFIX = "tnt.secret.";

export function createSecretStoreAdapter(storage: SecretStorageLike): {
  get(name: string): Promise<string | undefined>;
  store(name: string, value: string): Promise<void>;
  set(name: string, value: string): Promise<void>;
  delete(name: string): Promise<void>;
} {
  const prefixed = (name: string) => `${SECRET_KEY_PREFIX}${name}`;
  return {
    get: (name) => storage.get(prefixed(name)),
    store: (name, value) => storage.store(prefixed(name), value),
    set: (name, value) => storage.store(prefixed(name), value),
    delete: (name) => storage.delete(prefixed(name)),
  };
}

/**
 * The settings secret store every surface shares, with the editor's
 * legacy encrypted storage as a read-only fallback: a key saved before
 * the shared store existed still resolves, and the first read migrates
 * it into the shared store so the CLI can read it too. New writes go to
 * the shared store only — writing both would let the copies diverge.
 * The legacy copy is left in place (deleting it is the user's call via
 * the editor), and delete clears both so a rollback cannot resurrect a
 * removed secret through the fallback.
 */
export interface SharedSecretStoreLike {
  get(name: string): string | undefined;
  store(name: string, value: string): void;
  delete(name: string): void;
}

export function createSharedSecretAdapter(
  shared: SharedSecretStoreLike,
  legacy: {
    get(name: string): Promise<string | undefined>;
    delete(name: string): Promise<void>;
  },
): {
  get(name: string): Promise<string | undefined>;
  store(name: string, value: string): Promise<void>;
  set(name: string, value: string): Promise<void>;
  delete(name: string): Promise<void>;
} {
  return {
    async get(name) {
      const current = shared.get(name);
      if (current !== undefined) return current;
      const legacyValue = await legacy.get(name);
      if (legacyValue !== undefined) {
        try {
          shared.store(name, legacyValue);
        } catch {
          // Migration is best-effort; the value still resolves this time.
        }
      }
      return legacyValue;
    },
    async store(name, value) {
      shared.store(name, value);
    },
    async set(name, value) {
      shared.store(name, value);
    },
    async delete(name) {
      shared.delete(name);
      await legacy.delete(name);
    },
  };
}

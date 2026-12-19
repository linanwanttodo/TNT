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
export interface SettingsServiceLike {
  load():
    | {
        settings: Record<string, unknown>;
        errors?: (string | SettingsLoadErrorLike)[];
        layers?: unknown;
      }
    | Promise<{
        settings: Record<string, unknown>;
        errors?: (string | SettingsLoadErrorLike)[];
        layers?: unknown;
      }>;
  get(): Record<string, unknown> | Promise<Record<string, unknown>>;
  writeValue(
    key: string,
    value: unknown,
    opts?: { layer?: SettingsWriteLayer; channel?: "gui" | "internal" },
  ): void | Promise<void>;
  watch(
    cb: (settings: Record<string, unknown>, changedKeys: string[]) => void,
  ): () => void;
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
  ) => void;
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

const SECRET_KEY_PATTERN =
  /^(apiKey|api_key|secret|token|password|passwd|authorization)$/i;

/**
 * Deep-clone settings for the webview with plaintext secrets masked
 * (audit #15: settings/get used to ship every plaintext apiKey and env
 * value into the webview). $env/$secret references pass through — they
 * name a secret, they are not one. `env` values are masked wholesale;
 * the GUI only needs the key names. The masked placeholder must never be
 * written back: the GUI write allowlist rejects models/providers/env.
 */
export function redactSettingsForWebview(
  settings: Record<string, unknown>,
): Record<string, unknown> {
  const visit = (node: unknown, key: string): unknown => {
    if (typeof node === "string") {
      if (SECRET_KEY_PATTERN.test(key) && node.length > 0) {
        return REDACTED_SECRET;
      }
      return node;
    }
    if (Array.isArray(node)) return node.map((entry) => visit(entry, key));
    if (node && typeof node === "object") {
      const out: Record<string, unknown> = {};
      for (const [childKey, childValue] of Object.entries(
        node as Record<string, unknown>,
      )) {
        if (key === "env" && typeof childValue === "string") {
          out[childKey] = childValue.length > 0 ? REDACTED_SECRET : childValue;
        } else {
          out[childKey] = visit(childValue, childKey);
        }
      }
      return out;
    }
    return node;
  };
  return visit(settings, "") as Record<string, unknown>;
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

  return {
    async getSettings() {
      await awaitReady();
      const { settings, errors } = await service.load();
      const formatted = formatLoadErrors(errors);
      const redacted = redactSettingsForWebview(settings);
      return formatted
        ? { settings: redacted, errors: formatted }
        : { settings: redacted };
    },

    async updateSettings(data) {
      await awaitReady();
      const layer = data.layer ?? "user";
      // GUI-channel allowlist (audit #15): rejects __proto__ paths,
      // permissions.allow/hooks/env/models/... and plaintext keys in
      // project/local layers before anything is written. The service
      // re-checks with channel:"gui" as defense in depth.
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
      const { settings, errors } = await service.load();
      const redacted = redactSettingsForWebview(settings);
      broadcast?.(redacted, [data.key]);
      const formatted = formatLoadErrors(errors);
      return formatted
        ? { settings: redacted, errors: formatted }
        : { settings: redacted };
    },

    async reportLocalStorage(data) {
      await awaitReady();
      const result = await deps.mergeGuiLocalStoragePrefs({
        globalDir: deps.globalDir,
        prefs: data,
      });
      // The merge writes the settings file directly; reload so the mirror
      // (and the service cache) reflects it immediately.
      const { settings } = await service.load();
      if (result.applied.length > 0) {
        broadcast?.(redactSettingsForWebview(settings), result.applied);
      }
      return result;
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

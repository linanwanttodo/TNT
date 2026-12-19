import type { ToCoreFromWebviewProtocol } from "core/protocol/coreWebview";

/**
 * Host-side handlers for the unified-settings webview channel
 * (`settings/get`, `settings/update`, `settings/reportLocalStorage`).
 *
 * This module is deliberately free of `vscode` and `core/settings` imports:
 * the service and migration functions arrive through injected ports so the
 * handler logic is unit-testable with mocks. The wiring that constructs the
 * real `SettingsService` lives in `registerSettings.ts`.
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
    opts?: { layer?: SettingsWriteLayer },
  ): void | Promise<void>;
  watch(
    cb: (
      settings: Record<string, unknown>,
      changedKeys: string[],
      sources?: Record<string, unknown>,
    ) => void,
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
    sources?: Record<string, unknown>,
    layers?: unknown[],
  ) => void;
  /** Store a secret host-side; value must never be returned to webview. */
  setSecret?: (name: string, value: string) => Promise<void> | void;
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
}

/** Never ship plaintext apiKeys to the webview; refs pass through. */
export function maskPlaintextKeys(
  settings: Record<string, unknown>,
): Record<string, unknown> {
  const clone = JSON.parse(JSON.stringify(settings)) as Record<string, unknown>;
  const mask = (entry: unknown) => {
    if (entry && typeof entry === "object") {
      const record = entry as Record<string, unknown>;
      if (typeof record.apiKey === "string" && record.apiKey) {
        record.apiKey = { $plaintext: true };
      }
    }
  };
  if (Array.isArray(clone.models)) clone.models.forEach(mask);
  if (clone.providers && typeof clone.providers === "object") {
    Object.values(clone.providers as Record<string, unknown>).forEach(mask);
  }
  return clone;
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
      const loaded = await service.load();
      const formatted = formatLoadErrors(loaded.errors);
      return {
        settings: maskPlaintextKeys(loaded.settings),
        sources: loaded.sources as never,
        layers: loaded.layerInfos as never,
        ...(formatted ? { errors: formatted } : {}),
      };
    },

    async updateSettings(data) {
      await awaitReady();
      await service.writeValue(
        data.key,
        data.value,
        data.layer ? { layer: data.layer } : undefined,
      );
      const loaded = await service.load();
      broadcast?.(
        maskPlaintextKeys(loaded.settings),
        [data.key],
        loaded.sources,
        loaded.layerInfos,
      );
      return {
        settings: maskPlaintextKeys(loaded.settings),
        sources: loaded.sources as never,
        layers: loaded.layerInfos as never,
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
          maskPlaintextKeys(loaded.settings),
          result.applied,
          loaded.sources,
          loaded.layerInfos,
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

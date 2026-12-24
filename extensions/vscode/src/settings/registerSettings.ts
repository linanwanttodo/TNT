import type { FromWebviewProtocol } from "core/protocol";
import type { Message } from "core/protocol/messenger";
import { mergeLegacyConfigModels } from "core/settings/legacyConfigModels";
import {
  mergeGuiLocalStoragePrefs,
  migrateUnifiedSettings,
} from "core/settings/migration";
import { SettingsService } from "core/settings/service";
import { createSharedSecretStore } from "core/settings/sharedSecretStore";
import { getTntGlobalPath } from "core/util/paths";
import * as vscode from "vscode";

import { SecretStorage } from "../stubs/SecretStorage";

import {
  createSecretStoreAdapter,
  createSettingsHandlers,
  createSharedSecretAdapter,
  redactSettingsForWebview,
  type SettingsServiceLike,
} from "./settingsHandlers";
import { createStorageHandlers } from "./storageHandlers";

import type { FromWebviewProtocol } from "core/protocol";
import type { Message } from "core/protocol/messenger";

/** Same shape as `VsCodeMessenger.onWebview`. */
export type SettingsOnWebview = <T extends keyof FromWebviewProtocol>(
  messageType: T,
  handler: (
    message: Message<FromWebviewProtocol[T][0]>,
  ) => Promise<FromWebviewProtocol[T][1]> | FromWebviewProtocol[T][1],
) => void;

export interface RegisterSettingsHostOptions {
  context: vscode.ExtensionContext;
  onWebview: SettingsOnWebview;
  /** Push a message to the webview (fire-and-forget, like `agent/event`). */
  send: (messageType: "settings/changed", data: unknown) => void;
  /**
   * Called when settings that feed the runtime model table change
   * (models/providers/model), so the host reloads config and the picker
   * reflects them without a restart.
   */
  onModelsChanged?: () => void;
}

/**
 * Wire the unified-settings channel into the VS Code host:
 *
 * - constructs the core SettingsService (global dir + first workspace
 *   folder as cwd, secrets via the extension SecretStorage stub),
 * - runs the one-time migration once, logging failures without blocking
 *   activation (handlers await it before serving reads/writes),
 * - registers `settings/get` / `settings/update` /
 *   `settings/reportLocalStorage` as host-handled webview messages (the
 *   `plugins/list` pattern — not webview→core pass-through),
 * - forwards file-watch changes to the webview as `settings/changed`.
 */
export function registerSettingsHost(
  opts: RegisterSettingsHostOptions,
): vscode.Disposable {
  const globalDir = getTntGlobalPath();
  const cwd = vscode.workspace.workspaceFolders?.[0]?.uri.fsPath;

  // $secret lives in the shared store under the global directory, so a
  // key saved here resolves in the CLI (and vice versa). The editor's
  // legacy encrypted storage remains a read-only fallback that migrates
  // on first read.
  const secretAdapter = createSharedSecretAdapter(
    createSharedSecretStore(globalDir),
    createSecretStoreAdapter(new SecretStorage(opts.context)),
  );
  const service = new SettingsService({
    globalDir,
    cwd,
    secretStore: secretAdapter,
  });

  const log = (message: string, error?: unknown) => {
    console.error(`[tnt settings] ${message}`, error ?? "");
  };

  // One-time migration (idempotent, marker-guarded in core). Fire and
  // forget for activation; handlers await `ready` so they never race it.
  const ready: Promise<unknown> = Promise.resolve()
    .then(() => migrateUnifiedSettings({ globalDir, cwd }))
    .then((report) => {
      // The report is also persisted next to the migration marker in
      // core; log it here so dropped/warning items are never invisible.
      if (
        report.status === "failed" ||
        report.dropped.length > 0 ||
        report.warnings.length > 0
      ) {
        log(
          `unified settings migration ${report.status}: ` +
            `migrated=[${report.migratedKeys.join(", ")}] ` +
            `dropped=[${report.dropped.join("; ")}] ` +
            `warnings=[${report.warnings.join("; ")}]`,
        );
      }
      return report;
    })
    .catch((error) => {
      log("unified settings migration failed", error);
    });

  const broadcast = (
    settings: Record<string, unknown>,
    changedKeys: string[],
    sources?: Record<string, unknown>,
    layers?: unknown[],
    errors?: string[],
  ) => {
    opts.send("settings/changed", {
      settings: redactSettingsForWebview(settings),
      changedKeys,
      sources,
      layers,
      // A malformed settings file refuses writes; the webview needs the
      // reason on every push, or the page silently shows defaults and
      // the refusal looks like a dead control (re-audit #20).
      ...(errors && errors.length > 0 ? { errors } : {}),
    });
    if (
      changedKeys.some(
        (key) =>
          key === "models" ||
          key.startsWith("models.") ||
          key === "providers" ||
          key.startsWith("providers.") ||
          key === "model" ||
          key === "context.contextWindow" ||
          key === "context",
      )
    ) {
      opts.onModelsChanged?.();
    }
  };
  // TntSettings is a closed interface; the webview channel speaks
  // Record<string, unknown>, so adapt at this boundary.
  const serviceLike: SettingsServiceLike = {
    load: () => {
      const result = service.load();
      return {
        settings: result.settings as Record<string, unknown>,
        errors: result.errors,
        sources: result.sources as Record<string, unknown>,
        layerInfos: result.layerInfos,
      };
    },
    get: () => service.get() as Record<string, unknown>,
    writeValue: (key, value, writeOpts) =>
      service.writeValue(key, value, writeOpts),
    watch: (cb) =>
      service.watch((settings, changedKeys, sources) =>
        cb(
          settings as Record<string, unknown>,
          changedKeys,
          sources as Record<string, unknown> | undefined,
        ),
      ),
    prepareModelSecret: (modelName) => service.prepareModelSecret(modelName),
    commitModelSecret: (modelName, secretName) =>
      service.commitModelSecret(modelName, secretName),
    prepareAddModel: (model) => service.prepareAddModel(model),
    commitAddModel: (model, secretName) =>
      service.commitAddModel(model, secretName),
    removeModel: (modelName) => service.removeModel(modelName),
  };

  const handlers = createSettingsHandlers({
    service: serviceLike,
    globalDir,
    mergeGuiLocalStoragePrefs,
    ready,
    broadcast,
    log,
    setSecret: (name, value) => secretAdapter.store(name, value),
    deleteSecret: (name) => secretAdapter.delete(name),
  });

  opts.onWebview("settings/get", () => handlers.getSettings());
  opts.onWebview("settings/update", (msg) => handlers.updateSettings(msg.data));
  opts.onWebview("settings/reportLocalStorage", (msg) =>
    handlers.reportLocalStorage(msg.data),
  );
  opts.onWebview("settings/setSecret", (msg) => handlers.setSecret(msg.data));
  opts.onWebview("settings/saveModelSecret", (msg) =>
    handlers.saveModelSecret(msg.data),
  );
  opts.onWebview("settings/addModel", (msg) => handlers.addModel(msg.data));
  opts.onWebview("settings/deleteModel", (msg) =>
    handlers.deleteModel(msg.data),
  );

  const storageHandlers = createStorageHandlers({
    globalDir,
    uninstallExtension: async () => {
      const extensionId =
        opts.context.extension?.id ?? "linanwanttodo.tnt-agent";
      await vscode.commands.executeCommand(
        "workbench.extensions.uninstallExtension",
        extensionId,
      );
    },
  });
  opts.onWebview("storage/usage", () => storageHandlers.getUsage());
  opts.onWebview("storage/delete", (msg) =>
    storageHandlers.deleteCategories(msg.data),
  );
  opts.onWebview("storage/uninstall", (msg) =>
    storageHandlers.uninstall(msg.data),
  );
  opts.onWebview("storage/sessions", () => storageHandlers.getSessions());
  opts.onWebview("storage/deleteSession", (msg) =>
    storageHandlers.deleteSession(msg.data),
  );

  const unsubscribe = serviceLike.watch((settings, changedKeys, sources) => {
    // Watch broadcasts carry the full merged settings: broadcast()
    // redacts secrets exactly like settings/get (audit #15/#20). The
    // watch callback has no load errors, so reload to surface a file
    // that just became malformed (or stopped being malformed).
    const loaded = service.load();
    broadcast(
      mergeLegacyConfigModels(settings, globalDir),
      changedKeys,
      sources,
      loaded.layerInfos,
      loaded.errors.map((error) =>
        [error.path, error.key, error.message].filter(Boolean).join(" "),
      ),
    );
  });

  const disposable = new vscode.Disposable(() => unsubscribe());
  opts.context.subscriptions.push(disposable);
  return disposable;
}

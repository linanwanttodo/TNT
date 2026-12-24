import {
  collectStorageUsage,
  deleteAllDeletableCategories,
  deleteStorageCategories,
  deleteStorageSession,
  listStorageSessions,
  formatStorageBytes,
  STORAGE_CATEGORIES,
  STORAGE_CATEGORY_IDS,
  type SessionKind,
  type StorageCategoryId,
  type StorageUsageReport,
} from "core/storage/index.js";

import type {
  StorageDeleteSessionView,
  StorageDeleteView,
  StorageSessionsView,
  StorageUninstallView,
  StorageUsageView,
} from "core/protocol/coreWebview";

/**
 * Host-side handlers for the storage settings channel. Kept free of `vscode`
 * imports so the logic is unit-testable with injected ports, following
 * `settingsHandlers.ts`. Every destructive call must carry
 * `confirmed: true`; the GUI shows the confirmation dialog first.
 */

export interface StorageHandlersDeps {
  globalDir: string;
  /** Uninstall the VS Code extension (real host passes the workbench command). */
  uninstallExtension?: () => Promise<void>;
  now?: () => number;
}

export function toStorageUsageView(
  report: StorageUsageReport,
): StorageUsageView {
  return {
    root: report.root,
    generatedAt: report.generatedAt,
    totalBytes: report.totalBytes,
    categories: report.categories.map((category) => ({
      id: category.id,
      label: category.label,
      description: category.description,
      deletable: category.deletable,
      paths: category.paths,
      sizeBytes: category.sizeBytes,
      fileCount: category.fileCount,
      ...(category.maxBytes !== undefined
        ? { maxBytes: category.maxBytes }
        : {}),
    })),
    configFiles: report.configFiles,
    limits: report.limits,
    limitSources: report.limitSources,
    warnings: report.warnings,
  };
}

export function createStorageHandlers(deps: StorageHandlersDeps) {
  const usage = async (): Promise<StorageUsageView> =>
    toStorageUsageView(
      await collectStorageUsage(deps.globalDir, { now: deps.now?.() }),
    );

  return {
    getUsage: usage,

    async deleteCategories(data: {
      categories: string[];
      confirmed: boolean;
    }): Promise<StorageDeleteView> {
      if (!data.confirmed) {
        throw new Error(
          "storage deletion requires confirmation; nothing was deleted",
        );
      }
      const requested = Array.isArray(data.categories) ? data.categories : [];
      const unknown = requested.filter(
        (category) =>
          !(STORAGE_CATEGORY_IDS as readonly string[]).includes(category),
      );
      if (unknown.length > 0) {
        throw new Error(`unknown storage category: ${unknown.join(", ")}`);
      }
      const nonDeletable = requested.filter(
        (category) =>
          !STORAGE_CATEGORIES.find((entry) => entry.id === category)?.deletable,
      );
      if (nonDeletable.length > 0) {
        throw new Error(
          `storage category is not deletable: ${nonDeletable.join(", ")}`,
        );
      }
      if (requested.length === 0) {
        throw new Error("no storage categories selected");
      }
      const result = deleteStorageCategories(
        deps.globalDir,
        requested as StorageCategoryId[],
      );
      return {
        freedBytes: result.freedBytes,
        deleted: requested,
        errors: result.errors.map((error) => `${error.path}: ${error.message}`),
        usage: await usage(),
      };
    },

    async uninstall(data: {
      target: "data" | "extension";
      confirmed: boolean;
    }): Promise<StorageUninstallView> {
      if (!data.confirmed) {
        return {
          ok: false,
          message: "uninstall requires confirmation; nothing was changed",
        };
      }
      if (data.target === "extension") {
        if (!deps.uninstallExtension) {
          return {
            ok: false,
            message: "extension uninstall is not available in this host",
          };
        }
        try {
          await deps.uninstallExtension();
          return { ok: true };
        } catch (error) {
          return {
            ok: false,
            message: error instanceof Error ? error.message : String(error),
          };
        }
      }
      if (data.target === "data") {
        const result = deleteAllDeletableCategories(deps.globalDir);
        return {
          ok: result.errors.length === 0,
          message:
            `Removed ${formatStorageBytes(result.freedBytes)} of local data` +
            (result.errors.length > 0
              ? `; ${result.errors.length} error(s): ${result.errors
                  .map((error) => error.message)
                  .join("; ")}`
              : "."),
        };
      }
      return {
        ok: false,
        message: `unknown uninstall target: ${String(data.target)}`,
      };
    },

    async getSessions(): Promise<StorageSessionsView> {
      return {
        sessions: listStorageSessions(deps.globalDir, {
          now: deps.now?.(),
        }),
      };
    },

    async deleteSession(data: {
      id: string;
      kind?: string;
      confirmed: boolean;
    }): Promise<StorageDeleteSessionView> {
      if (!data.confirmed) {
        return {
          ok: false,
          error: "session deletion requires confirmation; nothing was deleted",
          sessions: listStorageSessions(deps.globalDir, { now: deps.now?.() }),
        };
      }
      const result = deleteStorageSession(
        deps.globalDir,
        {
          id: data.id,
          ...(data.kind ? { kind: data.kind as SessionKind } : {}),
        },
        { now: deps.now?.() },
      );
      return {
        ...result,
        sessions: listStorageSessions(deps.globalDir, { now: deps.now?.() }),
      };
    },
  };
}

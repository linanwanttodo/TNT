import type {
  StorageDeleteView,
  StorageSessionView,
  StorageUninstallView,
  StorageUsageView,
} from "core/protocol/coreWebview";
import { useContext, useEffect, useMemo, useState } from "react";
import { Button } from "../../../components/ui";
import { IdeMessengerContext } from "../../../context/IdeMessenger";
import { useTranslation } from "../../../i18n";
import { useAppSelector } from "../../../redux/hooks";
import { ConfigHeader } from "../components/ConfigHeader";
import { SettingsRow } from "../components/SettingsRow";

/**
 * Storage settings tab: the same per-category usage `tnt storage` prints,
 * with checkboxes to delete selected categories (inline confirmation) and
 * the uninstall / clean-data entry for this extension.
 */

function formatBytes(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes < 0) return "0 B";
  if (bytes < 1024) return `${bytes} B`;
  const units = ["KiB", "MiB", "GiB", "TiB"];
  let value = bytes;
  let unit = "B";
  for (const next of units) {
    value /= 1024;
    unit = next;
    if (value < 1024) break;
  }
  const rendered =
    value >= 100 || Number.isInteger(value)
      ? value.toFixed(0)
      : value.toFixed(1);
  return `${rendered} ${unit}`;
}

type Pending =
  { kind: "delete" } | { kind: "data" } | { kind: "extension" } | undefined;

export function StorageSection() {
  const { t } = useTranslation();
  const ideMessenger = useContext(IdeMessengerContext);
  const [usage, setUsage] = useState<StorageUsageView | undefined>();
  const [sessions, setSessions] = useState<StorageSessionView[]>([]);
  const [selected, setSelected] = useState<Set<string>>(new Set());
  const [pendingSession, setPendingSession] = useState<
    { id: string; kind: string; name: string; sizeBytes: number } | undefined
  >();
  const [busy, setBusy] = useState(false);
  const [pending, setPending] = useState<Pending>();
  const currentSessionId = useAppSelector((state) => state.session.id);
  const [status, setStatus] = useState<
    { text: string; error?: boolean } | undefined
  >();

  async function refresh() {
    const [usageResponse, sessionsResponse] = await Promise.all([
      ideMessenger.request("storage/usage", undefined),
      ideMessenger.request("storage/sessions", undefined),
    ]);
    if (usageResponse.status === "error") {
      throw new Error(usageResponse.error);
    }
    setUsage(usageResponse.content);
    if (sessionsResponse.status === "success") {
      setSessions(sessionsResponse.content.sessions);
    }
  }

  useEffect(() => {
    refresh().catch((error: unknown) =>
      setStatus({
        text: t("storage.error", {
          error: error instanceof Error ? error.message : String(error),
        }),
        error: true,
      }),
    );
  }, []);

  const selectedCategories = useMemo(
    () =>
      (usage?.categories ?? []).filter((category) => selected.has(category.id)),
    [usage, selected],
  );
  const selectedBytes = selectedCategories.reduce(
    (sum, category) => sum + category.sizeBytes,
    0,
  );

  function toggle(id: string) {
    setSelected((current) => {
      const next = new Set(current);
      if (next.has(id)) next.delete(id);
      else next.add(id);
      return next;
    });
  }

  async function runDelete() {
    setBusy(true);
    setPending(undefined);
    setStatus(undefined);
    try {
      const categories = selectedCategories.map((category) => category.id);
      const response = await ideMessenger.request("storage/delete", {
        categories,
        confirmed: true,
      });
      if (response.status === "error") {
        throw new Error(response.error);
      }
      const result: StorageDeleteView = response.content;
      setUsage(result.usage);
      setSelected(new Set());
      setStatus({
        text:
          t("storage.deleted", {
            categories: categories.join(", "),
            size: formatBytes(result.freedBytes),
          }) + (result.errors.length > 0 ? ` ${result.errors.join("; ")}` : ""),
        error: result.errors.length > 0,
      });
    } catch (error) {
      setStatus({
        text: t("storage.error", {
          error: error instanceof Error ? error.message : String(error),
        }),
        error: true,
      });
    } finally {
      setBusy(false);
    }
  }

  async function runDeleteSession(target: {
    id: string;
    kind: string;
    name: string;
    sizeBytes: number;
  }) {
    setBusy(true);
    setPendingSession(undefined);
    setStatus(undefined);
    try {
      const response = await ideMessenger.request("storage/deleteSession", {
        id: target.id,
        kind: target.kind,
        confirmed: true,
      });
      if (response.status === "error") {
        throw new Error(response.error);
      }
      const result = response.content;
      setSessions(result.sessions);
      if (result.error) {
        setStatus({ text: result.error, error: true });
      } else {
        setStatus({
          text: t("storage.sessionDeleted", {
            name: target.name,
            size: formatBytes(target.sizeBytes),
          }),
        });
        const usageResponse = await ideMessenger.request(
          "storage/usage",
          undefined,
        );
        if (usageResponse.status === "success") setUsage(usageResponse.content);
      }
    } catch (error) {
      setStatus({
        text: t("storage.error", {
          error: error instanceof Error ? error.message : String(error),
        }),
        error: true,
      });
    } finally {
      setBusy(false);
    }
  }

  async function runUninstall(target: "data" | "extension") {
    setBusy(true);
    setPending(undefined);
    setStatus(undefined);
    try {
      const response = await ideMessenger.request("storage/uninstall", {
        target,
        confirmed: true,
      });
      if (response.status === "error") {
        throw new Error(response.error);
      }
      const result: StorageUninstallView = response.content;
      if (target === "data") await refresh();
      setStatus({
        text: result.ok
          ? (result.message ?? t("storage.done"))
          : (result.message ?? t("storage.done")),
        error: !result.ok,
      });
    } catch (error) {
      setStatus({
        text: t("storage.error", {
          error: error instanceof Error ? error.message : String(error),
        }),
        error: true,
      });
    } finally {
      setBusy(false);
    }
  }

  if (!usage) {
    return (
      <ConfigHeader
        title={t("storage.title")}
        subtext={t("storage.loading")}
        showAddButton={false}
      />
    );
  }

  const pendingCategoryNames = selectedCategories
    .map((category) => category.id)
    .join(", ");

  return (
    <>
      <ConfigHeader
        title={t("storage.title")}
        subtext={t("storage.description")}
        showAddButton={false}
      />

      <div className="agent-settings-group">
        <SettingsRow title={t("storage.root")} description={usage.root}>
          <span className="text-foreground text-sm">
            {t("storage.total")}: {formatBytes(usage.totalBytes)}
          </span>
        </SettingsRow>
        <SettingsRow title={t("storage.configFiles")}>
          <span className="flex flex-col items-end gap-0.5">
            {usage.configFiles.map((file) => (
              <code key={file} className="text-2xs">
                {file}
              </code>
            ))}
          </span>
        </SettingsRow>
        <SettingsRow
          title={t("storage.caps", {
            index: formatBytes(usage.limits.indexMaxBytes),
            cache: formatBytes(usage.limits.cacheMaxBytes),
          })}
          description={t("storage.capsHint")}
        >
          {selectedCategories.length > 0 && (
            <span className="text-description text-sm">
              {t("storage.selectedCount", {
                count: selectedCategories.length,
              })}
            </span>
          )}
        </SettingsRow>
      </div>

      {usage.warnings.length > 0 && (
        <div className="agent-settings-group">
          {usage.warnings.map((warning) => (
            <div key={warning} className="px-2 py-1 text-xs text-yellow-500">
              {warning}
            </div>
          ))}
        </div>
      )}

      <div className="agent-settings-group">
        {usage.categories
          .filter(
            (category) => category.sizeBytes > 0 || category.fileCount > 0,
          )
          .map((category) => {
            const overCap =
              category.maxBytes !== undefined &&
              category.sizeBytes > category.maxBytes;
            return (
              <SettingsRow
                key={category.id}
                title={category.label}
                description={category.description}
                disabled={!category.deletable}
              >
                <span className="flex items-center gap-3">
                  <span className="text-foreground text-sm">
                    {formatBytes(category.sizeBytes)}
                  </span>
                  <span className="text-description text-xs">
                    ({category.fileCount})
                  </span>
                  {category.maxBytes !== undefined && (
                    <span
                      className={
                        overCap
                          ? "text-xs text-red-500"
                          : "text-description text-xs"
                      }
                    >
                      / {formatBytes(category.maxBytes)}
                    </span>
                  )}
                  <input
                    type="checkbox"
                    aria-label={category.label}
                    disabled={!category.deletable || busy}
                    checked={selected.has(category.id)}
                    onChange={() => toggle(category.id)}
                  />
                </span>
              </SettingsRow>
            );
          })}
      </div>

      <h2 className="agent-settings-heading">{t("storage.sessionsTitle")}</h2>
      <div className="agent-settings-group">
        <div className="agent-selector-note">{t("storage.sessionsDesc")}</div>
        {sessions.length === 0 ? (
          <div className="padding-x text-description py-2 text-xs">
            {t("storage.sessionEmpty")}
          </div>
        ) : (
          <div className="max-h-96 overflow-y-auto">
            {sessions.map((session) => {
              const name = session.title || session.id;
              const isCurrent = session.id === currentSessionId;
              const blocked =
                session.leased || session.symlinked || isCurrent || busy;
              const confirming =
                pendingSession?.id === session.id &&
                pendingSession?.kind === session.kind;
              return (
                <SettingsRow
                  key={`${session.kind}:${session.id}`}
                  title={name}
                  description={[
                    session.kind === "cli-dir"
                      ? t("storage.sessionKindCli")
                      : t("storage.sessionKindVscode"),
                    t("storage.sessionUpdated", {
                      date: new Date(session.updatedAtMs)
                        .toISOString()
                        .slice(0, 16)
                        .replace("T", " "),
                    }),
                  ].join(" · ")}
                  disabled={blocked}
                >
                  {confirming ? (
                    <span className="flex items-center gap-2">
                      <span className="text-xs">
                        {t("storage.sessionConfirmDetail", {
                          name,
                          size: formatBytes(session.sizeBytes),
                        })}
                      </span>
                      <Button
                        variant="primary"
                        size="sm"
                        disabled={busy}
                        onClick={() =>
                          void runDeleteSession({
                            id: session.id,
                            kind: session.kind,
                            name,
                            sizeBytes: session.sizeBytes,
                          })
                        }
                      >
                        {t("storage.confirm")}
                      </Button>
                      <Button
                        variant="ghost"
                        size="sm"
                        disabled={busy}
                        onClick={() => setPendingSession(undefined)}
                      >
                        {t("storage.cancel")}
                      </Button>
                    </span>
                  ) : (
                    <span className="flex items-center gap-2">
                      {isCurrent && (
                        <span className="text-description text-xs">
                          {t("storage.sessionCurrent")}
                        </span>
                      )}
                      {session.leased && (
                        <span className="text-description text-xs">
                          {t("storage.sessionInUse")}
                        </span>
                      )}
                      <span className="text-foreground text-sm">
                        {formatBytes(session.sizeBytes)}
                      </span>
                      <Button
                        variant="secondary"
                        size="sm"
                        disabled={blocked}
                        onClick={() =>
                          setPendingSession({
                            id: session.id,
                            kind: session.kind,
                            name,
                            sizeBytes: session.sizeBytes,
                          })
                        }
                      >
                        {t("storage.sessionDelete")}
                      </Button>
                    </span>
                  )}
                </SettingsRow>
              );
            })}
          </div>
        )}
      </div>

      <div className="agent-settings-group">
        {pending?.kind === "delete" ? (
          <SettingsRow
            title={t("storage.confirmDeleteTitle")}
            description={t("storage.confirmDeleteDetail", {
              categories: pendingCategoryNames,
              size: formatBytes(selectedBytes),
            })}
          >
            <span className="flex gap-2">
              <Button
                variant="primary"
                size="sm"
                disabled={busy}
                onClick={() => void runDelete()}
              >
                {t("storage.confirm")}
              </Button>
              <Button
                variant="ghost"
                size="sm"
                disabled={busy}
                onClick={() => setPending(undefined)}
              >
                {t("storage.cancel")}
              </Button>
            </span>
          </SettingsRow>
        ) : (
          <SettingsRow
            title={t("storage.deleteSelected")}
            description={`${t("storage.selectedCount", {
              count: selectedCategories.length,
            })} · ${formatBytes(selectedBytes)}`}
          >
            <Button
              variant="secondary"
              size="sm"
              disabled={busy || selectedCategories.length === 0}
              onClick={() => setPending({ kind: "delete" })}
            >
              {t("storage.deleteSelected")}
            </Button>
          </SettingsRow>
        )}
      </div>

      <h2 className="agent-settings-heading">{t("storage.cleanup")}</h2>
      <div className="agent-settings-group">
        <div className="agent-selector-note">{t("storage.cleanupDesc")}</div>
        {pending?.kind === "data" ? (
          <SettingsRow title={t("storage.removeAllData")}>
            <span className="flex gap-2">
              <Button
                variant="primary"
                size="sm"
                disabled={busy}
                onClick={() => void runUninstall("data")}
              >
                {t("storage.confirmAction")}
              </Button>
              <Button
                variant="ghost"
                size="sm"
                disabled={busy}
                onClick={() => setPending(undefined)}
              >
                {t("storage.cancel")}
              </Button>
            </span>
          </SettingsRow>
        ) : (
          <SettingsRow
            title={t("storage.removeAllData")}
            description={t("storage.removeAllDataDesc")}
          >
            <Button
              variant="secondary"
              size="sm"
              disabled={busy}
              onClick={() => setPending({ kind: "data" })}
            >
              {t("storage.removeAllData")}
            </Button>
          </SettingsRow>
        )}
        {pending?.kind === "extension" ? (
          <SettingsRow title={t("storage.uninstallExtension")}>
            <span className="flex gap-2">
              <Button
                variant="primary"
                size="sm"
                disabled={busy}
                onClick={() => void runUninstall("extension")}
              >
                {t("storage.confirmAction")}
              </Button>
              <Button
                variant="ghost"
                size="sm"
                disabled={busy}
                onClick={() => setPending(undefined)}
              >
                {t("storage.cancel")}
              </Button>
            </span>
          </SettingsRow>
        ) : (
          <SettingsRow
            title={t("storage.uninstallExtension")}
            description={t("storage.uninstallExtensionDesc")}
          >
            <Button
              variant="secondary"
              size="sm"
              disabled={busy}
              onClick={() => setPending({ kind: "extension" })}
            >
              {t("storage.uninstallExtension")}
            </Button>
          </SettingsRow>
        )}
      </div>

      {status && (
        <div
          className={
            status.error
              ? "px-2 py-1 text-xs text-red-500"
              : "text-description px-2 py-1 text-xs"
          }
          role="status"
        >
          {status.text}
        </div>
      )}
    </>
  );
}

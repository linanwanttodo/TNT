import {
  ArrowPathIcon,
  MagnifyingGlassIcon,
  PuzzlePieceIcon,
  TrashIcon,
} from "@heroicons/react/24/outline";
import type {
  InstalledPluginView,
  PluginCatalogEntryView,
  PluginInstallPreview,
  PluginManageRequest,
  PluginManageResult,
} from "core/protocol/coreWebview";
import { useContext, useEffect, useState } from "react";
import { Button, EmptyState } from "../../../components/ui";
import { IdeMessengerContext } from "../../../context/IdeMessenger";
import { useTranslation } from "../../../i18n";
import { useAppSelector } from "../../../redux/hooks";
import { ConfigHeader } from "../components/ConfigHeader";
import { ManageConfirm, ManageSwitch } from "./ManageControls";

/**
 * Plugin management: installed list with enable/disable + uninstall, and
 * marketplace search with a two-step trust gate (preview provenance, then
 * confirm) before anything is downloaded. All operations go through the
 * host's `plugins/manage` executor, shared with the `/plugins` command.
 */
export function PluginsSection() {
  const { t } = useTranslation();
  const ideMessenger = useContext(IdeMessengerContext);
  const config = useAppSelector((store) => store.config.config);
  const [plugins, setPlugins] = useState<InstalledPluginView[]>([]);
  const [error, setError] = useState<string | undefined>();
  const [loading, setLoading] = useState(true);
  const [query, setQuery] = useState("");
  const [results, setResults] = useState<
    PluginCatalogEntryView[] | undefined
  >();
  const [searching, setSearching] = useState(false);
  const [preview, setPreview] = useState<PluginInstallPreview | undefined>();
  const [uninstallTarget, setUninstallTarget] = useState<
    InstalledPluginView | undefined
  >();
  const [busyId, setBusyId] = useState<string | undefined>();
  const [status, setStatus] = useState<
    { text: string; error?: boolean } | undefined
  >();

  async function manage(
    request: PluginManageRequest,
  ): Promise<PluginManageResult> {
    const response = await ideMessenger.request("plugins/manage", request);
    if (response.status === "error") {
      throw new Error(response.error);
    }
    return response.content;
  }

  async function loadPlugins() {
    setLoading(true);
    try {
      const response = await ideMessenger.request("plugins/list", undefined);
      if (response.status === "error") {
        throw new Error(response.error);
      }
      setPlugins(response.content.plugins);
      setError(response.content.error);
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setLoading(false);
    }
  }

  useEffect(() => {
    void loadPlugins();
  }, [config.slashCommands?.length]);

  function applyResult(result: PluginManageResult) {
    if (result.plugins) {
      setPlugins(result.plugins);
    }
    if (result.status === "error") {
      setStatus({
        text: result.error ?? t("plugins.actionFailed"),
        error: true,
      });
    } else if (result.message) {
      setStatus({ text: result.message });
    }
  }

  async function runSearch() {
    setSearching(true);
    setStatus(undefined);
    try {
      const result = await manage({ action: "search", query });
      if (result.status === "error") {
        applyResult(result);
        setResults([]);
      } else {
        setResults(result.results ?? []);
        if (result.warning) {
          setStatus({ text: result.warning });
        }
      }
    } catch (e) {
      setStatus({
        text: e instanceof Error ? e.message : String(e),
        error: true,
      });
    } finally {
      setSearching(false);
    }
  }

  async function requestInstall(entry: PluginCatalogEntryView) {
    setBusyId(entry.id);
    setStatus(undefined);
    try {
      const result = await manage({ action: "previewInstall", id: entry.id });
      if (result.status === "error" || !result.preview) {
        applyResult(result);
      } else {
        setPreview(result.preview);
      }
    } catch (e) {
      setStatus({
        text: e instanceof Error ? e.message : String(e),
        error: true,
      });
    } finally {
      setBusyId(undefined);
    }
  }

  async function confirmInstall() {
    if (!preview) return;
    setBusyId(preview.id);
    setStatus({ text: t("plugins.installing", { name: preview.name }) });
    try {
      const result = await manage({
        action: "install",
        id: preview.id,
        confirmed: true,
      });
      applyResult(result);
      if (result.status === "ok") {
        setPreview(undefined);
        setResults((current) =>
          current?.map((entry) =>
            entry.id === preview.id
              ? { ...entry, installed: true, enabled: true }
              : entry,
          ),
        );
      }
    } catch (e) {
      setStatus({
        text: e instanceof Error ? e.message : String(e),
        error: true,
      });
    } finally {
      setBusyId(undefined);
    }
  }

  async function toggleEnabled(plugin: InstalledPluginView, enabled: boolean) {
    setBusyId(plugin.id);
    try {
      applyResult(
        await manage({ action: "setEnabled", id: plugin.id, enabled }),
      );
    } catch (e) {
      setStatus({
        text: e instanceof Error ? e.message : String(e),
        error: true,
      });
    } finally {
      setBusyId(undefined);
    }
  }

  async function confirmUninstall() {
    if (!uninstallTarget) return;
    setBusyId(uninstallTarget.id);
    try {
      const result = await manage({
        action: "uninstall",
        id: uninstallTarget.id,
      });
      applyResult(result);
      if (result.status === "ok") {
        setUninstallTarget(undefined);
      }
    } catch (e) {
      setStatus({
        text: e instanceof Error ? e.message : String(e),
        error: true,
      });
    } finally {
      setBusyId(undefined);
    }
  }

  return (
    <div className="agent-settings-page">
      <ConfigHeader
        title={t("plugins.title")}
        subtext={t("plugins.subtitle")}
        className="mb-2"
      />

      <div className="mb-2 flex items-center gap-2">
        <label className="agent-settings-search flex-1">
          <MagnifyingGlassIcon className="h-3.5 w-3.5" />
          <input
            placeholder={t("plugins.searchPlaceholder")}
            value={query}
            onChange={(event) => setQuery(event.target.value)}
            onKeyDown={(event) => {
              if (event.key === "Enter") {
                event.preventDefault();
                void runSearch();
              }
            }}
          />
        </label>
        <Button
          variant="outline"
          size="sm"
          disabled={searching}
          onClick={() => void runSearch()}
        >
          {searching ? t("plugins.searching") : t("plugins.search")}
        </Button>
      </div>

      {status && (
        <div className="agent-manage-status" data-error={!!status.error}>
          {status.text}
        </div>
      )}

      {preview && (
        <ManageConfirm
          title={t("plugins.installTitle", { name: preview.name })}
          confirmLabel={t("plugins.install")}
          busy={busyId === preview.id}
          rows={[
            { label: t("plugins.fieldId"), value: preview.id },
            ...(preview.version
              ? [{ label: t("plugins.fieldVersion"), value: preview.version }]
              : []),
            { label: t("plugins.fieldSource"), value: preview.source },
            ...(preview.author
              ? [{ label: t("plugins.fieldAuthor"), value: preview.author }]
              : []),
            ...(preview.description
              ? [
                  {
                    label: t("plugins.fieldDescription"),
                    value: preview.description,
                  },
                ]
              : []),
            ...(preview.componentTypes?.length
              ? [
                  {
                    label: t("plugins.fieldComponents"),
                    value: preview.componentTypes.join(", "),
                  },
                ]
              : []),
            ...(preview.dependencySources?.length
              ? [
                  {
                    label: t("plugins.fieldDependencies"),
                    value: preview.dependencySources.join("\n"),
                  },
                ]
              : preview.dependencies.length
                ? [
                    {
                      label: t("plugins.fieldDependencies"),
                      value: preview.dependencies.join(", "),
                    },
                  ]
                : []),
            ...(preview.alreadyInstalled
              ? [
                  {
                    label: t("plugins.fieldState"),
                    value: t("plugins.alreadyInstalled"),
                  },
                ]
              : []),
          ]}
          onConfirm={() => void confirmInstall()}
          onCancel={() => setPreview(undefined)}
        />
      )}

      {results !== undefined && (
        <div className="agent-settings-group mb-3">
          {results.length === 0 ? (
            <EmptyState message={t("plugins.noResults")} />
          ) : (
            results.map((entry) => (
              <div className="agent-settings-row" key={entry.id}>
                <div className="flex min-w-0 items-center gap-3">
                  <PuzzlePieceIcon className="text-description h-4 w-4 flex-shrink-0" />
                  <div className="min-w-0">
                    <div className="flex items-baseline gap-2">
                      <span className="truncate text-sm">{entry.name}</span>
                      {entry.version && (
                        <span className="text-description-muted text-xs">
                          {entry.version}
                        </span>
                      )}
                      <span className="text-description-muted text-xs">
                        {entry.marketplace}
                      </span>
                    </div>
                    <div className="text-description-muted truncate text-xs">
                      {entry.description || entry.source}
                    </div>
                  </div>
                </div>
                {entry.installed ? (
                  <span className="agent-plugin-state" data-enabled={true}>
                    {t("plugins.installedBadge")}
                  </span>
                ) : (
                  <Button
                    variant="outline"
                    size="sm"
                    disabled={busyId === entry.id}
                    onClick={() => void requestInstall(entry)}
                  >
                    {busyId === entry.id
                      ? t("manage.working")
                      : t("plugins.install")}
                  </Button>
                )}
              </div>
            ))
          )}
        </div>
      )}

      <div className="mb-3 flex items-center justify-between">
        <span className="agent-settings-hint">
          {t("plugins.installed", { count: plugins.length })}
          {plugins.length > 0
            ? t("plugins.enabledCount", {
                count: plugins.filter((plugin) => plugin.enabled).length,
              })
            : ""}
        </span>
        <Button
          variant="ghost"
          size="sm"
          className="text-description-muted hover:enabled:text-foreground h-6 gap-1 px-1.5"
          disabled={loading}
          onClick={() => void loadPlugins()}
        >
          <ArrowPathIcon className="h-3.5 w-3.5" />
          {t("plugins.refresh")}
        </Button>
      </div>

      {error && (
        <div className="agent-settings-group mb-3">
          <EmptyState message={t("plugins.readError", { error })} />
        </div>
      )}

      {uninstallTarget && (
        <ManageConfirm
          title={t("plugins.uninstallTitle", { name: uninstallTarget.name })}
          confirmLabel={t("plugins.uninstall")}
          danger
          busy={busyId === uninstallTarget.id}
          rows={[
            { label: t("plugins.fieldId"), value: uninstallTarget.id },
            ...(uninstallTarget.version
              ? [
                  {
                    label: t("plugins.fieldVersion"),
                    value: uninstallTarget.version,
                  },
                ]
              : []),
          ]}
          onConfirm={() => void confirmUninstall()}
          onCancel={() => setUninstallTarget(undefined)}
        />
      )}

      {plugins.length > 0 ? (
        <div className="agent-settings-group">
          {plugins.map((plugin) => (
            <div
              className="agent-settings-row"
              key={plugin.id}
              data-disabled={!plugin.enabled}
            >
              <div className="flex min-w-0 items-center gap-3">
                <PuzzlePieceIcon className="text-description h-4 w-4 flex-shrink-0" />
                <div className="min-w-0">
                  <div className="flex items-baseline gap-2">
                    <span className="truncate text-sm">{plugin.name}</span>
                    {plugin.version && (
                      <span className="text-description-muted text-xs">
                        {plugin.version}
                      </span>
                    )}
                  </div>
                  <div className="text-description-muted truncate text-xs">
                    {plugin.description || plugin.id}
                  </div>
                  {plugin.contributions && (
                    <div className="text-description-muted truncate text-xs">
                      {t("plugins.contributions", {
                        skills: plugin.contributions.skills,
                        commands: plugin.contributions.commands,
                        agents: plugin.contributions.agents,
                        mcp: plugin.contributions.mcpServers,
                      })}
                    </div>
                  )}
                </div>
              </div>
              <div className="flex flex-shrink-0 items-center gap-2">
                <span
                  className="agent-plugin-state"
                  data-enabled={plugin.enabled}
                >
                  {plugin.enabled
                    ? t("plugins.enabled")
                    : t("plugins.disabled")}
                </span>
                <ManageSwitch
                  enabled={plugin.enabled}
                  disabled={busyId === plugin.id}
                  label={t(
                    plugin.enabled
                      ? "plugins.disableLabel"
                      : "plugins.enableLabel",
                    { name: plugin.name },
                  )}
                  onChange={(enabled) => void toggleEnabled(plugin, enabled)}
                />
                <Button
                  variant="ghost"
                  size="sm"
                  className="text-description-muted hover:enabled:text-foreground h-6 w-6 p-0"
                  disabled={busyId === plugin.id}
                  title={t("plugins.uninstallLabel", { name: plugin.name })}
                  aria-label={t("plugins.uninstallLabel", {
                    name: plugin.name,
                  })}
                  onClick={() => setUninstallTarget(plugin)}
                >
                  <TrashIcon className="h-3.5 w-3.5" />
                </Button>
              </div>
            </div>
          ))}
        </div>
      ) : (
        !loading &&
        !error && (
          <div className="agent-settings-group">
            <EmptyState message={t("plugins.empty")} />
          </div>
        )
      )}
    </div>
  );
}

import {
  ArrowPathIcon,
  MagnifyingGlassIcon,
  PlusIcon,
  PuzzlePieceIcon,
  TrashIcon,
} from "@heroicons/react/24/outline";
import type {
  InstalledPluginView,
  MarketplaceView,
  PluginCatalogEntryView,
  PluginDetailView,
  PluginErrorView,
  PluginInstallPreview,
  PluginManageRequest,
  PluginManageResult,
} from "core/protocol/coreWebview";
import {
  useContext,
  useEffect,
  useMemo,
  useRef,
  useState,
  type MouseEvent,
} from "react";
import { Button, EmptyState } from "../../../components/ui";
import { IdeMessengerContext } from "../../../context/IdeMessenger";
import { useTranslation } from "../../../i18n";
import { useAppSelector } from "../../../redux/hooks";
import { ConfigHeader } from "../components/ConfigHeader";
import { ManageConfirm, ManageSwitch } from "./ManageControls";
import { PluginDetail } from "./PluginDetail";

type Tab = "discover" | "installed" | "marketplaces" | "errors";

/**
 * Plugin marketplace: Discover / Installed / Marketplaces / Errors tabs
 * over the same registry, catalogue cache and installed tree the CLI
 * browser uses. Installs stay trust-gated (preview provenance, then
 * confirm); marketplace add/remove/refresh are real registry operations;
 * failures land in the Errors tab as well as the status line. There is
 * no built-in plugin concept in TNT, so there is no Built-in tab.
 * Install counts render only when the published official statistics
 * name the plugin; ratings are not available anywhere and never shown.
 */
export function PluginsSection() {
  const { t } = useTranslation();
  const ideMessenger = useContext(IdeMessengerContext);
  const config = useAppSelector((store) => store.config.config);
  const [tab, setTab] = useState<Tab>("discover");
  const [plugins, setPlugins] = useState<InstalledPluginView[]>([]);
  const [listError, setListError] = useState<string | undefined>();
  const [loading, setLoading] = useState(true);
  const [query, setQuery] = useState("");
  const [installedQuery, setInstalledQuery] = useState("");
  const [category, setCategory] = useState<string | undefined>();
  const [results, setResults] = useState<PluginCatalogEntryView[]>([]);
  const [searching, setSearching] = useState(false);
  const [marketplaces, setMarketplaces] = useState<MarketplaceView[]>([]);
  const [serverErrors, setServerErrors] = useState<PluginErrorView[]>([]);
  const [sessionErrors, setSessionErrors] = useState<PluginErrorView[]>([]);
  const [detail, setDetail] = useState<PluginDetailView | undefined>();
  const [preview, setPreview] = useState<PluginInstallPreview | undefined>();
  const [uninstallTarget, setUninstallTarget] = useState<
    { id: string; name: string; version?: string } | undefined
  >();
  const [removeTarget, setRemoveTarget] = useState<
    MarketplaceView | undefined
  >();
  const [addSource, setAddSource] = useState("");
  const [addName, setAddName] = useState("");
  const [busyId, setBusyId] = useState<string | undefined>();
  const [status, setStatus] = useState<
    { text: string; error?: boolean } | undefined
  >();
  const firstSearch = useRef(true);

  const errors = useMemo<PluginErrorView[]>(
    () => [
      ...(listError
        ? [
            {
              id: "installed-list",
              title: t("plugins.tabInstalled"),
              detail: listError,
            },
          ]
        : []),
      ...serverErrors,
      ...sessionErrors,
    ],
    [listError, serverErrors, sessionErrors, t],
  );

  async function manage(
    request: PluginManageRequest,
  ): Promise<PluginManageResult> {
    const response = await ideMessenger.request("plugins/manage", request);
    if (response.status === "error") {
      throw new Error(response.error);
    }
    return response.content;
  }

  function recordError(title: string, message: string) {
    setSessionErrors((current) => [
      { id: `session:${Date.now()}:${current.length}`, title, detail: message },
      ...current,
    ]);
  }

  function applyResult(result: PluginManageResult, errorTitle?: string) {
    if (result.plugins) {
      setPlugins(result.plugins);
    }
    if (result.marketplaces) {
      setMarketplaces(result.marketplaces);
    }
    if (result.errors) {
      setServerErrors(result.errors);
    }
    if (result.status === "error") {
      const text = result.error ?? t("plugins.actionFailed");
      setStatus({ text, error: true });
      if (errorTitle) {
        recordError(errorTitle, text);
      }
    } else if (result.message) {
      setStatus({ text: result.message });
    }
  }

  async function loadPlugins() {
    setLoading(true);
    try {
      const response = await ideMessenger.request("plugins/list", undefined);
      if (response.status === "error") {
        throw new Error(response.error);
      }
      setPlugins(response.content.plugins);
      setListError(response.content.error);
    } catch (e) {
      setListError(e instanceof Error ? e.message : String(e));
    } finally {
      setLoading(false);
    }
  }

  async function loadOverview() {
    try {
      applyResult(await manage({ action: "overview" }));
    } catch (e) {
      recordError(
        t("plugins.tabMarketplaces"),
        e instanceof Error ? e.message : String(e),
      );
    }
  }

  async function runSearch(nextQuery: string) {
    setSearching(true);
    try {
      const result = await manage({ action: "search", query: nextQuery });
      if (result.status === "error") {
        applyResult(result, t("plugins.tabDiscover"));
        setResults([]);
      } else {
        setResults(result.results ?? []);
        if (result.warning) {
          setStatus({ text: result.warning });
          recordError(t("plugins.tabDiscover"), result.warning);
        }
      }
    } catch (e) {
      const text = e instanceof Error ? e.message : String(e);
      setStatus({ text, error: true });
      recordError(t("plugins.tabDiscover"), text);
    } finally {
      setSearching(false);
    }
  }

  useEffect(() => {
    void loadPlugins();
    void loadOverview();
    void runSearch("");
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [config.slashCommands?.length]);

  useEffect(() => {
    if (firstSearch.current) {
      firstSearch.current = false;
      return;
    }
    const timer = setTimeout(() => void runSearch(query), 300);
    return () => clearTimeout(timer);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [query]);

  async function openDetail(id: string) {
    setBusyId(id);
    try {
      const result = await manage({ action: "detail", id });
      if (result.status === "error" || !result.detail) {
        applyResult(result, id);
      } else {
        setDetail(result.detail);
        setPreview(undefined);
      }
    } catch (e) {
      const text = e instanceof Error ? e.message : String(e);
      setStatus({ text, error: true });
      recordError(id, text);
    } finally {
      setBusyId(undefined);
    }
  }

  async function requestInstall(id: string) {
    setBusyId(id);
    setStatus(undefined);
    try {
      const result = await manage({ action: "previewInstall", id });
      if (result.status === "error" || !result.preview) {
        applyResult(result, id);
      } else {
        setPreview(result.preview);
      }
    } catch (e) {
      const text = e instanceof Error ? e.message : String(e);
      setStatus({ text, error: true });
      recordError(id, text);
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
      applyResult(result, preview.id);
      if (result.status === "ok") {
        const installedId = preview.id;
        setPreview(undefined);
        setResults((current) =>
          current.map((entry) =>
            entry.id === installedId
              ? { ...entry, installed: true, enabled: true }
              : entry,
          ),
        );
        void loadOverview();
        if (detail?.id === installedId) {
          void openDetail(installedId);
        }
      }
    } catch (e) {
      const text = e instanceof Error ? e.message : String(e);
      setStatus({ text, error: true });
      recordError(preview.id, text);
    } finally {
      setBusyId(undefined);
    }
  }

  async function toggleEnabled(
    plugin: { id: string; name: string },
    enabled: boolean,
  ) {
    setBusyId(plugin.id);
    try {
      const result = await manage({
        action: "setEnabled",
        id: plugin.id,
        enabled,
      });
      applyResult(result, plugin.id);
      if (result.status === "ok" && detail?.id === plugin.id) {
        setDetail({ ...detail, enabled });
      }
    } catch (e) {
      const text = e instanceof Error ? e.message : String(e);
      setStatus({ text, error: true });
      recordError(plugin.id, text);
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
      applyResult(result, uninstallTarget.id);
      if (result.status === "ok") {
        const removedId = uninstallTarget.id;
        setUninstallTarget(undefined);
        setResults((current) =>
          current.map((entry) =>
            entry.id === removedId
              ? { ...entry, installed: false, enabled: undefined }
              : entry,
          ),
        );
        void loadOverview();
        if (detail?.id === removedId) {
          void openDetail(removedId);
        }
      }
    } catch (e) {
      const text = e instanceof Error ? e.message : String(e);
      setStatus({ text, error: true });
      recordError(uninstallTarget.id, text);
    } finally {
      setBusyId(undefined);
    }
  }

  async function addMarketplace() {
    const source = addSource.trim();
    if (!source) return;
    setBusyId("marketplace:add");
    setStatus(undefined);
    try {
      const result = await manage({
        action: "addMarketplace",
        source,
        name: addName.trim() || undefined,
      });
      applyResult(result, source);
      if (result.status === "ok") {
        setAddSource("");
        setAddName("");
        void runSearch(query);
      }
    } catch (e) {
      const text = e instanceof Error ? e.message : String(e);
      setStatus({ text, error: true });
      recordError(source, text);
    } finally {
      setBusyId(undefined);
    }
  }

  async function confirmRemoveMarketplace() {
    if (!removeTarget) return;
    setBusyId(`marketplace:${removeTarget.name}`);
    try {
      const result = await manage({
        action: "removeMarketplace",
        name: removeTarget.name,
      });
      applyResult(result, removeTarget.name);
      if (result.status === "ok") {
        setRemoveTarget(undefined);
        void runSearch(query);
      }
    } catch (e) {
      const text = e instanceof Error ? e.message : String(e);
      setStatus({ text, error: true });
      recordError(removeTarget.name, text);
    } finally {
      setBusyId(undefined);
    }
  }

  async function refreshMarketplace(market: MarketplaceView) {
    setBusyId(`marketplace:${market.name}`);
    setStatus(undefined);
    try {
      const result = await manage({
        action: "refreshMarketplace",
        name: market.name,
      });
      applyResult(result, market.name);
      if (result.status === "ok") {
        void runSearch(query);
      }
    } catch (e) {
      const text = e instanceof Error ? e.message : String(e);
      setStatus({ text, error: true });
      recordError(market.name, text);
    } finally {
      setBusyId(undefined);
    }
  }

  const categories = useMemo(
    () =>
      [
        ...new Set(
          results
            .map((entry) => entry.category)
            .filter((value): value is string => !!value),
        ),
      ].sort(),
    [results],
  );
  const visibleResults = category
    ? results.filter((entry) => entry.category === category)
    : results;
  const visiblePlugins = plugins.filter((plugin) => {
    const needle = installedQuery.trim().toLowerCase();
    return (
      !needle ||
      `${plugin.name} ${plugin.description ?? ""} ${plugin.marketplace ?? ""}`
        .toLowerCase()
        .includes(needle)
    );
  });

  function relativeUpdated(iso?: string): string | undefined {
    if (!iso) return undefined;
    const then = new Date(iso).getTime();
    if (!Number.isFinite(then)) return undefined;
    const minutes = Math.floor((Date.now() - then) / 60000);
    if (minutes < 1) return t("plugins.updatedJustNow");
    if (minutes < 60) return t("plugins.updatedMinutes", { count: minutes });
    const hours = Math.floor(minutes / 60);
    if (hours < 24) return t("plugins.updatedHours", { count: hours });
    return t("plugins.updatedDays", { count: Math.floor(hours / 24) });
  }

  function capabilityBadges(kinds?: string[]) {
    if (!kinds?.length) return null;
    return (
      <span className="agent-plugin-badges">
        {kinds.map((kind) => (
          <span className="agent-plugin-badge" key={kind}>
            {kind}
          </span>
        ))}
      </span>
    );
  }

  function installedBadges(plugin: InstalledPluginView) {
    const names = plugin.componentNames;
    if (!names) return null;
    const kinds = (
      [
        ["skills", names.skills],
        ["commands", names.commands],
        ["agents", names.agents],
        ["hooks", names.hooks],
        ["mcp", names.mcpServers],
      ] as const
    )
      .filter(([, list]) => list.length > 0)
      .map(([kind, list]) => `${kind} ${list.length}`);
    return capabilityBadges(kinds);
  }

  const tabs: { id: Tab; label: string }[] = [
    { id: "discover", label: t("plugins.tabDiscover") },
    { id: "installed", label: t("plugins.tabInstalled") },
    { id: "marketplaces", label: t("plugins.tabMarketplaces") },
    {
      id: "errors",
      label: errors.length
        ? t("plugins.tabErrorsCount", { count: errors.length })
        : t("plugins.tabErrors"),
    },
  ];

  return (
    <div className="agent-settings-page">
      <ConfigHeader
        title={t("plugins.title")}
        subtext={t("plugins.subtitle")}
        className="mb-2"
      />

      <div className="agent-plugin-tabs" role="tablist">
        {tabs.map((entry) => (
          <button
            key={entry.id}
            type="button"
            role="tab"
            aria-selected={tab === entry.id && !detail}
            className="agent-plugin-tab"
            data-active={tab === entry.id && !detail}
            onClick={() => {
              setTab(entry.id);
              setDetail(undefined);
              setPreview(undefined);
            }}
          >
            {entry.label}
          </button>
        ))}
      </div>

      {status && (
        <div className="agent-manage-status" data-error={!!status.error}>
          {status.text}
        </div>
      )}

      {preview && (
        <>
          <div className="agent-settings-hint mb-1">
            {t("plugins.trustNote")}
          </div>
          <ManageConfirm
            title={t("plugins.installTitle", { name: preview.name })}
            confirmLabel={t("plugins.install")}
            busy={busyId === preview.id}
            rows={[
              { label: t("plugins.fieldId"), value: preview.id },
              ...(preview.version
                ? [
                    {
                      label: t("plugins.fieldVersion"),
                      value: preview.version,
                    },
                  ]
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
        </>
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

      {detail ? (
        <PluginDetail
          detail={detail}
          busy={busyId === detail.id}
          onBack={() => setDetail(undefined)}
          onInstall={() => void requestInstall(detail.id)}
          onToggle={(enabled) =>
            void toggleEnabled({ id: detail.id, name: detail.name }, enabled)
          }
          onUninstall={() =>
            setUninstallTarget({
              id: detail.id,
              name: detail.name,
              version: detail.version,
            })
          }
        />
      ) : tab === "discover" ? (
        <>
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
                    void runSearch(query);
                  }
                }}
              />
            </label>
            <Button
              variant="outline"
              size="sm"
              disabled={searching}
              onClick={() => void runSearch(query)}
            >
              {searching ? t("plugins.searching") : t("plugins.search")}
            </Button>
          </div>

          {categories.length > 0 && (
            <div className="agent-plugin-chips">
              <button
                type="button"
                className="agent-plugin-chip"
                data-active={!category}
                onClick={() => setCategory(undefined)}
              >
                {t("plugins.allCategories")}
              </button>
              {categories.map((value) => (
                <button
                  key={value}
                  type="button"
                  className="agent-plugin-chip"
                  data-active={category === value}
                  onClick={() =>
                    setCategory(category === value ? undefined : value)
                  }
                >
                  {value}
                </button>
              ))}
            </div>
          )}

          <div className="agent-settings-group">
            {visibleResults.length === 0 ? (
              <EmptyState
                message={
                  searching ? t("plugins.searching") : t("plugins.noResults")
                }
              />
            ) : (
              visibleResults.map((entry) => (
                <div
                  className="agent-settings-row agent-plugin-card"
                  key={entry.id}
                  role="button"
                  tabIndex={0}
                  aria-label={t("plugins.detailsLabel", { name: entry.name })}
                  onClick={() => void openDetail(entry.id)}
                  onKeyDown={(event) => {
                    if (event.key === "Enter") void openDetail(entry.id);
                  }}
                >
                  <div className="flex min-w-0 items-center gap-3">
                    <PuzzlePieceIcon className="text-description h-4 w-4 flex-shrink-0" />
                    <div className="min-w-0">
                      <div className="flex flex-wrap items-baseline gap-2">
                        <span className="truncate text-sm">{entry.name}</span>
                        {entry.version && (
                          <span className="text-description-muted text-xs">
                            {entry.version}
                          </span>
                        )}
                        <span className="text-description-muted text-xs">
                          {entry.marketplace}
                        </span>
                        {entry.installs !== undefined && (
                          <span className="text-description-muted text-xs">
                            {t("plugins.installs", { count: entry.installs })}
                          </span>
                        )}
                      </div>
                      <div className="text-description-muted truncate text-xs">
                        {entry.description || entry.source}
                      </div>
                      <div className="text-description-muted truncate text-xs">
                        {entry.source}
                        {entry.category ? ` · ${entry.category}` : ""}
                      </div>
                      {capabilityBadges(entry.componentTypes)}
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
                      onClick={(event: MouseEvent) => {
                        event.stopPropagation();
                        void requestInstall(entry.id);
                      }}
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
        </>
      ) : tab === "installed" ? (
        <>
          <div className="mb-2 flex items-center gap-2">
            <label className="agent-settings-search flex-1">
              <MagnifyingGlassIcon className="h-3.5 w-3.5" />
              <input
                placeholder={t("plugins.searchInstalledPlaceholder")}
                value={installedQuery}
                onChange={(event) => setInstalledQuery(event.target.value)}
              />
            </label>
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
          <div className="mb-3">
            <span className="agent-settings-hint">
              {t("plugins.installed", { count: plugins.length })}
              {plugins.length > 0
                ? t("plugins.enabledCount", {
                    count: plugins.filter((plugin) => plugin.enabled).length,
                  })
                : ""}
            </span>
          </div>
          {listError && (
            <div className="agent-settings-group mb-3">
              <EmptyState
                message={t("plugins.readError", { error: listError })}
              />
            </div>
          )}
          {visiblePlugins.length > 0 ? (
            <div className="agent-settings-group">
              {visiblePlugins.map((plugin) => (
                <div
                  className="agent-settings-row agent-plugin-card"
                  key={plugin.id}
                  data-disabled={!plugin.enabled}
                  role="button"
                  tabIndex={0}
                  aria-label={t("plugins.detailsLabel", {
                    name: plugin.name,
                  })}
                  onClick={() => void openDetail(plugin.id)}
                  onKeyDown={(event) => {
                    if (event.key === "Enter") void openDetail(plugin.id);
                  }}
                >
                  <div className="flex min-w-0 items-center gap-3">
                    <PuzzlePieceIcon className="text-description h-4 w-4 flex-shrink-0" />
                    <div className="min-w-0">
                      <div className="flex flex-wrap items-baseline gap-2">
                        <span className="truncate text-sm">{plugin.name}</span>
                        {plugin.version && (
                          <span className="text-description-muted text-xs">
                            {plugin.version}
                          </span>
                        )}
                        {plugin.marketplace && (
                          <span className="text-description-muted text-xs">
                            {plugin.marketplace}
                          </span>
                        )}
                      </div>
                      <div className="text-description-muted truncate text-xs">
                        {plugin.description || plugin.id}
                      </div>
                      {installedBadges(plugin)}
                    </div>
                  </div>
                  <div
                    className="flex flex-shrink-0 items-center gap-2"
                    onClick={(event) => event.stopPropagation()}
                  >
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
                      onChange={(enabled) =>
                        void toggleEnabled(plugin, enabled)
                      }
                    />
                    <Button
                      variant="ghost"
                      size="sm"
                      className="text-description-muted hover:enabled:text-foreground h-6 w-6 p-0"
                      disabled={busyId === plugin.id}
                      title={t("plugins.uninstallLabel", {
                        name: plugin.name,
                      })}
                      aria-label={t("plugins.uninstallLabel", {
                        name: plugin.name,
                      })}
                      onClick={() =>
                        setUninstallTarget({
                          id: plugin.id,
                          name: plugin.name,
                          version: plugin.version,
                        })
                      }
                    >
                      <TrashIcon className="h-3.5 w-3.5" />
                    </Button>
                  </div>
                </div>
              ))}
            </div>
          ) : (
            !loading &&
            !listError && (
              <div className="agent-settings-group">
                <EmptyState
                  message={
                    plugins.length
                      ? t("plugins.noInstalledMatches")
                      : t("plugins.empty")
                  }
                />
              </div>
            )
          )}
        </>
      ) : tab === "marketplaces" ? (
        <>
          <div className="mb-2 flex items-center gap-2">
            <label className="agent-settings-search flex-1">
              <PlusIcon className="h-3.5 w-3.5" />
              <input
                placeholder={t("plugins.addMarketplacePlaceholder")}
                value={addSource}
                onChange={(event) => setAddSource(event.target.value)}
                onKeyDown={(event) => {
                  if (event.key === "Enter") {
                    event.preventDefault();
                    void addMarketplace();
                  }
                }}
              />
            </label>
            <label className="agent-settings-search">
              <input
                placeholder={t("plugins.addMarketplaceNamePlaceholder")}
                value={addName}
                onChange={(event) => setAddName(event.target.value)}
              />
            </label>
            <Button
              variant="outline"
              size="sm"
              disabled={!addSource.trim() || busyId === "marketplace:add"}
              onClick={() => void addMarketplace()}
            >
              {busyId === "marketplace:add"
                ? t("manage.working")
                : t("plugins.addMarketplace")}
            </Button>
          </div>

          {removeTarget && (
            <ManageConfirm
              title={t("plugins.removeMarketplaceTitle", {
                name: removeTarget.name,
              })}
              confirmLabel={t("plugins.removeMarketplace")}
              danger
              busy={busyId === `marketplace:${removeTarget.name}`}
              rows={[
                {
                  label: t("plugins.fieldSource"),
                  value: removeTarget.source,
                },
                {
                  label: t("plugins.fieldState"),
                  value: t("plugins.removeMarketplaceNote"),
                },
              ]}
              onConfirm={() => void confirmRemoveMarketplace()}
              onCancel={() => setRemoveTarget(undefined)}
            />
          )}

          <div className="agent-settings-group">
            {marketplaces.length === 0 ? (
              <EmptyState message={t("plugins.noMarketplaces")} />
            ) : (
              marketplaces.map((market) => {
                const updated = relativeUpdated(market.lastUpdated);
                return (
                  <div className="agent-settings-row" key={market.name}>
                    <div className="flex min-w-0 items-center gap-3">
                      <PuzzlePieceIcon className="text-description h-4 w-4 flex-shrink-0" />
                      <div className="min-w-0">
                        <div className="flex flex-wrap items-baseline gap-2">
                          <span className="truncate text-sm">
                            {market.name}
                          </span>
                          {market.readOnly && (
                            <span className="agent-plugin-badge">
                              {t("plugins.marketplaceReadOnly")}
                            </span>
                          )}
                        </div>
                        <div className="text-description-muted truncate text-xs">
                          {market.available !== undefined
                            ? t("plugins.marketplaceStats", {
                                available: market.available,
                                installed: market.installed,
                              })
                            : `${t("plugins.marketplaceUnreadable")} · ${t(
                                "plugins.installed",
                                { count: market.installed },
                              )}`}
                          {updated
                            ? ` · ${t("plugins.marketplaceUpdated", {
                                when: updated,
                              })}`
                            : ""}
                        </div>
                        <div className="text-description-muted truncate text-xs">
                          {market.source}
                        </div>
                        {market.error && (
                          <div
                            className="agent-manage-status"
                            data-error={true}
                          >
                            {market.error}
                          </div>
                        )}
                      </div>
                    </div>
                    {!market.readOnly && (
                      <div className="flex flex-shrink-0 items-center gap-1">
                        <Button
                          variant="ghost"
                          size="sm"
                          className="text-description-muted hover:enabled:text-foreground h-6 w-6 p-0"
                          disabled={busyId === `marketplace:${market.name}`}
                          title={t("plugins.refreshMarketplaceLabel", {
                            name: market.name,
                          })}
                          aria-label={t("plugins.refreshMarketplaceLabel", {
                            name: market.name,
                          })}
                          onClick={() => void refreshMarketplace(market)}
                        >
                          <ArrowPathIcon className="h-3.5 w-3.5" />
                        </Button>
                        <Button
                          variant="ghost"
                          size="sm"
                          className="text-description-muted hover:enabled:text-foreground h-6 w-6 p-0"
                          disabled={busyId === `marketplace:${market.name}`}
                          title={t("plugins.removeMarketplaceLabel", {
                            name: market.name,
                          })}
                          aria-label={t("plugins.removeMarketplaceLabel", {
                            name: market.name,
                          })}
                          onClick={() => setRemoveTarget(market)}
                        >
                          <TrashIcon className="h-3.5 w-3.5" />
                        </Button>
                      </div>
                    )}
                  </div>
                );
              })
            )}
          </div>
        </>
      ) : (
        <div className="agent-settings-group">
          {errors.length === 0 ? (
            <EmptyState message={t("plugins.noErrors")} />
          ) : (
            errors.map((error) => (
              <div className="agent-settings-row" key={error.id}>
                <div className="min-w-0">
                  <div className="truncate text-sm">{error.title}</div>
                  <div className="text-description-muted text-xs">
                    {error.detail}
                  </div>
                </div>
              </div>
            ))
          )}
        </div>
      )}
    </div>
  );
}

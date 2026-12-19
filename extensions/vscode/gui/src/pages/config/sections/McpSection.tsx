import { ConfigYaml, parseConfigYaml } from "@tnt/config-yaml";
import {
  ArrowPathIcon,
  ChevronDownIcon,
  CircleStackIcon,
  CommandLineIcon,
  EllipsisVerticalIcon,
  GlobeAltIcon,
  MagnifyingGlassIcon,
  PencilIcon,
  PlayCircleIcon,
  StopCircleIcon,
  TrashIcon,
  UserCircleIcon,
} from "@heroicons/react/24/outline";
import { MCPConnectionStatus, MCPServerStatus } from "core";
import type {
  McpCatalogEntryView,
  McpInstallPreview,
  McpManageRequest,
  McpManageResult,
  McpServerView,
} from "core/protocol/coreWebview";
import { useContext, useEffect, useMemo, useState } from "react";
import Alert from "../../../components/gui/Alert";
import { ToolTip } from "../../../components/gui/Tooltip";
import {
  Button,
  EmptyState,
  Listbox,
  ListboxButton,
  ListboxOption,
  ListboxOptions,
} from "../../../components/ui";
import { useAuth } from "../../../context/Auth";
import { IdeMessengerContext } from "../../../context/IdeMessenger";
import { useEditBlock } from "../../../hooks/useEditBlock";
import { useTranslation } from "../../../i18n";
import { useAppDispatch, useAppSelector } from "../../../redux/hooks";
import { updateConfig } from "../../../redux/slices/configSlice";
import { ConfigHeader } from "../components/ConfigHeader";
import { ManageConfirm, ManageSwitch } from "./ManageControls";
import { ToolPoliciesGroup } from "../components/ToolPoliciesGroup";

interface MCPServerStatusProps {
  allToolsOff: boolean;
  server: MCPServerStatus;
  serverFromYaml?: NonNullable<ConfigYaml["mcpServers"]>[number];
  duplicateDetection: Record<string, boolean>;
}

const ServerStatusKey: Record<MCPConnectionStatus, string> = {
  connected: "mcp.status.active",
  connecting: "mcp.status.connecting",
  "not-connected": "mcp.status.inactive",
  disabled: "mcp.status.off",
  authenticating: "mcp.status.authenticating",
  error: "mcp.status.error",
};

const ServerStatusColor: Record<MCPConnectionStatus, string> = {
  connected: "bg-success",
  connecting: "bg-warning",
  "not-connected": "bg-description-muted",
  disabled: "bg-description-muted",
  authenticating: "bg-warning",
  error: "bg-error",
};

function MCPServerPreview({
  server,
  serverFromYaml,
  allToolsOff,
  duplicateDetection,
}: MCPServerStatusProps) {
  const { t } = useTranslation();
  const [expandedSections, setExpandedSections] = useState<{
    [key: string]: boolean;
  }>({});
  const ideMessenger = useContext(IdeMessengerContext);
  const config = useAppSelector((store) => store.config.config);
  const editBlock = useEditBlock();

  const dispatch = useAppDispatch();
  const updateMCPServerStatus = (status: MCPServerStatus["status"]) => {
    dispatch(
      updateConfig({
        ...config,
        mcpServerStatuses: config.mcpServerStatuses.map((s) =>
          s.id === server.id
            ? {
                ...s,
                status,
              }
            : s,
        ),
      }),
    );
  };

  const onAuthenticate = async () => {
    if ("url" in server) {
      updateMCPServerStatus("authenticating");
      await ideMessenger.request("mcp/startAuthentication", {
        serverId: server.id,
        serverUrl: server.url,
      });
    }
  };

  const onRemoveAuth = async () => {
    if ("url" in server) {
      updateMCPServerStatus("authenticating");
      await ideMessenger.request("mcp/removeAuthentication", {
        serverId: server.id,
        serverUrl: server.url,
      });
    }
  };

  const onRefresh = async () => {
    updateMCPServerStatus("connecting");
    if (server.status === "disabled") {
      await ideMessenger.request("mcp/setServerEnabled", {
        id: server.id,
        enabled: true,
      });
    } else {
      await ideMessenger.request("mcp/reloadServer", {
        id: server.id,
      });
    }
  };

  const onDisconnect = async () => {
    updateMCPServerStatus("disabled");
    dispatch(
      updateConfig({
        ...config,
        tools: config.tools.filter((tool) => tool.group !== server.id),
      }),
    );
    await ideMessenger.request("mcp/setServerEnabled", {
      id: server.id,
      enabled: false,
    });
  };

  const toggleSection = (section: string) => {
    setExpandedSections((prev) => ({
      ...prev,
      [section]: !prev[section],
    }));
  };

  const ResourceRow = ({
    title,
    items,
    icon,
    sectionKey,
  }: {
    title: string;
    items:
      | MCPServerStatus["prompts"]
      | MCPServerStatus["resources"]
      | MCPServerStatus["resourceTemplates"];
    icon: React.ReactNode;
    sectionKey: string;
  }) => {
    const isExpanded = expandedSections[sectionKey];
    const hasItems = items.length > 0;

    return (
      <div>
        <div
          className="mx-2 flex cursor-pointer items-center justify-between rounded hover:bg-gray-50 hover:bg-opacity-5"
          onClick={() => toggleSection(sectionKey)}
        >
          <div className="flex items-center gap-3">
            <ChevronDownIcon
              className={`text-description h-3 w-3 transition-transform ${isExpanded ? "rotate-180" : ""}`}
            />
            <div className="flex items-center gap-2">
              {icon}
              <span className="text-sm">{title}</span>
              <div className="flex h-5 w-5 items-center justify-center rounded-md bg-gray-600 px-0.5 text-xs font-medium text-white">
                {items.length}
              </div>
            </div>
          </div>
        </div>

        {isExpanded && (
          <div className="mx-2 my-2 mb-3">
            {hasItems ? (
              <div className="space-y-1">
                {items.map((item, idx) => {
                  return (
                    <div
                      key={idx}
                      className="text-description rounded bg-gray-50 bg-opacity-5 px-2 py-1 text-xs"
                    >
                      <code>{item.name}</code>
                      {item.description && (
                        <div className="mt-1 text-xs text-gray-500">
                          {item.description}
                        </div>
                      )}
                    </div>
                  );
                })}
              </div>
            ) : (
              <div className="text-xs italic text-gray-500">
                {t("mcp.noItems", { title })}
              </div>
            )}
          </div>
        )}
      </div>
    );
  };

  return (
    <div>
      <div className="agent-settings-row">
        <div className="flex items-center gap-3">
          <div className="flex-1">
            <div className="flex items-center gap-3">
              <h3 className="my-0 text-sm font-medium">{server.name}</h3>
              <ToolTip
                content={t(
                  ServerStatusKey[server.status] ?? "mcp.status.error",
                )}
              >
                <div
                  className={`h-2 w-2 flex-shrink-0 rounded-full ${ServerStatusColor[server.status] ?? "bg-error"}`}
                />
              </ToolTip>
            </div>
          </div>
        </div>

        <div className="flex items-center gap-1">
          {server.isProtectedResource &&
            "url" in server &&
            server.status !== "connected" && (
              <ToolTip
                content={
                  server.status === "error"
                    ? t("mcp.authenticate")
                    : server.status === "authenticating"
                      ? t("mcp.authenticating")
                      : t("mcp.removeAuth")
                }
              >
                <Button
                  onClick={
                    server.status === "error"
                      ? onAuthenticate
                      : server.status === "authenticating"
                        ? undefined
                        : onRemoveAuth
                  }
                  variant="ghost"
                  size="sm"
                  className="text-description-muted hover:enabled:text-foreground my-0 h-6 w-6 p-0 pt-0.5"
                  disabled={server.status === "authenticating"}
                >
                  {server.status === "authenticating" ? (
                    <GlobeAltIcon className="animate-spin-slow h-4 w-4 flex-shrink-0" />
                  ) : (
                    <UserCircleIcon className="h-4 w-4 flex-shrink-0" />
                  )}
                </Button>
              </ToolTip>
            )}
          <Listbox>
            <ListboxButton>
              <EllipsisVerticalIcon className="h-4 w-4 flex-shrink-0" />
            </ListboxButton>
            <ListboxOptions className="min-w-fit" anchor="bottom end">
              {server.isProtectedResource && server.status === "connected" && (
                <ListboxOption
                  value="remove auth"
                  onClick={onRemoveAuth}
                  className="justify-start gap-x-1.5"
                >
                  <UserCircleIcon className="h-4 w-4 flex-shrink-0" />{" "}
                  {t("mcp.logout")}
                </ListboxOption>
              )}

              <ListboxOption
                value="edit mcp"
                className="justify-start gap-x-1.5"
                onClick={() =>
                  editBlock(
                    serverFromYaml && "uses" in serverFromYaml
                      ? serverFromYaml.uses
                      : undefined,
                    server.sourceFile,
                  )
                }
              >
                <PencilIcon
                  className={
                    "h-3.5 w-3.5 flex-shrink-0 cursor-pointer text-gray-400 text-inherit hover:brightness-125"
                  }
                />
                {t("mcp.edit")}
              </ListboxOption>

              {server.status === "connected" && (
                <ListboxOption
                  value="disconnect"
                  onClick={onDisconnect}
                  className="justify-start gap-x-1.5"
                >
                  <StopCircleIcon className="h-4 w-4 flex-shrink-0" />{" "}
                  {t("mcp.disconnect")}
                </ListboxOption>
              )}

              {server.status !== "connecting" && (
                <ListboxOption
                  value="reconnect"
                  onClick={onRefresh}
                  className="justify-start gap-x-1.5"
                >
                  {server.status === "disabled" ? (
                    <PlayCircleIcon className="h-4 w-4 flex-shrink-0" />
                  ) : (
                    <ArrowPathIcon className="h-4 w-4 flex-shrink-0" />
                  )}
                  {t("mcp.reload")}
                </ListboxOption>
              )}
            </ListboxOptions>
          </Listbox>
        </div>
      </div>

      <div className="mt-1">
        <ToolPoliciesGroup
          showIcon={true}
          groupName={server.name}
          displayName={t("mcp.tools")}
          allToolsOff={allToolsOff}
          duplicateDetection={duplicateDetection}
        />
        {server.prompts.length > 0 && (
          <ResourceRow
            title={t("mcp.prompts")}
            items={server.prompts}
            icon={
              <CommandLineIcon className="text-description h-4 w-4 flex-shrink-0" />
            }
            sectionKey={`${server.id}-prompts`}
          />
        )}
        {(server.resources.length > 0 ||
          server.resourceTemplates.length > 0) && (
          <ResourceRow
            title={t("mcp.resources")}
            items={[...server.resources, ...server.resourceTemplates]}
            icon={
              <CircleStackIcon className="text-description h-4 w-4 flex-shrink-0" />
            }
            sectionKey={`${server.id}-resources`}
          />
        )}
      </div>

      {server.errors && server.errors.length > 0 && (
        <div className="mt-3 space-y-2">
          {server.errors.map((error, errorIndex) => (
            <Alert
              key={errorIndex}
              type="error"
              size="sm"
              className="cursor-pointer transition-all hover:underline"
              onClick={() =>
                void ideMessenger.ide.showVirtualFile(server.name, error)
              }
            >
              <span className="text-xs">
                {error.length > 150 ? error.substring(0, 150) + "..." : error}
              </span>
            </Alert>
          ))}
        </div>
      )}

      {server.infos && server.infos.length > 0 && (
        <div className="mt-3 space-y-2">
          {server.infos.map((info, infoIndex) => (
            <Alert
              key={infoIndex}
              type="info"
              size="sm"
              className="transition-all"
              onClick={() =>
                void ideMessenger.ide.showVirtualFile(server.name, info)
              }
            >
              <span
                className="text-xs"
                dangerouslySetInnerHTML={{ __html: info }}
              />
            </Alert>
          ))}
        </div>
      )}
    </div>
  );
}

/**
 * MCP management against the shared mcp.json: catalogue search (curated +
 * public registry), two-step install confirmation showing the launch
 * command, and per-server enable/disable + remove. The config-status list
 * below stays the connection view; this panel is the file view both the
 * pane and the CLI edit.
 */
function McpManagePanel({
  onServersChange,
}: {
  onServersChange?: (count: number) => void;
}) {
  const { t } = useTranslation();
  const ideMessenger = useContext(IdeMessengerContext);
  const [servers, setServers] = useState<McpServerView[]>([]);
  const [query, setQuery] = useState("");
  const [results, setResults] = useState<McpCatalogEntryView[] | undefined>();
  const [searching, setSearching] = useState(false);
  const [preview, setPreview] = useState<McpInstallPreview | undefined>();
  const [removeTarget, setRemoveTarget] = useState<McpServerView | undefined>();
  const [busyName, setBusyName] = useState<string | undefined>();
  const [status, setStatus] = useState<
    { text: string; error?: boolean } | undefined
  >();

  async function manage(request: McpManageRequest): Promise<McpManageResult> {
    const response = await ideMessenger.request("mcp/manage", request);
    if (response.status === "error") {
      throw new Error(response.error);
    }
    return response.content;
  }

  function applyResult(result: McpManageResult) {
    if (result.servers) {
      setServers(result.servers);
      onServersChange?.(result.servers.length);
    }
    if (result.status === "error") {
      setStatus({ text: result.error ?? t("mcp.actionFailed"), error: true });
    } else if (result.message) {
      setStatus({ text: result.message });
    }
  }

  useEffect(() => {
    void (async () => {
      try {
        const result = await manage({ action: "list" });
        if (result.servers) {
          setServers(result.servers);
          onServersChange?.(result.servers.length);
        }
      } catch {
        // Older host without mcp/manage: the status list below still works.
      }
    })();
  }, []);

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
        if (result.servers) {
          setServers(result.servers);
          onServersChange?.(result.servers.length);
        }
        if (result.warning) setStatus({ text: result.warning });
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

  async function requestInstall(entry: McpCatalogEntryView) {
    setBusyName(entry.name);
    setStatus(undefined);
    try {
      const result = await manage({
        action: "previewInstall",
        name: entry.name,
      });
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
      setBusyName(undefined);
    }
  }

  async function confirmInstall() {
    if (!preview) return;
    setBusyName(preview.name);
    setStatus({ text: t("mcp.installing", { name: preview.title }) });
    try {
      const result = await manage({
        action: "install",
        name: preview.name,
        confirmed: true,
      });
      applyResult(result);
      if (result.status === "ok") {
        setPreview(undefined);
        setResults((current) =>
          current?.map((entry) =>
            entry.name === preview.name ? { ...entry, installed: true } : entry,
          ),
        );
      }
    } catch (e) {
      setStatus({
        text: e instanceof Error ? e.message : String(e),
        error: true,
      });
    } finally {
      setBusyName(undefined);
    }
  }

  async function toggleEnabled(server: McpServerView, enabled: boolean) {
    setBusyName(server.name);
    try {
      applyResult(
        await manage({ action: "setEnabled", name: server.name, enabled }),
      );
    } catch (e) {
      setStatus({
        text: e instanceof Error ? e.message : String(e),
        error: true,
      });
    } finally {
      setBusyName(undefined);
    }
  }

  async function confirmRemove() {
    if (!removeTarget) return;
    setBusyName(removeTarget.name);
    try {
      const result = await manage({
        action: "remove",
        name: removeTarget.name,
      });
      applyResult(result);
      if (result.status === "ok") {
        setRemoveTarget(undefined);
      }
    } catch (e) {
      setStatus({
        text: e instanceof Error ? e.message : String(e),
        error: true,
      });
    } finally {
      setBusyName(undefined);
    }
  }

  return (
    <div className="mb-4">
      <div className="mb-2 flex items-center gap-2">
        <label className="agent-settings-search flex-1">
          <MagnifyingGlassIcon className="h-3.5 w-3.5" />
          <input
            placeholder={t("mcp.searchPlaceholder")}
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
          {searching ? t("mcp.searching") : t("mcp.search")}
        </Button>
      </div>

      {status && (
        <div className="agent-manage-status" data-error={!!status.error}>
          {status.text}
        </div>
      )}

      {preview && (
        <ManageConfirm
          title={t("mcp.installTitle", { name: preview.title })}
          confirmLabel={t("mcp.install")}
          busy={busyName === preview.name}
          rows={[
            { label: t("mcp.fieldName"), value: preview.name },
            { label: t("mcp.fieldOrigin"), value: preview.origin },
            ...(preview.target
              ? [{ label: t("mcp.fieldLaunches"), value: preview.target }]
              : []),
            ...(preview.description
              ? [
                  {
                    label: t("mcp.fieldDescription"),
                    value: preview.description,
                  },
                ]
              : []),
            ...(preview.envKeys?.length
              ? [
                  {
                    label: t("mcp.fieldEnv"),
                    value: preview.envKeys.join(", "),
                  },
                ]
              : []),
            ...(preview.alreadyInstalled
              ? [
                  {
                    label: t("mcp.fieldState"),
                    value: t("mcp.alreadyInstalled"),
                  },
                ]
              : []),
            ...(preview.preservedEnvKeys?.length
              ? [
                  {
                    label: t("mcp.fieldEnv"),
                    value: t("mcp.preservedEnv", {
                      keys: preview.preservedEnvKeys.join(", "),
                    }),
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
            <EmptyState message={t("mcp.noResults")} />
          ) : (
            results.map((entry) => (
              <div
                className="agent-settings-row"
                key={`${entry.origin}:${entry.name}`}
              >
                <div className="min-w-0">
                  <div className="flex items-baseline gap-2">
                    <span className="truncate text-sm">{entry.title}</span>
                    <span className="text-description-muted text-xs">
                      {entry.name} · {entry.origin}
                    </span>
                  </div>
                  <div className="text-description-muted truncate text-xs">
                    {entry.description || entry.target}
                  </div>
                </div>
                {entry.installed ? (
                  <span className="agent-plugin-state" data-enabled={true}>
                    {t("mcp.installedBadge")}
                  </span>
                ) : (
                  <Button
                    variant="outline"
                    size="sm"
                    disabled={busyName === entry.name}
                    onClick={() => void requestInstall(entry)}
                  >
                    {busyName === entry.name
                      ? t("manage.working")
                      : t("mcp.install")}
                  </Button>
                )}
              </div>
            ))
          )}
        </div>
      )}

      {removeTarget && (
        <ManageConfirm
          title={t("mcp.removeTitle", { name: removeTarget.name })}
          confirmLabel={t("mcp.remove")}
          danger
          busy={busyName === removeTarget.name}
          rows={[
            { label: t("mcp.fieldName"), value: removeTarget.name },
            ...(removeTarget.target
              ? [{ label: t("mcp.fieldLaunches"), value: removeTarget.target }]
              : []),
          ]}
          onConfirm={() => void confirmRemove()}
          onCancel={() => setRemoveTarget(undefined)}
        />
      )}

      {servers.length > 0 && (
        <>
          <div className="agent-settings-hint mb-1">
            {t("mcp.configured", { count: servers.length })}
          </div>
          <div className="agent-settings-group">
            {servers.map((server) => (
              <div
                className="agent-settings-row"
                key={server.name}
                data-disabled={!server.enabled}
              >
                <div className="min-w-0">
                  <div className="truncate text-sm">{server.name}</div>
                  {server.target && (
                    <div className="text-description-muted truncate text-xs">
                      {server.target}
                    </div>
                  )}
                </div>
                <div className="flex flex-shrink-0 items-center gap-2">
                  <span
                    className="agent-plugin-state"
                    data-enabled={server.enabled}
                  >
                    {server.enabled ? t("mcp.enabled") : t("mcp.disabled")}
                  </span>
                  <ManageSwitch
                    enabled={server.enabled}
                    disabled={busyName === server.name}
                    label={t(
                      server.enabled ? "mcp.disableLabel" : "mcp.enableLabel",
                      { name: server.name },
                    )}
                    onChange={(enabled) => void toggleEnabled(server, enabled)}
                  />
                  <Button
                    variant="ghost"
                    size="sm"
                    className="text-description-muted hover:enabled:text-foreground h-6 w-6 p-0"
                    disabled={busyName === server.name}
                    title={t("mcp.removeLabel", { name: server.name })}
                    aria-label={t("mcp.removeLabel", { name: server.name })}
                    onClick={() => setRemoveTarget(server)}
                  >
                    <TrashIcon className="h-3.5 w-3.5" />
                  </Button>
                </div>
              </div>
            ))}
          </div>
        </>
      )}
    </div>
  );
}

export function McpSection() {
  const { t } = useTranslation();
  const availableTools = useAppSelector((state) => state.config.config.tools);
  const mode = useAppSelector((store) => store.session.mode);
  const servers = useAppSelector(
    (store) => store.config.config.mcpServerStatuses,
  );
  const { selectedProfile } = useAuth();
  const ideMessenger = useContext(IdeMessengerContext);
  const [managedCount, setManagedCount] = useState(0);

  const duplicateDetection = useMemo(() => {
    const counts: Record<string, number> = {};
    availableTools.forEach((tool) => {
      if (counts[tool.function.name]) {
        counts[tool.function.name] = counts[tool.function.name] + 1;
      } else {
        counts[tool.function.name] = 1;
      }
    });
    return Object.fromEntries(
      Object.entries(counts).map(([k, v]) => [k, v > 1]),
    );
  }, [availableTools]);

  const mergedBlocks = useMemo(() => {
    const parsed = selectedProfile?.rawYaml
      ? parseConfigYaml(selectedProfile?.rawYaml ?? "")
      : undefined;

    const yamlServersByName = new Map(
      parsed?.mcpServers
        ?.filter(
          (server): server is NonNullable<typeof server> & { name: string } =>
            server != null && "name" in server,
        )
        .map((server) => [server.name, server]) ?? [],
    );

    return (servers ?? []).map((doc: MCPServerStatus) => ({
      block: doc,
      blockFromYaml: yamlServersByName.get(doc.name),
    }));
  }, [servers, selectedProfile]);

  const handleAddMcpServer = () => {
    void ideMessenger.request("config/addLocalWorkspaceBlock", {
      blockType: "mcpServers",
    });
  };

  const allToolsOff = useMemo(() => mode === "chat", [mode]);

  return (
    <div className="agent-settings-page">
      <ConfigHeader
        title={t("mcp.title")}
        subtext={t("mcp.subtitle")}
        className="mb-2"
        onAddClick={handleAddMcpServer}
        addButtonTooltip={t("mcp.addServer")}
      />
      <McpManagePanel onServersChange={setManagedCount} />
      <div className="mb-4 space-y-6">
        {mode === "chat" && (
          <Alert type="info" size="sm">
            <span className="text-2xs italic">{t("mcp.chatDisabled")}</span>
          </Alert>
        )}
        {mergedBlocks.length > 0 ? (
          <div className="agent-settings-group">
            {mergedBlocks.map(({ block, blockFromYaml }) => (
              <MCPServerPreview
                key={block.name}
                server={block}
                serverFromYaml={blockFromYaml}
                allToolsOff={allToolsOff}
                duplicateDetection={duplicateDetection}
              />
            ))}
          </div>
        ) : managedCount > 0 ? null : (
          <div className="agent-settings-group">
            <EmptyState message={t("mcp.empty")} />
          </div>
        )}
      </div>
    </div>
  );
}

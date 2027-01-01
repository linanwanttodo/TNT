import * as React from "react"
import {
  Check,
  ChevronRight,
  ChevronsUpDown,
  CircleAlert,
  CircleCheck,
  CircleQuestionMark,
  FileJson,
  Plus,
  QrCode,
  RefreshCw,
  Search,
  Sparkles,
  Star,
  Trash2,
  Wand2,
} from "lucide-react"
import { renderSVG } from "uqr"
import { bridge } from "@/bridge"
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert"
import { Button } from "@/components/ui/button"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogTitle,
} from "@/components/ui/dialog"
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu"
import { Input } from "@/components/ui/input"
import { Switch } from "@/components/ui/switch"
import { REGISTRY_AGENTS } from "@/data/registry.generated"
import { cn } from "@/lib/utils"
import { useI18n, type MessageKey } from "@/i18n"
import type {
  AppState,
  CompletionSettings,
  LanguageSetting,
  PairedDevice,
  PairingCode,
  PairingStatus,
  ServerConfig,
  Settings as SettingsType,
  ThemeSetting,
} from "@shared/protocol"

type CompletionPatch = Partial<Omit<CompletionSettings, "hasApiKey">> & { apiKey?: string }
type TabId = "agents" | "servers" | "completion" | "appearance"

const TABS: { id: TabId; labelKey: MessageKey; keywords: string[] }[] = [
  {
    id: "agents",
    labelKey: "settings.tab.agents",
    keywords: ["agents", "acp", "registry", "custom agents", "opencode", "claude", "智能体", "代理", "注册表", "自定义"],
  },
  {
    id: "servers",
    labelKey: "settings.tab.servers",
    keywords: ["servers", "relay", "tnt", "pairing", "qr", "url", "endpoint", "服务器", "中继", "配对", "二维码"],
  },
  {
    id: "completion",
    labelKey: "settings.tab.completion",
    keywords: [
      "completion",
      "tab",
      "copilot",
      "inline",
      "ghost text",
      "model",
      "api key",
      "provider",
      "补全",
      "内联",
      "模型",
      "密钥",
    ],
  },
  {
    id: "appearance",
    labelKey: "settings.tab.appearance",
    keywords: ["appearance", "theme", "dark", "light", "about", "version", "language", "外观", "主题", "深色", "浅色", "语言", "关于", "版本"],
  },
]

function Group({ title, children }: { title: string; children: React.ReactNode }) {
  return (
    <div className="mt-7">
      <h3 className="border-b border-border pb-2 text-xs font-medium tracking-wider text-muted-foreground">
        {title}
      </h3>
      <div>{children}</div>
    </div>
  )
}

function Row({
  title,
  description,
  control,
}: {
  title: React.ReactNode
  description?: React.ReactNode
  control?: React.ReactNode
}) {
  return (
    <div className="flex flex-col gap-2 border-b border-border/60 py-4 last:border-b-0 @min-[460px]:flex-row @min-[460px]:items-center @min-[460px]:justify-between @min-[460px]:gap-8">
      <div className="min-w-0">
        <div className="text-[13.5px] leading-5 text-foreground/90">{title}</div>
        {description && (
          <div className="mt-1 text-[12.5px] leading-relaxed text-muted-foreground">{description}</div>
        )}
      </div>
      {control && (
        <div className="flex shrink-0 items-center gap-1 @min-[460px]:justify-end">{control}</div>
      )}
    </div>
  )
}

function Badge({ children }: { children: React.ReactNode }) {
  return (
    <span className="ml-1.5 inline-block rounded border border-border px-1 py-px align-middle text-[10px] font-normal text-muted-foreground">
      {children}
    </span>
  )
}

function SelectControl({
  value,
  options,
  onChange,
  ariaLabel,
}: {
  value: string
  options: { value: string; label: string }[]
  onChange: (value: string) => void
  ariaLabel: string
}) {
  const current = options.find((option) => option.value === value)
  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        render={
          <button
            type="button"
            aria-label={ariaLabel}
            className="inline-flex h-7 w-full min-w-32 items-center justify-between gap-2 rounded-md border border-border bg-muted/50 px-2.5 text-[13px] text-foreground outline-none hover:bg-muted @min-[460px]:w-auto"
          >
            <span className="truncate">{current?.label ?? value}</span>
            <ChevronsUpDown className="size-3.5 shrink-0 text-muted-foreground" />
          </button>
        }
      />
      <DropdownMenuContent align="end" sideOffset={4} className="w-auto min-w-32 p-1">
        <DropdownMenuRadioGroup
          value={value}
          onValueChange={(next) => {
            if (typeof next === "string") onChange(next)
          }}
        >
          {options.map((option) => (
            <DropdownMenuRadioItem
              key={option.value}
              value={option.value}
              closeOnClick
              className="min-h-7 py-1 pr-7 pl-2 text-[13px]"
            >
              {option.label}
            </DropdownMenuRadioItem>
          ))}
        </DropdownMenuRadioGroup>
      </DropdownMenuContent>
    </DropdownMenu>
  )
}

function IconButton({
  label,
  danger,
  onClick,
  children,
}: {
  label: string
  danger?: boolean
  onClick: () => void
  children: React.ReactNode
}) {
  return (
    <button
      type="button"
      aria-label={label}
      title={label}
      onClick={onClick}
      className={cn(
        "flex size-7 shrink-0 items-center justify-center rounded-md text-muted-foreground outline-none hover:bg-muted hover:text-foreground",
        danger && "hover:text-destructive",
      )}
    >
      {children}
    </button>
  )
}

function AgentsTab({
  state,
  onUpdateSettings,
  onEnableAgent,
  onOpenAcpConfig,
  onRefreshAgents,
  onNewThread,
}: {
  state: AppState
  onUpdateSettings: (patch: Partial<SettingsType>) => void
  onEnableAgent: (agentId: string, enabled: boolean) => void
  onOpenAcpConfig: () => void
  onRefreshAgents: () => void
  onNewThread: (agentId: string) => void
}) {
  const { t } = useI18n()
  const [query, setQuery] = React.useState("")
  const enabledIds = new Set(state.settings.enabledAgentIds)
  const q = query.trim().toLowerCase()
  const registry = REGISTRY_AGENTS.filter(
    (agent) =>
      !q ||
      agent.name.toLowerCase().includes(q) ||
      agent.id.toLowerCase().includes(q) ||
      agent.description.toLowerCase().includes(q),
  )

  return (
    <>
      <Group title={t("settings.installedAgents")}>
        {state.agents.length === 0 ? (
          <Row
            title={t("settings.noAgentsEnabled")}
            description={t("settings.noAgentsDesc")}
          />
        ) : (
          state.agents.map((agent) => {
            const isDefault = state.settings.defaultAgentId === agent.id
            const command = [agent.command, ...agent.args].join(" ")
            return (
              <Row
                key={agent.id}
                title={
                  <>
                    {agent.name}
                    {isDefault && <Badge>{t("settings.default")}</Badge>}
                    {agent.source === "custom" && <Badge>acp.json</Badge>}
                  </>
                }
                description={
                  <>
                    {agent.description || command}
                    {agent.description && (
                      <span className="mt-0.5 block truncate font-mono text-[11px] opacity-80">{command}</span>
                    )}
                  </>
                }
                control={
                  <>
                    {!isDefault && (
                      <IconButton label={t("settings.setDefaultAgent", { name: agent.name })} onClick={() => onUpdateSettings({ defaultAgentId: agent.id })}>
                        <Star className="size-3.5" />
                      </IconButton>
                    )}
                    <IconButton label={t("settings.newThreadWithAgent", { name: agent.name })} onClick={() => onNewThread(agent.id)}>
                      <Sparkles className="size-3.5" />
                    </IconButton>
                    {agent.source === "custom" ? (
                      <IconButton label={t("settings.editInAcpJson")} onClick={onOpenAcpConfig}>
                        <FileJson className="size-3.5" />
                      </IconButton>
                    ) : (
                      <IconButton
                        label={t("settings.disableAgent", { name: agent.name })}
                        danger
                        onClick={() => onEnableAgent(agent.id, false)}
                      >
                        <Trash2 className="size-3.5" />
                      </IconButton>
                    )}
                  </>
                }
              />
            )
          })
        )}
      </Group>

      <Group title={t("settings.acpRegistry")}>
        <div className="relative mt-3">
          <Search className="pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2 text-muted-foreground" />
          <Input
            value={query}
            onChange={(event) => setQuery(event.target.value)}
            placeholder={t("settings.filterAgents")}
            aria-label={t("settings.filterAgentsAria")}
            className="h-8 pl-8 text-xs"
          />
        </div>
        {registry.length === 0 ? (
          <Row title={t("settings.noMatchingAgents")} description={t("settings.noMatchingAgentsDesc")} />
        ) : (
          registry.map((agent) => {
            const enabled = enabledIds.has(agent.id)
            return (
              <Row
                key={agent.id}
                title={
                  <>
                    {agent.name}
                    <span className="ml-1.5 font-mono text-[10.5px] font-normal text-muted-foreground">
                      {agent.id}
                    </span>
                  </>
                }
                description={agent.description}
                control={
                  <Switch
                    size="sm"
                    checked={enabled}
                    onCheckedChange={(checked) => onEnableAgent(agent.id, checked)}
                    aria-label={enabled ? t("settings.disableAgent", { name: agent.name }) : t("settings.enableAgent", { name: agent.name })}
                  />
                }
              />
            )
          })
        )}
      </Group>

      <Group title={t("settings.customAgents")}>
        {state.acpError && (
          <div className="pt-4">
            <Alert variant="destructive">
              <CircleAlert />
              <AlertTitle>{t("settings.acpProblem")}</AlertTitle>
              <AlertDescription>{state.acpError}</AlertDescription>
            </Alert>
          </div>
        )}
        <Row
          title="acp.json"
          description={
            <>
              {t("settings.acpJsonDesc")}
              <span className="mt-1 block truncate font-mono text-[11px] opacity-80">{state.acpConfigPath}</span>
            </>
          }
          control={
            <>
              <Button variant="outline" size="sm" className="h-7 px-2.5 text-xs" onClick={onRefreshAgents}>
                <RefreshCw className="size-3.5" />
                {t("settings.reload")}
              </Button>
              <Button variant="outline" size="sm" className="h-7 px-2.5 text-xs" onClick={onOpenAcpConfig}>
                <FileJson className="size-3.5" />
                {t("settings.open")}
              </Button>
            </>
          }
        />
      </Group>
    </>
  )
}

function PairingQr({ payload }: { payload: string }) {
  const { t } = useI18n()
  const svg = React.useMemo(
    () => renderSVG(payload, { ecc: "M", border: 2, pixelSize: 6, blackColor: "#000000", whiteColor: "#ffffff" }),
    [payload],
  )
  return (
    <div
      role="img"
      aria-label={t("settings.qrAria")}
      className="size-40 shrink-0 overflow-hidden rounded-md border border-border bg-white p-1 [&>svg]:size-full"
      dangerouslySetInnerHTML={{ __html: svg }}
    />
  )
}

function formatRemaining(seconds: number): string {
  return `${Math.floor(seconds / 60)}:${String(seconds % 60).padStart(2, "0")}`
}

function ServersTab({
  state,
  onUpdateSettings,
}: {
  state: AppState
  onUpdateSettings: (patch: Partial<SettingsType>) => void
}) {
  const { t } = useI18n()
  const [name, setName] = React.useState("")
  const [url, setUrl] = React.useState("")
  const [error, setError] = React.useState<string | undefined>()
  const [pairing, setPairing] = React.useState<PairingCode | null>(null)
  const [deadline, setDeadline] = React.useState(0)
  const [pairingStatus, setPairingStatus] = React.useState<PairingStatus | null>(null)
  const [devices, setDevices] = React.useState<PairedDevice[]>([])
  const [pairingError, setPairingError] = React.useState<string | undefined>()
  const [clock, setClock] = React.useState(() => Date.now())
  const servers = state.settings.servers
  const active = servers.find((server) => server.id === state.settings.activeServerId) ?? servers[0]

  React.useEffect(() => {
    const off = bridge.onMessage((message) => {
      if (message.type === "pairing/code") {
        if (message.error || !message.pairing) {
          setPairingError(message.error ?? t("settings.pairingError"))
          setPairing(null)
          return
        }
        setPairingError(undefined)
        setPairingStatus(null)
        setPairing(message.pairing)
        setDeadline(Date.now() + message.pairing.expiresInSeconds * 1000)
        setClock(Date.now())
      } else if (message.type === "pairing/status") {
        if (message.error) setPairingError(message.error)
        else if (message.status) {
          setPairingStatus(message.status)
          if (message.status.status === "paired") bridge.post({ type: "pairing/devices" })
        }
      } else if (message.type === "pairing/devices") {
        if (message.error) setPairingError(message.error)
        else setDevices(message.devices ?? [])
      }
    })
    bridge.post({ type: "pairing/devices" })
    return off
  }, [t])

  const pairingCode = pairing?.code
  const phase = pairingStatus?.status
  const polling = Boolean(pairingCode) && phase !== "paired" && phase !== "expired"

  React.useEffect(() => {
    if (!pairingCode || !polling) return
    const poll = () => bridge.post({ type: "pairing/status", code: pairingCode })
    poll()
    const timer = setInterval(poll, 2000)
    return () => clearInterval(timer)
  }, [pairingCode, polling])

  React.useEffect(() => {
    if (!polling) return
    const timer = setInterval(() => setClock(Date.now()), 1000)
    return () => clearInterval(timer)
  }, [polling])

  const remaining = pairing ? Math.max(0, Math.ceil((deadline - clock) / 1000)) : 0
  const expired = Boolean(pairing) && phase !== "paired" && (phase === "expired" || remaining === 0)

  function addServer() {
    const trimmedUrl = url.trim().replace(/\/+$/, "")
    if (!/^https?:\/\/[^\s/]+/i.test(trimmedUrl)) {
      setError(t("settings.serverUrlError"))
      return
    }
    if (servers.some((server) => server.url === trimmedUrl)) {
      setError(t("settings.serverDuplicate"))
      return
    }
    const server: ServerConfig = {
      id: `server-${Date.now().toString(36)}`,
      name: name.trim() || new URL(trimmedUrl).host,
      url: trimmedUrl,
    }
    onUpdateSettings({ servers: [...servers, server], activeServerId: server.id })
    setName("")
    setUrl("")
    setError(undefined)
  }

  function removeServer(id: string) {
    const next = servers.filter((server) => server.id !== id)
    const patch: Partial<SettingsType> = { servers: next }
    if (state.settings.activeServerId === id) patch.activeServerId = next[0]?.id ?? ""
    onUpdateSettings(patch)
  }

  return (
    <>
      <Group title={t("settings.relayServers")}>
        {servers.map((server) => {
          const selected = active?.id === server.id
          const isDefault = Boolean(server.isDefault || server.id === "tnt-cloud")
          return (
            <Row
              key={server.id}
              title={
                <>
                  {server.name}
                  {isDefault && <Badge>{t("settings.default")}</Badge>}
                </>
              }
              description={
                <>
                  <span className="block truncate font-mono text-[11px]">{server.url}</span>
                  <span className="mt-0.5 block">{t("settings.serverDesc")}</span>
                </>
              }
              control={
                <>
                  {selected ? (
                    <span className="inline-flex items-center gap-1 px-1 text-xs text-muted-foreground">
                      <Check className="size-3.5" />
                      {t("settings.active")}
                    </span>
                  ) : (
                    <Button
                      variant="outline"
                      size="sm"
                      className="h-7 px-2.5 text-xs"
                      onClick={() => onUpdateSettings({ activeServerId: server.id })}
                    >
                      {t("settings.use")}
                    </Button>
                  )}
                  {!isDefault && (
                    <IconButton label={t("settings.removeServer", { name: server.name })} danger onClick={() => removeServer(server.id)}>
                      <Trash2 className="size-3.5" />
                    </IconButton>
                  )}
                </>
              }
            />
          )
        })}
      </Group>

      <Group title={t("settings.connectPhone")}>
        <Row
          title={t("settings.pairTitle")}
          description={
            pairingError ? (
              <span className="text-destructive">{pairingError}</span>
            ) : active ? (
              <>
                {t("settings.pairScanDesc")}
                <span className="mt-0.5 block truncate font-mono text-[11px]">{active.url}</span>
              </>
            ) : (
              t("settings.pairAddServerFirst")
            )
          }
          control={
            <Button
              variant="secondary"
              size="sm"
              className="h-7 px-2.5 text-xs"
              disabled={!active}
              onClick={() => bridge.post({ type: "pairing/create" })}
            >
              <QrCode className="size-3.5" />
              {pairing ? t("settings.newCode") : t("settings.generateQr")}
            </Button>
          }
        />
        {pairing && (
          <div className="flex flex-col gap-4 border-b border-border/60 py-4 @min-[460px]:flex-row @min-[460px]:items-center">
            <PairingQr payload={pairing.qrPayload} />
            <div className="min-w-0 space-y-2">
              <div className="font-mono text-2xl leading-none tracking-[0.25em] text-foreground">
                {pairing.code}
              </div>
              {phase === "paired" ? (
                <span className="inline-flex items-center gap-1.5 text-xs text-foreground">
                  <CircleCheck className="size-4 text-emerald-600 dark:text-emerald-400" />
                  {t("settings.pairedWith", {
                    name:
                      pairingStatus?.device?.displayName ??
                      pairingStatus?.deviceId ??
                      t("settings.yourPhone"),
                  })}
                </span>
              ) : expired ? (
                <span className="inline-flex items-center gap-1.5 text-xs text-destructive">
                  <CircleAlert className="size-4" />
                  {t("settings.codeExpired")}
                </span>
              ) : (
                <span className="block text-xs text-muted-foreground">
                  {phase === "scanned" ? t("settings.scanned") : t("settings.scanWithApp")}{" "}
                  {t("settings.expiresIn", { time: formatRemaining(remaining) })}
                </span>
              )}
            </div>
          </div>
        )}
      </Group>

      <Group title={t("settings.pairedDevices")}>
        {devices.length === 0 ? (
          <Row title={t("settings.noPairedDevices")} description={t("settings.noPairedDevicesDesc")} />
        ) : (
          devices.map((device) => (
            <Row
              key={device.id}
              title={
                <>
                  {device.displayName}
                  <Badge>{device.platform}</Badge>
                </>
              }
              description={<span className="block truncate font-mono text-[11px]">{device.id}</span>}
              control={
                <IconButton
                  label={t("settings.removeServer", { name: device.displayName })}
                  danger
                  onClick={() => bridge.post({ type: "pairing/remove", deviceId: device.id })}
                >
                  <Trash2 className="size-3.5" />
                </IconButton>
              }
            />
          ))
        )}
      </Group>

      <Group title={t("settings.addServerGroup")}>
        <Row
          title={t("settings.name")}
          description={t("settings.serverNameDesc")}
          control={
            <Input
              id="server-name"
              value={name}
              onChange={(event) => setName(event.target.value)}
              placeholder={t("settings.serverNamePlaceholder")}
              className="h-8 w-full text-xs @min-[460px]:w-56"
            />
          }
        />
        <Row
          title={t("settings.url")}
          description={
            error ? (
              <span className="text-destructive">{error}</span>
            ) : (
              t("settings.serverUrlDesc")
            )
          }
          control={
            <Input
              id="server-url"
              value={url}
              onChange={(event) => {
                setUrl(event.target.value)
                setError(undefined)
              }}
              onKeyDown={(event) => {
                if (event.key === "Enter") addServer()
              }}
              placeholder="https://tnt.example.com:8443"
              className="h-8 w-full font-mono text-xs @min-[460px]:w-56"
            />
          }
        />
        <Row
          title={t("settings.addServer")}
          description={t("settings.addServerDesc")}
          control={
            <Button variant="secondary" size="sm" className="h-7 px-2.5 text-xs" onClick={addServer}>
              <Plus className="size-3.5" />
              {t("settings.addServer")}
            </Button>
          }
        />
      </Group>
    </>
  )
}

function CompletionTab({
  state,
  onCompletionUpdate,
}: {
  state: AppState
  onCompletionUpdate: (patch: CompletionPatch) => void
}) {
  const { t } = useI18n()
  const completion = state.settings.completion
  const status = state.completionStatus
  const [baseUrl, setBaseUrl] = React.useState(completion.baseUrl)
  const [model, setModel] = React.useState(completion.model)
  const [apiKey, setApiKey] = React.useState("")
  const [dirty, setDirty] = React.useState(false)

  React.useEffect(() => {
    setBaseUrl(completion.baseUrl)
    setModel(completion.model)
  }, [completion.baseUrl, completion.model])

  const providerOptions: { id: CompletionSettings["provider"]; label: string; description: string }[] = [
    {
      id: "copilot",
      label: "GitHub Copilot",
      description: t("settings.completion.copilotDesc"),
    },
    {
      id: "custom",
      label: t("settings.completion.custom"),
      description: t("settings.completion.customDesc"),
    },
    {
      id: "off",
      label: t("settings.completion.off"),
      description: t("settings.completion.offDesc"),
    },
  ]
  const provider = providerOptions.find((entry) => entry.id === completion.provider) ?? providerOptions[0]

  function saveCustom() {
    const patch: CompletionPatch = { baseUrl: baseUrl.trim(), model: model.trim() }
    if (apiKey.trim()) patch.apiKey = apiKey.trim()
    onCompletionUpdate(patch)
    setApiKey("")
    setDirty(false)
  }

  const statusLabel =
    status.state === "ready"
      ? t("settings.completion.ready")
      : status.state === "error"
        ? t("settings.completion.needsAttention")
        : status.state === "unavailable"
          ? t("settings.completion.unavailable")
          : t("settings.completion.disabled")

  return (
    <>
      <Group title={t("settings.inlineCompletion")}>
        <Row
          title={t("settings.completion.enabled")}
          description={t("settings.completion.enabledDesc")}
          control={
            <Switch
              checked={completion.enabled}
              onCheckedChange={(checked) => onCompletionUpdate({ enabled: checked })}
              aria-label={t("settings.completion.enableAria")}
            />
          }
        />
        <Row
          title={t("settings.completion.provider")}
          description={provider.description}
          control={
            <SelectControl
              ariaLabel={t("settings.completion.providerAria")}
              value={completion.provider}
              options={providerOptions.map((entry) => ({ value: entry.id, label: entry.label }))}
              onChange={(value) =>
                onCompletionUpdate({
                  provider: value as CompletionSettings["provider"],
                  enabled: value === "off" ? false : true,
                })
              }
            />
          }
        />
        {completion.provider === "copilot" && (
          <Row
            title={t("settings.completion.copilotSignIn")}
            description={t("settings.completion.copilotSignInDesc")}
            control={<span className="font-mono text-[11px] text-muted-foreground">vscode.lm</span>}
          />
        )}
      </Group>

      {completion.provider === "custom" && (
        <Group title={t("settings.completion.customModel")}>
          <Row
            title={t("settings.completion.baseUrl")}
            description={t("settings.completion.baseUrlDesc", { baseUrl: "{baseUrl}" })}
            control={
              <Input
                id="completion-base-url"
                value={baseUrl}
                onChange={(event) => {
                  setBaseUrl(event.target.value)
                  setDirty(true)
                }}
                placeholder="https://api.example.com/v1"
                className="h-8 w-full font-mono text-xs @min-[460px]:w-64"
              />
            }
          />
          <Row
            title={t("settings.completion.model")}
            description={t("settings.completion.modelDesc")}
            control={
              <Input
                id="completion-model"
                value={model}
                onChange={(event) => {
                  setModel(event.target.value)
                  setDirty(true)
                }}
                placeholder="codestral-latest"
                className="h-8 w-full font-mono text-xs @min-[460px]:w-64"
              />
            }
          />
          <Row
            title={t("settings.completion.apiKey")}
            description={t("settings.completion.apiKeyDesc")}
            control={
              <Input
                id="completion-key"
                type="password"
                value={apiKey}
                onChange={(event) => {
                  setApiKey(event.target.value)
                  setDirty(true)
                }}
                placeholder={completion.hasApiKey ? t("settings.completion.apiKeySaved") : "sk-…"}
                className="h-8 w-full font-mono text-xs @min-[460px]:w-64"
              />
            }
          />
          <Row
            title={t("settings.completion.save")}
            description={completion.hasApiKey ? t("settings.completion.keySaved") : t("settings.completion.noKey")}
            control={
              <Button
                variant="secondary"
                size="sm"
                className="h-7 px-2.5 text-xs"
                disabled={!dirty && !apiKey}
                onClick={saveCustom}
              >
                {t("settings.completion.saveCustom")}
              </Button>
            }
          />
        </Group>
      )}

      <Group title={t("settings.completion.statusGroup")}>
        <Row
          title={t("settings.completion.tabCompletion")}
          description={status.detail}
          control={
            <span className="inline-flex items-center gap-1.5 text-xs">
              {status.state === "ready" ? (
                <CircleCheck className="size-4 text-emerald-600 dark:text-emerald-400" />
              ) : status.state === "error" ? (
                <CircleAlert className="size-4 text-destructive" />
              ) : status.state === "unavailable" ? (
                <CircleQuestionMark className="size-4 text-amber-600 dark:text-amber-400" />
              ) : (
                <Wand2 className="size-4 text-muted-foreground" />
              )}
              {statusLabel}
            </span>
          }
        />
        <Row
          title={t("settings.completion.shortcuts")}
          description={
            <>
              {t("settings.completion.shortcutsBefore")}{" "}
              <kbd className="rounded border border-border bg-muted px-1 text-[10px]">Tab</kbd>{" "}
              {t("settings.completion.shortcutsMiddle")}{" "}
              <kbd className="rounded border border-border bg-muted px-1 text-[10px]">Esc</kbd>{" "}
              {t("settings.completion.shortcutsAfter")}
            </>
          }
        />
      </Group>
    </>
  )
}

function AppearanceTab({
  state,
  onUpdateSettings,
}: {
  state: AppState
  onUpdateSettings: (patch: Partial<SettingsType>) => void
}) {
  const { t } = useI18n()
  const themeOptions: { value: ThemeSetting; label: string }[] = [
    { value: "auto", label: t("settings.themeAuto") },
    { value: "light", label: t("settings.themeLight") },
    { value: "dark", label: t("settings.themeDark") },
  ]
  const languageOptions: { value: LanguageSetting; label: string }[] = [
    { value: "auto", label: t("settings.languageAuto") },
    { value: "en", label: t("settings.languageEn") },
    { value: "zh", label: t("settings.languageZh") },
  ]
  return (
    <>
      <Group title={t("settings.appearance")}>
        <Row
          title={t("settings.theme")}
          description={t("settings.themeDesc")}
          control={
            <SelectControl
              ariaLabel={t("settings.themeAria")}
              value={state.settings.theme}
              options={themeOptions}
              onChange={(value) => onUpdateSettings({ theme: value as ThemeSetting })}
            />
          }
        />
        <Row
          title={t("settings.language")}
          description={t("settings.languageDesc")}
          control={
            <SelectControl
              ariaLabel={t("settings.languageAria")}
              value={state.settings.language}
              options={languageOptions}
              onChange={(value) => onUpdateSettings({ language: value as LanguageSetting })}
            />
          }
        />
      </Group>

      <Group title={t("settings.about")}>
        <Row
          title={t("settings.extension")}
          control={<span className="font-mono text-xs text-muted-foreground">tnt-agent {state.version}</span>}
        />
        <Row
          title={t("settings.workspaceRow")}
          control={
            <span className="truncate font-mono text-xs text-muted-foreground">
              {state.workspace.root ?? t("common.noFolderOpen")}
            </span>
          }
        />
        <Row
          title={t("settings.agentConfig")}
          control={<span className="truncate font-mono text-xs text-muted-foreground">{state.acpConfigPath}</span>}
        />
      </Group>
    </>
  )
}

export function SettingsDialog({
  open,
  onOpenChange,
  state,
  initialTab,
  onUpdateSettings,
  onEnableAgent,
  onOpenAcpConfig,
  onRefreshAgents,
  onNewThread,
  onCompletionUpdate,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  state: AppState
  initialTab?: string
  onUpdateSettings: (patch: Partial<SettingsType>) => void
  onEnableAgent: (agentId: string, enabled: boolean) => void
  onOpenAcpConfig: () => void
  onRefreshAgents: () => void
  onNewThread: (agentId: string) => void
  onCompletionUpdate: (patch: CompletionPatch) => void
}) {
  const { t } = useI18n()
  const tabs = React.useMemo(() => TABS.map((entry) => ({ ...entry, label: t(entry.labelKey) })), [t])
  const [tab, setTab] = React.useState<TabId>(
    TABS.some((entry) => entry.id === initialTab) ? (initialTab as TabId) : "agents",
  )
  const [search, setSearch] = React.useState("")

  React.useEffect(() => {
    if (open && TABS.some((entry) => entry.id === initialTab)) setTab(initialTab as TabId)
  }, [open, initialTab])

  const visibleTabs = React.useMemo(() => {
    const q = search.trim().toLowerCase()
    if (!q) return tabs
    return tabs.filter(
      (entry) => entry.label.toLowerCase().includes(q) || entry.keywords.some((word) => word.includes(q)),
    )
  }, [search, tabs])

  React.useEffect(() => {
    if (visibleTabs.length > 0 && !visibleTabs.some((entry) => entry.id === tab)) {
      setTab(visibleTabs[0].id)
    }
  }, [visibleTabs, tab])

  const current = tabs.find((entry) => entry.id === tab) ?? tabs[0]

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="flex h-[min(680px,calc(100dvh-1.5rem))] w-[min(900px,calc(100dvw-0.75rem))] max-w-none flex-col gap-0 overflow-hidden rounded-lg p-0 sm:max-w-none">
        <DialogTitle className="sr-only">{t("settings.title")}</DialogTitle>
        <DialogDescription className="sr-only">{t("settings.description")}</DialogDescription>

        <div className="flex min-h-0 flex-1">
          <aside className="flex w-40 shrink-0 flex-col border-r border-border bg-muted/10 p-2 sm:w-48">
            <div className="relative mb-2">
              <Search className="pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2 text-muted-foreground" />
              <Input
                value={search}
                onChange={(event) => setSearch(event.target.value)}
                placeholder={t("settings.searchPlaceholder")}
                aria-label={t("settings.searchAria")}
                className="h-8 pl-8 text-xs"
              />
            </div>
            <nav
              role="tablist"
              aria-orientation="vertical"
              className="flex min-h-0 flex-1 flex-col gap-0.5 overflow-y-auto"
            >
              {visibleTabs.map((entry) => (
                <button
                  key={entry.id}
                  type="button"
                  role="tab"
                  aria-selected={tab === entry.id}
                  onClick={() => setTab(entry.id)}
                  className={cn(
                    "flex h-8 w-full shrink-0 items-center gap-2 rounded-md px-2 text-left text-[13px] outline-none",
                    tab === entry.id
                      ? "bg-muted text-foreground"
                      : "text-muted-foreground hover:bg-muted/60 hover:text-foreground",
                  )}
                >
                  <ChevronRight
                    className={cn("size-3.5 shrink-0", tab === entry.id ? "opacity-80" : "opacity-50")}
                  />
                  <span className="truncate">{entry.label}</span>
                </button>
              ))}
              {visibleTabs.length === 0 && (
                <p className="px-2 py-3 text-xs text-muted-foreground">{t("settings.noResults")}</p>
              )}
            </nav>
          </aside>

          <div className="@container flex min-w-0 flex-1 flex-col">
            <div className="flex h-11 shrink-0 items-center justify-end gap-2 border-b border-border pr-12 pl-5 @min-[280px]:justify-between sm:pl-6">
              <div className="hidden min-w-0 items-center gap-2 @min-[280px]:flex">
                <span className="shrink-0 rounded bg-muted px-1.5 py-0.5 text-[11px] font-medium text-foreground">
                  {t("settings.workspaceBadge")}
                </span>
                <span className="truncate text-[13px] text-muted-foreground">{state.workspace.name}</span>
              </div>
              <Button
                variant="outline"
                size="sm"
                className="h-7 shrink-0 px-2.5 text-xs text-muted-foreground"
                onClick={() => {
                  onOpenAcpConfig()
                  onOpenChange(false)
                }}
              >
                <FileJson className="size-3.5" />
                {t("settings.openAcpJson")}
              </Button>
            </div>

            <div className="min-h-0 flex-1 overflow-y-auto px-4 pb-10 sm:px-6">
              <div className="@container">
                <h2 className="mt-4 text-xl leading-7 font-normal tracking-tight">{current.label}</h2>
                {tab === "agents" && (
                  <AgentsTab
                    state={state}
                    onUpdateSettings={onUpdateSettings}
                    onEnableAgent={onEnableAgent}
                    onOpenAcpConfig={onOpenAcpConfig}
                    onRefreshAgents={onRefreshAgents}
                    onNewThread={onNewThread}
                  />
                )}
                {tab === "servers" && <ServersTab state={state} onUpdateSettings={onUpdateSettings} />}
                {tab === "completion" && (
                  <CompletionTab state={state} onCompletionUpdate={onCompletionUpdate} />
                )}
                {tab === "appearance" && <AppearanceTab state={state} onUpdateSettings={onUpdateSettings} />}
              </div>
            </div>
          </div>
        </div>
      </DialogContent>
    </Dialog>
  )
}

import * as React from "react"
import {
  Archive,
  ArchiveRestore,
  Check,
  ChevronDown,
  ChevronRight,
  CircleAlert,
  Ellipsis,
  FileJson,
  History,
  MessageSquarePlus,
  Plus,
  RotateCcw,
  Search,
  Settings2,
  ShieldAlert,
  X,
} from "lucide-react"
import { bridge } from "@/bridge"
import { AgentIcon } from "@/components/AgentIcon"
import { Chat } from "@/components/Chat"
import { Composer } from "@/components/Composer"
import { SettingsDialog } from "@/components/Settings"
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert"
import { Button } from "@/components/ui/button"
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuGroup,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu"
import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from "@/components/ui/tooltip"
import { I18nProvider, translate, useI18n, type MessageKey } from "@/i18n"
import { cn } from "@/lib/utils"
import type { AgentInfo, AppState, ContextAttachment, PermissionOption, ThreadState, ThreadSummary } from "@shared/protocol"

function permissionButtonVariant(option: PermissionOption): "default" | "secondary" | "outline" | "destructive" {
  if (option.kind === "allow_once") return "default"
  if (option.kind === "allow_always") return "secondary"
  if (option.kind === "reject_always") return "destructive"
  return "outline"
}

function PermissionCard({
  thread,
  onRespond,
}: {
  thread: ThreadState
  onRespond: (requestId: string, optionId?: string, cancelled?: boolean) => void
}) {
  const { t } = useI18n()
  const permission = thread.permission
  if (!permission) return null
  return (
    <div className="mx-auto w-full max-w-3xl shrink-0 px-3 pb-2">
      <Alert className="border-amber-500/30 bg-amber-500/5">
        <ShieldAlert className="text-amber-600 dark:text-amber-400" />
        <AlertTitle className="flex items-center justify-between gap-2">
          <span>{t("app.permissionRequired")}</span>
          <button
            type="button"
            aria-label={t("app.dismissPermission")}
            className="rounded-md p-0.5 text-muted-foreground hover:bg-muted hover:text-foreground"
            onClick={() => onRespond(permission.requestId, undefined, true)}
          >
            <X className="size-3.5" />
          </button>
        </AlertTitle>
        <AlertDescription>
          <div className="flex flex-col gap-2.5">
            <span className="text-foreground">{permission.title}</span>
            <div className="flex flex-wrap gap-1.5">
              {permission.options.map((option) => (
                <Button
                  key={option.optionId}
                  size="sm"
                  variant={permissionButtonVariant(option)}
                  className="h-7 px-2.5 text-xs"
                  onClick={() => onRespond(permission.requestId, option.optionId)}
                >
                  {option.name}
                </Button>
              ))}
              <Button
                size="sm"
                variant="ghost"
                className="h-7 px-2.5 text-xs text-muted-foreground"
                onClick={() => onRespond(permission.requestId, undefined, true)}
              >
                {t("common.cancel")}
              </Button>
            </div>
          </div>
        </AlertDescription>
      </Alert>
    </div>
  )
}


function AgentSelector({
  agents,
  current,
  busy,
  onSelect,
  onAddMore,
}: {
  agents: AgentInfo[]
  current?: AgentInfo
  busy: boolean
  onSelect: (agentId: string) => void
  onAddMore: () => void
}) {
  const { t } = useI18n()
  const registry = agents.filter((entry) => entry.source !== "custom")
  const external = agents.filter((entry) => entry.source === "custom")
  const renderItem = (entry: AgentInfo) => (
    <DropdownMenuItem key={entry.id} onClick={() => onSelect(entry.id)} className="py-1.5 text-[13px]">
      <AgentIcon agent={entry} className="size-4" />
      <span className="min-w-0 flex-1 truncate">{entry.name}</span>
      {entry.id === current?.id && <Check className="size-3.5 shrink-0" />}
    </DropdownMenuItem>
  )
  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        render={
          <button
            type="button"
            aria-label={t("agentMenu.select")}
            title={t("agentMenu.select")}
            className="-ml-1 mt-0.5 inline-flex max-w-full items-center gap-1 rounded-md px-1 text-[11px] leading-tight text-muted-foreground outline-none hover:bg-muted hover:text-foreground data-[popup-open]:bg-muted"
          >
            <AgentIcon agent={current} className="size-3.5" />
            <span className="truncate">{current?.name ?? t("agentMenu.select")}</span>
            {busy && <span className="text-muted-foreground/70">· {t("app.working")}</span>}
            <ChevronDown className="size-3 shrink-0 opacity-70" />
          </button>
        }
      />
      <DropdownMenuContent align="start" sideOffset={4} className="w-64 p-1">
        {registry.length > 0 && (
          <DropdownMenuGroup>
            <DropdownMenuLabel className="px-2 py-1 text-[11px] font-medium text-muted-foreground">
              {t("agentMenu.groupRegistry")}
            </DropdownMenuLabel>
            {registry.map(renderItem)}
          </DropdownMenuGroup>
        )}
        {external.length > 0 && (
          <>
            {registry.length > 0 && <DropdownMenuSeparator />}
            <DropdownMenuGroup>
              <DropdownMenuLabel className="px-2 py-1 text-[11px] font-medium text-muted-foreground">
                {t("agentMenu.groupExternal")}
              </DropdownMenuLabel>
              {external.map(renderItem)}
            </DropdownMenuGroup>
          </>
        )}
        {agents.length === 0 && (
          <div className="px-2 py-2 text-xs text-muted-foreground">{t("agentMenu.none")}</div>
        )}
        <DropdownMenuSeparator />
        <DropdownMenuItem onClick={onAddMore} className="py-1.5 text-[13px]">
          <Plus className="size-3.5" />
          {t("agentMenu.addMore")}
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  )
}

function SessionHistoryMenu({
  threads,
  activeThreadId,
  agents,
}: {
  threads: ThreadSummary[]
  activeThreadId: string
  agents: AgentInfo[]
}) {
  const { t } = useI18n()
  const [open, setOpen] = React.useState(false)
  const [query, setQuery] = React.useState("")
  const [archivedOpen, setArchivedOpen] = React.useState(false)
  const rootRef = React.useRef<HTMLDivElement>(null)

  React.useEffect(() => {
    if (!open) return
    const handlePointer = (event: PointerEvent) => {
      if (!rootRef.current?.contains(event.target as Node)) setOpen(false)
    }
    const handleKey = (event: KeyboardEvent) => {
      if (event.key === "Escape") setOpen(false)
    }
    document.addEventListener("pointerdown", handlePointer)
    document.addEventListener("keydown", handleKey)
    return () => {
      document.removeEventListener("pointerdown", handlePointer)
      document.removeEventListener("keydown", handleKey)
    }
  }, [open])

  React.useEffect(() => {
    if (open) return
    setQuery("")
    setArchivedOpen(false)
  }, [open])

  const agentById = new Map(agents.map((entry) => [entry.id, entry]))
  const q = query.trim().toLowerCase()
  const filtered = threads
    .filter((entry) => {
      if (!q) return true
      const agent = agentById.get(entry.agentId)
      return (
        entry.title.toLowerCase().includes(q) ||
        entry.agentId.toLowerCase().includes(q) ||
        (agent?.name.toLowerCase().includes(q) ?? false)
      )
    })
    .sort((a, b) => b.updatedAt - a.updatedAt)
  const activeList = filtered.filter((entry) => !entry.archived)
  const archivedList = filtered.filter((entry) => entry.archived)
  const totalArchived = threads.filter((entry) => entry.archived).length

  function selectThread(threadId: string) {
    bridge.post({ type: "thread/select", threadId })
    setOpen(false)
  }

  function toggleArchive(entry: ThreadSummary) {
    bridge.post({ type: "thread/archive", threadId: entry.id, archived: !entry.archived })
  }

  const renderRow = (entry: ThreadSummary) => {
    const agent = agentById.get(entry.agentId)
    const active = entry.id === activeThreadId
    const label = entry.title || t("app.newThread")
    const archiveLabel = entry.archived
      ? t("history.restoreAria", { title: label })
      : t("history.archiveAria", { title: label })
    return (
      <div key={entry.id} className={cn("flex items-center gap-0.5 rounded-md", active && "bg-muted/70")}>
        <button
          type="button"
          onClick={() => selectThread(entry.id)}
          className="flex min-w-0 flex-1 items-center gap-2 rounded-md px-2 py-1.5 text-left text-[13px] text-foreground outline-none hover:bg-muted/60"
        >
          <AgentIcon agent={agent} className="size-3.5 shrink-0" />
          <span className="min-w-0 flex-1 truncate">{label}</span>
          {active && <Check className="size-3.5 shrink-0 text-muted-foreground" />}
        </button>
        <button
          type="button"
          aria-label={archiveLabel}
          title={archiveLabel}
          onClick={(event) => {
            event.stopPropagation()
            toggleArchive(entry)
          }}
          className="flex size-6 shrink-0 items-center justify-center rounded-md text-muted-foreground outline-none hover:bg-muted hover:text-foreground"
        >
          {entry.archived ? <ArchiveRestore className="size-3.5" /> : <Archive className="size-3.5" />}
        </button>
      </div>
    )
  }

  return (
    <div ref={rootRef} className="relative shrink-0">
      <Button
        variant="ghost"
        size="icon-sm"
        aria-label={t("history.button")}
        title={t("history.button")}
        aria-expanded={open}
        onClick={() => setOpen((value) => !value)}
        className={cn(open && "bg-muted")}
      >
        <History className="size-4" />
      </Button>
      {open && (
        <div
          role="dialog"
          aria-label={t("history.button")}
          className="absolute top-full left-0 z-50 mt-1 w-80 overflow-hidden rounded-md border border-border bg-popover text-popover-foreground shadow-md"
        >
          <div className="border-b border-border p-2">
            <div className="relative">
              <Search className="pointer-events-none absolute top-1/2 left-2 size-3.5 -translate-y-1/2 text-muted-foreground" />
              <input
                autoFocus
                value={query}
                onChange={(event) => setQuery(event.target.value)}
                placeholder={t("history.searchPlaceholder")}
                aria-label={t("history.searchPlaceholder")}
                className="h-7 w-full rounded-md border border-border bg-background pr-2 pl-7 text-xs text-foreground outline-none placeholder:text-muted-foreground"
              />
            </div>
          </div>
          <div className="max-h-80 overflow-y-auto p-1">
            <div className="px-2 py-1 text-[11px] font-medium text-muted-foreground">{t("history.older")}</div>
            {activeList.length === 0 ? (
              <p className="px-2 py-2 text-xs text-muted-foreground">
                {threads.length === 0 ? t("history.noSessions") : t("history.noMatch")}
              </p>
            ) : (
              activeList.map(renderRow)
            )}
            <div className="mx-1 my-1 h-px bg-border" />
            <button
              type="button"
              aria-expanded={archivedOpen}
              onClick={() => setArchivedOpen((value) => !value)}
              className="flex w-full items-center gap-1.5 rounded-md px-2 py-1.5 text-left text-[11px] font-medium text-muted-foreground hover:bg-muted hover:text-foreground"
            >
              <ChevronRight
                className={cn("size-3 shrink-0 transition-transform", archivedOpen && "rotate-90")}
              />
              {t("history.archived")}
              {totalArchived > 0 && <span className="ml-auto tabular-nums opacity-70">{totalArchived}</span>}
            </button>
            {archivedOpen &&
              (archivedList.length === 0 ? (
                <p className="px-2 py-2 text-xs text-muted-foreground">
                  {totalArchived === 0 ? t("history.noArchived") : t("history.noMatch")}
                </p>
              ) : (
                archivedList.map(renderRow)
              ))}
          </div>
        </div>
      )}
    </div>
  )
}

export default function App() {
  const [appState, setAppState] = React.useState<AppState | null>(null)
  const [threads, setThreads] = React.useState<ThreadSummary[]>([])
  const [thread, setThread] = React.useState<ThreadState | null>(null)
  const [input, setInput] = React.useState("")
  const [contexts, setContexts] = React.useState<ContextAttachment[]>([])
  const [settingsOpen, setSettingsOpen] = React.useState(false)
  const [settingsTab, setSettingsTab] = React.useState<string | undefined>(undefined)
  const [fileResults, setFileResults] = React.useState<{ query: string; files: string[] }>({ query: "", files: [] })
  const [focusKey, setFocusKey] = React.useState(0)

  React.useEffect(() => {
    const off = bridge.onMessage((message) => {
      switch (message.type) {
        case "state":
          setAppState(message.state)
          setThreads(message.state.threads ?? [])
          break
        case "thread":
          setThread(message.thread)
          break
        case "threads":
          setThreads(message.threads)
          break
        case "open-settings":
          setSettingsTab(undefined)
          setSettingsOpen(true)
          break
        case "files":
          setFileResults({ query: message.query, files: message.files })
          break
        case "editor/selection":
          setContexts((current) => [...current.filter((item) => item.id !== message.attachment.id), message.attachment])
          setFocusKey((key) => key + 1)
          break
        case "chat/focus":
          setFocusKey((key) => key + 1)
          break
        case "theme":
          break
      }
    })
    bridge.post({ type: "ready" })
    return off
  }, [])

  const resolvedTheme = appState?.resolvedTheme ?? "dark"
  const locale =
    appState?.resolvedLocale ??
    (typeof navigator !== "undefined" && navigator.language.toLowerCase().startsWith("zh") ? "zh" : "en")
  const t = React.useMemo(
    () => (key: MessageKey, params?: Record<string, string | number>) => translate(locale, key, params),
    [locale],
  )
  React.useEffect(() => {
    document.documentElement.classList.toggle("dark", resolvedTheme === "dark")
    document.documentElement.style.colorScheme = resolvedTheme
  }, [resolvedTheme])

  const agent = React.useMemo(
    () => (thread ? appState?.agents.find((entry) => entry.id === thread.agentId) : undefined),
    [appState, thread],
  )

  if (!appState || !thread) {
    return (
      <I18nProvider locale={locale}>
        <div className="flex h-screen w-full items-center justify-center bg-background text-xs text-muted-foreground">
          {t("common.loading")}
        </div>
      </I18nProvider>
    )
  }

  const busy = thread.status === "running" || thread.status === "starting"

  function handleSend(text: string, sentContexts: ContextAttachment[]) {
    bridge.post({ type: "chat/send", text, contexts: sentContexts })
    setContexts([])
  }

  function handleOpenSettings(tab?: string) {
    setSettingsTab(tab)
    setSettingsOpen(true)
  }

  return (
    <I18nProvider locale={locale}>
      <TooltipProvider delay={400}>
      <div className="flex h-screen w-full min-w-0 flex-col overflow-hidden bg-background text-foreground antialiased">
        <header className="flex h-11 shrink-0 items-center gap-1 border-b border-border px-2">
          <Tooltip>
            <TooltipTrigger
              render={
                <Button
                  variant="ghost"
                  size="icon-sm"
                  aria-label={t("app.newThread")}
                  onClick={() => bridge.post({ type: "chat/new" })}
                />
              }
            >
              <Plus className="size-4" />
            </TooltipTrigger>
            <TooltipContent side="bottom">{t("app.newThread")}</TooltipContent>
          </Tooltip>

          <SessionHistoryMenu threads={threads} activeThreadId={thread.id} agents={appState.agents} />

          <div className="min-w-0 flex-1 px-1.5">
            <div className="truncate text-[13px] leading-tight font-medium">{thread.title}</div>
            <AgentSelector
              agents={appState.agents}
              current={agent}
              busy={busy}
              onSelect={(agentId) => bridge.post({ type: "thread/setAgent", agentId })}
              onAddMore={() => handleOpenSettings("agents")}
            />
          </div>

          <Tooltip>
            <TooltipTrigger
              render={
                <Button
                  variant="ghost"
                  size="icon-sm"
                  aria-label={t("common.settings")}
                  onClick={() => handleOpenSettings()}
                />
              }
            >
              <Settings2 className="size-4" />
            </TooltipTrigger>
            <TooltipContent side="bottom">{t("common.settings")}</TooltipContent>
          </Tooltip>

          <DropdownMenu>
            <DropdownMenuTrigger
              render={<Button variant="ghost" size="icon-sm" aria-label={t("app.moreActions")} />}
            >
              <Ellipsis className="size-4" />
            </DropdownMenuTrigger>
            <DropdownMenuContent align="end" className="w-48">
              <DropdownMenuItem onClick={() => bridge.post({ type: "chat/new" })}>
                <MessageSquarePlus className="size-4" />
                {t("app.newThreadMenu")}
              </DropdownMenuItem>
              <DropdownMenuItem
                disabled={busy || thread.messages.length === 0}
                onClick={() => bridge.post({ type: "thread/retry" })}
              >
                <RotateCcw className="size-4" />
                {t("app.retryLast")}
              </DropdownMenuItem>
              <DropdownMenuSeparator />
              <DropdownMenuItem onClick={() => handleOpenSettings()}>
                <Settings2 className="size-4" />
                {t("common.settings")}
              </DropdownMenuItem>
              <DropdownMenuItem onClick={() => bridge.post({ type: "agents/openAcpConfig" })}>
                <FileJson className="size-4" />
                {t("common.openAcpJson")}
              </DropdownMenuItem>
            </DropdownMenuContent>
          </DropdownMenu>
        </header>

        <Chat
          thread={thread}
          agent={agent}
          onOpenFile={(path, line) => bridge.post({ type: "ui/openFile", path, line })}
          onRetry={() => bridge.post({ type: "thread/retry" })}
          onSuggestion={(text) => {
            setInput(text)
            setFocusKey((key) => key + 1)
          }}
        />

        <PermissionCard
          thread={thread}
          onRespond={(requestId, optionId, cancelled) =>
            bridge.post({ type: "permission/respond", requestId, optionId, cancelled })
          }
        />

        {thread.error && (
          <div className="mx-auto w-full max-w-3xl shrink-0 px-3 pb-2">
            <Alert variant="destructive">
              <CircleAlert />
              <AlertTitle>{t("app.somethingWrong")}</AlertTitle>
              <AlertDescription>
                <span className="break-words">{thread.error}</span>
                <div className="mt-1.5 flex gap-1.5">
                  <Button
                    size="sm"
                    variant="outline"
                    className="h-7 px-2.5 text-xs"
                    onClick={() => bridge.post({ type: "thread/retry" })}
                  >
                    <RotateCcw className="size-3" />
                    {t("common.retry")}
                  </Button>
                  <Button
                    size="sm"
                    variant="ghost"
                    className="h-7 px-2.5 text-xs"
                    onClick={() => handleOpenSettings("completion")}
                  >
                    {t("common.settings")}
                  </Button>
                </div>
              </AlertDescription>
            </Alert>
          </div>
        )}

        <Composer
          thread={thread}
          agent={agent}
          input={input}
          onInputChange={setInput}
          contexts={contexts}
          onRemoveContext={(id) => setContexts((current) => current.filter((item) => item.id !== id))}
          onAddContext={(context) => setContexts((current) => [...current, context])}
          onSend={handleSend}
          onStop={() => bridge.post({ type: "chat/cancel" })}
          onConfigSet={(configId, value) => bridge.post({ type: "config/set", configId, value })}
          onOpenSettings={() => handleOpenSettings()}
          onOpenAcpConfig={() => bridge.post({ type: "agents/openAcpConfig" })}
          fileResults={fileResults}
          focusKey={focusKey}
        />

        <SettingsDialog
          open={settingsOpen}
          onOpenChange={setSettingsOpen}
          state={appState}
          initialTab={settingsTab}
          onUpdateSettings={(patch) => bridge.post({ type: "settings/update", patch })}
          onEnableAgent={(agentId, enabled) => bridge.post({ type: "agents/enable", agentId, enabled })}
          onOpenAcpConfig={() => bridge.post({ type: "agents/openAcpConfig" })}
          onRefreshAgents={() => bridge.post({ type: "agents/refresh" })}
          onNewThread={(agentId) => {
            bridge.post({ type: "chat/new", agentId })
            setSettingsOpen(false)
          }}
          onCompletionUpdate={(patch) => bridge.post({ type: "completion/update", patch })}
        />
      </div>
      </TooltipProvider>
    </I18nProvider>
  )
}

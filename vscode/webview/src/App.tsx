import * as React from "react"
import {
  CircleAlert,
  Ellipsis,
  FileJson,
  MessageSquarePlus,
  Plus,
  RotateCcw,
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
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu"
import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from "@/components/ui/tooltip"
import type { AppState, ContextAttachment, PermissionOption, ThreadState } from "@shared/protocol"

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
  const permission = thread.permission
  if (!permission) return null
  return (
    <div className="mx-auto w-full max-w-3xl shrink-0 px-3 pb-2">
      <Alert className="border-amber-500/30 bg-amber-500/5">
        <ShieldAlert className="text-amber-600 dark:text-amber-400" />
        <AlertTitle className="flex items-center justify-between gap-2">
          <span>Permission required</span>
          <button
            type="button"
            aria-label="Dismiss permission request"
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
                Cancel
              </Button>
            </div>
          </div>
        </AlertDescription>
      </Alert>
    </div>
  )
}

export default function App() {
  const [appState, setAppState] = React.useState<AppState | null>(null)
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
          break
        case "thread":
          setThread(message.thread)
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
      <div className="flex h-screen w-full items-center justify-center bg-background text-xs text-muted-foreground">
        Loading TNT Agent…
      </div>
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
    <TooltipProvider delay={400}>
      <div className="flex h-screen w-full min-w-0 flex-col overflow-hidden bg-background text-foreground antialiased">
        <header className="flex h-11 shrink-0 items-center gap-1 border-b border-border px-2">
          <Tooltip>
            <TooltipTrigger
              render={
                <Button variant="ghost" size="icon-sm" aria-label="New Agent Thread" onClick={() => bridge.post({ type: "chat/new" })} />
              }
            >
              <Plus className="size-4" />
            </TooltipTrigger>
            <TooltipContent side="bottom">New Agent Thread</TooltipContent>
          </Tooltip>

          <div className="min-w-0 flex-1 px-1.5">
            <div className="truncate text-[13px] leading-tight font-medium">{thread.title}</div>
            {agent && (
              <div className="mt-0.5 flex items-center gap-1 text-[11px] leading-tight text-muted-foreground">
                <AgentIcon agent={agent} className="size-3.5" />
                <span className="truncate">{agent.name}</span>
                {busy && <span className="text-muted-foreground/70">· working…</span>}
              </div>
            )}
          </div>

          <Tooltip>
            <TooltipTrigger
              render={
                <Button variant="ghost" size="icon-sm" aria-label="Settings" onClick={() => handleOpenSettings()} />
              }
            >
              <Settings2 className="size-4" />
            </TooltipTrigger>
            <TooltipContent side="bottom">Settings</TooltipContent>
          </Tooltip>

          <DropdownMenu>
            <DropdownMenuTrigger render={<Button variant="ghost" size="icon-sm" aria-label="More actions" />}>
              <Ellipsis className="size-4" />
            </DropdownMenuTrigger>
            <DropdownMenuContent align="end" className="w-48">
              <DropdownMenuItem onClick={() => bridge.post({ type: "chat/new" })}>
                <MessageSquarePlus className="size-4" />
                New thread
              </DropdownMenuItem>
              <DropdownMenuItem
                disabled={busy || thread.messages.length === 0}
                onClick={() => bridge.post({ type: "thread/retry" })}
              >
                <RotateCcw className="size-4" />
                Retry last message
              </DropdownMenuItem>
              <DropdownMenuSeparator />
              <DropdownMenuItem onClick={() => handleOpenSettings()}>
                <Settings2 className="size-4" />
                Settings
              </DropdownMenuItem>
              <DropdownMenuItem onClick={() => bridge.post({ type: "agents/openAcpConfig" })}>
                <FileJson className="size-4" />
                Open acp.json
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
              <AlertTitle>Something went wrong</AlertTitle>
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
                    Retry
                  </Button>
                  <Button
                    size="sm"
                    variant="ghost"
                    className="h-7 px-2.5 text-xs"
                    onClick={() => handleOpenSettings("completion")}
                  >
                    Settings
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
  )
}

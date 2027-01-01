import * as React from "react"
import {
  ArrowUp,
  ChevronDown,
  Cpu,
  FileJson,
  FileText,
  Layers,
  Lightbulb,
  LoaderCircle,
  Plus,
  Settings2,
  Slash,
  Square,
  X,
  ImagePlus,
} from "lucide-react"
import { ContextIcon } from "@/components/AgentIcon"
import {
  Attachment,
  AttachmentAction,
  AttachmentActions,
  AttachmentContent,
  AttachmentTitle,
} from "@/components/ui/attachment"
import { Button } from "@/components/ui/button"
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuGroup,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu"
import { cn } from "@/lib/utils"
import type {
  AgentInfo,
  ConfigOption,
  ContextAttachment,
  ContextUsage,
  SlashCommand,
  ThreadState,
} from "@shared/protocol"
import { bridge } from "@/bridge"
import { useI18n } from "@/i18n"

function formatTokens(value: number): string {
  if (value >= 1_000_000) return `${(value / 1_000_000).toFixed(value % 1_000_000 === 0 ? 0 : 1)}M`
  if (value >= 1000) return `${(value / 1000).toFixed(value < 10_000 ? 1 : 0).replace(/\.0$/, "")}k`
  return String(value)
}

function categoryOf(option: ConfigOption): "model" | "thinking" | "mode" | "other" {
  const category = (option.category ?? "").toLowerCase()
  const id = option.id.toLowerCase()
  if (category === "model") return "model"
  if (category === "mode") return "mode"
  if (
    category === "thought_level" ||
    category === "thoughtlevel" ||
    id.includes("thought") ||
    id.includes("reasoning") ||
    id.includes("effort")
  ) {
    return "thinking"
  }
  return "other"
}

function ConfigMenu({
  option,
  onSelect,
  className,
}: {
  option: ConfigOption
  onSelect: (configId: string, value: string | boolean) => void
  className?: string
}) {
  const { t } = useI18n()
  const category = categoryOf(option)
  const current = option.options.find((choice) => choice.value === option.currentValue)
  const currentLabel = current?.name ?? String(option.currentValue ?? "")
  const Icon =
    category === "thinking" ? Lightbulb : category === "mode" ? Layers : category === "model" ? Cpu : Settings2
  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        render={
          <Button
            type="button"
            variant="ghost"
            size="sm"
            aria-label={`${option.name}: ${currentLabel}`}
            title={`${option.name}: ${currentLabel}`}
            className={cn(
              "h-7 rounded-md px-1.5 text-xs font-normal whitespace-nowrap text-muted-foreground hover:bg-muted hover:text-foreground data-[popup-open]:bg-muted",
              category === "model" ? "min-w-0 shrink gap-1" : "shrink-0 gap-1",
              className,
            )}
          />
        }
      >
        {category === "mode" ? (
          <Icon className="size-4! shrink-0" strokeWidth={1.75} />
        ) : category === "thinking" ? (
          <>
            <Icon className="size-3.5! shrink-0" strokeWidth={1.75} />
            <span className="hidden truncate @min-[560px]:inline">{t("composer.thinking", { label: currentLabel.toLowerCase() })}</span>
            <span className="hidden truncate @min-[400px]:inline @min-[560px]:hidden">{currentLabel}</span>
            <ChevronDown className="hidden size-3! shrink-0 opacity-60 @min-[400px]:block" />
          </>
        ) : category === "model" ? (
          <>
            <Icon className="size-3.5! shrink-0" strokeWidth={1.75} />
            <span className="hidden min-w-0 truncate @min-[400px]:inline">{currentLabel}</span>
            <ChevronDown className="size-3! shrink-0 opacity-60" />
          </>
        ) : (
          <>
            <Icon className="size-3.5! shrink-0" strokeWidth={1.75} />
            <span className="hidden max-w-24 truncate @min-[420px]:inline">{currentLabel}</span>
          </>
        )}
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" side="top" sideOffset={6} className="w-auto min-w-32 p-1">
        <DropdownMenuRadioGroup
          value={String(option.currentValue ?? "")}
          onValueChange={(value) => {
            if (typeof value === "string") onSelect(option.id, value)
          }}
        >
          {option.options.map((choice) => (
            <DropdownMenuRadioItem
              key={choice.value}
              value={choice.value}
              closeOnClick
              className="min-h-7 py-1 pr-7 pl-2 text-[13px]"
            >
              {choice.name}
            </DropdownMenuRadioItem>
          ))}
        </DropdownMenuRadioGroup>
      </DropdownMenuContent>
    </DropdownMenu>
  )
}

function ContextUsageMenu({ usage, modelLabel }: { usage: ContextUsage; modelLabel?: string }) {
  const { locale, t } = useI18n()
  const percent = usage.size > 0 ? Math.min(100, Math.round((usage.used / usage.size) * 100)) : 0
  const radius = 6
  const circumference = 2 * Math.PI * radius
  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        render={
          <Button
            type="button"
            variant="ghost"
            size="icon-xs"
            aria-label={t("composer.contextUsageAria", { percent })}
            title={t("composer.contextUsageAria", { percent })}
            className="size-7 rounded-md text-muted-foreground hover:bg-muted hover:text-foreground data-[popup-open]:bg-muted"
          />
        }
      >
        <svg viewBox="0 0 16 16" className="size-4 -rotate-90" aria-hidden="true">
          <circle cx="8" cy="8" r={radius} fill="none" stroke="currentColor" strokeOpacity="0.25" strokeWidth="1.5" />
          <circle
            cx="8"
            cy="8"
            r={radius}
            fill="none"
            stroke="currentColor"
            strokeWidth="1.5"
            strokeLinecap="round"
            strokeDasharray={`${(percent / 100) * circumference} ${circumference}`}
          />
        </svg>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" side="top" sideOffset={8} className="w-64 p-0">
        <div className="flex flex-col gap-2.5 p-3">
          <div className="flex items-center justify-between text-xs">
            <span className="font-medium">{t("composer.contextUsage")}</span>
            <span className="text-muted-foreground tabular-nums">{percent}%</span>
          </div>
          <div className="h-1.5 w-full overflow-hidden rounded-full bg-muted">
            <div className="h-full rounded-full bg-foreground/70" style={{ width: `${percent}%` }} />
          </div>
          <div className="flex items-center justify-between text-[11px] text-muted-foreground tabular-nums">
            <span>{t("composer.contextUsed", { used: formatTokens(usage.used) })}</span>
            <span>{t("composer.contextLeft", { left: formatTokens(Math.max(0, usage.size - usage.used)) })}</span>
          </div>
          <div className="border-t border-border/60 pt-2 text-[11px] leading-relaxed text-muted-foreground">
            {t("composer.contextSummary", {
              used: usage.used.toLocaleString(locale === "zh" ? "zh-CN" : "en-US"),
              size: usage.size.toLocaleString(locale === "zh" ? "zh-CN" : "en-US"),
            })}
            {modelLabel ? (
              <>
                {" · "}
                <span className="text-foreground/80">{modelLabel}</span>
              </>
            ) : null}
          </div>
        </div>
      </DropdownMenuContent>
    </DropdownMenu>
  )
}

function readFileAsDataUrl(file: File, errorMessage: string): Promise<string> {
  return new Promise((resolve, reject) => {
    const reader = new FileReader()
    reader.onload = () => resolve(String(reader.result ?? ""))
    reader.onerror = () => reject(reader.error ?? new Error(errorMessage))
    reader.readAsDataURL(file)
  })
}

export function Composer({
  thread,
  agent,
  input,
  onInputChange,
  contexts,
  onRemoveContext,
  onAddContext,
  onSend,
  onStop,
  onConfigSet,
  onOpenSettings,
  onOpenAcpConfig,
  fileResults,
  focusKey,
}: {
  thread: ThreadState
  agent?: AgentInfo
  input: string
  onInputChange: (value: string) => void
  contexts: ContextAttachment[]
  onRemoveContext: (id: string) => void
  onAddContext: (context: ContextAttachment) => void
  onSend: (text: string, contexts: ContextAttachment[]) => void
  onStop: () => void
  onConfigSet: (configId: string, value: string | boolean) => void
  onOpenSettings: () => void
  onOpenAcpConfig: () => void
  fileResults: { query: string; files: string[] }
  focusKey: number
}) {
  const { t } = useI18n()
  const textareaRef = React.useRef<HTMLTextAreaElement>(null)
  const fileInputRef = React.useRef<HTMLInputElement>(null)
  const [mention, setMention] = React.useState<{ start: number; query: string } | null>(null)
  const [command, setCommand] = React.useState<{ query: string } | null>(null)
  const [pickerOpen, setPickerOpen] = React.useState(false)
  const [pickerQuery, setPickerQuery] = React.useState("")
  const [selectedIndex, setSelectedIndex] = React.useState(0)

  const busy = thread.status === "running" || thread.status === "starting"
  const configOptions = thread.configOptions ?? []
  const modelOptions = configOptions.filter((option) => categoryOf(option) === "model")
  const leftOptions = configOptions.filter((option) => categoryOf(option) !== "model")

  const trimmedQuery = (mention?.query ?? pickerQuery).trim().toLowerCase()
  const fileItems = fileResults.files.filter((path) => path.toLowerCase().includes(trimmedQuery))
  const commandItems = React.useMemo(() => {
    const list = thread.commands ?? []
    const query = (command?.query ?? "").toLowerCase()
    return query ? list.filter((item) => item.name.toLowerCase().includes(query)) : list
  }, [thread.commands, command?.query])

  const popupKind: "files" | "commands" | null = command
    ? "commands"
    : mention || pickerOpen
      ? "files"
      : null
  const itemsCount = popupKind === "commands" ? commandItems.length : popupKind === "files" ? fileItems.length : 0
  const popupOpen = popupKind !== null && (itemsCount > 0 || pickerOpen)

  React.useEffect(() => {
    setSelectedIndex(0)
  }, [popupKind, mention?.query, command?.query, pickerQuery])

  React.useEffect(() => {
    if (!mention) return
    const handle = setTimeout(() => bridge.post({ type: "files/search", query: mention.query }), 80)
    return () => clearTimeout(handle)
  }, [mention?.query, mention])

  React.useEffect(() => {
    if (focusKey === 0) return
    const textarea = textareaRef.current
    if (!textarea) return
    textarea.focus()
    const end = textarea.value.length
    textarea.setSelectionRange(end, end)
  }, [focusKey])

  React.useEffect(() => {
    if (!pickerOpen) return
    const handle = setTimeout(() => bridge.post({ type: "files/search", query: pickerQuery }), 80)
    return () => clearTimeout(handle)
  }, [pickerOpen, pickerQuery])

  const resize = React.useCallback(() => {
    const textarea = textareaRef.current
    if (!textarea) return
    textarea.style.height = "auto"
    textarea.style.height = `${Math.min(textarea.scrollHeight, 220)}px`
  }, [])
  React.useEffect(() => {
    resize()
  }, [input, resize])

  function closePopups() {
    setMention(null)
    setCommand(null)
    setPickerOpen(false)
    setPickerQuery("")
  }

  function focusAt(position: number) {
    requestAnimationFrame(() => {
      const textarea = textareaRef.current
      if (!textarea) return
      textarea.focus()
      const next = Math.max(0, Math.min(position, textarea.value.length))
      textarea.setSelectionRange(next, next)
    })
  }

  function updateMentionFromInput(textarea: HTMLTextAreaElement, value: string) {
    const caret = textarea.selectionStart ?? value.length
    const before = value.slice(0, caret)
    const commandMatch = /^\/([\w:-]*)$/.exec(value.trimStart())
    if (commandMatch) {
      setCommand({ query: commandMatch[1] })
      setMention(null)
      setPickerOpen(false)
      return
    }
    const mentionMatch = /(^|\s)@([\w./@-]*)$/.exec(before)
    if (mentionMatch) {
      const start = mentionMatch.index + mentionMatch[1].length
      setMention({ start, query: mentionMatch[2] })
      setCommand(null)
      setPickerOpen(false)
      return
    }
    setCommand(null)
    setMention(null)
  }

  function applyFile(path: string) {
    const token = `@${path}`
    const context: ContextAttachment = {
      id: `file:${path}`,
      kind: "file",
      path,
      name: path.split("/").pop() ?? path,
      token,
    }
    if (mention) {
      const textarea = textareaRef.current
      const caret = textarea?.selectionStart ?? input.length
      const before = input.slice(0, mention.start)
      const after = input.slice(caret).replace(/^\s+/, "")
      const next = `${before}${token} ${after}`
      onInputChange(next)
      onAddContext(context)
      focusAt(mention.start + token.length + 1)
    } else {
      const needsSpace = input.length > 0 && !/\s$/.test(input)
      const next = `${input}${needsSpace ? " " : ""}${token} `
      onInputChange(next)
      onAddContext(context)
      focusAt(next.length)
    }
    closePopups()
  }

  function applyCommand(item: SlashCommand) {
    onInputChange(`/${item.name} `)
    closePopups()
    focusAt(item.name.length + 2)
  }

  function applySelected() {
    if (popupKind === "commands") {
      const item = commandItems[selectedIndex]
      if (item) applyCommand(item)
    } else if (popupKind === "files") {
      const item = fileItems[selectedIndex]
      if (item) applyFile(item)
    }
  }

  async function addImages(files: File[]) {
    const images = files.filter((file) => file.type.startsWith("image/"))
    if (images.length === 0) return
    const existingNumbers = contexts
      .filter((context) => context.kind === "image")
      .map((context) => Number(/\[Image #(\d+)\]/.exec(context.token ?? "")?.[1] ?? 0))
    let nextNumber = Math.max(0, ...existingNumbers) + 1
    const additions: ContextAttachment[] = []
    for (const file of images) {
      try {
        const dataUrl = await readFileAsDataUrl(file, t("composer.couldNotReadImage"))
        if (!dataUrl) continue
        additions.push({
          id: crypto.randomUUID(),
          kind: "image",
          path: file.name || "image",
          name: file.name || t("composer.pastedImage"),
          mimeType: file.type || "image/png",
          dataUrl,
          token: `[Image #${nextNumber++}]`,
        })
      } catch {
        // Skip unreadable files; the rest of the batch still attaches.
      }
    }
    if (additions.length === 0) return
    const tokens = additions.map((addition) => addition.token).join(" ")
    const needsSpace = input.length > 0 && !/\s$/.test(input)
    const next = `${input}${needsSpace ? " " : ""}${tokens} `
    onInputChange(next)
    for (const addition of additions) onAddContext(addition)
    closePopups()
    focusAt(next.length)
  }

  function submit() {
    const text = input.trim()
    if (!text || busy) return
    onSend(text, contexts)
    onInputChange("")
    closePopups()
    if (textareaRef.current) textareaRef.current.style.height = "auto"
  }

  function handleKeyDown(event: React.KeyboardEvent<HTMLTextAreaElement>) {
    if (event.nativeEvent.isComposing) return
    if (popupOpen) {
      if (event.key === "ArrowDown" && itemsCount > 0) {
        event.preventDefault()
        setSelectedIndex((index) => (index + 1) % itemsCount)
        return
      }
      if (event.key === "ArrowUp" && itemsCount > 0) {
        event.preventDefault()
        setSelectedIndex((index) => (index - 1 + itemsCount) % itemsCount)
        return
      }
      if ((event.key === "Enter" || event.key === "Tab") && itemsCount > 0) {
        event.preventDefault()
        applySelected()
        return
      }
      if (event.key === "Escape") {
        event.preventDefault()
        closePopups()
        return
      }
    }
    if (event.key === "Backspace" && input === "" && contexts.length > 0) {
      event.preventDefault()
      onRemoveContext(contexts[contexts.length - 1].id)
      return
    }
    if (event.key === "Enter" && !event.shiftKey) {
      event.preventDefault()
      submit()
    }
  }

  function handlePaste(event: React.ClipboardEvent<HTMLTextAreaElement>) {
    const items = Array.from(event.clipboardData?.items ?? [])
    const files = items
      .filter((item) => item.kind === "file" && item.type.startsWith("image/"))
      .map((item) => item.getAsFile())
      .filter((file): file is File => Boolean(file))
    if (files.length === 0) return
    event.preventDefault()
    void addImages(files)
  }

  const usage = thread.usage
  const modelOption = modelOptions[0]
  const modelLabel = modelOption
    ? modelOption.options.find((choice) => choice.value === modelOption.currentValue)?.name ??
      String(modelOption.currentValue ?? "")
    : undefined
  const placeholder = t("composer.messagePlaceholder", { agent: agent?.name ?? t("composer.agentFallback") })
  const canSend = input.trim().length > 0

  return (
    <div className="@container relative mx-auto w-full max-w-3xl shrink-0 px-3 pb-3">
      {popupOpen && (
        <div
          role="listbox"
          className="absolute inset-x-3 bottom-[calc(100%-6px)] z-30 max-h-64 overflow-y-auto rounded-md border border-border bg-popover p-1 text-popover-foreground"
        >
          {popupKind === "commands" ? (
            <>
              <div className="px-2 py-1 text-[11px] font-medium text-muted-foreground">{t("composer.commands")}</div>
              {commandItems.length === 0 && (
                <div className="px-2 py-3 text-xs text-muted-foreground">
                  {thread.commands.length === 0 ? t("composer.noCommands") : t("composer.noMatchingCommands")}
                </div>
              )}
              {commandItems.map((item, index) => (
                <button
                  key={item.name}
                  type="button"
                  role="option"
                  aria-selected={index === selectedIndex}
                  onMouseEnter={() => setSelectedIndex(index)}
                  onMouseDown={(event) => {
                    event.preventDefault()
                    applyCommand(item)
                  }}
                  className={cn(
                    "flex w-full items-start gap-2 rounded-md px-2 py-1.5 text-left text-[13px]",
                    index === selectedIndex ? "bg-muted" : "",
                  )}
                >
                  <Slash className="mt-0.5 size-3.5 shrink-0 text-muted-foreground" />
                  <span className="min-w-0 flex-1">
                    <span className="font-medium">/{item.name}</span>
                    {item.inputHint && <span className="ml-1.5 text-xs text-muted-foreground">{item.inputHint}</span>}
                    {item.description && (
                      <span className="block truncate text-xs text-muted-foreground">{item.description}</span>
                    )}
                  </span>
                </button>
              ))}
            </>
          ) : (
            <>
              <div className="px-2 py-1 text-[11px] font-medium text-muted-foreground">{t("composer.addContext")}</div>
              {fileItems.length === 0 && (
                <div className="flex items-center gap-2 px-2 py-3 text-xs text-muted-foreground">
                  {fileResults.query !== (mention?.query ?? pickerQuery) ? (
                    <>
                      <LoaderCircle className="size-3.5 animate-spin" /> {t("composer.searchingFiles")}
                    </>
                  ) : (
                    t("composer.noMatchingFiles")
                  )}
                </div>
              )}
              {fileItems.map((path, index) => (
                <button
                  key={path}
                  type="button"
                  role="option"
                  aria-selected={index === selectedIndex}
                  onMouseEnter={() => setSelectedIndex(index)}
                  onMouseDown={(event) => {
                    event.preventDefault()
                    applyFile(path)
                  }}
                  className={cn(
                    "flex w-full items-center gap-2 rounded-md px-2 py-1.5 text-left text-[13px]",
                    index === selectedIndex ? "bg-muted" : "",
                  )}
                >
                  <FileText className="size-3.5 shrink-0 text-muted-foreground" />
                  <span className="truncate">{path}</span>
                </button>
              ))}
            </>
          )}
        </div>
      )}

      <form
        onSubmit={(event) => {
          event.preventDefault()
          submit()
        }}
      >
        <div className="rounded-xl border border-border bg-background">
          {contexts.length > 0 && (
            <div className="flex flex-wrap gap-1.5 px-2.5 pt-2">
              {contexts.map((context) => (
                <Attachment
                  key={context.id}
                  size="xs"
                  state="done"
                  className="max-w-full min-w-0 border-border bg-muted/30 py-0"
                >
                  <ContextIcon
                    kind={context.kind}
                    src={context.dataUrl}
                    className={context.kind === "image" ? "size-5 rounded-md" : undefined}
                  />
                  <AttachmentContent className="min-w-0 flex-1">
                    <AttachmentTitle className="text-xs">
                      {context.kind === "image"
                        ? context.name
                        : `${context.name}${
                            context.kind === "selection" && context.startLine
                              ? ` (${context.startLine}-${context.endLine ?? context.startLine})`
                              : ""
                          }`}
                    </AttachmentTitle>
                  </AttachmentContent>
                  <AttachmentActions>
                    <AttachmentAction
                      aria-label={t("composer.removeContext", { name: context.name })}
                      className="size-4 rounded-md"
                      onClick={() => onRemoveContext(context.id)}
                    >
                      <X className="size-3" />
                    </AttachmentAction>
                  </AttachmentActions>
                </Attachment>
              ))}
            </div>
          )}

          <textarea
            ref={textareaRef}
            value={input}
            onChange={(event) => {
              const value = event.target.value
              if (pickerOpen) {
                setPickerOpen(false)
                setPickerQuery("")
              }
              onInputChange(value)
              updateMentionFromInput(event.target, value)
            }}
            onKeyDown={handleKeyDown}
            onPaste={handlePaste}
            onBlur={() => {
              // Let option mousedown handlers run first.
              setTimeout(() => {
                setMention(null)
                setCommand(null)
              }, 120)
            }}
            placeholder={placeholder}
            rows={1}
            aria-label={t("composer.messageAria")}
            className="block max-h-[220px] min-h-[40px] w-full resize-none bg-transparent px-3.5 pt-2.5 pb-1 text-sm leading-6 text-foreground outline-none placeholder:text-muted-foreground/70"
          />

          <div className="flex min-w-0 items-center gap-1 px-2 pb-2">
            <DropdownMenu
              onOpenChange={(open) => {
                if (open) {
                  setPickerOpen(false)
                  setPickerQuery("")
                  setMention(null)
                  setCommand(null)
                }
              }}
            >
              <DropdownMenuTrigger
                render={
                  <Button
                    type="button"
                    variant="ghost"
                    size="icon-xs"
                    aria-label={t("composer.addContext")}
                    title={t("composer.addContext")}
                    className="size-7 shrink-0 rounded-md text-muted-foreground hover:bg-muted hover:text-foreground data-[popup-open]:bg-muted"
                  />
                }
              >
                <Plus className="size-4!" />
              </DropdownMenuTrigger>
              <DropdownMenuContent align="start" side="top" sideOffset={6} className="w-48 p-1">
                <DropdownMenuGroup>
                  <DropdownMenuLabel className="px-2 py-1 text-[11px] font-medium text-muted-foreground">
                    {t("composer.contextGroup")}
                  </DropdownMenuLabel>
                  <DropdownMenuItem
                    onClick={() => {
                      setPickerQuery("")
                      setPickerOpen(true)
                      setCommand(null)
                      setMention(null)
                      focusAt(input.length)
                    }}
                    className="py-1.5 text-[13px]"
                  >
                    <FileText className="size-3.5" />
                    {t("composer.filesDirs")}
                  </DropdownMenuItem>
                  <DropdownMenuItem
                    onClick={() => {
                      closePopups()
                      fileInputRef.current?.click()
                    }}
                    className="py-1.5 text-[13px]"
                  >
                    <ImagePlus className="size-3.5" />
                    {t("composer.image")}
                  </DropdownMenuItem>
                </DropdownMenuGroup>
                <DropdownMenuSeparator />
                <DropdownMenuItem onClick={onOpenAcpConfig} className="py-1.5 text-[13px]">
                  <FileJson className="size-3.5" />
                  {t("common.openAcpJson")}
                </DropdownMenuItem>
                <DropdownMenuItem onClick={onOpenSettings} className="py-1.5 text-[13px]">
                  <Settings2 className="size-3.5" />
                  {t("common.settings")}
                </DropdownMenuItem>
              </DropdownMenuContent>
            </DropdownMenu>

            <div className="flex min-w-0 flex-1 items-center gap-0.5 overflow-hidden">
              {leftOptions.map((option) => (
                <ConfigMenu key={option.id} option={option} onSelect={onConfigSet} />
              ))}
            </div>

            <div className="flex min-w-0 items-center gap-1">
              {usage && usage.size > 0 && <ContextUsageMenu usage={usage} modelLabel={modelLabel} />}
              {modelOptions.map((option) => (
                <ConfigMenu key={option.id} option={option} onSelect={onConfigSet} />
              ))}
              {busy ? (
                <Button
                  type="button"
                  size="icon-sm"
                  variant="outline"
                  aria-label={t("composer.stop")}
                  onClick={onStop}
                  className="size-7 rounded-md"
                >
                  <Square className="size-3! fill-current" />
                </Button>
              ) : (
                <Button
                  type="submit"
                  size="icon-sm"
                  variant="default"
                  aria-label={t("composer.send")}
                  disabled={!canSend}
                  className="size-7 rounded-md"
                >
                  <ArrowUp className="size-4!" />
                </Button>
              )}
            </div>
          </div>
        </div>
        <input
          ref={fileInputRef}
          type="file"
          accept="image/*"
          multiple
          className="hidden"
          onChange={(event) => {
            const files = Array.from(event.target.files ?? [])
            event.target.value = ""
            void addImages(files)
          }}
        />
      </form>
    </div>
  )
}

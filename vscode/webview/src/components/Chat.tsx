import * as React from "react"
import {
  Brain,
  Check,
  ChevronRight,
  Circle,
  CircleAlert,
  FileText,
  Layers,
  LoaderCircle,
  Pencil,
  RotateCcw,
  SquareTerminal,
} from "lucide-react"
import { AgentIcon, ContextIcon } from "@/components/AgentIcon"
import { Markdown } from "@/components/Markdown"
import { Bubble, BubbleContent } from "@/components/ui/bubble"
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from "@/components/ui/collapsible"
import {
  Empty,
  EmptyDescription,
  EmptyHeader,
  EmptyMedia,
  EmptyTitle,
} from "@/components/ui/empty"
import { Message, MessageContent } from "@/components/ui/message"
import {
  MessageScroller,
  MessageScrollerButton,
  MessageScrollerContent,
  MessageScrollerItem,
  MessageScrollerProvider,
  MessageScrollerViewport,
} from "@/components/ui/message-scroller"
import { cn } from "@/lib/utils"
import { useI18n, type MessageKey } from "@/i18n"
import type {
  AgentInfo,
  PlanPart,
  ReasoningPart,
  ThreadState,
  ToolPart,
  UiMessage,
} from "@shared/protocol"

type Translate = (key: MessageKey, params?: Record<string, string | number>) => string

function formatSeconds(ms: number, t: Translate): string {
  const seconds = Math.max(1, Math.round(ms / 1000))
  return t("duration.seconds", { seconds })
}

function TraceRow({
  icon,
  title,
  open,
  className,
}: {
  icon: React.ReactNode
  title: string
  open?: boolean
  className?: string
}) {
  return (
    <span className={cn("group/trace-row inline-flex max-w-full items-center gap-2 text-[13px] leading-5", className)}>
      <span className="flex size-4 shrink-0 items-center justify-center text-muted-foreground/70">
        {icon}
      </span>
      <span className="truncate">{title}</span>
      {open !== undefined && (
        <ChevronRight
          className={cn(
            "size-3 shrink-0 text-muted-foreground/45 transition-transform duration-150",
            open && "rotate-90",
          )}
          strokeWidth={1.75}
        />
      )}
    </span>
  )
}

function ReasoningTrace({ part }: { part: ReasoningPart }) {
  const { t } = useI18n()
  const [open, setOpen] = React.useState(false)
  const streaming = part.state === "streaming"
  const title = streaming
    ? t("chat.thinking")
    : part.durationMs
      ? t("chat.thoughtFor", { duration: formatSeconds(part.durationMs, t) })
      : t("chat.thought")
  return (
    <Collapsible open={open} onOpenChange={setOpen} className="min-w-0">
      <CollapsibleTrigger className="flex max-w-full cursor-pointer items-center rounded-md py-1 text-muted-foreground transition-colors hover:text-foreground">
        <TraceRow icon={<Brain className="size-3.5" strokeWidth={1.75} />} title={title} open={open} />
      </CollapsibleTrigger>
      <CollapsibleContent>
        <div className="mt-0.5 mb-1.5 ml-6 max-h-72 overflow-y-auto pr-2 text-[12.5px] leading-relaxed whitespace-pre-wrap text-muted-foreground/90">
          {part.text || "…"}
        </div>
      </CollapsibleContent>
    </Collapsible>
  )
}

function DiffPreview({
  path,
  oldText,
  newText,
  onOpenFile,
}: {
  path: string
  oldText?: string
  newText: string
  onOpenFile: (path: string) => void
}) {
  const removed = oldText ? oldText.split("\n") : []
  const added = newText.split("\n")
  const removedLines = removed.slice(0, 40)
  const addedLines = added.slice(0, 60)
  return (
    <div className="my-1.5 overflow-hidden rounded-lg border border-border bg-muted/30">
      <button
        type="button"
        onClick={() => onOpenFile(path)}
        className="flex w-full items-center gap-1.5 border-b border-border px-2.5 py-1.5 text-left text-xs font-medium hover:bg-muted"
      >
        <Pencil className="size-3" />
        <span className="truncate">{path}</span>
      </button>
      <div className="max-h-64 overflow-auto py-1 font-mono text-[11px] leading-5">
        {removedLines.map((line, index) => (
          <div key={`o${index}`} className="bg-red-500/10 px-2.5 text-red-700 dark:text-red-300">
            <span className="mr-2 inline-block w-3 select-none opacity-60">-</span>
            {line || " "}
          </div>
        ))}
        {addedLines.map((line, index) => (
          <div key={`n${index}`} className="bg-emerald-500/10 px-2.5 text-emerald-700 dark:text-emerald-300">
            <span className="mr-2 inline-block w-3 select-none opacity-60">+</span>
            {line || " "}
          </div>
        ))}
      </div>
    </div>
  )
}

function summarizeTools(parts: ToolPart[], t: Translate): string {
  const counts = { read: 0, edit: 0, search: 0, execute: 0, other: 0 }
  for (const part of parts) {
    if (part.kind === "read") counts.read++
    else if (part.kind === "edit" || part.kind === "delete" || part.kind === "move") counts.edit++
    else if (part.kind === "search" || part.kind === "fetch") counts.search++
    else if (part.kind === "execute") counts.execute++
    else counts.other++
  }
  const phrases: string[] = []
  if (counts.read) phrases.push(t(counts.read === 1 ? "tools.readOne" : "tools.readMany", { count: counts.read }))
  if (counts.edit) phrases.push(t(counts.edit === 1 ? "tools.editOne" : "tools.editMany", { count: counts.edit }))
  if (counts.search) phrases.push(t(counts.search === 1 ? "tools.searchOne" : "tools.searchMany", { count: counts.search }))
  if (counts.execute) phrases.push(t(counts.execute === 1 ? "tools.executeOne" : "tools.executeMany", { count: counts.execute }))
  if (counts.other) phrases.push(t(counts.other === 1 ? "tools.otherOne" : "tools.otherMany", { count: counts.other }))
  if (phrases.length === 0) return t("chat.toolCalls")
  if (phrases.length === 1) return phrases[0]
  return t("tools.andLast", {
    a: phrases.slice(0, -1).join(t("common.listSeparator")),
    b: phrases[phrases.length - 1],
  })
}

function ToolDetails({ part, onOpenFile }: { part: ToolPart; onOpenFile: (path: string) => void }) {
  const { t } = useI18n()
  const hasDetails =
    part.content.length > 0 || part.rawInput !== undefined || (part.locations?.length ?? 0) > 0
  return (
    <div className="flex flex-col gap-1">
      <div className="flex items-center gap-1.5 text-xs text-foreground/85">
        <span className="truncate">{part.title || t("chat.toolCallTitle")}</span>
        {part.status === "failed" && <span className="text-destructive">{t("chat.failed")}</span>}
        {(part.status === "pending" || part.status === "in_progress") && (
          <span className="text-muted-foreground">{t("chat.running")}</span>
        )}
      </div>
      {part.locations?.slice(0, 4).map((location, index) => (
        <button
          key={`${location.path}-${index}`}
          type="button"
          onClick={() => onOpenFile(location.path)}
          className="inline-flex w-fit items-center gap-1 rounded-md bg-muted/70 px-1.5 py-0.5 text-[11px] text-muted-foreground transition-colors hover:bg-muted hover:text-foreground"
        >
          <FileText className="size-3" />
          {location.path}
          {location.line ? `:${location.line}` : ""}
        </button>
      ))}
      {part.content.map((item, index) => {
        if (item.type === "text") {
          return (
            <div
              key={index}
              className="max-h-48 overflow-auto rounded-md bg-muted/35 p-2 font-mono text-[11px] leading-relaxed whitespace-pre-wrap text-muted-foreground"
            >
              {item.text.length > 3000 ? `${item.text.slice(0, 3000)}\n…` : item.text}
            </div>
          )
        }
        if (item.type === "diff") {
          return <DiffPreview key={index} path={item.path} oldText={item.oldText} newText={item.newText} onOpenFile={onOpenFile} />
        }
        return (
          <div key={index} className="text-[11px] text-muted-foreground">
            {t("chat.terminal", { id: item.terminalId })}
          </div>
        )
      })}
      {!hasDetails && part.rawInput !== undefined && (
        <pre className="max-h-48 overflow-auto rounded-md bg-muted/35 p-2 font-mono text-[11px] whitespace-pre-wrap">
          {typeof part.rawInput === "string" ? part.rawInput : JSON.stringify(part.rawInput, null, 2)}
        </pre>
      )}
    </div>
  )
}

function ToolGroupTrace({ parts, onOpenFile }: { parts: ToolPart[]; onOpenFile: (path: string) => void }) {
  const { t } = useI18n()
  const [open, setOpen] = React.useState(false)
  const running = parts.some((part) => part.status === "in_progress" || part.status === "pending")
  const failed = parts.some((part) => part.status === "failed")
  return (
    <Collapsible open={open} onOpenChange={setOpen} className="min-w-0">
      <CollapsibleTrigger className="flex max-w-full cursor-pointer items-center rounded-md py-1 text-muted-foreground transition-colors hover:text-foreground">
        <TraceRow
          icon={
            running ? (
              <LoaderCircle className="size-3.5 animate-spin" strokeWidth={1.75} />
            ) : failed ? (
              <CircleAlert className="size-3.5 text-destructive/80" strokeWidth={1.75} />
            ) : (
              <SquareTerminal className="size-3.5" strokeWidth={1.75} />
            )
          }
          title={summarizeTools(parts, t)}
          open={open}
        />
      </CollapsibleTrigger>
      <CollapsibleContent>
        <div className="mt-1 mb-2 ml-6 flex flex-col gap-2.5">
          {parts.map((part) => (
            <ToolDetails key={part.toolCallId} part={part} onOpenFile={onOpenFile} />
          ))}
        </div>
      </CollapsibleContent>
    </Collapsible>
  )
}

function PlanBlock({ part }: { part: PlanPart }) {
  const { t } = useI18n()
  return (
    <div className="my-1.5 rounded-lg border border-border px-3 py-2.5">
      <div className="mb-1.5 flex items-center gap-1.5 text-xs font-medium text-muted-foreground">
        <Layers className="size-3.5" />
        {t("chat.plan")}
      </div>
      <ul className="flex flex-col gap-1">
        {part.entries.map((entry, index) => (
          <li key={index} className="flex items-start gap-2 text-xs leading-relaxed">
            {entry.status === "completed" ? (
              <Check className="mt-0.5 size-3.5 shrink-0 text-emerald-600 dark:text-emerald-400" />
            ) : entry.status === "in_progress" ? (
              <LoaderCircle className="mt-0.5 size-3.5 shrink-0 animate-spin text-blue-600 dark:text-blue-400" />
            ) : (
              <Circle className="mt-0.5 size-3.5 shrink-0 text-muted-foreground/60" />
            )}
            <span className={entry.status === "completed" ? "text-muted-foreground line-through" : ""}>{entry.content}</span>
          </li>
        ))}
      </ul>
    </div>
  )
}

type Activity =
  | { kind: "reasoning"; part: ReasoningPart }
  | { kind: "tools"; parts: ToolPart[] }
  | { kind: "plan"; part: PlanPart }
  | { kind: "text"; part: Extract<UiMessage["parts"][number], { type: "text" }> }

function buildActivities(message: UiMessage): Activity[] {
  const activities: Activity[] = []
  for (const part of message.parts) {
    if (part.type === "reasoning") {
      if (!part.text.trim()) continue
      activities.push({ kind: "reasoning", part })
    } else if (part.type === "tool") {
      const last = activities.at(-1)
      if (last?.kind === "tools") last.parts.push(part)
      else activities.push({ kind: "tools", parts: [part] })
    } else if (part.type === "plan") {
      activities.push({ kind: "plan", part })
    } else {
      activities.push({ kind: "text", part })
    }
  }
  return activities
}

function AssistantParts({
  message,
  streaming,
  onOpenFile,
  onRetry,
}: {
  message: UiMessage
  streaming: boolean
  onOpenFile: (path: string) => void
  onRetry?: () => void
}) {
  const { t } = useI18n()
  const activities = buildActivities(message)
  const lastTextIndex = activities.reduce((last, activity, index) => (activity.kind === "text" ? index : last), -1)
  const hasTrace = activities.some((activity) => activity.kind !== "text")
  const showPending = streaming && activities.length === 0
  return (
    <Message align="start">
      <MessageContent className="w-full min-w-0 gap-0">
        {hasTrace && (
          <div className="mb-1.5 flex w-full items-center gap-2 border-b border-border/60 pb-2 text-xs text-muted-foreground">
            {streaming ? (
              <>
                <LoaderCircle className="size-3.5 animate-spin" strokeWidth={1.75} />
                <span>{t("chat.working")}</span>
              </>
            ) : (
              <span>{t("chat.workedFor", { duration: formatSeconds(message.durationMs ?? 0, t) })}</span>
            )}
          </div>
        )}
        {showPending && (
          <div className="flex items-center gap-2 py-1 text-[13px] text-muted-foreground">
            <LoaderCircle className="size-3.5 animate-spin" strokeWidth={1.75} />
            <span>{t("chat.working")}</span>
          </div>
        )}
        <div className="flex min-w-0 flex-col gap-0">
          {activities.map((activity, index) => {
            if (activity.kind === "reasoning") {
              return <ReasoningTrace key={`r${index}`} part={activity.part} />
            }
            if (activity.kind === "tools") {
              return <ToolGroupTrace key={`t${index}`} parts={activity.parts} onOpenFile={onOpenFile} />
            }
            if (activity.kind === "plan") {
              return <PlanBlock key={`p${index}`} part={activity.part} />
            }
            return (
              <div key={`x${index}`} className={cn("min-w-0", hasTrace && "pt-2.5")}>
                <Markdown className="text-[14px]">{activity.part.text}</Markdown>
                {index === lastTextIndex && streaming && (
                  <span className="ml-0.5 inline-block h-3.5 w-[2px] animate-pulse bg-foreground/70 align-text-bottom" />
                )}
              </div>
            )
          })}
        </div>
        {!streaming && onRetry && (
          <button
            type="button"
            onClick={onRetry}
            className="mt-2 inline-flex w-fit items-center gap-1 rounded-md text-[11px] text-muted-foreground/70 transition-colors hover:text-foreground"
          >
            <RotateCcw className="size-3" />
            {t("chat.retry")}
          </button>
        )}
      </MessageContent>
    </Message>
  )
}

function UserMessage({ message }: { message: UiMessage }) {
  const text = message.parts
    .filter((part): part is Extract<typeof part, { type: "text" }> => part.type === "text")
    .map((part) => part.text)
    .join("\n")
  return (
    <Message align="end">
      <MessageContent className="items-end gap-1">
        <Bubble align="end" variant="muted" className="max-w-[88%]">
          <BubbleContent className="rounded-lg px-3.5 py-2">
            <div className="break-words whitespace-pre-wrap">{text}</div>
          </BubbleContent>
        </Bubble>
        {message.contexts && message.contexts.length > 0 && (
          <div className="flex flex-wrap justify-end gap-1.5">
            {message.contexts.map((context) => (
              <span
                key={context.id}
                className="inline-flex max-w-full items-center gap-1.5 rounded-md bg-muted px-1.5 py-0.5 text-[11px] text-muted-foreground"
              >
                <ContextIcon kind={context.kind} src={context.dataUrl} className="size-3.5" />
                <span className="truncate">
                  {context.kind === "image"
                    ? context.name
                    : `${context.name}${
                        context.kind === "selection" && context.startLine
                          ? ` (${context.startLine}-${context.endLine ?? context.startLine})`
                          : ""
                      }`}
                </span>
              </span>
            ))}
          </div>
        )}
      </MessageContent>
    </Message>
  )
}

export function Chat({
  thread,
  agent,
  onOpenFile,
  onRetry,
  onSuggestion,
}: {
  thread: ThreadState
  agent?: AgentInfo
  onOpenFile: (path: string, line?: number) => void
  onRetry: () => void
  onSuggestion: (text: string) => void
}) {
  const { t } = useI18n()
  const busy = thread.status === "running" || thread.status === "starting"
  if (thread.messages.length === 0) {
    return (
      <div className="flex min-h-0 flex-1 items-center justify-center overflow-y-auto p-6">
        <Empty className="max-w-sm">
          <EmptyMedia variant="icon">
            {agent ? <AgentIcon agent={agent} className="size-9" /> : null}
          </EmptyMedia>
          <EmptyHeader>
            <EmptyTitle>{busy ? t("chat.startingAgent") : t("chat.emptyTitle")}</EmptyTitle>
            <EmptyDescription>
              {agent
                ? t(thread.title === t("app.newThread") ? "chat.emptyReadyWorkspace" : "chat.emptyReadyThread", {
                    agent: agent.name,
                  })
                : t("chat.emptyNoAgent")}
            </EmptyDescription>
          </EmptyHeader>
          <div className="mt-2 flex w-full flex-col gap-1.5">
            {[t("chat.suggestion1"), t("chat.suggestion2"), t("chat.suggestion3")].map((suggestion) => (
              <button
                key={suggestion}
                type="button"
                onClick={() => onSuggestion(suggestion)}
                className="rounded-md border border-border bg-background px-3 py-2 text-left text-xs text-muted-foreground hover:bg-muted hover:text-foreground"
              >
                {suggestion}
              </button>
            ))}
          </div>
        </Empty>
      </div>
    )
  }

  const lastMessageId = thread.messages.at(-1)?.id
  return (
    <MessageScrollerProvider>
      <MessageScroller className="min-h-0 flex-1">
        <MessageScrollerViewport>
          <MessageScrollerContent className="mx-auto w-full max-w-3xl gap-6 px-4 py-5">
            {thread.messages.map((message) => (
              <MessageScrollerItem key={message.id} messageId={message.id} scrollAnchor={message.role === "user"}>
                {message.role === "user" ? (
                  <UserMessage message={message} />
                ) : (
                  <AssistantParts
                    message={message}
                    streaming={busy && message.id === lastMessageId}
                    onOpenFile={(path) => onOpenFile(path)}
                    onRetry={!busy && message.id === lastMessageId ? onRetry : undefined}
                  />
                )}
              </MessageScrollerItem>
            ))}
          </MessageScrollerContent>
        </MessageScrollerViewport>
        <MessageScrollerButton />
      </MessageScroller>
    </MessageScrollerProvider>
  )
}

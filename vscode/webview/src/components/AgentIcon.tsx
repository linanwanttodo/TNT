import { CircleQuestionMark, FileCode2, FileText } from "lucide-react"
import { cn } from "@/lib/utils"
import { REGISTRY_AGENTS } from "@/data/registry.generated"
import type { AgentInfo } from "@shared/protocol"

// Registry icons are monochrome SVGs that use currentColor, so they are
// rendered as CSS masks to follow the active theme instead of black <img>s.
const icons = new Map(REGISTRY_AGENTS.filter((agent) => agent.icon).map((agent) => [agent.id, agent.icon]))

export function AgentIcon({
  agent,
  id,
  source,
  className,
}: {
  agent?: Pick<AgentInfo, "id" | "source">
  id?: string
  source?: AgentInfo["source"]
  className?: string
}) {
  const agentId = agent?.id ?? id ?? ""
  const agentSource = agent?.source ?? source
  const icon = agentSource === "custom" ? undefined : icons.get(agentId)
  if (!icon) {
    return (
      <span
        className={cn(
          "inline-flex size-5 shrink-0 items-center justify-center rounded-full bg-muted text-muted-foreground",
          className,
        )}
        aria-hidden="true"
      >
        <CircleQuestionMark className="size-3.5" />
      </span>
    )
  }
  return (
    <span className={cn("inline-flex size-5 shrink-0 items-center justify-center", className)} aria-hidden="true">
      <span
        className="block size-[80%] bg-current"
        style={{
          maskImage: `url("${icon}")`,
          WebkitMaskImage: `url("${icon}")`,
          maskRepeat: "no-repeat",
          WebkitMaskRepeat: "no-repeat",
          maskPosition: "center",
          WebkitMaskPosition: "center",
          maskSize: "contain",
          WebkitMaskSize: "contain",
        }}
      />
    </span>
  )
}

export function ContextIcon({
  kind,
  src,
  className,
}: {
  kind: "file" | "selection" | "image"
  src?: string
  className?: string
}) {
  if (kind === "image") {
    return (
      <img
        src={src}
        alt=""
        className={cn("size-4 shrink-0 rounded-[4px] object-cover", className)}
        aria-hidden="true"
      />
    )
  }
  const Icon = kind === "selection" ? FileCode2 : FileText
  return (
    <span
      className={cn(
        "inline-flex size-4 shrink-0 items-center justify-center rounded-[4px] bg-muted text-muted-foreground",
        className,
      )}
      aria-hidden="true"
    >
      <Icon className="size-3" />
    </span>
  )
}

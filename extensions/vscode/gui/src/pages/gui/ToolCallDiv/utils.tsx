import * as Icons from "@heroicons/react/24/outline";
import {
  ContextItem,
  ContextItemWithId,
  ToolCallState,
  ToolStatus,
} from "core";
import {
  aggregateToolCalls,
  formatToolAggregate,
  formatToolAggregateParts,
  type FormatToolAggregateOptions,
  type ToolAggregatePart,
} from "core/util/toolAggregation";
import { ComponentType, SVGProps } from "react";
import { vscButtonBackground } from "../../../components";
import { getLanguage } from "../../../i18n";
import Spinner from "../../../components/gui/Spinner";
import { EditedFile, editedFileTotals } from "../../../util/collectEditedFiles";

/** Thinking that leads a tool run, merged into its summary line. */
export interface ToolGroupThinking {
  /** Reasoning text, shown when the group is expanded. */
  text?: string;
  hasThinking?: boolean;
  thinkingMs?: number | null;
  /** Start of a still-streaming thought; the header ticks its duration. */
  thinkingStartAt?: number | null;
  thinkingActive?: boolean;
}

function aggregateOptions(
  thinking?: ToolGroupThinking,
  now: number = Date.now(),
): FormatToolAggregateOptions {
  const active = !!thinking?.thinkingActive;
  return {
    locale: getLanguage() === "zh" ? "zh" : "en",
    hasThinking: !!thinking?.hasThinking || !!thinking?.text?.trim() || active,
    thinkingActive: active,
    thinkingMs:
      active && thinking?.thinkingStartAt != null
        ? Math.max(0, now - thinking.thinkingStartAt)
        : (thinking?.thinkingMs ?? null),
  };
}

/**
 * The collapsed group line as parts: thinking, per-category counts, then the
 * failure count the header colours red. Counting and phrasing live in core
 * so the CLI summary reads identically.
 */
export function getGroupSummaryParts(
  toolCallStates: ToolCallState[],
  thinking?: ToolGroupThinking,
  now?: number,
): ToolAggregatePart[] {
  return formatToolAggregateParts(
    aggregateToolCalls(toolCallStates),
    aggregateOptions(thinking, now),
  );
}

export function getGroupSummary(
  toolCallStates: ToolCallState[],
  editedFiles: EditedFile[] = [],
  thinking?: ToolGroupThinking,
): string {
  let summary = formatToolAggregate(
    aggregateToolCalls(toolCallStates),
    aggregateOptions(thinking),
  );

  const totals = editedFileTotals(editedFiles);
  if (totals.added > 0) {
    summary += ` +${totals.added}`;
  }
  if (totals.removed > 0) {
    summary += ` -${totals.removed}`;
  }

  return summary;
}

// Helper function to determine the intro verb based on tool call status
export function getStatusIntro(
  status: ToolCallState["status"],
  isInstant?: boolean,
): string {
  if (status === "done" || (isInstant && status === "calling")) {
    return "";
  }

  const zh = getLanguage() === "zh";
  switch (status) {
    case "generating":
      return zh ? "将" : "will";
    case "generated":
      return zh ? "想要" : "wants to";
    case "calling":
      return zh ? "正在" : "is";
    case "canceled":
    case "errored":
      return zh ? "尝试" : "tried to";
    default:
      return "";
  }
}

type IconName = keyof typeof Icons;

type Icon = ComponentType<SVGProps<SVGSVGElement>> | undefined;

export function getIconByName(name: string): Icon | null {
  if (name in Icons) {
    return Icons[name as IconName] as Icon;
  }
  return null;
}

export function getStatusIcon(state: ToolStatus) {
  switch (state) {
    case "generating":
    case "calling":
      return <Spinner />;
    case "generated":
      return <Icons.ArrowRightIcon color={vscButtonBackground} />;
    case "done":
      // Completed rows stay clean; the check mark cluttered every tool row.
      return null;
    case "canceled":
    case "errored":
      return <Icons.XMarkIcon className="text-error" />;
  }
}

export function toolCallStateToContextItems(
  toolCallState: ToolCallState | undefined,
): ContextItemWithId[] {
  if (!toolCallState) {
    return [];
  }
  return (
    toolCallState.output?.map((ctxItem) =>
      toolCallCtxItemToCtxItemWithId(ctxItem, toolCallState.toolCallId),
    ) ?? []
  );
}

export function toolCallCtxItemToCtxItemWithId(
  ctxItem: ContextItem,
  toolCallId: string,
): ContextItemWithId {
  return {
    ...ctxItem,
    id: {
      providerTitle: "toolCall",
      itemId: toolCallId,
    },
  };
}

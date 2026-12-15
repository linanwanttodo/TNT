import * as Icons from "@heroicons/react/24/outline";
import {
  ContextItem,
  ContextItemWithId,
  ToolCallState,
  ToolStatus,
} from "core";
import { BuiltInToolNames } from "core/tools/builtIn";
import { ComponentType, SVGProps } from "react";
import { vscButtonBackground } from "../../../components";
import { getLanguage } from "../../../i18n";
import Spinner from "../../../components/gui/Spinner";
import { EditedFile, editedFileTotals } from "../../../util/collectEditedFiles";

const READ_TOOL_NAMES = new Set<string>([
  BuiltInToolNames.ReadFile,
  BuiltInToolNames.ReadFileRange,
  BuiltInToolNames.ReadCurrentlyOpenFile,
]);

const EDIT_TOOL_NAMES = new Set<string>([
  BuiltInToolNames.EditExistingFile,
  BuiltInToolNames.SingleFindAndReplace,
  BuiltInToolNames.MultiEdit,
  BuiltInToolNames.CreateNewFile,
]);

function joinList(parts: string[]): string {
  if (parts.length <= 1) {
    return parts[0] ?? "";
  }
  if (parts.length === 2) {
    return `${parts[0]} and ${parts[1]}`;
  }
  return `${parts.slice(0, -1).join(", ")}, and ${parts[parts.length - 1]}`;
}

function joinSummaryLines(parts: string[], language: string): string {
  if (language === "zh") {
    if (parts.length <= 1) {
      return parts[0] ?? "";
    }
    return parts.join("、");
  }
  return joinList(parts);
}

export function getGroupSummary(
  toolCallStates: ToolCallState[],
  editedFiles: EditedFile[] = [],
): string {
  const zh = getLanguage() === "zh";
  const names = toolCallStates.map(
    (state) => state.toolCall.function?.name ?? "",
  );
  const commands = names.filter(
    (name) => name === BuiltInToolNames.RunTerminalCommand,
  ).length;
  const reads = names.filter((name) => READ_TOOL_NAMES.has(name)).length;
  const editCalls = names.filter((name) => EDIT_TOOL_NAMES.has(name)).length;
  const others = toolCallStates.length - commands - reads - editCalls;
  const edits = editedFiles.length || editCalls;

  const verb = getGroupActionVerb(toolCallStates);
  const verbZh = verb === "Running" ? "正在运行" : "运行了";
  const primary: string[] = [];
  if (commands) {
    primary.push(
      zh
        ? `${verbZh}${commands === 1 ? "命令" : ` ${commands} 个命令`}`
        : `${verb} ${commands === 1 ? "a command" : `${commands} commands`}`,
    );
  }
  if (reads) {
    primary.push(
      zh
        ? `读取了 ${reads} 个文件`
        : `read ${reads === 1 ? "a file" : `${reads} files`}`,
    );
  }
  if (edits) {
    primary.push(
      zh
        ? `编辑了 ${edits} 个文件`
        : `edited ${edits === 1 ? "a file" : `${edits} files`}`,
    );
  }

  let summary: string;
  if (primary.length === 0) {
    summary = zh
      ? `${verbZh} ${toolCallStates.length} 个操作`
      : `${verb} ${toolCallStates.length} ${toolCallStates.length === 1 ? "action" : "actions"}`;
  } else {
    if (others > 0) {
      primary.push(
        zh
          ? `其他 ${others} 个操作`
          : `${others} more ${others === 1 ? "action" : "actions"}`,
      );
    }
    summary = joinSummaryLines(primary, zh ? "zh" : "en");
  }

  const failed = toolCallStates.filter(
    (state) => state.status === "errored",
  ).length;
  if (failed) {
    summary += zh ? `，${failed} 个失败` : `, ${failed} failed`;
  }

  const totals = editedFileTotals(editedFiles);
  if (totals.added > 0) {
    summary += ` +${totals.added}`;
  }
  if (totals.removed > 0) {
    summary += ` -${totals.removed}`;
  }

  return zh ? summary : summary.charAt(0).toUpperCase() + summary.slice(1);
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

// Helper function to get the appropriate verb for group actions
export function getGroupActionVerb(toolCallStates: ToolCallState[]): string {
  const statuses = toolCallStates.map((state) => state.status);
  const isActive = statuses.some(
    (status) =>
      status === "calling" || status === "generating" || status === "generated",
  );
  return isActive ? "Running" : "Ran";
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

import { ChevronRightIcon } from "@heroicons/react/24/outline";
import { ToolCallState } from "core";
import { useState } from "react";
import { getLanguage } from "../../../i18n";
import { ToolPermissionActions } from "./ToolPermissionActions";
import { getStatusIcon } from "./utils";

function argsSummary(child: ToolCallState): string {
  const args = child.parsedArgs;
  if (!args || typeof args !== "object") {
    return "";
  }
  const parts = Object.entries(args as Record<string, unknown>)
    .filter(([, value]) => value !== undefined && value !== "")
    .map(([key, value]) => {
      const text = typeof value === "string" ? value : JSON.stringify(value);
      return `${key}: ${text.length > 60 ? `${text.slice(0, 60)}…` : text}`;
    });
  return parts.join(" · ");
}

function ChildRow({ child }: { child: ToolCallState }) {
  const [open, setOpen] = useState(false);
  const output = child.output
    ?.filter((item) => !item.hidden && item.content?.trim())
    .map((item) => item.content)
    .join("\n");
  const awaitingPermission =
    child.status === "generated" &&
    child.policy === "allowedWithPermission" &&
    !!child.permissionRequestId;

  return (
    <div className="agent-child-tool-row" data-testid="child-tool-row">
      <button
        type="button"
        className="agent-child-tool-head"
        aria-expanded={open}
        onClick={() => setOpen(!open)}
      >
        <span className="agent-child-tool-status">
          {getStatusIcon(child.status)}
        </span>
        <span className="agent-child-tool-name">
          {child.toolCall.function?.name}
        </span>
        <span className="agent-child-tool-args">{argsSummary(child)}</span>
        <ChevronRightIcon
          className={`agent-group-chevron ${open ? "agent-group-chevron-open" : ""}`}
          aria-hidden="true"
        />
      </button>
      {awaitingPermission && (
        <ToolPermissionActions toolCallId={child.toolCallId} />
      )}
      {open && output && <pre className="agent-tool-output">{output}</pre>}
    </div>
  );
}

/**
 * The calls a composite tool (a Code script) made, aggregated as sub-rows
 * under its own row: one summary line, expandable to per-call detail.
 * A child waiting on permission forces the list open so the prompt is
 * never hidden behind the chevron.
 */
export function ChildToolCalls({
  childToolCallStates,
}: {
  childToolCallStates: ToolCallState[];
}) {
  const [open, setOpen] = useState(false);
  if (!childToolCallStates.length) {
    return null;
  }
  const zh = getLanguage() === "zh";
  const denied = childToolCallStates.filter(
    (child) => child.status === "canceled",
  ).length;
  const errored = childToolCallStates.filter(
    (child) => child.status === "errored",
  ).length;
  const awaiting = childToolCallStates.some(
    (child) =>
      child.status === "generated" &&
      child.policy === "allowedWithPermission" &&
      !!child.permissionRequestId,
  );
  const expanded = open || awaiting;
  const summary = zh
    ? `脚本调用 ${childToolCallStates.length} 次${denied ? ` · ${denied} 次被拒` : ""}${errored ? ` · ${errored} 次出错` : ""}`
    : `${childToolCallStates.length} script call${childToolCallStates.length === 1 ? "" : "s"}${denied ? ` · ${denied} denied` : ""}${errored ? ` · ${errored} errored` : ""}`;

  return (
    <div className="agent-child-tools" data-testid="child-tool-calls">
      <button
        type="button"
        className="agent-group-header"
        aria-expanded={expanded}
        onClick={() => setOpen(!open)}
      >
        <span>{summary}</span>
        <ChevronRightIcon
          className={`agent-group-chevron ${expanded ? "agent-group-chevron-open" : ""}`}
          aria-hidden="true"
        />
      </button>
      {expanded && (
        <div className="agent-child-tools-body">
          {childToolCallStates.map((child) => (
            <ChildRow key={child.toolCallId} child={child} />
          ))}
        </div>
      )}
    </div>
  );
}

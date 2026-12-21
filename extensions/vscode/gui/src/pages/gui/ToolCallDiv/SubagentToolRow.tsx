import { ChevronDownIcon, XMarkIcon } from "@heroicons/react/24/outline";
import { ToolCallState } from "core";
import { useEffect, useState } from "react";
import { useTranslation } from "../../../i18n";
import { useAppSelector } from "../../../redux/hooks";
import Spinner from "../../../components/gui/Spinner";
import { AgentAvatar } from "../../../components/icons/AgentAvatar";

/** Tool names that dispatch a sub-agent rather than doing work directly. */
export const SUBAGENT_TOOL_NAMES = new Set(["Subagent", "Task", "Agent"]);

export function isSubagentToolName(name: string | undefined): boolean {
  return name !== undefined && SUBAGENT_TOOL_NAMES.has(name);
}

function formatElapsed(ms: number): string {
  const seconds = Math.max(0, Math.round(ms / 1000));
  if (seconds < 60) {
    return `${seconds}s`;
  }
  const minutes = Math.floor(seconds / 60);
  const rest = seconds % 60;
  return rest > 0 ? `${minutes}m ${rest}s` : `${minutes}m`;
}

/**
 * Status row for a sub-agent dispatch: agent name, what it was asked to
 * do, live status, and elapsed time when the engine events supplied real
 * start/finish stamps (recorded in the session slice). Without stamps no
 * duration is shown rather than inventing one. The result text expands
 * under the row when present.
 */
export function SubagentToolRow({
  toolCallState,
}: {
  toolCallState: ToolCallState;
}) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  const timing = useAppSelector(
    (state) => state.session.toolCallTimings?.[toolCallState.toolCallId],
  );
  const isRunning =
    toolCallState.status === "calling" || toolCallState.status === "generating";
  const [now, setNow] = useState(() => Date.now());

  useEffect(() => {
    if (!isRunning || !timing?.startedAt) {
      return;
    }
    const timer = setInterval(() => setNow(Date.now()), 1000);
    return () => clearInterval(timer);
  }, [isRunning, timing?.startedAt]);

  const args = toolCallState.parsedArgs ?? {};
  const agentName =
    typeof args.subagent_name === "string" && args.subagent_name
      ? args.subagent_name
      : typeof args.agent_name === "string" && args.agent_name
        ? args.agent_name
        : t("tool.subagent");
  const description =
    typeof args.description === "string" && args.description
      ? args.description
      : undefined;

  const statusLabel =
    toolCallState.status === "done"
      ? t("tool.subagentDone")
      : toolCallState.status === "errored"
        ? t("tool.subagentFailed")
        : toolCallState.status === "canceled"
          ? t("tool.subagentCanceled")
          : isRunning
            ? t("tool.subagentRunning")
            : t("tool.subagentWaiting");

  const elapsedMs = timing?.startedAt
    ? (timing.finishedAt ?? (isRunning ? now : undefined)) !== undefined
      ? (timing.finishedAt ?? now) - timing.startedAt
      : undefined
    : undefined;

  const outputText = (toolCallState.output ?? [])
    .filter((item) => !item.hidden && item.content?.trim())
    .map((item) => item.content)
    .join("\n");

  return (
    <div className="agent-subagent-row" data-testid="subagent-row">
      <button
        type="button"
        className="agent-subagent-head"
        aria-expanded={outputText ? open : undefined}
        disabled={!outputText}
        onClick={() => setOpen((value) => !value)}
      >
        <span className="agent-subagent-icon">
          <AgentAvatar name={agentName} size={16} />
        </span>
        <span className="agent-subagent-name">{agentName}</span>
        {description && (
          <span className="agent-subagent-desc">{description}</span>
        )}
        <span
          className="agent-subagent-status"
          data-status={toolCallState.status}
        >
          {isRunning && <Spinner />}
          {(toolCallState.status === "errored" ||
            toolCallState.status === "canceled") && (
            <XMarkIcon className="h-3 w-3" aria-hidden="true" />
          )}
          {statusLabel}
          {elapsedMs !== undefined && (
            <span className="agent-subagent-elapsed">
              {formatElapsed(elapsedMs)}
            </span>
          )}
        </span>
        {outputText && (
          <ChevronDownIcon
            className="agent-subagent-chevron"
            data-open={open}
            aria-hidden="true"
          />
        )}
      </button>
      {open && outputText && (
        <pre className="agent-tool-output agent-subagent-output">
          {outputText}
        </pre>
      )}
    </div>
  );
}

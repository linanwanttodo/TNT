import {
  XMarkIcon,
  CheckIcon,
  CheckBadgeIcon,
  ClockIcon,
  StopCircleIcon,
} from "@heroicons/react/24/outline";
import { useEffect } from "react";
import { useAppDispatch, useAppSelector } from "../../../redux/hooks";
import {
  approveToolCall,
  denyToolCall,
} from "../../../redux/thunks/resolveToolPermission";
import { findToolCallById } from "../../../redux/util";
import {
  permissionActionIndexForCard,
  registerPermissionCard,
} from "./permissionKeyGuard";

interface ToolPermissionActionsProps {
  toolCallId: string;
}

const NON_SCOPED_SAFE_TOOLS = new Set([
  "AskQuestion",
  "CheckBackgroundJob",
  "Checklist",
  "CodebaseSearch",
  "Completion",
  "Diagnostics",
  "EnterPlanMode",
  "Exit",
  "Glob",
  "ListSubagents",
  "Skills",
  "Status",
  "TaskGet",
  "TaskList",
  "TaskOutput",
  "Todo",
  "ToolSearch",
  "WebSearch",
]);
const SCOPED_ARGUMENT_KEYS = [
  "filepath",
  "file_path",
  "path",
  "dirpath",
  "url",
  "pattern",
  "query",
];

/**
 * The approval prompt. Options mirror the CLI exactly: allow once,
 * allow for this session, always (writes a rule to settings), deny and
 * let the model continue, or deny and stop the turn. Preview fragments
 * (diff / hook reason) and the escalation reason render above the
 * buttons; number keys 1-5 answer while the prompt is mounted and the
 * user is not typing in an editable element (audit #16: the card must
 * not steal focus or turn composer digits into approvals). With
 * several prompts mounted, only the focused/current card answers a
 * digit (audit round2: one keypress must not approve them all).
 */
export function ToolPermissionActions({
  toolCallId,
}: ToolPermissionActionsProps) {
  const dispatch = useAppDispatch();
  const toolCallState = useAppSelector((store) =>
    findToolCallById(store.session.history, toolCallId),
  );

  const toolName = toolCallState?.toolCall?.function?.name;
  const toolArgs = (toolCallState?.parsedArgs ?? {}) as Record<string, unknown>;
  // Keep the prompt honest: session/always only make sense when the call
  // can actually be scoped. These mirror the core approval store and
  // generatePolicyRule; unsupported choices are disabled, not silent no-ops.
  const canRememberSession =
    !toolName ||
    ["Bash", "Edit", "MultiEdit", "Write", "Delete", "NotebookEdit"].includes(
      toolName,
    );
  const nonEmpty = (value: unknown): boolean =>
    typeof value === "string" && value.trim() !== "";
  const canPersistAlways =
    !toolName ||
    NON_SCOPED_SAFE_TOOLS.has(toolName) ||
    (toolName === "Bash"
      ? nonEmpty(toolArgs.command)
      : toolName === "ApplyPatch"
        ? typeof toolArgs.patch === "string" &&
          /\*\*\* (?:Update|Add|Delete) File:/.test(toolArgs.patch)
        : SCOPED_ARGUMENT_KEYS.some((key) => nonEmpty(toolArgs[key])));
  const actions = [
    () => void dispatch(approveToolCall({ toolCallId, decision: "once" })),
    () =>
      canRememberSession &&
      void dispatch(approveToolCall({ toolCallId, decision: "session" })),
    () =>
      canPersistAlways &&
      void dispatch(
        approveToolCall({ toolCallId, always: true, decision: "always" }),
      ),
    () => void dispatch(denyToolCall({ toolCallId })),
    () => void dispatch(denyToolCall({ toolCallId, stopStream: true })),
  ];

  useEffect(() => {
    // No autofocus: mounting a prompt must not yank the caret out of
    // the composer. Number keys are guarded so digits typed into any
    // input/contenteditable are text, never an approval, and scoped to
    // this card so one digit cannot answer every mounted prompt.
    const unregister = registerPermissionCard(toolCallId);
    const handleKeyDown = (e: KeyboardEvent) => {
      const index = permissionActionIndexForCard(
        toolCallId,
        e,
        document.activeElement,
      );
      if (index >= 0) {
        e.preventDefault();
        actions[index]();
      }
    };
    document.addEventListener("keydown", handleKeyDown);
    return () => {
      document.removeEventListener("keydown", handleKeyDown);
      unregister();
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [toolCallId]);

  const preview = toolCallState?.permissionPreview;
  const escalationReason = toolCallState?.permissionEscalationReason;

  return (
    <div data-permission-card-id={toolCallId}>
      {escalationReason && (
        <div className="agent-permission-reason">{escalationReason}</div>
      )}
      {preview && preview.length > 0 && (
        <pre className="agent-permission-preview">
          {preview.map((fragment) => fragment.content).join("\n")}
        </pre>
      )}
      <div className="agent-permission-bar">
        <button
          type="button"
          className="agent-permission-action"
          data-kind="allow"
          onClick={actions[0]}
        >
          <CheckIcon className="h-3 w-3" />
          Allow once
        </button>
        <button
          type="button"
          className="agent-permission-action"
          data-kind="session"
          disabled={!canRememberSession}
          title={
            canRememberSession
              ? undefined
              : "This tool's calls cannot be safely scoped for the session; approve once or deny."
          }
          onClick={actions[1]}
        >
          <ClockIcon className="h-3 w-3" />
          This session
        </button>
        <button
          type="button"
          className="agent-permission-action"
          data-kind="always"
          disabled={!canPersistAlways}
          title={
            canPersistAlways
              ? undefined
              : "This call has no safe scope to save as a permanent rule; approve once or deny."
          }
          onClick={actions[2]}
        >
          <CheckBadgeIcon className="h-3 w-3" />
          Always (save rule)
        </button>
        <button
          type="button"
          className="agent-permission-action"
          data-kind="deny"
          onClick={actions[3]}
        >
          <XMarkIcon className="h-3 w-3" />
          Deny
        </button>
        <button
          type="button"
          className="agent-permission-action"
          data-kind="deny-stop"
          onClick={actions[4]}
        >
          <StopCircleIcon className="h-3 w-3" />
          Deny &amp; stop
        </button>
      </div>
    </div>
  );
}

import {
  XMarkIcon,
  CheckIcon,
  CheckBadgeIcon,
  ClockIcon,
  StopCircleIcon,
} from "@heroicons/react/24/outline";
import { useEffect, useRef } from "react";
import { useAppDispatch, useAppSelector } from "../../../redux/hooks";
import {
  approveToolCall,
  denyToolCall,
} from "../../../redux/thunks/resolveToolPermission";
import { findToolCallById } from "../../../redux/util";

interface ToolPermissionActionsProps {
  toolCallId: string;
}

/**
 * The approval prompt. Options mirror the CLI exactly: allow once,
 * allow for this session, always (writes a rule to settings), deny and
 * let the model continue, or deny and stop the turn. Preview fragments
 * (diff / hook reason) and the escalation reason render above the
 * buttons; number keys 1-5 answer while the prompt is mounted.
 */
export function ToolPermissionActions({
  toolCallId,
}: ToolPermissionActionsProps) {
  const dispatch = useAppDispatch();
  const toolCallState = useAppSelector((store) =>
    findToolCallById(store.session.history, toolCallId),
  );
  const firstButtonRef = useRef<HTMLButtonElement>(null);

  const actions = [
    () => void dispatch(approveToolCall({ toolCallId, decision: "once" })),
    () => void dispatch(approveToolCall({ toolCallId, decision: "session" })),
    () =>
      void dispatch(
        approveToolCall({ toolCallId, always: true, decision: "always" }),
      ),
    () => void dispatch(denyToolCall({ toolCallId })),
    () => void dispatch(denyToolCall({ toolCallId, stopStream: true })),
  ];

  useEffect(() => {
    firstButtonRef.current?.focus();
    const handleKeyDown = (e: KeyboardEvent) => {
      const index = ["1", "2", "3", "4", "5"].indexOf(e.key);
      if (index >= 0 && !e.metaKey && !e.ctrlKey && !e.altKey) {
        e.preventDefault();
        actions[index]();
      }
    };
    document.addEventListener("keydown", handleKeyDown);
    return () => document.removeEventListener("keydown", handleKeyDown);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [toolCallId]);

  const preview = toolCallState?.permissionPreview;
  const escalationReason = toolCallState?.permissionEscalationReason;

  return (
    <div>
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
          ref={firstButtonRef}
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
          onClick={actions[1]}
        >
          <ClockIcon className="h-3 w-3" />
          This session
        </button>
        <button
          type="button"
          className="agent-permission-action"
          data-kind="always"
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

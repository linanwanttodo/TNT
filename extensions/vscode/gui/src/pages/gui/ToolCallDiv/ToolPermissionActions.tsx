import {
  XMarkIcon,
  CheckIcon,
  CheckBadgeIcon,
} from "@heroicons/react/24/outline";
import { useAppDispatch } from "../../../redux/hooks";
import {
  approveToolCall,
  denyToolCall,
} from "../../../redux/thunks/resolveToolPermission";

interface ToolPermissionActionsProps {
  toolCallId: string;
}

export function ToolPermissionActions({
  toolCallId,
}: ToolPermissionActionsProps) {
  const dispatch = useAppDispatch();

  return (
    <div className="agent-permission-bar">
      <button
        type="button"
        className="agent-permission-action"
        data-kind="allow"
        onClick={() => void dispatch(approveToolCall({ toolCallId }))}
      >
        <CheckIcon className="h-3 w-3" />
        Allow
      </button>
      <button
        type="button"
        className="agent-permission-action"
        data-kind="always"
        onClick={() =>
          void dispatch(approveToolCall({ toolCallId, always: true }))
        }
      >
        <CheckBadgeIcon className="h-3 w-3" />
        Always
      </button>
      <button
        type="button"
        className="agent-permission-action"
        data-kind="deny"
        onClick={() => void dispatch(denyToolCall({ toolCallId }))}
      >
        <XMarkIcon className="h-3 w-3" />
        Deny
      </button>
    </div>
  );
}

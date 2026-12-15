import { ChevronRightIcon } from "@heroicons/react/24/outline";
import { ToolCallState } from "core";
import { EditedFile } from "../../../util/collectEditedFiles";
import { getGroupSummary } from "./utils";

interface GroupedToolCallHeaderProps {
  toolCallStates: ToolCallState[];
  editedFiles?: EditedFile[];
  open: boolean;
  onToggle: () => void;
}

export function GroupedToolCallHeader({
  toolCallStates,
  editedFiles = [],
  open,
  onToggle,
}: GroupedToolCallHeaderProps) {
  return (
    <button
      type="button"
      className="agent-group-header"
      data-testid="performing-actions"
      aria-expanded={open}
      onClick={onToggle}
    >
      <span>{getGroupSummary(toolCallStates, editedFiles)}</span>
      <ChevronRightIcon
        className={`agent-group-chevron ${open ? "agent-group-chevron-open" : ""}`}
        aria-hidden="true"
      />
    </button>
  );
}

import { ChevronDownIcon, ChevronRightIcon } from "@heroicons/react/24/outline";
import { renderChatMessage } from "core/util/messageContent";
import { useMemo, useState } from "react";
import { useAppSelector } from "../../redux/hooks";

/**
 * Port of Cline's TaskHeader: a compact card above the message list that shows
 * the current task (the first user message) and, underneath it, the context
 * window bar. The card can be collapsed to a single line.
 */
export function TaskHeader() {
  const [expanded, setExpanded] = useState(true);
  const history = useAppSelector((state) => state.session.history);
  const title = useAppSelector((state) => state.session.title);

  const taskText = useMemo(() => {
    const firstUser = history.find((item) => item.message.role === "user");
    const text = firstUser ? renderChatMessage(firstUser.message) : "";
    const trimmed = text.trim();
    if (trimmed) {
      return trimmed;
    }
    return title?.trim() ? title.trim() : "Task";
  }, [history, title]);

  return (
    <div className="agent-task-header">
      <div className="agent-task-card">
        <div className="agent-task-head">
          <span
            className="agent-task-text"
            data-expanded={expanded ? "true" : "false"}
            title={taskText}
          >
            {taskText}
          </span>
          <button
            type="button"
            className="agent-task-toggle"
            aria-label={expanded ? "Collapse task" : "Expand task"}
            onClick={() => setExpanded((value) => !value)}
          >
            {expanded ? (
              <ChevronDownIcon className="h-3 w-3" />
            ) : (
              <ChevronRightIcon className="h-3 w-3" />
            )}
          </button>
        </div>
      </div>
    </div>
  );
}

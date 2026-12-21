import {
  CheckCircleIcon,
  ChevronDownIcon,
  QueueListIcon,
} from "@heroicons/react/24/outline";
import { ToolCallState } from "core";
import { useState } from "react";
import { useTranslation } from "../../../i18n";
import Spinner from "../../../components/gui/Spinner";
import { latestTodoDetails, stripTodoPayload } from "./todoPayload";

/**
 * The Todo tool call as a checklist card: progress in the header, one row
 * per item, collapsible. The list comes from the `tnt-todo:` payload in
 * the tool result; before the result lands (or if the payload is
 * malformed) the card degrades to the call's own summary text and never
 * shows raw payload JSON.
 */
export function TodoToolCard({
  toolCallState,
}: {
  toolCallState: ToolCallState;
}) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(true);

  const contents = (toolCallState.output ?? [])
    .filter((item) => !item.hidden)
    .map((item) => item.content);
  const details = latestTodoDetails(contents);
  const isActive =
    toolCallState.status === "calling" ||
    toolCallState.status === "generating" ||
    toolCallState.status === "generated";

  if (!details) {
    // No parseable payload yet: show what the call is doing, from its
    // args while it runs and from the stripped result text afterwards.
    const args = toolCallState.parsedArgs ?? {};
    const summary =
      contents.map(stripTodoPayload).find((text) => text.trim()) ??
      (args.action === "add" && typeof args.text === "string"
        ? args.text
        : undefined);
    return (
      <div className="agent-todo-card" data-testid="todo-card">
        <div className="agent-todo-head">
          <QueueListIcon className="agent-todo-icon" aria-hidden="true" />
          <span className="agent-todo-title">{t("tool.todo")}</span>
          {summary && <span className="agent-todo-summary">{summary}</span>}
          {isActive && <Spinner />}
        </div>
      </div>
    );
  }

  const doneCount = details.todos.filter((todo) => todo.done).length;
  const total = details.todos.length;

  return (
    <div className="agent-todo-card" data-testid="todo-card">
      <button
        type="button"
        className="agent-todo-head agent-todo-toggle"
        aria-expanded={open}
        aria-label={open ? t("tool.todoCollapse") : t("tool.todoExpand")}
        onClick={() => setOpen((value) => !value)}
      >
        <QueueListIcon className="agent-todo-icon" aria-hidden="true" />
        <span className="agent-todo-title">{t("tool.todo")}</span>
        <span className="agent-todo-progress">
          {doneCount}/{total}
        </span>
        {total > 0 && (
          <span
            className="agent-todo-progressbar"
            role="progressbar"
            aria-valuemin={0}
            aria-valuemax={total}
            aria-valuenow={doneCount}
          >
            <span
              className="agent-todo-progressfill"
              style={{ width: `${(doneCount / total) * 100}%` }}
            />
          </span>
        )}
        {isActive && <Spinner />}
        <ChevronDownIcon
          className="agent-todo-chevron"
          data-open={open}
          aria-hidden="true"
        />
      </button>
      {open && (
        <div className="agent-todo-body">
          {total === 0 ? (
            <div className="agent-todo-empty">{t("tool.todoEmpty")}</div>
          ) : (
            <ul className="agent-todo-list">
              {details.todos.map((todo) => (
                <li
                  key={todo.id}
                  className="agent-todo-item"
                  data-done={todo.done}
                >
                  {todo.done ? (
                    <CheckCircleIcon
                      className="agent-todo-check"
                      aria-hidden="true"
                    />
                  ) : (
                    <span className="agent-todo-circle" aria-hidden="true" />
                  )}
                  <span className="agent-todo-text">{todo.text}</span>
                </li>
              ))}
            </ul>
          )}
          {details.error && (
            <div className="agent-todo-error">{details.error}</div>
          )}
        </div>
      )}
    </div>
  );
}

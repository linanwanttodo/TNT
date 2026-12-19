/**
 * The Todo tool carries its list in the tool result: human-readable text,
 * then a `tnt-todo:` marker followed by one JSON payload
 * `{ action, todos: [{ id, text, done }], nextId, error? }`
 * (see extensions/cli/src/tools/todo.ts). The GUI renders the payload as a
 * checklist and must never leak the raw JSON into the transcript, so every
 * display path strips the marker tail even when the payload is malformed.
 */

export interface TodoItem {
  id: number;
  text: string;
  done: boolean;
}

export interface TodoDetails {
  action: "list" | "add" | "toggle" | "clear";
  todos: TodoItem[];
  nextId: number;
  error?: string;
}

const DETAILS_PREFIX = "tnt-todo:";

const ACTIONS = new Set(["list", "add", "toggle", "clear"]);

function isTodoItem(value: unknown): value is TodoItem {
  if (typeof value !== "object" || value === null) {
    return false;
  }
  const record = value as Record<string, unknown>;
  return (
    typeof record.id === "number" &&
    typeof record.text === "string" &&
    typeof record.done === "boolean"
  );
}

/**
 * Parses the payload out of one tool-result text. Returns undefined when
 * there is no marker or the payload does not match the documented shape;
 * callers degrade to showing the stripped text instead of crashing.
 */
export function parseTodoPayload(
  content: unknown,
): TodoDetails | undefined {
  if (typeof content !== "string") {
    return undefined;
  }
  const markerIndex = content.indexOf(DETAILS_PREFIX);
  if (markerIndex === -1) {
    return undefined;
  }
  try {
    const parsed = JSON.parse(
      content.slice(markerIndex + DETAILS_PREFIX.length).trim(),
    ) as Record<string, unknown>;
    if (
      typeof parsed !== "object" ||
      parsed === null ||
      typeof parsed.action !== "string" ||
      !ACTIONS.has(parsed.action) ||
      !Array.isArray(parsed.todos) ||
      !parsed.todos.every(isTodoItem)
    ) {
      return undefined;
    }
    return {
      action: parsed.action as TodoDetails["action"],
      todos: parsed.todos as TodoItem[],
      nextId: typeof parsed.nextId === "number" ? parsed.nextId : 1,
      ...(typeof parsed.error === "string" ? { error: parsed.error } : {}),
    };
  } catch {
    return undefined;
  }
}

/** The latest parseable payload across a tool call's output items. */
export function latestTodoDetails(
  contents: Array<string | undefined>,
): TodoDetails | undefined {
  let latest: TodoDetails | undefined;
  for (const content of contents) {
    const details = parseTodoPayload(content);
    if (details) {
      latest = details;
    }
  }
  return latest;
}

/** Display text with any `tnt-todo:` payload tail removed. */
export function stripTodoPayload(content: string): string {
  const markerIndex = content.indexOf(DETAILS_PREFIX);
  if (markerIndex === -1) {
    return content;
  }
  return content.slice(0, markerIndex).trimEnd();
}

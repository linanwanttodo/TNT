import type { ChatHistoryItem, ChatMessage, ToolCallState } from "core";
import type { AgentEvent } from "core/protocol/agentEvents";
import { v4 as uuidv4 } from "uuid";

export type ProjectedHistoryItem = ChatHistoryItem & {
  message: ChatMessage & { id: string };
};

function assistantIndex(history: ProjectedHistoryItem[]): number {
  const last = history.length - 1;
  if (last >= 0 && history[last].message.role === "assistant") {
    return last;
  }
  return -1;
}

/**
 * A thought ends when the model starts answering or calling tools; stamping
 * `endAt` then (instead of at turn end) keeps the aggregate line's
 * "Thought for …" honest instead of charging tool time to thinking.
 */
function closeReasoning(item: ProjectedHistoryItem, timestamp: number): void {
  if (item.reasoning && !item.reasoning.endAt) {
    item.reasoning = { ...item.reasoning, active: false, endAt: timestamp };
  }
}

function withAssistant(
  history: ProjectedHistoryItem[],
  update: (item: ProjectedHistoryItem) => void,
): ProjectedHistoryItem[] {
  const next = [...history];
  const index = assistantIndex(next);
  if (index >= 0) {
    const item = {
      ...next[index],
      message: { ...next[index].message },
    } as ProjectedHistoryItem;
    update(item);
    next[index] = item;
    return next;
  }
  const item: ProjectedHistoryItem = {
    message: { role: "assistant", content: "", id: uuidv4() },
    contextItems: [],
  };
  update(item);
  next.push(item);
  return next;
}

function upsertToolCall(
  item: ProjectedHistoryItem,
  event: Extract<
    AgentEvent,
    { type: "tool.started" | "tool.updated" | "tool.finished" }
  >,
  update: (state: ToolCallState) => void,
): void {
  const states = item.toolCallStates ? [...item.toolCallStates] : [];
  const args = "args" in event ? event.args : undefined;
  const makeState = (): ToolCallState => {
    const id = event.toolCallId ?? uuidv4();
    return {
      toolCallId: id,
      toolCall: {
        id,
        type: "function",
        function: {
          name: event.toolName,
          arguments: JSON.stringify(args ?? {}),
        },
      },
      status: "generated",
      parsedArgs: args ?? {},
    } as ToolCallState;
  };

  // A composite tool's inner calls nest under their parent row instead of
  // flattening into the transcript: the aggregation line stays one row and
  // the script's call detail expands beneath it.
  if (event.parentToolCallId) {
    const parentIndex = states.findIndex(
      (candidate) => candidate.toolCallId === event.parentToolCallId,
    );
    if (parentIndex >= 0) {
      const parent = { ...states[parentIndex] };
      const children = parent.childToolCallStates
        ? [...parent.childToolCallStates]
        : [];
      const childIndex = event.toolCallId
        ? children.findIndex(
            (candidate) => candidate.toolCallId === event.toolCallId,
          )
        : -1;
      const child = childIndex >= 0 ? { ...children[childIndex] } : makeState();
      if (childIndex >= 0) {
        children[childIndex] = child;
      } else {
        children.push(child);
      }
      update(child);
      parent.childToolCallStates = children;
      states[parentIndex] = parent;
      item.toolCallStates = states;
      return;
    }
    // Parent not projected yet (event order): fall through to a top-level
    // row rather than dropping the call.
  }

  let state = event.toolCallId
    ? states.find((candidate) => candidate.toolCallId === event.toolCallId)
    : undefined;
  if (!state) {
    state = makeState();
    states.push(state);
  }
  update(state);
  item.toolCallStates = states;
}

/**
 * Projects engine events onto the webview's message list while a turn runs.
 * The persisted session the engine writes when the turn settles is the
 * authoritative copy; this keeps the live transcript readable in the meantime.
 */
export function projectEngineEvent(
  history: ProjectedHistoryItem[],
  event: AgentEvent,
): ProjectedHistoryItem[] {
  switch (event.type) {
    case "content.delta":
      return withAssistant(history, (item) => {
        closeReasoning(item, event.timestamp);
        const content = item.message.content;
        item.message = {
          ...item.message,
          content: (typeof content === "string" ? content : "") + event.delta,
        };
      });

    case "reasoning.delta":
      return withAssistant(history, (item) => {
        const previous = item.reasoning;
        item.reasoning = {
          active: true,
          text: (previous?.text ?? "") + event.delta,
          startAt: previous?.startAt ?? event.timestamp,
        };
      });

    case "tool.started":
      return withAssistant(history, (item) => {
        closeReasoning(item, event.timestamp);
        upsertToolCall(item, event, (state) => {
          state.status = "generating";
        });
      });

    case "tool.updated":
      return withAssistant(history, (item) => {
        upsertToolCall(item, event, (state) => {
          state.status = event.status;
        });
      });

    case "tool.finished":
      return withAssistant(history, (item) => {
        upsertToolCall(item, event, (state) => {
          state.status = event.status;
          if (event.result !== undefined) {
            state.output = [
              {
                name: "Tool Result",
                description: "Tool execution result",
                content: event.result,
              },
            ];
          }
        });
      });

    case "permission.requested":
      return withAssistant(history, (item) => {
        closeReasoning(item, event.timestamp);
        upsertToolCall(
          item,
          {
            ...event,
            type: "tool.started",
          } as Extract<AgentEvent, { type: "tool.started" }>,
          (state) => {
            state.status = "generated";
            state.policy = "allowedWithPermission";
            state.permissionRequestId = event.requestId;
            if (Array.isArray(event.preview)) {
              state.permissionPreview =
                event.preview as typeof state.permissionPreview;
            }
            state.permissionEscalationReason = event.escalationReason;
            if (event.toolArgs && typeof event.toolArgs === "object") {
              state.parsedArgs = event.toolArgs;
            }
          },
        );
      });

    case "permission.resolved":
      return withAssistant(history, (item) => {
        const state =
          item.toolCallStates?.find(
            (candidate) => candidate.permissionRequestId === event.requestId,
          ) ??
          item.toolCallStates
            ?.flatMap((candidate) => candidate.childToolCallStates ?? [])
            .find(
              (candidate) => candidate.permissionRequestId === event.requestId,
            );
        if (!state) return;
        state.permissionRequestId = undefined;
        if (!event.approved && state.status === "generated") {
          state.status = "canceled";
          state.output = [
            {
              name: "Permission denied",
              description: event.timedOut
                ? "The permission request timed out"
                : event.aborted
                  ? "The permission request was cancelled"
                  : "The user denied this tool call",
              content: event.timedOut
                ? "Permission request timed out unanswered."
                : event.aborted
                  ? "Permission request cancelled."
                  : "The user denied this tool call.",
            },
          ];
        }
      });

    case "turn.completed":
    case "turn.failed":
    case "turn.interrupted":
      return history.map((item) => {
        if (!item.reasoning || item.reasoning.endAt) return item;
        return {
          ...item,
          reasoning: {
            ...item.reasoning,
            active: false,
            endAt: event.timestamp,
          },
        };
      });

    default:
      return history;
  }
}

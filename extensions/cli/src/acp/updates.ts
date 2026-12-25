import fs from "fs";

import * as acp from "@agentclientprotocol/sdk";
import type { AgentEvent } from "core/protocol/agentEvents.js";

const TOOL_KINDS: Record<string, acp.ToolKind> = {
  Read: "read",
  View: "read",
  Edit: "edit",
  MultiEdit: "edit",
  Write: "edit",
  ApplyPatch: "edit",
  CreateNewFile: "edit",
  Bash: "execute",
  RunTerminalCommand: "execute",
  Search: "search",
  Glob: "search",
  Grep: "search",
  CodebaseSearch: "search",
  AstSearch: "search",
  ListFiles: "search",
  FindSymbol: "search",
  Fetch: "fetch",
  WebSearch: "fetch",
  Delete: "delete",
  Move: "move",
  Task: "think",
  Think: "think",
};

export function toolKind(toolName: string): acp.ToolKind {
  return TOOL_KINDS[toolName] ?? "other";
}

export function toolTitle(toolName: string, args: unknown): string {
  if (args && typeof args === "object") {
    const record = args as Record<string, unknown>;
    for (const key of ["file_path", "filepath", "path", "pattern", "command"]) {
      const value = record[key];
      if (typeof value === "string" && value.trim()) {
        return `${toolName}: ${value.trim().slice(0, 120)}`;
      }
    }
  }
  return toolName;
}

function toolStatus(status: string): acp.ToolCallStatus {
  switch (status) {
    case "done":
      return "completed";
    case "errored":
    case "canceled":
      return "failed";
    case "generated":
    case "generating":
    case "calling":
      return "in_progress";
    default:
      return "pending";
  }
}

function resultContent(result: string): acp.ToolCallContent[] {
  const text =
    result.length > 20_000 ? `${result.slice(0, 20_000)}\n…` : result;
  return [
    {
      type: "content",
      content: { type: "text", text },
    },
  ];
}

interface TodoPayload {
  todos?: Array<{ text?: unknown; done?: unknown }>;
}

export interface PlanTodo {
  text: string;
  done: boolean;
}

export function planUpdateFromTodos(
  todos: ReadonlyArray<PlanTodo>,
): acp.SessionUpdate {
  return {
    sessionUpdate: "plan",
    entries: todos.map((todo) => ({
      content: todo.text,
      priority: "medium",
      status: todo.done ? "completed" : "pending",
    })),
  };
}

/**
 * The Todo tool carries its whole list in every result, so one finished call is
 * enough to send ACP the complete plan it replaces atomically.
 */
export function planUpdateFromTodoResult(
  result: string,
): acp.SessionUpdate | null {
  const marker = "tnt-todo:";
  const at = result.lastIndexOf(marker);
  if (at === -1) return null;

  try {
    const details = JSON.parse(result.slice(at + marker.length)) as TodoPayload;
    if (!Array.isArray(details.todos)) return null;
    return planUpdateFromTodos(
      details.todos.flatMap((todo) =>
        typeof todo?.text === "string"
          ? [{ text: todo.text, done: Boolean(todo.done) }]
          : [],
      ),
    );
  } catch {
    return null;
  }
}

/** Context occupancy and session cost; absent figures stay absent. */
export interface SessionUsageTotals {
  promptTokens: number;
  completionTokens: number;
  totalCost: number;
  promptTokensDetails?: {
    cachedTokens?: number;
    cacheWriteTokens?: number;
  };
  unpricedRequests?: number;
}

export interface AcpUsagePayload {
  totalTokens: number;
  inputTokens: number;
  outputTokens: number;
  cachedReadTokens: number;
  cachedWriteTokens: number;
}

function finite(value: unknown): number {
  return typeof value === "number" && Number.isFinite(value) && value > 0
    ? value
    : 0;
}

/** Cumulative session token totals in the shape ACP clients read. */
export function acpUsagePayload(usage: SessionUsageTotals): AcpUsagePayload {
  const inputTokens = finite(usage.promptTokens);
  const outputTokens = finite(usage.completionTokens);
  return {
    totalTokens: inputTokens + outputTokens,
    inputTokens,
    outputTokens,
    cachedReadTokens: finite(usage.promptTokensDetails?.cachedTokens),
    cachedWriteTokens: finite(usage.promptTokensDetails?.cacheWriteTokens),
  };
}

export function usageUpdate(
  used: number,
  size: number,
  cost: number,
  sessionUsage?: SessionUsageTotals,
): acp.SessionUpdate | null {
  if (
    !Number.isFinite(used) ||
    !Number.isFinite(size) ||
    used <= 0 ||
    size <= 0
  ) {
    return null;
  }
  const payload = sessionUsage ? acpUsagePayload(sessionUsage) : undefined;
  return {
    sessionUpdate: "usage_update",
    used,
    size,
    ...(Number.isFinite(cost) && cost > 0
      ? { cost: { amount: cost, currency: "USD" } }
      : {}),
    ...(payload
      ? {
          _meta: {
            tnt: {
              usage: payload,
              currency: "USD",
              estimated: (sessionUsage?.unpricedRequests ?? 0) > 0,
            },
          },
        }
      : {}),
  };
}

export interface UpdateOptions {
  /** The client advertised live notices. */
  notices: boolean;
  /** The client advertised ID-addressed compaction updates. */
  compaction: boolean;
  /**
   * Pre-edit snapshots per tool call, so a finished edit can publish the
   * standard ACP diff content (`oldText`/`newText`) for in-editor apply.
   */
  editSnapshots?: Map<
    string,
    { path: string; oldText: string | null; toolName: string }
  >;
}

const EDIT_PATH_KEYS = ["file_path", "filepath", "path"];

function editPathOf(toolName: string, args: unknown): string | null {
  if (toolKind(toolName) !== "edit" || !args || typeof args !== "object") {
    return null;
  }
  const record = args as Record<string, unknown>;
  for (const key of EDIT_PATH_KEYS) {
    const value = record[key];
    if (typeof value === "string" && value.trim() && !/[\r\n]/.test(value)) {
      return value.trim();
    }
  }
  return null;
}

function readFileText(path: string): string | null {
  try {
    return fs.readFileSync(path, "utf8");
  } catch {
    return null;
  }
}

let editSequence = 0;

function editMeta(
  editId: string,
  path: string,
  phase: "begin" | "segment" | "end",
  toolName: string,
): Record<string, unknown> {
  return {
    tnt: {
      edit: { editId, path, phase, tool: toolName, seq: ++editSequence },
    },
  };
}

/**
 * A mid-generation snapshot of one file being edited. The ACP client renders
 * it in the open editor; the last snapshot of a tool call is superseded by the
 * final diff on tool_call_update, so this only needs the text built so far.
 */
export function editSegmentUpdate(options: {
  editId: string;
  path: string;
  oldText?: string | null;
  newText: string;
  toolName: string;
}): acp.SessionUpdate {
  return {
    sessionUpdate: "tool_call_update",
    toolCallId: options.editId,
    name: options.toolName,
    status: "in_progress",
    content: [
      {
        type: "diff",
        path: options.path,
        ...(options.oldText === null || options.oldText === undefined
          ? {}
          : { oldText: options.oldText }),
        newText: options.newText,
      } as acp.ToolCallContent,
    ],
    _meta: editMeta(options.editId, options.path, "segment", options.toolName),
  } as acp.SessionUpdate;
}

/**
 * The engine's event vocabulary is the only input here. A surface may drop an
 * event it cannot express; it must not invent state the engine did not send.
 */
export function eventToUpdate(
  event: AgentEvent,
  options: UpdateOptions,
): acp.SessionUpdate | null {
  switch (event.type) {
    case "content.delta":
      return {
        sessionUpdate: "agent_message_chunk",
        content: { type: "text", text: event.delta },
      };
    case "reasoning.delta":
      return {
        sessionUpdate: "agent_thought_chunk",
        content: { type: "text", text: event.delta },
      };
    case "tool.started": {
      const toolCallId = event.toolCallId ?? `tool-${event.seq}`;
      const editPath = editPathOf(event.toolName, event.args);
      const snapshots = options.editSnapshots;
      if (editPath && snapshots) {
        snapshots.set(toolCallId, {
          path: editPath,
          oldText: readFileText(editPath),
          toolName: event.toolName,
        });
      }
      return {
        sessionUpdate: "tool_call",
        toolCallId,
        title: toolTitle(event.toolName, event.args),
        name: event.toolName,
        kind: toolKind(event.toolName),
        status: "in_progress",
        rawInput: event.args,
        ...(editPath && snapshots
          ? { _meta: editMeta(toolCallId, editPath, "begin", event.toolName) }
          : {}),
      };
    }
    case "tool.updated":
      // The start and finish events already carry the lifecycle ACP renders;
      // forwarding every intermediate status would duplicate the same call.
      return null;
    case "tool.finished": {
      if (!event.toolCallId) return null;
      const snapshots = options.editSnapshots;
      const snapshot = snapshots?.get(event.toolCallId);
      let content = event.result ? resultContent(event.result) : null;
      let meta: Record<string, unknown> | undefined;
      if (snapshot && snapshots) {
        snapshots.delete(event.toolCallId);
        const newText = readFileText(snapshot.path);
        meta = editMeta(
          event.toolCallId,
          snapshot.path,
          "end",
          snapshot.toolName,
        );
        if (newText !== null) {
          content = [
            ...(content ?? []),
            {
              type: "diff",
              path: snapshot.path,
              ...(snapshot.oldText === null
                ? {}
                : { oldText: snapshot.oldText }),
              newText,
            } as acp.ToolCallContent,
          ];
        }
      }
      return {
        sessionUpdate: "tool_call_update",
        toolCallId: event.toolCallId,
        name: event.toolName,
        status: toolStatus(event.status),
        content,
        ...(meta ? { _meta: meta } : {}),
      };
    }
    case "notice":
      if (!options.notices) return null;
      return {
        sessionUpdate: "notice",
        severity: "info",
        title: event.message,
      };
    case "compaction.started":
      if (!options.compaction) return null;
      return {
        sessionUpdate: "compaction_update",
        compactionId: event.turnId,
        status: "in_progress",
      };
    case "compaction.finished":
      if (!options.compaction) return null;
      return {
        sessionUpdate: "compaction_update",
        compactionId: event.turnId,
        status: "completed",
      };
    default:
      return null;
  }
}

export async function sendUpdate(
  client: acp.AgentContext,
  sessionId: string,
  update: acp.SessionUpdate,
): Promise<void> {
  await client.notify(acp.methods.client.session.update, {
    sessionId,
    update,
  });
}

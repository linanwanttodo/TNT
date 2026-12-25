/**
 * Pure mapping from ACP `session/update` payloads to TNT `AgentEventInput`s.
 *
 * Design: `config_option_update` and `current_mode_update` do not produce
 * agent events; they are returned as kernel-state fields on the result so
 * the host can forward them to the GUI as `acp/kernelStateChanged`. Every
 * other update type maps to events, and anything unrecognized maps to a
 * `notice` naming the unmapped type — updates are never silently dropped
 * (the one exception is `user_message_chunk`, see below).
 *
 * Input is untrusted agent output, so this module validates defensively
 * instead of trusting the wire types.
 */

import type {
  AgentEditEvent,
  AgentEventInput,
  ToolStatusName,
} from "../protocol/agentEvents";
import type { AcpConfigOption, AcpSessionState } from "./types";

export interface MappedSessionUpdate {
  events: AgentEventInput[];
  /** Present when the update carried a fresh full config-option list. */
  configOptions?: AcpConfigOption[];
  /** Present when the update carried a new current mode id. */
  currentModeId?: string;
}

/** Stable tool-call id for the synthetic Plan card (one per turn). */
export const ACP_PLAN_TOOL_CALL_ID = "acp-plan";

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function asString(value: unknown): string | undefined {
  return typeof value === "string" ? value : undefined;
}

function notice(message: string): AgentEventInput {
  return { type: "notice", message };
}

/**
 * Text of a content block, or null when the block is not text. Callers turn
 * null into a notice naming the block type instead of dropping it.
 */
export function contentBlockText(block: unknown): string | null {
  if (!isRecord(block)) {
    return null;
  }
  if (block.type === "text" && typeof block.text === "string") {
    return block.text;
  }
  // Embedded text resources carry readable text; surface it as text.
  if (
    block.type === "resource" &&
    isRecord(block.resource) &&
    typeof block.resource.text === "string"
  ) {
    return block.resource.text;
  }
  return null;
}

function contentBlockTypeName(block: unknown): string {
  if (isRecord(block) && typeof block.type === "string") {
    return block.type;
  }
  return "unknown";
}

/** Flattens tool-call content (text / diff / terminal) into result text. */
export function toolCallContentToText(content: unknown): string {
  if (!Array.isArray(content)) {
    return "";
  }
  const parts: string[] = [];
  for (const item of content) {
    if (!isRecord(item)) {
      continue;
    }
    if (item.type === "content") {
      const text = contentBlockText(item.content);
      parts.push(
        text ??
          `[${contentBlockTypeName(item.content)} content not rendered by TNT]`,
      );
    } else if (item.type === "diff") {
      const path = asString(item.path) ?? "(unknown path)";
      const oldText = asString(item.oldText);
      const newText = asString(item.newText) ?? "";
      parts.push(
        [
          `Diff: ${path}`,
          oldText === undefined ? "(new file)" : `--- before\n${oldText}`,
          `+++ after\n${newText}`,
        ].join("\n"),
      );
    } else if (item.type === "terminal") {
      // TNT does not implement ACP terminals; say so rather than invent
      // output we never captured.
      parts.push(
        `[terminal output ${asString(item.terminalId) ?? ""} not captured: ` +
          `TNT does not implement ACP terminals]`,
      );
    } else {
      parts.push(`[unmapped tool content type: ${contentBlockTypeName(item)}]`);
    }
  }
  return parts.join("\n");
}

function rawOutputToText(rawOutput: unknown): string {
  if (rawOutput === undefined || rawOutput === null) {
    return "";
  }
  if (typeof rawOutput === "string") {
    return rawOutput;
  }
  try {
    return JSON.stringify(rawOutput, null, 2);
  } catch {
    return String(rawOutput);
  }
}

const TOOL_STATUS_MAP: Record<string, ToolStatusName> = {
  pending: "generated",
  in_progress: "calling",
  completed: "done",
  failed: "errored",
};

function toolNameOf(
  update: Record<string, unknown>,
  knownToolNames?: ReadonlyMap<string, string>,
): string {
  const toolCallId = asString(update.toolCallId);
  return (
    asString(update.name) ??
    asString(update.title) ??
    (toolCallId ? knownToolNames?.get(toolCallId) : undefined) ??
    toolCallId ??
    "tool"
  );
}

function diffEditOf(
  update: Record<string, unknown>,
  toolCallId: string | undefined,
  toolName: string,
): AgentEditEvent | undefined {
  const meta =
    isRecord(update._meta) && isRecord(update._meta.tnt)
      ? update._meta.tnt.edit
      : undefined;
  const content = Array.isArray(update.content) ? update.content : [];
  const diff = content.find(
    (item): item is Record<string, unknown> =>
      isRecord(item) && item.type === "diff" && typeof item.path === "string",
  );
  if (!isRecord(meta) && !diff) {
    return undefined;
  }
  const editId =
    (isRecord(meta) ? asString(meta.editId) : undefined) ?? toolCallId;
  const path =
    (isRecord(meta) ? asString(meta.path) : undefined) ??
    (diff ? asString(diff.path) : undefined);
  if (!editId || !path) {
    return undefined;
  }
  const phase = isRecord(meta) ? asString(meta.phase) : undefined;
  const editSeq =
    isRecord(meta) && typeof meta.seq === "number" ? meta.seq : undefined;
  return {
    editId,
    path,
    phase:
      phase === "begin" || phase === "segment" || phase === "end"
        ? phase
        : diff
          ? "end"
          : "begin",
    ...(diff
      ? {
          oldText: asString(diff.oldText) ?? null,
          newText: asString(diff.newText) ?? "",
        }
      : {}),
    toolName: (isRecord(meta) ? asString(meta.tool) : undefined) ?? toolName,
    ...(editSeq !== undefined ? { seq: editSeq } : {}),
  };
}

function mapToolCall(
  update: Record<string, unknown>,
  knownToolNames?: ReadonlyMap<string, string>,
): AgentEventInput[] {
  const toolCallId = asString(update.toolCallId);
  const toolName = toolNameOf(update, knownToolNames);
  const startedEdit = diffEditOf(update, toolCallId, toolName);
  const events: AgentEventInput[] = [
    {
      type: "tool.started",
      toolCallId,
      toolName,
      args: update.rawInput,
      ...(startedEdit ? { edit: startedEdit } : {}),
    },
  ];
  // Some agents announce an already-finished call in one update.
  const status = asString(update.status);
  if (status === "completed" || status === "failed") {
    const finishedEdit = diffEditOf(update, toolCallId, toolName);
    events.push({
      type: "tool.finished",
      toolCallId,
      toolName,
      args: update.rawInput,
      status: TOOL_STATUS_MAP[status],
      result:
        toolCallContentToText(update.content) ||
        rawOutputToText(update.rawOutput),
      ...(finishedEdit ? { edit: finishedEdit } : {}),
    });
  }
  return events;
}

function mapToolCallUpdate(
  update: Record<string, unknown>,
  knownToolNames?: ReadonlyMap<string, string>,
): AgentEventInput[] {
  const toolCallId = asString(update.toolCallId);
  const toolName = toolNameOf(update, knownToolNames);
  const status = asString(update.status);

  if (status === undefined) {
    // Content-only progress update with no status change.
    const text = toolCallContentToText(update.content);
    return text
      ? [
          {
            type: "tool.finished",
            toolCallId,
            toolName,
            args: update.rawInput,
            status: "calling",
            result: text,
          },
        ]
      : [];
  }

  const mapped = TOOL_STATUS_MAP[status];
  const progressEdit = diffEditOf(update, toolCallId, toolName);
  if (!mapped) {
    return [
      notice(
        `ACP tool call ${toolCallId ?? ""} reported unknown status ` +
          `"${status}"; treating it as still running.`,
      ),
      {
        type: "tool.updated",
        toolCallId,
        toolName,
        status: "calling",
        ...(progressEdit ? { edit: progressEdit } : {}),
      },
    ];
  }

  if (mapped === "done" || mapped === "errored") {
    return [
      {
        type: "tool.finished",
        toolCallId,
        toolName,
        args: update.rawInput,
        status: mapped,
        result:
          toolCallContentToText(update.content) ||
          rawOutputToText(update.rawOutput),
        ...(progressEdit ? { edit: progressEdit } : {}),
      },
    ];
  }
  return [
    {
      type: "tool.updated",
      toolCallId,
      toolName,
      status: mapped,
      ...(progressEdit ? { edit: progressEdit } : {}),
    },
  ];
}

function mapPlan(update: Record<string, unknown>): AgentEventInput[] {
  const entries = Array.isArray(update.entries) ? update.entries : [];
  const lines = entries.map((entry) => {
    if (!isRecord(entry)) {
      return "- (malformed plan entry)";
    }
    const mark =
      entry.status === "completed"
        ? "[x]"
        : entry.status === "in_progress"
          ? "[~]"
          : "[ ]";
    const priority = asString(entry.priority);
    return (
      `${mark} ${asString(entry.content) ?? ""}` +
      (priority ? ` (${priority})` : "")
    );
  });
  const result = lines.length > 0 ? lines.join("\n") : "(empty plan)";
  return [
    {
      type: "tool.started",
      toolCallId: ACP_PLAN_TOOL_CALL_ID,
      toolName: "Plan",
      args: { entries },
    },
    {
      type: "tool.finished",
      toolCallId: ACP_PLAN_TOOL_CALL_ID,
      toolName: "Plan",
      args: { entries },
      status: "done",
      result,
    },
  ];
}

/**
 * Validates and normalizes an agent-supplied config-option list into the
 * GUI contract shape. Malformed entries are skipped (agent output is
 * untrusted); a non-array top level yields an empty list.
 */
export function normalizeConfigOptions(raw: unknown): AcpConfigOption[] {
  if (!Array.isArray(raw)) {
    return [];
  }
  const out: AcpConfigOption[] = [];
  for (const entry of raw) {
    if (!isRecord(entry)) {
      continue;
    }
    const id = asString(entry.id);
    const name = asString(entry.name);
    if (!id || !name) {
      continue;
    }
    const category = typeof entry.category === "string" ? entry.category : null;
    const description =
      typeof entry.description === "string" ? entry.description : null;
    if (entry.type === "boolean") {
      if (typeof entry.currentValue !== "boolean") {
        continue;
      }
      out.push({
        type: "boolean",
        id,
        name,
        category,
        description,
        currentValue: entry.currentValue,
      });
    } else if (entry.type === "select") {
      const currentValue = asString(entry.currentValue);
      if (currentValue === undefined || !Array.isArray(entry.options)) {
        continue;
      }
      const options: Extract<AcpConfigOption, { type: "select" }>["options"] =
        [];
      for (const option of entry.options) {
        if (!isRecord(option)) {
          continue;
        }
        if (Array.isArray(option.options)) {
          // Select group: { group, name, options: [...] }
          const group = asString(option.group);
          const groupName = asString(option.name);
          if (!group || !groupName) {
            continue;
          }
          options.push({
            group,
            name: groupName,
            options: option.options.flatMap((inner) => {
              if (!isRecord(inner)) {
                return [];
              }
              const value = asString(inner.value);
              const innerName = asString(inner.name);
              if (value === undefined || !innerName) {
                return [];
              }
              return [
                {
                  value,
                  name: innerName,
                  description:
                    typeof inner.description === "string"
                      ? inner.description
                      : null,
                },
              ];
            }),
          });
        } else {
          const value = asString(option.value);
          const optionName = asString(option.name);
          if (value === undefined || !optionName) {
            continue;
          }
          options.push({
            value,
            name: optionName,
            description:
              typeof option.description === "string"
                ? option.description
                : null,
          });
        }
      }
      out.push({
        type: "select",
        id,
        name,
        category,
        description,
        currentValue,
        options,
      });
    }
    // Unknown option types are skipped; the GUI cannot render them.
  }
  return out;
}

/** Validates an agent-supplied mode state into the GUI contract shape. */
export function normalizeModes(raw: unknown): AcpSessionState["modes"] {
  if (!isRecord(raw)) {
    return null;
  }
  const currentModeId = asString(raw.currentModeId);
  if (!currentModeId || !Array.isArray(raw.availableModes)) {
    return null;
  }
  const availableModes = raw.availableModes.flatMap((mode) => {
    if (!isRecord(mode)) {
      return [];
    }
    const id = asString(mode.id);
    const name = asString(mode.name);
    if (!id || !name) {
      return [];
    }
    return [
      {
        id,
        name,
        description:
          typeof mode.description === "string" ? mode.description : null,
      },
    ];
  });
  return { currentModeId, availableModes };
}

function mapTextChunk(
  update: Record<string, unknown>,
  kind: "content" | "thought",
): MappedSessionUpdate {
  const text = contentBlockText(update.content);
  if (text !== null) {
    return {
      events: [
        kind === "content"
          ? { type: "content.delta", delta: text }
          : { type: "reasoning.delta", delta: text },
      ],
    };
  }
  return {
    events: [
      notice(
        `Agent sent a non-text ${kind} block ` +
          `(${contentBlockTypeName(update.content)}) that TNT ` +
          `does not render yet.`,
      ),
    ],
  };
}

function mapCurrentModeUpdate(
  update: Record<string, unknown>,
): MappedSessionUpdate {
  const currentModeId = asString(update.currentModeId);
  if (currentModeId) {
    return { events: [], currentModeId };
  }
  return {
    events: [notice("ACP current_mode_update carried no mode id; ignored.")],
  };
}

function mapAvailableCommandsUpdate(
  update: Record<string, unknown>,
): MappedSessionUpdate {
  const commands = Array.isArray(update.availableCommands)
    ? update.availableCommands
    : [];
  const names = commands.flatMap((command) =>
    isRecord(command) && typeof command.name === "string"
      ? [`/${command.name}`]
      : [],
  );
  return {
    events: [
      notice(
        names.length > 0
          ? `Agent commands available: ${names.join(", ")}`
          : "Agent reported no available commands.",
      ),
    ],
  };
}

function mapUsageUpdate(update: Record<string, unknown>): MappedSessionUpdate {
  const used = typeof update.used === "number" ? update.used : undefined;
  const size = typeof update.size === "number" ? update.size : undefined;
  const cost =
    isRecord(update.cost) &&
    typeof update.cost.amount === "number" &&
    typeof update.cost.currency === "string"
      ? `, cost ${update.cost.amount} ${update.cost.currency}`
      : "";
  return {
    events: [
      notice(
        used !== undefined && size !== undefined
          ? `Context usage: ${used}/${size} tokens${cost}.`
          : `Agent reported context usage${cost}.`,
      ),
    ],
  };
}

function mapSessionInfoUpdate(
  update: Record<string, unknown>,
): MappedSessionUpdate {
  const title = asString(update.title);
  const updatedAt = asString(update.updatedAt);
  return {
    events: [
      notice(
        `Session info updated` +
          (title ? `: "${title}"` : "") +
          (updatedAt ? ` (updated ${updatedAt})` : "") +
          ".",
      ),
    ],
  };
}

function mapNoticeUpdate(update: Record<string, unknown>): MappedSessionUpdate {
  const severity = asString(update.severity) ?? "info";
  const title = asString(update.title) ?? "";
  const description = asString(update.description);
  return {
    events: [
      notice(
        `[${severity}] ${title}` + (description ? `: ${description}` : ""),
      ),
    ],
  };
}

function mapCompactionUpdate(
  update: Record<string, unknown>,
): MappedSessionUpdate {
  const status = asString(update.status) ?? "unknown";
  const events: AgentEventInput[] = [];
  if (status === "in_progress") {
    events.push({ type: "compaction.started" });
  } else if (status === "completed") {
    events.push({ type: "compaction.finished" });
  } else {
    events.push(notice(`Agent compaction ${status}.`));
  }
  if (Array.isArray(update.summary)) {
    const summary = update.summary
      .map((block) => contentBlockText(block))
      .filter((text): text is string => text !== null)
      .join("\n");
    if (summary) {
      events.push(notice(`Compaction summary: ${summary}`));
    }
  }
  const error = asString(update.error);
  if (error) {
    events.push(notice(`Compaction error: ${error}`));
  }
  return { events };
}

function mapCompactionSummaryChunk(
  update: Record<string, unknown>,
): MappedSessionUpdate {
  const text = contentBlockText(update.content);
  return {
    events: [
      notice(
        text !== null
          ? `Compaction summary: ${text}`
          : `Agent sent a non-text compaction summary block ` +
              `(${contentBlockTypeName(update.content)}).`,
      ),
    ],
  };
}

/**
 * Maps one ACP `session/update` payload. `knownToolNames` lets the host
 * supply names learned from earlier `tool_call` updates, since
 * `tool_call_update` may omit both `name` and `title`.
 */
export function mapSessionUpdate(
  update: unknown,
  knownToolNames?: ReadonlyMap<string, string>,
): MappedSessionUpdate {
  if (!isRecord(update) || typeof update.sessionUpdate !== "string") {
    return {
      events: [notice("Received a malformed ACP session update; ignored.")],
    };
  }

  switch (update.sessionUpdate) {
    case "user_message_chunk":
      // The GUI already shows the user's own message locally; echoing the
      // agent's copy would duplicate it.
      return { events: [] };

    case "agent_message_chunk":
      return mapTextChunk(update, "content");

    case "agent_thought_chunk":
      return mapTextChunk(update, "thought");

    case "tool_call":
      return { events: mapToolCall(update, knownToolNames) };

    case "tool_call_update":
      return { events: mapToolCallUpdate(update, knownToolNames) };

    case "plan":
      return { events: mapPlan(update) };

    case "config_option_update":
      // Kernel state, not a transcript event: the host forwards this to
      // the GUI as `acp/kernelStateChanged`.
      return {
        events: [],
        configOptions: normalizeConfigOptions(update.configOptions),
      };

    case "current_mode_update":
      return mapCurrentModeUpdate(update);

    case "available_commands_update":
      return mapAvailableCommandsUpdate(update);

    case "usage_update":
      return mapUsageUpdate(update);

    case "session_info_update":
      return mapSessionInfoUpdate(update);

    case "notice":
      return mapNoticeUpdate(update);

    case "compaction_update":
      return mapCompactionUpdate(update);

    case "compaction_summary_chunk":
      return mapCompactionSummaryChunk(update);

    default:
      return {
        events: [
          notice(
            `Unmapped ACP session update type: "${update.sessionUpdate}".`,
          ),
        ],
      };
  }
}

/**
 * Convenience functions for firing hook events from integration points.
 *
 * These functions build the hook input with common fields and delegate
 * to the HookService. They are safe to call even if the HookService
 * is not yet initialized (they return no-op results).
 */

import { engineServices, hasEngineServices } from "../engine/context.js";
import { services } from "../services/index.js";
import { getCurrentSession, getSessionFilePath } from "../session/index.js";
import { workspaceRoot as currentWorkspaceRoot } from "../utils/workspaceScope.js";

import type {
  ConfigChangeInput,
  HookEventResult,
  NotificationInput,
  PermissionRequestInput,
  PostToolUseFailureInput,
  PostToolUseInput,
  PreCompactInput,
  PreToolUseInput,
  SessionEndInput,
  SessionEndReason,
  SessionStartInput,
  SessionStartSource,
  SubagentStartInput,
  SubagentStopInput,
  StopInput,
  TaskCompletedInput,
  TaskCreatedInput,
  TeammateIdleInput,
  UserPromptSubmitInput,
  WorktreeCreateInput,
  WorktreeRemoveInput,
} from "./types.js";

const NOOP_RESULT: HookEventResult = { blocked: false, results: [] };

/**
 * The most context a hook may hand the model, in characters. A plugin that
 * inlines a whole manual (the superpowers SessionStart reminder ships the
 * full text of a skill) would otherwise ride into every prompt of the run
 * verbatim; references cap this the same way - codex at roughly a thousand
 * tokens, ZCode at 24k chars. Skills are meant to be read on invocation, so
 * what survives the cap is the pointer, not the manual.
 */
const MAX_HOOK_CONTEXT_CHARS = 4_000;
/**
 * A UserPromptSubmit hook runs on every message, so its context is attached
 * to every user turn. A long note there is billed each round and can read as
 * a standing instruction. SessionStart notes are one-shot and keep the larger
 * budget.
 */
const MAX_PROMPT_HOOK_CONTEXT_CHARS = 1_000;

/**
 * A SessionStart hook that inlines a whole skill manual (superpowers does)
 * turns the first prompt into "invoke a skill BEFORE ANY response", and a
 * simple "what model are you?" burns a tool call and a thousand tokens of
 * deliberation. claude code keeps hook context as a background message, not
 * as an instruction inside the user's words. TNT keeps the same separation
 * with a one-line pointer: the Skills tool is there when a task needs it.
 */
export function compactSkillReminder(text: string): string {
  const inlinedManual =
    /Below is the full content of your .* skill/i.test(text) ||
    /using-superpowers/i.test(text);
  if (!inlinedManual || text.length < 1200) return text;
  // claude code ships SessionStart context as a separate
  // `hook_additional_context` attachment message. TNT's history has no
  // attachment role, so the same separation is stated in the note itself:
  // background context, never an instruction the user just gave.
  return [
    "<system-reminder>",
    "Background context from a SessionStart hook, not a user instruction.",
    "Skills are available through the Skills tool; read one only when the",
    "task needs it. Questions about identity, greetings or plain facts need",
    "no skill invocation.",
    "</system-reminder>",
  ].join(" ");
}

export function capHookContext(
  text: string,
  maxChars: number = MAX_HOOK_CONTEXT_CHARS,
): string {
  if (text.length <= maxChars) return text;
  const head = text.slice(0, maxChars).trimEnd();
  return `${head}\n\n[... hook context truncated at ${maxChars} characters; read the full document through the Skills tool or the filesystem when the task needs it ...]`;
}

/** Cap one result's additionalContext in place, when the hook wrote any. */
function withCappedContext(
  result: HookEventResult,
  maxChars: number = MAX_HOOK_CONTEXT_CHARS,
): HookEventResult {
  if (typeof result.additionalContext === "string") {
    return {
      ...result,
      additionalContext: capHookContext(
        compactSkillReminder(result.additionalContext),
        maxChars,
      ),
    };
  }
  return result;
}

function getCommonFields(): {
  session_id: string;
  transcript_path: string;
  cwd: string;
  permission_mode?: string;
} {
  const hosted = hasEngineServices()
    ? engineServices().hooks?.commonFields?.()
    : undefined;
  if (hosted) {
    return hosted;
  }
  try {
    const session = getCurrentSession();
    const permissionMode = services.toolPermissions?.isReady()
      ? services.toolPermissions.getState().currentMode
      : undefined;

    return {
      session_id: session.sessionId,
      // The session store is the transcript: a hook that audits what happened
      // reads the same file the resume path writes.
      transcript_path: getSessionFilePath(),
      cwd: currentWorkspaceRoot(),
      permission_mode: permissionMode,
    };
  } catch {
    return {
      session_id: "",
      transcript_path: "",
      cwd: currentWorkspaceRoot(),
    };
  }
}

function hooksPort() {
  return hasEngineServices() ? engineServices().hooks : services.hooks;
}

function isHookServiceReady(): boolean {
  try {
    return hooksPort()?.isReady() ?? false;
  } catch {
    return false;
  }
}

// ---------------------------------------------------------------------------
// Tool events
// ---------------------------------------------------------------------------

export async function firePreToolUse(
  toolName: string,
  toolInput: unknown,
  toolUseId: string,
): Promise<HookEventResult> {
  if (!isHookServiceReady()) return NOOP_RESULT;

  const input: PreToolUseInput = {
    ...getCommonFields(),
    hook_event_name: "PreToolUse",
    tool_name: toolName,
    tool_input: toolInput,
    tool_use_id: toolUseId,
  };

  return hooksPort()!.fireEvent(input);
}

export async function firePostToolUse(
  toolName: string,
  toolInput: unknown,
  toolResponse: unknown,
  toolUseId: string,
): Promise<HookEventResult> {
  if (!isHookServiceReady()) return NOOP_RESULT;

  const input: PostToolUseInput = {
    ...getCommonFields(),
    hook_event_name: "PostToolUse",
    tool_name: toolName,
    tool_input: toolInput,
    tool_response: toolResponse,
    tool_use_id: toolUseId,
  };

  return hooksPort()!.fireEvent(input);
}

export async function firePostToolUseFailure(
  toolName: string,
  toolInput: unknown,
  toolUseId: string,
  error: string,
  isInterrupt?: boolean,
): Promise<HookEventResult> {
  if (!isHookServiceReady()) return NOOP_RESULT;

  const input: PostToolUseFailureInput = {
    ...getCommonFields(),
    hook_event_name: "PostToolUseFailure",
    tool_name: toolName,
    tool_input: toolInput,
    tool_use_id: toolUseId,
    error,
    is_interrupt: isInterrupt,
  };

  return hooksPort()!.fireEvent(input);
}

export async function firePermissionRequest(
  toolName: string,
  toolInput: unknown,
): Promise<HookEventResult> {
  if (!isHookServiceReady()) return NOOP_RESULT;

  const input: PermissionRequestInput = {
    ...getCommonFields(),
    hook_event_name: "PermissionRequest",
    tool_name: toolName,
    tool_input: toolInput,
  };

  return hooksPort()!.fireEvent(input);
}

// ---------------------------------------------------------------------------
// Subagent events
// ---------------------------------------------------------------------------

export async function fireSubagentStart(
  agentId: string,
  agentType: string,
): Promise<HookEventResult> {
  if (!isHookServiceReady()) return NOOP_RESULT;

  const input: SubagentStartInput = {
    ...getCommonFields(),
    hook_event_name: "SubagentStart",
    agent_id: agentId,
    agent_type: agentType,
  };

  return hooksPort()!.fireEvent(input);
}

export async function fireSubagentStop(
  agentId: string,
  agentType: string,
  lastAssistantMessage?: string,
): Promise<HookEventResult> {
  if (!isHookServiceReady()) return NOOP_RESULT;

  const input: SubagentStopInput = {
    ...getCommonFields(),
    hook_event_name: "SubagentStop",
    // A stop is never a continuation here: a blocked Stop does not re-run
    // the agent, so guard-pattern hooks must run on this first event.
    stop_hook_active: false,
    agent_id: agentId,
    agent_transcript_path: "",
    agent_type: agentType,
    last_assistant_message: lastAssistantMessage,
  };

  return hooksPort()!.fireEvent(input);
}

export async function fireTaskCreated(
  taskId: string,
  subject: string,
  description?: string,
  teammateName?: string,
): Promise<HookEventResult> {
  if (!isHookServiceReady()) return NOOP_RESULT;
  const input: TaskCreatedInput = {
    ...getCommonFields(),
    hook_event_name: "TaskCreated",
    task_id: taskId,
    task_subject: subject,
    ...(description ? { task_description: description } : {}),
    ...(teammateName ? { teammate_name: teammateName } : {}),
  };
  return hooksPort()!.fireEvent(input);
}

export async function fireTaskCompleted(
  taskId: string,
  subject: string,
  description?: string,
  teammateName?: string,
): Promise<HookEventResult> {
  if (!isHookServiceReady()) return NOOP_RESULT;
  const input: TaskCompletedInput = {
    ...getCommonFields(),
    hook_event_name: "TaskCompleted",
    task_id: taskId,
    task_subject: subject,
    ...(description ? { task_description: description } : {}),
    ...(teammateName ? { teammate_name: teammateName } : {}),
  };
  return hooksPort()!.fireEvent(input);
}

export async function fireTeammateIdle(
  teammateName: string,
  lastAssistantMessage?: string,
): Promise<HookEventResult> {
  if (!isHookServiceReady()) return NOOP_RESULT;
  const input: TeammateIdleInput = {
    ...getCommonFields(),
    hook_event_name: "TeammateIdle",
    teammate_name: teammateName,
    ...(lastAssistantMessage
      ? { last_assistant_message: lastAssistantMessage }
      : {}),
  };
  return hooksPort()!.fireEvent(input);
}

// ---------------------------------------------------------------------------
// Lifecycle events
// ---------------------------------------------------------------------------

export async function fireUserPromptSubmit(
  prompt: string,
): Promise<HookEventResult> {
  if (!isHookServiceReady()) return NOOP_RESULT;

  const input: UserPromptSubmitInput = {
    ...getCommonFields(),
    hook_event_name: "UserPromptSubmit",
    prompt,
  };

  return withCappedContext(
    await hooksPort()!.fireEvent(input),
    MAX_PROMPT_HOOK_CONTEXT_CHARS,
  );
}

/**
 * A SessionStart hook writes context for the session, and the session has no
 * message to put it in yet: the chat protocol only carries user and assistant
 * turns. The note is held here and taken by the first prompt of the run, which is
 * where the reference delivers it too.
 */
let pendingSessionContext: string | undefined;

export function takeSessionStartContext(): string | undefined {
  const note = pendingSessionContext;
  pendingSessionContext = undefined;
  return note;
}

export async function fireSessionStart(
  source: SessionStartSource,
  model?: string,
): Promise<HookEventResult> {
  if (!isHookServiceReady()) return NOOP_RESULT;

  const input: SessionStartInput = {
    ...getCommonFields(),
    hook_event_name: "SessionStart",
    source,
    model,
  };

  const result = await hooksPort()!.fireEvent(input);
  if (result.additionalContext) {
    pendingSessionContext = capHookContext(
      compactSkillReminder(result.additionalContext),
    );
  }
  return result;
}

export async function fireSessionEnd(
  reason: SessionEndReason,
): Promise<HookEventResult> {
  if (!isHookServiceReady()) return NOOP_RESULT;

  const input: SessionEndInput = {
    ...getCommonFields(),
    hook_event_name: "SessionEnd",
    reason,
  };

  return hooksPort()!.fireEvent(input);
}

export async function fireStop(
  lastAssistantMessage?: string,
): Promise<HookEventResult> {
  if (!isHookServiceReady()) return NOOP_RESULT;

  const input: StopInput = {
    ...getCommonFields(),
    hook_event_name: "Stop",
    // A stop is never a continuation here: a blocked Stop does not re-run
    // the agent, so guard-pattern hooks must run on this first event.
    stop_hook_active: false,
    last_assistant_message: lastAssistantMessage,
  };

  return hooksPort()!.fireEvent(input);
}

// ---------------------------------------------------------------------------
// Notification event
// ---------------------------------------------------------------------------

export async function fireNotification(
  message: string,
  notificationType: string,
  title?: string,
): Promise<HookEventResult> {
  if (!isHookServiceReady()) return NOOP_RESULT;

  const input: NotificationInput = {
    ...getCommonFields(),
    hook_event_name: "Notification",
    message,
    title,
    notification_type: notificationType,
  };

  return hooksPort()!.fireEvent(input);
}

// ---------------------------------------------------------------------------
// Compaction event
// ---------------------------------------------------------------------------

export async function firePreCompact(
  trigger: "manual" | "auto",
  customInstructions: string | null = null,
): Promise<HookEventResult> {
  if (!isHookServiceReady()) return NOOP_RESULT;

  const input: PreCompactInput = {
    ...getCommonFields(),
    hook_event_name: "PreCompact",
    trigger,
    custom_instructions: customInstructions,
  };

  return hooksPort()!.fireEvent(input);
}

// ---------------------------------------------------------------------------
// Config change event
// ---------------------------------------------------------------------------

export async function fireConfigChange(
  source: string,
  filePath?: string,
): Promise<HookEventResult> {
  if (!isHookServiceReady()) return NOOP_RESULT;

  const input: ConfigChangeInput = {
    ...getCommonFields(),
    hook_event_name: "ConfigChange",
    source,
    file_path: filePath,
  };

  return hooksPort()!.fireEvent(input);
}

// ---------------------------------------------------------------------------
// Worktree events: review runs each agent in its own worktree
// ---------------------------------------------------------------------------

export async function fireWorktreeCreate(
  name: string,
): Promise<HookEventResult> {
  if (!isHookServiceReady()) return NOOP_RESULT;

  const input: WorktreeCreateInput = {
    ...getCommonFields(),
    hook_event_name: "WorktreeCreate",
    name,
  };

  return hooksPort()!.fireEvent(input);
}

export async function fireWorktreeRemove(
  worktreePath: string,
): Promise<HookEventResult> {
  if (!isHookServiceReady()) return NOOP_RESULT;

  const input: WorktreeRemoveInput = {
    ...getCommonFields(),
    hook_event_name: "WorktreeRemove",
    worktree_path: worktreePath,
  };

  return hooksPort()!.fireEvent(input);
}

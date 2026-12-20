import type { ToolStatus } from "core/index.js";
import { ChatCompletionToolMessageParam } from "openai/resources/chat/completions.mjs";

import { engineServices } from "../engine/context.js";
import { fireNotification, firePermissionRequest } from "../hooks/fireHook.js";
import type { HookEventResult } from "../hooks/types.js";
import { t } from "../i18n/index.js";
import {
  AUTO_SAFE_TOOLS,
  autoModeShouldPrompt,
  classifyAutoAction,
  noteAutoDenial,
  noteAutoSuccess,
} from "../permissions/autoMode.js";
import { ACCEPT_EDITS_MODE_POLICIES } from "../permissions/defaultPolicies.js";
import { isDestructiveCall } from "../permissions/destructiveCommands.js";
import { checkToolPermission } from "../permissions/permissionChecker.js";
import {
  DEFAULT_PERMISSION_TIMEOUT_MS,
  PermissionRequestResult,
  toolPermissionManager,
  ToolPermissionManager,
} from "../permissions/permissionManager.js";
import {
  hasSessionApproval,
  hasSessionFullAccess,
  rememberSessionApproval,
} from "../permissions/sessionApprovals.js";
import { ToolCallRequest, ToolPermissions } from "../permissions/types.js";
import { MARKER_PERMISSION_DENIED } from "../tools/resultMarkers.js";
import { PreprocessedToolCall } from "../tools/types.js";
import { logger } from "../utils/logger.js";

import { StreamCallbacks } from "./streamChatResponse.types.js";

export interface ToolResultWithStatus extends ChatCompletionToolMessageParam {
  status: ToolStatus;
}

export function handlePermissionDenied(
  toolCall: PreprocessedToolCall,
  chatHistoryEntries: ChatCompletionToolMessageParam[],
  callbacks?: StreamCallbacks,
  reason: "user" | "policy" = "user",
): void {
  const deniedMessage =
    reason === "policy"
      ? `Command blocked by security policy`
      : MARKER_PERMISSION_DENIED;

  logger.info("Tool call denied", {
    name: toolCall.name,
    arguments: toolCall.arguments,
    reason,
  });

  chatHistoryEntries.push({
    role: "tool",
    tool_call_id: toolCall.id,
    content: deniedMessage,
  });

  callbacks?.onToolResult?.(
    deniedMessage,
    toolCall.name,
    "canceled",
    toolCall.id,
  );
  logger.debug(`Tool call rejected (${reason}) - stopping stream`);
}

export interface RequestUserPermissionOptions {
  permissionManager?: ToolPermissionManager;
  timeoutMs?: number;
  signal?: AbortSignal;
}

// Helper function to request user permission
export async function requestUserPermission(
  toolCall: PreprocessedToolCall,
  callbacks?: StreamCallbacks,
  note?: string,
  options: RequestUserPermissionOptions = {},
): Promise<boolean> {
  const permissionManager =
    options.permissionManager ??
    engineServices().permissionManager ??
    toolPermissionManager;
  const timeoutMs = options.timeoutMs ?? DEFAULT_PERMISSION_TIMEOUT_MS;
  const signal = options.signal;

  if (!callbacks?.onToolPermissionRequest) {
    return false;
  }

  const basePreview = toolCall.preprocessResult?.preview;
  const toolCallRequest: ToolCallRequest = {
    name: toolCall.name,
    arguments: toolCall.preprocessResult?.args ?? toolCall.arguments,
    // A hook that demanded this prompt owes the user its reason.
    preview: note
      ? [{ type: "text" as const, content: note }, ...(basePreview ?? [])]
      : basePreview,
    toolCallId: toolCall.id,
  };

  // Request permission using the proper API. requestPermission emits its
  // event synchronously, so the first event a listener sees is always its
  // own request; later events belong to other concurrent requests and must
  // not re-open this one's prompt.
  let requestId: string | undefined;
  const handlePermissionRequested = (event: {
    requestId: string;
    toolCall: ToolCallRequest;
  }) => {
    if (requestId !== undefined) {
      return;
    }
    requestId = event.requestId;
    // Notify UI about permission request
    callbacks.onToolPermissionRequest!(
      event.toolCall.name,
      event.toolCall.arguments,
      event.requestId,
      event.toolCall.preview,
      event.toolCall.toolCallId ?? toolCall.id,
    );
  };

  permissionManager.on("permissionRequested", handlePermissionRequested);

  // Stopping the turn must settle a pending prompt immediately: without
  // this the engine waits out the full permission timeout, and an approval
  // clicked after the stop would still execute the tool.
  const onAbort = () => {
    if (requestId !== undefined) {
      permissionManager.rejectRequest(requestId);
    }
  };
  if (signal?.aborted) {
    permissionManager.off("permissionRequested", handlePermissionRequested);
    return false;
  }
  signal?.addEventListener("abort", onAbort, { once: true });

  let permissionResult: PermissionRequestResult;
  try {
    permissionResult = await permissionManager.requestPermission(
      toolCallRequest,
      timeoutMs,
    );
  } finally {
    signal?.removeEventListener("abort", onAbort);
    permissionManager.off("permissionRequested", handlePermissionRequested);
  }
  if (signal?.aborted) {
    return false;
  }

  if (permissionResult.timedOut) {
    logger.warn("Permission request timed out unanswered", {
      name: toolCall.name,
      requestId,
    });
  }

  // "Don't ask again this session" is decided at the prompt and held in the
  // engine's approval cache, so every surface (TUI, serve, webui, ACP) gets
  // the same scope without each one reimplementing the store.
  if (permissionResult.approved && permissionResult.remember) {
    rememberSessionApproval(toolCall.name, toolCall.arguments);
  }

  return permissionResult.approved;
}

type AutoModeDecision =
  | { kind: "allow" }
  | { kind: "deny"; reason: string }
  | { kind: "prompt"; reason: string };

/**
 * Auto mode's decision for a call the base policy would ask about. The order
 * follows the reference implementation: deterministic fast paths first, the
 * model only for what is left, and a failure never counts as consent.
 */
async function resolveAutoModeDecision(
  toolCall: PreprocessedToolCall,
  autoContext?: { llmApi?: any; model?: any; history?: any[] },
  signal?: AbortSignal,
): Promise<AutoModeDecision> {
  if (AUTO_SAFE_TOOLS.has(toolCall.name)) {
    return { kind: "allow" };
  }

  // An action acceptEdits mode would already allow (a workspace edit) needs no
  // classifier call at all.
  const acceptEditsCheck = checkToolPermission(toolCall, {
    policies: ACCEPT_EDITS_MODE_POLICIES,
  });
  if (acceptEditsCheck.permission === "allow") {
    return { kind: "allow" };
  }

  if (autoModeShouldPrompt()) {
    return { kind: "prompt", reason: t("auto.fallback") };
  }

  let llmApi = autoContext?.llmApi;
  let model = autoContext?.model;
  if (!llmApi || !model) {
    try {
      const modelState = engineServices().model.getState();
      llmApi = llmApi ?? modelState?.llmApi;
      model = model ?? modelState?.model;
    } catch {
      // No model service: fall through to prompting.
    }
  }
  if (!llmApi || !model) {
    return { kind: "prompt", reason: t("auto.unavailable") };
  }

  let history = autoContext?.history;
  if (!history) {
    try {
      history = engineServices().chatHistory.getHistory();
    } catch {
      history = [];
    }
  }

  const verdict = await classifyAutoAction({
    toolName: toolCall.name,
    toolArgs: toolCall.arguments,
    history: history ?? [],
    actionIndex: history?.length ?? 0,
    llmApi,
    model,
    signal: signal
      ? AbortSignal.any([signal, AbortSignal.timeout(30_000)])
      : AbortSignal.timeout(30_000),
  });

  logger.info("Auto mode decision", {
    tool: toolCall.name,
    outcome: verdict.outcome,
    reason: verdict.reason,
  });

  if (verdict.outcome === "allow") return { kind: "allow" };
  if (verdict.outcome === "block") {
    return { kind: "deny", reason: verdict.reason };
  }
  return { kind: "prompt", reason: t("auto.unavailable") };
}

/**
 * A hook's rewritten input is applied only when it is a plain object: an array
 * or a primitive cannot describe tool arguments, so it is ignored rather than
 * spread into a call.
 */
function isPlainObject(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

type ToolPermissionApproval = {
  approved: boolean;
  denialReason?: "user" | "policy";
  message?: string;
  /** A hook's rewritten input, already judged by the rules layer. */
  updatedArguments?: unknown;
};

/**
 * Applies a hook's PermissionRequest verdict. Returns the final approval when
 * the hook answered the request, or null when the policy still decides.
 */
function resolveHookPermission(
  hookResult: HookEventResult,
  toolCall: PreprocessedToolCall,
  permissions: ToolPermissions,
): ToolPermissionApproval | null {
  const decision = hookResult.permissionRequestDecision;
  if (decision?.behavior === "allow") {
    // A rewrite is not a bypass: the rules layer judges the input that will
    // actually execute, so a hook cannot smuggle a refused call past a deny
    // or an exclude by allowing the call it replaced. An "ask" verdict needs
    // no second prompt: the hook's allow is the answer to the ask.
    if (isPlainObject(decision.updatedInput)) {
      const rewrittenCheck = checkToolPermission(
        { ...toolCall, arguments: decision.updatedInput },
        permissions,
      );
      if (rewrittenCheck.permission === "exclude") {
        return {
          approved: false,
          denialReason: "policy",
          message: rewrittenCheck.reason,
        };
      }
      return {
        approved: true,
        updatedArguments: decision.updatedInput,
      };
    }
    return { approved: true };
  }
  if (decision?.behavior === "deny") {
    return { approved: false, denialReason: "policy" };
  }
  // A hook that exits 2 fails closed: refusing is safer than treating an
  // ambiguous block as permission, and headless runs have no prompt to fall
  // through to.
  if (hookResult.blocked) {
    return { approved: false, denialReason: "policy" };
  }
  return null;
}

/**
 * Turns the classifier's decision into a final answer when it can, leaving a
 * prompt (when a human is available) to the regular permission flow.
 */
function applyAutoModeDecision(
  autoDecision: AutoModeDecision,
  isHeadless?: boolean,
): ToolPermissionApproval | null {
  if (autoDecision.kind === "allow") {
    noteAutoSuccess();
    return { approved: true };
  }
  if (autoDecision.kind === "deny") {
    noteAutoDenial();
    return {
      approved: false,
      denialReason: "policy",
      message: t("auto.denied", { reason: autoDecision.reason }),
    };
  }
  // "prompt": the circuit breaker tripped or the classifier was
  // unavailable. Headless has nobody to ask, so it fails closed.
  if (isHeadless) {
    noteAutoDenial();
    return {
      approved: false,
      denialReason: "policy",
      message: t("auto.denied", { reason: autoDecision.reason }),
    };
  }
  return null;
}

// Helper function to check if tool permission is needed
export async function checkToolPermissionApproval(
  permissions: ToolPermissions,
  toolCall: PreprocessedToolCall,
  callbacks?: StreamCallbacks,
  isHeadless?: boolean,
  /**
   * Ask-path context: `hookAskReason` is set when a PreToolUse hook answered
   * "ask" (escalation outranks the policy), and `autoContext` carries the model
   * used by the auto-mode classifier. `hookAllowSkipPrompt` marks a hook that
   * answered "allow": the rule layer below still decides first, so it only
   * waives the prompt a hook escalation would have added - never a deny, an
   * exclude or a policy "ask".
   */
  options?: {
    hookAllowSkipPrompt?: boolean;
    hookAskReason?: string;
    autoContext?: { llmApi?: any; model?: any; history?: any[] };
    /** Aborts when the user stops the turn; settles any pending prompt. */
    signal?: AbortSignal;
  },
): Promise<ToolPermissionApproval> {
  const hookAskReason = options?.hookAskReason;
  const hookAllowSkipPrompt = options?.hookAllowSkipPrompt === true;
  const autoContext = options?.autoContext;
  // The rules layer runs before any hook verdict is honored, so a PreToolUse
  // "allow" cannot reach past a deny or an exclude. The allow counts only as
  // "no hook escalation" - exactly what an unset hookAskReason means - which
  // is why a policy "ask" still goes to the human (or fails closed in
  // headless) even when the hook said allow.
  const permissionCheck = checkToolPermission(toolCall, permissions);

  if (
    permissionCheck.permission === "allow" &&
    (hookAllowSkipPrompt || !hookAskReason)
  ) {
    return { approved: true };
  } else if (
    permissionCheck.permission === "ask" ||
    (permissionCheck.permission === "allow" && hookAskReason)
  ) {
    // A full-access grant is a human decision already on record, so it answers
    // ordinary asks in its session even in a headless process: the web shell
    // runs headless but still has a person on its RPC surface. The grant is
    // memory-only and session-keyed, so a genuine headless run cannot have
    // one, and a destructive call never qualifies.
    const fullAccessApplies =
      hasSessionFullAccess() &&
      !isDestructiveCall(toolCall.name, toolCall.arguments);

    const autoActive =
      engineServices().toolPermissions.getCurrentMode() === "auto";

    if (isHeadless && !autoActive && !fullAccessApplies) {
      // "ask" tools are excluded in headless so this is either a policy
      // evaluation that landed on ask or a hook escalation, and with no human
      // to answer either one the call is refused.
      return {
        approved: false,
        denialReason: "policy",
        message: permissionCheck.reason,
      };
    }

    const hookResult = await firePermissionRequest(
      toolCall.name,
      toolCall.arguments,
      options?.signal,
    );
    const hookApproval = resolveHookPermission(
      hookResult,
      toolCall,
      permissions,
    );
    if (hookApproval) {
      return hookApproval;
    }

    // Answered once in this session is enough for this exact call; a hook still
    // gets its veto above, and nothing here reaches permissions.yaml.
    if (hasSessionApproval(toolCall.name, toolCall.arguments)) {
      return { approved: true };
    }

    if (fullAccessApplies) {
      return { approved: true };
    }

    if (autoActive) {
      const autoDecision = await resolveAutoModeDecision(
        toolCall,
        autoContext,
        options?.signal,
      );
      const autoApproval = applyAutoModeDecision(autoDecision, isHeadless);
      if (autoApproval) {
        return autoApproval;
      }
    }

    // A prompt is about to open; tell notifier hooks (the reference's
    // "permission_prompt" notification type).
    await fireNotification(
      `TNT needs your permission to use ${toolCall.name}`,
      "permission_prompt",
      toolCall.name,
      options?.signal,
    ).catch(() => {});

    const userApproved = await requestUserPermission(
      toolCall,
      callbacks,
      // The prompt says why it opened: a hook's reason first, else the policy
      // that escalated this particular call rather than the tool in general.
      hookAskReason ?? permissionCheck.reason,
      { signal: options?.signal },
    );
    return userApproved
      ? { approved: true }
      : { approved: false, denialReason: "user" };
  } else if (permissionCheck.permission === "exclude") {
    // Tool blocked by security policy, or by a mode that only reads. The
    // policy reason is passed through when it explains the refusal.
    return {
      approved: false,
      denialReason: "policy",
      message: permissionCheck.reason,
    };
  }

  return { approved: false, denialReason: "policy" };
}

// Helper function to track first token time

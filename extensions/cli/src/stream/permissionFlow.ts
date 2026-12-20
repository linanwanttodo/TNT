import type { ToolStatus } from "core/index.js";
import type { PermissionEngine } from "core/permissions/engine.js";
import { ChatCompletionToolMessageParam } from "openai/resources/chat/completions.mjs";

import { engineServices } from "../engine/context.js";
import { fireNotification, firePermissionRequest } from "../hooks/fireHook.js";
import { t } from "../i18n/index.js";
import {
  AUTO_SAFE_TOOLS,
  classifyAutoAction,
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
  PermissionCheckResult,
  ToolCallRequest,
  ToolPermissions,
} from "../permissions/types.js";
import { MARKER_PERMISSION_DENIED } from "../tools/resultMarkers.js";
import { PreprocessedToolCall } from "../tools/types.js";
import { logger } from "../utils/logger.js";

import {
  StreamCallbacks,
  ToolPermissionRequestDetails,
} from "./streamChatResponse.types.js";

export interface ToolResultWithStatus extends ChatCompletionToolMessageParam {
  status: ToolStatus;
}

/**
 * The permission engine for this run: the host's per-session instance
 * when supplied, else the CLI service's engine. Approvals, the denial
 * tracker and the prompt manager all come from it, so surfaces never
 * share buckets through module state.
 */
export function permissionEngine(): PermissionEngine | undefined {
  const services = engineServices() as {
    permissionEngine?: PermissionEngine;
    toolPermissions?: { engine?: PermissionEngine };
  };
  return services.permissionEngine ?? services.toolPermissions?.engine;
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

/** Optional controls for a user permission prompt. */
export interface UserPermissionOptions {
  timeoutMs?: number;
  signal?: AbortSignal;
}

function defaultPermissionManager(): ToolPermissionManager {
  return (
    engineServices().permissionManager ??
    permissionEngine()?.manager ??
    toolPermissionManager
  );
}

// Helper function to request user permission
export async function requestUserPermission(
  toolCall: PreprocessedToolCall,
  callbacks?: StreamCallbacks,
  note?: string,
  permissionManager: ToolPermissionManager = defaultPermissionManager(),
  options: UserPermissionOptions = {},
): Promise<boolean> {
  const result = await requestUserPermissionResult(
    toolCall,
    callbacks,
    note,
    permissionManager,
    options,
  );
  return result.approved;
}

export async function requestUserPermissionResult(
  toolCall: PreprocessedToolCall,
  callbacks?: StreamCallbacks,
  note?: string,
  permissionManager: ToolPermissionManager = defaultPermissionManager(),
  options: UserPermissionOptions = {},
): Promise<PermissionRequestResult> {
  if (!callbacks?.onToolPermissionRequest) {
    return { approved: false };
  }
  const timeoutMs = options.timeoutMs ?? DEFAULT_PERMISSION_TIMEOUT_MS;
  const signal = options.signal;

  const basePreview = toolCall.preprocessResult?.preview;
  const toolCallRequest: ToolCallRequest = {
    name: toolCall.name,
    arguments: toolCall.preprocessResult?.args ?? toolCall.arguments,
    // A hook that demanded this prompt owes the user its reason.
    preview: note
      ? [{ type: "text" as const, content: note }, ...(basePreview ?? [])]
      : basePreview,
    escalationReason: note,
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
    const details: ToolPermissionRequestDetails = {
      toolCallId: event.toolCall.toolCallId ?? toolCall.id,
    };
    if (event.toolCall.escalationReason !== undefined) {
      details.escalationReason = event.toolCall.escalationReason;
    }
    // Notify UI about permission request
    callbacks.onToolPermissionRequest!(
      event.toolCall.name,
      event.toolCall.arguments,
      event.requestId,
      event.toolCall.preview,
      details,
    );
  };

  permissionManager.on("permissionRequested", handlePermissionRequested);

  let permissionResult: PermissionRequestResult;
  try {
    permissionResult = await permissionManager.requestPermission(
      toolCallRequest,
      timeoutMs,
      { signal },
    );
  } finally {
    permissionManager.off("permissionRequested", handlePermissionRequested);
  }

  if (permissionResult.timedOut || permissionResult.aborted) {
    logger.warn("Permission request settled unanswered", {
      name: toolCall.name,
      requestId,
      timedOut: permissionResult.timedOut,
      aborted: permissionResult.aborted,
    });
  }
  if (requestId) {
    callbacks.onToolPermissionResolved?.(requestId, permissionResult);
  }

  // Session/always scope is decided at the prompt and held by the
  // engine: session approvals in its store, always additionally as a
  // persisted settings rule both surfaces honor.
  const engine = permissionEngine();
  const decision =
    permissionResult.decision ??
    (permissionResult.remember ? "session" : "once");
  if (permissionResult.approved && engine) {
    if (decision === "session" || decision === "always") {
      engine.approvals.remember(toolCall.name, toolCall.arguments);
    }
    if (decision === "always") {
      try {
        await engine.persistAllowRule(toolCall.name, toolCall.arguments);
        // The grant re-resolved the engine's policy table; mirror it
        // into the service state callers read, so the next call is
        // judged by the table that includes the new rule instead of
        // a stale snapshot that prompts again.
        engineServices().toolPermissions.refreshFromEngine?.();
      } catch (error) {
        logger.warn("Failed to persist permission rule", { error });
      }
    }
  }

  return { ...permissionResult, decision };
}

/**
 * Auto mode's decision for a call the base policy would ask about. The order
 * follows the reference implementation: deterministic fast paths first, the
 * model only for what is left, and a failure never counts as consent.
 */
async function resolveAutoModeDecision(
  toolCall: PreprocessedToolCall,
  autoContext?: { llmApi?: any; model?: any; history?: any[] },
  engine?: PermissionEngine,
): Promise<
  | { kind: "allow" }
  | { kind: "deny"; reason: string }
  | { kind: "prompt"; reason: string }
> {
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

  if (engine?.denialTracker.shouldPrompt()) {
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
    signal: AbortSignal.timeout(30_000),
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

type PermissionApprovalResult = {
  approved: boolean;
  denialReason?: "user" | "policy";
  message?: string;
  /** A hook's rewritten input, already judged by the rules layer. */
  updatedArguments?: unknown;
  /** The surface refused and asked to stop the turn. */
  stopStream?: boolean;
};

function hookAllowVerdict(
  decision: { updatedInput?: Record<string, unknown> },
  toolCall: PreprocessedToolCall,
  permissions: ToolPermissions,
  engine: PermissionEngine | undefined,
  callerTable: boolean,
): PermissionApprovalResult {
  // A rewrite is not a bypass: the rules layer judges the input that will
  // actually execute, so a hook cannot smuggle a refused call past a deny
  // or an exclude by allowing the call it replaced. An "ask" verdict needs
  // no second prompt: the hook's allow is the answer to the ask.
  if (!isPlainObject(decision.updatedInput)) {
    return { approved: true };
  }
  const rewrittenCall = {
    ...toolCall,
    arguments: decision.updatedInput,
  };
  const rewrittenCheck =
    engine && !callerTable
      ? engine.check(rewrittenCall)
      : checkToolPermission(rewrittenCall, permissions);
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

function headlessAskRefusal(
  isHeadless: boolean | undefined,
  autoActive: boolean,
  fullAccessApplies: boolean,
  permissionCheck: PermissionCheckResult,
): PermissionApprovalResult | undefined {
  if (!isHeadless || autoActive || fullAccessApplies) return undefined;
  // "ask" tools are excluded in headless so this is either a policy
  // evaluation that landed on ask or a hook escalation, and with no human
  // to answer either one the call is refused.
  return {
    approved: false,
    denialReason: "policy",
    message: permissionCheck.reason,
  };
}

async function autoModeVerdict(
  toolCall: PreprocessedToolCall,
  autoContext: { llmApi?: any; model?: any; history?: any[] } | undefined,
  engine: PermissionEngine | undefined,
  isHeadless: boolean | undefined,
): Promise<PermissionApprovalResult | undefined> {
  const autoDecision = await resolveAutoModeDecision(
    toolCall,
    autoContext,
    engine,
  );
  if (autoDecision.kind === "allow") {
    engine?.denialTracker.noteSuccess();
    return { approved: true };
  }
  if (autoDecision.kind === "deny") {
    engine?.denialTracker.noteDenial();
    return {
      approved: false,
      denialReason: "policy",
      message: t("auto.denied", { reason: autoDecision.reason }),
    };
  }
  // "prompt": the circuit breaker tripped or the classifier was
  // unavailable. Headless has nobody to ask, so it fails closed.
  if (isHeadless) {
    engine?.denialTracker.noteDenial();
    return {
      approved: false,
      denialReason: "policy",
      message: t("auto.denied", { reason: autoDecision.reason }),
    };
  }
  return undefined;
}

function promptVerdict(
  promptResult: PermissionRequestResult,
): PermissionApprovalResult {
  if (promptResult.approved) return { approved: true };
  return {
    approved: false,
    denialReason: "user",
    message: promptResult.timedOut
      ? "Permission request timed out unanswered."
      : promptResult.aborted
        ? "Permission request cancelled."
        : undefined,
    stopStream: promptResult.stopStream,
  };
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
    signal?: AbortSignal;
  },
): Promise<PermissionApprovalResult> {
  const hookAskReason = options?.hookAskReason;
  const hookAllowSkipPrompt = options?.hookAllowSkipPrompt === true;
  const autoContext = options?.autoContext;
  // The rules layer runs before any hook verdict is honored, so a PreToolUse
  // "allow" cannot reach past a deny or an exclude. The allow counts only as
  // "no hook escalation" - exactly what an unset hookAskReason means - which
  // is why a policy "ask" still goes to the human (or fails closed in
  // headless) even when the hook said allow.
  const engine = permissionEngine();
  // A caller-supplied table (delegated/narrowed run) is the table that
  // judges; the engine answers for its own tables, including a stale
  // snapshot captured before an "always" grant re-resolved it. Judging
  // that snapshot as a caller table would resurrect the pre-grant
  // rules and prompt again for what was just granted.
  const callerTable = !engine || !engine.ownsPolicyTable(permissions.policies);
  const permissionCheck =
    engine && !callerTable
      ? engine.check(toolCall)
      : checkToolPermission(toolCall, permissions);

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
      (engine?.approvals.hasFullAccess() ?? false) &&
      !isDestructiveCall(toolCall.name, toolCall.arguments);

    const autoActive =
      engineServices().toolPermissions.getCurrentMode() === "auto";

    const headlessRefusal = headlessAskRefusal(
      isHeadless,
      autoActive,
      fullAccessApplies,
      permissionCheck,
    );
    if (headlessRefusal) return headlessRefusal;

    const hookResult = await firePermissionRequest(
      toolCall.name,
      toolCall.arguments,
    );
    const decision = hookResult.permissionRequestDecision;
    if (decision?.behavior === "allow") {
      return hookAllowVerdict(
        decision,
        toolCall,
        permissions,
        engine,
        callerTable,
      );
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

    // Answered once in this session is enough for this exact call; a hook still
    // gets its veto above, and nothing here reaches permissions.yaml.
    if (engine?.approvals.has(toolCall.name, toolCall.arguments)) {
      return { approved: true };
    }

    if (fullAccessApplies) {
      return { approved: true };
    }

    if (autoActive) {
      const autoVerdict = await autoModeVerdict(
        toolCall,
        autoContext,
        engine,
        isHeadless,
      );
      if (autoVerdict) return autoVerdict;
    }

    // A prompt is about to open; tell notifier hooks (the reference's
    // "permission_prompt" notification type).
    await fireNotification(
      `TNT needs your permission to use ${toolCall.name}`,
      "permission_prompt",
      toolCall.name,
    ).catch(() => {});

    const promptResult = await requestUserPermissionResult(
      toolCall,
      callbacks,
      // The prompt says why it opened: a hook's reason first, else the policy
      // that escalated this particular call rather than the tool in general.
      hookAskReason ?? permissionCheck.reason,
      undefined,
      { signal: options?.signal },
    );
    return promptVerdict(promptResult);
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

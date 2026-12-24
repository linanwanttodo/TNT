import type { ToolStatus } from "core/index.js";
import type { PermissionEngine } from "core/permissions/engine.js";
import {
  DEFAULT_PERMISSION_TIMEOUT_MS,
  type PermissionRequestResult,
  type ToolPermissionManager,
} from "core/permissions/permissionManager.js";
import { MARKER_PERMISSION_DENIED } from "core/tools/resultMarkers.js";
import { PreprocessedToolCall } from "core/tools/types.js";
import { ChatCompletionToolMessageParam } from "openai/resources/chat/completions.mjs";

import { engineServices } from "../engine/context.js";
import { fireNotification, firePermissionRequest } from "../hooks/fireHook.js";
import { recordAutomaticPermissionDecision } from "../permissions/auditTrail.js";
import { isDestructiveCall } from "../permissions/destructiveCommands.js";
import { checkToolPermission } from "../permissions/permissionChecker.js";
import {
  hasSessionApproval,
  hasSessionFullAccess,
  rememberSessionApproval,
} from "../permissions/sessionApprovals.js";
import {
  PermissionCheckResult,
  ToolCallRequest,
  ToolPermissions,
} from "../permissions/types.js";
import { logger } from "../utils/logger.js";

import { autoModeVerdict } from "./permissionFlow.autoMode.js";
import {
  headlessAskRefusal,
  hookAllowVerdict,
  promptVerdict,
  type PermissionApprovalResult,
} from "./permissionFlow.verdicts.js";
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

export interface RequestUserPermissionOptions {
  permissionManager?: ToolPermissionManager;
  timeoutMs?: number;
  signal?: AbortSignal;
}

/** Backwards-compatible alias for callers that imported the old name. */
export type UserPermissionOptions = RequestUserPermissionOptions;

function defaultPermissionManager(): ToolPermissionManager {
  const manager =
    engineServices().permissionManager ?? permissionEngine()?.manager;
  if (!manager) {
    throw new Error("No permission manager is available for this session");
  }
  return manager;
}

// Helper function to request user permission
export async function requestUserPermission(
  toolCall: PreprocessedToolCall,
  callbacks?: StreamCallbacks,
  note?: string,
  options: RequestUserPermissionOptions = {},
): Promise<boolean> {
  const result = await requestUserPermissionResult(
    toolCall,
    callbacks,
    note,
    options,
  );
  return result.approved;
}

export async function requestUserPermissionResult(
  toolCall: PreprocessedToolCall,
  callbacks?: StreamCallbacks,
  note?: string,
  options: RequestUserPermissionOptions = {},
): Promise<PermissionRequestResult> {
  const permissionManager =
    options.permissionManager ?? defaultPermissionManager();
  const timeoutMs = options.timeoutMs ?? DEFAULT_PERMISSION_TIMEOUT_MS;
  const signal = options.signal;
  if (!callbacks?.onToolPermissionRequest) {
    return { approved: false };
  }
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
  if (permissionResult.approved) {
    if (decision === "session" || decision === "always") {
      if (engine) {
        engine.approvals.remember(toolCall.name, toolCall.arguments);
      } else {
        rememberSessionApproval(toolCall.name, toolCall.arguments);
      }
    }
    if (decision === "always" && engine) {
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

interface AskPermissionContext {
  permissions: ToolPermissions;
  toolCall: PreprocessedToolCall;
  callbacks?: StreamCallbacks;
  isHeadless?: boolean;
  engine: PermissionEngine | undefined;
  callerTable: boolean;
  hookAskReason?: string;
  autoContext?: { llmApi?: any; model?: any; history?: any[] };
  signal?: AbortSignal;
}

function currentPermissionMode(engine: PermissionEngine | undefined): string {
  try {
    return (
      engine?.currentMode ?? engineServices().toolPermissions.getCurrentMode()
    );
  } catch {
    return "unknown";
  }
}

function recordAutomaticDecision(
  toolCall: PreprocessedToolCall,
  decision: "approved" | "denied",
  source: "auto" | "policy" | "hook",
  engine: PermissionEngine | undefined,
  reason?: string,
): void {
  recordAutomaticPermissionDecision({
    toolName: toolCall.name,
    toolArgs: toolCall.preprocessResult?.args ?? toolCall.arguments,
    decision,
    source,
    mode: currentPermissionMode(engine),
    ...(reason ? { reason } : {}),
  });
}

async function resolveAskPermission(
  ctx: AskPermissionContext,
  permissionCheck: PermissionCheckResult,
): Promise<PermissionApprovalResult> {
  const {
    permissions,
    toolCall,
    callbacks,
    isHeadless,
    engine,
    callerTable,
    hookAskReason,
    autoContext,
    signal,
  } = ctx;
  // A full-access grant is a human decision already on record, so it answers
  // ordinary asks in its session even in a headless process: the web shell
  // runs headless but still has a person on its RPC surface. The grant is
  // memory-only and session-keyed, so a genuine headless run cannot have
  // one, and a destructive call never qualifies.
  const fullAccessApplies =
    (engine ? engine.approvals.hasFullAccess() : hasSessionFullAccess()) &&
    !isDestructiveCall(toolCall.name, toolCall.arguments);

  const autoActive =
    engineServices().toolPermissions.getCurrentMode() === "auto";
  const modeAtStart = engine?.currentMode;
  // A live mode switch or rule reload while hooks/classifier/prompt are in
  // flight re-resolves the engine table. Never dispatch a call the current
  // table now excludes on the strength of the earlier verdict.
  const stalePolicyRefusal = (
    requireUnchangedAuto = false,
  ): PermissionApprovalResult | undefined => {
    if (!engine || callerTable) return undefined;
    const latest = engine.check(toolCall);
    if (latest.permission === "exclude") {
      recordAutomaticDecision(
        toolCall,
        "denied",
        "policy",
        engine,
        latest.reason,
      );
      return {
        approved: false,
        denialReason: "policy",
        message: latest.reason,
      };
    }
    if (
      requireUnchangedAuto &&
      modeAtStart === "auto" &&
      engine.currentMode !== "auto"
    ) {
      const message =
        "Permission mode changed while the call was being approved.";
      recordAutomaticDecision(toolCall, "denied", "policy", engine, message);
      return {
        approved: false,
        denialReason: "policy",
        message,
      };
    }
    return undefined;
  };

  const headlessRefusal = headlessAskRefusal(
    isHeadless,
    autoActive,
    fullAccessApplies,
    permissionCheck,
  );
  if (headlessRefusal) {
    recordAutomaticDecision(
      toolCall,
      "denied",
      "policy",
      engine,
      headlessRefusal.message,
    );
    return headlessRefusal;
  }

  const hookResult = await firePermissionRequest(
    toolCall.name,
    toolCall.arguments,
    signal,
  );
  const decision = hookResult.permissionRequestDecision;
  if (decision?.behavior === "allow") {
    const verdict = hookAllowVerdict(
      decision,
      toolCall,
      permissions,
      engine,
      callerTable,
    );
    if (verdict.approved) {
      return stalePolicyRefusal() ?? verdict;
    }
    if (verdict.denialReason === "policy") {
      recordAutomaticDecision(
        toolCall,
        "denied",
        "policy",
        engine,
        verdict.message,
      );
    }
    return verdict;
  }
  if (decision?.behavior === "deny") {
    const message = decision.message ?? hookResult.blockReason;
    recordAutomaticDecision(toolCall, "denied", "hook", engine, message);
    return {
      approved: false,
      denialReason: "policy",
      ...(message ? { message } : {}),
    };
  }
  // A hook that exits 2 fails closed: refusing is safer than treating an
  // ambiguous block as permission, and headless runs have no prompt to fall
  // through to.
  if (hookResult.blocked) {
    const message = hookResult.blockReason;
    recordAutomaticDecision(toolCall, "denied", "hook", engine, message);
    return {
      approved: false,
      denialReason: "policy",
      ...(message ? { message } : {}),
    };
  }

  // Answered once in this session is enough for this exact call; a hook still
  // gets its veto above, and nothing here reaches permissions.yaml.
  if (
    engine
      ? engine.approvals.has(toolCall.name, toolCall.arguments)
      : hasSessionApproval(toolCall.name, toolCall.arguments)
  ) {
    return stalePolicyRefusal() ?? { approved: true };
  }

  if (fullAccessApplies) {
    return stalePolicyRefusal() ?? { approved: true };
  }

  if (autoActive) {
    const autoVerdict = await autoModeVerdict(
      toolCall,
      autoContext,
      engine,
      isHeadless,
      signal,
    );
    if (autoVerdict) {
      if (autoVerdict.approved) {
        const refusal = stalePolicyRefusal(true);
        if (refusal) return refusal;
        recordAutomaticDecision(toolCall, "approved", "auto", engine);
        return autoVerdict;
      }
      recordAutomaticDecision(
        toolCall,
        "denied",
        "auto",
        engine,
        autoVerdict.message,
      );
      return autoVerdict;
    }
  }

  // A prompt is about to open; tell notifier hooks (the reference's
  // "permission_prompt" notification type).
  await fireNotification(
    `TNT needs your permission to use ${toolCall.name}`,
    "permission_prompt",
    toolCall.name,
    signal,
  ).catch(() => {});

  const promptResult = await requestUserPermissionResult(
    toolCall,
    callbacks,
    // The prompt says why it opened: a hook's reason first, else the policy
    // that escalated this particular call rather than the tool in general.
    hookAskReason ?? permissionCheck.reason,
    { signal: signal },
  );
  const verdict = promptVerdict(promptResult);
  if (verdict.approved) {
    return stalePolicyRefusal() ?? verdict;
  }
  return verdict;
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
  }
  if (
    permissionCheck.permission === "ask" ||
    (permissionCheck.permission === "allow" && hookAskReason)
  ) {
    return resolveAskPermission(
      {
        permissions,
        toolCall,
        callbacks,
        isHeadless,
        engine,
        callerTable,
        hookAskReason,
        autoContext,
        signal: options?.signal,
      },
      permissionCheck,
    );
  }
  if (permissionCheck.permission === "exclude") {
    recordAutomaticDecision(
      toolCall,
      "denied",
      "policy",
      engine,
      permissionCheck.reason,
    );
    return {
      approved: false,
      denialReason: "policy",
      message: permissionCheck.reason,
    };
  }

  recordAutomaticDecision(toolCall, "denied", "policy", engine);
  return { approved: false, denialReason: "policy" };
}

// Helper function to track first token time

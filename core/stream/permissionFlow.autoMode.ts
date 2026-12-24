import { t } from "../i18n/index.js";
import type { PermissionEngine } from "../permissions/engine.js";
import type { PreprocessedToolCall } from "../tools/types.js";
import { logger } from "../util/log.js";

import { engineServices } from "../engine/context.js";
import {
  AUTO_SAFE_TOOLS,
  autoModeShouldPrompt,
  classifyAutoAction,
  noteAutoDenial as noteAutoDenialGlobal,
  noteAutoSuccess as noteAutoSuccessGlobal,
} from "../permissions/autoModeBindings.js";
import { ACCEPT_EDITS_MODE_POLICIES } from "../permissions/defaultPolicies.js";
import { checkToolPermission } from "../permissions/toolPermissionChecker.js";
import { resolveRoleModel } from "../services/modelRouting.js";

import type { PermissionApprovalResult } from "./permissionFlow.verdicts.js";

/**
 * Auto mode's decision for a call the base policy would ask about. The order
 * follows the reference implementation: deterministic fast paths first, the
 * model only for what is left, and a failure never counts as consent.
 */
async function resolveAutoModeDecision(
  toolCall: PreprocessedToolCall,
  autoContext?: { llmApi?: any; model?: any; history?: any[] },
  engine?: PermissionEngine,
  signal?: AbortSignal,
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

  if (engine ? engine.denialTracker.shouldPrompt() : autoModeShouldPrompt()) {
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

  // The classifier is a low-risk, high-volume call, so a configured
  // `roles: ["classify"]` model answers it; the conversation's model is the
  // fallback. Routing lives here, not in autoMode.ts, because that module is
  // imported by the permission layer and must not pull in the service graph.
  const routed = resolveRoleModel("classify", { model, llmApi }, () =>
    engineServices().model.getState(),
  );
  const verdict = await classifyAutoAction({
    toolName: toolCall.name,
    toolArgs: toolCall.arguments,
    history: history ?? [],
    actionIndex: history?.length ?? 0,
    llmApi: routed.llmApi,
    model: routed.model,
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

function noteAutoSuccessFor(engine: PermissionEngine | undefined): void {
  if (engine) engine.denialTracker.noteSuccess();
  else noteAutoSuccessGlobal();
}

function noteAutoDenialFor(engine: PermissionEngine | undefined): void {
  if (engine) engine.denialTracker.noteDenial();
  else noteAutoDenialGlobal();
}

export async function autoModeVerdict(
  toolCall: PreprocessedToolCall,
  autoContext: { llmApi?: any; model?: any; history?: any[] } | undefined,
  engine: PermissionEngine | undefined,
  isHeadless: boolean | undefined,
  signal?: AbortSignal,
): Promise<PermissionApprovalResult | undefined> {
  const autoDecision = await resolveAutoModeDecision(
    toolCall,
    autoContext,
    engine,
    signal,
  );
  if (autoDecision.kind === "allow") {
    noteAutoSuccessFor(engine);
    return { approved: true };
  }
  if (autoDecision.kind === "deny") {
    noteAutoDenialFor(engine);
    return {
      approved: false,
      denialReason: "policy",
      message: t("auto.denied", { reason: autoDecision.reason }),
    };
  }
  // "prompt": the circuit breaker tripped or the classifier was
  // unavailable. Headless has nobody to ask, so it fails closed.
  if (isHeadless) {
    noteAutoDenialFor(engine);
    return {
      approved: false,
      denialReason: "policy",
      message: t("auto.denied", { reason: autoDecision.reason }),
    };
  }
  return undefined;
}

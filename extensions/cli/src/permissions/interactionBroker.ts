import type { PermissionDecision } from "core/permissions/types.js";
import { quizService, type QuizItemAnswer } from "core/services/QuizService.js";

import { toolPermissionManager } from "core/permissions/permissionManager.js";

/**
 * One way for a surface to answer the engine's two interactive requests:
 * a tool approval and a question. The TUI and a non-interactive surface differ
 * in the broker they install, not in how a response travels back.
 */
export interface InteractionBroker {
  approve(requestId: string, remember?: boolean): boolean;
  reject(requestId: string): boolean;
  /** Answer with the unified decision vocabulary (once/session/always/deny/denyStop). */
  answer(requestId: string, decision: PermissionDecision): boolean;
  answerQuestion(
    requestId: string,
    answer: string,
    isCustomAnswer?: boolean,
    /** Per-question detail from a multi-question surface. */
    answers?: QuizItemAnswer[],
  ): boolean;
}

export const interactionBroker: InteractionBroker = {
  approve: (requestId, remember = false) =>
    toolPermissionManager.approveRequest(requestId, remember),
  reject: (requestId) => toolPermissionManager.rejectRequest(requestId),
  answer: (requestId, decision) =>
    toolPermissionManager.answerRequest(requestId, decision),
  answerQuestion: (requestId, answer, isCustomAnswer = false, answers) =>
    answers
      ? quizService.answerQuestion(requestId, answer, isCustomAnswer, answers)
      : quizService.answerQuestion(requestId, answer, isCustomAnswer),
};

/**
 * A print or daemon surface has nobody to ask. It refuses instead of inventing
 * consent; the engine reports the refusal as a cancelled tool.
 */
export function createNonInteractiveBroker(): InteractionBroker {
  return {
    approve: () => false,
    reject: () => false,
    answer: () => false,
    answerQuestion: () => false,
  };
}

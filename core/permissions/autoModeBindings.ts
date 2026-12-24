/** CLI binding: classifier logging through the CLI logger. */
import {
  classifyAutoAction as coreClassifyAutoAction,
  type AutoClassifierContext,
  type AutoClassifierVerdict,
} from "./autoMode.js";
import { logger } from "../util/log.js";

export {
  AUTO_DENIAL_LIMITS,
  AUTO_SAFE_TOOLS,
  AutoDenialTracker,
  autoModeShouldPrompt,
  buildAutoClassifierMessages,
  createAutoDenialState,
  defaultAutoDenialTracker,
  noteAutoDenial,
  noteAutoSuccess,
  recordAutoDenial,
  recordAutoSuccess,
  resetAutoDenialState,
  shouldFallbackToPrompting,
} from "./autoMode.js";
export type {
  AutoClassifierContext,
  AutoClassifierHistoryItem,
  AutoClassifierLlmPort,
  AutoClassifierLogger,
  AutoClassifierPromptInput,
  AutoClassifierVerdict,
  AutoDenialState,
} from "./autoMode.js";

export async function classifyAutoAction(
  context: AutoClassifierContext,
): Promise<AutoClassifierVerdict> {
  return coreClassifyAutoAction({ ...context, logger });
}

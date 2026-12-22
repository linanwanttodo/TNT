import { loadProjectChecks } from "../loop/projectChecks.js";
import {
  bashOutputFailed,
  checkOutputExcerpt,
  isProjectEditTool,
  matchProjectChecks,
  verificationPrompt,
  VerificationState,
} from "../loop/verification.js";
import { logger } from "../utils/logger.js";
import { workspaceRoot } from "../utils/workspaceScope.js";

import type { ToolOutcomeDetails } from "./streamChatResponse.types.js";

/**
 * How many times the engine sends the model back to verify before it refuses
 * to call the work done. Each prompt is a failed end-of-turn attempt; a model
 * that keeps fixing between rounds does not spend attempts until it answers.
 */
export const MAX_VERIFICATION_ROUNDS = 2;

export type VerificationDecision =
  | { kind: "done" }
  | { kind: "prompt"; prompt: string }
  | { kind: "failed"; prompt: string };

/**
 * Observes the tools a turn actually ran and decides whether the project's
 * declared checks still owe a result. One instance per non-compacting turn.
 */
export class VerificationPhase {
  private readonly state = new VerificationState();
  private planned = false;
  private rounds = 0;
  private lastEditBatch = -1;

  observe(
    toolName: string,
    succeeded: boolean,
    details?: ToolOutcomeDetails,
    batch = 0,
  ): void {
    if (!details) return;
    if (succeeded && isProjectEditTool(toolName)) {
      this.ensurePlanned();
      this.state.noteEdit();
      this.lastEditBatch = batch;
      return;
    }
    if (toolName !== "Bash" || !this.state.hasEdits) return;
    // A check from the same batch as an edit may have started before that edit
    // landed, so its result says nothing about the changed tree.
    if (batch <= this.lastEditBatch) return;
    const command = details.arguments?.command;
    if (typeof command !== "string") return;
    this.ensurePlanned();
    const matched = matchProjectChecks(command, this.state.checks);
    if (matched.length === 0) return;

    const ok = succeeded && !bashOutputFailed(details.output);
    const output = ok ? undefined : checkOutputExcerpt(details.output);
    for (const check of matched) {
      this.state.record({ checkId: check.id, ok, output });
    }
    logger.debug("Recorded verification check", {
      command,
      checks: matched.map((check) => check.id),
      ok,
    });
  }

  /** What to do when the model stopped calling tools for this round. */
  decide(): VerificationDecision {
    const prompt = verificationPrompt(this.state);
    if (!prompt) return { kind: "done" };
    if (this.rounds >= MAX_VERIFICATION_ROUNDS) {
      logger.warn("Verification did not pass after the retry budget", {
        checks: this.state.checks.map((check) => check.id),
        failures: this.state.failures.map((failure) => failure.checkId),
        pending: this.state.pending.map((check) => check.id),
      });
      return { kind: "failed", prompt };
    }
    this.rounds += 1;
    logger.info("Sending the turn back for verification", {
      attempt: this.rounds,
      checks: this.state.checks.map((check) => check.id),
      failures: this.state.failures.map((failure) => failure.checkId),
      pending: this.state.pending.map((check) => check.id),
    });
    return { kind: "prompt", prompt };
  }

  private ensurePlanned(): void {
    if (this.planned) return;
    this.planned = true;
    this.state.plan(loadProjectChecks(workspaceRoot()));
  }
}

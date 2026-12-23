import { workspaceRoot } from "core/util/workspaceScope.js";

import { loadProjectChecks } from "../loop/projectChecks.js";
import {
  commandResult,
  failureOutput,
  isProjectEditTool,
  matchProjectChecks,
  verificationPrompt,
  VerificationState,
} from "../loop/verification.js";
import { logger } from "../utils/logger.js";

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

    // A command that timed out, was stopped or was moved to the background
    // resolves with text that reads like a result. What the tool reported
    // about the run decides, not the text alone.
    const result = commandResult(details.output, details.outcome);
    if (result.kind === "pending") {
      // The command is still running: the check has not reported a result,
      // so it stays owed instead of being settled by a command in flight.
      logger.debug("Verification check has not reported a result", {
        command,
        checks: matched.map((check) => check.id),
        reason: result.reason,
      });
      return;
    }
    const ok = succeeded && result.kind === "pass";
    const output = ok
      ? undefined
      : failureOutput(
          details.output,
          result.kind === "fail" ? result.reason : undefined,
        );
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

import { resolveAgentState } from "../../../tools/subagent.js";
import {
  handleWorkflowCommand,
  handleWorkflowsCommand,
} from "../../../workflow/commandHandler.js";
import { hostWorkflowDispatch } from "../../../workflow/host.js";
import type { SlashCommandResult } from "../types.js";

/**
 * `/workflow` / `/workflows`: saved-workflow runs with a two-step confirm,
 * run listing and cancellation. The behavior lives in
 * `workflow/commandHandler.ts`; this is only the slash plumbing. Output is
 * screen-only (`localOnly`): run bookkeeping is not conversation content.
 */
export function handleWorkflow(args: string[]): SlashCommandResult {
  return {
    output: handleWorkflowCommand(args, {
      dispatch: hostWorkflowDispatch(resolveAgentState),
    }),
    localOnly: true,
  };
}

export function handleWorkflows(): SlashCommandResult {
  return { output: handleWorkflowsCommand(), localOnly: true };
}

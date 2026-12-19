import { t } from "../../../i18n/index.js";
import type { SlashCommandResult } from "../types.js";

export interface PeerCommandArgs {
  task: string;
  replicas?: number;
  rounds?: number;
  maxTotalCalls?: number;
}

const NUMERIC_FLAGS: Record<string, "replicas" | "rounds" | "maxTotalCalls"> = {
  "--replicas": "replicas",
  "--rounds": "rounds",
  "--budget": "maxTotalCalls",
};

/**
 * `/peer [--replicas N] [--rounds N] [--budget N] <question>`
 *
 * Flags are only read before the question starts, so a question that itself
 * contains `--rounds` keeps it. A flag with a missing or non-numeric value
 * is an error the user sees, not a silent default: they typed a budget, and
 * running with a different one would spend calls they did not approve.
 */
export function parsePeerArgs(
  args: string[],
): { ok: true; value: PeerCommandArgs } | { ok: false; error: string } {
  const value: PeerCommandArgs = { task: "" };
  let index = 0;
  while (index < args.length) {
    const flag = NUMERIC_FLAGS[args[index]];
    if (!flag) {
      break;
    }
    const raw = args[index + 1];
    const parsed = raw === undefined ? NaN : Number(raw);
    if (!Number.isFinite(parsed) || parsed <= 0) {
      return {
        ok: false,
        error: t("peer.flagNeedsNumber", { flag: args[index] }),
      };
    }
    value[flag] = Math.round(parsed);
    index += 2;
  }
  value.task = args.slice(index).join(" ").trim();
  if (!value.task) {
    return { ok: false, error: t("peer.usage") };
  }
  return { ok: true, value };
}

/**
 * The user-triggered form of the Peer tool.
 *
 * It returns a new input rather than running replicas inside the handler:
 * the exploration then rides the main turn, so the turn's stop signal
 * reaches every replica, the synthesis lands in the conversation the user
 * is reading, and the main agent - which holds the conversation the
 * replicas do not - decides what to do with the result. The instruction
 * names the tool and the exact arguments so the manual trigger is not a
 * suggestion the model can quietly turn into a single-agent answer.
 */
export function handlePeerCommand(args: string[] = []): SlashCommandResult {
  const parsed = parsePeerArgs(args);
  if (!parsed.ok) {
    return { output: parsed.error, localOnly: true };
  }
  const { task, replicas, rounds, maxTotalCalls } = parsed.value;
  const toolArgs: Record<string, unknown> = { task };
  if (replicas !== undefined) {
    toolArgs.replicas = replicas;
  }
  if (rounds !== undefined) {
    toolArgs.rounds = rounds;
  }
  if (maxTotalCalls !== undefined) {
    toolArgs.max_total_calls = maxTotalCalls;
  }
  return {
    newInput: [
      "The user explicitly requested a peer exploration with /peer. Call the Peer tool now with exactly these arguments:",
      JSON.stringify(toolArgs),
      "Then report the lead synthesis to the user, including any replica failures or budget limits the result states, and say what you recommend doing next. Do not substitute a single-agent answer for the exploration.",
    ].join("\n\n"),
  };
}

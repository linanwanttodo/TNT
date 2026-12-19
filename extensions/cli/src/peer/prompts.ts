/**
 * What each replica and the lead are actually told.
 *
 * Kept apart from the engine so the wording - which is the protocol: stay on
 * your angle, conclusions only, evidence or it did not happen - can be read
 * and changed without touching scheduling, budgets or stopping.
 */

export function replicaPrompt(options: {
  task: string;
  angle: string;
  replicas: number;
  replica: number;
  round: number;
  messageCapBytes: number;
  ownPrevious?: string;
  boardSnapshot: string;
}): string {
  const { replica, round } = options;
  const parts = [
    `You are peer-${replica + 1}, one of ${options.replicas} replicas of the same model exploring one question in parallel. You cannot modify files; explore and report.`,
    `Question:\n${options.task}`,
    `Your angle: ${options.angle}. Stay on this angle; other replicas cover the others.`,
  ];
  if (round > 1) {
    if (options.ownPrevious) {
      parts.push(
        `Your conclusion from the previous round:\n${options.ownPrevious}`,
      );
    }
    if (options.boardSnapshot) {
      parts.push(
        `Conclusions the other replicas posted to the shared board (conclusions only - their tool output is not shared, and neither is yours):\n\n${options.boardSnapshot}`,
      );
    }
    parts.push(
      "Refine your conclusion: adopt what the others evidenced, challenge what they asserted without evidence, and say plainly where you now disagree. Do not repeat your previous text unchanged.",
    );
  }
  parts.push(
    `Reply with your conclusion only, in at most ${options.messageCapBytes} bytes: the finding, the evidence for it (file:line or command output), and what remains unknown. This text is posted to the shared board verbatim and is all the other replicas and the lead will see of your work.`,
  );
  return parts.join("\n\n");
}

export function leadPrompt(options: {
  task: string;
  replicas: number;
  boardSnapshot: string;
  failures: string[];
}): string {
  const parts = [
    `You are the lead synthesizing ${options.replicas} peer replicas that explored one question in parallel from different angles. You cannot modify files.`,
    `Question:\n${options.task}`,
    `The replicas' final conclusions from the shared board:\n\n${options.boardSnapshot}`,
  ];
  if (options.failures.length > 0) {
    parts.push(
      `Replicas that failed or were cut short (their absence is part of the result - do not paper over it):\n${options.failures.join("\n")}`,
    );
  }
  parts.push(
    "Write the synthesis the main agent will act on: where the replicas agree, where they disagree and which side the evidence favors, the recommended course, and what is still unknown. Attribute claims to replicas (peer-1, peer-2, ...) so the main agent can weigh them. Do not invent evidence none of them reported.",
  );
  return parts.join("\n\n");
}

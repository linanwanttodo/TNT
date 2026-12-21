import { PeerBoard, truncateToBytes, utf8Bytes } from "./board.js";
import { leadPrompt, replicaPrompt } from "./prompts.js";

/**
 * Peer exploration: several replicas of the same model explore one question
 * in parallel, synchronize conclusions through a capped board, and a lead
 * replica synthesizes what they found.
 *
 * The engine owns scheduling, budgets and stopping; it does not own how a
 * replica runs. The caller injects a runner (the tool wires it to the
 * subagent executor, tests wire it to a mock), so every limit below is
 * enforced and observable without a model in the loop.
 *
 * Budget shape: replicas x rounds replica calls plus one lead call, each
 * replica call bounded by a step cap the runner enforces, the whole run by
 * a wall-clock deadline. The planned call count is checked against the
 * caller's ceiling before anything is dispatched, so an over-budget request
 * costs zero model calls and says so.
 */

export const PEER_LIMITS = {
  minReplicas: 2,
  maxReplicas: 5,
  defaultReplicas: 3,
  minRounds: 1,
  maxRounds: 3,
  defaultRounds: 2,
  defaultMaxStepsPerReplica: 40,
  maxStepsPerReplica: 200,
  /** Per board message. Conclusions, not transcripts: 8 KiB is generous. */
  defaultMessageCapBytes: 8 * 1024,
  maxMessageCapBytes: 16 * 1024,
  /** The digest returned to the main conversation stays small on purpose. */
  summaryCapBytes: 8 * 1024,
  defaultDeadlineMs: 10 * 60 * 1000,
  maxDeadlineMs: 30 * 60 * 1000,
  maxTaskBytes: 32 * 1024,
  maxAngleBytes: 512,
} as const;

/**
 * Distinct lenses for replicas that were not given their own. Same model,
 * same question: without different angles the replicas mostly re-derive the
 * same answer and the extra calls buy little.
 */
export const DEFAULT_PEER_ANGLES: readonly string[] = [
  "the most direct approach: what the evidence in the workspace supports first",
  "alternatives and trade-offs: other plausible approaches and what each costs",
  "risks and edge cases: how the obvious answer breaks, and what would falsify it",
  "verification: what can be checked, measured or reproduced to settle the question",
  "prior art in this codebase: existing patterns, helpers and conventions that apply",
];

export interface PeerRequest {
  task: string;
  angles?: readonly string[];
  replicas?: number;
  rounds?: number;
  maxStepsPerReplica?: number;
  /** Ceiling on dispatched model calls, lead included. */
  maxTotalCalls?: number;
  messageCapBytes?: number;
  deadlineMs?: number;
}

export interface NormalizedPeerRequest {
  task: string;
  angles: string[];
  replicas: number;
  rounds: number;
  maxStepsPerReplica: number;
  maxTotalCalls: number;
  plannedCalls: number;
  messageCapBytes: number;
  deadlineMs: number;
  /** Adjustments applied to the caller's numbers, stated in the result. */
  notes: string[];
}

export type PeerNormalizeResult =
  { ok: true; request: NormalizedPeerRequest } | { ok: false; error: string };

function clampInteger(options: {
  value: number | undefined;
  fallback: number;
  min: number;
  max: number;
  label: string;
  notes: string[];
}): number {
  const { value, fallback, min, max, label, notes } = options;
  if (value === undefined || !Number.isFinite(value)) {
    return fallback;
  }
  const rounded = Math.round(value);
  const clamped = Math.min(max, Math.max(min, rounded));
  if (clamped !== rounded) {
    notes.push(`${label} clamped from ${rounded} to ${clamped}`);
  }
  return clamped;
}

export function normalizePeerRequest(raw: PeerRequest): PeerNormalizeResult {
  const task = typeof raw.task === "string" ? raw.task.trim() : "";
  if (!task) {
    return { ok: false, error: "Peer needs a non-empty task." };
  }
  if (utf8Bytes(task) > PEER_LIMITS.maxTaskBytes) {
    return {
      ok: false,
      error: `Peer task is ${utf8Bytes(task)} bytes; the cap is ${PEER_LIMITS.maxTaskBytes}. Summarize the question instead of pasting context into it.`,
    };
  }

  const notes: string[] = [];
  const replicas = clampInteger({
    value: raw.replicas,
    fallback: PEER_LIMITS.defaultReplicas,
    min: PEER_LIMITS.minReplicas,
    max: PEER_LIMITS.maxReplicas,
    label: "replicas",
    notes,
  });
  const rounds = clampInteger({
    value: raw.rounds,
    fallback: PEER_LIMITS.defaultRounds,
    min: PEER_LIMITS.minRounds,
    max: PEER_LIMITS.maxRounds,
    label: "rounds",
    notes,
  });
  const maxStepsPerReplica = clampInteger({
    value: raw.maxStepsPerReplica,
    fallback: PEER_LIMITS.defaultMaxStepsPerReplica,
    min: 1,
    max: PEER_LIMITS.maxStepsPerReplica,
    label: "maxStepsPerReplica",
    notes,
  });
  const messageCapBytes = clampInteger({
    value: raw.messageCapBytes,
    fallback: PEER_LIMITS.defaultMessageCapBytes,
    min: 256,
    max: PEER_LIMITS.maxMessageCapBytes,
    label: "messageCapBytes",
    notes,
  });
  const deadlineMs = clampInteger({
    value: raw.deadlineMs,
    fallback: PEER_LIMITS.defaultDeadlineMs,
    min: 1,
    max: PEER_LIMITS.maxDeadlineMs,
    label: "deadlineMs",
    notes,
  });

  const plannedCalls = replicas * rounds + 1;
  const maxTotalCalls =
    raw.maxTotalCalls === undefined || !Number.isFinite(raw.maxTotalCalls)
      ? plannedCalls
      : Math.round(raw.maxTotalCalls);
  if (maxTotalCalls < plannedCalls) {
    return {
      ok: false,
      error:
        `Peer budget exceeded before dispatch: ${replicas} replicas x ${rounds} rounds + 1 lead = ` +
        `${plannedCalls} model calls, over the ceiling of ${maxTotalCalls}. ` +
        `Lower replicas or rounds, or raise max_total_calls. No calls were made.`,
    };
  }

  const givenAngles = (raw.angles ?? [])
    .filter((angle): angle is string => typeof angle === "string")
    .map((angle) => angle.trim())
    .filter(Boolean)
    .map((angle) => truncateToBytes(angle, PEER_LIMITS.maxAngleBytes).text);
  const angles = Array.from({ length: replicas }, (_, index) =>
    givenAngles.length > 0
      ? givenAngles[index % givenAngles.length]
      : DEFAULT_PEER_ANGLES[index % DEFAULT_PEER_ANGLES.length],
  );

  return {
    ok: true,
    request: {
      task,
      angles,
      replicas,
      rounds,
      maxStepsPerReplica,
      maxTotalCalls,
      plannedCalls,
      messageCapBytes,
      deadlineMs,
      notes,
    },
  };
}

export interface PeerReplicaCall {
  role: "replica" | "lead";
  /** 0-based replica index; -1 for the lead. */
  replica: number;
  /** 1-based round; the lead runs after the last round. */
  round: number;
  prompt: string;
  maxSteps: number;
  signal: AbortSignal;
}

export interface PeerReplicaOutcome {
  success: boolean;
  response: string;
  error?: string;
}

export type PeerReplicaRunner = (
  call: PeerReplicaCall,
) => Promise<PeerReplicaOutcome>;

export type PeerRunStatus =
  "completed" | "partial" | "failed" | "cancelled" | "timed-out";

export interface PeerReplicaReport {
  replica: number;
  angle: string;
  status: "completed" | "degraded" | "failed" | "cancelled";
  roundsCompleted: number;
  /** Last failure, when the replica did not finish cleanly. */
  error?: string;
}

export interface PeerRunResult {
  status: PeerRunStatus;
  /** Lead synthesis, or the fallback digest when the lead could not run. */
  summary: string;
  summarySource: "lead" | "fallback" | "none";
  replicas: PeerReplicaReport[];
  callsUsed: number;
  plannedCalls: number;
  roundsRun: number;
  board: ReturnType<PeerBoard["stats"]>;
  notes: string[];
}

type PeerCallResult =
  { kind: "aborted" } | { kind: "done"; outcome: PeerReplicaOutcome };

/**
 * Run one replica call, settling on abort even if the runner ignores its
 * signal. The runner still receives the signal so a cooperative executor
 * stops the underlying model call; the race only guarantees the engine
 * itself never waits past a stop or the deadline.
 */
async function runCall(
  runner: PeerReplicaRunner,
  call: PeerReplicaCall,
): Promise<PeerCallResult> {
  if (call.signal.aborted) {
    return { kind: "aborted" };
  }
  let onAbort: (() => void) | undefined;
  const aborted = new Promise<PeerCallResult>((resolve) => {
    onAbort = () => resolve({ kind: "aborted" });
    call.signal.addEventListener("abort", onAbort, { once: true });
  });
  try {
    return await Promise.race([
      runner(call).then(
        (outcome): PeerCallResult => ({ kind: "done", outcome }),
        (error: unknown): PeerCallResult => ({
          kind: "done",
          outcome: {
            success: false,
            response: "",
            error: error instanceof Error ? error.message : String(error),
          },
        }),
      ),
      aborted,
    ]);
  } finally {
    if (onAbort) {
      call.signal.removeEventListener("abort", onAbort);
    }
  }
}

interface PeerRunState {
  request: NormalizedPeerRequest;
  board: PeerBoard;
  reports: PeerReplicaReport[];
  alive: Set<number>;
  notes: string[];
}

/**
 * Settle one replica's round: post its conclusion or its failure to the
 * board, update its report, and drop it from later rounds when it produced
 * nothing. The failure itself goes on the board, capped like any message, so
 * the surviving replicas and the lead read the same fact the main agent
 * will: this angle produced nothing.
 */
function recordOutcome(
  state: PeerRunState,
  replica: number,
  round: number,
  callResult: PeerCallResult,
  stopReason: "cancelled" | "timed-out" | undefined,
): void {
  const { request, board, reports, alive, notes } = state;
  const report = reports[replica];
  if (callResult.kind === "aborted") {
    report.status = report.roundsCompleted > 0 ? "degraded" : "cancelled";
    report.error =
      stopReason === "timed-out"
        ? `cut off by the ${request.deadlineMs}ms deadline in round ${round}`
        : `stopped in round ${round}`;
    alive.delete(replica);
    return;
  }
  const outcome = callResult.outcome;
  if (outcome.success && outcome.response.trim()) {
    const posted = board.post({
      from: replica,
      round,
      kind: "conclusion",
      content: outcome.response,
    });
    if (posted.truncated) {
      notes.push(
        `peer-${replica + 1} round ${round} conclusion truncated at the ${request.messageCapBytes}-byte board cap`,
      );
    }
    report.roundsCompleted = round;
    report.status = "completed";
    report.error = undefined;
    return;
  }
  const error = outcome.error?.trim() || "replica returned no conclusion";
  report.error = `round ${round}: ${error}`;
  report.status = report.roundsCompleted > 0 ? "degraded" : "failed";
  alive.delete(replica);
  board.post({
    from: replica,
    round,
    kind: "failure",
    content: `No conclusion. ${error}`,
  });
  notes.push(`peer-${replica + 1} failed in round ${round}: ${error}`);
}

/**
 * Latest conclusions, each cut hard: what returns when the lead cannot run
 * or the run was stopped, without handing the main conversation the whole
 * board.
 */
function fallbackDigest(state: PeerRunState): string {
  const perReplica = Math.max(
    512,
    Math.floor(PEER_LIMITS.summaryCapBytes / state.request.replicas),
  );
  return [...state.board.latestByReplica().entries()]
    .sort((a, b) => a[0] - b[0])
    .filter(([, entry]) => entry.kind === "conclusion")
    .map(
      ([from, entry]) =>
        `[peer-${from + 1}]\n${truncateToBytes(entry.content, perReplica).text}`,
    )
    .join("\n\n");
}

export async function runPeerExploration(options: {
  request: NormalizedPeerRequest;
  runner: PeerReplicaRunner;
  /** External stop: the parent turn's abort signal. */
  signal?: AbortSignal;
  onProgress?: (line: string) => void;
}): Promise<PeerRunResult> {
  const { request, runner } = options;
  const notes = [...request.notes];
  const board = new PeerBoard({
    replicas: request.replicas,
    messageCapBytes: request.messageCapBytes,
    // One conclusion or failure per replica per round is the whole board;
    // anything past that is a bug, and the cap refuses it loudly.
    maxMessages: request.replicas * request.rounds,
  });

  // One controller for the whole run: the external stop and the deadline
  // both land here, and every replica call carries its signal, so a stop
  // reaches replicas already in flight instead of only gating the next round.
  const controller = new AbortController();
  let stopReason: "cancelled" | "timed-out" | undefined;
  const onExternalAbort = () => {
    stopReason ??= "cancelled";
    controller.abort();
  };
  if (options.signal?.aborted) {
    onExternalAbort();
  } else {
    options.signal?.addEventListener("abort", onExternalAbort, {
      once: true,
    });
  }
  const deadline = setTimeout(() => {
    stopReason ??= "timed-out";
    controller.abort();
  }, request.deadlineMs);
  deadline.unref?.();

  const reports: PeerReplicaReport[] = request.angles.map((angle, replica) => ({
    replica,
    angle,
    status: "failed",
    roundsCompleted: 0,
  }));
  const alive = new Set(reports.map((report) => report.replica));
  const state: PeerRunState = { request, board, reports, alive, notes };
  let callsUsed = 0;
  let roundsRun = 0;

  try {
    for (let round = 1; round <= request.rounds; round += 1) {
      if (controller.signal.aborted || alive.size === 0) {
        break;
      }
      roundsRun = round;
      const participants = [...alive].sort((a, b) => a - b);
      options.onProgress?.(
        `Peer round ${round}/${request.rounds}: ${participants.length} replica(s) exploring in parallel.`,
      );

      const outcomes = await Promise.all(
        participants.map(async (replica) => {
          const ownPrevious =
            round > 1
              ? board.latestByReplica().get(replica)?.content
              : undefined;
          callsUsed += 1;
          const outcome = await runCall(runner, {
            role: "replica",
            replica,
            round,
            prompt: replicaPrompt({
              task: request.task,
              angle: request.angles[replica],
              replicas: request.replicas,
              replica,
              round,
              messageCapBytes: request.messageCapBytes,
              ownPrevious:
                board.latestByReplica().get(replica)?.kind === "conclusion"
                  ? ownPrevious
                  : undefined,
              boardSnapshot: round > 1 ? board.snapshotFor(replica) : "",
            }),
            maxSteps: request.maxStepsPerReplica,
            signal: controller.signal,
          });
          return { replica, outcome };
        }),
      );

      for (const { replica, outcome } of outcomes) {
        recordOutcome(state, replica, round, outcome, stopReason);
      }
    }

    const anyConclusion = [...board.latestByReplica().values()].some(
      (entry) => entry.kind === "conclusion",
    );
    const failures = reports
      .filter((report) => report.status !== "completed")
      .map(
        (report) =>
          `- peer-${report.replica + 1} (${report.angle}): ${report.status}${report.error ? ` - ${report.error}` : ""}`,
      );

    let summary = "";
    let summarySource: PeerRunResult["summarySource"] = "none";

    if (anyConclusion && !controller.signal.aborted) {
      options.onProgress?.("Peer lead synthesizing the board.");
      callsUsed += 1;
      const leadOutcome = await runCall(runner, {
        role: "lead",
        replica: -1,
        round: roundsRun,
        prompt: leadPrompt({
          task: request.task,
          replicas: request.replicas,
          boardSnapshot: board.snapshotForLead(),
          failures,
        }),
        maxSteps: request.maxStepsPerReplica,
        signal: controller.signal,
      });
      if (
        leadOutcome.kind === "done" &&
        leadOutcome.outcome.success &&
        leadOutcome.outcome.response.trim()
      ) {
        summary = truncateToBytes(
          leadOutcome.outcome.response.trim(),
          PEER_LIMITS.summaryCapBytes,
        ).text;
        summarySource = "lead";
      } else {
        const reason =
          leadOutcome.kind === "aborted"
            ? "the run was stopped during synthesis"
            : leadOutcome.outcome.error?.trim() ||
              "the lead returned no synthesis";
        notes.push(
          `lead synthesis failed (${reason}); returning the board digest instead`,
        );
      }
    }

    if (!summary && anyConclusion) {
      summary = fallbackDigest(state);
      summarySource = "fallback";
    }

    const completed = reports.filter(
      (report) => report.status === "completed",
    ).length;
    const status: PeerRunStatus = stopReason
      ? stopReason
      : anyConclusion
        ? completed === reports.length && summarySource === "lead"
          ? "completed"
          : "partial"
        : "failed";

    return {
      status,
      summary,
      summarySource,
      replicas: reports,
      callsUsed,
      plannedCalls: request.plannedCalls,
      roundsRun,
      board: board.stats(),
      notes,
    };
  } finally {
    clearTimeout(deadline);
    options.signal?.removeEventListener("abort", onExternalAbort);
  }
}

/**
 * The compact digest the main conversation receives. Replica transcripts
 * never return; this header plus the capped summary is the whole context
 * cost of the run, and the accounting line states it.
 */
export function formatPeerResult(result: PeerRunResult): string {
  const lines = [
    `Peer exploration ${result.status}: ${result.replicas.length} replicas, ${result.roundsRun} round(s) run, ${result.callsUsed}/${result.plannedCalls} model calls used.`,
    ...result.replicas.map(
      (report) =>
        `- peer-${report.replica + 1} [${report.status}, ${report.roundsCompleted} round(s)] ${report.angle}${report.error ? ` - ${report.error}` : ""}`,
    ),
    `Board: ${result.board.messages} message(s), ${result.board.storedBytes} bytes stored, per-message cap ${result.board.messageCapBytes} bytes, snapshot bound ${result.board.snapshotByteBound} bytes per replica${result.board.truncatedMessages ? `, ${result.board.truncatedMessages} truncated` : ""}${result.board.droppedMessages ? `, ${result.board.droppedMessages} dropped` : ""}. Only conclusions were shared between replicas; replica transcripts stay in their child sessions.`,
  ];
  if (result.notes.length > 0) {
    lines.push(`Notes:\n${result.notes.map((note) => `- ${note}`).join("\n")}`);
  }
  if (result.summary) {
    lines.push(
      result.summarySource === "lead"
        ? `Lead synthesis:\n${result.summary}`
        : `Board digest (no lead synthesis):\n${result.summary}`,
    );
  } else {
    lines.push(
      "No replica produced a conclusion. Treat this exploration as not done; the failures above are the result.",
    );
  }
  return lines.join("\n\n");
}

import fs from "fs";
import path from "path";

import { getSessionRoot } from "../session/paths.js";

/**
 * The explicit phases of one agent turn. The stream loop still drives its own
 * iteration, but every externally visible boundary is recorded as a transition
 * in this graph so a turn's history can be replayed and an interrupted process
 * can be recovered to a known state.
 */
export type TurnPhase =
  | "created"
  | "preparing"
  | "requesting"
  | "streaming"
  | "executing_tools"
  | "awaiting_permission"
  | "awaiting_answer"
  | "compacting"
  | "settling"
  | "completed"
  | "interrupted"
  | "failed";

export type TurnTransitionTrigger =
  | "start"
  | "request_started"
  | "first_chunk"
  | "tool_batch_started"
  | "permission_requested"
  | "permission_resolved"
  | "question_requested"
  | "question_answered"
  | "compaction_started"
  | "compaction_finished"
  | "response_complete"
  | "turn_completed"
  | "turn_interrupted"
  | "turn_failed"
  | "crash_recovery";

export interface TurnTransitionRecord {
  seq: number;
  timestamp: number;
  from: TurnPhase;
  to: TurnPhase;
  trigger: TurnTransitionTrigger;
}

export class IllegalTurnTransitionError extends Error {
  constructor(
    readonly from: TurnPhase,
    readonly to: TurnPhase,
    readonly trigger: string,
  ) {
    super(`Illegal turn transition: ${from} --${trigger}--> ${to}`);
    this.name = "IllegalTurnTransitionError";
  }
}

const TERMINAL: ReadonlySet<TurnPhase> = new Set([
  "completed",
  "interrupted",
  "failed",
]);

const ACTIVE: readonly TurnPhase[] = [
  "created",
  "preparing",
  "requesting",
  "streaming",
  "executing_tools",
  "awaiting_permission",
  "awaiting_answer",
  "compacting",
  "settling",
];

function endsPhase(to: TurnPhase, trigger: TurnTransitionTrigger): boolean {
  if (trigger === "turn_interrupted") return to === "interrupted";
  if (trigger === "turn_failed" || trigger === "crash_recovery") {
    return to === "failed";
  }
  return trigger === "turn_completed" && to === "completed";
}

/**
 * The allowed edges. Terminal phases have none; every active phase can end by
 * interrupt, failure or a trusted crash recovery.
 */
const TRANSITIONS: Record<
  TurnPhase,
  Partial<Record<TurnTransitionTrigger, TurnPhase[]>>
> = {
  created: {
    start: ["preparing"],
    turn_failed: ["failed"],
    turn_interrupted: ["interrupted"],
  },
  preparing: {
    request_started: ["requesting"],
    turn_failed: ["failed"],
    turn_interrupted: ["interrupted"],
  },
  requesting: {
    first_chunk: ["streaming"],
    response_complete: ["settling"],
    tool_batch_started: ["executing_tools"],
    question_requested: ["awaiting_answer"],
    compaction_started: ["compacting"],
    turn_failed: ["failed"],
    turn_interrupted: ["interrupted"],
  },
  streaming: {
    tool_batch_started: ["executing_tools"],
    response_complete: ["settling"],
    compaction_started: ["compacting"],
    turn_failed: ["failed"],
    turn_interrupted: ["interrupted"],
  },
  executing_tools: {
    permission_requested: ["awaiting_permission"],
    question_requested: ["awaiting_answer"],
    tool_batch_started: ["executing_tools"],
    request_started: ["requesting"],
    response_complete: ["settling"],
    compaction_started: ["compacting"],
    turn_failed: ["failed"],
    turn_interrupted: ["interrupted"],
  },
  awaiting_permission: {
    permission_resolved: ["executing_tools"],
    tool_batch_started: ["executing_tools"],
    request_started: ["requesting"],
    response_complete: ["settling"],
    turn_failed: ["failed"],
    turn_interrupted: ["interrupted"],
  },
  awaiting_answer: {
    question_answered: ["executing_tools"],
    tool_batch_started: ["executing_tools"],
    request_started: ["requesting"],
    response_complete: ["settling"],
    turn_failed: ["failed"],
    turn_interrupted: ["interrupted"],
  },
  compacting: {
    compaction_finished: ["requesting"],
    request_started: ["requesting"],
    response_complete: ["settling"],
    turn_failed: ["failed"],
    turn_interrupted: ["interrupted"],
  },
  settling: {
    turn_completed: ["completed"],
    turn_failed: ["failed"],
    turn_interrupted: ["interrupted"],
  },
  completed: {},
  interrupted: {},
  failed: {},
};

export function canTransition(
  from: TurnPhase,
  trigger: TurnTransitionTrigger,
  to?: TurnPhase,
): boolean {
  if (TERMINAL.has(from)) return false;
  if (trigger === "turn_interrupted")
    return to === undefined || to === "interrupted";
  if (trigger === "turn_failed" || trigger === "crash_recovery") {
    return to === undefined || to === "failed";
  }
  const allowed = TRANSITIONS[from]?.[trigger];
  if (!allowed) return false;
  return to === undefined || allowed.includes(to);
}

export interface TurnLogReplay {
  state: TurnPhase;
  records: TurnTransitionRecord[];
  truncated: boolean;
}

/** Append-only JSONL log for one turn. */
export class TurnEventLog {
  readonly file: string;
  private records: TurnTransitionRecord[] = [];

  constructor(file: string) {
    this.file = file;
    fs.mkdirSync(path.dirname(file), { recursive: true });
    const existing = replayTurnLogFile(file);
    if (existing.truncated) {
      const body = existing.records
        .map((record) => `${JSON.stringify(record)}\n`)
        .join("");
      fs.writeFileSync(file, body, "utf8");
    }
    this.records = existing.records;
  }

  append(record: TurnTransitionRecord): void {
    this.records.push(record);
    fs.appendFileSync(this.file, `${JSON.stringify(record)}\n`, "utf8");
  }

  snapshot(): TurnTransitionRecord[] {
    return [...this.records];
  }

  get length(): number {
    return this.records.length;
  }
}

export function replayTurnLogFile(file: string): TurnLogReplay {
  const records: TurnTransitionRecord[] = [];
  if (!fs.existsSync(file)) {
    return { state: "created", records, truncated: false };
  }
  const lines = fs.readFileSync(file, "utf8").split("\n");
  let truncated = false;
  for (const line of lines) {
    if (line.trim() === "") continue;
    try {
      const record = JSON.parse(line) as TurnTransitionRecord;
      if (
        typeof record.from !== "string" ||
        typeof record.to !== "string" ||
        typeof record.trigger !== "string"
      ) {
        truncated = true;
        continue;
      }
      records.push(record);
    } catch {
      truncated = true;
    }
  }
  const state = records.length > 0 ? records[records.length - 1].to : "created";
  return { state, records, truncated };
}

export function defaultTurnLogPath(sessionId: string, turnId: string): string {
  const safeTurn = turnId.replace(/[^A-Za-z0-9._-]/g, "_");
  return path.join(getSessionRoot(sessionId), "turns", `${safeTurn}.jsonl`);
}

export interface TurnStateMachineOptions {
  sessionId: string;
  turnId: string;
  /** Overrides the per-session log directory; tests use a temp dir. */
  logFile?: string;
  onTransition?: (record: TurnTransitionRecord) => void;
}

export class TurnStateMachine {
  private phase: TurnPhase = "created";
  private seq = 0;
  readonly log: TurnEventLog;
  private readonly onTransition?: (record: TurnTransitionRecord) => void;

  constructor(options: TurnStateMachineOptions) {
    const file =
      options.logFile ?? defaultTurnLogPath(options.sessionId, options.turnId);
    this.log = new TurnEventLog(file);
    this.onTransition = options.onTransition;
    const replay = replayTurnLogFile(file);
    if (replay.records.length > 0) {
      this.phase = replay.state;
      this.seq = replay.records[replay.records.length - 1].seq;
    }
  }

  get state(): TurnPhase {
    return this.phase;
  }

  get isTerminal(): boolean {
    return TERMINAL.has(this.phase);
  }

  transition(
    trigger: TurnTransitionTrigger,
    to?: TurnPhase,
  ): TurnTransitionRecord {
    if (this.isTerminal) {
      throw new IllegalTurnTransitionError(
        this.phase,
        to ?? this.phase,
        trigger,
      );
    }
    let target = to;
    if (trigger === "turn_interrupted") target = target ?? "interrupted";
    else if (trigger === "turn_failed" || trigger === "crash_recovery") {
      target = target ?? "failed";
    } else if (!target) {
      const allowed = TRANSITIONS[this.phase]?.[trigger];
      target = allowed?.[0];
    }
    if (!target || !canTransition(this.phase, trigger, target)) {
      throw new IllegalTurnTransitionError(
        this.phase,
        target ?? this.phase,
        trigger,
      );
    }
    const record: TurnTransitionRecord = {
      seq: ++this.seq,
      timestamp: Date.now(),
      from: this.phase,
      to: target,
      trigger,
    };
    this.phase = target;
    this.log.append(record);
    this.onTransition?.(record);
    return record;
  }

  /**
   * Recover a log left behind by a crashed process: a torn tail line is ignored
   * by the replay, and a non-terminal phase is closed as failed. Returns the
   * recovered final state.
   */
  recover(): TurnPhase {
    if (!this.isTerminal) {
      this.transition("crash_recovery", "failed");
    }
    return this.phase;
  }
}

export function createTurnStateMachine(
  options: TurnStateMachineOptions,
): TurnStateMachine {
  return new TurnStateMachine(options);
}

export {
  ACTIVE as ACTIVE_TURN_PHASES,
  TERMINAL as TERMINAL_TURN_PHASES,
  endsPhase,
};

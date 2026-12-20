/**
 * Autonomous goals: user-set directions that a local heartbeat wakes up to
 * iterate on. The store is deliberately host-agnostic: CLI, IDE host and
 * scheduled-task runner share the same files and rules.
 */

export type AutonomousGoalStatus =
  "queued" | "active" | "paused" | "blocked" | "done" | "dropped";

export type AutonomousGoalSource = "user" | "agent-proposed";

export interface AutonomousGoalBudget {
  maxTokens?: number;
  maxCostUsd?: number;
  maxWallMinutes?: number;
  /** Maximum number of heartbeat runs, including the first one. */
  maxRuns?: number;
}

export interface AutonomousGoalSpent {
  tokens: number;
  costUsd: number;
  runs: number;
  startedAt?: string;
}

export interface AutonomousGoal {
  id: string;
  title: string;
  detail: string;
  source: AutonomousGoalSource;
  status: AutonomousGoalStatus;
  priority: number;
  /** Workspace/repository root this goal may modify. */
  workspace: string;
  budget: AutonomousGoalBudget;
  spent: AutonomousGoalSpent;
  nextRunAt?: string;
  lastReportAt?: string;
  blockers: string[];
  /** Parent direction for a subgoal agent-proposed within an active user goal. */
  parentId?: string;
  /**
   * Agent proposals outside an active leader-set direction wait for user
   * approval; user goals and subgoals inside a direction do not.
   */
  requiresConfirmation: boolean;
  /** Set while a heartbeat run is in flight; cleared on settle or recovery. */
  runningSince?: string;
  consecutiveFailures: number;
  /** Consecutive reports without verified progress (stagnation guard). */
  consecutiveNoProgress: number;
  createdAt: string;
  updatedAt: string;
}

export interface AutonomousReport {
  goalId: string;
  at: string;
  /** What this run did, in a sentence or two. */
  summary: string;
  /** Commands/tests/CI/commits backing the summary; empty means no evidence. */
  evidence: string[];
  /** Verified progress, not merely activity. */
  progress: boolean;
  spent?: { tokens?: number; costUsd?: number };
  nextStep?: string;
  blockers?: string[];
  interrupted?: boolean;
}

export interface AddAutonomousGoalInput {
  title: string;
  detail: string;
  source?: AutonomousGoalSource;
  priority?: number;
  workspace: string;
  budget?: AutonomousGoalBudget;
  parentId?: string;
  /** Only honored for direct user goals; agent proposals start queued. */
  status?: "queued" | "active";
}

export interface RedirectAutonomousGoalInput {
  title?: string;
  detail?: string;
  priority?: number;
  budget?: AutonomousGoalBudget;
  nextRunAt?: string;
}

export interface RecordReportInput {
  summary: string;
  evidence?: string[];
  progress: boolean;
  tokens?: number;
  costUsd?: number;
  nextStep?: string;
  blockers?: string[];
  failed?: boolean;
}

export class AutonomousGoalError extends Error {
  readonly code:
    | "invalid"
    | "notFound"
    | "cannotStart"
    | "budgetExhausted"
    | "workspaceBusy";

  constructor(code: AutonomousGoalError["code"], message: string) {
    super(message);
    this.name = "AutonomousGoalError";
    this.code = code;
  }
}

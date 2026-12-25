import { resolvePowerPolicy, type PowerPolicy } from "../util/powerPolicy.js";
import { getPowerState } from "../util/powerState.js";

import {
  AutonomousHeartbeatRunner,
  type AutonomousHeartbeatContext,
  type AutonomousHeartbeatTickResult,
  type AutonomousRunResult,
} from "./heartbeat.js";
import type { AutonomousGoalStore } from "./store.js";

export const DEFAULT_AUTONOMOUS_HOST_TICK_MS = 20_000;

/**
 * Leader lock shape the host needs. `SchedulerLock` in core/scheduled already
 * has this interface; the host takes it injected so tests and hosts can share
 * one lock implementation without the runtime coupling to a file path.
 */
export interface AutonomousGoalLock {
  readonly isHeld: boolean;
  tryAcquire(owner: string): boolean;
  heartbeat(owner: string): void;
  release(): void;
}

export interface AutonomousHostPowerPolicy {
  pauseAutonomousGoals: boolean;
  level?: string;
  warning?: string;
}

export interface AutonomousGoalHostOptions {
  store: AutonomousGoalStore;
  runGoal: (
    context: AutonomousHeartbeatContext,
  ) => Promise<AutonomousRunResult>;
  lock: AutonomousGoalLock;
  owner: string;
  /** How often the host checks power and due goals; defaults to 20 seconds. */
  tickMs?: number;
  now?: () => number;
  timeZone?: string;
  /** Battery policy source; defaults to sampling the OS power state. */
  getPowerPolicy?: () => Promise<AutonomousHostPowerPolicy>;
  /** Called when the policy starts pausing autonomous runs. */
  onPowerPaused?: (policy: AutonomousHostPowerPolicy) => void;
}

export interface AutonomousGoalHostTickResult {
  nowMs: number;
  skipped?: "not-leader" | "paused-by-power" | "already-running" | "stopped";
  pausedByPower: boolean;
  heartbeat?: AutonomousHeartbeatTickResult;
}

async function defaultPowerPolicy(): Promise<PowerPolicy> {
  try {
    return resolvePowerPolicy(await getPowerState());
  } catch {
    return resolvePowerPolicy(null);
  }
}

/**
 * Host-side autonomous goal runner. It owns a leader lock (the same
 * single-instance contract scheduled tasks use), runs startup recovery once
 * after winning the lock, and checks the battery policy before every tick.
 * A critical battery skips the tick without changing any goal: goals resume
 * on the next tick once power returns.
 */
export class AutonomousGoalHost {
  private readonly heartbeat: AutonomousHeartbeatRunner;
  private readonly lock: AutonomousGoalLock;
  private readonly owner: string;
  private readonly tickMs: number;
  private readonly now: () => number;
  private readonly getPowerPolicy: () => Promise<AutonomousHostPowerPolicy>;
  private readonly onPowerPaused?: (policy: AutonomousHostPowerPolicy) => void;
  private timer: ReturnType<typeof setInterval> | null = null;
  private started = false;
  private tickInProgress = false;
  private powerPaused = false;

  constructor(options: AutonomousGoalHostOptions) {
    this.heartbeat = new AutonomousHeartbeatRunner({
      store: options.store,
      runGoal: options.runGoal,
      now: options.now,
      timeZone: options.timeZone,
      intervalMs: options.tickMs,
    });
    this.lock = options.lock;
    this.owner = options.owner;
    this.tickMs =
      typeof options.tickMs === "number" &&
      Number.isFinite(options.tickMs) &&
      options.tickMs > 0
        ? options.tickMs
        : DEFAULT_AUTONOMOUS_HOST_TICK_MS;
    this.now = options.now ?? Date.now;
    this.getPowerPolicy = options.getPowerPolicy ?? defaultPowerPolicy;
    this.onPowerPaused = options.onPowerPaused;
  }

  get isLeader(): boolean {
    return this.started && this.lock.isHeld;
  }

  /**
   * Acquire the leader lock and begin polling. Returns false when another
   * process owns the lock; that host stays a follower and runs nothing.
   */
  start(): boolean {
    if (this.started) {
      return true;
    }
    if (!this.lock.tryAcquire(this.owner)) {
      return false;
    }
    this.started = true;
    this.heartbeat.reset();
    this.heartbeat.recoverOnStartup();
    this.timer = setInterval(() => {
      this.lock.heartbeat(this.owner);
      void this.tick().catch(() => {
        // Per-goal failures are persisted by the runner; keep polling.
      });
    }, this.tickMs);
    (this.timer as { unref?: () => void }).unref?.();
    void this.tick().catch(() => {
      // The first tick is best-effort like the interval ticks.
    });
    return true;
  }

  stop(): void {
    if (this.timer !== null) {
      clearInterval(this.timer);
      this.timer = null;
    }
    this.heartbeat.stop();
    if (this.started) {
      this.started = false;
      this.lock.release();
    }
  }

  /** Run one due check preceded by the battery policy gate. */
  async tick(nowMs?: number): Promise<AutonomousGoalHostTickResult> {
    const effectiveNow = nowMs ?? this.now();
    if (!this.isLeader) {
      return {
        nowMs: effectiveNow,
        skipped: "not-leader",
        pausedByPower: false,
      };
    }
    if (this.tickInProgress) {
      return {
        nowMs: effectiveNow,
        skipped: "already-running",
        pausedByPower: false,
      };
    }
    this.tickInProgress = true;
    try {
      const policy = await this.resolvePowerPolicy();
      if (policy.pauseAutonomousGoals) {
        if (!this.powerPaused) {
          this.powerPaused = true;
          this.onPowerPaused?.(policy);
        }
        return {
          nowMs: effectiveNow,
          skipped: "paused-by-power",
          pausedByPower: true,
        };
      }
      this.powerPaused = false;
      const heartbeat = await this.heartbeat.runOnce(effectiveNow);
      if (heartbeat.skipped === "stopped") {
        return {
          nowMs: effectiveNow,
          skipped: "stopped",
          pausedByPower: false,
          heartbeat,
        };
      }
      return { nowMs: effectiveNow, pausedByPower: false, heartbeat };
    } finally {
      this.tickInProgress = false;
    }
  }

  private async resolvePowerPolicy(): Promise<AutonomousHostPowerPolicy> {
    try {
      return await this.getPowerPolicy();
    } catch {
      return { pauseAutonomousGoals: false };
    }
  }
}

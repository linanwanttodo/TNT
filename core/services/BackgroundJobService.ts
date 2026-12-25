import { ChildProcess, spawn } from "child_process";

import { logger } from "../util/log.js";

export type BackgroundJobStatus =
  "pending" | "running" | "completed" | "failed" | "cancelled";

/**
 * What launched the job. The footer collapses counts per kind (`1 shell`,
 * `1 shell · 1 monitor`), so a new producer declares itself here instead of
 * every label site learning it.
 */
export type BackgroundJobKind = "shell" | "monitor" | "polled";

export interface BackgroundJob {
  id: string;
  status: BackgroundJobStatus;
  kind: BackgroundJobKind;
  command: string;
  output: string;
  exitCode: number | null;
  startTime: Date;
  endTime: Date | null;
  error?: string;
  /**
   * The session that started the job. The service is a process-wide
   * singleton, and in the IDE several sessions share one extension host:
   * without an owner, session B could read (CheckBackgroundJob is
   * readonly, so no approval) or cancel session A's background command
   * output just by knowing or guessing its id. Model-facing access goes
   * through the *ForSession methods / scoped refresh+cancel; unscoped
   * access is for the human's own UI and process teardown. Undefined
   * only for jobs created without a session context, which no session
   * may then claim.
   */
  sessionId?: string;
}

const MAX_CONCURRENT_JOBS = 5;
const MAX_OUTPUT_LINES = 1000;

export interface PolledJobResult {
  done: boolean;
  output: string;
  exitCode?: number | null;
  signal?: string | null;
  error?: string;
}

/**
 * A job whose process belongs to someone else, such as the editor's terminal.
 * Polling replaces the captured output, because the owner already returns the
 * whole buffer rather than an increment.
 */
export interface PolledJob {
  poll(): Promise<PolledJobResult>;
  cancel?(): Promise<void>;
}

/**
 * Service for managing background job execution and lifecycle
 * Handles spawning, tracking, and cleanup of background processes
 */
let exitHookRegistered = false;

/**
 * Ends a job's whole process tree. The job leads its own group, so the signal
 * goes to the group: otherwise the processes it started outlive it.
 *
 * `escalate` waits five seconds before SIGKILL, which only an alive event loop
 * can do. The exit sweep passes false — there is no loop left to run a timer,
 * so the group gets TERM and then KILL back to back.
 * @param child - the job's process.
 * @param escalate - whether to wait before escalating to SIGKILL.
 */
function terminateJob(child: ChildProcess, escalate: boolean): void {
  const signalGroup = (signal: NodeJS.Signals) => {
    if (child.pid !== undefined && process.platform !== "win32") {
      try {
        process.kill(-child.pid, signal);
        return;
      } catch {
        // The group is already gone; the direct kill is then a no-op.
      }
    }
    child.kill(signal);
  };

  signalGroup("SIGTERM");
  if (!escalate) {
    signalGroup("SIGKILL");
    return;
  }

  const timer = setTimeout(() => signalGroup("SIGKILL"), 5_000);
  timer.unref();
  // A group id can be reused once the job is gone; a pending escalation must
  // not aim at whatever owns it then.
  child.once("exit", () => clearTimeout(timer));
}

export class BackgroundJobService {
  private jobs: Map<string, BackgroundJob> = new Map();
  private processes: Map<string, ChildProcess> = new Map();
  private polled: Map<string, { sessionId: string; job: PolledJob }> =
    new Map();
  private cancelHooks: Map<string, () => void> = new Map();
  private listeners = new Set<() => void>();
  private version = 0;

  constructor() {
    // A background job cannot be checked once the process that tracked it is
    // gone, and several exits bypass the graceful path, so sweep on the way out.
    // Registered once for the process, not once per instance.
    if (!exitHookRegistered) {
      exitHookRegistered = true;
      process.once("exit", () => this.killAllJobs());
    }
  }

  /**
   * The composer's task indicator reads the job list through this store: the
   * lifecycle methods bump the version and the hook re-renders on it.
   */
  subscribe(listener: () => void): () => void {
    this.listeners.add(listener);
    return () => {
      this.listeners.delete(listener);
    };
  }

  getVersion(): number {
    return this.version;
  }

  private notify(): void {
    this.version++;
    for (const listener of this.listeners) {
      listener();
    }
  }

  private jobCounter = 0;

  createJob(
    command: string,
    kind: BackgroundJobKind = "shell",
    sessionId?: string,
  ): BackgroundJob | null {
    const runningCount = this.getRunningJobCount();
    if (runningCount >= MAX_CONCURRENT_JOBS) {
      logger.warn(
        `Cannot create background job: limit of ${MAX_CONCURRENT_JOBS} reached`,
      );
      return null;
    }

    const id = `bg-${++this.jobCounter}-${Date.now()}`;
    const job: BackgroundJob = {
      id,
      status: "pending",
      kind,
      command,
      output: "",
      exitCode: null,
      startTime: new Date(),
      endTime: null,
      sessionId,
    };

    this.jobs.set(id, job);
    this.notify();
    return job;
  }

  startJob(
    jobId: string,
    shell: string,
    args: string[],
    cwd?: string,
  ): ChildProcess | null {
    const job = this.jobs.get(jobId);
    if (!job) {
      logger.error(`Cannot start job ${jobId}: job not found`);
      return null;
    }

    job.status = "running";

    // Its own process group, so cancelling the job reaches what the job
    // started. Windows has no process groups.
    const child = spawn(shell, args, {
      stdio: "pipe",
      detached: process.platform !== "win32",
      // Explicit cwd: the foreground path runs in the workspace, and a
      // background job inheriting the host process's cwd (the extension
      // host's directory in the IDE) made relative paths resolve
      // somewhere the user never pointed at.
      cwd,
    });
    this.processes.set(jobId, child);
    this.notify();

    child.stdout?.setEncoding("utf8");
    child.stderr?.setEncoding("utf8");

    child.stdout?.on("data", (data: string) => {
      this.appendOutput(jobId, data);
    });

    child.stderr?.on("data", (data: string) => {
      this.appendOutput(jobId, data);
    });

    child.on("close", (code: number | null) => {
      this.completeJob(jobId, code ?? 0);
    });

    child.on("error", (error: Error) => {
      this.failJob(jobId, error.message);
    });

    return child;
  }

  createJobWithProcess(
    command: string,
    child: ChildProcess,
    existingOutput: string = "",
    kind: BackgroundJobKind = "shell",
    sessionId?: string,
  ): BackgroundJob | null {
    const runningCount = this.getRunningJobCount();
    if (runningCount >= MAX_CONCURRENT_JOBS) {
      logger.warn(
        `Cannot create background job: limit of ${MAX_CONCURRENT_JOBS} reached`,
      );
      return null;
    }

    const id = `bg-${++this.jobCounter}-${Date.now()}`;
    const job: BackgroundJob = {
      id,
      status: "running",
      kind,
      command,
      output: existingOutput,
      exitCode: null,
      startTime: new Date(),
      endTime: null,
      sessionId,
    };

    this.jobs.set(id, job);
    this.processes.set(id, child);
    this.notify();

    child.stdout?.setEncoding("utf8");
    child.stderr?.setEncoding("utf8");

    child.stdout?.on("data", (data: string) => {
      this.appendOutput(id, data);
    });

    child.stderr?.on("data", (data: string) => {
      this.appendOutput(id, data);
    });

    child.on("close", (code: number | null) => {
      this.completeJob(id, code ?? 0);
    });

    child.on("error", (error: Error) => {
      this.failJob(id, error.message);
    });

    return job;
  }

  registerPolledJob(
    command: string,
    job: PolledJob,
    sessionId: string,
    existingOutput: string = "",
    kind: BackgroundJobKind = "shell",
  ): BackgroundJob | null {
    const runningCount = this.getRunningJobCount();
    if (runningCount >= MAX_CONCURRENT_JOBS) {
      logger.warn(
        `Cannot create background job: limit of ${MAX_CONCURRENT_JOBS} reached`,
      );
      return null;
    }

    const id = `bg-${++this.jobCounter}-${Date.now()}`;
    const created: BackgroundJob = {
      id,
      status: "running",
      kind,
      command,
      output: existingOutput,
      exitCode: null,
      startTime: new Date(),
      endTime: null,
      sessionId,
    };

    this.jobs.set(id, created);
    this.polled.set(id, { sessionId, job });
    this.notify();
    return created;
  }

  /**
   * Refresh one polled job before a caller reads its output and status.
   * With `sessionId`, a job owned by another session is reported as
   * absent (and not polled — polling an editor terminal has side
   * effects), so a foreign id is indistinguishable from a typo.
   */
  async refreshJob(
    jobId: string,
    sessionId?: string,
  ): Promise<BackgroundJob | undefined> {
    const job = this.jobs.get(jobId);
    if (sessionId !== undefined && job?.sessionId !== sessionId) {
      return undefined;
    }
    const entry = this.polled.get(jobId);
    if (!job || !entry) return job;
    if (job.status !== "running" && job.status !== "pending") return job;

    try {
      const result = await entry.job.poll();
      this.setOutput(jobId, result.output);
      if (result.error) {
        this.failJob(jobId, result.error);
      } else if (result.done) {
        this.completeJob(jobId, result.exitCode ?? (result.signal ? 1 : 0));
      }
    } catch (error) {
      this.failJob(
        jobId,
        error instanceof Error ? error.message : String(error),
      );
    }

    return this.jobs.get(jobId);
  }

  /** Stop polled terminals, optionally only those of one session. */
  async cancelPolledJobs(sessionId?: string): Promise<void> {
    const entries = [...this.polled.entries()].filter(
      ([, entry]) => sessionId === undefined || entry.sessionId === sessionId,
    );
    await Promise.all(
      entries.map(async ([id, entry]) => {
        // Claim the entry first so cancelJob does not cancel it a second
        // time; this path waits for the owner, the single-job path does not.
        this.polled.delete(id);
        try {
          await entry.job.cancel?.();
        } catch {
          // The client may already have closed the terminal.
        }
        this.cancelJob(id);
      }),
    );
  }

  private setOutput(jobId: string, output: string): void {
    const job = this.jobs.get(jobId);
    if (!job) return;
    const lines = output.split("\n");
    job.output =
      lines.length > MAX_OUTPUT_LINES
        ? lines.slice(-MAX_OUTPUT_LINES).join("\n")
        : output;
  }

  // todo: improve write efficiency with ring buffer or similar
  appendOutput(jobId: string, data: string): void {
    const job = this.jobs.get(jobId);
    if (job) {
      job.output += data;
      const lines = job.output.split("\n");
      if (lines.length > MAX_OUTPUT_LINES) {
        job.output = lines.slice(-MAX_OUTPUT_LINES).join("\n");
      }
    }
  }

  completeJob(jobId: string, exitCode: number): void {
    const job = this.jobs.get(jobId);
    if (job) {
      if (job.status === "cancelled") {
        return;
      }
      job.status = exitCode === 0 ? "completed" : "failed";
      job.exitCode = exitCode;
      job.endTime = new Date();
      this.processes.delete(jobId);
      this.polled.delete(jobId);
      this.cancelHooks.delete(jobId);
      this.notify();
    }
  }

  failJob(jobId: string, error: string): void {
    const job = this.jobs.get(jobId);
    if (job) {
      // A cancelled job's outcome is the cancellation: a command stopped that
      // way also ends badly, and that report must not overwrite the decision
      // the human made.
      if (job.status === "cancelled") {
        return;
      }
      job.status = "failed";
      job.error = error;
      job.endTime = new Date();
      this.processes.delete(jobId);
      this.polled.delete(jobId);
      this.cancelHooks.delete(jobId);
      this.notify();
    }
  }

  /** Mark a pending job whose command is already running. */
  markJobRunning(jobId: string): void {
    const job = this.jobs.get(jobId);
    if (!job || job.status !== "pending") return;
    job.status = "running";
    this.notify();
  }

  /**
   * How to stop a job whose command runs inside a process this service does
   * not own: a run detached out of the persistent shell. Without it,
   * cancelling the job would only relabel the row while the command kept
   * running in that shell.
   */
  registerCancelHook(jobId: string, hook: () => void): void {
    this.cancelHooks.set(jobId, hook);
  }

  /**
   * Stop one job, and only that job. With `sessionId`, only the owning
   * session may cancel; a foreign job is left running and reported as not
   * found. Unscoped is for the human's jobs UI and teardown paths.
   *
   * A polled job's process belongs to its owner (an editor terminal), so
   * stopping it means calling the owner's cancel, not just relabelling the
   * row: the earlier form marked the job cancelled while the terminal kept
   * running. A job that already finished keeps its outcome instead of being
   * rewritten as cancelled.
   */
  cancelJob(jobId: string, sessionId?: string): boolean {
    const job = this.jobs.get(jobId);
    if (!job) return false;
    if (sessionId !== undefined && job.sessionId !== sessionId) {
      return false;
    }
    if (job.status !== "running" && job.status !== "pending") return false;

    const jobProcess = this.processes.get(jobId);
    if (jobProcess) {
      terminateJob(jobProcess, true);
      this.processes.delete(jobId);
    }

    const polled = this.polled.get(jobId);
    if (polled) {
      this.polled.delete(jobId);
      const cancelled = polled.job.cancel?.();
      if (cancelled) {
        const previousStatus = job.status;
        void cancelled.catch((error) => {
          // The owner refused or was unreachable: the job is still running
          // in its terminal, so put it back instead of showing it stopped.
          logger.warn(`Background job ${jobId} could not be cancelled`, {
            error: String(error),
          });
          this.polled.set(jobId, polled);
          job.status = previousStatus;
          job.endTime = null;
          this.notify();
        });
      }
    }

    // A run detached out of the persistent shell owns no process here, so
    // stopping it means asking that shell to stop the command. The row is
    // marked cancelled first: a stopped command also ends badly, and that
    // report must not overwrite the decision the human made.
    job.status = "cancelled";
    job.endTime = new Date();
    const cancelHook = this.cancelHooks.get(jobId);
    if (cancelHook) {
      this.cancelHooks.delete(jobId);
      cancelHook();
    }

    this.notify();
    return true;
  }

  /** Unscoped: human UI / internal bookkeeping, never model-facing. */
  getJob(jobId: string): BackgroundJob | undefined {
    return this.jobs.get(jobId);
  }

  /** The job only if `sessionId` owns it; foreign ids look absent. */
  getJobForSession(
    jobId: string,
    sessionId: string,
  ): BackgroundJob | undefined {
    const job = this.jobs.get(jobId);
    return job?.sessionId === sessionId ? job : undefined;
  }

  /** Only the jobs `sessionId` started, for model-facing listing. */
  getJobsForSession(sessionId: string): BackgroundJob[] {
    return Array.from(this.jobs.values()).filter(
      (job) => job.sessionId === sessionId,
    );
  }

  getRunningJobs(): BackgroundJob[] {
    return Array.from(this.jobs.values()).filter(
      (job) => job.status === "running" || job.status === "pending",
    );
  }

  getAllJobs(): BackgroundJob[] {
    return Array.from(this.jobs.values());
  }

  getRunningJobCount(): number {
    return this.getRunningJobs().length;
  }

  killAllJobs(): void {
    for (const [jobId, jobProcess] of this.processes) {
      // Runs on the way out: nothing will be left to wait five seconds.
      terminateJob(jobProcess, false);
      const job = this.jobs.get(jobId);
      if (job) {
        job.status = "cancelled";
        job.endTime = new Date();
      }
    }
    this.processes.clear();

    for (const [jobId, entry] of this.polled) {
      const cancelled = entry.job.cancel?.();
      if (cancelled) void cancelled.catch(() => {});
      const job = this.jobs.get(jobId);
      if (job) {
        job.status = "cancelled";
        job.endTime = new Date();
      }
    }
    this.polled.clear();

    for (const [jobId, hook] of this.cancelHooks) {
      hook();
      const job = this.jobs.get(jobId);
      if (job) {
        job.status = "cancelled";
        job.endTime = new Date();
      }
    }
    this.cancelHooks.clear();
    this.notify();
  }
}

export const backgroundJobService = new BackgroundJobService();

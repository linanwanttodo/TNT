import type { ChildProcess } from "child_process";

import {
  backgroundJobService,
  type BackgroundJob,
  type BackgroundJobKind,
} from "./BackgroundJobService.js";

/**
 * The one place tools create, list and stop background work.
 *
 * The process tracking already lived in `BackgroundJobService`; this facade is
 * the name the tool layer uses, so a shell session, a polled client job and a
 * background terminal all reach the same table and the same concurrency cap.
 */
export class JobManager {
  constructor(
    private readonly service: BackgroundJobServiceLike = backgroundJobService,
  ) {}

  createJob(
    command: string,
    kind?: BackgroundJobKind,
    sessionId?: string,
  ): BackgroundJob | null {
    return this.service.createJob(command, kind, sessionId);
  }

  startJob(
    jobId: string,
    shell: string,
    args: string[],
    cwd?: string,
  ): ChildProcess | null {
    return this.service.startJob(jobId, shell, args, cwd);
  }

  createJobWithProcess(
    command: string,
    child: ChildProcess,
    initialOutput?: string,
    kind?: BackgroundJobKind,
    sessionId?: string,
  ): BackgroundJob | null {
    return this.service.createJobWithProcess(
      command,
      child,
      initialOutput,
      kind,
      sessionId,
    );
  }

  /**
   * Mark a job whose command is already running. A run detached out of the
   * persistent shell runs inside that shell rather than in a child of this
   * service, so nothing else would ever move its row out of "pending".
   */
  markJobRunning(jobId: string): void {
    this.service.markJobRunning(jobId);
  }

  /**
   * Register how to stop a job whose command runs in a process this service
   * does not own. Cancelling the job calls it, so the row and the command
   * cannot disagree.
   */
  registerCancelHook(jobId: string, hook: () => void): void {
    this.service.registerCancelHook(jobId, hook);
  }

  appendOutput(jobId: string, data: string): void {
    this.service.appendOutput(jobId, data);
  }

  completeJob(jobId: string, exitCode: number): void {
    this.service.completeJob(jobId, exitCode);
  }

  failJob(jobId: string, error: string): void {
    this.service.failJob(jobId, error);
  }

  getJob(jobId: string): BackgroundJob | undefined {
    return this.service.getJob(jobId);
  }

  getJobForSession(
    jobId: string,
    sessionId: string,
  ): BackgroundJob | undefined {
    return this.service.getJobForSession(jobId, sessionId);
  }

  getJobsForSession(sessionId: string): BackgroundJob[] {
    return this.service.getJobsForSession(sessionId);
  }

  getAllJobs(): BackgroundJob[] {
    return this.service.getAllJobs();
  }

  getRunningJobs(): BackgroundJob[] {
    return this.service.getRunningJobs();
  }

  getRunningJobCount(): number {
    return this.service.getRunningJobCount();
  }

  async refreshJob(
    jobId: string,
    sessionId?: string,
  ): Promise<BackgroundJob | undefined> {
    return this.service.refreshJob(jobId, sessionId);
  }

  cancelJob(jobId: string, sessionId?: string): boolean {
    return this.service.cancelJob(jobId, sessionId);
  }

  killAllJobs(): void {
    this.service.killAllJobs();
  }

  subscribe(listener: () => void): () => void {
    return this.service.subscribe(listener);
  }

  getVersion(): number {
    return this.service.getVersion();
  }
}

type BackgroundJobServiceLike = Pick<
  typeof backgroundJobService,
  | "createJob"
  | "startJob"
  | "createJobWithProcess"
  | "markJobRunning"
  | "registerCancelHook"
  | "appendOutput"
  | "completeJob"
  | "failJob"
  | "getJob"
  | "getJobForSession"
  | "getJobsForSession"
  | "getAllJobs"
  | "getRunningJobs"
  | "getRunningJobCount"
  | "refreshJob"
  | "cancelJob"
  | "killAllJobs"
  | "subscribe"
  | "getVersion"
>;

export const jobManager = new JobManager();

export type { BackgroundJob, BackgroundJobKind };

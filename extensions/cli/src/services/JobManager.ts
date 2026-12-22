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

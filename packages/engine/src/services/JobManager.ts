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

  createJob(command: string, kind?: BackgroundJobKind): BackgroundJob | null {
    return this.service.createJob(command, kind);
  }

  startJob(jobId: string, shell: string, args: string[]): ChildProcess | null {
    return this.service.startJob(jobId, shell, args);
  }

  createJobWithProcess(
    command: string,
    child: ChildProcess,
    initialOutput?: string,
    kind?: BackgroundJobKind,
  ): BackgroundJob | null {
    return this.service.createJobWithProcess(
      command,
      child,
      initialOutput,
      kind,
    );
  }

  getJob(jobId: string): BackgroundJob | undefined {
    return this.service.getJob(jobId);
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

  async refreshJob(jobId: string): Promise<BackgroundJob | undefined> {
    return this.service.refreshJob(jobId);
  }

  cancelJob(jobId: string): boolean {
    return this.service.cancelJob(jobId);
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

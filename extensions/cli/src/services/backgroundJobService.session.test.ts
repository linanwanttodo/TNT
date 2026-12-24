import { describe, expect, it, vi } from "vitest";

import { BackgroundJobService } from "core/services/BackgroundJobService.js";

/**
 * Session ownership: the service is a process-wide singleton and the IDE
 * runs several sessions in one extension host. Session B must not read,
 * list, poll or cancel session A's background jobs — CheckBackgroundJob
 * is readonly, so ownership is the only gate.
 */
describe("BackgroundJobService session ownership", () => {
  it("scopes listing and lookup to the owning session", () => {
    const service = new BackgroundJobService();
    const a = service.createJob("echo a", "shell", "session-a")!;
    const b = service.createJob("echo b", "shell", "session-b")!;
    const unowned = service.createJob("echo orphan")!;

    expect(service.getJobsForSession("session-a").map((j) => j.id)).toEqual([
      a.id,
    ]);
    expect(service.getJobsForSession("session-b").map((j) => j.id)).toEqual([
      b.id,
    ]);
    expect(service.getJobForSession(a.id, "session-a")?.id).toBe(a.id);
    expect(service.getJobForSession(a.id, "session-b")).toBeUndefined();
    // A job created without a session context is claimable by nobody.
    expect(service.getJobForSession(unowned.id, "session-a")).toBeUndefined();
  });

  it("refreshJob hides and does not poll another session's job", async () => {
    const service = new BackgroundJobService();
    const poll = vi.fn(async () => ({
      done: true,
      output: "secret output\n",
      exitCode: 0,
    }));
    const job = service.registerPolledJob("cat secret", { poll }, "session-a")!;

    expect(await service.refreshJob(job.id, "session-b")).toBeUndefined();
    expect(poll).not.toHaveBeenCalled();

    const own = await service.refreshJob(job.id, "session-a");
    expect(own?.output).toBe("secret output\n");
    expect(poll).toHaveBeenCalledTimes(1);
  });

  it("cancelJob refuses another session's job and leaves it running", async () => {
    const service = new BackgroundJobService();
    const cancel = vi.fn(async () => {});
    const job = service.registerPolledJob(
      "sleep 60",
      { poll: async () => ({ done: false, output: "" }), cancel },
      "session-a",
    )!;

    expect(service.cancelJob(job.id, "session-b")).toBe(false);
    expect(service.getJob(job.id)?.status).toBe("running");

    expect(service.cancelJob(job.id, "session-a")).toBe(true);
    expect(service.getJob(job.id)?.status).toBe("cancelled");
  });

  it("records the owner on polled jobs", () => {
    const service = new BackgroundJobService();
    const job = service.registerPolledJob(
      "ls",
      { poll: async () => ({ done: false, output: "" }) },
      "session-a",
    )!;
    expect(job.sessionId).toBe("session-a");
    expect(service.getJobsForSession("session-a")).toHaveLength(1);
  });
});

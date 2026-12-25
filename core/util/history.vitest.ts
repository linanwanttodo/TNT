import fs from "fs";
import os from "os";
import path from "path";

import { afterAll, beforeAll, describe, expect, it, vi } from "vitest";

/**
 * A session file is the only copy of a conversation. It used to be written with
 * a plain write, so a crash or a full disk partway through left a truncated file
 * that the session listing then skipped without saying anything.
 *
 * This lives beside the writer rather than in the CLI: the CLI loads the built
 * core as an external dependency, and a fault injected through a module mock
 * over there never reaches these calls.
 */
const control = vi.hoisted(() => ({
  failWriteFor: null as string | null,
  failRename: false,
  writes: 0,
}));

vi.mock("fs", async (importOriginal) => {
  const actual = await importOriginal<typeof import("fs")>();
  const writeFileSync = (
    target: unknown,
    data: unknown,
    ...rest: unknown[]
  ) => {
    control.writes += 1;
    if (control.failWriteFor && String(target).includes(control.failWriteFor)) {
      // Half the bytes reach the disk, then the write fails.
      const text = String(data);
      (actual.writeFileSync as (...args: unknown[]) => void)(
        target as never,
        text.slice(0, Math.floor(text.length / 2)) as never,
      );
      throw new Error("no space left on device");
    }
    return (actual.writeFileSync as (...args: unknown[]) => void)(
      target as never,
      data as never,
      ...rest,
    );
  };
  const renameSync = (from: unknown, to: unknown) => {
    if (control.failRename) {
      throw new Error("no space left on device");
    }
    return actual.renameSync(from as never, to as never);
  };
  return {
    ...actual,
    writeFileSync,
    renameSync,
    default: { ...actual, writeFileSync, renameSync },
  };
});

let globalDir: string;
let historyManager: typeof import("./history.js").default;
let sessionDir: string;

interface TestSession {
  sessionId: string;
  title: string;
  workspaceDirectory: string;
  history: { message: { role: string; content: string } }[];
}

function sessionWith(turns: number): TestSession {
  return {
    sessionId: `atomic-${Date.now()}-${turns}`,
    title: "Atomic save",
    workspaceDirectory: process.cwd(),
    history: Array.from({ length: turns }, (_, index) => ({
      message: { role: "user", content: `turn ${index}` },
    })),
  };
}

function writePathFor(session: TestSession): string {
  return path.join(sessionDir, `${session.sessionId}.json`);
}

beforeAll(async () => {
  globalDir = fs.mkdtempSync(path.join(os.tmpdir(), "core-history-"));
  // Resolved when the paths module is first imported, so it has to be set first.
  process.env.TNT_GLOBAL_DIR = globalDir;
  sessionDir = path.join(globalDir, "sessions");
  fs.mkdirSync(sessionDir, { recursive: true });
  fs.writeFileSync(path.join(sessionDir, "sessions.json"), "[]");
  ({ default: historyManager } = await import("./history.js"));
});

afterAll(() => {
  fs.rmSync(globalDir, { recursive: true, force: true });
});

describe("the session writer", () => {
  it("writes the file whole and leaves no temporary file behind", () => {
    const session = sessionWith(1);

    historyManager.save(session as never);

    const file = writePathFor(session);
    expect(fs.existsSync(file)).toBe(true);
    expect(JSON.parse(fs.readFileSync(file, "utf-8")).history).toHaveLength(1);
    expect(
      fs.readdirSync(sessionDir).filter((name) => name.endsWith(".tmp")),
    ).toEqual([]);
  });

  it("keeps the previous conversation when a write dies partway through", () => {
    const first = sessionWith(1);
    historyManager.save(first as never);
    const file = writePathFor(first);
    const before = fs.readFileSync(file, "utf-8");
    const writesBefore = control.writes;

    // Fires for the session file and for a temporary file beside it alike, so a
    // plain write truncates the conversation while a two-step write does not.
    control.failWriteFor = ".json";
    expect(() =>
      historyManager.save({
        ...first,
        history: [...first.history, ...first.history],
      } as never),
    ).toThrow();

    expect(control.writes).toBeGreaterThan(writesBefore);
    expect(fs.readFileSync(file, "utf-8")).toBe(before);
    expect(JSON.parse(before).history).toHaveLength(1);
    control.failWriteFor = null;
  });

  it("keeps the previous conversation when the final step fails", () => {
    const session = sessionWith(2);
    historyManager.save(session as never);
    const file = writePathFor(session);
    const before = fs.readFileSync(file, "utf-8");

    control.failRename = true;
    expect(() =>
      historyManager.save({
        ...session,
        history: [session.history[0]],
      } as never),
    ).toThrow();

    expect(fs.readFileSync(file, "utf-8")).toBe(before);
    control.failRename = false;
  });

  it("persists the optional fields the readers depend on", () => {
    const session = {
      ...sessionWith(3),
      goal: "Ship the release",
      outputStyle: "plugin:terse",
      parentSessionId: "parent-1",
      subagentType: "Explore",
      delegationDepth: 2,
    };

    historyManager.save(session as never);

    const written = JSON.parse(fs.readFileSync(writePathFor(session), "utf-8"));
    expect(written.goal).toBe("Ship the release");
    expect(written.outputStyle).toBe("plugin:terse");
    expect(written.parentSessionId).toBe("parent-1");
    expect(written.subagentType).toBe("Explore");
    expect(written.delegationDepth).toBe(2);
    // The ordered keys still open the file so it stays readable by hand.
    expect(Object.keys(written).slice(0, 4)).toEqual([
      "sessionId",
      "title",
      "workspaceDirectory",
      "history",
    ]);
  });

  it("debounces sessions.json index writes but flushes before listing", () => {
    const session = sessionWith(4);
    historyManager.flushSessionsList();
    const indexBefore = fs.readFileSync(
      path.join(sessionDir, "sessions.json"),
      "utf-8",
    );

    historyManager.save(session as never);
    historyManager.save({ ...session, title: "Renamed" } as never);

    // Session file is written synchronously; the index is not yet.
    expect(fs.existsSync(writePathFor(session))).toBe(true);
    expect(
      fs.readFileSync(path.join(sessionDir, "sessions.json"), "utf-8"),
    ).toBe(indexBefore);

    const listed = historyManager.list({});
    expect(
      listed.find((entry) => entry.sessionId === session.sessionId)?.title,
    ).toBe("Renamed");
    expect(
      fs.readFileSync(path.join(sessionDir, "sessions.json"), "utf-8"),
    ).toContain("Renamed");
  });
  it("merges into the on-disk index instead of overwriting rows other processes added during the debounce window", () => {
    const session = sessionWith(5);
    historyManager.flushSessionsList();
    historyManager.save(session as never);

    // Another window/CLI writes its own row while our update is still
    // debounced. The old full-snapshot flush erased this row, orphaning
    // that session file.
    const indexPath = path.join(sessionDir, "sessions.json");
    const external = {
      sessionId: "external-process-session",
      title: "From another window",
      dateCreated: "1",
      workspaceDirectory: process.cwd(),
      messageCount: 2,
    };
    const onDisk = JSON.parse(fs.readFileSync(indexPath, "utf-8"));
    onDisk.push(external);
    fs.writeFileSync(indexPath, JSON.stringify(onDisk));

    historyManager.flushSessionsList();

    const merged = JSON.parse(fs.readFileSync(indexPath, "utf-8"));
    expect(
      merged.find((e: any) => e.sessionId === "external-process-session"),
    ).toEqual(external);
    expect(
      merged.find((e: any) => e.sessionId === session.sessionId)?.title,
    ).toBe(session.title);
    // The lock file is released after the merge.
    expect(fs.existsSync(`${indexPath}.lock`)).toBe(false);
  });

  it("mirrors parent/subagent/model into the metadata index", () => {
    const session = {
      ...sessionWith(4),
      parentSessionId: "parent-9",
      subagentType: "Explore",
      chatModelTitle: "DeepSeek Flash",
    };
    historyManager.save(session as never);

    // List views filter on these without loading the transcript.
    const meta = historyManager
      .list({})
      .find((entry) => entry.sessionId === session.sessionId);
    expect(meta?.parentSessionId).toBe("parent-9");
    expect(meta?.subagentType).toBe("Explore");
    expect(meta?.chatModelTitle).toBe("DeepSeek Flash");
    expect(historyManager.exists(session.sessionId)).toBe(true);
    expect(historyManager.exists("no-such-session")).toBe(false);

    // A later save without the link clears the mirrored fields.
    historyManager.save({
      ...session,
      parentSessionId: undefined,
      subagentType: undefined,
    } as never);
    const updated = historyManager
      .list({})
      .find((entry) => entry.sessionId === session.sessionId);
    expect(updated?.parentSessionId).toBeUndefined();
    expect(updated?.subagentType).toBeUndefined();
  });

  it("keeps persisted fields a partial save does not carry", () => {
    // The GUI save (e.g. on /clear) only carries the fields its state
    // holds. It used to erase everything the engine/host had persisted
    // alongside them.
    const full = {
      ...sessionWith(4),
      goal: "Ship the release",
      outputStyle: "plugin:terse",
      promptProfile: "debug",
      parentSessionId: "parent-1",
      subagentType: "Explore",
      delegationDepth: 2,
      pendingSubagentMessages: ["queued"],
      activeTeam: "roster-a",
      usage: { totalCost: 1.25, inputTokens: 10, outputTokens: 5 },
      goalState: { objective: "Ship the release", status: "active" },
    };
    historyManager.save(full as never);

    historyManager.save({
      sessionId: full.sessionId,
      title: "Renamed by the GUI",
      workspaceDirectory: full.workspaceDirectory,
      history: full.history,
      mode: "agent",
      chatModelTitle: "Some Model",
      // goal is present here because the GUI mirrors it; the fields
      // above that only the host/engine know are simply absent.
      goal: "Ship the release",
    } as never);

    const written = JSON.parse(fs.readFileSync(writePathFor(full), "utf-8"));
    expect(written.title).toBe("Renamed by the GUI");
    expect(written.parentSessionId).toBe("parent-1");
    expect(written.usage).toEqual(full.usage);
    expect(written.outputStyle).toBe("plugin:terse");
    expect(written.promptProfile).toBe("debug");
    expect(written.subagentType).toBe("Explore");
    expect(written.delegationDepth).toBe(2);
    expect(written.pendingSubagentMessages).toEqual(["queued"]);
    expect(written.activeTeam).toBe("roster-a");
    expect(written.goalState).toEqual(full.goalState);
    expect(written.goal).toBe("Ship the release");
  });

  it("clears a field only when the caller sets it to undefined explicitly", () => {
    const session = { ...sessionWith(5), goal: "Ship the release" };
    historyManager.save(session as never);

    // Omitting goal (a caller that does not track it) keeps it...
    const { goal: _omitted, ...withoutGoal } = session;
    historyManager.save(withoutGoal as never);
    expect(
      JSON.parse(fs.readFileSync(writePathFor(session), "utf-8")).goal,
    ).toBe("Ship the release");

    // ...while /goal clear loads the session, sets goal to undefined
    // and saves, which must actually remove it.
    historyManager.save({ ...session, goal: undefined } as never);
    expect(
      JSON.parse(fs.readFileSync(writePathFor(session), "utf-8")).goal,
    ).toBeUndefined();
  });
});

describe("rail flags and fork", () => {
  function railSession(id: string, title: string) {
    return {
      sessionId: id,
      title,
      workspaceDirectory: process.cwd(),
      history: [{ message: { role: "user", content: "hello" } }],
    };
  }

  it("persists pinned/archived/unread and keeps them across saves", () => {
    historyManager.save(railSession("flags-test", "Flags") as never);
    const updated = historyManager.setFlags("flags-test", {
      pinned: true,
      archived: true,
      unread: true,
    });
    expect(updated).toMatchObject({
      pinned: true,
      archived: true,
      unread: true,
    });

    historyManager.save(railSession("flags-test", "Flags renamed") as never);
    const listed = historyManager
      .list({})
      .find((s) => s.sessionId === "flags-test");
    expect(listed).toMatchObject({
      title: "Flags renamed",
      pinned: true,
      archived: true,
    });

    historyManager.setFlags("flags-test", { archived: false, unread: false });
    const cleared = historyManager
      .list({})
      .find((s) => s.sessionId === "flags-test");
    expect(cleared?.archived).toBe(false);
    expect(cleared?.pinned).toBe(true);
    historyManager.delete("flags-test");
  });

  it("throws for unknown sessions", () => {
    expect(() => historyManager.setFlags("nope", { pinned: true })).toThrow(
      /not found/,
    );
    expect(() => historyManager.fork("nope")).toThrow(/does not exist/);
  });

  it("forks into a new session, original untouched", () => {
    historyManager.save(railSession("fork-source", "Original") as never);
    const forked = historyManager.fork("fork-source");
    expect(forked.sessionId).not.toBe("fork-source");
    expect(forked.title).toBe("Original (fork)");
    expect(forked.parentSessionId).toBeUndefined();
    expect(historyManager.load(forked.sessionId).history).toHaveLength(1);
    expect(historyManager.load("fork-source").title).toBe("Original");
    historyManager.delete("fork-source");
    historyManager.delete(forked.sessionId);
  });

  it("lists without throwing when a pending index flush cannot write", () => {
    const session = sessionWith(1);
    historyManager.save(session as never);
    historyManager.flushSessionsList();

    control.failWriteFor = "sessions.json";
    historyManager.save({ ...session, title: "Pending" } as never);
    expect(() => historyManager.list({})).not.toThrow();
    control.failWriteFor = null;
    historyManager.flushSessionsList();
  });

  it("fork does not inherit cumulative usage or queued delegation state", () => {
    historyManager.save({
      ...railSession("fork-usage", "Spent"),
      usage: { totalCost: 12.5, promptTokens: 1000, completionTokens: 500 },
      pendingSubagentMessages: ["queued for the original"],
      goalState: { iteration: 3 },
    } as never);
    const forked = historyManager.fork("fork-usage");
    const loaded = historyManager.load(forked.sessionId) as unknown as Record<
      string,
      unknown
    >;
    // The fork is a new session: its cost accounting starts at zero,
    // and messages queued for the original's delegated run must not
    // replay into it.
    expect(loaded.usage).toBeUndefined();
    expect(loaded.pendingSubagentMessages).toBeUndefined();
    expect(loaded.goalState).toBeUndefined();
    expect(
      (historyManager.load("fork-usage") as unknown as Record<string, unknown>)
        .usage,
    ).toMatchObject({ totalCost: 12.5 });
    historyManager.delete("fork-usage");
    historyManager.delete(forked.sessionId);
  });

  it("fork refuses a corrupt original instead of forking an empty session", () => {
    fs.writeFileSync(path.join(sessionDir, "fork-corrupt.json"), "{not json");
    expect(() => historyManager.fork("fork-corrupt")).toThrow(/corrupt/);
    fs.rmSync(path.join(sessionDir, "fork-corrupt.json"), { force: true });
  });

  it("index updates wait for the cross-process sessions lock", () => {
    historyManager.save(railSession("lock-test", "Locked") as never);
    // Simulate another process holding the sessions.json lock: a fresh
    // lock file must block setFlags (it used to read-modify-write the
    // index unlocked and could drop the other writer's rows). The
    // lock is released by a timer the synchronous spin cannot run, so
    // instead verify the timeout path with a short-lived stale lock:
    // an abandoned lock older than the stale threshold is broken.
    const lockPath = path.join(sessionDir, "sessions.json.lock");
    fs.writeFileSync(lockPath, "999999:abandoned");
    const longAgo = new Date(Date.now() - 60_000);
    fs.utimesSync(lockPath, longAgo, longAgo);
    const updated = historyManager.setFlags("lock-test", { pinned: true });
    expect(updated.pinned).toBe(true);
    expect(fs.existsSync(lockPath)).toBe(false);
    historyManager.delete("lock-test");
  });
});

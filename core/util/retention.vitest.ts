import { spawn } from "child_process";
import fs from "fs";
import os from "os";
import path from "path";

import { afterEach, beforeEach, describe, expect, it } from "vitest";

import {
  DEFAULT_RETENTION_POLICY,
  maybeRunAutoRetention,
  planSessionRetention,
  planTrashRetention,
  registerAttachmentReferenceProvider,
  registerRetentionPruneHook,
  resolveRetention,
  runRetention,
  scanSessions,
  scanTrash,
  trashStampMs,
  type RetentionPolicy,
  type SessionEntry,
  type TrashEntry,
} from "./retention";

const DAY = 24 * 60 * 60 * 1000;
const NOW = Date.parse("2026-12-19T12:00:00.000Z");

function policy(overrides: Partial<RetentionPolicy> = {}): RetentionPolicy {
  return { ...DEFAULT_RETENTION_POLICY, ...overrides };
}

function session(overrides: Partial<SessionEntry> = {}): SessionEntry {
  return {
    id: "s1",
    kind: "cli-dir",
    path: `/root/sessions/${overrides.id ?? "s1"}`,
    sizeBytes: 100,
    mtimeMs: NOW - 10 * DAY,
    updatedAtMs: NOW - 10 * DAY,
    leased: false,
    symlinked: false,
    ...overrides,
  };
}

describe("resolveRetention", () => {
  it("defaults to enabled with the documented limits", () => {
    const resolved = resolveRetention({}, undefined);
    expect(resolved.enabled).toBe(true);
    expect(resolved.source).toBe("default");
    expect(resolved.policy.sessionMaxAgeMs).toBe(90 * DAY);
    expect(resolved.policy.sessionMaxTotalBytes).toBe(2 * 1024 ** 3);
    expect(resolved.policy.sessionOversizeBytes).toBe(50 * 1024 ** 2);
    expect(resolved.policy.trashMaxAgeMs).toBe(30 * DAY);
    expect(resolved.policy.trashMaxTotalBytes).toBe(1024 ** 3);
  });

  it("TNT_RETENTION=off wins over settings, and =on wins over false", () => {
    expect(resolveRetention({ TNT_RETENTION: "off" }, true).enabled).toBe(
      false,
    );
    expect(resolveRetention({ TNT_RETENTION: "off" }, true).source).toBe("env");
    expect(resolveRetention({ TNT_RETENTION: "on" }, false).enabled).toBe(true);
    expect(resolveRetention({}, false).enabled).toBe(false);
    expect(resolveRetention({}, { enabled: false }).source).toBe("settings");
  });

  it("settings tune the limits and malformed values are ignored", () => {
    const resolved = resolveRetention(
      {},
      {
        sessionMaxAgeDays: 30,
        sessionMaxTotalBytes: 123,
        trashMaxAgeDays: -1,
        trashMaxTotalBytes: Number.NaN,
      },
    );
    expect(resolved.policy.sessionMaxAgeMs).toBe(30 * DAY);
    expect(resolved.policy.sessionMaxTotalBytes).toBe(123);
    expect(resolved.policy.trashMaxAgeMs).toBe(30 * DAY);
    expect(resolved.policy.trashMaxTotalBytes).toBe(1024 ** 3);
  });
});

describe("planSessionRetention", () => {
  it("removes sessions idle past 90 days and keeps younger ones", () => {
    const old = session({ id: "old", updatedAtMs: NOW - 91 * DAY });
    const boundary = session({
      id: "boundary",
      updatedAtMs: NOW - 90 * DAY,
      mtimeMs: NOW - 90 * DAY,
    });
    const young = session({ id: "young", updatedAtMs: NOW - DAY });
    const plan = planSessionRetention([old, boundary, young], policy(), NOW);
    expect(plan.remove.map((r) => r.entry.id)).toEqual(["old"]);
    expect(plan.remove[0].reason).toBe("age");
    expect(plan.keep.map((e) => e.id).sort()).toEqual(["boundary", "young"]);
  });

  it("over the 2 GiB total, removes oldest first until it fits", () => {
    const gib = 1024 ** 3;
    const entries = [
      session({ id: "a", sizeBytes: gib, updatedAtMs: NOW - 3 * DAY }),
      session({ id: "b", sizeBytes: gib, updatedAtMs: NOW - 2 * DAY }),
      session({ id: "c", sizeBytes: gib, updatedAtMs: NOW - DAY }),
    ];
    const plan = planSessionRetention(entries, policy(), NOW);
    expect(plan.remove.map((r) => r.entry.id)).toEqual(["a"]);
    expect(plan.remove[0].reason).toBe("size");
    expect(plan.keptBytes).toBe(2 * gib);
  });

  it("never removes leased, recently modified, protected, or symlinked sessions", () => {
    const ancient = NOW - 365 * DAY;
    const entries = [
      session({ id: "leased", updatedAtMs: ancient, leased: true }),
      session({
        id: "recent",
        updatedAtMs: ancient,
        mtimeMs: NOW - 30 * 60 * 1000,
      }),
      session({ id: "current", updatedAtMs: ancient }),
      session({ id: "linked", updatedAtMs: ancient, symlinked: true }),
      session({ id: "plain", updatedAtMs: ancient }),
    ];
    const plan = planSessionRetention(
      entries,
      policy(),
      NOW,
      new Set(["current"]),
    );
    expect(plan.remove.map((r) => r.entry.id)).toEqual(["plain"]);
  });

  it("size pressure cannot take an active session either", () => {
    const entries = [
      session({
        id: "active-huge",
        sizeBytes: 3 * 1024 ** 3,
        updatedAtMs: NOW - 365 * DAY,
        leased: true,
      }),
      session({ id: "small", sizeBytes: 10, updatedAtMs: NOW - DAY }),
    ];
    const plan = planSessionRetention(entries, policy(), NOW);
    expect(plan.remove.map((r) => r.entry.id)).toEqual(["small"]);
    expect(plan.keptBytes).toBeGreaterThan(policy().sessionMaxTotalBytes);
  });

  it("children follow a removed parent, unless the child is active", () => {
    const parent = session({ id: "p", updatedAtMs: NOW - 100 * DAY });
    const child = session({
      id: "p:abc",
      parentSessionId: "p",
      updatedAtMs: NOW - 100 * DAY,
    });
    const activeChild = session({
      id: "p:def",
      parentSessionId: "p",
      updatedAtMs: NOW - 100 * DAY,
      mtimeMs: NOW - 60 * 1000,
    });
    const plan = planSessionRetention(
      [parent, child, activeChild],
      policy(),
      NOW,
    );
    const reasons = new Map(plan.remove.map((r) => [r.entry.id, r.reason]));
    expect(reasons.get("p")).toBe("age");
    expect(reasons.get("p:abc")).toBe("parent");
    expect(plan.keep.map((e) => e.id)).toEqual(["p:def"]);
  });

  it("a child of a kept parent expires on its own age", () => {
    const parent = session({ id: "p", updatedAtMs: NOW - DAY });
    const child = session({
      id: "p:abc",
      parentSessionId: "p",
      updatedAtMs: NOW - 100 * DAY,
    });
    const plan = planSessionRetention([parent, child], policy(), NOW);
    expect(plan.remove.map((r) => r.entry.id)).toEqual(["p:abc"]);
    expect(plan.remove[0].reason).toBe("age");
  });

  it("same id at two paths is planned per path, neither vanishing", () => {
    const dir = session({
      id: "dup",
      path: "/root/sessions/dup",
      sizeBytes: 300,
      updatedAtMs: NOW - 100 * DAY,
    });
    const legacy = session({
      id: "dup",
      kind: "vscode-file",
      path: "/root/sessions/dup.json.legacy",
      sizeBytes: 200,
      updatedAtMs: NOW - 100 * DAY,
    });
    const plan = planSessionRetention([dir, legacy], policy(), NOW);
    expect(plan.remove.map((r) => r.entry.path).sort()).toEqual([
      "/root/sessions/dup",
      "/root/sessions/dup.json.legacy",
    ]);
    expect(plan.keep).toEqual([]);
    expect(plan.removedBytes).toBe(500);
    expect(plan.keptBytes).toBe(0);

    // One path active, the other expired: the expired one still goes
    // and the active one is accounted as kept.
    const activeDir = { ...dir, mtimeMs: NOW - 60 * 1000 };
    const mixed = planSessionRetention([activeDir, legacy], policy(), NOW);
    expect(mixed.remove.map((r) => r.entry.path)).toEqual([
      "/root/sessions/dup.json.legacy",
    ]);
    expect(mixed.keep.map((e) => e.path)).toEqual(["/root/sessions/dup"]);
    expect(mixed.keptBytes).toBe(300);
  });

  it("reports kept sessions over 50 MiB as oversize without removing them", () => {
    const big = session({
      id: "big",
      sizeBytes: 51 * 1024 ** 2,
      updatedAtMs: NOW - DAY,
    });
    const plan = planSessionRetention([big], policy(), NOW);
    expect(plan.remove).toEqual([]);
    expect(plan.oversize.map((e) => e.id)).toEqual(["big"]);
  });
});

describe("planTrashRetention", () => {
  function trash(overrides: Partial<TrashEntry> = {}): TrashEntry {
    return {
      path: "/root/trash/x",
      sizeBytes: 100,
      trashedAtMs: NOW - 10 * DAY,
      mtimeMs: NOW - 10 * DAY,
      symlinked: false,
      ...overrides,
    };
  }

  it("deletes entries past 30 days", () => {
    const plan = planTrashRetention(
      [
        trash({ path: "/t/old", trashedAtMs: NOW - 31 * DAY }),
        trash({ path: "/t/new", trashedAtMs: NOW - 29 * DAY }),
      ],
      policy(),
      NOW,
    );
    expect(plan.remove.map((r) => r.entry.path)).toEqual(["/t/old"]);
    expect(plan.remove[0].reason).toBe("age");
  });

  it("over 1 GiB deletes oldest first but spares the last hour", () => {
    const gib = 1024 ** 3;
    const plan = planTrashRetention(
      [
        trash({
          path: "/t/just-deleted",
          sizeBytes: gib,
          trashedAtMs: NOW - 60 * 1000,
        }),
        trash({
          path: "/t/older",
          sizeBytes: gib,
          trashedAtMs: NOW - 2 * DAY,
        }),
        trash({
          path: "/t/oldest",
          sizeBytes: gib,
          trashedAtMs: NOW - 3 * DAY,
        }),
      ],
      policy(),
      NOW,
    );
    expect(plan.remove.map((r) => r.entry.path)).toEqual([
      "/t/oldest",
      "/t/older",
    ]);
    expect(plan.keep.map((e) => e.path)).toEqual(["/t/just-deleted"]);
  });
});

describe("trashStampMs", () => {
  it("parses the stamp both trash writers use", () => {
    expect(trashStampMs("2026-12-19T09-39-33-123Z-session1")).toBe(
      Date.parse("2026-12-19T09:39:33.123Z"),
    );
    expect(trashStampMs("no-stamp-here")).toBeUndefined();
  });
});

// ---------------------------------------------------------------------------
// On-disk behaviour
// ---------------------------------------------------------------------------

describe("runRetention on disk", () => {
  let root: string;

  beforeEach(() => {
    root = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-retention-"));
  });

  afterEach(() => {
    fs.rmSync(root, { recursive: true, force: true });
  });

  function cliSession(
    id: string,
    updatedAtMs: number,
    meta: Record<string, unknown> = {},
    bytes = 64,
  ): string {
    const dir = path.join(root, "sessions", id);
    fs.mkdirSync(dir, { recursive: true });
    fs.writeFileSync(path.join(dir, "session.jsonl"), "x".repeat(bytes));
    fs.writeFileSync(
      path.join(dir, "meta.json"),
      JSON.stringify({
        sessionId: id,
        title: id,
        updatedAt: new Date(updatedAtMs).toISOString(),
        ...meta,
      }),
    );
    const when = new Date(updatedAtMs);
    fs.utimesSync(path.join(dir, "session.jsonl"), when, when);
    fs.utimesSync(path.join(dir, "meta.json"), when, when);
    fs.utimesSync(dir, when, when);
    return dir;
  }

  function vscodeSession(id: string, mtimeMs: number): string {
    const dir = path.join(root, "sessions");
    fs.mkdirSync(dir, { recursive: true });
    const file = path.join(dir, `${id}.json`);
    fs.writeFileSync(file, JSON.stringify({ sessionId: id, history: [] }));
    const when = new Date(mtimeMs);
    fs.utimesSync(file, when, when);
    return file;
  }

  it("moves expired CLI and VS Code sessions to the trash and prunes the index", async () => {
    const oldCli = cliSession("old-cli", NOW - 100 * DAY);
    const youngCli = cliSession("young-cli", NOW - DAY);
    const oldVscode = vscodeSession("old-vscode", NOW - 100 * DAY);
    fs.writeFileSync(
      path.join(root, "sessions", "sessions.json"),
      JSON.stringify([
        { sessionId: "old-vscode", title: "old", dateCreated: "2026-01-01" },
        { sessionId: "kept", title: "kept", dateCreated: "2026-12-01" },
      ]),
    );

    const report = await runRetention(root, { now: NOW });

    expect(report.errors).toEqual([]);
    expect(report.sessions.removed.map((r) => r.id).sort()).toEqual([
      "old-cli",
      "old-vscode",
    ]);
    expect(fs.existsSync(oldCli)).toBe(false);
    expect(fs.existsSync(oldVscode)).toBe(false);
    expect(fs.existsSync(youngCli)).toBe(true);
    for (const removed of report.sessions.removed) {
      expect(removed.trashedTo).toBeDefined();
      expect(fs.existsSync(removed.trashedTo as string)).toBe(true);
    }
    const index = JSON.parse(
      fs.readFileSync(path.join(root, "sessions", "sessions.json"), "utf8"),
    ) as { sessionId: string }[];
    expect(index.map((row) => row.sessionId)).toEqual(["kept"]);
  });

  it("a dry run changes nothing", async () => {
    const old = cliSession("old", NOW - 100 * DAY);
    const report = await runRetention(root, { now: NOW, dryRun: true });
    expect(report.sessions.removed).toHaveLength(1);
    expect(report.sessions.removed[0].trashedTo).toBeUndefined();
    expect(fs.existsSync(old)).toBe(true);
    expect(fs.existsSync(path.join(root, "trash"))).toBe(false);
  });

  it("a live lease protects an ancient session; a dead one does not", async () => {
    const leased = cliSession("leased", NOW - 365 * DAY);
    fs.writeFileSync(
      path.join(leased, "lock"),
      JSON.stringify({ pid: process.pid, writerId: "w", startedAt: "x" }),
    );
    const stale = cliSession("stale", NOW - 365 * DAY);
    fs.writeFileSync(
      path.join(stale, "lock"),
      JSON.stringify({ pid: 2 ** 30, writerId: "w", startedAt: "x" }),
    );
    // Writing the lock files bumped both directory mtimes to real now;
    // when real now is within the active window of the fixed NOW, the
    // stale session looked active and this test failed by clock luck.
    for (const dir of [leased, stale]) {
      const when = new Date(NOW - 365 * DAY);
      fs.utimesSync(path.join(dir, "lock"), when, when);
      fs.utimesSync(dir, when, when);
    }

    const scanned = scanSessions(root, { now: NOW });
    expect(scanned.find((e) => e.id === "leased")?.leased).toBe(true);
    expect(scanned.find((e) => e.id === "stale")?.leased).toBe(false);

    const report = await runRetention(root, { now: NOW });
    expect(report.sessions.removed.map((r) => r.id)).toEqual(["stale"]);
    expect(fs.existsSync(leased)).toBe(true);
  });

  it("deletes trash past 30 days from both trash shapes", async () => {
    const stamp = (ms: number) =>
      new Date(ms).toISOString().replace(/[:.]/g, "-");
    const oldSessionTrash = path.join(
      root,
      "trash",
      "sessions",
      `${stamp(NOW - 40 * DAY)}-gone`,
    );
    fs.mkdirSync(oldSessionTrash, { recursive: true });
    fs.writeFileSync(path.join(oldSessionTrash, "session.jsonl"), "x");
    const oldFileTrash = path.join(
      root,
      "trash",
      `${stamp(NOW - 40 * DAY)}-abcd1234`,
      "file.txt",
    );
    fs.mkdirSync(path.dirname(oldFileTrash), { recursive: true });
    fs.writeFileSync(oldFileTrash, "x");
    const freshTrash = path.join(
      root,
      "trash",
      "sessions",
      `${stamp(NOW - DAY)}-recent`,
    );
    fs.mkdirSync(freshTrash, { recursive: true });

    expect(scanTrash(root)).toHaveLength(3);
    const report = await runRetention(root, { now: NOW });
    expect(report.trash.removed).toHaveLength(2);
    expect(fs.existsSync(oldSessionTrash)).toBe(false);
    expect(fs.existsSync(path.dirname(oldFileTrash))).toBe(false);
    expect(fs.existsSync(freshTrash)).toBe(true);
    expect(report.freedBytes).toBeGreaterThan(0);
  });

  it("index prune re-reads under the sessions lock, keeping concurrent rows", async () => {
    vscodeSession("old-vscode", NOW - 100 * DAY);
    const indexPath = path.join(root, "sessions", "sessions.json");
    fs.writeFileSync(
      indexPath,
      JSON.stringify([{ sessionId: "old-vscode", title: "old" }]),
    );
    // Another process holds the index lock, appends its own row, then
    // releases. The prune must wait for the lock and filter the index
    // as it stands after that append, not a snapshot from before it.
    const child = spawn(
      process.execPath,
      [
        "-e",
        `
        const fs = require("fs");
        const indexPath = process.argv[1];
        const lockPath = indexPath + ".lock";
        fs.writeFileSync(lockPath, "other-process", { flag: "wx" });
        fs.writeFileSync(indexPath + ".ready", "1");
        setTimeout(() => {
          const rows = JSON.parse(fs.readFileSync(indexPath, "utf8"));
          rows.push({ sessionId: "concurrent", title: "added meanwhile" });
          fs.writeFileSync(indexPath, JSON.stringify(rows));
          fs.unlinkSync(lockPath);
        }, 600);
        `,
        indexPath,
      ],
      { stdio: "ignore" },
    );
    // Wait until the child actually holds the lock before starting.
    for (let i = 0; i < 200 && !fs.existsSync(`${indexPath}.ready`); i++) {
      await new Promise((resolve) => setTimeout(resolve, 25));
    }
    expect(fs.existsSync(`${indexPath}.ready`)).toBe(true);
    try {
      const report = await runRetention(root, { now: NOW });
      expect(report.errors).toEqual([]);
      const index = JSON.parse(fs.readFileSync(indexPath, "utf8")) as {
        sessionId: string;
      }[];
      expect(index.map((row) => row.sessionId)).toEqual(["concurrent"]);
      expect(fs.existsSync(`${indexPath}.lock`)).toBe(false);
    } finally {
      child.kill();
    }
  });

  it("attachments are only measured until a reference provider registers", async () => {
    const dir = path.join(root, "attachments");
    fs.mkdirSync(dir, { recursive: true });
    const expired = path.join(dir, "expired.png");
    const referenced = path.join(dir, "referenced.png");
    const fresh = path.join(dir, "fresh.png");
    for (const [file, age] of [
      [expired, 100 * DAY],
      [referenced, 100 * DAY],
      [fresh, DAY],
    ] as const) {
      fs.writeFileSync(file, "x".repeat(10));
      const when = new Date(NOW - age);
      fs.utimesSync(file, when, when);
    }

    const measured = await runRetention(root, { now: NOW });
    const hook = measured.hooks.find((h) => h.name === "attachments");
    expect(hook?.fileCount).toBe(3);
    expect(hook?.expiredCount).toBe(2);
    // Expired but not cleanable without reference information: cleanup
    // plans key off actionableCount and must not promise these.
    expect(hook?.actionableCount).toBe(0);
    expect(hook?.removedCount).toBe(0);
    expect(hook?.note).toContain("no reference information");
    expect(fs.existsSync(expired)).toBe(true);

    const unregister = registerAttachmentReferenceProvider(
      () => new Set([referenced]),
    );
    try {
      const pruned = await runRetention(root, { now: NOW });
      const prunedHook = pruned.hooks.find((h) => h.name === "attachments");
      expect(prunedHook?.actionableCount).toBe(1);
      expect(prunedHook?.removedCount).toBe(1);
      expect(fs.existsSync(expired)).toBe(false);
      expect(fs.existsSync(referenced)).toBe(true);
      expect(fs.existsSync(fresh)).toBe(true);
    } finally {
      unregister();
    }
  });

  it("registered prune hooks run and can be unregistered", async () => {
    let pruned = 0;
    const unregister = registerRetentionPruneHook({
      name: "test-store",
      scan: () => ({ name: "test-store", removedCount: 0, removedBytes: 0 }),
      prune: () => {
        pruned += 1;
        return { name: "test-store", removedCount: 1, removedBytes: 5 };
      },
    });
    try {
      const report = await runRetention(root, { now: NOW });
      expect(pruned).toBe(1);
      expect(report.hooks.map((h) => h.name)).toContain("test-store");
    } finally {
      unregister();
    }
    const after = await runRetention(root, { now: NOW });
    expect(after.hooks.map((h) => h.name)).not.toContain("test-store");
  });

  it("maybeRunAutoRetention throttles to once a day and honours the switch", async () => {
    cliSession("old", NOW - 100 * DAY);
    const first = await maybeRunAutoRetention(root, { now: NOW, env: {} });
    expect(first.ran).toBe(true);
    expect(first.report?.sessions.removed).toHaveLength(1);

    const second = await maybeRunAutoRetention(root, {
      now: NOW + 60 * 60 * 1000,
      env: {},
    });
    expect(second).toEqual({ ran: false, reason: "not-due" });

    const nextDay = await maybeRunAutoRetention(root, {
      now: NOW + DAY + 1,
      env: {},
    });
    expect(nextDay.ran).toBe(true);

    const disabled = await maybeRunAutoRetention(root, {
      now: NOW + 3 * DAY,
      env: { TNT_RETENTION: "off" },
    });
    expect(disabled).toEqual({ ran: false, reason: "disabled" });
  });

  it("settings.json retention:false disables the automatic pass", async () => {
    fs.writeFileSync(
      path.join(root, "settings.json"),
      JSON.stringify({ retention: false }),
    );
    const result = await maybeRunAutoRetention(root, { now: NOW, env: {} });
    expect(result).toEqual({ ran: false, reason: "disabled" });
  });
  it("never deletes unstamped trash entries, however old", async () => {
    const stamp = (ms: number) =>
      new Date(ms).toISOString().replace(/[:.]/g, "-");
    const parked = path.join(root, "trash", "my-important-backup");
    fs.mkdirSync(parked, { recursive: true });
    fs.writeFileSync(path.join(parked, "data.txt"), "keep me");
    const parkedSession = path.join(root, "trash", "sessions", "hand-moved");
    fs.mkdirSync(parkedSession, { recursive: true });
    const old = new Date(NOW - 365 * DAY);
    fs.utimesSync(parked, old, old);
    fs.utimesSync(parkedSession, old, old);
    const stamped = path.join(
      root,
      "trash",
      "sessions",
      `${stamp(NOW - 40 * DAY)}-gone`,
    );
    fs.mkdirSync(stamped, { recursive: true });

    expect(scanTrash(root).map((e) => e.path)).toEqual([stamped]);
    const report = await runRetention(root, { now: NOW });
    expect(report.trash.removed.map((r) => r.path)).toEqual([stamped]);
    expect(fs.existsSync(path.join(parked, "data.txt"))).toBe(true);
    expect(fs.existsSync(parkedSession)).toBe(true);
  });

  it("refuses to delete through a symlinked trash parent", async () => {
    const stamp = (ms: number) =>
      new Date(ms).toISOString().replace(/[:.]/g, "-");
    const outside = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-outside-"));
    try {
      const victim = path.join(
        outside,
        "sessions",
        `${stamp(NOW - 40 * DAY)}-victim`,
      );
      fs.mkdirSync(victim, { recursive: true });
      fs.writeFileSync(path.join(victim, "data.txt"), "outside the root");
      fs.mkdirSync(root, { recursive: true });
      fs.symlinkSync(outside, path.join(root, "trash"));

      const report = await runRetention(root, { now: NOW });
      expect(report.trash.removed).toEqual([]);
      expect(report.errors.length).toBeGreaterThan(0);
      expect(fs.existsSync(path.join(victim, "data.txt"))).toBe(true);
    } finally {
      fs.rmSync(outside, { recursive: true, force: true });
    }
  });

  it("skips when another process holds the retention lock, breaks a dead holder's lock", async () => {
    cliSession("old", NOW - 100 * DAY);
    const lockPath = path.join(root, ".retention.lock");
    fs.writeFileSync(
      lockPath,
      JSON.stringify({ pid: process.pid, startedAt: Date.now() }),
    );
    const skipped = await runRetention(root, { now: NOW });
    expect(skipped.skipped).toBe(true);
    expect(skipped.sessions.removed).toEqual([]);
    expect(fs.existsSync(path.join(root, "sessions", "old"))).toBe(true);

    fs.writeFileSync(
      lockPath,
      JSON.stringify({ pid: 2 ** 30, startedAt: Date.now() }),
    );
    const ran = await runRetention(root, { now: NOW });
    expect(ran.skipped).toBeUndefined();
    expect(ran.sessions.removed.map((r) => r.id)).toEqual(["old"]);
    expect(fs.existsSync(lockPath)).toBe(false);
    expect(
      fs
        .readdirSync(root)
        .filter((name) => name.startsWith(".retention.lock.")),
    ).toEqual([]);
  });

  it("moves legacy sidecars into the trash with their session", async () => {
    cliSession("old", NOW - 100 * DAY);
    const sidecar = path.join(root, "tool-results", "old");
    fs.mkdirSync(sidecar, { recursive: true });
    fs.writeFileSync(path.join(sidecar, "result.txt"), "payload");

    const report = await runRetention(root, { now: NOW });
    expect(report.errors).toEqual([]);
    expect(fs.existsSync(sidecar)).toBe(false);
    const trashed = fs
      .readdirSync(path.join(root, "trash", "sessions"))
      .filter((name) => name.includes("tool-results-old"));
    expect(trashed).toHaveLength(1);
    expect(
      fs.readFileSync(
        path.join(root, "trash", "sessions", trashed[0], "result.txt"),
        "utf8",
      ),
    ).toBe("payload");
  });

  it("refuses to move a legacy sidecar through a symlinked parent", async () => {
    cliSession("old", NOW - 100 * DAY);
    const outside = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-outside-"));
    try {
      const victim = path.join(outside, "old");
      fs.mkdirSync(victim, { recursive: true });
      fs.writeFileSync(path.join(victim, "data.txt"), "outside the root");
      // `<root>/tool-results` -> outside: `tool-results/old` lstats as a
      // real directory, which is how the outside tree used to be renamed
      // into the trash and later deleted.
      fs.symlinkSync(outside, path.join(root, "tool-results"));

      const report = await runRetention(root, { now: NOW });
      expect(report.sessions.removed.map((r) => r.id)).toEqual(["old"]);
      expect(fs.readFileSync(path.join(victim, "data.txt"), "utf8")).toBe(
        "outside the root",
      );
      expect(
        report.errors.some((e) => e.message.includes("legacy sidecar")),
      ).toBe(true);
      const trashed = fs.readdirSync(path.join(root, "trash", "sessions"));
      expect(trashed.some((name) => name.includes("tool-results"))).toBe(false);
    } finally {
      fs.rmSync(outside, { recursive: true, force: true });
    }
  });

  it("refuses to move a legacy sidecar that is itself a symlink", async () => {
    cliSession("old", NOW - 100 * DAY);
    const outside = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-outside-"));
    try {
      fs.writeFileSync(path.join(outside, "data.txt"), "outside the root");
      fs.mkdirSync(path.join(root, "cache-breaks"), { recursive: true });
      fs.symlinkSync(outside, path.join(root, "cache-breaks", "old"));

      const report = await runRetention(root, { now: NOW });
      expect(fs.existsSync(path.join(outside, "data.txt"))).toBe(true);
      expect(
        fs.lstatSync(path.join(root, "cache-breaks", "old")).isSymbolicLink(),
      ).toBe(true);
      expect(
        report.errors.some((e) => e.message.includes("legacy sidecar")),
      ).toBe(true);
    } finally {
      fs.rmSync(outside, { recursive: true, force: true });
    }
  });

  it("a session id of '..' cannot aim the sidecar move at the root", async () => {
    // The id comes from meta.json; the directory name is innocuous.
    cliSession("evil", NOW - 100 * DAY, { sessionId: ".." });
    fs.mkdirSync(path.join(root, "tool-results"), { recursive: true });
    fs.writeFileSync(path.join(root, "keep.txt"), "root file");

    const report = await runRetention(root, { now: NOW });
    expect(fs.existsSync(path.join(root, "keep.txt"))).toBe(true);
    expect(fs.existsSync(path.join(root, "tool-results"))).toBe(true);
    expect(
      report.errors.some((e) => e.message.includes("legacy sidecars")),
    ).toBe(true);
  });

  it("a protectedIds provider is re-resolved before each rename", async () => {
    cliSession("a-old", NOW - 100 * DAY);
    cliSession("b-old", NOW - 100 * DAY);
    let calls = 0;
    const report = await runRetention(root, {
      now: NOW,
      // Empty at planning time (the session did not exist yet when the
      // pass was scheduled), protecting b-old by rename time.
      protectedIds: async () => {
        calls += 1;
        return calls === 1 ? new Set<string>() : new Set(["b-old"]);
      },
    });
    expect(report.sessions.removed.map((r) => r.id)).toEqual(["a-old"]);
    expect(fs.existsSync(path.join(root, "sessions", "b-old"))).toBe(true);
  });

  it("protectedIds keep a session the automatic pass would expire", async () => {
    cliSession("current", NOW - 365 * DAY);
    const result = await maybeRunAutoRetention(root, {
      now: NOW,
      env: {},
      protectedIds: new Set(["current"]),
    });
    expect(result.ran).toBe(true);
    expect(result.report?.sessions.removed).toEqual([]);
    expect(fs.existsSync(path.join(root, "sessions", "current"))).toBe(true);
  });
});

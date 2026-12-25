import * as fs from "fs";
import * as os from "os";
import * as path from "path";
import { afterEach, beforeEach, describe, expect, it } from "vitest";

import { SessionLeaseStore } from "./sessionLease";

describe("SessionLeaseStore", () => {
  let dir: string;
  let now: number;
  let store: SessionLeaseStore;

  beforeEach(() => {
    dir = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-lease-"));
    now = 1_000_000;
    store = new SessionLeaseStore(dir, { ttlMs: 30_000, now: () => now });
  });

  afterEach(() => {
    fs.rmSync(dir, { recursive: true, force: true });
  });

  it("refuses a second owner while the lease is live", () => {
    const first = store.acquire("s1", "host-a", "sidebar");
    expect(first.ok).toBe(true);
    const second = store.acquire("s1", "host-b", "sidebar");
    expect(second.ok).toBe(false);
    if (!second.ok) {
      expect(second.heldBy.ownerId).toBe("host-a");
      expect(second.heldBy.pid).toBe(process.pid);
    }
    expect(store.foreignHolder("s1", "host-b")?.ownerId).toBe("host-a");
    expect(store.foreignHolder("s1", "host-a")).toBeNull();
  });

  it("re-acquiring by the same owner refreshes instead of conflicting", () => {
    expect(store.acquire("s1", "host-a").ok).toBe(true);
    now += 20_000;
    const again = store.acquire("s1", "host-a");
    expect(again.ok).toBe(true);
    if (again.ok) {
      expect(again.lease.expiresAt).toBe(now + 30_000);
    }
  });

  it("heartbeat extends the lease; expiry allows takeover", () => {
    expect(store.acquire("s1", "host-a").ok).toBe(true);
    now += 25_000;
    expect(store.refresh("s1", "host-a")).not.toBeNull();
    now += 25_000; // 50s after acquire, 25s after heartbeat: still live
    expect(store.acquire("s1", "host-b").ok).toBe(false);
    now += 10_000; // heartbeat expired: crashed/closed holder
    const takeover = store.acquire("s1", "host-b");
    expect(takeover.ok).toBe(true);
    // The old holder learns it lost the lease on its next heartbeat.
    expect(store.refresh("s1", "host-a")).toBeNull();
    expect(store.foreignHolder("s1", "host-a")?.ownerId).toBe("host-b");
  });

  it("release only removes the owner's lease", () => {
    expect(store.acquire("s1", "host-a").ok).toBe(true);
    store.release("s1", "host-b");
    expect(store.acquire("s1", "host-b").ok).toBe(false);
    store.release("s1", "host-a");
    expect(store.acquire("s1", "host-b").ok).toBe(true);
  });

  it("takes over a corrupt lease file instead of wedging", () => {
    fs.writeFileSync(path.join(dir, "s1.json"), "{corrupt");
    expect(store.acquire("s1", "host-a").ok).toBe(true);
  });

  it("lists live leases excluding an owner", () => {
    store.acquire("s1", "host-a");
    store.acquire("s2", "host-b");
    store.acquire("s3", "host-b");
    now += 31_000;
    store.acquire("s3", "host-b"); // refreshed after expiry
    expect(store.listLive("host-a").map((l) => l.sessionId)).toEqual(["s3"]);
    expect(
      store
        .listLive()
        .map((l) => l.sessionId)
        .sort(),
    ).toEqual(["s3"]);
  });

  it("rejects session ids that would escape the lease directory", () => {
    expect(() => store.acquire("../evil", "host-a")).toThrow(
      /Invalid session id/,
    );
    expect(() => store.acquire("a/b", "host-a")).toThrow(/Invalid session id/);
  });

  it("releases its per-session mutation lock after every operation", () => {
    expect(store.acquire("s1", "host-a").ok).toBe(true);
    store.refresh("s1", "host-a");
    store.release("s1", "host-a");
    expect(
      fs.readdirSync(dir).filter((name) => name.endsWith(".mutex")),
    ).toEqual([]);
  });
});

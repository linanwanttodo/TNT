import { describe, expect, it } from "vitest";

import {
  decideOpenAgentWindow,
  resolveDefaultWindow,
  resolveDefaultWindowFromLayers,
  SerialQueue,
  SessionOwnership,
} from "./agentWindowState";

describe("resolveDefaultWindow", () => {
  it("defaults to ide for anything but 'agent'", () => {
    expect(resolveDefaultWindow(undefined)).toBe("ide");
    expect(resolveDefaultWindow("ide")).toBe("ide");
    expect(resolveDefaultWindow("nonsense")).toBe("ide");
    expect(resolveDefaultWindow("agent")).toBe("agent");
  });
});

describe("resolveDefaultWindowFromLayers", () => {
  it("reads nested and flat unified-settings keys, highest layer wins", () => {
    expect(
      resolveDefaultWindowFromLayers(
        ['{"ui":{"defaultWindow":"agent"}}', undefined, undefined],
        "ide",
      ),
    ).toBe("agent");
    expect(
      resolveDefaultWindowFromLayers(
        [
          '{"ui":{"defaultWindow":"agent"}}',
          '{"ui.defaultWindow":"ide"}',
          undefined,
        ],
        "agent",
      ),
    ).toBe("ide");
    expect(
      resolveDefaultWindowFromLayers(
        [
          undefined,
          '{"ui":{"defaultWindow":"ide"}}',
          '{"ui":{"defaultWindow":"agent"}}',
        ],
        "ide",
      ),
    ).toBe("agent");
  });

  it("falls back to VS Code config and ignores malformed layers", () => {
    expect(resolveDefaultWindowFromLayers([undefined], "agent")).toBe("agent");
    expect(
      resolveDefaultWindowFromLayers(["{not json", '{"ui":{}}'], undefined),
    ).toBe("ide");
    expect(
      resolveDefaultWindowFromLayers(
        ['{"ui":{"defaultWindow":"nonsense"}}'],
        "agent",
      ),
    ).toBe("agent");
  });
});

describe("decideOpenAgentWindow", () => {
  it("reveals the existing panel instead of creating a second one", () => {
    expect(
      decideOpenAgentWindow({ panelOpen: true, currentSessionId: "s1" }),
    ).toEqual({ kind: "reveal" });
  });

  it("creates with the current session carried over", () => {
    expect(
      decideOpenAgentWindow({ panelOpen: false, currentSessionId: "s1" }),
    ).toEqual({ kind: "create", sessionId: "s1" });
    expect(
      decideOpenAgentWindow({ panelOpen: false, currentSessionId: undefined }),
    ).toEqual({ kind: "create", sessionId: undefined });
  });
});

describe("SessionOwnership", () => {
  it("refuses a second writer for the same session", () => {
    const ownership = new SessionOwnership();
    expect(ownership.acquire("s1", "sidebar")).toEqual({ ok: true });
    expect(ownership.acquire("s1", "agentWindow")).toEqual({
      ok: false,
      owner: "sidebar",
    });
    expect(ownership.ownerOf("s1")).toBe("sidebar");
  });

  it("transfers ownership on explicit user action", () => {
    const ownership = new SessionOwnership();
    ownership.acquire("s1", "sidebar");
    expect(ownership.acquire("s1", "agentWindow", { transfer: true })).toEqual({
      ok: true,
      transferredFrom: "sidebar",
    });
    expect(ownership.ownerOf("s1")).toBe("agentWindow");
  });

  it("re-acquiring by the same surface is a no-op success", () => {
    const ownership = new SessionOwnership();
    ownership.acquire("s1", "agentWindow");
    expect(ownership.acquire("s1", "agentWindow")).toEqual({ ok: true });
  });

  it("release only removes the owner's claim", () => {
    const ownership = new SessionOwnership();
    ownership.acquire("s1", "agentWindow");
    ownership.release("s1", "sidebar");
    expect(ownership.ownerOf("s1")).toBe("agentWindow");
    ownership.release("s1", "agentWindow");
    expect(ownership.ownerOf("s1")).toBeUndefined();
  });

  it("releaseAll frees every session of a closing surface", () => {
    const ownership = new SessionOwnership();
    ownership.acquire("s1", "agentWindow");
    ownership.acquire("s2", "agentWindow");
    ownership.acquire("s3", "sidebar");
    expect(ownership.releaseAll("agentWindow").sort()).toEqual(["s1", "s2"]);
    expect(ownership.ownerOf("s3")).toBe("sidebar");
  });
});

describe("SessionOwnership write gate", () => {
  it("refuses writes from the surface not displaying the session", () => {
    const ownership = new SessionOwnership();
    ownership.noteLoaded("s1", "agentWindow");
    expect(() => ownership.assertCanWrite("s1", "sidebar")).toThrow(
      /Agent window/,
    );
    expect(() => ownership.assertCanWrite("s1", "agentWindow")).not.toThrow();
    // A different session is fine for the sidebar.
    expect(() => ownership.assertCanWrite("s2", "sidebar")).not.toThrow();
    // Writing a session the sidebar is not displaying (e.g. renaming
    // s2 from the history list) must not hijack its current session.
    expect(ownership.currentSessionOf("sidebar")).toBeUndefined();
    expect(ownership.ownerOf("s2")).toBeUndefined();
  });

  it("refuses loading a session the other surface displays, transfers otherwise", () => {
    const ownership = new SessionOwnership();
    ownership.noteLoaded("s1", "sidebar");
    expect(ownership.noteLoaded("s1", "agentWindow")).toEqual({
      ok: false,
      owner: "sidebar",
    });
    // Sidebar moves to a fresh session: transfer becomes possible.
    ownership.clearCurrent("sidebar");
    expect(ownership.noteLoaded("s1", "agentWindow")).toEqual({
      ok: true,
      transferredFrom: "sidebar",
    });
    expect(ownership.ownerOf("s1")).toBe("agentWindow");
    // Now the sidebar is the one refused.
    expect(() => ownership.assertCanWrite("s1", "sidebar")).toThrow();
  });

  it("explicit transfer clears the previous surface's current session", () => {
    const ownership = new SessionOwnership();
    ownership.noteLoaded("s1", "sidebar");
    ownership.acquire("s1", "agentWindow", { transfer: true });
    expect(ownership.currentSessionOf("sidebar")).toBeUndefined();
    expect(ownership.currentSessionOf("agentWindow")).toBe("s1");
    expect(() => ownership.assertCanWrite("s1", "agentWindow")).not.toThrow();
  });

  it("guards delete/clear against the other surface's open session", () => {
    const ownership = new SessionOwnership();
    ownership.noteLoaded("s1", "agentWindow");
    expect(() => ownership.assertCanDelete("s1", "sidebar")).toThrow(/delete/);
    expect(() => ownership.assertCanDelete("s2", "sidebar")).not.toThrow();
    expect(() => ownership.assertCanClear("sidebar")).toThrow(/clear/);
    ownership.releaseAll("agentWindow");
    expect(() => ownership.assertCanClear("sidebar")).not.toThrow();
    expect(() => ownership.assertCanWrite("s1", "sidebar")).not.toThrow();
  });

  it("forget drops ownership and current tracking after delete", () => {
    const ownership = new SessionOwnership();
    ownership.noteLoaded("s1", "sidebar");
    ownership.forget("s1");
    expect(ownership.ownerOf("s1")).toBeUndefined();
    expect(ownership.currentSessionOf("sidebar")).toBeUndefined();
    expect(ownership.noteLoaded("s1", "agentWindow")).toEqual({ ok: true });
  });
});

describe("SessionOwnership current/stale semantics", () => {
  it("renaming another session does not hijack current or block the other surface", () => {
    const ownership = new SessionOwnership();
    ownership.noteLoaded("s1", "sidebar");
    // Sidebar renames s2 from the history list: fetch (no claim) + save
    // (write gate only). Neither may move sidebar's current off s1.
    expect(() => ownership.assertCanWrite("s2", "sidebar")).not.toThrow();
    expect(ownership.currentSessionOf("sidebar")).toBe("s1");
    // The Agent window can still open s2, and s1 stays protected.
    expect(ownership.noteLoaded("s2", "agentWindow").ok).toBe(true);
    expect(() => ownership.assertCanWrite("s1", "agentWindow")).toThrow();
  });

  it("a failed display load rolls back instead of leaving a ghost current", () => {
    const ownership = new SessionOwnership();
    ownership.noteLoaded("s1", "sidebar");
    const claim = ownership.beginLoad("missing", "sidebar");
    expect(claim.ok).toBe(true);
    if (claim.ok) {
      claim.rollback();
    }
    // Previous current restored, no ghost ownership of "missing".
    expect(ownership.currentSessionOf("sidebar")).toBe("s1");
    expect(ownership.ownerOf("missing")).toBeUndefined();
    // The ghost does not block the other surface or clear-all checks
    // beyond the real current session.
    expect(ownership.noteLoaded("missing", "agentWindow").ok).toBe(true);
    ownership.releaseAll("agentWindow");
    ownership.clearCurrent("sidebar");
    expect(() => ownership.assertCanClear("agentWindow")).not.toThrow();
  });

  it("rollback does not undo a newer claim that superseded the failed load", () => {
    const ownership = new SessionOwnership();
    const claim = ownership.beginLoad("s1", "sidebar");
    ownership.noteLoaded("s2", "sidebar");
    if (claim.ok) {
      claim.rollback();
    }
    expect(ownership.currentSessionOf("sidebar")).toBe("s2");
  });

  it("compact/runTurn gate: stale copy cannot write after transfer + panel close", () => {
    const ownership = new SessionOwnership();
    // Sidebar displays s1; Agent window opens and takes it over.
    ownership.noteLoaded("s1", "sidebar");
    ownership.acquire("s1", "agentWindow", { transfer: true });
    ownership.clearCurrent("sidebar");
    // While the panel is open the sidebar is refused outright.
    expect(() => ownership.assertCanWrite("s1", "sidebar")).toThrow(
      /Agent window/,
    );
    // Panel closes: ownership released, but the sidebar's stale copy
    // still may not overwrite what the panel wrote (save/compact/
    // runTurn all pass this gate).
    ownership.releaseAll("agentWindow");
    expect(ownership.isStale("s1", "sidebar")).toBe(true);
    expect(() => ownership.assertCanWrite("s1", "sidebar")).toThrow(/stale/);
    // Reopening the session reloads the latest version and unblocks.
    expect(ownership.noteLoaded("s1", "sidebar").ok).toBe(true);
    expect(ownership.isStale("s1", "sidebar")).toBe(false);
    expect(() => ownership.assertCanWrite("s1", "sidebar")).not.toThrow();
  });

  it("moving a surface to a fresh session marks its old session stale for it", () => {
    const ownership = new SessionOwnership();
    ownership.noteLoaded("s1", "sidebar");
    // Agent window opened without a session id to transfer; the
    // sidebar is moved to a fresh session, then the panel loads s1.
    ownership.clearCurrent("sidebar");
    expect(ownership.noteLoaded("s1", "agentWindow").ok).toBe(true);
    ownership.releaseAll("agentWindow");
    expect(() => ownership.assertCanWrite("s1", "sidebar")).toThrow(/stale/);
  });

  it("no stale mark when the other surface was not displaying the session", () => {
    const ownership = new SessionOwnership();
    ownership.noteLoaded("s1", "sidebar");
    ownership.noteLoaded("s2", "sidebar");
    // Agent window takes s1, which the sidebar is not displaying;
    // renaming s1 from the sidebar afterwards stays allowed.
    expect(ownership.noteLoaded("s1", "agentWindow").ok).toBe(true);
    ownership.releaseAll("agentWindow");
    expect(ownership.isStale("s1", "sidebar")).toBe(false);
    expect(() => ownership.assertCanWrite("s1", "sidebar")).not.toThrow();
  });

  it("noteDisplayed establishes current for a fresh session's first turn", () => {
    const ownership = new SessionOwnership();
    ownership.assertCanWrite("fresh", "sidebar");
    ownership.noteDisplayed("fresh", "sidebar");
    expect(ownership.currentSessionOf("sidebar")).toBe("fresh");
    expect(ownership.noteLoaded("fresh", "agentWindow")).toEqual({
      ok: false,
      owner: "sidebar",
    });
  });

  it("forget clears stale marks so a recreated session is writable", () => {
    const ownership = new SessionOwnership();
    ownership.noteLoaded("s1", "sidebar");
    ownership.acquire("s1", "agentWindow", { transfer: true });
    ownership.releaseAll("agentWindow");
    expect(() => ownership.assertCanWrite("s1", "sidebar")).toThrow(/stale/);
    ownership.forget("s1");
    expect(() => ownership.assertCanWrite("s1", "sidebar")).not.toThrow();
  });
});

describe("SerialQueue", () => {
  it("runs concurrent operations one at a time in order", async () => {
    const queue = new SerialQueue();
    const events: string[] = [];
    const slow = queue.run(async () => {
      events.push("first:start");
      await new Promise((resolve) => setTimeout(resolve, 30));
      events.push("first:end");
      return 1;
    });
    const fast = queue.run(async () => {
      events.push("second:start");
      events.push("second:end");
      return 2;
    });
    await expect(slow).resolves.toBe(1);
    await expect(fast).resolves.toBe(2);
    expect(events).toEqual([
      "first:start",
      "first:end",
      "second:start",
      "second:end",
    ]);
  });

  it("a failed operation does not poison the queue", async () => {
    const queue = new SerialQueue();
    await expect(
      queue.run(async () => {
        throw new Error("boom");
      }),
    ).rejects.toThrow("boom");
    await expect(queue.run(async () => "ok")).resolves.toBe("ok");
  });
});

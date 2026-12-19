import { describe, expect, it } from "vitest";

import {
  decideOpenAgentWindow,
  resolveDefaultWindow,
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
    expect(ownership.currentSessionOf("sidebar")).toBe("s2");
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

import { describe, expect, it } from "vitest";

import {
  decideOpenAgentWindow,
  resolveDefaultWindow,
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
    expect(
      ownership.acquire("s1", "agentWindow", { transfer: true }),
    ).toEqual({ ok: true, transferredFrom: "sidebar" });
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

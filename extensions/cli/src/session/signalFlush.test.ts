import { EventEmitter } from "events";

import { afterEach, describe, expect, it, vi } from "vitest";

import {
  installSignalFlush,
  type SignalTarget,
} from "core/session/signalFlush.js";

function setup(options: { sigtermGraceMs?: number } = {}) {
  const target = new EventEmitter();
  const flush = vi.fn();
  const release = vi.fn();
  const killSelf = vi.fn();
  const uninstall = installSignalFlush({
    flush,
    release,
    killSelf,
    sigtermGraceMs: options.sigtermGraceMs ?? 1_000,
    target: target as unknown as SignalTarget,
  });
  return { target, flush, release, killSelf, uninstall };
}

describe("installSignalFlush", () => {
  afterEach(() => {
    vi.useRealTimers();
  });

  it("SIGTERM as sole listener flushes, releases, and re-raises at once", () => {
    const { target, release, killSelf } = setup();
    target.emit("SIGTERM");
    expect(release).toHaveBeenCalledTimes(1);
    expect(killSelf).toHaveBeenCalledWith("SIGTERM");
    expect(target.listenerCount("SIGTERM")).toBe(0);
  });

  it("SIGTERM is not swallowed by a cleanup-only handler", () => {
    vi.useFakeTimers();
    const { target, release, killSelf } = setup();
    // Terminal restore / telemetry / shutdown callbacks: clean up, but
    // never exit. Their presence used to swallow SIGTERM entirely.
    const cleanup = vi.fn();
    target.on("SIGTERM", cleanup);

    target.emit("SIGTERM");
    expect(release).toHaveBeenCalledTimes(1);
    expect(cleanup).toHaveBeenCalledTimes(1);
    expect(killSelf).not.toHaveBeenCalled();

    // Grace expires with the process still alive: remaining listeners
    // are removed and the signal re-raised so it dies by SIGTERM.
    vi.advanceTimersByTime(1_000);
    expect(killSelf).toHaveBeenCalledWith("SIGTERM");
    expect(target.listenerCount("SIGTERM")).toBe(0);
  });

  it("a second SIGTERM during the grace period escalates immediately", () => {
    vi.useFakeTimers();
    const { target, killSelf } = setup();
    target.on("SIGTERM", () => {});
    target.emit("SIGTERM");
    expect(killSelf).not.toHaveBeenCalled();
    target.emit("SIGTERM");
    expect(killSelf).toHaveBeenCalledWith("SIGTERM");
    expect(target.listenerCount("SIGTERM")).toBe(0);
  });

  it("SIGINT with another handler flushes but keeps leases and stays armed", () => {
    const { target, flush, release, killSelf } = setup();
    // The TUI's double-Ctrl+C handler: first press may not exit.
    target.on("SIGINT", () => {});
    target.emit("SIGINT");
    target.emit("SIGINT");
    expect(flush).toHaveBeenCalledTimes(2);
    expect(release).not.toHaveBeenCalled();
    expect(killSelf).not.toHaveBeenCalled();
    expect(target.listenerCount("SIGINT")).toBe(2);
  });

  it("SIGINT as sole listener releases and re-raises", () => {
    const { target, release, killSelf } = setup();
    target.emit("SIGINT");
    expect(release).toHaveBeenCalledTimes(1);
    expect(killSelf).toHaveBeenCalledWith("SIGINT");
    expect(target.listenerCount("SIGINT")).toBe(0);
  });

  it("uninstall removes both handlers and cancels the grace timer", () => {
    vi.useFakeTimers();
    const { target, killSelf, uninstall } = setup();
    target.on("SIGTERM", () => {});
    target.emit("SIGTERM");
    uninstall();
    vi.advanceTimersByTime(5_000);
    expect(killSelf).not.toHaveBeenCalled();
    expect(target.listenerCount("SIGINT")).toBe(0);
  });
});

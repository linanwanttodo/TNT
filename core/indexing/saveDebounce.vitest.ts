import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { SaveReindexDebouncer } from "./saveDebounce";

describe("SaveReindexDebouncer", () => {
  beforeEach(() => {
    vi.useFakeTimers();
  });
  afterEach(() => {
    vi.useRealTimers();
  });

  it("coalesces repeated saves of the same file into one run after 800ms", () => {
    const debouncer = new SaveReindexDebouncer();
    const run = vi.fn();
    debouncer.schedule("file:///a.ts", run);
    vi.advanceTimersByTime(500);
    debouncer.schedule("file:///a.ts", run);
    vi.advanceTimersByTime(799);
    expect(run).not.toHaveBeenCalled();
    vi.advanceTimersByTime(1);
    expect(run).toHaveBeenCalledTimes(1);
    expect(debouncer.pendingCount).toBe(0);
  });

  it("runs only the latest scheduled function for a file", () => {
    const debouncer = new SaveReindexDebouncer();
    const first = vi.fn();
    const second = vi.fn();
    debouncer.schedule("file:///a.ts", first);
    debouncer.schedule("file:///a.ts", second);
    vi.advanceTimersByTime(800);
    expect(first).not.toHaveBeenCalled();
    expect(second).toHaveBeenCalledTimes(1);
  });

  it("keeps different files independent and supports cancel", () => {
    const debouncer = new SaveReindexDebouncer();
    const a = vi.fn();
    const b = vi.fn();
    debouncer.schedule("file:///a.ts", a);
    debouncer.schedule("file:///b.ts", b);
    debouncer.cancel("file:///a.ts");
    vi.advanceTimersByTime(800);
    expect(a).not.toHaveBeenCalled();
    expect(b).toHaveBeenCalledTimes(1);
  });
});

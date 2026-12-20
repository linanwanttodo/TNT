import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { AutocompleteDebouncer } from "./AutocompleteDebouncer.js";

describe("AutocompleteDebouncer", () => {
  beforeEach(() => {
    vi.useFakeTimers();
  });

  afterEach(() => {
    vi.useRealTimers();
  });

  it("lets a single request through after the delay", async () => {
    const debouncer = new AutocompleteDebouncer();
    const pending = debouncer.delayAndShouldDebounce(350);
    await vi.advanceTimersByTimeAsync(350);
    await expect(pending).resolves.toBe(false);
  });

  it("rapid consecutive triggers only let the last one through", async () => {
    const debouncer = new AutocompleteDebouncer();
    const sent: number[] = [];
    const triggers = [0, 1, 2, 3, 4].map((index) =>
      debouncer.delayAndShouldDebounce(200).then((shouldDebounce) => {
        if (!shouldDebounce) {
          sent.push(index);
        }
        return shouldDebounce;
      }),
    );

    // 被取代的请求应立即 resolve 为 true，而不是悬挂。
    await vi.advanceTimersByTimeAsync(0);
    await expect(Promise.all(triggers.slice(0, 4))).resolves.toEqual([
      true,
      true,
      true,
      true,
    ]);

    await vi.advanceTimersByTimeAsync(200);
    await expect(Promise.all(triggers)).resolves.toEqual([
      true,
      true,
      true,
      true,
      false,
    ]);
    // 五次快速触发只真正发出一次（最后一次）。
    expect(sent).toEqual([4]);
  });

  it("a trigger after the previous one fired is not debounced", async () => {
    const debouncer = new AutocompleteDebouncer();
    const first = debouncer.delayAndShouldDebounce(100);
    await vi.advanceTimersByTimeAsync(100);
    await expect(first).resolves.toBe(false);

    const second = debouncer.delayAndShouldDebounce(100);
    await vi.advanceTimersByTimeAsync(100);
    await expect(second).resolves.toBe(false);
  });
});

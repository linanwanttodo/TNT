import { beforeEach, describe, expect, it } from "vitest";

import {
  attributeCacheMiss,
  cachePrefixKeys,
  classifyCachePrefix,
  COMPACTION_PREFIX_STATE,
  COLD_PREFIX_STATE,
  forgetCachePrefixes,
  HISTORY_REWRITTEN,
  MIN_CACHEABLE_PREFIX_TOKENS,
  recallCachePrefix,
  rememberCachePrefix,
  serializeCachePrefix,
} from "core/cache/prefixState.js";
import type { RequestHeader } from "core/cache/requestHeader.js";

const base: RequestHeader = {
  model: "deepseek-chat",
  systemMessage: "base prompt",
  tools: [{ function: { name: "Read" } }],
  temperature: 0,
  mode: "default",
};

describe("classifyCachePrefix", () => {
  it("reports no verdict without a previous request", () => {
    expect(classifyCachePrefix(undefined, base)).toBeUndefined();
  });

  it("calls an identical prefix full", () => {
    expect(classifyCachePrefix({ ...base }, { ...base })).toEqual({
      state: "full",
      reasons: [],
    });
  });

  it("treats an empty tool list as the same as a missing one", () => {
    expect(
      classifyCachePrefix(
        { ...base, tools: [] },
        { ...base, tools: undefined },
      ),
    ).toEqual({ state: "full", reasons: [] });
  });

  it("calls a newly appended system update a passthrough", () => {
    expect(
      classifyCachePrefix(
        { ...base, systemMessageUpdates: ["rule one"] },
        { ...base, systemMessageUpdates: ["rule one", "rule two"] },
      ),
    ).toEqual({
      state: "passthrough",
      reasons: ["appended:systemMessageUpdates"],
    });
  });

  it("calls a newly appended tool a passthrough", () => {
    expect(
      classifyCachePrefix(base, {
        ...base,
        tools: [{ function: { name: "Read" } }, { function: { name: "Edit" } }],
      }),
    ).toEqual({ state: "passthrough", reasons: ["appended:tools"] });
  });

  it("calls a suffix-extended system message a passthrough", () => {
    // A delegated run's prompt is the family prompt with its own notice
    // appended: every byte the provider cached is still the request's prefix.
    expect(
      classifyCachePrefix(
        { ...base, systemMessage: "base prompt" },
        { ...base, systemMessage: "base prompt\n\nagent notice" },
      ),
    ).toEqual({ state: "passthrough", reasons: ["extended:systemMessage"] });
  });

  it("blames the system message when it shrinks", () => {
    expect(
      classifyCachePrefix(
        { ...base, systemMessage: "base prompt\n\nagent notice" },
        { ...base, systemMessage: "base prompt" },
      ),
    ).toEqual({ state: "invalidated", reasons: ["systemMessage"] });
  });

  it("calls a rewritten system message a passthrough while its old bytes still prefix the new ones", () => {
    // "base prompt v2" carries "base prompt" byte for byte, so the provider
    // re-reads the cached head and only the tail is new. The judgment layer
    // reports bytes, not intent; a change that breaks the head mid-string is
    // the one that invalidates.
    expect(
      classifyCachePrefix(base, { ...base, systemMessage: "base prompt v2" }),
    ).toEqual({ state: "passthrough", reasons: ["extended:systemMessage"] });
  });

  it("blames the tool list when a tool was reordered", () => {
    const twoTools: RequestHeader = {
      ...base,
      tools: [{ function: { name: "Read" } }, { function: { name: "Edit" } }],
    };

    expect(
      classifyCachePrefix(twoTools, {
        ...base,
        tools: [{ function: { name: "Edit" } }, { function: { name: "Read" } }],
      }),
    ).toEqual({ state: "invalidated", reasons: ["tools"] });
  });

  it("blames the tool list when a tool was dropped", () => {
    const twoTools: RequestHeader = {
      ...base,
      tools: [{ function: { name: "Read" } }, { function: { name: "Edit" } }],
    };

    expect(classifyCachePrefix(twoTools, base)).toEqual({
      state: "invalidated",
      reasons: ["tools"],
    });
  });

  it("does not blame a permission mode the provider never sees", () => {
    // The billed prefix is the bytes that were sent. A mode switch that leaves
    // them alone is not a cache miss, and claiming it was made the metric lie
    // exactly where the append path now avoids the miss.
    expect(classifyCachePrefix(base, { ...base, mode: "plan" })).toEqual({
      state: "full",
      reasons: [],
    });
  });

  it("calls a mode-appended prompt tail a passthrough", () => {
    // The plan rules are appended after the prompt the provider cached, so the
    // cached bytes still apply; the rewrite's own cost is billed where it
    // happens (the system prompt round), not invented here.
    expect(
      classifyCachePrefix(base, {
        ...base,
        mode: "plan",
        systemMessage: `${base.systemMessage} plan rules`,
      }),
    ).toEqual({
      state: "passthrough",
      reasons: ["extended:systemMessage"],
    });
  });

  it("does not invalidate a prefix because the output budget moved", () => {
    // The window shrinks as the history grows, so the computed max_tokens moves
    // on ordinary rounds. It is not part of the cached prompt and must not be
    // reported as a rewritten prefix.
    expect(
      classifyCachePrefix(
        { ...base, maxTokens: 2048 },
        { ...base, maxTokens: 1024 },
      ),
    ).toEqual({ state: "full", reasons: [] });
  });

  it("names every field that moved", () => {
    expect(
      classifyCachePrefix(base, {
        ...base,
        model: "deepseek-reasoner",
        mode: "plan",
      }),
    ).toEqual({ state: "invalidated", reasons: ["model"] });
  });

  it("reports nothing when neither a previous request nor a rewrite exists", () => {
    expect(
      classifyCachePrefix(undefined, base, { historyRewritten: false }),
    ).toBeUndefined();
  });

  it("blames a rewritten history even without a previous request", () => {
    expect(
      classifyCachePrefix(undefined, base, { historyRewritten: true }),
    ).toEqual({ state: "invalidated", reasons: [HISTORY_REWRITTEN] });
  });

  it("blames the rewrite on top of an otherwise identical prefix", () => {
    expect(
      classifyCachePrefix(
        { ...base },
        { ...base },
        {
          historyRewritten: true,
        },
      ),
    ).toEqual({ state: "invalidated", reasons: [HISTORY_REWRITTEN] });
  });

  it("keeps both reasons when the prefix moved and the history was rewritten", () => {
    expect(
      classifyCachePrefix(
        base,
        { ...base, systemMessage: `${base.systemMessage} more` },
        {
          historyRewritten: true,
        },
      ),
    ).toEqual({
      state: "invalidated",
      reasons: ["extended:systemMessage", HISTORY_REWRITTEN],
    });
  });
});

describe("serializeCachePrefix", () => {
  it("keeps nested tool fields instead of collapsing them", () => {
    const read = serializeCachePrefix({
      model: "m",
      tools: [{ function: { name: "Read" } }],
    });
    const edit = serializeCachePrefix({
      model: "m",
      tools: [{ function: { name: "Edit" } }],
    });

    expect(read).not.toBe(edit);
  });

  it("is stable for the same prefix built twice", () => {
    expect(serializeCachePrefix(base)).toBe(serializeCachePrefix({ ...base }));
  });
});

describe("cachePrefixKeys", () => {
  it("gives stable short hashes for the prefix and its halves", () => {
    const first = cachePrefixKeys(base);
    const second = cachePrefixKeys({ ...base });

    expect(first).toEqual(second);
    expect(first.prefix).toHaveLength(12);
    expect(first.system).toHaveLength(12);
    expect(first.tools).toHaveLength(12);
  });

  it("changes the system hash only when the system block moved", () => {
    const before = cachePrefixKeys(base);
    const after = cachePrefixKeys({
      ...base,
      tools: [{ function: { name: "Edit" } }],
    });

    expect(after.system).toBe(before.system);
    expect(after.tools).not.toBe(before.tools);
  });
});

describe("cache prefix memory", () => {
  beforeEach(() => forgetCachePrefixes());

  it("returns what was remembered for a scope", () => {
    rememberCachePrefix("tnt-a", base);
    expect(recallCachePrefix("tnt-a")).toEqual(base);
  });

  it("keeps scopes apart", () => {
    rememberCachePrefix("tnt-a", base);
    expect(recallCachePrefix("tnt-b")).toBeUndefined();
  });

  it("shares one slot for a missing scope", () => {
    rememberCachePrefix(undefined, base);
    expect(recallCachePrefix(undefined)).toEqual(base);
  });
});

describe("attributeCacheMiss", () => {
  const longEnough = MIN_CACHEABLE_PREFIX_TOKENS;

  it("says nothing when the cache was read", () => {
    expect(
      attributeCacheMiss({
        verdict: { state: "full", reasons: [] },
        cacheReadTokens: 400,
        inputTokens: 2000,
      }),
    ).toBeUndefined();
  });

  it("says nothing below the cacheable prefix length", () => {
    expect(
      attributeCacheMiss({
        verdict: { state: "full", reasons: [] },
        cacheReadTokens: 0,
        inputTokens: longEnough - 1,
      }),
    ).toBeUndefined();
  });

  it("says nothing without a verdict", () => {
    expect(
      attributeCacheMiss({ cacheReadTokens: 0, inputTokens: 5000 }),
    ).toBeUndefined();
  });

  it("keeps the labels for a first request and a compaction request apart", () => {
    expect(COLD_PREFIX_STATE).toBe("cold");
    expect(COMPACTION_PREFIX_STATE).toBe("compaction");
  });

  it("blames the provider for a miss on an identical prefix", () => {
    expect(
      attributeCacheMiss({
        verdict: { state: "full", reasons: [] },
        cacheReadTokens: 0,
        inputTokens: longEnough,
      }),
    ).toBe("provider");
  });

  it("blames the prefix when it was invalidated", () => {
    expect(
      attributeCacheMiss({
        verdict: { state: "invalidated", reasons: ["systemMessage"] },
        cacheReadTokens: 0,
        inputTokens: longEnough,
      }),
    ).toBe("prefix");
  });
});

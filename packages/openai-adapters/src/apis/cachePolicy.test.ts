import { afterEach, describe, expect, it, vi } from "vitest";

import {
  cacheRetention,
  cacheTtlLabel,
  parseCacheTtlMs,
  resolveCachePolicy,
} from "./cachePolicy.js";

const MINUTE = 60 * 1000;
const HOUR = 60 * MINUTE;

afterEach(() => {
  vi.unstubAllEnvs();
});

describe("cacheRetention", () => {
  it("defaults to the one-hour long target", () => {
    expect(cacheRetention(undefined)).toBe("long");
    expect(cacheRetention("")).toBe("long");
    expect(cacheRetention(" SHORT ")).toBe("short");
    expect(cacheRetention("none")).toBe("none");
    expect(cacheRetention("nonsense")).toBe("long");
  });

  it("reads the environment when no argument is given", () => {
    vi.stubEnv("TNT_CACHE_RETENTION", "short");
    expect(cacheRetention()).toBe("short");
  });
});

describe("parseCacheTtlMs", () => {
  it("parses milliseconds and durations, rejects nonsense", () => {
    expect(parseCacheTtlMs(3_600_000)).toBe(HOUR);
    expect(parseCacheTtlMs("3600000")).toBe(HOUR);
    expect(parseCacheTtlMs("1h")).toBe(HOUR);
    expect(parseCacheTtlMs("30m")).toBe(30 * MINUTE);
    expect(parseCacheTtlMs("90s")).toBe(90_000);
    expect(parseCacheTtlMs("1.5h")).toBe(90 * MINUTE);
    expect(parseCacheTtlMs("")).toBeUndefined();
    expect(parseCacheTtlMs("soon")).toBeUndefined();
    expect(parseCacheTtlMs(0)).toBeUndefined();
    expect(parseCacheTtlMs(-5)).toBeUndefined();
  });

  it("labels selected TTLs for the wire", () => {
    expect(cacheTtlLabel(5 * MINUTE)).toBe("5m");
    expect(cacheTtlLabel(30 * MINUTE)).toBe("30m");
    expect(cacheTtlLabel(HOUR)).toBe("1h");
    expect(cacheTtlLabel(12 * HOUR)).toBe("12h");
  });
});

describe("resolveCachePolicy", () => {
  it("defaults Anthropic to one hour and honors short", () => {
    expect(resolveCachePolicy("anthropic", "claude-sonnet")).toMatchObject({
      mode: "explicit",
      retention: "long",
      ttlMs: HOUR,
      requestedTtlMs: HOUR,
      maxBreakpoints: 4,
      supportsLongRetention: true,
    });

    vi.stubEnv("TNT_CACHE_RETENTION", "short");
    expect(resolveCachePolicy("anthropic", "claude-sonnet").ttlMs).toBe(
      5 * MINUTE,
    );
  });

  it("clamps a configured TTL to the provider's steps", () => {
    // Below the one-hour step: the five-minute step, never over the ask.
    vi.stubEnv("TNT_CACHE_TTL_MS", String(30 * MINUTE));
    expect(resolveCachePolicy("anthropic", "claude-sonnet").ttlMs).toBe(
      5 * MINUTE,
    );
    // Above the provider maximum: the maximum.
    vi.stubEnv("TNT_CACHE_TTL", "2h");
    vi.stubEnv("TNT_CACHE_TTL_MS", "");
    expect(resolveCachePolicy("moonshot", "kimi-k3").ttlMs).toBe(HOUR);
    // A provider that only sells five minutes stays at five minutes.
    vi.unstubAllEnvs();
    expect(resolveCachePolicy("dashscope", "qwen3-max").ttlMs).toBe(5 * MINUTE);
    expect(resolveCachePolicy("zai", "glm-5").ttlMs).toBe(5 * MINUTE);
  });

  it("keeps DeepSeek's implicit cache long-lived whatever was asked", () => {
    const policy = resolveCachePolicy("deepseek", "deepseek-reasoner");
    expect(policy.mode).toBe("implicit");
    expect(policy.ttlMs).toBe(24 * HOUR);
    expect(policy.maxBreakpoints).toBe(0);

    vi.stubEnv("TNT_CACHE_TTL", "5m");
    expect(resolveCachePolicy("deepseek", "deepseek-chat").ttlMs).toBe(
      24 * HOUR,
    );
  });

  it("treats a DeepSeek Anthropic endpoint as DeepSeek", () => {
    const policy = resolveCachePolicy(
      "anthropic",
      "claude-sonnet",
      "https://api.deepseek.com/anthropic",
    );
    expect(policy.mode).toBe("implicit");
    expect(policy.ttlMs).toBe(24 * HOUR);
  });

  it("matches OpenAI's steps to the one-hour default without exceeding it", () => {
    const explicit = resolveCachePolicy("openai", "gpt-5.6-sol");
    expect(explicit.mode).toBe("explicit");
    // Steps are 30m/12h; the one-hour default takes 30m, not 12h.
    expect(explicit.ttlMs).toBe(30 * MINUTE);
    expect(explicit.maxBreakpoints).toBe(4);

    // An explicit long with no TTL takes the provider maximum.
    vi.stubEnv("TNT_CACHE_RETENTION", "long");
    expect(resolveCachePolicy("openai", "gpt-6.1-sol").ttlMs).toBe(12 * HOUR);

    // A configured twelve hours does too; one hour does not.
    vi.unstubAllEnvs();
    vi.stubEnv("TNT_CACHE_TTL", "12h");
    expect(resolveCachePolicy("openai", "gpt-5.6-sol").ttlMs).toBe(12 * HOUR);
    vi.stubEnv("TNT_CACHE_TTL", "1h");
    expect(resolveCachePolicy("openai", "gpt-5.6-sol").ttlMs).toBe(30 * MINUTE);

    const implicit = resolveCachePolicy("openai", "gpt-4o");
    expect(implicit.mode).toBe("implicit");
    expect(implicit.maxBreakpoints).toBe(0);
    expect(implicit.ttlMs).toBe(30 * MINUTE);
  });

  it("defaults Moonshot and Gemini to a one-hour estimate", () => {
    expect(resolveCachePolicy("moonshot", "kimi-k3").ttlMs).toBe(HOUR);
    vi.stubEnv("TNT_CACHE_RETENTION", "short");
    expect(resolveCachePolicy("moonshot", "kimi-k3").ttlMs).toBe(5 * MINUTE);
    vi.unstubAllEnvs();

    expect(resolveCachePolicy("gemini", "gemini-4-pro")).toMatchObject({
      mode: "implicit",
      ttlMs: HOUR,
      minTokens: 2048,
    });
  });

  it("estimates an unknown provider at the requested lifetime", () => {
    const policy = resolveCachePolicy("acme", "acme-ultra-1");
    expect(policy.mode).toBe("implicit");
    expect(policy.ttlMs).toBe(HOUR);

    expect(
      resolveCachePolicy("acme", "acme-ultra-1", undefined, {
        ttlMs: 12 * HOUR,
      }).ttlMs,
    ).toBe(12 * HOUR);
    expect(
      resolveCachePolicy("anthropic", "claude-sonnet", undefined, {
        retention: "short",
      }).ttlMs,
    ).toBe(5 * MINUTE);
  });

  it("knows which providers have no prompt cache to preserve", () => {
    for (const provider of ["ollama", "lmstudio", "vllm"]) {
      expect(resolveCachePolicy(provider, "local-model").mode, provider).toBe(
        "none",
      );
    }
  });

  it("turns every provider off when retention is none", () => {
    vi.stubEnv("TNT_CACHE_RETENTION", "none");
    for (const provider of ["anthropic", "openai", "deepseek", "moonshot"]) {
      const policy = resolveCachePolicy(provider, "any-model");
      expect(policy.mode, provider).toBe("none");
      expect(policy.ttlMs, provider).toBe(0);
      expect(policy.maxBreakpoints, provider).toBe(0);
    }
  });
});

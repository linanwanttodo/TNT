/**
 * How each provider's prompt cache is reached, and how long it lives.
 *
 * - `explicit`: the request places cache markers and may choose a TTL.
 * - `implicit`: the provider caches a stable prefix on its own; the TTL is
 *   the estimate the client plans pruning and waits around.
 * - `none`: no cache to preserve.
 *
 * The requested lifetime defaults to one hour and is matched against what
 * the provider offers: a provider that only sells five minutes gets five
 * minutes, one that offers an hour gets an hour, and one whose steps
 * straddle the request (thirty minutes or twelve hours) gets the largest
 * step that does not exceed it. An explicit `long` retention with no TTL
 * takes the provider's longest step; `short` takes its shortest. The
 * request is configurable through settings (bridged into the environment
 * by the CLI) or directly: `TNT_CACHE_TTL_MS`, `TNT_CACHE_TTL` (`5m`,
 * `1h`), `TNT_CACHE_RETENTION` (`short`/`long`/`none`).
 *
 * Provider lifetimes, from the vendors' documentation:
 * - Anthropic/Bedrock markers default to 5m, accept 1h:
 *   https://platform.claude.com/docs/en/build-with-claude/prompt-caching
 * - Moonshot/Kimi `prompt_cache_options.ttl` is `5m` (default) or `1h`:
 *   https://platform.moonshot.cn/docs/guide/prompt-caching
 * - OpenAI `prompt_cache_options.ttl` is `30m` or `12h` on models that
 *   read explicit breakpoints; older models cache implicitly:
 *   https://developers.openai.com/api/docs/guides/prompt-caching
 * - DeepSeek caches implicitly on disk for hours to days:
 *   https://api-docs.deepseek.com/guides/kv_cache
 * - Gemini implicit caching has no guaranteed TTL; explicit
 *   `cachedContents` default to 1h:
 *   https://ai.google.dev/gemini-api/docs/caching
 */
export type CacheRetention = "short" | "long" | "none";
export type CacheMode = "explicit" | "implicit" | "none";

export interface CachePolicy {
  retention: CacheRetention;
  mode: CacheMode;
  /** The provider-side lifetime selected for this request; 0 when none. */
  ttlMs: number;
  /** The lifetime the user asked for, before provider clamping. */
  requestedTtlMs: number;
  /** The lifetimes this provider offers, shortest first. */
  ttlOptionsMs: number[];
  /** Markers the provider reads; 0 for implicit caching. */
  maxBreakpoints: number;
  /** Shortest prefix the provider is willing to cache. */
  minTokens: number;
  /** Whether a longer-than-shortest TTL exists for this provider. */
  supportsLongRetention: boolean;
}

export interface CachePolicyOptions {
  retention?: CacheRetention;
  ttlMs?: number;
}

export const CACHE_RETENTION_ENV = "TNT_CACHE_RETENTION";
export const CACHE_TTL_MS_ENV = "TNT_CACHE_TTL_MS";
export const CACHE_TTL_ENV = "TNT_CACHE_TTL";

const MINUTE = 60 * 1000;
const HOUR = 60 * MINUTE;

/** The lifetime a session asks for when the user configured nothing. */
export const DEFAULT_CACHE_TTL_MS = HOUR;

const FIVE_MINUTES = 5 * MINUTE;
const DEEPSEEK_TTL_MS = 24 * HOUR;

/**
 * Parses a configured cache lifetime: a plain number is milliseconds, a
 * suffixed one is a duration (`90s`, `30m`, `1h`, `1.5h`, `2d`).
 * Unparseable or non-positive input is `undefined`, so a typo falls back
 * to the default instead of disabling the cache or throwing per request.
 */
export function parseCacheTtlMs(
  raw: string | number | undefined | null,
): number | undefined {
  if (typeof raw === "number") {
    return Number.isFinite(raw) && raw > 0 ? Math.round(raw) : undefined;
  }
  const value = (raw ?? "").trim().toLowerCase();
  if (!value) {
    return undefined;
  }
  const match = /^(\d+(?:\.\d+)?)\s*(ms|s|m|h|d)?$/.exec(value);
  if (!match) {
    return undefined;
  }
  const unitMs =
    match[2] === "d"
      ? 24 * HOUR
      : match[2] === "h"
        ? HOUR
        : match[2] === "m"
          ? MINUTE
          : match[2] === "s"
            ? 1000
            : 1;
  const ttlMs = Math.round(Number(match[1]) * unitMs);
  return ttlMs > 0 ? ttlMs : undefined;
}

/**
 * The retention the environment asks for. Unset means the default
 * one-hour target, reported as `long`; `resolveCachePolicy` still
 * distinguishes an explicit `long` (provider maximum) from the default.
 */
export function cacheRetention(
  raw: string | undefined = process.env[CACHE_RETENTION_ENV],
): CacheRetention {
  const value = (raw ?? "").trim().toLowerCase();
  return value === "short" || value === "none" ? value : "long";
}

/** The TTL the environment asks for, if it asks for one at all. */
export function cacheTtlMs(
  environ: Record<string, string | undefined> = process.env,
): number | undefined {
  return (
    parseCacheTtlMs(environ[CACHE_TTL_MS_ENV]) ??
    parseCacheTtlMs(environ[CACHE_TTL_ENV])
  );
}

/** The wire label for a selected TTL (`5m`, `30m`, `1h`, `12h`). */
export function cacheTtlLabel(ttlMs: number): string {
  if (ttlMs % HOUR === 0) {
    return `${ttlMs / HOUR}h`;
  }
  return `${Math.max(1, Math.round(ttlMs / MINUTE))}m`;
}

/** GPT-5.6 and later are the models that read explicit breakpoints. */
function supportsExplicitBreakpoints(modelName: string | undefined): boolean {
  const match = /gpt-(\d+)(?:\.(\d+))?/i.exec(modelName ?? "");
  if (!match) {
    return false;
  }
  const major = Number(match[1]);
  const minor = Number(match[2] ?? 0);
  return major > 5 || (major === 5 && minor >= 6);
}

interface ProviderCache {
  mode: CacheMode;
  ttlOptionsMs: number[];
  maxBreakpoints: number;
  minTokens: number;
  /**
   * The provider keeps its cache at least this long whatever was asked
   * (an implicit disk cache cannot be shortened), so the estimate never
   * drops below it.
   */
  floorTtlMs?: number;
}

function selectTtlMs(
  provider: ProviderCache,
  retention: CacheRetention | undefined,
  requestedTtlMs: number | undefined,
): { ttlMs: number; requestedTtlMs: number } {
  const options = provider.ttlOptionsMs;
  const shortest = options[0];
  const longest = options[options.length - 1];
  const clamp = (target: number) =>
    [...options].reverse().find((option) => option <= target) ?? shortest;
  let ttlMs: number;
  let requested: number;
  if (retention === "short") {
    ttlMs = shortest;
    requested = requestedTtlMs ?? shortest;
  } else if (requestedTtlMs !== undefined) {
    // Largest step not exceeding the request; below the shortest step
    // still gets the shortest, never nothing.
    ttlMs = clamp(requestedTtlMs);
    requested = requestedTtlMs;
  } else if (retention === "long") {
    ttlMs = longest;
    requested = longest;
  } else {
    ttlMs = clamp(DEFAULT_CACHE_TTL_MS);
    requested = DEFAULT_CACHE_TTL_MS;
  }
  return {
    ttlMs: Math.max(ttlMs, provider.floorTtlMs ?? 0),
    requestedTtlMs: requested,
  };
}

function nonePolicy(requestedTtlMs: number | undefined): CachePolicy {
  return {
    retention: "none",
    mode: "none",
    ttlMs: 0,
    requestedTtlMs: requestedTtlMs ?? DEFAULT_CACHE_TTL_MS,
    ttlOptionsMs: [],
    maxBreakpoints: 0,
    minTokens: 0,
    supportsLongRetention: false,
  };
}

export function resolveCachePolicy(
  provider?: string,
  modelName?: string,
  baseUrl?: string,
  options: CachePolicyOptions = {},
): CachePolicy {
  const envRetention = (process.env[CACHE_RETENTION_ENV] ?? "")
    .trim()
    .toLowerCase();
  const retention =
    options.retention ??
    (envRetention === "short" ||
    envRetention === "long" ||
    envRetention === "none"
      ? envRetention
      : undefined);
  const requestedTtlMs = options.ttlMs ?? cacheTtlMs();

  if (retention === "none") {
    return nonePolicy(requestedTtlMs);
  }

  const hint =
    `${provider ?? ""} ${modelName ?? ""} ${baseUrl ?? ""}`.toLowerCase();
  const providerName = (provider ?? "").trim().toLowerCase();

  // The provider name wins over a model name that mentions another
  // vendor's family: a Bedrock model id carries "claude" or "nova" but
  // bills and caches through Bedrock's own cache points.
  let cache: ProviderCache;
  if (providerName === "bedrock" || hint.includes("bedrock")) {
    cache = {
      mode: "explicit",
      ttlOptionsMs: [FIVE_MINUTES, HOUR],
      maxBreakpoints: 4,
      minTokens: 1024,
    };
  } else if (hint.includes("deepseek")) {
    // Before Anthropic: a DeepSeek Anthropic-compatible endpoint names
    // both, and its cache is the long-lived implicit one.
    cache = {
      mode: "implicit",
      ttlOptionsMs: [DEEPSEEK_TTL_MS],
      maxBreakpoints: 0,
      minTokens: 1024,
      floorTtlMs: DEEPSEEK_TTL_MS,
    };
  } else if (hint.includes("anthropic") || hint.includes("claude")) {
    cache = {
      mode: "explicit",
      ttlOptionsMs: [FIVE_MINUTES, HOUR],
      maxBreakpoints: 4,
      minTokens: 1024,
    };
  } else if (
    hint.includes("openai") ||
    hint.includes("gpt") ||
    hint.includes("codex")
  ) {
    const explicit = supportsExplicitBreakpoints(modelName);
    cache = {
      mode: explicit ? "explicit" : "implicit",
      ttlOptionsMs: [30 * MINUTE, 12 * HOUR],
      maxBreakpoints: explicit ? 4 : 0,
      minTokens: explicit ? 1024 : 2048,
    };
  } else if (hint.includes("moonshot") || hint.includes("kimi")) {
    cache = {
      mode: "implicit",
      ttlOptionsMs: [FIVE_MINUTES, HOUR],
      maxBreakpoints: 0,
      minTokens: 1024,
    };
  } else if (hint.includes("gemini") || hint.includes("vertex")) {
    // Implicit caching has no guaranteed TTL; the one-hour explicit
    // default is the estimate ceiling, not a promise.
    cache = {
      mode: "implicit",
      ttlOptionsMs: [FIVE_MINUTES, HOUR],
      maxBreakpoints: 0,
      minTokens: 2048,
    };
  } else if (hint.includes("dashscope") || hint.includes("qwen")) {
    cache = {
      mode: "explicit",
      ttlOptionsMs: [FIVE_MINUTES],
      maxBreakpoints: 4,
      minTokens: 1024,
    };
  } else if (
    hint.includes("zai") ||
    hint.includes("glm") ||
    hint.includes("bigmodel")
  ) {
    cache = {
      mode: "implicit",
      ttlOptionsMs: [FIVE_MINUTES],
      maxBreakpoints: 0,
      minTokens: 1024,
    };
  } else if (
    hint.includes("ollama") ||
    hint.includes("llama.cpp") ||
    hint.includes("llamafile") ||
    hint.includes("lmstudio") ||
    hint.includes("vllm") ||
    hint.includes("text-gen-webui")
  ) {
    return nonePolicy(requestedTtlMs);
  } else {
    // An unknown provider may still cache; keeping the prefix stable is
    // free, and the estimate follows the request (one hour by default)
    // rather than assuming the shortest window anyone sells.
    cache = {
      mode: "implicit",
      ttlOptionsMs: [FIVE_MINUTES, HOUR, 12 * HOUR, DEEPSEEK_TTL_MS],
      maxBreakpoints: 0,
      minTokens: 1024,
    };
  }

  const selected = selectTtlMs(cache, retention, requestedTtlMs);
  return {
    retention:
      selected.ttlMs > cache.ttlOptionsMs[0] || selected.ttlMs >= HOUR
        ? "long"
        : "short",
    mode: cache.mode,
    ttlMs: selected.ttlMs,
    requestedTtlMs: selected.requestedTtlMs,
    ttlOptionsMs: cache.ttlOptionsMs,
    maxBreakpoints: cache.maxBreakpoints,
    minTokens: cache.minTokens,
    supportsLongRetention:
      cache.ttlOptionsMs[cache.ttlOptionsMs.length - 1] > cache.ttlOptionsMs[0],
  };
}

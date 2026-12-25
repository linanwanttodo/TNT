import {
  classifyProviderError,
  isRetryableError,
  retryAfterMs,
} from "core/utils/exponentialBackoff.js";
import { describe, expect, it } from "vitest";

describe("classifyProviderError", () => {
  it("classifies rate limits by status and by message", () => {
    expect(classifyProviderError({ status: 429 })).toBe("rate_limit");
    expect(
      classifyProviderError({
        status: 400,
        message: "You exceeded your current quota, rate limit reached",
      }),
    ).toBe("rate_limit");
  });

  it("classifies transient server, network and timeout faults", () => {
    expect(classifyProviderError({ status: 500 })).toBe("transient");
    expect(classifyProviderError({ status: 502 })).toBe("transient");
    expect(classifyProviderError({ status: 503 })).toBe("transient");
    expect(classifyProviderError({ status: 504 })).toBe("transient");
    expect(classifyProviderError({ status: 529 })).toBe("transient");
    expect(classifyProviderError({ code: "ECONNRESET" })).toBe("transient");
    expect(classifyProviderError({ message: "socket hang up" })).toBe(
      "transient",
    );
  });

  it("classifies auth failures separately from client errors", () => {
    expect(classifyProviderError({ status: 401 })).toBe("auth");
    expect(classifyProviderError({ status: 403 })).toBe("auth");
    expect(classifyProviderError({ message: "Invalid API key provided" })).toBe(
      "auth",
    );
    expect(classifyProviderError({ status: 400 })).toBe("client");
  });

  it("classifies context overflow before the generic client bucket", () => {
    expect(
      classifyProviderError({
        status: 400,
        message: "prompt is too long: 210000 tokens > 200000 maximum",
      }),
    ).toBe("context_overflow");
  });

  it("classifies a real abort as aborted and not retryable", () => {
    const abort = Object.assign(new Error("Request aborted"), {
      name: "AbortError",
    });
    expect(classifyProviderError(abort)).toBe("aborted");
    expect(isRetryableError(abort)).toBe(false);
  });

  it("retries only rate limits and transient faults", () => {
    expect(isRetryableError({ status: 429 })).toBe(true);
    expect(isRetryableError({ status: 529 })).toBe(true);
    expect(isRetryableError({ status: 401 })).toBe(false);
    expect(isRetryableError({ status: 400 })).toBe(false);
    expect(isRetryableError({ message: "Invalid API key" })).toBe(false);
  });
});

describe("retryAfterMs rate limit headers", () => {
  const now = 1_700_000_000_000;

  it("reads retry-after in seconds and as a date", () => {
    expect(retryAfterMs({ headers: { "retry-after": "3" } }, now)).toBe(3000);
    expect(
      retryAfterMs(
        {
          headers: {
            "retry-after": "Wed, 21 Oct 2015 07:28:00 GMT",
          },
        },
        now,
      ),
    ).toBe(0);
  });

  it("reads x-ratelimit-reset epoch seconds relative to now", () => {
    const resetSeconds = now / 1000 + 12;
    expect(
      retryAfterMs(
        { headers: { "x-ratelimit-reset": String(resetSeconds) } },
        now,
      ),
    ).toBe(12_000);
  });

  it("reads x-ratelimit-reset-after as a duration", () => {
    expect(
      retryAfterMs({ headers: { "x-ratelimit-reset-after": "7" } }, now),
    ).toBe(7000);
  });

  it("prefers retry-after over the reset headers", () => {
    expect(
      retryAfterMs(
        {
          headers: {
            "retry-after": "2",
            "x-ratelimit-reset": String(now / 1000 + 30),
          },
        },
        now,
      ),
    ).toBe(2000);
  });

  it("caps long waits at five minutes and ignores garbage", () => {
    expect(retryAfterMs({ headers: { "retry-after": "86400" } }, now)).toBe(
      5 * 60 * 1000,
    );
    expect(
      retryAfterMs({ headers: { "x-ratelimit-reset": "soon" } }, now),
    ).toBeUndefined();
  });

  it("retries 408 and 425 timeouts instead of treating them as client errors", () => {
    expect(
      classifyProviderError({ status: 408, message: "Request timed out" }),
    ).toBe("transient");
    expect(classifyProviderError({ status: 425, message: "Too early" })).toBe(
      "transient",
    );
    expect(classifyProviderError({ status: 400, message: "bad request" })).toBe(
      "client",
    );
  });
});

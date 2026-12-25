import { BaseLlmApi, isResponsesModel } from "@tnt/openai-adapters";
import { logger } from "../util/log.js";
import type { ChatCompletionCreateParamsStreaming } from "openai/resources";

import { isAbortError } from "../util/isAbortError.js";

import { error, warn } from "./console.js";
import { isContextLengthError } from "./contextLength.js";
import { formatError } from "./formatError.js";

export interface ExponentialBackoffOptions {
  /** Maximum number of retry attempts */
  maxRetries?: number;
  /** Initial delay in milliseconds */
  initialDelay?: number;
  /** Maximum delay in milliseconds */
  maxDelay?: number;
  /** Multiplier for exponential backoff */
  backoffMultiplier?: number;
  /** Jitter factor to add randomness */
  jitter?: boolean;
  /** Number of retries to hide from logging */
  hiddenRetries?: number;
  /**
   * How long one attempt may go without a chunk before it is cut. `0` removes
   * the bound.
   */
  idleMs?: number;
  /**
   * Told what happened to the transport: an attempt refused, a wait scheduled,
   * a stream gone silent, the budget spent. This layer knows nothing about
   * conversations, so it reports and lets the caller file the fact - which is
   * also why the developer panel can show retries without this file importing
   * the cache or the session.
   */
  onTransportEvent?: (event: TransportEvent) => void;
}

/**
 * One thing that happened to a request's transport, as the retry loop saw it.
 * `stalled` carries the silence that ended the attempt; `retry` carries the
 * wait before the next one; `failed` is the budget running out.
 */
export interface TransportEvent {
  kind: "retry" | "stalled" | "failed";
  /** 1-based, of `maxAttempts`. */
  attempt: number;
  maxAttempts: number;
  delayMs?: number;
  idleMs?: number;
  statusCode?: number;
  retryable?: boolean;
  /** The fault class the retry policy acted on. */
  errorClass?: ProviderErrorClass;
  reason?: string;
  message?: string;
}

/**
 * The silence that ends one attempt.
 *
 * A provider that accepts a request and then stops sending throws nothing: the
 * wait for the next chunk simply never returns, so the round is neither retried
 * nor reported and every later message queues behind a stream that will never
 * finish. Two minutes of total silence is already a lost turn from the
 * operator's side, and it sits above the first-token latency of the gateways
 * this CLI is used against, so the bound cuts the dead request rather than a
 * slow one. `0` means no bound, for a gateway that holds a stream open while it
 * waits on something behind it.
 */
export const DEFAULT_STREAM_IDLE_MS = 120_000;

export function streamIdleTimeoutMs(
  env: NodeJS.ProcessEnv = process.env,
): number {
  const raw = env.TNT_STREAM_IDLE_TIMEOUT_MS?.trim();
  if (!raw) {
    return DEFAULT_STREAM_IDLE_MS;
  }
  const parsed = Number(raw);
  return Number.isFinite(parsed) && parsed >= 0
    ? Math.trunc(parsed)
    : DEFAULT_STREAM_IDLE_MS;
}

/**
 * The numeric knobs, all of which have a default. `onTransportEvent` is
 * deliberately outside this type: a reporter has no default, and folding it in
 * would make every defaulted read look like it might call something.
 */
type ResolvedOptions = Required<
  Omit<ExponentialBackoffOptions, "onTransportEvent">
>;

const DEFAULT_OPTIONS: ResolvedOptions = {
  maxRetries: 10,
  initialDelay: 1000,
  maxDelay: 30000,
  backoffMultiplier: 1.6,
  jitter: true,
  hiddenRetries: 2,
  idleMs: DEFAULT_STREAM_IDLE_MS,
};

/**
 * The environment is read per call, not once at import: a process that starts
 * with no opinion about the bound should still honour one set later, and a
 * caller that passes `idleMs` outranks both.
 */
function resolveOptions(options: ExponentialBackoffOptions): ResolvedOptions {
  const { onTransportEvent: _reporter, ...knobs } = options;
  return { ...DEFAULT_OPTIONS, idleMs: streamIdleTimeoutMs(), ...knobs };
}

/**
 * Worded for the pattern the round loop already treats as a transport fault
 * worth another attempt, and coded for this file's own retry classifier - a new
 * fault has to be visible to both budgets or it ends the turn silently.
 */
function streamStallError(idleMs: number): Error {
  return Object.assign(
    new Error(`Provider stream stalled: no chunk within ${idleMs}ms`),
    { name: "StreamStalled", code: "ETIMEDOUT", idleMs },
  );
}

function nextChunkWithin<T>(
  next: Promise<T>,
  idleMs: number,
  onStall: () => void,
  signal?: AbortSignal,
): Promise<T> {
  return new Promise<T>((resolve, reject) => {
    let timer: ReturnType<typeof setTimeout> | undefined;
    const clearTimer = () => {
      if (timer !== undefined) {
        clearTimeout(timer);
        timer = undefined;
      }
    };
    // A user stop must settle a parked chunk wait at once; otherwise a hung
    // stream ignores the stop until the idle bound expires.
    const onAbort = () => {
      clearTimer();
      signal?.removeEventListener?.("abort", onAbort);
      reject(new Error("Request aborted"));
    };
    if (idleMs > 0) {
      timer = setTimeout(() => {
        timer = undefined;
        signal?.removeEventListener?.("abort", onAbort);
        onStall();
        reject(streamStallError(idleMs));
      }, idleMs);
    }
    if (signal?.aborted) {
      onAbort();
      return;
    }
    signal?.addEventListener?.("abort", onAbort, { once: true });
    next.then(
      (value) => {
        clearTimer();
        signal?.removeEventListener?.("abort", onAbort);
        resolve(value);
      },
      (error) => {
        clearTimer();
        signal?.removeEventListener?.("abort", onAbort);
        reject(error);
      },
    );
  });
}

/**
 * Hands on the chunks of one attempt, refusing to wait longer than `idleMs`
 * between two of them. On the expiry the attempt's own signal is aborted, which
 * is what releases the request; the generator is then closed without awaiting
 * it, because a generator parked on the promise that never settles would hold
 * the retry open as well.
 */
async function* chunksWithinIdleBound<T>(
  generator: AsyncGenerator<T>,
  idleMs: number,
  onStall: () => void,
  signal?: AbortSignal,
): AsyncGenerator<T> {
  if (idleMs <= 0 && !signal) {
    yield* generator;
    return;
  }

  const iterator = generator[Symbol.asyncIterator]();
  try {
    while (true) {
      const result = await nextChunkWithin(
        iterator.next(),
        idleMs,
        onStall,
        signal,
      );
      if (result.done) {
        return;
      }
      yield result.value;
    }
  } finally {
    void iterator.return?.(undefined).catch(() => {});
  }
}

/**
 * What kind of provider fault an error represents.
 *
 * The retry loop and the user-facing notices both need more than a boolean:
 * a rate limit is worth another request after the server's own reset time, a
 * transient fault is worth an exponential wait, and the rest are answers to
 * stop retrying and tell the user which part of their setup to change. Naming
 * the class is what lets one budget be spent on the right kind of fault.
 */
export type ProviderErrorClass =
  | "aborted"
  | "auth"
  | "context_overflow"
  | "rate_limit"
  | "transient"
  | "client"
  | "unknown";

/**
 * Checks if the error is a network-related error
 */
function isNetworkError(error: any): boolean {
  const networkCodes = [
    "ECONNRESET",
    "ENOTFOUND",
    "ETIMEDOUT",
    "EPIPE",
    "ECONNREFUSED",
  ];
  return networkCodes.includes(error.code);
}

/**
 * Checks if the HTTP status code is retryable
 */
function isRetryableHttpStatus(status: number): boolean {
  // 429 (Too Many Requests), 502 (Bad Gateway), 503 (Service Unavailable), 504 (Gateway Timeout)
  return status === 429 || status === 502 || status === 503 || status === 504;
}

/**
 * Whether a status code means the provider is temporarily unable to serve the
 * request. 529 (Anthropic "overloaded") belongs here with the other 5xx.
 */
function isTransientHttpStatus(status: number): boolean {
  // 408 (Request Timeout) and 425 (Too Early) are the two 4xx codes that say
  // "try again", so they belong with the retryable set, not the client errors.
  return (
    status === 408 ||
    status === 425 ||
    isRetryableHttpStatus(status) ||
    (status >= 500 && status < 600)
  );
}

/**
 * Checks if the error type indicates a server issue
 */
function isServerError(error: any): boolean {
  return error.type === "server_error" || error.type === "rate_limit_exceeded";
}

/**
 * Checks if the error message indicates a connection issue
 */
function isConnectionError(errorMessage: string): boolean {
  const connectionErrorPatterns = [
    "premature close",
    "premature end",
    "connection reset",
    "socket hang up",
    "aborted",
    "overloaded",
    "stream stall",
    "temporarily unavailable",
    "timed out",
    "timeout",
    "bad gateway",
    "service unavailable",
    "internal server error",
  ];

  return connectionErrorPatterns.some((pattern) =>
    errorMessage.includes(pattern),
  );
}

const RATE_LIMIT_MESSAGE_PATTERNS: readonly RegExp[] = [
  /\brate[\s_-]?limit/i,
  /too many requests/i,
  /\bquota\b/i,
  /requests per minute/i,
  /tokens per minute/i,
];

const AUTH_MESSAGE_PATTERNS: readonly RegExp[] = [
  /invalid api key/i,
  /incorrect api key/i,
  /authentication/,
  /unauthorized/,
  /forbidden/,
];

/**
 * Name the provider fault behind an error. Status comes before message
 * because a 429 carrying "rate limit" and a 429 carrying "invalid request"
 * both mean the same thing: wait and retry. Context overflow is checked
 * first because several providers phrase it with status 400 and words that
 * would otherwise read as a client error.
 */
export function classifyProviderError(error: any): ProviderErrorClass {
  if (!error) {
    return "unknown";
  }
  if (isAbortError(error)) {
    return "aborted";
  }
  if (isContextLengthError(error)) {
    return "context_overflow";
  }

  const status =
    typeof error.status === "number"
      ? error.status
      : typeof error.statusCode === "number"
        ? error.statusCode
        : undefined;

  if (status === 429) {
    return "rate_limit";
  }
  if (status === 401 || status === 403) {
    return "auth";
  }
  if (status !== undefined && isTransientHttpStatus(status)) {
    return "transient";
  }

  if (isServerError(error)) {
    return error.type === "rate_limit_exceeded" ? "rate_limit" : "transient";
  }

  const message = typeof error.message === "string" ? error.message : "";
  if (message) {
    // Some vendors report quota and throughput limits as a 400. The words
    // identify the fault more accurately than the status does.
    if (RATE_LIMIT_MESSAGE_PATTERNS.some((pattern) => pattern.test(message))) {
      return "rate_limit";
    }
  }

  if (status !== undefined && status >= 400 && status < 500) {
    return "client";
  }

  if (message) {
    if (isNetworkError(error) || isConnectionError(message.toLowerCase())) {
      return "transient";
    }
    if (AUTH_MESSAGE_PATTERNS.some((pattern) => pattern.test(message))) {
      return "auth";
    }
  } else if (isNetworkError(error)) {
    return "transient";
  }

  return "unknown";
}

/**
 * Determines if an error is retryable: only rate limits and transient
 * provider-side faults are. Auth, context overflow and other client errors
 * repeat identically on a second request, so retrying them spends tokens on
 * a refusal the caller has to fix.
 */
export function isRetryableError(error: any): boolean {
  const kind = classifyProviderError(error);
  return kind === "rate_limit" || kind === "transient";
}

/**
 * The delay maths needs these four numbers and nothing else, so it does not
 * take the whole option bag: a caller deciding how long a silent stream may be
 * has no bearing on how long to wait before an attempt.
 */
export type RetryDelayOptions = Pick<
  Required<ExponentialBackoffOptions>,
  "initialDelay" | "maxDelay" | "backoffMultiplier" | "jitter"
>;

/**
 * Calculates the delay for the next retry attempt
 */
export function calculateDelay(
  attempt: number,
  options: RetryDelayOptions,
): number {
  const baseDelay =
    options.initialDelay * Math.pow(options.backoffMultiplier, attempt);
  const cappedDelay = Math.min(baseDelay, options.maxDelay);

  if (options.jitter) {
    // Add jitter: randomize between 50% and 100% of the calculated delay
    return Math.floor(cappedDelay * (0.5 + Math.random() * 0.5));
  }

  return cappedDelay;
}

/**
 * The wait a provider asked for, read from a Retry-After header. Retrying sooner
 * than the server said spends an attempt on the same refusal, and a 429 usually
 * means the window is still full; retrying much later than asked holds the turn
 * for nothing. A value that is neither seconds nor a date is ignored rather than
 * guessed at, and a wait beyond the cap is capped instead of obeyed.
 */
export const MAX_RETRY_AFTER_MS = 5 * 60 * 1000;

/** Read one response header from either a Headers object or a plain record. */
function headerValue(error: any, name: string): string | undefined {
  const headers = error?.headers;
  if (!headers) return undefined;
  if (typeof headers.get === "function") {
    const value = headers.get(name);
    return typeof value === "string" ? value : undefined;
  }
  for (const key of Object.keys(headers)) {
    if (key.toLowerCase() === name) {
      const value = headers[key];
      return typeof value === "string" ? value : undefined;
    }
  }
  return undefined;
}

function parseRetryAfter(value: string, now: number): number | undefined {
  const trimmed = value.trim();
  if (/^\d+$/.test(trimmed)) {
    return Number(trimmed) * 1000;
  }
  if (/[A-Za-z]/.test(trimmed)) {
    // A date always spells something - a month, a weekday, GMT. Requiring a
    // letter is what keeps "1.5" from being read as a date by a lenient parser.
    const when = Date.parse(trimmed);
    if (!Number.isNaN(when)) {
      return Math.max(0, when - now);
    }
  }
  return undefined;
}

/**
 * A rate-limit reset header names either an epoch second, a Unix timestamp in
 * milliseconds, or (for `*-reset-after` headers) a number of seconds from now.
 */
function parseResetHeader(value: string, now: number): number | undefined {
  const trimmed = value.trim();
  if (!/^\d+(?:\.\d+)?$/.test(trimmed)) {
    return undefined;
  }
  const numeric = Number(trimmed);
  if (numeric >= 1e11) {
    return Math.max(0, numeric - now);
  }
  if (numeric >= 1e8) {
    return Math.max(0, numeric * 1000 - now);
  }
  return Math.max(0, numeric * 1000);
}

export function retryAfterMs(
  error: any,
  now: number = Date.now(),
): number | undefined {
  const retryAfter = headerValue(error, "retry-after");
  let milliseconds =
    retryAfter === undefined ? undefined : parseRetryAfter(retryAfter, now);

  if (milliseconds === undefined) {
    const resetAfter = headerValue(error, "x-ratelimit-reset-after");
    if (resetAfter !== undefined) {
      milliseconds = parseResetHeader(resetAfter, now);
    }
  }
  if (milliseconds === undefined) {
    const reset =
      headerValue(error, "x-ratelimit-reset") ??
      headerValue(error, "ratelimit-reset");
    if (reset !== undefined) {
      milliseconds = parseResetHeader(reset, now);
    }
  }

  if (milliseconds === undefined) {
    return undefined;
  }

  return Math.min(milliseconds, MAX_RETRY_AFTER_MS);
}

/**
 * Files one transport fact with the caller's reporter. A reporter that throws
 * must not turn a retry into a failure of the request itself, so its faults are
 * swallowed here rather than propagating into the retry loop.
 */
function reportTransport(
  options: ExponentialBackoffOptions,
  event: Omit<TransportEvent, "maxAttempts">,
  maxAttempts: number,
): void {
  if (!options.onTransportEvent) return;
  try {
    options.onTransportEvent({ ...event, maxAttempts });
  } catch (reportError: any) {
    logger.debug("Transport reporter threw", {
      message: reportError?.message ?? String(reportError),
    });
  }
}

/**
 * Wrapper around llmApi.chatCompletionStream with exponential backoff retry logic
 */
export async function chatCompletionStreamWithBackoff(
  llmApi: BaseLlmApi,
  params: ChatCompletionCreateParamsStreaming,
  abortSignal: AbortSignal,
  options: ExponentialBackoffOptions = {},
): Promise<AsyncGenerator<any>> {
  const opts = resolveOptions(options);
  const maxAttempts = opts.maxRetries + 1;
  let lastError: any;

  for (let attempt = 0; attempt <= opts.maxRetries; attempt++) {
    try {
      // Check if we should abort before making the request
      if (abortSignal.aborted) {
        throw new Error("Request aborted");
      }

      const useResponses =
        typeof llmApi.responsesStream === "function" &&
        isResponsesModel(params.model);

      if (useResponses) {
        return llmApi.responsesStream!(params, abortSignal);
      }

      return llmApi.chatCompletionStream(params, abortSignal);
    } catch (err: any) {
      lastError = err;

      // Don't retry if the request was aborted
      if (abortSignal.aborted) {
        throw err;
      }

      // Don't retry on the last attempt
      if (attempt === opts.maxRetries) {
        break;
      }

      // Only retry if the error is retryable
      if (!isRetryableError(err)) {
        // Log full error details for non-retryable errors
        logger.error("Non-retryable LLM API error", err, {
          status: err.status,
          statusText: err.statusText,
          message: err.message,
          error: err.error,
          model: params.model,
        });
        throw err;
      }

      // A provider that said how long to wait is answered on its own terms: the
      // computed delay is the floor, not the answer.
      const requested = retryAfterMs(err);
      const delay = Math.max(calculateDelay(attempt, opts), requested ?? 0);

      reportTransport(
        options,
        {
          kind: "retry",
          attempt: attempt + 1,
          delayMs: delay,
          statusCode: err.status,
          retryable: true,
          errorClass: classifyProviderError(err),
          reason: err.code ?? err.type,
          message: err.message,
        },
        maxAttempts,
      );

      // Only log retry attempts after the first hiddenRetries attempts
      if (attempt >= opts.hiddenRetries) {
        warn(
          `Retrying LLM API call (attempt ${attempt + 1 - opts.hiddenRetries}/${
            opts.maxRetries + 1 - opts.hiddenRetries
          }) after ${delay}ms delay${
            requested === undefined ? "" : " (the provider's Retry-After)"
          }. Error: ${err.message}`,
        );
      }

      // Wait before retrying
      await new Promise<void>((resolve) => {
        const timer = setTimeout(resolve, delay);
        abortSignal.addEventListener?.(
          "abort",
          () => {
            clearTimeout(timer);
            resolve();
          },
          { once: true },
        );
      });
      if (abortSignal.aborted) {
        throw new Error("Request aborted");
      }
    }
  }

  // If we get here, all retries failed
  reportTransport(
    options,
    {
      kind: "failed",
      attempt: maxAttempts,
      retryable: false,
      statusCode: lastError?.status,
      errorClass: classifyProviderError(lastError),
      reason: lastError?.code ?? lastError?.type,
      message: lastError?.message,
    },
    maxAttempts,
  );
  error(
    `LLM API call failed after ${opts.maxRetries + 1} attempts. Last error: ${
      lastError.message
    }`,
  );
  throw lastError;
}

/**
 * Wraps an async generator with exponential backoff retry logic.
 * If the generator throws an error during iteration, it will retry the entire generator.
 */
export async function* withExponentialBackoff<T>(
  generatorFactory: (
    retryAbortSignal: AbortSignal,
  ) => Promise<AsyncGenerator<T>>,
  abortSignal: AbortSignal,
  options: ExponentialBackoffOptions = {},
): AsyncGenerator<T> {
  const opts = resolveOptions(options);
  const maxAttempts = opts.maxRetries + 1;
  let lastError: any;

  for (let attempt = 0; attempt <= opts.maxRetries; attempt++) {
    let yieldedChunk = false;
    // The silence that ended this attempt, so the retry that follows is filed
    // as a stall rather than as an opaque failure.
    let stalledAfterMs: number | undefined;

    // Create a new AbortController for this retry attempt
    // This prevents accumulating listeners on the original signal
    const retryAbortController = new AbortController();

    // Forward abort from the original signal to the retry signal
    const abortListener = () => {
      retryAbortController.abort();
    };

    if (abortSignal.aborted) {
      retryAbortController.abort();
    } else if (typeof abortSignal.addEventListener === "function") {
      abortSignal.addEventListener("abort", abortListener);
    }

    try {
      // Check if we should abort before creating the generator
      if (abortSignal.aborted) {
        throw new Error("Request aborted");
      }

      const generator = await generatorFactory(retryAbortController.signal);

      // Iterate through the generator and yield each value, refusing to wait
      // forever for the next one.
      const bounded = chunksWithinIdleBound(
        generator,
        opts.idleMs,
        () => {
          stalledAfterMs = opts.idleMs;
          retryAbortController.abort();
        },
        abortSignal,
      );
      for await (const chunk of bounded) {
        // Check abort signal during iteration
        if (abortSignal.aborted) {
          throw new Error("Request aborted");
        }

        yieldedChunk = true;
        yield chunk;
      }

      // Clean up the abort listener since we succeeded
      if (typeof abortSignal.removeEventListener === "function") {
        abortSignal.removeEventListener("abort", abortListener);
      }

      // If we successfully completed the generator, we're done
      return;
    } catch (err: any) {
      lastError = err;

      // Clean up the abort listener
      if (typeof abortSignal.removeEventListener === "function") {
        abortSignal.removeEventListener("abort", abortListener);
      }

      // Don't retry if the request was aborted or if this attempt already
      // exposed chunks to its consumer. Restarting after a partial response
      // would replay text and merge duplicate tool-call deltas downstream.
      if (abortSignal.aborted || yieldedChunk) {
        throw err;
      }

      // Don't retry on the last attempt
      if (attempt === opts.maxRetries) {
        break;
      }

      // Only retry if the error is retryable
      if (!isRetryableError(err)) {
        throw err;
      }

      const delay = calculateDelay(attempt, opts);
      logger.debug("Retry attempt", { attempt, delay, error: err.message });

      if (stalledAfterMs !== undefined) {
        reportTransport(
          options,
          {
            kind: "stalled",
            attempt: attempt + 1,
            idleMs: stalledAfterMs,
            reason: err.code ?? err.name,
            message: err.message,
          },
          maxAttempts,
        );
      }

      reportTransport(
        options,
        {
          kind: "retry",
          attempt: attempt + 1,
          delayMs: delay,
          statusCode: err.status,
          retryable: true,
          errorClass: classifyProviderError(err),
          reason: err.code ?? err.type,
          message: err.message,
        },
        maxAttempts,
      );

      // Only log retry attempts after the first opts.hiddenRetries attempts
      if (attempt >= opts.hiddenRetries) {
        warn(
          `Retrying request (${attempt + 1 - opts.hiddenRetries}/${
            opts.maxRetries + 1 - opts.hiddenRetries
          }). Error: ${formatError(err)}`,
        );
      }

      // Wait before retrying
      logger.debug("Waiting before retry", { delayMs: delay });
      await new Promise<void>((resolve) => {
        const timer = setTimeout(resolve, delay);
        abortSignal.addEventListener?.(
          "abort",
          () => {
            clearTimeout(timer);
            resolve();
          },
          { once: true },
        );
      });
      if (abortSignal.aborted) {
        throw new Error("Request aborted");
      }
    }
  }

  // If we get here, all retries failed
  reportTransport(
    options,
    {
      kind: "failed",
      attempt: maxAttempts,
      retryable: false,
      statusCode: lastError?.status,
      errorClass: classifyProviderError(lastError),
      reason: lastError?.code ?? lastError?.type,
      message: lastError?.message,
    },
    maxAttempts,
  );
  error(
    `Failed after ${opts.maxRetries + 1} attempts. Last error: ${
      lastError.message
    }`,
  );
  throw lastError;
}

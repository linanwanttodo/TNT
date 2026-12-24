/**
 * The debug-ring record shapes as plain TypeScript. These used to be zod
 * schemas in the vendored ZCode protocol tree (`session-debug.ts`); that tree
 * is gone, and the CLI only needs the inferred shape to record and read its
 * own request rings, so the shape is declared here instead.
 */

export interface DebugUsage {
  inputTokens?: number;
  outputTokens?: number;
  totalTokens?: number;
  reasoningTokens?: number;
  cachedInputTokens?: number;
  cachedWriteInputTokens?: number;
}

export interface SessionDebugRound {
  eventKey: string;
  requestId: string;
  requestIndex: number;
  recordedAt: number;
  usage: DebugUsage;
  hitRate: number | null;
  generationDurationMs: number | null;
  tokensPerSecond: number | null;
  /** Which agent's dispatch this round belonged to; absent for the main surface. */
  agentType?: string;
  /** A compaction request carries its own prefix, so it is not a turn round. */
  isCompacting?: boolean;
  sections?: unknown;
}

export type SessionDebugNetworkStatusType =
  | "model_request_started"
  | "model_request_completed"
  | "model_request_failed"
  | "model_retry_scheduled"
  | "model_stream_stalled";

export interface SessionDebugNetworkEntry {
  eventKey: string;
  traceId: string;
  recordedAt: number;
  statusType: SessionDebugNetworkStatusType;
  requestId?: string;
  providerId?: string;
  modelId?: string;
  providerKind?: string;
  transport?: string;
  baseURL?: string;
  querySource?: string;
  queryId?: string;
  timestamp?: string;
  attempt?: number;
  maxAttempts?: number;
  nextAttempt?: number;
  retryable?: boolean;
  statusCode?: number;
  durationMs?: number;
  delayMs?: number;
  idleMs?: number;
  timeoutMs?: number;
  errorClass?: string;
  reason?: string;
  message?: string;
  requestHeaders: Record<string, string>;
  responseHeaders: Record<string, string>;
  requestHeaderCount: number;
  responseHeaderCount: number;
}

/** 输出 token 与首输出到请求结束的同源时间；未知值不能用请求总耗时替代。 */
export function calculateOutputTps(
  outputTokens: number | undefined,
  generationDurationMs: number | null,
): number | null {
  if (
    outputTokens === undefined ||
    !Number.isFinite(outputTokens) ||
    outputTokens < 0 ||
    generationDurationMs === null ||
    !Number.isFinite(generationDurationMs) ||
    generationDurationMs <= 0
  )
    return null;
  const tps = (outputTokens * 1000) / generationDurationMs;
  return Number.isFinite(tps) ? tps : null;
}

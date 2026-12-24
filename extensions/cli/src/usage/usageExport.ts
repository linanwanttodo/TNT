import type {
  UsageByModel,
  UsageBySession,
  UsageDaily,
  UsageSummary,
  UsageTotals,
} from "core/usage/usageSummary.js";

/**
 * The machine-readable contract of `tnt usage --json`. Third-party clients
 * (ACP apps, dashboards) read this schema; bump `schemaVersion` when a field
 * is removed or its meaning changes.
 */
export interface UsageExportBucket {
  requests: number;
  inputTokens: number;
  outputTokens: number;
  cacheReadTokens: number;
  cacheWriteTokens: number;
  totalTokens: number;
  costUsd: number;
  unpricedRequests: number;
  estimatedRequests: number;
}

export interface UsageExportDay extends UsageExportBucket {
  date: string;
}

export interface UsageExportModel extends UsageExportBucket {
  model: string;
}

export interface UsageExportSession extends UsageExportBucket {
  sessionId: string;
  firstUsedAt: string;
  lastUsedAt: string;
  models: UsageExportModel[];
}

export interface UsageExport {
  schemaVersion: 1;
  generatedAt: string;
  currency: string;
  windowDays: number;
  days: UsageExportDay[];
  totals: UsageExportBucket;
  sessions: UsageExportSession[];
  models: UsageExportModel[];
}

function bucketOf(totals: UsageTotals): UsageExportBucket {
  return {
    requests: totals.requests,
    inputTokens: totals.inputTokens,
    outputTokens: totals.outputTokens,
    cacheReadTokens: totals.cacheReadTokens,
    cacheWriteTokens: totals.cacheWriteTokens,
    totalTokens: totals.totalTokens,
    costUsd: totals.cost,
    unpricedRequests: totals.unpricedRequests,
    estimatedRequests: totals.estimatedRequests,
  };
}

function modelOf(model: UsageByModel): UsageExportModel {
  return { model: model.model, ...bucketOf(model) };
}

function dayOf(point: UsageDaily): UsageExportDay {
  return { date: point.day, ...bucketOf(point) };
}

function sessionOf(session: UsageBySession): UsageExportSession {
  return {
    sessionId: session.sessionId,
    firstUsedAt: new Date(session.firstUsedAt).toISOString(),
    lastUsedAt: new Date(session.lastUsedAt).toISOString(),
    ...bucketOf(session),
    models: session.models.map(modelOf),
  };
}

export function buildUsageExport(summary: UsageSummary): UsageExport {
  return {
    schemaVersion: 1,
    generatedAt: new Date(summary.generatedAt).toISOString(),
    currency: summary.currency,
    windowDays: summary.daily.length,
    days: summary.daily.map(dayOf),
    totals: bucketOf(summary.totals),
    sessions: summary.sessions.map(sessionOf),
    models: summary.models.map(modelOf),
  };
}

import os from "os";

import type {
  BufferConfig,
  LogRecordExporter,
  LogRecordProcessor,
  LoggerProvider,
} from "@opentelemetry/sdk-logs";
import type { MeterProvider } from "@opentelemetry/sdk-metrics";
import { logger } from "../util/log.js";

import { getVersion } from "../startup/version.js";

import { parseOtelHeaders } from "./headerUtils.js";

export interface MeterProviderSetup {
  meterProvider: MeterProvider;
  /** The exporter kinds the environment asked for, for the init log line. */
  exporters: string[];
}

export interface LoggerProviderSetup {
  loggerProvider: LoggerProvider;
  /** The exporter kinds the environment asked for, for the init log line. */
  exporters: string[];
}

export interface LogPipelineOptions {
  env?: NodeJS.ProcessEnv;
  /** Batch policy override; the environment supplies the defaults. */
  batch?: BufferConfig;
}

/**
 * Build the metrics pipeline: the resource attributes, the exporter readers the
 * environment names, and the provider over them.
 *
 * The SDK and the OTLP exporter are several hundred kilobytes that only matter
 * when an endpoint is configured, so every one of them is imported here at call
 * time - the shipped CLI's eager startup closure has a byte ceiling the guard
 * tests enforce, and a top-level import of the exporter blows through it.
 */
export async function createMeterProvider(
  serviceName: string,
): Promise<MeterProviderSetup> {
  const [
    { OTLPMetricExporter },
    { resourceFromAttributes },
    sdkMetrics,
    semanticConventions,
  ] = await Promise.all([
    import("@opentelemetry/exporter-metrics-otlp-http"),
    import("@opentelemetry/resources"),
    import("@opentelemetry/sdk-metrics"),
    import("@opentelemetry/semantic-conventions"),
  ]);
  const {
    ConsoleMetricExporter,
    MeterProvider,
    PeriodicExportingMetricReader,
  } = sdkMetrics;
  const {
    SEMRESATTRS_SERVICE_NAME,
    SEMRESATTRS_SERVICE_VERSION,
    SEMRESATTRS_HOST_NAME,
    SEMRESATTRS_DEPLOYMENT_ENVIRONMENT,
    SEMRESATTRS_OS_TYPE,
  } = semanticConventions;

  const resource = resourceFromAttributes({
    [SEMRESATTRS_SERVICE_NAME]: serviceName,
    [SEMRESATTRS_SERVICE_VERSION]: getVersion(),
    [SEMRESATTRS_HOST_NAME]: os.hostname(),
    [SEMRESATTRS_DEPLOYMENT_ENVIRONMENT]: process.env.NODE_ENV || "development",
    [SEMRESATTRS_OS_TYPE]: os.type(),
  });

  const readers: any[] = [];
  const metricsConfigured = !!(
    process.env.OTEL_EXPORTER_OTLP_ENDPOINT ||
    process.env.OTEL_EXPORTER_OTLP_METRICS_ENDPOINT ||
    process.env.OTEL_METRICS_EXPORTER
  );
  const exporters = metricsConfigured
    ? (process.env.OTEL_METRICS_EXPORTER || "console").split(",")
    : [];
  const exportIntervalMillis = parseInt(
    process.env.OTEL_METRIC_EXPORT_INTERVAL || "20000",
  );

  for (const exporterType of exporters) {
    switch (exporterType.trim()) {
      case "otlp":
        readers.push(
          new PeriodicExportingMetricReader({
            exporter: new OTLPMetricExporter({
              url: otlpMetricsUrl(),
              headers: parseOtelHeaders(
                process.env.OTEL_EXPORTER_OTLP_HEADERS || "",
              ),
            }) as never,
            exportIntervalMillis,
          }),
        );
        break;
      case "console":
        readers.push(
          new PeriodicExportingMetricReader({
            exporter: new ConsoleMetricExporter(),
            exportIntervalMillis,
          }),
        );
        break;
    }
  }

  return {
    meterProvider: new MeterProvider({ resource, readers }),
    exporters,
  };
}

/** The metrics endpoint, from the metrics-specific or the base OTLP variable. */
function otlpMetricsUrl(): string {
  const metricsEndpoint = process.env.OTEL_EXPORTER_OTLP_METRICS_ENDPOINT;
  if (metricsEndpoint && metricsEndpoint.trim().length > 0) {
    return metricsEndpoint;
  }
  const base = process.env.OTEL_EXPORTER_OTLP_ENDPOINT;
  if (base && base.trim().length > 0) {
    const normalized = base.replace(/\/$/, "");
    return `${normalized}/v1/metrics`;
  }
  return "http://localhost:4318/v1/metrics";
}

const DEFAULT_LOG_BATCH = {
  maxQueueSize: 2048,
  maxExportBatchSize: 512,
  scheduledDelayMillis: 5000,
  exportTimeoutMillis: 30000,
};

function positiveInt(value: string | undefined, fallback: number): number {
  const parsed = Number.parseInt(value ?? "", 10);
  return Number.isFinite(parsed) && parsed > 0 ? parsed : fallback;
}

/**
 * The batch policy for OTLP log export. `OTEL_BLRP_*` names the standard
 * variables the SDK itself reads; reading them here lets a bad value fall back
 * instead of producing `NaN` timers, and lets tests set a short delay. A batch
 * larger than the queue is clamped, matching what the SDK would do.
 */
export function parseLogBatchConfig(
  env: NodeJS.ProcessEnv = process.env,
): Required<BufferConfig> {
  const maxQueueSize = positiveInt(
    env.OTEL_BLRP_MAX_QUEUE_SIZE,
    DEFAULT_LOG_BATCH.maxQueueSize,
  );
  const maxExportBatchSize = positiveInt(
    env.OTEL_BLRP_MAX_EXPORT_BATCH_SIZE,
    DEFAULT_LOG_BATCH.maxExportBatchSize,
  );
  return {
    maxQueueSize,
    maxExportBatchSize: Math.min(maxExportBatchSize, maxQueueSize),
    scheduledDelayMillis: positiveInt(
      env.OTEL_BLRP_SCHEDULE_DELAY,
      DEFAULT_LOG_BATCH.scheduledDelayMillis,
    ),
    exportTimeoutMillis: positiveInt(
      env.OTEL_BLRP_EXPORT_TIMEOUT,
      DEFAULT_LOG_BATCH.exportTimeoutMillis,
    ),
  };
}

/**
 * The share of log events to export, from `OTEL_LOGS_SAMPLE_RATIO` (0 to 1).
 * The default is 1, which keeps every event; a malformed or out-of-range value
 * keeps the default rather than silently dropping events.
 */
export function parseLogSampleRatio(
  env: NodeJS.ProcessEnv = process.env,
): number {
  const raw = (env.OTEL_LOGS_SAMPLE_RATIO ?? "").trim();
  if (raw === "") return 1;
  const parsed = Number(raw);
  return Number.isFinite(parsed) && parsed >= 0 && parsed <= 1 ? parsed : 1;
}

/** The exporter kinds `OTEL_LOGS_EXPORTER` asks for; unknown names are ignored. */
export function logExporterKinds(
  env: NodeJS.ProcessEnv = process.env,
): string[] {
  const requested = (env.OTEL_LOGS_EXPORTER || "otlp")
    .split(",")
    .map((kind) => kind.trim())
    .filter((kind) => kind === "otlp" || kind === "console");
  return [...new Set(requested)];
}

/**
 * The logs endpoint, from the logs-specific or the base OTLP variable. Unlike
 * metrics there is no localhost fallback: no configured endpoint means no log
 * exporter is created and the CLI makes no network request.
 */
export function otlpLogsUrl(
  env: NodeJS.ProcessEnv = process.env,
): string | null {
  const logsEndpoint = env.OTEL_EXPORTER_OTLP_LOGS_ENDPOINT;
  if (logsEndpoint && logsEndpoint.trim().length > 0) {
    return logsEndpoint.trim();
  }
  const base = env.OTEL_EXPORTER_OTLP_ENDPOINT;
  if (base && base.trim().length > 0) {
    return `${base.trim().replace(/\/$/, "")}/v1/logs`;
  }
  return null;
}

const EXPORT_FAILURE_WARN_INTERVAL_MS = 60_000;

/** The target URL without credentials, query or fragment, for a log line. */
function redactedTarget(target: string): string {
  try {
    const url = new URL(target);
    url.username = "";
    url.password = "";
    url.search = "";
    url.hash = "";
    return url.toString();
  } catch {
    return target;
  }
}

function reportExportFailures(
  exporter: LogRecordExporter,
  target: string,
  successCode: number,
  failedCode: number,
): LogRecordExporter {
  const safeTarget = redactedTarget(target);
  let lastWarnAt = 0;
  let suppressed = 0;
  const report = (error: unknown) => {
    const now = Date.now();
    if (now - lastWarnAt < EXPORT_FAILURE_WARN_INTERVAL_MS) {
      suppressed += 1;
      return;
    }
    lastWarnAt = now;
    let detail = "unknown error";
    if (error instanceof Error) {
      const code = (error as { code?: unknown }).code;
      detail =
        typeof code === "number"
          ? `${code} ${error.message}`.trim()
          : error.message;
    } else if (error !== undefined && error !== null) {
      detail = String(error);
    }
    const note =
      suppressed > 0 ? ` (${suppressed} earlier failures suppressed)` : "";
    suppressed = 0;
    logger.warn(`OTLP log export to ${safeTarget} failed: ${detail}${note}`);
  };
  return {
    export(records, resultCallback) {
      try {
        exporter.export(records, (result) => {
          if (result.code !== successCode) report(result.error);
          resultCallback(result);
        });
      } catch (error) {
        report(error);
        resultCallback({
          code: failedCode,
          error: error instanceof Error ? error : new Error(String(error)),
        });
      }
    },
    shutdown: () => exporter.shutdown(),
  };
}

/**
 * Build the logs pipeline: the OTLP exporter (or the console one) behind a
 * batch processor. Returns null when the environment asks for no usable
 * exporter, so a metrics-only setup does not build a log exporter at all.
 */
export async function createLoggerProvider(
  serviceName: string,
  options: LogPipelineOptions = {},
): Promise<LoggerProviderSetup | null> {
  const env = options.env ?? process.env;
  const kinds = logExporterKinds(env);
  if (kinds.length === 0) return null;

  const [
    { OTLPLogExporter },
    sdkLogs,
    { resourceFromAttributes },
    semanticConventions,
    { ExportResultCode },
  ] = await Promise.all([
    import("@opentelemetry/exporter-logs-otlp-http"),
    import("@opentelemetry/sdk-logs"),
    import("@opentelemetry/resources"),
    import("@opentelemetry/semantic-conventions"),
    import("@opentelemetry/core"),
  ]);
  const {
    BatchLogRecordProcessor,
    ConsoleLogRecordExporter,
    LoggerProvider: Provider,
  } = sdkLogs;
  const {
    SEMRESATTRS_SERVICE_NAME,
    SEMRESATTRS_SERVICE_VERSION,
    SEMRESATTRS_HOST_NAME,
    SEMRESATTRS_DEPLOYMENT_ENVIRONMENT,
    SEMRESATTRS_OS_TYPE,
  } = semanticConventions;

  const resource = resourceFromAttributes({
    [SEMRESATTRS_SERVICE_NAME]: serviceName,
    [SEMRESATTRS_SERVICE_VERSION]: getVersion(),
    [SEMRESATTRS_HOST_NAME]: os.hostname(),
    [SEMRESATTRS_DEPLOYMENT_ENVIRONMENT]: env.NODE_ENV || "development",
    [SEMRESATTRS_OS_TYPE]: os.type(),
  });
  const batch = options.batch ?? parseLogBatchConfig(env);
  const url = otlpLogsUrl(env);
  const processors: LogRecordProcessor[] = [];
  const exporters: string[] = [];

  for (const kind of kinds) {
    if (kind === "otlp") {
      if (!url) continue;
      const headers = {
        ...parseOtelHeaders(env.OTEL_EXPORTER_OTLP_HEADERS || ""),
        ...parseOtelHeaders(env.OTEL_EXPORTER_OTLP_LOGS_HEADERS || ""),
      };
      const exporter = new OTLPLogExporter({ url, headers });
      processors.push(
        new BatchLogRecordProcessor(
          reportExportFailures(
            exporter as never,
            url,
            ExportResultCode.SUCCESS,
            ExportResultCode.FAILED,
          ),
          batch,
        ),
      );
      exporters.push("otlp");
    } else if (kind === "console") {
      processors.push(
        new BatchLogRecordProcessor(new ConsoleLogRecordExporter(), batch),
      );
      exporters.push("console");
    }
  }

  if (processors.length === 0) return null;
  return {
    loggerProvider: new Provider({ resource, processors }),
    exporters,
  };
}

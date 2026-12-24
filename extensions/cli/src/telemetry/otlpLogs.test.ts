import http from "http";
import type { AddressInfo } from "net";

import { logger } from "core/util/log.js";
import { afterEach, describe, expect, it, vi } from "vitest";

import {
  createLoggerProvider,
  logExporterKinds,
  otlpLogsUrl,
  parseLogBatchConfig,
  parseLogSampleRatio,
} from "core/telemetry/otelSetup.js";
import { telemetryService } from "core/telemetry/telemetryService.js";

interface ReceivedRequest {
  url: string;
  headers: http.IncomingHttpHeaders;
  body: any;
}

async function startCollector(statusCode = 200) {
  const received: ReceivedRequest[] = [];
  const server = http.createServer((req, res) => {
    const chunks: Buffer[] = [];
    req.on("data", (chunk: Buffer) => chunks.push(chunk));
    req.on("end", () => {
      const raw = Buffer.concat(chunks).toString("utf-8");
      received.push({
        url: req.url ?? "",
        headers: req.headers,
        body: raw ? JSON.parse(raw) : null,
      });
      res.statusCode = statusCode;
      res.setHeader("content-type", "application/json");
      res.end("{}");
    });
  });
  await new Promise<void>((resolve) => server.listen(0, "127.0.0.1", resolve));
  const port = (server.address() as AddressInfo).port;
  return {
    url: `http://127.0.0.1:${port}`,
    received,
    close: () => new Promise<void>((resolve) => server.close(() => resolve())),
  };
}

const FAST_BATCH = {
  maxQueueSize: 16,
  maxExportBatchSize: 8,
  scheduledDelayMillis: 60_000,
  exportTimeoutMillis: 2000,
};

const service = telemetryService as any;
let savedConfig: unknown;

describe("OTLP log export configuration", () => {
  it("builds no exporter when no endpoint is configured", async () => {
    expect(otlpLogsUrl({})).toBeNull();
    expect(await createLoggerProvider("tnt-cli", { env: {} })).toBeNull();
    expect(
      await createLoggerProvider("tnt-cli", {
        env: { OTEL_LOGS_EXPORTER: "otlp" },
      }),
    ).toBeNull();
    expect(
      await createLoggerProvider("tnt-cli", {
        env: { OTEL_LOGS_EXPORTER: "none" },
      }),
    ).toBeNull();
  });

  it("derives the logs URL from the logs-specific or base variable", () => {
    expect(
      otlpLogsUrl({
        OTEL_EXPORTER_OTLP_LOGS_ENDPOINT: "http://collector:4318/custom/logs",
        OTEL_EXPORTER_OTLP_ENDPOINT: "http://collector:4318",
      }),
    ).toBe("http://collector:4318/custom/logs");
    expect(
      otlpLogsUrl({ OTEL_EXPORTER_OTLP_ENDPOINT: "http://collector:4318/" }),
    ).toBe("http://collector:4318/v1/logs");
  });

  it("selects exporters from OTEL_LOGS_EXPORTER, defaulting to otlp", () => {
    expect(logExporterKinds({})).toEqual(["otlp"]);
    expect(logExporterKinds({ OTEL_LOGS_EXPORTER: "console,otlp" })).toEqual([
      "console",
      "otlp",
    ]);
    expect(logExporterKinds({ OTEL_LOGS_EXPORTER: "otlp,otlp" })).toEqual([
      "otlp",
    ]);
    expect(logExporterKinds({ OTEL_LOGS_EXPORTER: "none,bogus" })).toEqual([]);
  });

  it("keeps the batch defaults and validates each override", () => {
    expect(parseLogBatchConfig({})).toEqual({
      maxQueueSize: 2048,
      maxExportBatchSize: 512,
      scheduledDelayMillis: 5000,
      exportTimeoutMillis: 30000,
    });
    expect(
      parseLogBatchConfig({
        OTEL_BLRP_MAX_QUEUE_SIZE: "10",
        OTEL_BLRP_MAX_EXPORT_BATCH_SIZE: "50",
        OTEL_BLRP_SCHEDULE_DELAY: "250",
        OTEL_BLRP_EXPORT_TIMEOUT: "700",
      }),
    ).toEqual({
      maxQueueSize: 10,
      maxExportBatchSize: 10,
      scheduledDelayMillis: 250,
      exportTimeoutMillis: 700,
    });
    expect(
      parseLogBatchConfig({
        OTEL_BLRP_MAX_QUEUE_SIZE: "0",
        OTEL_BLRP_MAX_EXPORT_BATCH_SIZE: "-3",
        OTEL_BLRP_SCHEDULE_DELAY: "soon",
        OTEL_BLRP_EXPORT_TIMEOUT: "",
      }),
    ).toEqual({
      maxQueueSize: 2048,
      maxExportBatchSize: 512,
      scheduledDelayMillis: 5000,
      exportTimeoutMillis: 30000,
    });
  });

  it("parses the sampling ratio only inside 0..1", () => {
    expect(parseLogSampleRatio({})).toBe(1);
    expect(parseLogSampleRatio({ OTEL_LOGS_SAMPLE_RATIO: "0" })).toBe(0);
    expect(parseLogSampleRatio({ OTEL_LOGS_SAMPLE_RATIO: "0.25" })).toBe(0.25);
    expect(parseLogSampleRatio({ OTEL_LOGS_SAMPLE_RATIO: "1" })).toBe(1);
    expect(parseLogSampleRatio({ OTEL_LOGS_SAMPLE_RATIO: "2" })).toBe(1);
    expect(parseLogSampleRatio({ OTEL_LOGS_SAMPLE_RATIO: "-0.1" })).toBe(1);
    expect(parseLogSampleRatio({ OTEL_LOGS_SAMPLE_RATIO: "nope" })).toBe(1);
  });
});

describe("OTLP log export transport", () => {
  let collector: Awaited<ReturnType<typeof startCollector>> | null = null;

  afterEach(async () => {
    vi.restoreAllMocks();
    if (collector) {
      await collector.close();
      collector = null;
    }
  });

  it("posts OTLP JSON to the configured endpoint with headers", async () => {
    collector = await startCollector();
    const setup = await createLoggerProvider("tnt-cli", {
      env: {
        OTEL_EXPORTER_OTLP_LOGS_ENDPOINT: `${collector.url}/custom/logs`,
        OTEL_EXPORTER_OTLP_HEADERS: "authorization=Bearer base-token",
        OTEL_EXPORTER_OTLP_LOGS_HEADERS: "x-tenant=t1",
      },
      batch: FAST_BATCH,
    });
    expect(setup?.exporters).toEqual(["otlp"]);

    const eventLogger = setup!.loggerProvider.getLogger("tnt-cli");
    eventLogger.emit({
      eventName: "api_request",
      body: "api_request",
      attributes: {
        "event.name": "api_request",
        model: "test-model",
        success: "true",
      },
    });
    await setup!.loggerProvider.forceFlush();

    expect(collector.received).toHaveLength(1);
    const [request] = collector.received;
    expect(request.url).toBe("/custom/logs");
    expect(request.headers["content-type"]).toContain("application/json");
    expect(request.headers["authorization"]).toBe("Bearer base-token");
    expect(request.headers["x-tenant"]).toBe("t1");

    const resourceLogs = request.body.resourceLogs;
    expect(resourceLogs).toHaveLength(1);
    const serviceAttr = resourceLogs[0].resource.attributes.find(
      (attr: { key: string }) => attr.key === "service.name",
    );
    expect(serviceAttr.value.stringValue).toBe("tnt-cli");
    const logRecord = resourceLogs[0].scopeLogs[0].logRecords[0];
    expect(logRecord.body.stringValue).toBe("api_request");
    const modelAttr = logRecord.attributes.find(
      (attr: { key: string }) => attr.key === "model",
    );
    expect(modelAttr.value.stringValue).toBe("test-model");

    await setup!.loggerProvider.shutdown();
  });

  it("appends /v1/logs to a base OTLP endpoint and batches by batch size", async () => {
    collector = await startCollector();
    const setup = await createLoggerProvider("tnt-cli", {
      env: { OTEL_EXPORTER_OTLP_ENDPOINT: collector.url },
      batch: {
        maxQueueSize: 8,
        maxExportBatchSize: 2,
        scheduledDelayMillis: 60_000,
        exportTimeoutMillis: 2000,
      },
    });
    const eventLogger = setup!.loggerProvider.getLogger("tnt-cli");
    for (let i = 0; i < 3; i += 1) {
      eventLogger.emit({ eventName: "tool_result", body: "tool_result" });
    }
    await setup!.loggerProvider.forceFlush();

    expect(collector.received).toHaveLength(2);
    expect(collector.received.map((r) => r.url)).toEqual([
      "/v1/logs",
      "/v1/logs",
    ]);
    const sizes = collector.received.map(
      (r) => r.body.resourceLogs[0].scopeLogs[0].logRecords.length,
    );
    expect(sizes).toEqual([2, 1]);
    await setup!.loggerProvider.shutdown();
  });

  it("drops records past maxQueueSize", async () => {
    collector = await startCollector();
    const setup = await createLoggerProvider("tnt-cli", {
      env: { OTEL_EXPORTER_OTLP_LOGS_ENDPOINT: `${collector.url}/v1/logs` },
      batch: {
        maxQueueSize: 2,
        maxExportBatchSize: 2,
        scheduledDelayMillis: 60_000,
        exportTimeoutMillis: 2000,
      },
    });
    const eventLogger = setup!.loggerProvider.getLogger("tnt-cli");
    for (let i = 0; i < 3; i += 1) {
      eventLogger.emit({ eventName: "api_request", body: "api_request" });
    }
    await setup!.loggerProvider.forceFlush();

    expect(collector.received).toHaveLength(1);
    expect(
      collector.received[0].body.resourceLogs[0].scopeLogs[0].logRecords,
    ).toHaveLength(2);
    await setup!.loggerProvider.shutdown();
  });

  it("reports a readable warning on export failure without throwing", async () => {
    collector = await startCollector(500);
    const warn = vi.spyOn(logger, "warn").mockImplementation(() => {});
    savedConfig = service.config;
    service.config = { enabled: true };
    service.meter = {};

    const setup = await createLoggerProvider("tnt-cli", {
      env: {
        OTEL_EXPORTER_OTLP_LOGS_ENDPOINT: `${collector.url}/v1/logs`,
      },
      batch: FAST_BATCH,
    });
    service.eventLogger = setup!.loggerProvider.getLogger("tnt-cli");

    expect(() =>
      service.logApiRequest({
        model: "test-model",
        durationMs: 12,
        success: true,
      }),
    ).not.toThrow();
    await expect(setup!.loggerProvider.forceFlush()).resolves.toBeUndefined();

    expect(collector.received).toHaveLength(1);
    const message = warn.mock.calls
      .map((call) => String(call[0]))
      .find((text) => /OTLP log export to .*\/v1\/logs failed:/.test(text));
    expect(message).toContain("500");

    service.eventLogger = null;
    service.config = savedConfig;
    await setup!.loggerProvider.shutdown();
  });
});

describe("telemetry enablement wiring", () => {
  const savedEnv = { ...process.env };

  afterEach(() => {
    process.env = { ...savedEnv };
    vi.resetModules();
  });

  it("enables telemetry when only a logs endpoint is configured", async () => {
    process.env = {
      ...savedEnv,
      TNT_ENABLE_TELEMETRY: "1",
      OTEL_EXPORTER_OTLP_LOGS_ENDPOINT: "http://127.0.0.1:9/v1/logs",
    };
    delete process.env.TNT_METRICS_ENABLED;
    delete process.env.OTEL_EXPORTER_OTLP_ENDPOINT;
    delete process.env.OTEL_EXPORTER_OTLP_METRICS_ENDPOINT;
    delete process.env.OTEL_METRICS_EXPORTER;
    delete process.env.OTEL_LOGS_EXPORTER;
    vi.resetModules();
    const mod = await import("core/telemetry/telemetryService.js");
    const fresh = mod.telemetryService as any;

    expect(fresh.config.enabled).toBe(true);
    await fresh.shutdown();
  });

  it("stays disabled without any OTLP endpoint", async () => {
    process.env = {
      ...savedEnv,
      TNT_ENABLE_TELEMETRY: "1",
    };
    delete process.env.TNT_METRICS_ENABLED;
    delete process.env.OTEL_EXPORTER_OTLP_ENDPOINT;
    delete process.env.OTEL_EXPORTER_OTLP_METRICS_ENDPOINT;
    delete process.env.OTEL_EXPORTER_OTLP_LOGS_ENDPOINT;
    delete process.env.OTEL_METRICS_EXPORTER;
    delete process.env.OTEL_LOGS_EXPORTER;
    vi.resetModules();
    const mod = await import("core/telemetry/telemetryService.js");
    const fresh = mod.telemetryService as any;

    expect(fresh.config.enabled).toBe(false);
  });
});

describe("telemetry event sampling and emission", () => {
  afterEach(() => {
    vi.restoreAllMocks();
    service.eventLogger = null;
    service.config = savedConfig ?? { enabled: false };
    service.meter = null;
    service.logSampleRatio = 1;
  });

  it("emits nothing when the ratio is zero and everything when it is one", () => {
    const emit = vi.fn();
    savedConfig = service.config;
    service.config = { enabled: true };
    service.meter = {};
    service.eventLogger = { emit };

    service.logSampleRatio = 0;
    service.logUserPrompt(5);
    service.logToolResult({ toolName: "bash", success: true, durationMs: 1 });
    service.logApiRequest({ model: "m", durationMs: 1, success: true });
    expect(emit).not.toHaveBeenCalled();

    service.logSampleRatio = 1;
    service.logUserPrompt(5);
    service.logToolResult({ toolName: "bash", success: true, durationMs: 1 });
    service.logApiRequest({ model: "m", durationMs: 1, success: true });
    expect(emit.mock.calls.map((call) => call[0].eventName)).toEqual([
      "user_prompt",
      "tool_result",
      "api_request",
    ]);
    expect(emit.mock.calls[0][0].body).toBe("user_prompt");
    expect(emit.mock.calls[0][0].attributes["event.name"]).toBe("user_prompt");
  });

  it("samples inside 0..1 using the configured ratio", () => {
    const emit = vi.fn();
    savedConfig = service.config;
    service.config = { enabled: true };
    service.meter = {};
    service.eventLogger = { emit };
    service.logSampleRatio = 0.5;

    vi.spyOn(Math, "random").mockReturnValue(0.49);
    service.logUserPrompt(1);
    expect(emit).toHaveBeenCalledTimes(1);

    vi.spyOn(Math, "random").mockReturnValue(0.5);
    service.logUserPrompt(1);
    expect(emit).toHaveBeenCalledTimes(1);
  });

  it("keeps the main flow alive when the logger throws", () => {
    const warn = vi.spyOn(logger, "warn").mockImplementation(() => {});
    savedConfig = service.config;
    service.config = { enabled: true };
    service.meter = {};
    service.eventLogger = {
      emit: () => {
        throw new Error("broken pipeline");
      },
    };

    expect(() =>
      service.logToolResult({
        toolName: "bash",
        success: false,
        durationMs: 3,
        error: "boom",
      }),
    ).not.toThrow();
    expect(warn).toHaveBeenCalled();
  });

  it("has no event logger when only local logging is active", () => {
    savedConfig = service.config;
    service.config = { enabled: true };
    service.meter = {};
    service.eventLogger = null;

    expect(() => {
      service.logUserPrompt(4);
      service.logToolResult({ toolName: "read", success: true, durationMs: 1 });
      service.logApiRequest({ model: "m", durationMs: 1, success: true });
    }).not.toThrow();
  });
});

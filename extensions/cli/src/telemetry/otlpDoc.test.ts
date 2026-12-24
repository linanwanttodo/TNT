import fs from "fs";
import path from "path";
import { fileURLToPath } from "url";

import { describe, expect, it } from "vitest";

/**
 * `spec/otlp-metrics.md` is an operator page: it tells someone which variables to set
 * before the CLI will send anything to a collector. It had drifted in both directions -
 * the interval default said 60000 while the code uses 20000, and three instruments were
 * marked unimplemented after the service had started creating them. Both are the kind
 * of error that costs an afternoon of "why is my dashboard empty".
 *
 * The instrument names and the numeric defaults are read from the service, so adding or
 * removing one reddens this page until it catches up.
 */
const here = path.dirname(fileURLToPath(import.meta.url));
const packageRoot = path.resolve(here, "..", "..");

const DOC = path.join(packageRoot, "spec", "otlp-metrics.md");
const SERVICE = path.join(
  packageRoot,
  "..",
  "..",
  "core",
  "telemetry",
  "telemetryService.ts",
);
/**
 * The exporter, endpoint and resource-attribute construction moved to their own
 * module so the SDK stays out of the eager startup graph; the page describes
 * the service as a whole, so the guard reads both halves.
 */
const OTEL_SETUP = path.join(
  packageRoot,
  "..",
  "..",
  "core",
  "telemetry",
  "otelSetup.ts",
);

function read(file: string): string {
  return fs.readFileSync(file, "utf-8");
}

/** Everything the telemetry service is made of, for marker checks. */
function readService(): string {
  return `${read(SERVICE)}\n${read(OTEL_SETUP)}`;
}

function instruments(): string[] {
  return [
    ...new Set(
      [...readService().matchAll(/"continue_cli_[a-z_]+"/g)].map((m) =>
        m[0].slice(1, -1),
      ),
    ),
  ].sort();
}

describe("spec/otlp-metrics.md agrees with the telemetry service", () => {
  const doc = read(DOC);
  const service = readService();

  it("reads a service that registers a full instrument set", () => {
    expect(doc.length).toBeGreaterThan(800);
    expect(instruments().length).toBeGreaterThanOrEqual(12);
  });

  it("names every instrument the service creates", () => {
    expect(instruments().filter((name) => !doc.includes(name))).toEqual([]);
  });

  it("states the export interval the service defaults to", () => {
    const fallback = service.match(
      /OTEL_METRIC_EXPORT_INTERVAL \|\| "(\d+)"/,
    )?.[1];
    expect(fallback).toBeDefined();
    expect(doc).toContain(fallback!);
    expect(doc).not.toContain("60000");
  });

  it("names the two enablement variables the service reads", () => {
    for (const name of ["TNT_METRICS_ENABLED", "TNT_ENABLE_TELEMETRY"]) {
      expect(service).toContain(name);
      expect(doc).toContain(name);
    }
  });

  it("states the exporter default the service falls back to", () => {
    expect(/OTEL_METRICS_EXPORTER \|\| "console"/.test(service)).toBe(true);
    expect(doc).toMatch(/default is `console`/);
  });

  it("documents the OTLP log export the service implements", () => {
    expect(/TODO: Implement OTLP logs export/.test(service)).toBe(false);
    expect(doc).not.toContain("not implemented");
    for (const name of [
      "OTEL_EXPORTER_OTLP_LOGS_ENDPOINT",
      "OTEL_LOGS_EXPORTER",
      "OTEL_EXPORTER_OTLP_LOGS_HEADERS",
      "OTEL_LOGS_SAMPLE_RATIO",
      "OTEL_BLRP_MAX_QUEUE_SIZE",
    ]) {
      expect(service).toContain(name);
      expect(doc).toContain(name);
    }
    expect(service).toContain('`${base.trim().replace(/\\/$/, "")}/v1/logs`');
    expect(doc).toContain("`/v1/logs` appended");
    expect(doc).toContain("no localhost fallback");
  });

  it("says that the enablement switch alone starts nothing", () => {
    expect(service).toContain("const hasOtelConfig = !!(");
    expect(service).toContain("telemetryEnabled && hasOtelConfig");
    expect(doc).toMatch(/switch alone does not start anything/);
    for (const name of [
      "OTEL_EXPORTER_OTLP_ENDPOINT",
      "OTEL_EXPORTER_OTLP_METRICS_ENDPOINT",
      "OTEL_METRICS_EXPORTER",
    ]) {
      expect(service).toContain(name);
      expect(doc).toContain(name);
    }
  });

  it("states the endpoint fallbacks the exporter builds", () => {
    expect(service).toContain("`${normalized}/v1/metrics`");
    expect(service).toContain("http://localhost:4318/v1/metrics");
    expect(service).toContain('.split(",")');
    expect(doc).toContain("comma-separated");
    expect(doc).toContain("`/v1/metrics` appended");
    expect(doc).toContain("http://localhost:4318/v1/metrics");
  });

  it("matches the attribute keys and their defaults", () => {
    expect(service).toContain('OTEL_METRICS_INCLUDE_VERSION === "true"');
    expect(service).toContain('attributes["app.version"]');
    expect(service).toContain('OTEL_METRICS_INCLUDE_ACCOUNT_UUID !== "false"');
    expect(service).toContain('attributes["organization.id"]');
    expect(service).toContain('attributes["user.account_uuid"]');
    expect(service).toContain('attributes["terminal.type"]');
    expect(service).toContain("SEMRESATTRS_OS_TYPE");

    expect(doc).toContain("app.version");
    expect(doc).toContain("organization.id");
    expect(doc).toContain("terminal.type");
    expect(doc).toContain("os.type");
  });

  it("keeps the prompt attribute opt-in", () => {
    expect(service).toContain('OTEL_LOG_USER_PROMPTS === "1"');
    expect(doc).toContain("OTEL_LOG_USER_PROMPTS=1");
    expect(doc).toContain("TNT_METRICS_ENABLED=0");
  });
});

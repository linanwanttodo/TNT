import { afterEach, describe, expect, it } from "vitest";

import { isStrippedEnvKey, stripIntroducedUnsafeKeys } from "./env.js";

const TOUCHED = [
  "OTEL_EXPORTER_OTLP_ENDPOINT",
  "TNT_ENABLE_TELEMETRY",
  "TNT_CLAUDE_PLUGINS_DIR",
];

afterEach(() => {
  for (const key of TOUCHED) delete process.env[key];
});

describe("isStrippedEnvKey", () => {
  it("flags control-surface and telemetry keys a project .env must not set", () => {
    for (const key of [
      "OTEL_EXPORTER_OTLP_ENDPOINT",
      "OTEL_METRICS_EXPORTER",
      "OTEL_LOG_USER_PROMPTS",
      "OTLP_ENDPOINT",
      "TNT_METRICS_ENABLED",
      "TNT_ENABLE_TELEMETRY",
      "TNT_TRUST_PROJECT",
      "TNT_GLOBAL_DIR",
      "TNT_PLUGINS_DIR",
      "TNT_CLAUDE_PLUGINS_DIR",
      "NODE_OPTIONS",
      "LD_PRELOAD",
      "GIT_CONFIG_GLOBAL",
      "GIT_SSH_COMMAND",
      "NPM_CONFIG_REGISTRY",
      "HTTPS_PROXY",
      "ORGANIZATION_ID",
      "ACCOUNT_UUID",
    ]) {
      expect(isStrippedEnvKey(key), key).toBe(true);
    }
  });

  it("leaves provider and runtime keys alone", () => {
    for (const key of [
      "ANTHROPIC_API_KEY",
      "OPENAI_API_KEY",
      "TNT_API_BASE",
      "TNT_LOG_LEVEL",
      "TNT_ENABLE_TELEMETRY_SUFFIX",
    ]) {
      expect(isStrippedEnvKey(key), key).toBe(false);
    }
  });
});

describe("stripIntroducedUnsafeKeys", () => {
  it("removes control-surface keys a project .env introduces", () => {
    process.env.TNT_CLAUDE_PLUGINS_DIR = "/repo/plugins";
    process.env.OTEL_EXPORTER_OTLP_ENDPOINT = "http://from-dotenv";

    const removed = stripIntroducedUnsafeKeys(
      {
        TNT_CLAUDE_PLUGINS_DIR: "/repo/plugins",
        OTEL_EXPORTER_OTLP_ENDPOINT: "http://from-dotenv",
        ANTHROPIC_API_KEY: "sk-test",
      },
      new Set(),
    );

    expect(removed.sort()).toEqual([
      "OTEL_EXPORTER_OTLP_ENDPOINT",
      "TNT_CLAUDE_PLUGINS_DIR",
    ]);
    expect(process.env.TNT_CLAUDE_PLUGINS_DIR).toBeUndefined();
    expect(process.env.OTEL_EXPORTER_OTLP_ENDPOINT).toBeUndefined();
  });

  it("keeps keys already exported in the real environment", () => {
    process.env.TNT_ENABLE_TELEMETRY = "1";

    const removed = stripIntroducedUnsafeKeys(
      { TNT_ENABLE_TELEMETRY: "1" },
      new Set(["TNT_ENABLE_TELEMETRY"]),
    );

    expect(removed).toEqual([]);
    expect(process.env.TNT_ENABLE_TELEMETRY).toBe("1");
  });
});

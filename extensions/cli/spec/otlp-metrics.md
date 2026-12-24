# OTLP metrics

`core/telemetry/telemetryService.ts` is the source of truth for what this CLI exports.
This page describes the instruments the service creates and the environment variables
that control export. The instruments and defaults below are the ones the service registers today.

## Enablement

`TNT_METRICS_ENABLED` wins when set: `0` disables telemetry, `1` enables it. When
it is unset, `TNT_ENABLE_TELEMETRY=1` enables telemetry. When neither is set,
telemetry is off.

The switch alone does not start anything. Telemetry is only on when it is enabled **and**
at least one of `OTEL_EXPORTER_OTLP_ENDPOINT`, `OTEL_EXPORTER_OTLP_METRICS_ENDPOINT`,
`OTEL_EXPORTER_OTLP_LOGS_ENDPOINT`, `OTEL_METRICS_EXPORTER` or `OTEL_LOGS_EXPORTER` is set.

These switches are read from the real environment. A project `.env` cannot enable
telemetry: the `OTEL_*`, `OTLP_*`, `TNT_METRICS_*` and `TNT_ENABLE_TELEMETRY` keys it
introduces are dropped at startup, so export them in your shell.

## Export

- `OTEL_METRICS_EXPORTER` selects the exporters, comma-separated; `otlp` builds an
  `OTLPMetricExporter` and `console` a `ConsoleMetricExporter`; the default is `console`,
  and an unrecognized name is ignored. The default only applies when
  `OTEL_EXPORTER_OTLP_ENDPOINT`, `OTEL_EXPORTER_OTLP_METRICS_ENDPOINT` or
  `OTEL_METRICS_EXPORTER` is set: a logs-only setup creates no metric exporter.
- The OTLP URL is `OTEL_EXPORTER_OTLP_METRICS_ENDPOINT`; when it is absent,
  `OTEL_EXPORTER_OTLP_ENDPOINT` is used with `/v1/metrics` appended. With neither,
  the exporter posts to `http://localhost:4318/v1/metrics`.
- `OTEL_EXPORTER_OTLP_HEADERS` supplies exporter headers.
- `OTEL_METRIC_EXPORT_INTERVAL` sets the export interval in milliseconds; the default
  is 20000.

## Instruments

Counters:

- `continue_cli_session_count`
- `continue_cli_lines_of_code_count`
- `continue_cli_pull_request_count`
- `continue_cli_commit_count`
- `continue_cli_cost_usage`
- `continue_cli_token_usage`
- `continue_cli_code_edit_tool_decision`
- `continue_cli_active_time_total`
- `continue_cli_auth_attempts`
- `continue_cli_slash_command_usage`

Histograms:

- `continue_cli_startup_time`
- `continue_cli_response_time`

Observable gauge:

- `continue_cli_mcp_connections`

## Attributes

- `OTEL_METRICS_INCLUDE_VERSION=true` adds `app.version`; it is off by default.
- `OTEL_METRICS_INCLUDE_ACCOUNT_UUID` defaults to on; set it to `false` to omit the
  account UUID.
- `ORGANIZATION_ID` adds `organization.id`, and the detected terminal type adds
  `terminal.type`.
- The resource carries `service.name`, `service.version`, `host.name`,
  `deployment.environment`, and `os.type`.

## Logs and events

The service records three event kinds as OTel log records: `user_prompt`, `tool_result`
and `api_request`. Each carries `event.name`, `event.timestamp` and its own attributes,
plus the standard attributes above. They are shipped only when telemetry is enabled and
a logs endpoint is configured; local debug logging still records every event either way.

- `OTEL_EXPORTER_OTLP_LOGS_ENDPOINT` sets the logs URL; when it is absent,
  `OTEL_EXPORTER_OTLP_ENDPOINT` is used with `/v1/logs` appended. There is no localhost fallback: with neither variable set no log exporter is created, so the
  CLI makes no network request for logs.
- `OTEL_LOGS_EXPORTER` selects the exporters, comma-separated; `otlp` builds an
  `OTLPLogExporter`, `console` a `ConsoleLogRecordExporter`; the default is `otlp`, and
  an unrecognized name (including `none`) is ignored. An OTLP log exporter is only
  built when a logs endpoint is configured.
- `OTEL_EXPORTER_OTLP_LOGS_HEADERS` supplies headers for log export; it is merged over
  `OTEL_EXPORTER_OTLP_HEADERS`.
- `OTEL_LOGS_SAMPLE_RATIO` sets the share of events exported, from `0` to `1`; the
  default is `1`, so every event is kept. `0` drops all events, and a malformed or
  out-of-range value falls back to the default.
- `OTEL_BLRP_MAX_QUEUE_SIZE` (default 2048), `OTEL_BLRP_MAX_EXPORT_BATCH_SIZE`
  (default 512), `OTEL_BLRP_SCHEDULE_DELAY` (default 5000 ms) and
  `OTEL_BLRP_EXPORT_TIMEOUT` (default 30000 ms) configure the batch processor. Records
  past the queue size are dropped, and a batch larger than the queue is clamped to the
  queue size. Invalid or non-positive values fall back to the defaults.
- An export failure logs a warning naming the target URL; it never throws into the
  command that recorded the event.

`logUserPrompt` redacts prompt content unless `OTEL_LOG_USER_PROMPTS=1`.

## Privacy

Prompt content is redacted by default, the account UUID can be omitted, and telemetry
can be disabled entirely with `TNT_METRICS_ENABLED=0`.

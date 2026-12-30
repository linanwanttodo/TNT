// OTLP 指标与日志管线配置：环境变量解析、端点推导、批量策略与导出失败限频告警。
//
// 来源：core/telemetry/otelSetup.ts
package telemetry

import (
	"fmt"
	"math"
	"net/url"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/util"
	"github.com/linanwanttodo/TNT/internal/version"
)

// MeterProviderSetup 是指标管线构造结果。
type MeterProviderSetup struct {
	// MeterProvider 是实际提供者；未接入 OpenTelemetry Go SDK 时为 nil。
	MeterProvider any
	// Exporters 是环境请求的导出器种类，用于初始化日志行。
	Exporters []string
}

// LoggerProviderSetup 是日志管线构造结果。
type LoggerProviderSetup struct {
	LoggerProvider any
	Exporters      []string
}

// LogBatchConfig 是日志批量导出策略。
type LogBatchConfig struct {
	MaxQueueSize         int `json:"maxQueueSize"`
	MaxExportBatchSize   int `json:"maxExportBatchSize"`
	ScheduledDelayMillis int `json:"scheduledDelayMillis"`
	ExportTimeoutMillis  int `json:"exportTimeoutMillis"`
}

// LogPipelineOptions 是日志管线构造选项。
type LogPipelineOptions struct {
	Env   map[string]string
	Batch *LogBatchConfig
}

var defaultLogBatch = LogBatchConfig{
	MaxQueueSize:         2048,
	MaxExportBatchSize:   512,
	ScheduledDelayMillis: 5000,
	ExportTimeoutMillis:  30000,
}

func envLookup(env map[string]string, name string) string {
	if env != nil {
		return env[name]
	}
	return os.Getenv(name)
}

func resourceAttributes(serviceName string, env map[string]string) map[string]string {
	hostname, _ := os.Hostname()
	deployment := envLookup(env, "NODE_ENV")
	if deployment == "" {
		deployment = "development"
	}
	osType := runtime.GOOS
	switch runtime.GOOS {
	case "linux":
		osType = "Linux"
	case "darwin":
		osType = "Darwin"
	case "windows":
		osType = "Windows_NT"
	}
	return map[string]string{
		"service.name":           serviceName,
		"service.version":        version.Version,
		"host.name":              hostname,
		"deployment.environment": deployment,
		"os.type":                osType,
	}
}

// CreateMeterProvider 构建指标管线：资源属性、环境指定的导出器与提供者。
// shortcut: 未引入 OpenTelemetry Go SDK（go.mod 由 Captain 统一管理），
// 当前只解析配置并返回导出器列表与种类，MeterProvider 预留为 nil；接入 SDK 后在此构造真实 provider。
func CreateMeterProvider(serviceName string) MeterProviderSetup {
	env := map[string]string(nil)
	_ = resourceAttributes(serviceName, env)
	metricsConfigured := envLookup(env, "OTEL_EXPORTER_OTLP_ENDPOINT") != "" ||
		envLookup(env, "OTEL_EXPORTER_OTLP_METRICS_ENDPOINT") != "" ||
		envLookup(env, "OTEL_METRICS_EXPORTER") != ""
	exporters := []string{}
	if metricsConfigured {
		requested := envLookup(env, "OTEL_METRICS_EXPORTER")
		if requested == "" {
			requested = "console"
		}
		for _, kind := range strings.Split(requested, ",") {
			exporters = append(exporters, kind)
		}
	}
	return MeterProviderSetup{MeterProvider: nil, Exporters: exporters}
}

// otlpMetricsURL 从指标专用或基础 OTLP 环境变量推导指标端点。
func otlpMetricsURL(env map[string]string) string {
	if endpoint := envLookup(env, "OTEL_EXPORTER_OTLP_METRICS_ENDPOINT"); strings.TrimSpace(endpoint) != "" {
		return endpoint
	}
	if base := envLookup(env, "OTEL_EXPORTER_OTLP_ENDPOINT"); strings.TrimSpace(base) != "" {
		return strings.TrimSuffix(base, "/") + "/v1/metrics"
	}
	return "http://localhost:4318/v1/metrics"
}

func positiveInt(value string, fallback int) int {
	parsed, err := strconv.Atoi(value)
	if err != nil || parsed <= 0 {
		return fallback
	}
	return parsed
}

// ParseLogBatchConfig 解析 OTLP 日志批量导出策略（OTEL_BLRP_*）。
func ParseLogBatchConfig(env map[string]string) LogBatchConfig {
	maxQueueSize := positiveInt(envLookup(env, "OTEL_BLRP_MAX_QUEUE_SIZE"), defaultLogBatch.MaxQueueSize)
	maxExportBatchSize := positiveInt(envLookup(env, "OTEL_BLRP_MAX_EXPORT_BATCH_SIZE"), defaultLogBatch.MaxExportBatchSize)
	if maxExportBatchSize > maxQueueSize {
		maxExportBatchSize = maxQueueSize
	}
	return LogBatchConfig{
		MaxQueueSize:         maxQueueSize,
		MaxExportBatchSize:   maxExportBatchSize,
		ScheduledDelayMillis: positiveInt(envLookup(env, "OTEL_BLRP_SCHEDULE_DELAY"), defaultLogBatch.ScheduledDelayMillis),
		ExportTimeoutMillis:  positiveInt(envLookup(env, "OTEL_BLRP_EXPORT_TIMEOUT"), defaultLogBatch.ExportTimeoutMillis),
	}
}

// ParseLogSampleRatio 解析 OTEL_LOGS_SAMPLE_RATIO（0 到 1），非法值保留默认 1。
func ParseLogSampleRatio(env map[string]string) float64 {
	raw := strings.TrimSpace(envLookup(env, "OTEL_LOGS_SAMPLE_RATIO"))
	if raw == "" {
		return 1
	}
	parsed, err := strconv.ParseFloat(raw, 64)
	if err != nil || math.IsNaN(parsed) || math.IsInf(parsed, 0) || parsed < 0 || parsed > 1 {
		return 1
	}
	return parsed
}

// LogExporterKinds 返回 OTEL_LOGS_EXPORTER 请求的导出器种类，忽略未知名字。
func LogExporterKinds(env map[string]string) []string {
	requested := envLookup(env, "OTEL_LOGS_EXPORTER")
	if requested == "" {
		requested = "otlp"
	}
	seen := map[string]struct{}{}
	kinds := []string{}
	for _, part := range strings.Split(requested, ",") {
		kind := strings.TrimSpace(part)
		if kind != "otlp" && kind != "console" {
			continue
		}
		if _, ok := seen[kind]; !ok {
			seen[kind] = struct{}{}
			kinds = append(kinds, kind)
		}
	}
	return kinds
}

// OtlpLogsURL 从日志专用或基础 OTLP 环境变量推导日志端点；没配置返回 nil。
func OtlpLogsURL(env map[string]string) *string {
	if endpoint := envLookup(env, "OTEL_EXPORTER_OTLP_LOGS_ENDPOINT"); strings.TrimSpace(endpoint) != "" {
		trimmed := strings.TrimSpace(endpoint)
		return &trimmed
	}
	if base := envLookup(env, "OTEL_EXPORTER_OTLP_ENDPOINT"); strings.TrimSpace(base) != "" {
		value := strings.TrimSuffix(strings.TrimSpace(base), "/") + "/v1/logs"
		return &value
	}
	return nil
}

const exportFailureWarnIntervalMs = 60_000

// RedactedTarget 去掉目标 URL 的凭据、查询与片段，用于日志行。
func RedactedTarget(target string) string {
	parsed, err := url.Parse(target)
	if err != nil {
		return target
	}
	parsed.User = nil
	parsed.RawQuery = ""
	parsed.ForceQuery = false
	parsed.Fragment = ""
	parsed.RawFragment = ""
	out := parsed.String()
	if parsed.Path == "" && !strings.HasSuffix(out, "/") {
		out += "/"
	}
	return out
}

type exportFailureReporter struct {
	mu         sync.Mutex
	lastWarnAt int64
	suppressed int
	target     string
}

func (r *exportFailureReporter) report(err string) {
	now := time.Now().UnixMilli()
	r.mu.Lock()
	if now-r.lastWarnAt < exportFailureWarnIntervalMs {
		r.suppressed++
		r.mu.Unlock()
		return
	}
	r.lastWarnAt = now
	suppressed := r.suppressed
	r.suppressed = 0
	r.mu.Unlock()
	detail := "unknown error"
	if err != "" {
		detail = err
	}
	note := ""
	if suppressed > 0 {
		note = fmt.Sprintf(" (%d earlier failures suppressed)", suppressed)
	}
	util.GetLogger().Warn(fmt.Sprintf("OTLP log export to %s failed: %s%s", r.target, detail, note))
}

// CreateLoggerProvider 构建日志管线：OTLP（或 console）导出器配批量处理器。
// shortcut: 未引入 OpenTelemetry Go SDK，当前只解析环境并返回导出器列表；
// 没有可用导出器或 otlp 缺少端点时返回 nil，LoggerProvider 预留为 nil。
func CreateLoggerProvider(serviceName string, options *LogPipelineOptions) *LoggerProviderSetup {
	var env map[string]string
	var batch *LogBatchConfig
	if options != nil {
		env = options.Env
		batch = options.Batch
	}
	if batch == nil {
		parsed := ParseLogBatchConfig(env)
		batch = &parsed
	}
	kinds := LogExporterKinds(env)
	if len(kinds) == 0 {
		return nil
	}
	_ = serviceName
	_ = batch
	url := OtlpLogsURL(env)
	exporters := []string{}
	for _, kind := range kinds {
		switch kind {
		case "otlp":
			if url == nil {
				continue
			}
			exporters = append(exporters, "otlp")
		case "console":
			exporters = append(exporters, "console")
		}
	}
	if len(exporters) == 0 {
		return nil
	}
	return &LoggerProviderSetup{LoggerProvider: nil, Exporters: exporters}
}

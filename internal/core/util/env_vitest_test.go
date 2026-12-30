// 项目 .env 敏感键过滤的 parity 测试。
// 来源：core/util/env.vitest.ts
package util

import (
	"os"
	"reflect"
	"sort"
	"testing"
)

func TestIsStrippedEnvKeyFlagsControlSurfaceAndTelemetryKeys(t *testing.T) {
	keys := []string{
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
	}
	for _, key := range keys {
		if !isStrippedEnvKey(key) {
			t.Errorf("isStrippedEnvKey(%q) = false, want true", key)
		}
	}
}

func TestIsStrippedEnvKeyLeavesProviderAndRuntimeKeysAlone(t *testing.T) {
	keys := []string{
		"ANTHROPIC_API_KEY",
		"OPENAI_API_KEY",
		"TNT_API_BASE",
		"TNT_LOG_LEVEL",
		"TNT_ENABLE_TELEMETRY_SUFFIX",
	}
	for _, key := range keys {
		if isStrippedEnvKey(key) {
			t.Errorf("isStrippedEnvKey(%q) = true, want false", key)
		}
	}
}

func TestStripIntroducedUnsafeKeysRemovesKeysProjectDotenvIntroduced(t *testing.T) {
	t.Setenv("TNT_CLAUDE_PLUGINS_DIR", "/repo/plugins")
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "http://from-dotenv")

	removed := StripIntroducedUnsafeKeys(map[string]string{
		"TNT_CLAUDE_PLUGINS_DIR":      "/repo/plugins",
		"OTEL_EXPORTER_OTLP_ENDPOINT": "http://from-dotenv",
		"ANTHROPIC_API_KEY":           "sk-test",
	}, map[string]struct{}{})

	sort.Strings(removed)
	want := []string{"OTEL_EXPORTER_OTLP_ENDPOINT", "TNT_CLAUDE_PLUGINS_DIR"}
	if !reflect.DeepEqual(removed, want) {
		t.Fatalf("removed = %v, want %v", removed, want)
	}
	if _, ok := os.LookupEnv("TNT_CLAUDE_PLUGINS_DIR"); ok {
		t.Error("TNT_CLAUDE_PLUGINS_DIR should be unset")
	}
	if _, ok := os.LookupEnv("OTEL_EXPORTER_OTLP_ENDPOINT"); ok {
		t.Error("OTEL_EXPORTER_OTLP_ENDPOINT should be unset")
	}
}

func TestStripIntroducedUnsafeKeysKeepsKeysAlreadyExported(t *testing.T) {
	t.Setenv("TNT_ENABLE_TELEMETRY", "1")

	removed := StripIntroducedUnsafeKeys(map[string]string{"TNT_ENABLE_TELEMETRY": "1"}, map[string]struct{}{
		"TNT_ENABLE_TELEMETRY": {},
	})
	if len(removed) != 0 {
		t.Fatalf("removed = %v, want []", removed)
	}
	if got := os.Getenv("TNT_ENABLE_TELEMETRY"); got != "1" {
		t.Fatalf("TNT_ENABLE_TELEMETRY = %q, want 1", got)
	}
}

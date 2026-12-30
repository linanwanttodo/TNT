// 文件说明：测试结构化 JSON 日志器的字段输出与日志级别过滤。
package obs

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"
)

// TestNewLoggerWritesJSON 验证日志以单行 JSON 输出且包含消息与自定义字段。
func TestNewLoggerWritesJSON(t *testing.T) {
	var buf bytes.Buffer
	logger := NewLogger(&buf, "info")
	logger.Info("server started", "addr", "127.0.0.1:8787", "port", 8787)

	line := strings.TrimSpace(buf.String())
	if line == "" {
		t.Fatal("expected log output")
	}
	var rec map[string]any
	if err := json.Unmarshal([]byte(line), &rec); err != nil {
		t.Fatalf("log is not valid JSON: %v (%q)", err, line)
	}
	if rec["msg"] != "server started" {
		t.Fatalf("msg = %v, want server started", rec["msg"])
	}
	if rec["level"] != "INFO" {
		t.Fatalf("level = %v, want INFO", rec["level"])
	}
	if rec["addr"] != "127.0.0.1:8787" {
		t.Fatalf("addr = %v", rec["addr"])
	}
	if rec["port"] != float64(8787) {
		t.Fatalf("port = %v", rec["port"])
	}
}

// TestLoggerLevelFiltering 验证低于设定级别的日志会被丢弃。
func TestLoggerLevelFiltering(t *testing.T) {
	var buf bytes.Buffer
	logger := NewLogger(&buf, "warn")
	logger.Info("should be dropped")
	logger.Warn("kept warning")
	out := buf.String()
	if strings.Contains(out, "should be dropped") {
		t.Fatalf("info log should be filtered at warn level: %q", out)
	}
	if !strings.Contains(out, "kept warning") {
		t.Fatalf("warn log should be kept: %q", out)
	}
}

// TestParseLevel 验证级别文本解析与未知值回退。
func TestParseLevel(t *testing.T) {
	cases := map[string]slog.Level{
		"debug":   slog.LevelDebug,
		"WARN":    slog.LevelWarn,
		"warning": slog.LevelWarn,
		"error":   slog.LevelError,
		"unknown": slog.LevelInfo,
	}
	for in, want := range cases {
		if got := parseLevel(in); got != want {
			t.Fatalf("parseLevel(%q) = %s, want %s", in, got, want)
		}
	}
}

// /usage 处理器测试（翻译自 usage.test.ts）。
package handlers

import (
	"strings"
	"testing"
	"time"

	coreusage "github.com/linanwanttodo/TNT/internal/core/usage"
)

func TestUsageHandler(t *testing.T) {
	setup := func(t *testing.T) string {
		t.Helper()
		dir := t.TempDir()
		t.Setenv("TNT_USAGE_DIR", dir)
		return dir
	}

	t.Run("reports the local ledger with heatmap and session spend", func(t *testing.T) {
		dir := setup(t)
		coreusage.AppendUsageRecord(coreusage.UsageRecord{
			Timestamp:        time.Now().UnixMilli(),
			SessionID:        "session-one-12345",
			Model:            "claude-sonnet",
			InputTokens:      1200,
			OutputTokens:     300,
			CacheReadTokens:  0,
			CacheWriteTokens: 0,
			Cost:             0.5,
		}, coreusage.AppendUsageRecordOptions{Dir: dir})

		result := HandleUsage()
		for _, want := range []string{"Usage", "session-...", "claude-sonnet", "Daily activity", dir} {
			if !strings.Contains(result.Output, want) {
				t.Fatalf("output = %q, want %q", result.Output, want)
			}
		}
	})

	t.Run("shows an empty state before any usage exists", func(t *testing.T) {
		setup(t)
		result := HandleUsage()
		if !strings.Contains(result.Output, "No usage recorded yet") {
			t.Fatalf("output = %q", result.Output)
		}
	})
}

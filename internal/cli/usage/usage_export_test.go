// 用量导出 schema 的 parity 测试：窗口日桶、会话/模型明细与空账本。
// 来源：extensions/cli/src/usage/usageExport.test.ts
package usage

import (
	"testing"
	"time"

	coreusage "github.com/linanwanttodo/TNT/internal/core/usage"
)

func usageAt(day string, hour int) int64 {
	parsed, err := time.ParseInLocation("2006-01-02", day, time.Local)
	if err != nil {
		panic(err)
	}
	return parsed.Add(time.Duration(hour) * time.Hour).UnixMilli()
}

func usageRec() coreusage.UsageRecord {
	return coreusage.UsageRecord{
		Timestamp:        usageAt("2026-12-24", 12),
		SessionID:        "session-a",
		Model:            "claude-sonnet",
		InputTokens:      1000,
		OutputTokens:     500,
		CacheReadTokens:  100,
		CacheWriteTokens: 50,
		Cost:             0.42,
		Currency:         "USD",
	}
}

func TestBuildUsageExportMapsSummaryIntoDocumentedSchema(t *testing.T) {
	second := usageRec()
	second.Timestamp = usageAt("2026-12-23", 12)
	second.SessionID = "session-b"
	second.Estimated = true
	second.Cost = 0

	summary := coreusage.SummarizeUsage(
		[]coreusage.UsageRecord{usageRec(), second},
		coreusage.SummarizeUsageOptions{Now: usageAt("2026-12-24", 12), WindowDays: intPtr(30)},
	)
	exported := BuildUsageExport(summary)

	if exported.SchemaVersion != 1 {
		t.Fatalf("schemaVersion = %d, 期望 1", exported.SchemaVersion)
	}
	if exported.Currency != "USD" {
		t.Fatalf("currency = %q, 期望 USD", exported.Currency)
	}
	if exported.WindowDays != 30 {
		t.Fatalf("windowDays = %d, 期望 30", exported.WindowDays)
	}
	if len(exported.Days) != 30 {
		t.Fatalf("len(days) = %d, 期望 30", len(exported.Days))
	}
	day := exported.Days[29]
	wantDay := UsageExportDay{
		UsageExportBucket: UsageExportBucket{
			Requests:          1,
			InputTokens:       1000,
			OutputTokens:      500,
			CacheReadTokens:   100,
			CacheWriteTokens:  50,
			TotalTokens:       1500,
			CostUsd:           0.42,
			UnpricedRequests:  0,
			EstimatedRequests: 0,
		},
		Date: "2026-12-24",
	}
	if day != wantDay {
		t.Fatalf("days[29] = %+v, 期望 %+v", day, wantDay)
	}
	if exported.Days[28].EstimatedRequests != 1 {
		t.Fatalf("days[28].estimatedRequests = %d, 期望 1", exported.Days[28].EstimatedRequests)
	}
	if exported.Totals.Requests != 2 || exported.Totals.TotalTokens != 3000 || exported.Totals.EstimatedRequests != 1 {
		t.Fatalf("totals = %+v, 期望 requests=2 totalTokens=3000 estimatedRequests=1", exported.Totals)
	}
	if len(exported.Sessions) != 2 {
		t.Fatalf("len(sessions) = %d, 期望 2", len(exported.Sessions))
	}
	session := exported.Sessions[0]
	iso := time.UnixMilli(usageAt("2026-12-24", 12)).UTC().Format("2006-01-02T15:04:05.000Z")
	if session.SessionID != "session-a" || session.FirstUsedAt != iso || session.LastUsedAt != iso {
		t.Fatalf("sessions[0] = %+v, 期望 session-a/首末时间 %s", session, iso)
	}
	if len(session.Models) != 1 || session.Models[0].Model != "claude-sonnet" || session.Models[0].Requests != 1 {
		t.Fatalf("sessions[0].models = %+v, 期望 claude-sonnet x1", session.Models)
	}
	if exported.Models[0].Model != "claude-sonnet" || exported.Models[0].Requests != 2 {
		t.Fatalf("models[0] = %+v, 期望 claude-sonnet x2", exported.Models[0])
	}
}

func TestBuildUsageExportEmptyLedger(t *testing.T) {
	exported := BuildUsageExport(coreusage.SummarizeUsage(nil, coreusage.SummarizeUsageOptions{
		Now:        usageAt("2026-12-24", 12),
		WindowDays: intPtr(7),
	}))
	if len(exported.Days) != 7 {
		t.Fatalf("len(days) = %d, 期望 7", len(exported.Days))
	}
	if exported.Totals.Requests != 0 {
		t.Fatalf("totals.requests = %d, 期望 0", exported.Totals.Requests)
	}
	if len(exported.Sessions) != 0 {
		t.Fatalf("sessions = %v, 期望空", exported.Sessions)
	}
	if len(exported.Models) != 0 {
		t.Fatalf("models = %v, 期望空", exported.Models)
	}
}

func intPtr(value int) *int { return &value }

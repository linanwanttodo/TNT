// 用量导出的机器可读契约：把用量汇总映射为 `tnt usage --json` 的稳定 schema。
// 第三方客户端（ACP 应用、看板）读取该结构；删除字段或改变字段含义时需提升 schemaVersion。
//
// 来源：extensions/cli/src/usage/usageExport.ts
package usage

import (
	"time"

	coreusage "github.com/linanwanttodo/TNT/internal/core/usage"
)

// UsageExportBucket 是各维度共用的用量计数桶。
type UsageExportBucket struct {
	Requests          int     `json:"requests"`
	InputTokens       int     `json:"inputTokens"`
	OutputTokens      int     `json:"outputTokens"`
	CacheReadTokens   int     `json:"cacheReadTokens"`
	CacheWriteTokens  int     `json:"cacheWriteTokens"`
	TotalTokens       int     `json:"totalTokens"`
	CostUsd           float64 `json:"costUsd"`
	UnpricedRequests  int     `json:"unpricedRequests"`
	EstimatedRequests int     `json:"estimatedRequests"`
}

// UsageExportDay 是按自然日聚合的导出桶。
type UsageExportDay struct {
	UsageExportBucket
	Date string `json:"date"`
}

// UsageExportModel 是按模型聚合的导出桶。
type UsageExportModel struct {
	UsageExportBucket
	Model string `json:"model"`
}

// UsageExportSession 是按会话聚合的导出桶，附带首次/最近使用时间与模型明细。
type UsageExportSession struct {
	UsageExportBucket
	SessionID   string             `json:"sessionId"`
	FirstUsedAt string             `json:"firstUsedAt"`
	LastUsedAt  string             `json:"lastUsedAt"`
	Models      []UsageExportModel `json:"models"`
}

// UsageExport 是 buildUsageExport 的输出，字段与 JSON tag 与 TS 契约一致。
type UsageExport struct {
	SchemaVersion int                  `json:"schemaVersion"`
	GeneratedAt   string               `json:"generatedAt"`
	Currency      string               `json:"currency"`
	WindowDays    int                  `json:"windowDays"`
	Days          []UsageExportDay     `json:"days"`
	Totals        UsageExportBucket    `json:"totals"`
	Sessions      []UsageExportSession `json:"sessions"`
	Models        []UsageExportModel   `json:"models"`
}

// bucketOf 把内部汇总桶投影到导出契约：cost 字段对外命名为 costUsd。
func bucketOf(totals coreusage.UsageTotals) UsageExportBucket {
	return UsageExportBucket{
		Requests:          totals.Requests,
		InputTokens:       totals.InputTokens,
		OutputTokens:      totals.OutputTokens,
		CacheReadTokens:   totals.CacheReadTokens,
		CacheWriteTokens:  totals.CacheWriteTokens,
		TotalTokens:       totals.TotalTokens,
		CostUsd:           totals.Cost,
		UnpricedRequests:  totals.UnpricedRequests,
		EstimatedRequests: totals.EstimatedRequests,
	}
}

func modelOf(model coreusage.UsageByModel) UsageExportModel {
	return UsageExportModel{Model: model.Model, UsageExportBucket: bucketOf(model.UsageTotals)}
}

func dayOf(point coreusage.UsageDaily) UsageExportDay {
	return UsageExportDay{Date: point.Day, UsageExportBucket: bucketOf(point.UsageTotals)}
}

// isoMillis 复刻 JS 的 Date#toISOString：UTC、毫秒精度、以 Z 结尾。
func isoMillis(timestamp int64) string {
	return time.UnixMilli(timestamp).UTC().Format("2006-01-02T15:04:05.000") + "Z"
}

func sessionOf(session coreusage.UsageBySession) UsageExportSession {
	models := make([]UsageExportModel, 0, len(session.Models))
	for _, model := range session.Models {
		models = append(models, modelOf(model))
	}
	return UsageExportSession{
		UsageExportBucket: bucketOf(session.UsageTotals),
		SessionID:         session.SessionID,
		FirstUsedAt:       isoMillis(session.FirstUsedAt),
		LastUsedAt:        isoMillis(session.LastUsedAt),
		Models:            models,
	}
}

// BuildUsageExport 把用量汇总转换为 `tnt usage --json` 的导出结构。
func BuildUsageExport(summary coreusage.UsageSummary) UsageExport {
	days := make([]UsageExportDay, 0, len(summary.Daily))
	for _, point := range summary.Daily {
		days = append(days, dayOf(point))
	}
	sessions := make([]UsageExportSession, 0, len(summary.Sessions))
	for _, session := range summary.Sessions {
		sessions = append(sessions, sessionOf(session))
	}
	models := make([]UsageExportModel, 0, len(summary.Models))
	for _, model := range summary.Models {
		models = append(models, modelOf(model))
	}
	return UsageExport{
		SchemaVersion: 1,
		GeneratedAt:   isoMillis(summary.GeneratedAt),
		Currency:      summary.Currency,
		WindowDays:    len(summary.Daily),
		Days:          days,
		Totals:        bucketOf(summary.Totals),
		Sessions:      sessions,
		Models:        models,
	}
}

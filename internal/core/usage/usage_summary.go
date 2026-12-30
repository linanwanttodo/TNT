// 用量账本的记录模型与汇总逻辑：按本地日、模型、会话聚合请求，并计算活跃天数与连续天数。
// CLI 与 IDE 设置页读同一份本地历史，所以这里的字段名与 JSON 结构就是两端的契约。
//
// 来源：core/usage/usageSummary.ts
package usage

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
)

// UsageRecord 是一次已记录模型请求的账本条目（JSONL 的一行）。
type UsageRecord struct {
	Timestamp        int64   `json:"timestamp"`
	SessionID        string  `json:"sessionId"`
	Model            string  `json:"model"`
	InputTokens      int     `json:"inputTokens"`
	OutputTokens     int     `json:"outputTokens"`
	CacheReadTokens  int     `json:"cacheReadTokens"`
	CacheWriteTokens int     `json:"cacheWriteTokens"`
	Cost             float64 `json:"cost"`
	// Currency 是 cost 的 ISO 4217 货币代码；模型价格以美元计。
	Currency string `json:"currency,omitempty"`
	// Estimated 为 true 表示花费是估算值（无提供方 usage 或无模型价格）。
	Estimated bool `json:"estimated,omitempty"`
	Unpriced  bool `json:"unpriced,omitempty"`
}

// UsageTotals 是一组请求的累计用量。
type UsageTotals struct {
	InputTokens       int     `json:"inputTokens"`
	OutputTokens      int     `json:"outputTokens"`
	CacheReadTokens   int     `json:"cacheReadTokens"`
	CacheWriteTokens  int     `json:"cacheWriteTokens"`
	TotalTokens       int     `json:"totalTokens"`
	Cost              float64 `json:"cost"`
	Requests          int     `json:"requests"`
	UnpricedRequests  int     `json:"unpricedRequests"`
	EstimatedRequests int     `json:"estimatedRequests"`
}

// UsageDaily 是某个本地日期（YYYY-MM-DD）的用量。
type UsageDaily struct {
	Day string `json:"day"`
	UsageTotals
}

// UsageByModel 是某个模型的用量。
type UsageByModel struct {
	Model string `json:"model"`
	UsageTotals
}

// UsageBySession 是某个会话的用量，附带首末使用时间与模型明细。
type UsageBySession struct {
	SessionID   string         `json:"sessionId"`
	FirstUsedAt int64          `json:"firstUsedAt"`
	LastUsedAt  int64          `json:"lastUsedAt"`
	Models      []UsageByModel `json:"models"`
	UsageTotals
}

// UsageSummary 是各界面渲染的完整用量汇总。
type UsageSummary struct {
	GeneratedAt int64  `json:"generatedAt"`
	Currency    string `json:"currency"`
	Today       string `json:"today"`
	FirstDay    string `json:"firstDay"`
	// Daily 是连续窗口（从旧到新），无用量的日期补零。
	Daily         []UsageDaily     `json:"daily"`
	Sessions      []UsageBySession `json:"sessions"`
	Models        []UsageByModel   `json:"models"`
	Totals        UsageTotals      `json:"totals"`
	ActiveDays    int              `json:"activeDays"`
	CurrentStreak int              `json:"currentStreak"`
	LongestStreak int              `json:"longestStreak"`
}

// UsageWindowDays 是热力图窗口：53 周，每周一列，再加当天。
const UsageWindowDays = 371

const unknownUsageModel = "unknown"

// EmptyUsageTotals 返回全零的用量桶。
func EmptyUsageTotals() UsageTotals {
	return UsageTotals{}
}

// finiteNonNegativeFloat 与 TS 的 finiteNonNegative 一致：非正数或非有限值按 0 计。
func finiteNonNegativeFloat(value float64) float64 {
	if math.IsNaN(value) || math.IsInf(value, 0) || value <= 0 {
		return 0
	}
	return value
}

func finiteNonNegativeInt(value int) int {
	if value <= 0 {
		return 0
	}
	return value
}

// LocalDayKey 返回本地日历日键（YYYY-MM-DD）；同一时区的请求按本地午夜切日。
func LocalDayKey(timestamp int64) string {
	date := time.UnixMilli(timestamp).Local()
	return fmt.Sprintf("%04d-%02d-%02d", date.Year(), int(date.Month()), date.Day())
}

// ShiftDay 在 YYYY-MM-DD 日键上做本地历法加减，避免时区漂移。
func ShiftDay(day string, delta int) string {
	year, month, date := parseDayKey(day)
	shifted := time.Date(year, time.Month(month), date+delta, 0, 0, 0, 0, time.Local)
	return LocalDayKey(shifted.UnixMilli())
}

// parseDayKey 解析 YYYY-MM-DD；格式不对时返回零值日期（与 JS Number(undefined) 的容错一致）。
func parseDayKey(day string) (int, int, int) {
	parts := strings.Split(day, "-")
	if len(parts) != 3 {
		return 0, 0, 0
	}
	var year, month, date int
	if _, err := fmt.Sscanf(day, "%d-%d-%d", &year, &month, &date); err != nil {
		return 0, 0, 0
	}
	return year, month, date
}

// UsageDayRange 返回以 now 所在日为最后一天的连续日键（从旧到新）。
func UsageDayRange(now int64, days int) []string {
	count := days
	if count < 1 {
		count = 1
	}
	today := LocalDayKey(now)
	dayRange := make([]string, 0, count)
	for offset := count - 1; offset >= 0; offset-- {
		dayRange = append(dayRange, ShiftDay(today, -offset))
	}
	return dayRange
}

func addRecord(bucket *UsageTotals, record UsageRecord) {
	input := finiteNonNegativeInt(record.InputTokens)
	output := finiteNonNegativeInt(record.OutputTokens)
	bucket.InputTokens += input
	bucket.OutputTokens += output
	bucket.CacheReadTokens += finiteNonNegativeInt(record.CacheReadTokens)
	bucket.CacheWriteTokens += finiteNonNegativeInt(record.CacheWriteTokens)
	bucket.TotalTokens += input + output
	bucket.Cost += finiteNonNegativeFloat(record.Cost)
	bucket.Requests++
	if record.Unpriced {
		bucket.UnpricedRequests++
	}
	if record.Estimated {
		bucket.EstimatedRequests++
	}
}

// SumUsageTotals 把若干用量桶逐项相加。
func SumUsageTotals(items []UsageTotals) UsageTotals {
	total := EmptyUsageTotals()
	for _, item := range items {
		total.InputTokens += finiteNonNegativeInt(item.InputTokens)
		total.OutputTokens += finiteNonNegativeInt(item.OutputTokens)
		total.CacheReadTokens += finiteNonNegativeInt(item.CacheReadTokens)
		total.CacheWriteTokens += finiteNonNegativeInt(item.CacheWriteTokens)
		total.TotalTokens += finiteNonNegativeInt(item.TotalTokens)
		total.Cost += finiteNonNegativeFloat(item.Cost)
		total.Requests += finiteNonNegativeInt(item.Requests)
		total.UnpricedRequests += finiteNonNegativeInt(item.UnpricedRequests)
		total.EstimatedRequests += finiteNonNegativeInt(item.EstimatedRequests)
	}
	return total
}

// compareUsage 按花费降序、token 数降序排序（与 TS 的 compareUsage 一致）。
func compareUsage(aCost float64, aTokens int, bCost float64, bTokens int) int {
	if bCost != aCost {
		if bCost > aCost {
			return 1
		}
		return -1
	}
	if bTokens > aTokens {
		return 1
	}
	if bTokens < aTokens {
		return -1
	}
	return 0
}

func streakLengths(active []bool) (current, longest int) {
	run := 0
	for _, day := range active {
		if day {
			run++
		} else {
			run = 0
		}
		if run > longest {
			longest = run
		}
	}
	for index := len(active) - 1; index >= 0; index-- {
		if !active[index] {
			break
		}
		current++
	}
	return current, longest
}

// SummarizeUsageOptions 是汇总选项；WindowDays 为 nil 时使用 UsageWindowDays。
type SummarizeUsageOptions struct {
	Now        int64
	WindowDays *int
}

type sessionAccumulator struct {
	session   UsageBySession
	modelMap  map[string]*UsageByModel
	modelKeys []string
}

// SummarizeUsage 在窗口内按日、模型、会话聚合记录并计算连续使用天数。
func SummarizeUsage(records []UsageRecord, options SummarizeUsageOptions) UsageSummary {
	windowDays := UsageWindowDays
	if options.WindowDays != nil {
		windowDays = *options.WindowDays
	}
	if windowDays < 1 {
		windowDays = 1
	}
	days := UsageDayRange(options.Now, windowDays)
	firstDay := days[0]
	today := days[len(days)-1]

	daily := make([]UsageDaily, len(days))
	dailyIndex := make(map[string]int, len(days))
	for i, day := range days {
		daily[i] = UsageDaily{Day: day, UsageTotals: EmptyUsageTotals()}
		dailyIndex[day] = i
	}

	modelMap := map[string]*UsageByModel{}
	modelKeys := []string{}
	sessionMap := map[string]*sessionAccumulator{}
	sessionKeys := []string{}
	totals := EmptyUsageTotals()

	for _, record := range records {
		day := LocalDayKey(record.Timestamp)
		index, ok := dailyIndex[day]
		if !ok || day < firstDay || day > today {
			continue
		}

		addRecord(&daily[index].UsageTotals, record)
		addRecord(&totals, record)

		model := record.Model
		if model == "" {
			model = unknownUsageModel
		}
		modelUsage, ok := modelMap[model]
		if !ok {
			modelUsage = &UsageByModel{Model: model, UsageTotals: EmptyUsageTotals()}
			modelMap[model] = modelUsage
			modelKeys = append(modelKeys, model)
		}
		addRecord(&modelUsage.UsageTotals, record)

		sessionID := record.SessionID
		session, ok := sessionMap[sessionID]
		if !ok {
			session = &sessionAccumulator{
				session: UsageBySession{
					SessionID:   sessionID,
					FirstUsedAt: record.Timestamp,
					LastUsedAt:  record.Timestamp,
					Models:      []UsageByModel{},
					UsageTotals: EmptyUsageTotals(),
				},
				modelMap: map[string]*UsageByModel{},
			}
			sessionMap[sessionID] = session
			sessionKeys = append(sessionKeys, sessionID)
		}
		addRecord(&session.session.UsageTotals, record)
		if record.Timestamp < session.session.FirstUsedAt {
			session.session.FirstUsedAt = record.Timestamp
		}
		if record.Timestamp > session.session.LastUsedAt {
			session.session.LastUsedAt = record.Timestamp
		}
		sessionModel, ok := session.modelMap[model]
		if !ok {
			sessionModel = &UsageByModel{Model: model, UsageTotals: EmptyUsageTotals()}
			session.modelMap[model] = sessionModel
			session.modelKeys = append(session.modelKeys, model)
		}
		addRecord(&sessionModel.UsageTotals, record)
	}

	sessions := make([]UsageBySession, 0, len(sessionKeys))
	for _, key := range sessionKeys {
		acc := sessionMap[key]
		perSession := make([]UsageByModel, 0, len(acc.modelKeys))
		for _, modelKey := range acc.modelKeys {
			perSession = append(perSession, *acc.modelMap[modelKey])
		}
		sort.SliceStable(perSession, func(i, j int) bool {
			cmp := compareUsage(perSession[i].Cost, perSession[i].TotalTokens, perSession[j].Cost, perSession[j].TotalTokens)
			if cmp != 0 {
				return cmp < 0
			}
			return perSession[i].Model < perSession[j].Model
		})
		session := acc.session
		session.Models = perSession
		sessions = append(sessions, session)
	}
	sort.SliceStable(sessions, func(i, j int) bool {
		cmp := compareUsage(sessions[i].Cost, sessions[i].TotalTokens, sessions[j].Cost, sessions[j].TotalTokens)
		if cmp != 0 {
			return cmp < 0
		}
		return sessions[i].SessionID < sessions[j].SessionID
	})

	models := make([]UsageByModel, 0, len(modelKeys))
	for _, key := range modelKeys {
		models = append(models, *modelMap[key])
	}
	sort.SliceStable(models, func(i, j int) bool {
		cmp := compareUsage(models[i].Cost, models[i].TotalTokens, models[j].Cost, models[j].TotalTokens)
		if cmp != 0 {
			return cmp < 0
		}
		return models[i].Model < models[j].Model
	})

	active := make([]bool, len(daily))
	activeDays := 0
	for i, point := range daily {
		if point.Requests > 0 {
			active[i] = true
			activeDays++
		}
	}
	currentStreak, longestStreak := streakLengths(active)

	return UsageSummary{
		GeneratedAt:   options.Now,
		Currency:      "USD",
		Today:         today,
		FirstDay:      firstDay,
		Daily:         daily,
		Sessions:      sessions,
		Models:        models,
		Totals:        totals,
		ActiveDays:    activeDays,
		CurrentStreak: currentStreak,
		LongestStreak: longestStreak,
	}
}

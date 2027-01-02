// 用量报告的纯文本渲染：窗口汇总、日历热力图、统计表、每日柱状图与会话/模型排行。
// 供 `tnt usage` 与交互式用量界面共用，文案全部走 i18n。
//
// 来源：extensions/cli/src/usage/usageReport.ts
package usage

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
	coresession "github.com/linanwanttodo/TNT/internal/core/session"
	coreusage "github.com/linanwanttodo/TNT/internal/core/usage"
)

// UsageHeatmapGlyphs 是热力图 0..4 级对应的 ASCII 字形。
var UsageHeatmapGlyphs = []string{" ", ".", ":", "+", "#"}

const (
	maxSessionRows  = 10
	maxModelRows    = 10
	maxHeatmapWeeks = 53
	barRows         = 6
)

// HeatmapLevel 把某天的 token 数映射到 0..4 的强度等级。
func HeatmapLevel(value, max int) int {
	if value <= 0 || max <= 0 {
		return 0
	}
	ratio := float64(value) / float64(max)
	switch {
	case ratio >= 0.75:
		return 4
	case ratio >= 0.5:
		return 3
	case ratio >= 0.25:
		return 2
	default:
		return 1
	}
}

// HeatmapGrid 是周一开头、每列一周的日历网格；未来日期为 nil。
type HeatmapGrid struct {
	Columns  [][]*coreusage.UsageDaily
	StartDay string
	EndDay   string
}

// BuildHeatmapGrid 生成以 today 结尾、按周分列的热力图网格。
func BuildHeatmapGrid(daily []coreusage.UsageDaily, today string, weeks int) HeatmapGrid {
	byDay := make(map[string]*coreusage.UsageDaily, len(daily))
	for index := range daily {
		byDay[daily[index].Day] = &daily[index]
	}
	year, month, date := parseDayKey(today)
	// JS getDay() 里周日是 0；这里换算成周一到周日 0..6。
	weekday := (int(time.Date(year, time.Month(month), date, 0, 0, 0, 0, time.Local).Weekday()) + 6) % 7
	firstMonday := coreusage.ShiftDay(today, -weekday-(weeks-1)*7)
	columns := make([][]*coreusage.UsageDaily, 0, weeks)
	for column := 0; column < weeks; column++ {
		rows := make([]*coreusage.UsageDaily, 0, 7)
		for row := 0; row < 7; row++ {
			day := coreusage.ShiftDay(firstMonday, column*7+row)
			if day > today {
				rows = append(rows, nil)
			} else {
				rows = append(rows, byDay[day])
			}
		}
		columns = append(columns, rows)
	}
	return HeatmapGrid{Columns: columns, StartDay: firstMonday, EndDay: today}
}

// parseDayKey 解析 YYYY-MM-DD；解析失败返回零值，调用方只用于日历定位。
func parseDayKey(day string) (int, int, int) {
	var year, month, date int
	_, _ = fmt.Sscanf(day, "%d-%d-%d", &year, &month, &date)
	return year, month, date
}

// displayWidth 按 TS 的规则估算显示宽度：CJK 及以上的码点算 2，其余算 1。
func displayWidth(text string) int {
	width := 0
	for _, r := range text {
		if r >= 0x2e80 {
			width += 2
		} else {
			width++
		}
	}
	return width
}

func padToWidth(text string, width int, right bool) string {
	padding := strings.Repeat(" ", max(0, width-displayWidth(text)))
	if right {
		return padding + text
	}
	return text + padding
}

func renderTable(headers []string, rows [][]string, rightAligned []bool) []string {
	widths := make([]int, len(headers))
	for index, header := range headers {
		widths[index] = displayWidth(header)
		for _, row := range rows {
			if index < len(row) {
				widths[index] = max(widths[index], displayWidth(row[index]))
			}
		}
	}
	formatRow := func(cells []string) string {
		parts := make([]string, len(cells))
		for index, cell := range cells {
			parts[index] = padToWidth(cell, widths[index], rightAligned[index])
		}
		return strings.TrimRightFunc(strings.Join(parts, "  "), unicode.IsSpace)
	}
	lines := make([]string, 0, len(rows)+1)
	lines = append(lines, formatRow(headers))
	for _, row := range rows {
		lines = append(lines, formatRow(row))
	}
	return lines
}

func sessionDisplayName(sessionID string) string {
	if title := coresession.SessionTitleByID(sessionID); title != "" {
		prefix := coresession.SessionIDPrefix(sessionID)
		if prefix != "" {
			return title + " (" + prefix + ")"
		}
		return title
	}
	return shortSessionID(sessionID)
}

func shortSessionID(sessionID string) string {
	if sessionID == "" {
		return i18n.T("usage.unknownSession", nil)
	}
	runes := []rune(sessionID)
	if len(runes) > 8 {
		return string(runes[:8]) + "..."
	}
	return sessionID
}

func windowLine(summary coreusage.UsageSummary, days int) string {
	count := min(days, len(summary.Daily))
	window := summary.Daily[len(summary.Daily)-count:]
	buckets := make([]coreusage.UsageTotals, len(window))
	for index := range window {
		buckets[index] = window[index].UsageTotals
	}
	totals := coreusage.SumUsageTotals(buckets)
	unpriced := ""
	if totals.UnpricedRequests > 0 {
		unpriced = i18n.T("usage.unpricedInline", map[string]any{"count": totals.UnpricedRequests})
	}
	return i18n.T("usage.windowLine", map[string]any{
		"days":     days,
		"tokens":   coreusage.FormatUsageTokens(float64(totals.TotalTokens)),
		"cost":     coreusage.FormatUsageCost(totals.Cost),
		"requests": totals.Requests,
		"unpriced": unpriced,
	})
}

// UsageReportOptions 是报告渲染的可选配置；Width <= 0 时使用默认宽度 80。
type UsageReportOptions struct {
	Width     int
	LedgerDir string
}

func reportWidth(width int) int {
	if width <= 0 {
		width = 80
	}
	return max(40, width)
}

func heatmapWeeks(summary coreusage.UsageSummary, width int) int {
	return min(maxHeatmapWeeks, max(8, width/2), max(1, len(summary.Daily)/7))
}

func heatmapMaxTokens(daily []coreusage.UsageDaily) int {
	maxTokens := 0
	for _, point := range daily {
		maxTokens = max(maxTokens, point.TotalTokens)
	}
	return maxTokens
}

// appendHeatmap 把热力图标题、7 行字形与图例追加到 lines。
func appendHeatmap(lines []string, summary coreusage.UsageSummary, width int) []string {
	weeks := heatmapWeeks(summary, width)
	grid := BuildHeatmapGrid(summary.Daily, summary.Today, weeks)
	maxTokens := heatmapMaxTokens(summary.Daily)
	lines = append(lines, i18n.T("usage.heatmapTitle", map[string]any{
		"weeks": weeks,
		"from":  grid.StartDay,
		"to":    grid.EndDay,
	}))
	for row := 0; row < 7; row++ {
		glyphs := make([]string, 0, len(grid.Columns))
		for _, column := range grid.Columns {
			level := 0
			if column[row] != nil {
				level = HeatmapLevel(column[row].TotalTokens, maxTokens)
			}
			glyphs = append(glyphs, UsageHeatmapGlyphs[level])
		}
		text := strings.TrimRightFunc(strings.Join(glyphs, " "), unicode.IsSpace)
		lines = append(lines, text)
	}
	return append(lines,
		i18n.T("usage.heatmapLegend", map[string]any{"glyphs": strings.Join(UsageHeatmapGlyphs[1:], " ")}),
		i18n.T("usage.heatmapCaption", nil),
		"",
	)
}

func busiestDay(daily []coreusage.UsageDaily) *coreusage.UsageDaily {
	var best *coreusage.UsageDaily
	for index := range daily {
		day := &daily[index]
		bestTokens := 0
		if best != nil {
			bestTokens = best.TotalTokens
		}
		if day.TotalTokens > bestTokens {
			best = day
		}
	}
	return best
}

func truncateModel(model string) string {
	runes := []rune(model)
	if len(runes) > 36 {
		return string(runes[:33]) + "..."
	}
	return model
}

// appendStats 追加统计表与尾部空行。
func appendStats(lines []string, summary coreusage.UsageSummary) []string {
	longest, current := UsageStreaks(summary.Daily, summary.Today)
	activeDay := busiestDay(summary.Daily)
	topModel := "-"
	if len(summary.Models) > 0 {
		topModel = summary.Models[0].Model
	}
	busiest := "-"
	if activeDay != nil && activeDay.TotalTokens > 0 {
		busiest = fmt.Sprintf("%s (%s)", activeDay.Day, coreusage.FormatUsageTokens(float64(activeDay.TotalTokens)))
	}
	headers := []string{
		i18n.T("usage.table.metric", nil),
		i18n.T("usage.table.value", nil),
		i18n.T("usage.table.metric", nil),
		i18n.T("usage.table.value", nil),
	}
	rows := [][]string{
		{
			i18n.T("usage.stats.topModel", nil),
			topModel,
			i18n.T("usage.stats.totalTokens", nil),
			coreusage.FormatUsageTokens(float64(summary.Totals.TotalTokens)),
		},
		{
			i18n.T("usage.stats.requests", nil),
			strconv.Itoa(summary.Totals.Requests),
			i18n.T("usage.stats.activeDays", nil),
			fmt.Sprintf("%d / %d", summary.ActiveDays, len(summary.Daily)),
		},
		{
			i18n.T("usage.stats.longestStreak", nil),
			strconv.Itoa(longest),
			i18n.T("usage.stats.currentStreak", nil),
			strconv.Itoa(current),
		},
		{
			i18n.T("usage.stats.busiestDay", nil),
			busiest,
			i18n.T("usage.stats.window", nil),
			fmt.Sprintf("%s → %s", summary.FirstDay, summary.Today),
		},
	}
	lines = append(lines, i18n.T("usage.statsTitle", nil))
	lines = append(lines, renderTable(headers, rows, []bool{false, true, false, true})...)
	return append(lines, "")
}

// sessionTableLines 生成会话表（标题 + 表格），不含「还有 N 个会话」提示。
func sessionTableLines(summary coreusage.UsageSummary) []string {
	shown := min(len(summary.Sessions), maxSessionRows)
	rows := make([][]string, 0, shown)
	for _, session := range summary.Sessions[:shown] {
		rows = append(rows, []string{
			sessionDisplayName(session.SessionID),
			strconv.Itoa(session.Requests),
			coreusage.FormatUsageTokens(float64(session.TotalTokens)),
			coreusage.FormatUsageCost(session.Cost),
		})
	}
	lines := []string{i18n.T("usage.sessionsTitle", map[string]any{
		"shown": shown,
		"total": len(summary.Sessions),
	})}
	return append(lines, renderTable(
		[]string{
			i18n.T("usage.table.session", nil),
			i18n.T("usage.table.requests", nil),
			i18n.T("usage.table.tokens", nil),
			i18n.T("usage.table.cost", nil),
		},
		rows,
		[]bool{false, true, true, true},
	)...)
}

// appendSessionTable 追加会话表与「还有 N 个会话」提示。
func appendSessionTable(lines []string, summary coreusage.UsageSummary) []string {
	lines = append(lines, sessionTableLines(summary)...)
	shown := min(len(summary.Sessions), maxSessionRows)
	if len(summary.Sessions) > shown {
		lines = append(lines, i18n.T("usage.moreSessions", map[string]any{"count": len(summary.Sessions) - shown}))
	}
	return lines
}

// modelTableLines 生成模型表（标题 + 表格），不含「还有 N 个模型」提示。
func modelTableLines(summary coreusage.UsageSummary) []string {
	shown := min(len(summary.Models), maxModelRows)
	rows := make([][]string, 0, shown)
	for _, model := range summary.Models[:shown] {
		rows = append(rows, []string{
			truncateModel(model.Model),
			strconv.Itoa(model.Requests),
			coreusage.FormatUsageTokens(float64(model.TotalTokens)),
			coreusage.FormatUsageCost(model.Cost),
		})
	}
	lines := []string{i18n.T("usage.modelsTitle", nil)}
	return append(lines, renderTable(
		[]string{
			i18n.T("usage.table.model", nil),
			i18n.T("usage.table.requests", nil),
			i18n.T("usage.table.tokens", nil),
			i18n.T("usage.table.cost", nil),
		},
		rows,
		[]bool{false, true, true, true},
	)...)
}

// appendModelTable 追加模型表与「还有 N 个模型」提示。
func appendModelTable(lines []string, summary coreusage.UsageSummary) []string {
	lines = append(lines, modelTableLines(summary)...)
	shown := min(len(summary.Models), maxModelRows)
	if len(summary.Models) > shown {
		lines = append(lines, i18n.T("usage.moreModels", map[string]any{"count": len(summary.Models) - shown}))
	}
	return lines
}

// RenderUsageReport 渲染完整用量报告（标题、窗口、热力图、统计、柱状图、会话与模型表）。
func RenderUsageReport(summary coreusage.UsageSummary, options UsageReportOptions) []string {
	width := reportWidth(options.Width)
	lines := []string{i18n.T("usage.title", nil), ""}

	if summary.Totals.Requests == 0 {
		lines = append(lines, i18n.T("usage.empty", nil))
		if options.LedgerDir != "" {
			lines = append(lines, i18n.T("usage.localNote", map[string]any{"path": options.LedgerDir}))
		}
		return lines
	}

	lines = append(lines, windowLine(summary, 7), windowLine(summary, 30), "")
	lines = appendHeatmap(lines, summary, width)
	lines = appendStats(lines, summary)
	lines = append(lines, i18n.T("usage.dailyBarsTitle", nil))
	lines = append(lines, RenderDailyBars(summary.Daily, width)...)
	lines = append(lines, "")

	lines = appendSessionTable(lines, summary)
	lines = append(lines, "")
	lines = appendModelTable(lines, summary)

	if summary.Totals.UnpricedRequests > 0 {
		lines = append(lines, "", i18n.T("usage.unpricedNote", map[string]any{"count": summary.Totals.UnpricedRequests}))
	}
	if options.LedgerDir != "" {
		lines = append(lines, "", i18n.T("usage.localNote", map[string]any{"path": options.LedgerDir}))
	}
	return lines
}

// UsageStreaks 返回最长与当前连续有记录的天数。
func UsageStreaks(daily []coreusage.UsageDaily, today string) (longest, current int) {
	run := 0
	for _, day := range daily {
		if day.TotalTokens > 0 || day.Requests > 0 {
			run++
			longest = max(longest, run)
		} else {
			run = 0
		}
	}
	for index := len(daily) - 1; index >= 0; index-- {
		day := daily[index]
		if day.Day > today {
			continue
		}
		if day.TotalTokens > 0 || day.Requests > 0 {
			current++
		} else {
			break
		}
	}
	return longest, current
}

// RenderDailyBars 渲染按最忙一天缩放的每日 token 柱状图（6 行 + 日期轴）。
func RenderDailyBars(daily []coreusage.UsageDaily, width int) []string {
	usable := max(10, width-8)
	days := daily
	if len(days) > usable {
		days = days[len(days)-usable:]
	}
	if len(days) == 0 {
		return []string{""}
	}
	maxTokens := 1
	for _, day := range days {
		maxTokens = max(maxTokens, day.TotalTokens)
	}
	rows := make([]string, 0, barRows+1)
	for level := barRows; level >= 1; level-- {
		threshold := float64(maxTokens*level) / float64(barRows)
		var label string
		switch level {
		case barRows:
			label = coreusage.FormatUsageTokens(float64(maxTokens))
		case 1:
			label = "0"
		default:
			label = coreusage.FormatUsageTokens(math.Round(threshold))
		}
		cells := make([]string, 0, len(days))
		for _, day := range days {
			if float64(day.TotalTokens) >= threshold {
				cells = append(cells, "#")
			} else {
				cells = append(cells, " ")
			}
		}
		prefix := "      "
		if level == 1 || level == barRows {
			prefix = padStart(label, 6)
		}
		rows = append(rows, prefix+" "+strings.Join(cells, ""))
	}
	// 日期标签宽 5 格但相邻天可能只隔 1 格，所以逐格排版：只在连续 5 格空白时落标签，
	// 最后一个标签贴右边缘，保证轴行与柱体等宽，不会溢出。
	axisCells := make([]string, len(days))
	for index := range axisCells {
		axisCells[index] = " "
	}
	step := max(1, len(days)/3)
	for index := 0; index < len(days); index++ {
		if index != 0 && index != len(days)-1 && index%step != 0 {
			continue
		}
		label := strings.Replace(daySlice(days[index].Day, 5), "-", "/", 1)
		labelRunes := []rune(label)
		at := index
		if index == len(days)-1 {
			at = max(0, len(days)-len(labelRunes))
		}
		free := at+len(labelRunes) <= len(axisCells)
		if free {
			for _, cell := range axisCells[at : at+len(labelRunes)] {
				if cell != " " {
					free = false
					break
				}
			}
		}
		if !free {
			continue
		}
		for offset, r := range labelRunes {
			axisCells[at+offset] = string(r)
		}
	}
	rows = append(rows, "       "+strings.Join(axisCells, ""))
	return rows
}

// daySlice 等价于 JS 的 String#slice(start)：按码点切片，越界返回空串。
func daySlice(text string, start int) string {
	runes := []rune(text)
	if start >= len(runes) {
		return ""
	}
	return string(runes[start:])
}

// padStart 等价于 JS 的 String#padStart(width, " ")。
func padStart(text string, width int) string {
	length := utf8.RuneCountInString(text)
	if length >= width {
		return text
	}
	return strings.Repeat(" ", width-length) + text
}

// UsageTabs 是交互式用量界面分页的数据：概览、模型、会话。
type UsageTabs struct {
	Overview []string
	Models   []string
	Sessions []string
}

// RenderUsageTabs 把与 RenderUsageReport 相同的数据拆成交互界面展示的三个分页。
func RenderUsageTabs(summary coreusage.UsageSummary, options UsageReportOptions) UsageTabs {
	width := reportWidth(options.Width)
	overview := []string{}

	if summary.Totals.Requests == 0 {
		overview = append(overview, i18n.T("usage.empty", nil))
		return UsageTabs{Overview: overview, Models: []string{}, Sessions: []string{}}
	}

	overview = append(overview, windowLine(summary, 7), windowLine(summary, 30), "")
	overview = appendHeatmap(overview, summary, width)
	overview = appendStats(overview, summary)
	overview = append(overview, i18n.T("usage.dailyBarsTitle", nil))
	overview = append(overview, RenderDailyBars(summary.Daily, width)...)

	models := modelTableLines(summary)
	sessions := sessionTableLines(summary)
	return UsageTabs{Overview: overview, Models: models, Sessions: sessions}
}

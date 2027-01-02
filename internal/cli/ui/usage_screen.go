// 全屏用量面板：头条数字 + 每日用量方块柱状图（带坐标刻度）、模型用量表
// （彩色圆点 + 右对齐数值 + 占比）、当前会话花费、上下文分布与额度查询，
// 五个页签共用一页翻页与额度排序。
//
// 来源：extensions/cli/src/ui/UsageScreen.tsx
package ui

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/linanwanttodo/TNT/internal/cli/ui/theme"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	coresession "github.com/linanwanttodo/TNT/internal/core/session"
	coreusage "github.com/linanwanttodo/TNT/internal/core/usage"
)

// UsageTab 是页签 id。
type UsageTab string

const (
	UsageTabOverview UsageTab = "overview"
	UsageTabModels   UsageTab = "models"
	UsageTabSession  UsageTab = "session"
	UsageTabContext  UsageTab = "context"
	UsageTabQuota    UsageTab = "quota"
)

var usageTabs = []UsageTab{
	UsageTabOverview,
	UsageTabModels,
	UsageTabSession,
	UsageTabContext,
	UsageTabQuota,
}

// usageChartRows 是柱状图高度，每格再分八级方块（▁▂▃▄▅▆▇█）。
const usageChartRows = 5

// usageBarGlyphs 是柱状图 0..8 级的方块字符，0 级留空。
var usageBarGlyphs = []rune{' ', '▁', '▂', '▃', '▄', '▅', '▆', '▇', '█'}

// QuotaLine 是一行额度信息（对应 core/quota/providers.ts 的 QuotaLine）。
type QuotaLine struct {
	Provider  string
	Label     string
	Value     string
	Detail    string
	Status    string
	Remaining *float64
	Sort      *int
}

// UsageScreenOptions 注入数据与回调。
type UsageScreenOptions struct {
	OnCancel    func()
	Columns     func() int
	LoadSummary func() coreusage.UsageSummary
	LoadSession func() []string
	LoadContext func() []string
	QuotaOrder  []string
}

// UsageScreen 是用量面板模型。
type UsageScreen struct {
	opts      UsageScreenOptions
	tabIndex  int
	page      int
	quota     []QuotaLine
	quotaSet  bool
	quotaSort string

	tabSpans    []TabSpan
	tabRow      int
	contentLeft int
}

// NewUsageScreen 创建面板并生成首屏内容。
func NewUsageScreen(opts UsageScreenOptions) *UsageScreen {
	if opts.Columns == nil {
		opts.Columns = func() int { return 80 }
	}
	return &UsageScreen{opts: opts, quotaSort: "default"}
}

func (u *UsageScreen) width() int {
	w := u.opts.Columns() - 6
	if w < 40 {
		w = 40
	}
	return w
}

// SetQuota 写入异步查询到的额度行。
func (u *UsageScreen) SetQuota(lines []QuotaLine) {
	u.quota = lines
	u.quotaSet = true
}

func usageSortLabel(mode string) string {
	switch mode {
	case "name":
		return i18n.T("usage.quota.sortName", nil)
	case "balance":
		return i18n.T("usage.quota.sortBalance", nil)
	default:
		return i18n.T("usage.quota.sortDefault", nil)
	}
}

func usageTabLabel(id UsageTab) string {
	switch id {
	case UsageTabOverview:
		return i18n.T("usage.tab.overview", nil)
	case UsageTabModels:
		return i18n.T("usage.tab.models", nil)
	case UsageTabSession:
		return i18n.T("usage.tab.session", nil)
	case UsageTabContext:
		return i18n.T("usage.tab.context", nil)
	case UsageTabQuota:
		return i18n.T("usage.tab.quota", nil)
	}
	return string(id)
}

func (u *UsageScreen) sortQuotaLines(lines []QuotaLine) []QuotaLine {
	order := u.opts.QuotaOrder
	rank := func(provider string) int {
		for i, p := range order {
			if p == provider {
				return i
			}
		}
		return len(order)
	}
	sorted := append([]QuotaLine(nil), lines...)
	switch u.quotaSort {
	case "name":
		sort.SliceStable(sorted, func(i, j int) bool {
			return strings.ToLower(sorted[i].Label) < strings.ToLower(sorted[j].Label)
		})
	case "balance":
		sort.SliceStable(sorted, func(i, j int) bool {
			a, b := sorted[i], sorted[j]
			aHas, bHas := a.Remaining != nil, b.Remaining != nil
			if aHas && bHas {
				return *b.Remaining < *a.Remaining
			}
			if aHas != bHas {
				return aHas
			}
			return strings.ToLower(a.Label) < strings.ToLower(b.Label)
		})
	default:
		sort.SliceStable(sorted, func(i, j int) bool {
			ri, rj := rank(sorted[i].Provider), rank(sorted[j].Provider)
			if ri != rj {
				return ri < rj
			}
			return strings.ToLower(sorted[i].Label) < strings.ToLower(sorted[j].Label)
		})
	}
	return sorted
}

func (u *UsageScreen) quotaLines(th theme.Theme) []string {
	if !u.quotaSet {
		return []string{ScreenDim(i18n.T("usage.quota.loading", nil))}
	}
	if len(u.quota) == 0 {
		return []string{ScreenDim(i18n.T("usage.quota.empty", nil))}
	}
	sorted := u.sortQuotaLines(u.quota)
	out := make([]string, 0, len(sorted))
	for _, line := range sorted {
		row := tuiStyle(padRightDisplay(line.Label, 14), th.Text.Primary, false, false, false) + " " +
			tuiStyle(line.Value, th.Accent, true, false, false)
		if line.Detail != "" {
			row += "  " + ScreenSubtle("("+line.Detail+")")
		}
		out = append(out, row)
	}
	return out
}

func (u *UsageScreen) activeTab() UsageTab {
	return usageTabs[u.tabIndex]
}

func padStartDisplay(text string, width int) string {
	return strings.Repeat(" ", maxInt(0, width-ansi.StringWidth(text))) + text
}

func (u *UsageScreen) summary() (coreusage.UsageSummary, bool) {
	if u.opts.LoadSummary == nil {
		return coreusage.UsageSummary{}, false
	}
	return u.opts.LoadSummary(), true
}

// renderUsageEmpty 是没有用量记录时的占位说明。
func (u *UsageScreen) renderUsageEmpty() []string {
	return []string{ScreenDim(i18n.T("usage.empty", nil))}
}

func (u *UsageScreen) overviewLines(th theme.Theme) []string {
	summary, ok := u.summary()
	if !ok || summary.Totals.Requests == 0 {
		return u.renderUsageEmpty()
	}
	// 窗口摘要按柱状图实际显示的最近天数算，和柱子里的用量对得上。
	lines := []string{ScreenTitle(i18n.T("usage.dailyBarsTitle", nil))}
	lines = append(lines, ScreenDim(usageWindowLine(summary, usageChartDays(summary.Daily, u.width()))))
	lines = append(lines, "")
	lines = append(lines, renderUsageDailyChart(summary.Daily, u.width(), th)...)
	lines = append(lines, "")
	lines = append(lines, renderUsageFigures(summary, u.width(), th)...)
	lines = append(lines, "")
	lines = append(lines, ScreenTitle(i18n.T("usage.modelsTitle", nil)))
	lines = append(lines, renderUsageModelTable(summary, u.width(), th, 8)...)
	return lines
}

func (u *UsageScreen) modelsLines(th theme.Theme) []string {
	summary, ok := u.summary()
	if !ok || summary.Totals.Requests == 0 {
		return u.renderUsageEmpty()
	}
	lines := []string{ScreenTitle(i18n.T("usage.modelsTitle", nil))}
	lines = append(lines, renderUsageModelTable(summary, u.width(), th, 10)...)
	lines = append(lines, "")
	lines = append(lines, renderUsageSessionTable(summary, u.width(), th, 8)...)
	return lines
}

// usageWindowLine 给出最近 days 天的 tokens/cost/requests 汇总行。
func usageWindowLine(summary coreusage.UsageSummary, days int) string {
	count := min(days, len(summary.Daily))
	buckets := make([]coreusage.UsageTotals, 0, count)
	for _, day := range summary.Daily[len(summary.Daily)-count:] {
		buckets = append(buckets, day.UsageTotals)
	}
	totals := coreusage.SumUsageTotals(buckets)
	unpriced := ""
	if totals.UnpricedRequests > 0 {
		unpriced = i18n.T("usage.unpricedInline", map[string]any{"count": totals.UnpricedRequests})
	}
	return i18n.T("usage.windowLine", map[string]any{
		"days":     count,
		"tokens":   coreusage.FormatUsageTokens(float64(totals.TotalTokens)),
		"cost":     coreusage.FormatUsageCost(totals.Cost),
		"requests": totals.Requests,
		"unpriced": unpriced,
	})
}

// usageBarColor 按当日用量相对峰值的占比给柱子上色：低用量灰、中段青、高峰黄。
func usageBarColor(tokens, peak int, th theme.Theme) string {
	ratio := float64(tokens) / float64(max(peak, 1))
	switch {
	case ratio >= 0.75:
		return th.Syntax.Function
	case ratio >= 0.5:
		return th.Accent
	case ratio >= 0.25:
		return th.ClaudeShimmer
	default:
		return th.Text.Secondary
	}
}

// usageBarRune 返回柱子第 row 行（0 在顶部）的方块字符；fill 是 0..levels 的八级填充。
func usageBarRune(fill, levels, row int) rune {
	top := levels - row*8
	part := fill - (top - 8)
	switch {
	case part <= 0:
		return ' '
	case part >= 8:
		return '█'
	default:
		return usageBarGlyphs[part]
	}
}

// usageChartTick 是柱状图第 row 行（0 在顶部）的 Y 轴刻度：顶行是峰值，
// 底行是峰值的 1/rows，中间隔行各标一个，底下的 0 单画在基线上。
func usageChartTick(peak, row int) string {
	if row%2 != 0 && row != usageChartRows-1 {
		return ""
	}
	return coreusage.FormatUsageTokens(math.Round(float64(peak) * float64(usageChartRows-row) / float64(usageChartRows)))
}

// usageChartAxisWidth 是 Y 轴刻度的显示宽度。
func usageChartAxisWidth(peak int) int {
	axisW := 1
	for row := 0; row < usageChartRows; row++ {
		axisW = max(axisW, ansi.StringWidth(usageChartTick(peak, row)))
	}
	return axisW
}

// usageChartDays 是给定宽度下柱状图能放下的天数（每天 2 格，最后一列不留空格）。
func usageChartDays(daily []coreusage.UsageDaily, width int) int {
	if len(daily) == 0 {
		return 0
	}
	peak := 1
	for _, day := range daily {
		peak = max(peak, day.TotalTokens)
	}
	barsWidth := max(1, width-usageChartAxisWidth(peak)-2)
	return min(len(daily), max(1, (barsWidth+1)/2))
}

// renderUsageDailyChart 把最近若干天画成纵向方块柱状图：左侧数值刻度，
// 底部基线加日期刻度；每天一列柱子，列间留一空格。
func renderUsageDailyChart(daily []coreusage.UsageDaily, width int, th theme.Theme) []string {
	if len(daily) == 0 {
		return nil
	}
	peak := 1
	for _, day := range daily {
		peak = max(peak, day.TotalTokens)
	}
	axisW := usageChartAxisWidth(peak)
	count := usageChartDays(daily, width)
	bars := daily[len(daily)-count:]
	levels := usageChartRows * 8

	lines := make([]string, 0, usageChartRows+2)
	for row := 0; row < usageChartRows; row++ {
		var b strings.Builder
		b.WriteString(tuiStyle(padStartDisplay(usageChartTick(peak, row), axisW), th.Text.Secondary, false, false, true))
		b.WriteString(tuiStyle("┤ ", th.Border.Default, false, false, false))
		for index, day := range bars {
			if index > 0 {
				b.WriteString(" ")
			}
			if day.TotalTokens <= 0 {
				b.WriteString(" ")
				continue
			}
			fill := int(math.Round(float64(day.TotalTokens) / float64(peak) * float64(levels)))
			fill = max(1, min(levels, fill))
			glyph := usageBarRune(fill, levels, row)
			if glyph == ' ' {
				b.WriteString(" ")
				continue
			}
			b.WriteString(tuiStyle(string(glyph), usageBarColor(day.TotalTokens, peak, th), true, false, false))
		}
		lines = append(lines, strings.TrimRight(b.String(), " "))
	}
	barCols := count*2 - 1
	base := tuiStyle(padStartDisplay("0", axisW), th.Text.Secondary, false, false, true)
	base += tuiStyle("└"+strings.Repeat("─", barCols), th.Border.Default, false, false, false)
	lines = append(lines, base)
	dates := tuiStyle(usageDateTicks(bars), th.Text.Secondary, false, false, true)
	if dates != "" {
		lines = append(lines, strings.Repeat(" ", axisW+2)+dates)
	}
	return lines
}

// usageDateTicks 在柱子下方按等间隔放日期标签：两端用完整日期，中间用 MM-DD，
// 放不下（会压到已有标签）就跳过，保证轴宽与柱体一致。
func usageDateTicks(days []coreusage.UsageDaily) string {
	count := len(days)
	width := count*2 - 1
	if count == 0 || width < 1 {
		return ""
	}
	cells := make([]rune, width)
	occupied := make([]bool, width)
	for index := range cells {
		cells[index] = ' '
	}
	place := func(at int, label string) bool {
		runes := []rune(label)
		if at < 0 || at+len(runes) > width {
			return false
		}
		for _, taken := range occupied[at : at+len(runes)] {
			if taken {
				return false
			}
		}
		for offset, r := range runes {
			cells[at+offset] = r
			occupied[at+offset] = true
		}
		return true
	}
	label := func(index int, full bool) string {
		day := days[index].Day
		if len(day) >= 10 {
			if full {
				return day[:10]
			}
			return day[5:10]
		}
		return day
	}
	// 完整日期放不下时退回 MM-DD，窄屏也能标出两端。
	try := func(index, at int, rightAnchored bool) bool {
		for _, full := range []bool{true, false} {
			text := label(index, full)
			pos := at
			if rightAnchored {
				pos = width - len([]rune(text))
			}
			if place(pos, text) {
				return true
			}
		}
		return false
	}
	try(count-1, 0, true)
	if count > 1 {
		try(0, 0, false)
	}
	step := max(1, count/4)
	for index := step; index < count-1; index += step {
		try(index, index*2, false)
	}
	return strings.TrimRight(string(cells), " ")
}

// renderUsageFigures 用两列「指标 数值」呈现关键统计。
func renderUsageFigures(summary coreusage.UsageSummary, width int, th theme.Theme) []string {
	topModel := "-"
	if len(summary.Models) > 0 {
		topModel = summary.Models[0].Model
	}
	busiest := "-"
	if day := busiestUsageDay(summary.Daily); day != nil && day.TotalTokens > 0 {
		busiest = fmt.Sprintf("%s (%s)", day.Day, coreusage.FormatUsageTokens(float64(day.TotalTokens)))
	}
	pairs := [][4]string{
		{
			i18n.T("usage.stats.topModel", nil), topModel,
			i18n.T("usage.stats.totalTokens", nil), coreusage.FormatUsageTokens(float64(summary.Totals.TotalTokens)),
		},
		{
			i18n.T("usage.stats.requests", nil), strconv.Itoa(summary.Totals.Requests),
			i18n.T("usage.stats.activeDays", nil), fmt.Sprintf("%d / %d", summary.ActiveDays, len(summary.Daily)),
		},
		{
			i18n.T("usage.stats.busiestDay", nil), busiest,
			i18n.T("usage.stats.window", nil), fmt.Sprintf("%s → %s", summary.FirstDay, summary.Today),
		},
	}
	leftLabelW, rightLabelW, leftValueW := 0, 0, 0
	for _, pair := range pairs {
		leftLabelW = max(leftLabelW, ansi.StringWidth(pair[0]))
		rightLabelW = max(rightLabelW, ansi.StringWidth(pair[2]))
		leftValueW = max(leftValueW, ansi.StringWidth(pair[1]))
	}
	cell := func(label, value string, labelW, cellWidth int) string {
		valueW := max(1, cellWidth-labelW-2)
		return tuiStyle(padRightDisplay(label, labelW), th.Text.Secondary, false, false, false) + " " +
			tuiStyle(padRightDisplay(ansi.Truncate(value, valueW, "…"), valueW), th.Accent, true, false, false) + " "
	}
	// 左列按内容收窄，右列拿走剩余宽度，长值（统计区间）才不会被截掉。
	leftW := min(width/2, max(width/3, leftLabelW+leftValueW+3))
	lines := make([]string, 0, len(pairs))
	for _, pair := range pairs {
		lines = append(lines, cell(pair[0], pair[1], leftLabelW, leftW)+cell(pair[2], pair[3], rightLabelW, width-leftW))
	}
	return lines
}

func busiestUsageDay(daily []coreusage.UsageDaily) *coreusage.UsageDaily {
	var best *coreusage.UsageDaily
	for index := range daily {
		if best == nil || daily[index].TotalTokens > best.TotalTokens {
			best = &daily[index]
		}
	}
	return best
}

func usageModelPalette(th theme.Theme) []string {
	return []string{th.Accent, th.Syntax.Function, th.Syntax.String, th.Syntax.Keyword, th.Syntax.Number, th.User}
}

func shortUsageSessionID(sessionID string) string {
	if sessionID == "" {
		return i18n.T("usage.unknownSession", nil)
	}
	runes := []rune(sessionID)
	if len(runes) > 8 {
		return string(runes[:8]) + "..."
	}
	return sessionID
}

// renderUsageModelTable 渲染模型用量表：彩色圆点 + 模型名，右侧对齐 tokens、
// 请求数与 token 占比。
func renderUsageModelTable(summary coreusage.UsageSummary, width int, th theme.Theme, limit int) []string {
	models := summary.Models
	if len(models) > limit {
		models = models[:limit]
	}
	tokenHeader := i18n.T("usage.table.tokens", nil)
	requestHeader := i18n.T("usage.table.requests", nil)
	shareHeader := i18n.T("usage.table.share", nil)
	tokenW, requestW, shareW := ansi.StringWidth(tokenHeader), ansi.StringWidth(requestHeader), ansi.StringWidth(shareHeader)
	type row struct{ tokens, requests, share string }
	rows := make([]row, 0, len(models))
	for _, model := range models {
		share := "0%"
		if summary.Totals.TotalTokens > 0 {
			share = fmt.Sprintf("%.0f%%", float64(model.TotalTokens)/float64(summary.Totals.TotalTokens)*100)
		}
		entry := row{
			tokens:   coreusage.FormatUsageTokens(float64(model.TotalTokens)),
			requests: strconv.Itoa(model.Requests),
			share:    share,
		}
		tokenW = max(tokenW, ansi.StringWidth(entry.tokens))
		requestW = max(requestW, ansi.StringWidth(entry.requests))
		shareW = max(shareW, ansi.StringWidth(entry.share))
		rows = append(rows, entry)
	}
	// 圆点占 2 格，名称列吃掉剩余宽度，三列数值各留 1 格间隔。
	nameW := max(8, width-(2+tokenW+requestW+shareW+3))
	header := "  " + padRightDisplay(i18n.T("usage.table.model", nil), nameW) + " " +
		padStartDisplay(tokenHeader, tokenW) + " " +
		padStartDisplay(requestHeader, requestW) + " " +
		padStartDisplay(shareHeader, shareW)
	lines := []string{tuiStyle(header, th.Text.Secondary, false, false, true)}
	palette := usageModelPalette(th)
	for index, model := range models {
		dot := tuiStyle("●", palette[index%len(palette)], false, false, false)
		name := padRightDisplay(ansi.Truncate(model.Model, nameW, "…"), nameW)
		lines = append(lines, dot+" "+tuiStyle(name, th.Text.Primary, false, false, false)+" "+
			tuiStyle(padStartDisplay(rows[index].tokens, tokenW), th.Accent, true, false, false)+" "+
			tuiStyle(padStartDisplay(rows[index].requests, requestW), th.Text.Primary, false, false, false)+" "+
			tuiStyle(padStartDisplay(rows[index].share, shareW), th.Text.Secondary, false, false, false))
	}
	return lines
}

// renderUsageSessionTable 渲染会话排行：会话 id 加 tokens / 请求数 / 花费。
func renderUsageSessionTable(summary coreusage.UsageSummary, width int, th theme.Theme, limit int) []string {
	shown := min(len(summary.Sessions), limit)
	lines := []string{ScreenTitle(i18n.T("usage.sessionsTitle", map[string]any{
		"shown": shown,
		"total": len(summary.Sessions),
	}))}
	tokenHeader := i18n.T("usage.table.tokens", nil)
	requestHeader := i18n.T("usage.table.requests", nil)
	costHeader := i18n.T("usage.table.cost", nil)
	tokenW, requestW, costW := ansi.StringWidth(tokenHeader), ansi.StringWidth(requestHeader), ansi.StringWidth(costHeader)
	type row struct{ tokens, requests, cost string }
	rows := make([]row, 0, shown)
	for _, session := range summary.Sessions[:shown] {
		entry := row{
			tokens:   coreusage.FormatUsageTokens(float64(session.TotalTokens)),
			requests: strconv.Itoa(session.Requests),
			cost:     coreusage.FormatUsageCost(session.Cost),
		}
		tokenW = max(tokenW, ansi.StringWidth(entry.tokens))
		requestW = max(requestW, ansi.StringWidth(entry.requests))
		costW = max(costW, ansi.StringWidth(entry.cost))
		rows = append(rows, entry)
	}
	nameW := max(8, width-(tokenW+requestW+costW+3))
	header := padRightDisplay(i18n.T("usage.table.session", nil), nameW) + " " +
		padStartDisplay(tokenHeader, tokenW) + " " +
		padStartDisplay(requestHeader, requestW) + " " +
		padStartDisplay(costHeader, costW)
	lines = append(lines, tuiStyle(header, th.Text.Secondary, false, false, true))
	for index, session := range summary.Sessions[:shown] {
		label := shortUsageSessionID(session.SessionID)
		if title := coresession.SessionTitleByID(session.SessionID); title != "" {
			if prefix := coresession.SessionIDPrefix(session.SessionID); prefix != "" {
				label = title + " (" + prefix + ")"
			} else {
				label = title
			}
		}
		name := padRightDisplay(label, nameW)
		lines = append(lines, tuiStyle(name, th.Text.Primary, false, false, false)+" "+
			tuiStyle(padStartDisplay(rows[index].tokens, tokenW), th.Accent, true, false, false)+" "+
			tuiStyle(padStartDisplay(rows[index].requests, requestW), th.Text.Primary, false, false, false)+" "+
			tuiStyle(padStartDisplay(rows[index].cost, costW), th.Text.Secondary, false, false, false))
	}
	return lines
}

func styleUsagePlainLines(lines []string, th theme.Theme) []string {
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		out = append(out, tuiStyle(line, th.Text.Primary, false, false, false))
	}
	return out
}

func (u *UsageScreen) bodyLines() []string {
	th := tuiBaseTheme()
	switch u.activeTab() {
	case UsageTabOverview:
		return u.overviewLines(th)
	case UsageTabModels:
		return u.modelsLines(th)
	case UsageTabSession:
		if u.opts.LoadSession != nil {
			return styleUsagePlainLines(u.opts.LoadSession(), th)
		}
	case UsageTabContext:
		if u.opts.LoadContext != nil {
			return styleUsagePlainLines(u.opts.LoadContext(), th)
		}
	case UsageTabQuota:
		return u.quotaLines(th)
	}
	return nil
}

func usagePageRowsFor() int {
	return shellBodyCapacity(CurrentTerminalSize().Rows, true, true, true)
}

func (u *UsageScreen) pageCount() int {
	lines := u.bodyLines()
	count := int(math.Ceil(float64(len(lines)) / float64(maxInt(1, usagePageRowsFor()))))
	if count < 1 {
		count = 1
	}
	return count
}

// HandleKey 处理一个按键；返回是否消费。
func (u *UsageScreen) HandleKey(input string, key InputKey) bool {
	if key.Name == "escape" || input == "q" {
		if u.opts.OnCancel != nil {
			u.opts.OnCancel()
		}
		return true
	}
	if input == "b" {
		if u.tabIndex > 0 {
			u.tabIndex--
			u.page = 0
		} else if u.opts.OnCancel != nil {
			u.opts.OnCancel()
		}
		return true
	}
	if key.Name == "left" || key.Name == "tab" {
		u.tabIndex = (u.tabIndex + len(usageTabs) - 1) % len(usageTabs)
		u.page = 0
		return true
	}
	if key.Name == "right" {
		u.tabIndex = (u.tabIndex + 1) % len(usageTabs)
		u.page = 0
		return true
	}
	if input == "s" && u.activeTab() == UsageTabQuota {
		switch u.quotaSort {
		case "default":
			u.quotaSort = "name"
		case "name":
			u.quotaSort = "balance"
		default:
			u.quotaSort = "default"
		}
		return true
	}
	if key.Name == "down" || input == "j" {
		if u.page < u.pageCount()-1 {
			u.page++
		}
		return true
	}
	if key.Name == "up" || input == "k" {
		if u.page > 0 {
			u.page--
		}
		return true
	}
	return false
}

// HandleMouse 处理页签栏点击：命中哪一项就切到哪一页。
func (u *UsageScreen) HandleMouse(screenRow, col int, kind string) bool {
	if kind != "press" || screenRow != u.tabRow {
		return false
	}
	index := TabSpanAt(u.tabSpans, col-u.contentLeft)
	if index < 0 || index >= len(usageTabs) {
		return false
	}
	if u.tabIndex != index {
		u.tabIndex = index
		u.page = 0
	}
	return true
}

// Lines 返回当前帧的逐行文本：共享外壳（标题/页签/内容/底部提示）。
func (u *UsageScreen) Lines() []string {
	columns := u.opts.Columns()
	if columns <= 0 {
		columns = CurrentTerminalSize().Columns
	}

	tabs := make([]ScreenTab, 0, len(usageTabs))
	labels := make([]string, 0, len(usageTabs))
	for i, id := range usageTabs {
		label := usageTabLabel(id)
		tabs = append(tabs, ScreenTab{Label: label, Active: i == u.tabIndex})
		labels = append(labels, label)
	}
	_, u.tabSpans = RenderTabBar(labels, u.tabIndex)
	u.tabRow = screenTabBarRow(true)
	u.contentLeft = frameContentLeft(columns)

	body := u.bodyLines()
	pageCount := u.pageCount()
	currentPage := u.page
	if currentPage > pageCount-1 {
		currentPage = pageCount - 1
	}
	if currentPage < 0 {
		currentPage = 0
	}
	pageRows := maxInt(1, usagePageRowsFor())
	start := currentPage * pageRows
	end := start + pageRows
	if end > len(body) {
		end = len(body)
	}
	content := []string{}
	if start < len(body) {
		content = body[start:end]
	} else {
		content = append(content, ScreenDim(i18n.T("usage.empty", nil)))
	}

	footer := i18n.T("usage.screenHint", nil)
	if u.activeTab() == UsageTabQuota {
		footer += " · " + i18n.T("usage.quota.sortHint", map[string]any{"mode": usageSortLabel(u.quotaSort)})
	}
	footer += fmt.Sprintf(" %d/%d", currentPage+1, pageCount)
	return RenderScreenShell(ScreenShellProps{
		Title:   i18n.T("usage.title", nil),
		Tabs:    tabs,
		Body:    content,
		Footer:  footer,
		Columns: columns,
	})
}

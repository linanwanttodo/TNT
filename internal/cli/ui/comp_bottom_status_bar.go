// 输入框下方的一行状态栏：工作目录/分支/前缀状态、模型与思考深度、
// 后台任务计数、远程模式徽标与退出提示。窄终端下先压缩位置与模型名。
//
// 来源：extensions/cli/src/ui/components/BottomStatusBar.tsx
package ui

import (
	"fmt"
	"math"
	"os"
	"strings"

	"github.com/mattn/go-runewidth"

	"github.com/linanwanttodo/TNT/internal/cli"
	uiutils "github.com/linanwanttodo/TNT/internal/cli/ui/utils"
	"github.com/linanwanttodo/TNT/internal/core/cache"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/session"
	"github.com/linanwanttodo/TNT/internal/core/utils"
)

// 测试可替换的依赖（对应 TS 测试的 vi.mock）。
var (
	bsbGetGitBranch             = utils.GetGitBranch
	bsbGetLastRequestCacheState = cache.GetLastRequestCacheState
	bsbSetExitMessageCallback   = cli.SetExitMessageCallback
	bsbShouldShowExitMessage    = cli.ShouldShowExitMessage
	bsbGetReasoningOverride     = session.GetReasoningOverride
	bsbGetwd                    = os.Getwd
	bsbUserHomeDir              = os.UserHomeDir
)

// ModelThinkingOptions 对应 ModelConfig.defaultCompletionOptions 里推理相关的两个字段。
type ModelThinkingOptions struct {
	Reasoning       *bool
	ReasoningEffort string
}

// ModelStatus 是状态栏与品牌横幅所需的模型字段子集。
type ModelStatus struct {
	Name                     string
	Model                    string
	DefaultCompletionOptions *ModelThinkingOptions
}

// DisplayName 返回 model.name || model.model。
func (m *ModelStatus) DisplayName() string {
	if m == nil {
		return ""
	}
	if m.Name != "" {
		return m.Name
	}
	return m.Model
}

// CostLineText 是费用行；没有可说的内容时返回空串。
// 一次没有定价的请求也发生过，所以费用行会出现并注明总量覆盖不到的请求数。
func CostLineText(totalCost *float64, unpricedRequests int) string {
	cost := 0.0
	if totalCost != nil {
		cost = *totalCost
	}
	if cost <= 0 && unpricedRequests <= 0 {
		return ""
	}
	amount := FormatCostAmount(cost)
	if unpricedRequests > 0 {
		return fmt.Sprintf("%s %s (+%d %s)", i18n.T("status.cost", nil), amount, unpricedRequests, i18n.T("status.unpriced", nil))
	}
	return fmt.Sprintf("%s %s", i18n.T("status.cost", nil), amount)
}

// WorkSpaceLocationMaxChars 是位置字段的最大字符数。
const WorkSpaceLocationMaxChars = 28

// FormatWorkspaceLocation 把 home 前缀折叠为 `~`，过长时保留头尾、中间省略。
func FormatWorkspaceLocation(cwd, home string) string {
	relative := cwd
	if home != "" && strings.HasPrefix(cwd, home) {
		relative = "~" + cwd[len(home):]
	}
	if compRuneLen(relative) <= WorkSpaceLocationMaxChars {
		return relative
	}
	runes := []rune(relative)
	tailLen := WorkSpaceLocationMaxChars - 6
	if tailLen < 0 {
		tailLen = 0
	}
	head := string(runes[:minInt(5, len(runes))])
	tail := string(runes[maxInt(0, len(runes)-tailLen):])
	return head + "…" + tail
}

func bsbCurrentDirectory() string {
	cwd, err := bsbGetwd()
	if err != nil {
		cwd = ""
	}
	home, err := bsbUserHomeDir()
	if err != nil {
		home = ""
	}
	return FormatWorkspaceLocation(cwd, home)
}

// GetThinkingDepth 返回配置的推理深度；/think 覆盖优先于模型默认值。
// 未设置的深度报告为 "default" 而不是隐藏该字段。
func GetThinkingDepth(model *ModelStatus) string {
	if override := bsbGetReasoningOverride(); override != nil && string(*override) != "default" {
		return string(*override)
	}
	if model == nil {
		return ""
	}
	options := model.DefaultCompletionOptions
	if options != nil && options.Reasoning != nil && !*options.Reasoning {
		return "off"
	}
	if options != nil && options.ReasoningEffort != "" {
		return options.ReasoningEffort
	}
	return "default"
}

const bsbSeparator = "  "

// StatusRowWidthInput 是 estimateStatusRowWidth 的入参。
type StatusRowWidthInput struct {
	WorkspaceName  string
	Branch         *string
	PrefixState    string
	UsageLine      string
	ModelName      string
	ShownModelName string
	ThinkingText   string
}

// EstimateStatusRowWidth 估算整行宽度（终端单元格），只用于决定思考深度是否放得下。
// 忽略双宽字形，宁可提前丢弃思考深度，也不让整行把费用挤出视野。
func EstimateStatusRowWidth(input StatusRowWidthInput) int {
	workspace := compRuneLen(input.WorkspaceName)
	if workspace > 10 {
		workspace = 10
	}
	branch := 0
	if input.Branch != nil {
		branch = 4 + compRuneLen(*input.Branch)
	}
	prefix := 0
	if input.PrefixState != "" {
		prefix = 3 + compRuneLen(input.PrefixState)
	}
	usage := compRuneLen(input.UsageLine)
	model := 0
	if input.ModelName != "" {
		model = 4 + compRuneLen(input.ShownModelName)
	}
	thinking := 0
	if input.ThinkingText != "" {
		thinking = 2 + compRuneLen(input.ThinkingText)
	}
	return 2 + workspace + branch + prefix + 2 + usage + model + thinking + 10 + 2
}

// BottomStatusBarProps 是状态栏的渲染属性。
type BottomStatusBarProps struct {
	RemoteURL    string
	IsRemoteMode bool
	Model        *ModelStatus
	Columns      int
	// SessionStatus 是会话圆点状态：idle / running / error。
	SessionStatus    string
	OnOpenJobs       func()
	TotalCost        *float64
	UnpricedRequests int
	// RunningJobs 是运行中的后台任务（用于页脚计数）。
	RunningJobs []struct {
		Kind string
	}
	// SessionSaveWarning 非空时在状态栏左侧追加保存失败提示。
	SessionSaveWarning string
	// RemoteStatus 是手机远程连接状态（已连接/断开），未托管远程时为空。
	RemoteStatus string
	// ContextTokens/ContextWindow/ContextPercent 是最近一次请求实测的上下文占用。
	ContextTokens  *int
	ContextWindow  int
	ContextPercent *float64
	// CacheHitRate 是会话缓存命中率（0..1），没有数据时为 nil。
	CacheHitRate *float64
	// BlinkVisible 控制 running 会话圆点的闪烁相位（默认 true）。
	BlinkVisible *bool
}

// BottomStatusBar 持有状态栏刷新计数（对应 TS 的 useState refreshTrigger）。
type BottomStatusBar struct {
	Props   BottomStatusBarProps
	refresh int
	// ThinkStart/ThinkEnd 是思考深度片段在上次渲染行内的显示列范围（0 起，闭区间）；
	// 未显示时为 -1，供 TUI 把点击落到该片段上。
	ThinkStart int
	ThinkEnd   int
}

// NewBottomStatusBar 创建状态栏并注册退出提示回调；回调触发时刷新。
func NewBottomStatusBar(props BottomStatusBarProps) *BottomStatusBar {
	bar := &BottomStatusBar{Props: props}
	bsbSetExitMessageCallback(func() { bar.refresh++ })
	return bar
}

// RefreshCount 返回退出提示回调触发的刷新次数（测试用）。
func (b *BottomStatusBar) RefreshCount() int { return b.refresh }

func (b *BottomStatusBar) prefixState() string {
	state := bsbGetLastRequestCacheState(nil)
	labels := cache.CacheStateLabels{
		Prefix: i18n.T("status.prefix", nil),
		States: map[cache.CachePrefixState]string{
			cache.CachePrefixFull:        "",
			cache.CachePrefixPassthrough: i18n.T("status.cacheExtended", nil),
			cache.CachePrefixInvalidated: i18n.T("status.cacheMoved", nil),
		},
	}
	if text := cache.CacheStateText(state, labels); text != nil {
		return *text
	}
	return ""
}

// ContextUsageText 输出 `ctx 3% 4.2k/128k`；未测到占用时按 0 显示。
func ContextUsageText(tokens *int, window int, percent *float64) string {
	used := 0
	if tokens != nil {
		used = *tokens
	}
	pct := 0.0
	if percent != nil {
		pct = *percent
	}
	clamped := math.Min(100, math.Max(0, pct))
	if window <= 0 {
		return fmt.Sprintf("ctx %d%%", int(math.Round(clamped)))
	}
	return fmt.Sprintf("ctx %d%% %s/%s", int(math.Round(clamped)), uiutils.FormatTokens(float64(used)), uiutils.FormatTokens(float64(window)))
}

// CacheHitText 输出 `cache 98%`；没有命中数据时显示 `cache 0%`。
func CacheHitText(rate *float64) string {
	value := 0.0
	if rate != nil {
		value = *rate
	}
	return fmt.Sprintf("cache %d%%", int(math.Round(value*100)))
}

// contextPercentColor 按用量给百分比着色：低灰、中黄、高红。
func contextPercentColor(percent float64) string {
	switch {
	case percent >= 80:
		return tuiTheme().Status.Error
	case percent >= 50:
		return tuiTheme().Status.Warning
	default:
		return tuiTheme().Text.Subtle
	}
}

// compTruncateEnd 保留头部、末尾补省略号。
func compTruncateEnd(text string, width int) string {
	if width <= 0 {
		return ""
	}
	if compRunewidth(text) <= width {
		return text
	}
	if width == 1 {
		return "…"
	}
	return compTruncateWidth(text, width-1) + "…"
}

// compTruncateMiddle 保留头尾、中间省略（路径用）。
func compTruncateMiddle(text string, width int) string {
	if width <= 0 {
		return ""
	}
	if compRunewidth(text) <= width {
		return text
	}
	if width <= 2 {
		return compTruncateWidth(text, width)
	}
	headWidth := (width - 1) / 3
	tailWidth := width - 1 - headWidth
	runes := []rune(text)
	var tail strings.Builder
	used := 0
	for i := len(runes) - 1; i >= 0; i-- {
		rw := runewidth.RuneWidth(runes[i])
		if used+rw > tailWidth {
			break
		}
		tail.WriteRune(runes[i])
		used += rw
	}
	tailRunes := []rune(tail.String())
	for i, j := 0, len(tailRunes)-1; i < j; i, j = i+1, j-1 {
		tailRunes[i], tailRunes[j] = tailRunes[j], tailRunes[i]
	}
	return compTruncateWidth(string(runes), headWidth) + "…" + string(tailRunes)
}

// Render 渲染单行状态栏文本，宽度不超过 Columns。
func (b *BottomStatusBar) Render() string {
	props := b.Props
	columns := props.Columns
	if columns <= 0 {
		columns = 80
	}
	compact := columns < 100
	th := tuiTheme()

	showingExitMessage := bsbShouldShowExitMessage()
	modelName := props.Model.DisplayName()
	thinkingDepth := GetThinkingDepth(props.Model)

	var branch *string
	if !props.IsRemoteMode {
		branch = bsbGetGitBranch()
	}
	workspaceName := props.RemoteURL
	if workspaceName == "" {
		workspaceName = bsbCurrentDirectory()
	}
	prefixState := b.prefixState()

	displayModelName := modelName
	if displayModelName == "" {
		displayModelName = i18n.T("status.noModel", nil)
	}
	shownModelName := displayModelName
	if thinkingDepth != "" && modelName != "" {
		shownModelName = displayModelName + ":" + thinkingDepth
	}
	if compact && compRuneLen(shownModelName) > 22 {
		runes := []rune(shownModelName)
		shownModelName = string(runes[:21]) + "..."
	}

	// 右组：费用、思考深度、任务计数、远程状态，以及始终保留的上下文与缓存读数。
	type rightSegment struct {
		text      string
		fg        string
		dim       bool
		essential bool
		thinking  bool
	}
	styleRight := func(segment rightSegment) string {
		return compStyle(segment.text, segment.fg, "", false, false, false, false, segment.dim)
	}
	right := make([]rightSegment, 0, 6)
	if costLine := CostLineText(props.TotalCost, props.UnpricedRequests); costLine != "" {
		right = append(right, rightSegment{text: costLine, fg: th.Text.Subtle})
	}
	thinkingPos := len(right)
	thinkingText := ""
	if props.OnOpenJobs != nil {
		counts := map[string]int{}
		for _, job := range props.RunningJobs {
			counts[job.Kind]++
		}
		if len(counts) > 0 {
			right = append(right, rightSegment{text: JobsFooterText(counts), fg: "cyan"})
		}
	}
	if props.RemoteStatus != "" {
		right = append(right, rightSegment{text: props.RemoteStatus, fg: "cyan"})
	}
	contextColor := th.Text.Subtle
	if props.ContextPercent != nil {
		contextColor = contextPercentColor(*props.ContextPercent)
	}
	right = append(right,
		rightSegment{text: ContextUsageText(props.ContextTokens, props.ContextWindow, props.ContextPercent), fg: contextColor, essential: true},
		rightSegment{text: CacheHitText(props.CacheHitRate), fg: th.Text.Subtle, essential: true},
	)
	plainRight := func(segments []rightSegment) string {
		parts := make([]string, 0, len(segments))
		for _, segment := range segments {
			parts = append(parts, segment.text)
		}
		return strings.Join(parts, bsbSeparator)
	}
	if thinkingText != "" && EstimateStatusRowWidth(StatusRowWidthInput{
		WorkspaceName:  workspaceName,
		Branch:         branch,
		PrefixState:    prefixState,
		UsageLine:      plainRight(right),
		ModelName:      displayModelName,
		ShownModelName: shownModelName,
		ThinkingText:   thinkingText,
	}) <= columns {
		insertAt := thinkingPos
		if insertAt > len(right) {
			insertAt = len(right)
		}
		segment := rightSegment{text: thinkingText, fg: "cyan", thinking: true}
		right = append(right, rightSegment{})
		copy(right[insertAt+1:], right[insertAt:])
		right[insertAt] = segment
	}

	badge := RenderRemoteModeBadge(props.IsRemoteMode)
	rightWidth := func(segments []rightSegment) int {
		width := compRunewidth(plainRight(segments))
		if badge != "" {
			width += compRunewidth(bsbSeparator) + compRunewidth(badge)
		}
		return width
	}
	leading, trailing := 2, 2

	// 窄屏先丢右组的次要字段，上下文与缓存读数优先保留。
	for leading+trailing+4+1+rightWidth(right) > columns {
		drop := -1
		for i := len(right) - 1; i >= 0; i-- {
			if !right[i].essential {
				drop = i
				break
			}
		}
		if drop < 0 {
			break
		}
		right = append(right[:drop], right[drop+1:]...)
	}

	avail := columns - leading - trailing - 1 - rightWidth(right)
	if avail < 0 {
		avail = 0
	}
	// 左组：模式由调用方放在最左，这里依次是模型、目录、分支、前缀状态。
	type leftSegment struct {
		kind string
		text string
		fg   string
		dim  bool
	}
	left := make([]leftSegment, 0, 5)
	if showingExitMessage {
		left = append(left, leftSegment{kind: "exit", text: i18n.T("status.exit", nil), dim: true})
	} else {
		modelColor := th.Text.Secondary
		if modelName == "" {
			modelColor = "yellow"
		}
		left = append(left, leftSegment{kind: "model", text: shownModelName, fg: modelColor})
		if workspaceName != "" {
			left = append(left, leftSegment{kind: "workspace", text: workspaceName, dim: true})
		}
		if branch != nil && *branch != "" {
			left = append(left, leftSegment{kind: "branch", text: "⊦ " + *branch, fg: th.Accent})
		}
		if prefixState != "" {
			left = append(left, leftSegment{kind: "prefix", text: "⟲ " + prefixState, dim: true})
		}
	}
	saveWarning := props.SessionSaveWarning
	if saveWarning == "" {
		saveWarning = RenderSessionSaveWarning()
	}
	if saveWarning != "" {
		left = append(left, leftSegment{kind: "save", text: saveWarning, dim: true})
	}
	plainLeft := func(segments []leftSegment) string {
		parts := make([]string, 0, len(segments))
		for _, segment := range segments {
			parts = append(parts, segment.text)
		}
		return strings.Join(parts, bsbSeparator)
	}
	leftWidth := func(segments []leftSegment) int { return compRunewidth(plainLeft(segments)) }
	removeLeft := func(kind string) {
		for i := range left {
			if left[i].kind == kind {
				left = append(left[:i], left[i+1:]...)
				return
			}
		}
	}
	// 把某字段压缩到剩余预算内；middle 为真时中间省略，否则末尾省略。
	shrinkLeft := func(kind string, middle bool) {
		index := -1
		for i := range left {
			if left[i].kind == kind {
				index = i
				break
			}
		}
		if index < 0 {
			return
		}
		others := make([]leftSegment, 0, len(left)-1)
		others = append(others, left[:index]...)
		others = append(others, left[index+1:]...)
		budget := avail - leftWidth(others)
		if len(others) > 0 {
			budget -= compRunewidth(bsbSeparator)
		}
		if budget < 4 {
			left = others
			return
		}
		if middle {
			left[index].text = compTruncateMiddle(left[index].text, budget)
		} else {
			left[index].text = compTruncateEnd(left[index].text, budget)
		}
	}

	if leftWidth(left) > avail {
		removeLeft("prefix")
	}
	if leftWidth(left) > avail {
		shrinkLeft("workspace", true)
	}
	if leftWidth(left) > avail {
		shrinkLeft("branch", false)
	}
	if leftWidth(left) > avail {
		shrinkLeft("model", false)
	}
	if leftWidth(left) > avail {
		left = left[:0]
	}

	leftParts := make([]string, 0, len(left))
	for _, segment := range left {
		leftParts = append(leftParts, compStyle(segment.text, segment.fg, "", false, false, false, false, segment.dim))
	}
	styledLeft := strings.Join(leftParts, bsbSeparator)

	rightParts := make([]string, 0, len(right))
	for _, segment := range right {
		rightParts = append(rightParts, styleRight(segment))
	}
	styledRight := strings.Join(rightParts, bsbSeparator)
	if badge != "" {
		styledRight += bsbSeparator + badge
	}

	totalLeftWidth := leftWidth(left)
	gap := columns - leading - totalLeftWidth - rightWidth(right) - trailing
	if gap < 1 {
		gap = 1
	}
	b.ThinkStart, b.ThinkEnd = -1, -1
	if thinkingDepth != "" && modelName != "" {
		label := ":" + thinkingDepth
		plainLeftText := strings.Join(func() []string {
			parts := make([]string, 0, len(left))
			for _, segment := range left {
				parts = append(parts, segment.text)
			}
			return parts
		}(), bsbSeparator)
		if idx := strings.Index(plainLeftText, label); idx >= 0 {
			start := leading + compRunewidth(plainLeftText[:idx])
			b.ThinkStart = start
			b.ThinkEnd = start + compRunewidth(label) - 1
		}
	}
	line := strings.Repeat(" ", leading) + styledLeft +
		strings.Repeat(" ", gap) + styledRight + strings.Repeat(" ", trailing)
	// 最后一道保险：任何情况下不出超过列宽的行。
	if compRunewidth(stripAnsi(line)) > columns {
		return compTruncateWidth(stripAnsi(line), columns)
	}
	return line
}

// stripAnsi 只用于最终宽度校验（lipgloss 在非 TTY 下不输出 ANSI，终端下可能输出）。
func stripAnsi(text string) string {
	var out strings.Builder
	runes := []rune(text)
	for i := 0; i < len(runes); i++ {
		if runes[i] == 0x1b && i+1 < len(runes) && runes[i+1] == '[' {
			j := i + 2
			for j < len(runes) && !(runes[j] >= 0x40 && runes[j] <= 0x7e) {
				j++
			}
			i = j
			continue
		}
		out.WriteRune(runes[i])
	}
	return out.String()
}

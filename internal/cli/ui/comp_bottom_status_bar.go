// 输入框下方的一行状态栏：工作目录/分支/前缀状态、模型与思考深度、
// 后台任务计数、远程模式徽标与退出提示。窄终端下先压缩位置与模型名。
//
// 来源：extensions/cli/src/ui/components/BottomStatusBar.tsx
package ui

import (
	"fmt"
	"os"
	"strings"

	"github.com/linanwanttodo/TNT/internal/cli"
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

// Render 渲染单行状态栏文本，宽度不超过 Columns。
func (b *BottomStatusBar) Render() string {
	props := b.Props
	columns := props.Columns
	if columns <= 0 {
		columns = 80
	}
	compact := columns < 100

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

	leftPlainParts := make([]string, 0, 3)
	if workspaceName != "" {
		leftPlainParts = append(leftPlainParts, workspaceName)
	}
	if branch != nil && *branch != "" {
		leftPlainParts = append(leftPlainParts, "⊦ "+*branch)
	}
	if prefixState != "" {
		leftPlainParts = append(leftPlainParts, "⟲ "+prefixState)
	}
	leftContent := strings.Join(leftPlainParts, bsbSeparator)
	if showingExitMessage {
		leftContent = i18n.T("status.exit", nil)
	}
	saveWarning := props.SessionSaveWarning
	if saveWarning == "" {
		saveWarning = RenderSessionSaveWarning()
	}
	if saveWarning != "" {
		leftContent += saveWarning
	}

	displayModelName := modelName
	if displayModelName == "" {
		displayModelName = i18n.T("status.noModel", nil)
	}
	shownModelName := displayModelName
	if compact && compRuneLen(displayModelName) > 22 {
		runes := []rune(displayModelName)
		shownModelName = string(runes[:21]) + "..."
	}

	thinkingText := ""
	if modelName != "" && thinkingDepth != "" && !compact {
		thinkingText = i18n.T("status.think", nil) + ":" + thinkingDepth
	}
	showThinking := thinkingText != "" && EstimateStatusRowWidth(StatusRowWidthInput{
		WorkspaceName:  workspaceName,
		Branch:         branch,
		PrefixState:    prefixState,
		ModelName:      displayModelName,
		ShownModelName: shownModelName,
		ThinkingText:   thinkingText,
	}) <= columns

	rightPlainParts := make([]string, 0, 4)
	if costLine := CostLineText(props.TotalCost, props.UnpricedRequests); costLine != "" {
		rightPlainParts = append(rightPlainParts, costLine)
	}
	rightPlainParts = append(rightPlainParts, shownModelName)
	if showThinking {
		rightPlainParts = append(rightPlainParts, compSymbols().Thinking+" "+thinkingText)
	}
	if props.OnOpenJobs != nil {
		counts := map[string]int{}
		for _, job := range props.RunningJobs {
			counts[job.Kind]++
		}
		if len(counts) > 0 {
			rightPlainParts = append(rightPlainParts, JobsFooterText(counts))
		}
	}
	rightContent := strings.Join(rightPlainParts, bsbSeparator)
	badge := RenderRemoteModeBadge(props.IsRemoteMode)

	// 圆点颜色：error 红，running 灰白闪烁，idle 绿。
	dotColor := tuiTheme().Status.Success
	switch props.SessionStatus {
	case "error":
		dotColor = tuiTheme().Status.Error
	case "running":
		blink := true
		if props.BlinkVisible != nil {
			blink = *props.BlinkVisible
		}
		if blink {
			dotColor = tuiTheme().Text.Primary
		} else {
			dotColor = tuiTheme().Text.Subtle
		}
	}
	dot := compStyle(compFilledDot()+" ", dotColor, "", false, false, false, false, false)

	// 右组：模型名（缺模型黄色）、思考深度（青色）、任务计数 + 徽标。
	styledRightParts := make([]string, 0, len(rightPlainParts))
	modelColor := tuiTheme().Text.Primary
	if modelName == "" {
		modelColor = "yellow"
	}
	index := 0
	if costLine := CostLineText(props.TotalCost, props.UnpricedRequests); costLine != "" {
		styledRightParts = append(styledRightParts, compStyle(costLine, tuiTheme().Text.Subtle, "", false, false, false, false, false))
		index++
	}
	styledRightParts = append(styledRightParts, compStyle(shownModelName, modelColor, "", false, false, false, false, false))
	index++
	if showThinking {
		styledRightParts = append(styledRightParts, compStyle(compSymbols().Thinking+" "+thinkingText, "cyan", "", false, false, false, false, false))
		index++
	}
	for ; index < len(rightPlainParts); index++ {
		styledRightParts = append(styledRightParts, compStyle(rightPlainParts[index], "cyan", "", false, false, false, false, false))
	}
	b.ThinkStart, b.ThinkEnd = -1, -1
	styledRight := strings.Join(styledRightParts, bsbSeparator)
	if badge != "" {
		styledRight += bsbSeparator + badge
	}

	// 测宽用纯文本。
	leftWidth := compRunewidth(compFilledDot() + " " + leftContent)
	rightWidth := compRunewidth(rightContent)
	if badge != "" {
		rightWidth += compRunewidth(bsbSeparator) + compRunewidth(badge)
	}
	leading := 2
	trailing := 2
	fittingLeft := leftContent
	if leading+leftWidth+1+rightWidth+trailing > columns {
		// 位置字段最先被截断：给右侧留出最少空间。
		budget := columns - leading - trailing - 1 - rightWidth - 2 // 2 = 圆点与空格
		if budget < 0 {
			budget = 0
		}
		fittingLeft = compTruncateWidth(leftContent, budget)
		leftWidth = compRunewidth(compFilledDot() + " " + fittingLeft)
	}
	gap := columns - leading - leftWidth - rightWidth - trailing
	if gap < 1 {
		gap = 1
	}
	if showThinking {
		offset := compRunewidth(shownModelName) + compRunewidth(bsbSeparator)
		if costLine := CostLineText(props.TotalCost, props.UnpricedRequests); costLine != "" {
			offset += compRunewidth(costLine) + compRunewidth(bsbSeparator)
		}
		start := leading + leftWidth + gap + offset
		b.ThinkStart = start
		b.ThinkEnd = start + compRunewidth(compSymbols().Thinking+" "+thinkingText) - 1
	}
	line := strings.Repeat(" ", leading) + dot + compStyle(fittingLeft, "", "", false, false, false, false, true) +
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

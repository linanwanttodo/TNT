// 工具调用展示：单次调用的状态点、标题、折叠/展开输出与 diff 视图；
// 多次调用聚合为一行（含思考时长与各类别计数），活动与失败调用保留各自的行。
//
// 来源：extensions/cli/src/ui/components/ToolGroupDisplay.tsx
package ui

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"
	"time"

	uiutils "github.com/linanwanttodo/TNT/internal/cli/ui/utils"
	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/tools"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// shellTools 以 `$ command` 形式展示的工具。
var c192ShellTools = map[string]bool{
	"bash": true, "shell": true, "terminal": true, "exec": true, "powershell": true,
}

// IsShellTool 判断显示名是否属于 shell 类工具。
func IsShellTool(displayName string) bool {
	return c192ShellTools[strings.ToLower(displayName)]
}

// ToolDotStyle 是状态点的字形、颜色与是否变暗。
type ToolDotStyle struct {
	Glyph string
	Color string
	Dim   bool
}

// BlinkIntervalMs 是工具点的闪烁间隔（600ms）。
const BlinkIntervalMs = int64(600)

// BlinkVisibleAt 返回给定经过时间下的闪烁可见相（1:1 对应 useBlink.blinkVisibleAt）。
func BlinkVisibleAt(elapsedMs int64, intervalMs ...int64) bool {
	interval := BlinkIntervalMs
	if len(intervalMs) > 0 {
		interval = intervalMs[0]
	}
	if interval <= 0 {
		return true
	}
	if elapsedMs < 0 {
		elapsedMs = 0
	}
	return (elapsedMs/interval)%2 == 0
}

// ToolDotGlyph 返回状态点字形；闪烁只改颜色，字形始终保留。
func ToolDotGlyph(style ToolDotStyle, _ bool) string {
	return style.Glyph
}

// ToolDotIsLive 只有执行中的调用闪烁。
func ToolDotIsLive(status string) bool {
	return status == "calling"
}

func c192ClaudeDot() string {
	if os.Getenv("TNT_FORCE_DARWIN_DOT") == "1" {
		return "\u23FA"
	}
	return "\u25CF"
}

// ToolDotStyleFor 把调用状态映射到工具点与颜色。
func ToolDotStyleFor(status string, activeTheme Theme) ToolDotStyle {
	glyph := c192ClaudeDot()
	switch status {
	case "done":
		return ToolDotStyle{Glyph: glyph, Color: activeTheme.Status.Success, Dim: false}
	case "errored":
		return ToolDotStyle{Glyph: glyph, Color: activeTheme.Status.Error, Dim: false}
	case "canceled":
		return ToolDotStyle{Glyph: glyph, Color: activeTheme.Text.Subtle, Dim: true}
	case "calling":
		return ToolDotStyle{Glyph: glyph, Color: activeTheme.Text.Subtle, Dim: false}
	case "generated", "generating":
		return ToolDotStyle{Glyph: glyph, Color: activeTheme.Text.Subtle, Dim: true}
	default:
		return ToolDotStyle{Glyph: glyph, Color: activeTheme.Text.Subtle, Dim: true}
	}
}

func isTerminalStatus(status string) bool {
	return status == "done" || status == "errored" || status == "canceled"
}

var c192DescriptionKeys = []string{
	"command", "file_path", "path", "pattern", "url", "query", "prompt", "text", "name",
}

func c192ArgsToMap(args any) (map[string]any, bool) {
	if args == nil {
		return nil, false
	}
	if m, ok := args.(map[string]any); ok {
		return m, true
	}
	data, err := json.Marshal(args)
	if err != nil {
		return nil, false
	}
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, false
	}
	return m, true
}

func describeCall(toolName string, args any) string {
	m, ok := c192ArgsToMap(args)
	if !ok {
		return ""
	}
	var value any
	found := false
	for _, key := range c192DescriptionKeys {
		if v, exists := m[key]; exists {
			value = v
			found = true
			break
		}
	}
	if !found {
		for _, v := range m {
			value = v
			break
		}
	}
	if value == nil {
		return ""
	}
	text := fmt.Sprint(value)
	firstLine := strings.TrimSpace(strings.Split(text, "\n")[0])
	formatted := tools.FormatToolArgument(firstLine)
	if len([]rune(formatted)) > 100 {
		return string([]rune(formatted)[:100]) + "..."
	}
	return formatted
}

func summarizeResult(toolName, status, output string) string {
	if status != "done" || output == "" {
		return ""
	}
	name := strings.ToLower(toolName)
	lines := strings.Count(output, "\n") + 1
	switch name {
	case "read", "read_file", "readfile":
		if lines == 1 {
			return "1 line"
		}
		return strconv.Itoa(lines) + " lines"
	case "glob", "list", "listfiles":
		entries := countNonEmptyLines(output)
		if entries == 1 {
			return "1 entry"
		}
		return strconv.Itoa(entries) + " entries"
	case "search", "grep", "searchcode", "ripgrep":
		matches := countNonEmptyLines(output)
		if matches == 1 {
			return "1 match"
		}
		return strconv.Itoa(matches) + " matches"
	case "edit", "write", "multiedit", "applypatch", "patch":
		if IsDiffContent(output) {
			additions, deletions := GetDiffSummary(ParseDiffLines(output))
			if additions > 0 || deletions > 0 {
				return fmt.Sprintf("+%d -%d", additions, deletions)
			}
		}
		return "updated"
	}
	return ""
}

func countNonEmptyLines(text string) int {
	count := 0
	for _, line := range strings.Split(text, "\n") {
		if strings.TrimSpace(line) != "" {
			count++
		}
	}
	return count
}

// formatDuration 对应 TS：< 60s 显示 0.1s，否则 1m 30s，再否则 1h 2m 3s。
func formatToolDuration(ms int64) string {
	if ms < 0 {
		ms = 0
	}
	seconds := float64(ms) / 1000
	if seconds < 60 {
		return fmt.Sprintf("%.1fs", seconds)
	}
	totalSeconds := int64(math.Floor(seconds))
	minutes := totalSeconds / 60
	remainder := totalSeconds % 60
	if minutes < 60 {
		return fmt.Sprintf("%dm %ds", minutes, remainder)
	}
	return fmt.Sprintf("%dh %dm %ds", minutes/60, minutes%60, remainder)
}

// ---- ToolItemDisplay ----

// ToolItemDisplayProps 是单次工具调用展示的输入。
type ToolItemDisplayProps struct {
	ToolState       core.ToolCallState
	IsFirst         bool
	DefaultExpanded bool
}

// ToolItemDisplay 是单次调用展示的状态（折叠覆盖、计时、落盘路径）。
type ToolItemDisplay struct {
	Props ToolItemDisplayProps

	Override      *bool
	wasTerminal   bool
	startedAt     *int64
	endedAt       *int64
	DurationMs    *int64
	spilledPath   string
	spilledOutput string
}

// NewToolItemDisplay 创建单次调用展示状态。
func NewToolItemDisplay(props ToolItemDisplayProps) *ToolItemDisplay {
	item := &ToolItemDisplay{Props: props, wasTerminal: isTerminalStatus(props.ToolState.Status)}
	if props.DefaultExpanded {
		value := true
		item.Override = &value
	}
	return item
}

func (d *ToolItemDisplay) expanded(terminal bool) bool {
	if d.Override != nil {
		return *d.Override
	}
	return IsToolOutputExpanded() || !terminal
}

// Click 切换本次调用的折叠状态。
func (d *ToolItemDisplay) Click() {
	terminal := isTerminalStatus(d.Props.ToolState.Status)
	next := !d.expanded(terminal)
	d.Override = &next
}

func c192ToolOutputText(state core.ToolCallState) string {
	if len(state.Output) == 0 {
		return ""
	}
	parts := make([]string, 0, len(state.Output))
	for _, item := range state.Output {
		parts = append(parts, item.Content)
	}
	return uiutils.SanitizeTerminalText(strings.Join(parts, "\n"))
}

func indentBlock(lines []string) []string {
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		out = append(out, "    "+line)
	}
	return out
}

// Render 渲染单次调用的文本行。
func (d *ToolItemDisplay) Render() []string {
	theme := tuiTheme()
	state := d.Props.ToolState
	terminal := isTerminalStatus(state.Status)
	if terminal && !d.wasTerminal {
		value := false
		d.Override = &value
	}
	d.wasTerminal = terminal
	nowMs := time.Now().UnixMilli()
	if !terminal && d.startedAt == nil {
		started := nowMs
		d.startedAt = &started
	}
	if terminal && d.startedAt != nil && d.endedAt == nil && d.DurationMs == nil {
		ended := nowMs
		d.endedAt = &ended
		duration := ended - *d.startedAt
		d.DurationMs = &duration
	}
	expanded := d.expanded(terminal)
	toolName := state.ToolCall.Function.Name
	args := state.ParsedArgs
	dot := ToolDotStyleFor(state.Status, theme)
	dotColor := dot.Color
	if ToolDotIsLive(state.Status) {
		elapsed := int64(0)
		if d.startedAt != nil {
			elapsed = nowMs - *d.startedAt
		}
		if BlinkVisibleAt(elapsed) {
			dotColor = theme.Text.Primary
		} else {
			dotColor = theme.Text.Subtle
		}
	}
	dotGlyph := tuiStyle(ToolDotGlyph(dot, true), dotColor, false, false, dot.Dim)
	displayName := tools.GetToolDisplayName(toolName)
	description := uiutils.SanitizeTerminalText(describeCall(toolName, args))
	rawOutput := c192ToolOutputText(state)
	output := rawOutput
	if output == "" && state.Status == "errored" {
		output = i18n.T("tool.executionFailed", nil)
	}
	summary := summarizeResult(toolName, state.Status, output)
	shell := IsShellTool(displayName)
	fullInput := uiutils.SanitizeTerminalText(DescribeFullInput(shell, args))

	title := ""
	if shell && description != "" {
		title = "$ " + description
	} else {
		title = displayName
		if description != "" {
			title += ": " + description
		}
	}
	if summary != "" {
		title += " · " + summary
	}
	duration := ""
	if d.DurationMs != nil {
		duration = formatToolDuration(*d.DurationMs)
		title += " · (" + duration + ")"
	}
	lines := []string{dotGlyph + " " + title}

	if expanded && fullInput != "" {
		lines = append(lines, strings.Split(RenderToolResultBlock(fullInput, false), "\n")...)
	}
	hasDiff := IsDiffContent(output)
	notes, diff := "", ""
	if hasDiff {
		notes, diff = SeparateDiffAndNotes(output)
	}
	if hasDiff {
		block := make([]string, 0)
		if notes != "" {
			block = append(block, notes, "")
		}
		block = append(block, RenderToolDiffView(ToolDiffViewProps{
			DiffContent: diff,
			Expanded:    expanded,
			CustomTheme: ptrTheme(theme),
		})...)
		lines = append(lines, strings.Split(RenderToolResultBlock(strings.Join(block, "\n"), false), "\n")...)
	} else if output != "" {
		preview := PlanOutput(output, OutputPreviewOptions{Expanded: expanded, KeepTail: state.Status == "errored"})
		existingSavedPath, hasSavedPath := SavedToolOutputPath(rawOutput)
		if !hasSavedPath {
			existingSavedPath = ""
		}
		savedPath := existingSavedPath
		if savedPath == "" {
			savedPath = d.spilledPath
		}
		if expanded && terminal && preview.HiddenBelow > 0 && rawOutput != "" {
			if existingSavedPath == "" && d.spilledOutput != rawOutput {
				d.spilledOutput = rawOutput
				if path := tools.SpillToolOutput(toolName, rawOutput); path != nil {
					d.spilledPath = *path
					savedPath = *path
				}
			}
		}
		toggleHint := ""
		if preview.HiddenAbove > 0 {
			lineWord := i18n.T("diff.lines", nil)
			if preview.HiddenAbove == 1 {
				lineWord = i18n.T("diff.line", nil)
			}
			toggleHint = i18n.T("diff.earlierLines", map[string]any{"count": preview.HiddenAbove, "line": lineWord})
		} else if expanded && output != "" {
			toggleHint = i18n.T("diff.clickToCollapse", nil)
		}
		block := make([]string, 0, len(preview.Lines)+3)
		if preview.HiddenAbove > 0 {
			block = append(block, toggleHint)
		}
		block = append(block, preview.Lines...)
		if preview.HiddenBelow > 0 {
			block = append(block, OmittedOutputHint(preview.HiddenBelow, savedPath, terminal))
		}
		if preview.HiddenAbove == 0 && expanded && output != "" {
			block = append(block, toggleHint)
		}
		lines = append(lines, strings.Split(RenderToolResultBlock(strings.Join(block, "\n"), false), "\n")...)
	}
	return lines
}

// RenderToolItemDisplay 创建状态并渲染一次调用。
func RenderToolItemDisplay(props ToolItemDisplayProps) []string {
	return NewToolItemDisplay(props).Render()
}

// ---- ToolGroupDisplay ----

// ToolGroupThinking 是聚合行前导的思考信息。
type ToolGroupThinking struct {
	ThinkingMs      *int64
	ThinkingStartAt *int64
	Text            string
	HasThinking     bool
	ThinkingActive  bool
}

// ToolGroupDisplayProps 是工具分组展示的输入。
type ToolGroupDisplayProps struct {
	ToolStates []core.ToolCallState
	Thinking   *ToolGroupThinking
	// Width 是展开面板铺背景时的终端宽度；0 表示不铺背景。
	Width int
}

// ToolGroupDisplay 是工具分组展示的状态。
type ToolGroupDisplay struct {
	Props    ToolGroupDisplayProps
	Override *bool
	items    map[string]*ToolItemDisplay
	now      func() int64
}

// NewToolGroupDisplay 创建工具分组展示状态。
func NewToolGroupDisplay(props ToolGroupDisplayProps) *ToolGroupDisplay {
	return &ToolGroupDisplay{Props: props, items: map[string]*ToolItemDisplay{}, now: func() int64 { return time.Now().UnixMilli() }}
}

var c192ActiveStatuses = map[string]bool{"generating": true, "generated": true, "calling": true}

// Click 切换分组的展开状态。
func (g *ToolGroupDisplay) Click() {
	expanded := g.expanded()
	next := !expanded
	g.Override = &next
}

func (g *ToolGroupDisplay) expanded() bool {
	if g.Override != nil {
		return *g.Override
	}
	return IsToolOutputExpanded()
}

func (g *ToolGroupDisplay) itemFor(state core.ToolCallState, index int, defaultExpanded bool) *ToolItemDisplay {
	key := state.ToolCallID
	if key == "" {
		key = fmt.Sprintf("tool-%d", index)
	}
	item, ok := g.items[key]
	if !ok {
		item = NewToolItemDisplay(ToolItemDisplayProps{ToolState: state, DefaultExpanded: defaultExpanded})
		g.items[key] = item
		return item
	}
	item.Props = ToolItemDisplayProps{ToolState: state, DefaultExpanded: defaultExpanded}
	return item
}

// Render 渲染工具分组文本行；无工具调用时返回 nil。
func (g *ToolGroupDisplay) Render() []string {
	if len(g.Props.ToolStates) == 0 {
		return nil
	}
	expanded := g.expanded()
	thinking := g.Props.Thinking
	thinkingStartAt := int64(0)
	hasThinkingStart := false
	if thinking != nil && thinking.ThinkingStartAt != nil {
		thinkingStartAt = *thinking.ThinkingStartAt
		hasThinkingStart = true
	}
	ticking := thinking != nil && thinking.ThinkingActive && hasThinkingStart
	hasThinking := thinking != nil && (thinking.HasThinking || strings.TrimSpace(thinking.Text) != "" || ticking)
	if len(g.Props.ToolStates) == 1 && !hasThinking {
		item := g.itemFor(g.Props.ToolStates[0], 0, false)
		if g.Override != nil {
			item.Override = g.Override
		}
		return item.Render()
	}
	zh := i18n.GetLocale() == i18n.LocaleZhCN
	aggregatable := make([]util.AggregatableToolCall, 0, len(g.Props.ToolStates))
	for _, state := range g.Props.ToolStates {
		name := state.ToolCall.Function.Name
		aggregatable = append(aggregatable, util.AggregatableToolCall{
			Status:   state.Status,
			ToolCall: util.AggregatableToolCallInfo{Function: &util.AggregatableToolFunction{Name: name}},
		})
	}
	aggregate := util.AggregateToolCalls(aggregatable)
	var thinkingMs *int64
	if thinking != nil {
		if ticking {
			value := g.now() - thinkingStartAt
			if value < 0 {
				value = 0
			}
			thinkingMs = &value
		} else {
			thinkingMs = thinking.ThinkingMs
		}
	}
	parts := util.FormatToolAggregateParts(aggregate, util.FormatToolAggregateOptions{
		ThinkingMs:     thinkingMs,
		Locale:         map[bool]string{true: "zh", false: "en"}[zh],
		HasThinking:    hasThinking,
		ThinkingActive: thinking != nil && thinking.ThinkingActive,
	})
	mainTexts := []string{}
	tailParts := []util.ToolAggregatePart{}
	for _, part := range parts {
		if part.Kind == "thinking" || part.Kind == "category" {
			mainTexts = append(mainTexts, part.Text)
		} else if part.Kind == "failed" || part.Kind == "canceled" {
			tailParts = append(tailParts, part)
		}
	}
	joiner := ", "
	if zh {
		joiner = "，"
	}
	th := tuiTheme()
	lineText := tuiStyle(strings.Join(mainTexts, joiner), th.Text.Secondary, false, true, false)
	for _, part := range tailParts {
		color := th.Status.Error
		if part.Kind == "canceled" {
			color = th.Status.Warning
		}
		lineText += " · " + tuiStyle(part.Text, color, false, false, false)
	}
	line := "  " + lineText

	lines := []string{line}
	if expanded && thinking != nil && strings.TrimSpace(thinking.Text) != "" {
		for _, thoughtLine := range strings.Split(uiutils.SanitizeTerminalText(thinking.Text), "\n") {
			if thoughtLine == "" {
				lines = append(lines, "   ")
			} else {
				lines = append(lines, "  "+thoughtLine)
			}
		}
	}
	for index, state := range g.Props.ToolStates {
		if !expanded && !c192ActiveStatuses[state.Status] && state.Status != "errored" {
			continue
		}
		item := g.itemFor(state, index, expanded)
		lines = append(lines, item.Render()...)
	}
	if expanded && g.Props.Width > 0 {
		for index := 1; index < len(lines); index++ {
			lines[index] = padLineBackground(lines[index], th.Background.Composer, g.Props.Width)
		}
	}
	return lines
}

// RenderToolGroupDisplay 创建状态并渲染工具分组。
func RenderToolGroupDisplay(props ToolGroupDisplayProps) []string {
	return NewToolGroupDisplay(props).Render()
}

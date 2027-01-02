// 技能面板（/skills）：列出 markdown 技能、按关键词过滤、Enter 运行、Space 启用/禁用。
// TS 版依赖 Ink 与异步加载；Go 版同步加载技能列表并渲染纯文本行。
//
// 来源：extensions/cli/src/ui/SkillsBrowser.tsx
package ui

import (
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
	coreutils "github.com/linanwanttodo/TNT/internal/core/utils"
)

const skillsMaxVisibleRows = 10

// SkillsBrowserProps 是技能面板的渲染属性。
type SkillsBrowserProps struct {
	OnCancel func()
	OnRun    func(input string)
	Columns  int
}

// SkillsBrowserStatus 是面板底部的一次性提示。
type SkillsBrowserStatus struct {
	Message string
	Error   bool
}

// SkillsBrowser 是技能面板状态。
type SkillsBrowser struct {
	Props SkillsBrowserProps

	skills      []coreutils.Skill
	loaded      bool
	diagnostics []coreutils.SkillDiagnostic
	query       string
	selected    int
	status      *SkillsBrowserStatus
}

// NewSkillsBrowser 创建面板并同步加载技能（TS 是 mounted 后异步加载，结果相同）。
func NewSkillsBrowser(props SkillsBrowserProps) *SkillsBrowser {
	browser := &SkillsBrowser{Props: props}
	browser.Reload()
	return browser
}

// Reload 重新读取技能与诊断。
func (b *SkillsBrowser) Reload() {
	loaded := coreutils.LoadMarkdownSkills()
	b.skills = loaded.Skills
	b.diagnostics = loaded.Diagnostics
	b.loaded = true
	b.clampSelected()
}

func (b *SkillsBrowser) allRows() []SkillRow { return toSkillRows(b.skills) }
func (b *SkillsBrowser) rows() []SkillRow    { return filterSkillRows(b.allRows(), b.query) }

func (b *SkillsBrowser) clampSelected() {
	rows := b.rows()
	if len(rows) == 0 {
		b.selected = 0
		return
	}
	if b.selected > len(rows)-1 {
		b.selected = len(rows) - 1
	}
	if b.selected < 0 {
		b.selected = 0
	}
}

func (b *SkillsBrowser) toggleSelected(row SkillRow) {
	if row.AbsolutePath == "" {
		return
	}
	enabled := !row.Enabled
	coreutils.SetSkillEnabled(row.AbsolutePath, enabled)
	key := "skills.disabledDone"
	if enabled {
		key = "skills.enabledDone"
	}
	b.status = &SkillsBrowserStatus{Message: i18n.T(key, map[string]any{"name": row.Name})}
	b.Reload()
}

func (b *SkillsBrowser) runSelected(row SkillRow) {
	if !row.Enabled {
		b.status = &SkillsBrowserStatus{
			Message: i18n.T("skills.browser.disabledRun", map[string]any{"name": row.Name}),
			Error:   true,
		}
		return
	}
	if b.Props.OnRun != nil {
		b.Props.OnRun(i18n.T("skills.browser.loadPrompt", map[string]any{"name": row.Name}))
	}
}

// HandleKey 处理面板按键。
func (b *SkillsBrowser) HandleKey(input string, key lo18Key) {
	rows := b.rows()
	if key.Escape || (key.Ctrl && input == "c") {
		if b.Props.OnCancel != nil {
			b.Props.OnCancel()
		}
		return
	}
	if key.UpArrow {
		if b.selected > 0 {
			b.selected--
		}
		return
	}
	if key.DownArrow {
		if b.selected < len(rows)-1 {
			b.selected++
		}
		return
	}
	if key.Return {
		if b.selected >= 0 && b.selected < len(rows) {
			b.runSelected(rows[b.selected])
		}
		return
	}
	if input == " " && b.query == "" {
		if b.selected >= 0 && b.selected < len(rows) {
			b.toggleSelected(rows[b.selected])
		}
		return
	}
	if key.Backspace || key.Delete {
		runes := []rune(b.query)
		if len(runes) > 0 {
			b.query = string(runes[:len(runes)-1])
		}
		b.selected = 0
		return
	}
	if !key.Ctrl && !key.Meta && input != "" && strings.TrimSpace(input) != "" {
		b.query += input
		b.selected = 0
	}
}

// View 渲染技能面板文本（全屏圆角框 + 主题配色）。
func (b *SkillsBrowser) View() string {
	th := currentUIThemeTokens()
	columns := b.Props.Columns
	if columns <= 0 {
		columns = CurrentTerminalSize().Columns
	}
	if !b.loaded {
		return i18n.T("skills.browser.loading", nil)
	}
	allRows := b.allRows()
	rows := b.rows()
	lines := []string{
		ScreenDim(i18n.T("skills.browser.searchLabel", nil)) +
			uiStyle(b.query, th.TextPrimary, "", false, false, false, false, false) +
			ScreenValue("_"),
	}
	if len(b.diagnostics) > 0 {
		lines = append(lines, uiStyle(i18n.T("skills.browser.warnings", map[string]any{"count": len(b.diagnostics)}), th.StatusWarning, "", false, false, false, false, false))
	}
	lines = append(lines, "")
	if len(b.skills) == 0 {
		lines = append(lines, uiStyle(i18n.T("skills.none", nil), th.TextSecondary, "", false, false, false, false, true))
	}
	if len(b.skills) > 0 && len(rows) == 0 {
		lines = append(lines, uiStyle(i18n.T("plugins.browser.noMatches", nil), th.TextSecondary, "", false, false, false, false, true))
	}
	capacity := shellBodyCapacity(CurrentTerminalSize().Rows, true, false, true)
	fixedRows := 2 // 搜索行 + 空行
	if len(b.diagnostics) > 0 {
		fixedRows++
	}
	if len(b.skills) == 0 || len(rows) == 0 {
		fixedRows++
	}
	maxVisibleRows := (capacity - fixedRows - 2) / 2 // 每项占两行，再留尾部空行与状态行
	if maxVisibleRows < 1 {
		maxVisibleRows = skillsMaxVisibleRows
	}
	windowStart := maxInt(0, minInt(b.selected-(maxVisibleRows-1), len(rows)-maxVisibleRows))
	visible := rows
	if len(rows) > maxVisibleRows {
		end := minInt(len(rows), windowStart+maxVisibleRows)
		visible = rows[windowStart:end]
	}
	check := CurrentSymbols().Check
	for index, row := range visible {
		isSelected := windowStart+index == b.selected
		prefix := "  "
		if isSelected {
			prefix = "> "
		}
		mark := " "
		if row.Enabled {
			mark = check
		}
		line := prefix + mark + " " + lo18PadRight(row.Name, 24) + " [" + row.Group + "] " + row.Description
		if row.ExplicitOnly {
			line += " [" + i18n.T("skills.explicitOnly", nil) + "]"
		}
		if !row.Enabled {
			line += " [" + i18n.T("plugin.stateDisabled", nil) + "]"
		}
		if isSelected {
			lines = append(lines, ScreenBlock(line, columns))
		} else {
			lines = append(lines, uiStyle(line, th.TextPrimary, "", false, false, false, false, false))
		}
		lines = append(lines, uiStyle("      "+row.Path, th.TextSecondary, "", false, false, false, false, true))
	}
	lines = append(lines, "")
	if b.status != nil {
		lines = append(lines, uiStyle(b.status.Message, th.StatusSuccess, "", false, false, false, false, false))
	}
	hints := i18n.T("skills.browser.hints", nil)
	if len(rows) > 0 {
		hints = hints + " (" + itoa(minInt(b.selected+1, len(rows))) + "/" + itoa(len(rows)) + ")"
	}
	return strings.Join(RenderScreenShell(ScreenShellProps{
		Title:   i18n.T("skills.browser.title", map[string]any{"count": len(allRows)}),
		Body:    lines,
		Footer:  hints,
		Columns: columns,
	}), "\n")
}

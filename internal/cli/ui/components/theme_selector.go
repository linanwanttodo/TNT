// 主题选择器：按 Claude Code 的顺序列出主题，上下键实时预览、Enter 提交、
// ctrl+t 切换语法高亮，底部用示例 diff 展示当前配色。
//
// 主题令牌复用 internal/cli/ui/theme 的共享实现，这里只保留组件层需要的包装与持久化辅助。
//
// 来源：extensions/cli/src/ui/components/ThemeSelector.tsx
package components

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"github.com/linanwanttodo/TNT/internal/cli/ui"
	"github.com/linanwanttodo/TNT/internal/cli/ui/theme"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/settings"
)

// Theme 复用 theme 子包的主题令牌（对应 theme/tokens.ts 的 Theme）。
type Theme = theme.Theme

// 内置主题从 theme 子包透出，保持组件层原有导出名。
var (
	DarkTheme         = theme.DarkTheme
	TencentDarkTheme  = theme.TencentDarkTheme
	TencentLightTheme = theme.TencentLightTheme
)

// BuiltInThemeNames 是内置主题名。
var BuiltInThemeNames = []string{
	"dark", "light", "dark-colorblind", "light-colorblind", "dark-ansi", "light-ansi",
	"tencent-dark", "tencent-light", "claude",
}

// ThemeFileFor 返回用户主题文件路径（<globalDir>/themes/<name>.json）。
func ThemeFileFor(name string) string { return theme.ThemeFileFor(name) }

// GetTheme 按名字解析主题，行为由 theme 子包统一维护。
func GetTheme(name string) Theme { return theme.GetTheme(name) }

// ThemeOption 是选择器的一行。
type ThemeOption struct {
	ID        string
	Name      string
	ThemeName string
}

func c192ThemeSymbols() (selected, check string) {
	symbols := ui.SymbolsFor(os.Getenv("TNT_SYMBOLS"))
	return symbols.Selected, symbols.Check
}

func c192ThemeOptions() []ThemeOption {
	return []ThemeOption{
		{ID: "auto", Name: i18n.T("theme.auto", nil), ThemeName: "auto"},
		{ID: "dark", Name: i18n.T("theme.dark", nil), ThemeName: "dark"},
		{ID: "light", Name: i18n.T("theme.light", nil), ThemeName: "light"},
		{ID: "dark-colorblind", Name: i18n.T("theme.darkColorblind", nil), ThemeName: "dark-colorblind"},
		{ID: "light-colorblind", Name: i18n.T("theme.lightColorblind", nil), ThemeName: "light-colorblind"},
		{ID: "dark-ansi", Name: i18n.T("theme.darkAnsi", nil), ThemeName: "dark-ansi"},
		{ID: "light-ansi", Name: i18n.T("theme.lightAnsi", nil), ThemeName: "light-ansi"},
		{ID: "__custom__", Name: i18n.T("theme.custom", nil), ThemeName: "custom"},
	}
}

const c192SampleDiff = `diff --git a/greet.js b/greet.js
index 83db48f..bf2d4f3 100644
--- a/greet.js
+++ b/greet.js
@@ -1,3 +1,3 @@
 function greet() {
-  return "Hello, World!";
+  return "Hello, Claude!";
 }`

// ThemeOptionID 把当前显示主题映射到代表它的选项 id。
func ThemeOptionID(theme Theme) string {
	for _, option := range c192ThemeOptions() {
		if option.ID != "__custom__" && theme == GetTheme(option.ThemeName) {
			return option.ID
		}
	}
	return "dark"
}

// ThemeSelectorProps 是主题选择器的输入。
type ThemeSelectorProps struct {
	OnPreview    func(themeName string)
	OnCancel     func()
	OnSelect     func(themeName string)
	CurrentTheme *Theme
	Columns      int
}

// ThemeSelector 是主题选择器的状态。
type ThemeSelector struct {
	Props ThemeSelectorProps

	SelectedIndex int
	CurrentID     string
	SyntaxEnabled bool
}

// NewThemeSelector 创建选择器，并从持久化设置解析「当前」标记。
func NewThemeSelector(props ThemeSelectorProps) *ThemeSelector {
	current := DarkTheme
	if props.CurrentTheme != nil {
		current = *props.CurrentTheme
	}
	s := &ThemeSelector{Props: props, SyntaxEnabled: true}
	saved, _ := c192ReadThemeSetting()
	if saved != "" && c192HasThemeOption(saved) {
		s.CurrentID = saved
	} else {
		s.CurrentID = ThemeOptionID(current)
	}
	return s
}

func c192HasThemeOption(id string) bool {
	for _, option := range c192ThemeOptions() {
		if option.ID == id {
			return true
		}
	}
	return false
}

func (s *ThemeSelector) currentTheme() Theme {
	if s.Props.CurrentTheme != nil {
		return *s.Props.CurrentTheme
	}
	return DarkTheme
}

func (s *ThemeSelector) previewedTheme() Theme {
	options := c192ThemeOptions()
	if s.SelectedIndex >= 0 && s.SelectedIndex < len(options) {
		option := options[s.SelectedIndex]
		if option.ID != "__custom__" {
			return GetTheme(option.ThemeName)
		}
	}
	return GetTheme("")
}

func (s *ThemeSelector) selectIndex(next int) {
	options := c192ThemeOptions()
	if len(options) == 0 {
		return
	}
	next = (next%len(options) + len(options)) % len(options)
	s.SelectedIndex = next
	if options[next].ID != "__custom__" && s.Props.OnPreview != nil {
		s.Props.OnPreview(options[next].ThemeName)
	}
}

// HandleUp 上移一行并预览；从第一行回绕到末行。
func (s *ThemeSelector) HandleUp() {
	options := c192ThemeOptions()
	if len(options) == 0 {
		return
	}
	next := s.SelectedIndex - 1
	if next < 0 {
		next = len(options) - 1
	}
	s.selectIndex(next)
}

// HandleDown 下移一行并预览；从末行回绕到第一行。
func (s *ThemeSelector) HandleDown() {
	options := c192ThemeOptions()
	if len(options) == 0 {
		return
	}
	next := s.SelectedIndex + 1
	if next >= len(options) {
		next = 0
	}
	s.selectIndex(next)
}

// HandleEscape 取消选择并恢复原主题。
func (s *ThemeSelector) HandleEscape() {
	if s.Props.OnCancel != nil {
		s.Props.OnCancel()
	}
}

// HandleConfirm 提交当前行；自定义项会写出 custom.json 并持久化。
func (s *ThemeSelector) HandleConfirm() {
	options := c192ThemeOptions()
	if s.SelectedIndex < 0 || s.SelectedIndex >= len(options) {
		return
	}
	option := options[s.SelectedIndex]
	if option.ID == "__custom__" {
		s.commitCustom()
		return
	}
	if s.Props.OnSelect != nil {
		s.Props.OnSelect(option.ThemeName)
	}
}

// HandleToggleSyntax 切换语法高亮开关（ctrl+t）。
func (s *ThemeSelector) HandleToggleSyntax() {
	s.SyntaxEnabled = !s.SyntaxEnabled
}

func (s *ThemeSelector) commitCustom() {
	current := s.currentTheme()
	file := ThemeFileFor("custom")
	func() {
		defer func() {
			// 写出失败时回退到当前行的主题名。
			if recover() != nil {
				options := c192ThemeOptions()
				fallback := "dark"
				if s.SelectedIndex >= 0 && s.SelectedIndex < len(options) {
					fallback = options[s.SelectedIndex].ThemeName
				}
				if s.Props.OnSelect != nil {
					s.Props.OnSelect(fallback)
				}
			}
		}()
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			panic(err)
		}
		data, err := json.MarshalIndent(current, "", "  ")
		if err != nil {
			panic(err)
		}
		if err := os.WriteFile(file, data, 0o644); err != nil {
			panic(err)
		}
		if err := settings.WriteSettingsValue(c192ThemeSettingsPath(), "ui.theme", "custom"); err != nil {
			panic(err)
		}
		if s.Props.OnSelect != nil {
			s.Props.OnSelect("custom")
		}
	}()
}

// View 渲染主题选择器文本行。
func (s *ThemeSelector) View() []string {
	columns := s.Props.Columns
	if columns <= 0 {
		columns = CurrentTerminalSize().Columns
	}
	columns = columns - 4
	if columns < 20 {
		columns = 20
	}
	options := c192ThemeOptions()
	selectedMark, checkMark := c192ThemeSymbols()
	lines := make([]string, 0, len(options)+12)
	lines = append(lines, i18n.T("theme.title", nil))
	lines = append(lines, i18n.T("theme.subtitle", nil))
	lines = append(lines, " ")
	for index, option := range options {
		isSelected := index == s.SelectedIndex
		isCurrent := s.CurrentID == option.ID
		marker := "  "
		if isSelected {
			marker = selectedMark + " "
		}
		check := "  "
		if isCurrent {
			check = checkMark + " "
		}
		lines = append(lines, marker+check+option.Name)
	}
	divider := strings.Repeat("─", c192MaxInt(20, columns/2))
	lines = append(lines, divider)
	s.previewedTheme()
	diffLines := RenderToolDiffView(ToolDiffViewProps{
		DiffContent: c192SampleDiff,
		Expanded:    true,
		CustomTheme: ptrTheme(s.previewedThemeForSyntax()),
	})
	for _, line := range diffLines {
		lines = append(lines, " "+line)
	}
	lines = append(lines, divider)
	previewed := s.previewedTheme()
	syntaxName := previewed.SyntaxName
	action := i18n.T("theme.syntaxEnable", nil)
	if s.SyntaxEnabled {
		action = i18n.T("theme.syntaxDisable", nil)
	} else {
		syntaxName = "none"
	}
	lines = append(lines, i18n.T("theme.syntaxLine", map[string]any{"name": syntaxName, "action": action}))
	lines = append(lines, i18n.T("theme.footer", nil))
	return lines
}

func (s *ThemeSelector) previewedThemeForSyntax() Theme {
	previewed := s.previewedTheme()
	if s.SyntaxEnabled {
		return previewed
	}
	syntax := ui.SyntaxHighlighterTheme{
		Keyword: previewed.Text.Primary, String: previewed.Text.Primary, Comment: previewed.Text.Secondary,
		Number: previewed.Text.Primary, Operator: previewed.Text.Primary, Punctuation: previewed.Text.Primary,
		Function: previewed.Text.Primary, Variable: previewed.Text.Primary, Property: previewed.Text.Primary,
		Class: previewed.Text.Primary, Constant: previewed.Text.Primary, Regex: previewed.Text.Primary,
		Default: previewed.Text.Primary,
	}
	previewed.Syntax = theme.SyntaxTheme(syntax)
	return previewed
}

func ptrTheme(theme Theme) *Theme { return &theme }

// ---- 持久化辅助（测试可覆盖的注入点） ----

var (
	c192ThemeSettingsPath = func() string {
		return settings.GetUserSettingsPath("")
	}
	c192ReadThemeSetting = func() (string, bool) {
		return settings.ReadSettingsString("theme", "", "")
	}
	c192WriteThemeValue = func(themeName string) error {
		return settings.WriteSettingsValue(c192ThemeSettingsPath(), "ui.theme", themeName)
	}
)

// PersistThemeChoice 按选择器的提交方式持久化主题。
func PersistThemeChoice(themeName string) {
	_ = c192WriteThemeValue(themeName)
}

// ReadPersistedTheme 返回选择器应标记为已保存的主题；未保存返回空串。
func ReadPersistedTheme() string {
	saved, ok := c192ReadThemeSetting()
	if !ok || saved == "" {
		return ""
	}
	normalized := strings.ToLower(strings.TrimSpace(saved))
	if c192HasThemeOption(normalized) {
		return normalized
	}
	if info, err := os.Stat(ThemeFileFor(normalized)); err == nil && info != nil {
		return normalized
	}
	return ""
}

// ThemeOfChoice 把选择器选项解析为主题；auto 按检测到的明暗选择。
func ThemeOfChoice(choice string, detectedIsDark *bool) Theme {
	if choice == "auto" {
		if detectedIsDark != nil && !*detectedIsDark {
			return GetTheme("light")
		}
		return GetTheme("dark")
	}
	return GetTheme(choice)
}

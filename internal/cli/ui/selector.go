// 通用选择器：可搜索列表、上下循环导航、Enter 选中、Esc 取消。
// TS 版是 Ink/React 受控组件；Go 版把同样的状态机与文案渲染成纯文本行，
// 按键通过 HandleKey 同步处理，便于 Bubble Tea 与测试直接驱动。
//
// 来源：extensions/cli/src/ui/Selector.tsx
package ui

import (
	"os"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

func getEnv(name string) string { return os.Getenv(name) }

// lo18Key 是归一化后的按键，字段语义与 Ink 的 Key 对象一致。
// 多个文件共用（同包私有），前缀避免与并行线程的文件重名。
type lo18Key struct {
	Input      string
	Escape     bool
	Ctrl       bool
	Meta       bool
	Shift      bool
	Return     bool
	Backspace  bool
	Delete     bool
	UpArrow    bool
	DownArrow  bool
	LeftArrow  bool
	RightArrow bool
	Tab        bool
	ShiftTab   bool
	PageUp     bool
	PageDown   bool
	CtrlEnd    bool
	Home       bool
	End        bool
	WheelUp    bool
	WheelDown  bool
	Click      bool
	ClickUp    bool
	MouseX     int
	MouseY     int
}

// lo18Theme 是这些视图需要的最少主题字段（完整主题在 theme 子包由另一子批次移植）。
type lo18Theme struct {
	Accent          string
	User            string
	Claude          string
	ClaudeShimmer   string
	Permission      string
	Suggestion      string
	TextPrimary     string
	TextSecondary   string
	TextSubtle      string
	StatusSuccess   string
	StatusError     string
	StatusWarning   string
	StatusRunning   string
	StatusIdle      string
	BorderDefault   string
	BorderFocus     string
	BackgroundCompo string
}

// lo18DefaultTheme 对应 TS 的 darkTheme。
var lo18DefaultTheme = lo18Theme{
	Accent:          "#5ac8fa",
	User:            "#5ac8fa",
	Claude:          "#ff9f43",
	ClaudeShimmer:   "#ffc078",
	Permission:      "#af87ff",
	Suggestion:      "#8a8a8a",
	TextPrimary:     "#ffffff",
	TextSecondary:   "#a0a0a0",
	TextSubtle:      "#6c6c6c",
	StatusSuccess:   "green",
	StatusError:     "red",
	StatusWarning:   "yellow",
	StatusRunning:   "cyan",
	StatusIdle:      "gray",
	BorderDefault:   "gray",
	BorderFocus:     "cyan",
	BackgroundCompo: "#1e1e1e",
}

// lo18Symbols 是终端符号预设的最小实现（symbols.ts 由并行子批次移植）。
type lo18SymbolSet struct {
	Selected string
	Bullet   string
	Ring     string
	Check    string
	Thinking string
	Spinner  []string
}

var lo18UnicodeSymbols = lo18SymbolSet{
	Selected: "\u276F",
	Bullet:   "\u25CF",
	Ring:     "\u25CB",
	Check:    "\u2713",
	Thinking: "\u25D0",
	Spinner: []string{
		"\u280B", "\u2819", "\u2839", "\u2838", "\u283C",
		"\u2834", "\u2826", "\u2827", "\u2807", "\u280F",
	},
}

var lo18AsciiSymbols = lo18SymbolSet{
	Selected: ">",
	Bullet:   "*",
	Ring:     "o",
	Check:    "v",
	Thinking: "~",
	Spinner:  []string{"|", "/", "-", "\\"},
}

var lo18NerdSymbols = lo18SymbolSet{
	Selected: "\uF054",
	Bullet:   "\uF111",
	Ring:     "\uF10C",
	Check:    "\uF00C",
	Thinking: "\uF042",
	Spinner:  lo18UnicodeSymbols.Spinner,
}

func lo18Symbols() lo18SymbolSet {
	switch strings.ToLower(strings.TrimSpace(getEnv("TNT_SYMBOLS"))) {
	case "ascii":
		return lo18AsciiSymbols
	case "nerd":
		return lo18NerdSymbols
	default:
		return lo18UnicodeSymbols
	}
}

// lo18PadRight 按 JS padEnd 的宽度语义补空格（按 rune 计）。
func lo18PadRight(value string, width int) string {
	runes := []rune(value)
	if len(runes) >= width {
		return value
	}
	return value + strings.Repeat(" ", width-len(runes))
}

// SelectorOption 是列表项，与 TS 的 SelectorOption 一致。
type SelectorOption struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	DisplaySuffix string `json:"displaySuffix,omitempty"`
}

// SelectorProps 是选择器的渲染属性与回调。
type SelectorProps struct {
	Title          string
	Options        []SelectorOption
	SelectedIndex  int
	Loading        bool
	Error          string
	LoadingMessage string
	Notice         string
	CurrentID      string
	Searchable     bool
	OnSelect       func(option SelectorOption)
	OnCancel       func()
	OnNavigate     func(index int)
	RenderOption   func(option SelectorOption, selected, current bool) string
}

// Selector 是可搜索选择器的状态。
type Selector struct {
	Props SelectorProps

	query      string
	matchIndex int
}

// NewSelector 创建一个选择器；loadingMessage 缺省时用文案 key。
func NewSelector(props SelectorProps) *Selector {
	if props.LoadingMessage == "" {
		props.LoadingMessage = i18n.T("selector.loading", nil)
	}
	return &Selector{Props: props}
}

func selectorOptionMatches(option SelectorOption, needle string) bool {
	if strings.Contains(strings.ToLower(option.Name), needle) {
		return true
	}
	if strings.Contains(strings.ToLower(option.ID), needle) {
		return true
	}
	return strings.Contains(strings.ToLower(option.DisplaySuffix), needle)
}

func (s *Selector) visibleOptions() ([]SelectorOption, bool) {
	needle := strings.ToLower(strings.TrimSpace(s.query))
	searching := s.Props.Searchable && len(needle) > 0
	if !searching {
		return s.Props.Options, false
	}
	visible := make([]SelectorOption, 0, len(s.Props.Options))
	for _, option := range s.Props.Options {
		if selectorOptionMatches(option, needle) {
			visible = append(visible, option)
		}
	}
	return visible, true
}

// HandleKey 处理一次按键；loading/error 时只接受 Esc/Ctrl+C。
func (s *Selector) HandleKey(input string, key lo18Key) {
	if s.Props.Loading || s.Props.Error != "" {
		if key.Escape || (key.Ctrl && input == "c") {
			if s.Props.OnCancel != nil {
				s.Props.OnCancel()
			}
		}
		return
	}

	if key.Escape || (key.Ctrl && input == "c") {
		if s.Props.OnCancel != nil {
			s.Props.OnCancel()
		}
		return
	}

	if s.Props.Searchable {
		if key.Ctrl && input == "u" {
			s.query = ""
			if visible, searching := s.visibleOptions(); searching && s.matchIndex > len(visible)-1 {
				s.matchIndex = maxInt(0, len(visible)-1)
			}
			return
		}
		if key.Backspace || key.Delete {
			if len(s.query) > 0 {
				runes := []rune(s.query)
				s.query = string(runes[:len(runes)-1])
				if visible, searching := s.visibleOptions(); searching {
					s.matchIndex = clampInt(s.matchIndex, 0, maxInt(0, len(visible)-1))
				}
				return
			}
		}
		if input != "" && !key.Ctrl && !key.Meta && !key.Return && !key.UpArrow && !key.DownArrow && !key.Tab && isPrintableInput(input) {
			s.query += input
			if visible, searching := s.visibleOptions(); searching {
				s.matchIndex = clampInt(s.matchIndex, 0, maxInt(0, len(visible)-1))
			}
			return
		}
	}

	if key.Return {
		visible, searching := s.visibleOptions()
		var chosen *SelectorOption
		if searching {
			if s.matchIndex >= 0 && s.matchIndex < len(visible) {
				chosen = &visible[s.matchIndex]
			}
		} else if s.Props.SelectedIndex >= 0 && s.Props.SelectedIndex < len(s.Props.Options) {
			chosen = &s.Props.Options[s.Props.SelectedIndex]
		}
		if chosen != nil && s.Props.OnSelect != nil {
			s.Props.OnSelect(*chosen)
		}
		return
	}

	if key.UpArrow {
		visible, searching := s.visibleOptions()
		if searching {
			if s.matchIndex <= 0 {
				s.matchIndex = maxInt(0, len(visible)-1)
			} else {
				s.matchIndex--
			}
		} else if s.Props.OnNavigate != nil {
			next := s.Props.SelectedIndex - 1
			if s.Props.SelectedIndex == 0 {
				next = len(s.Props.Options) - 1
			}
			s.Props.OnNavigate(next)
		}
	} else if key.DownArrow {
		visible, searching := s.visibleOptions()
		if searching {
			length := maxInt(1, len(visible))
			s.matchIndex = (s.matchIndex + 1) % length
		} else if s.Props.OnNavigate != nil {
			next := s.Props.SelectedIndex + 1
			if s.Props.SelectedIndex == len(s.Props.Options)-1 {
				next = 0
			}
			s.Props.OnNavigate(next)
		}
	}
}

func isPrintableInput(input string) bool {
	for _, r := range input {
		if r < 0x20 {
			return false
		}
	}
	return input != ""
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func clampInt(value, low, high int) int {
	if value < low {
		return low
	}
	if value > high {
		return high
	}
	return value
}

// View 渲染选择器文本。
func (s *Selector) View() string {
	if s.Props.Loading {
		return strings.Join([]string{
			"╭────────────────────────────────────────",
			"│ " + s.Props.Title,
			"│ " + s.Props.LoadingMessage,
			"╰────────────────────────────────────────",
		}, "\n")
	}
	if s.Props.Error != "" {
		return strings.Join([]string{
			"╭────────────────────────────────────────",
			"│ " + i18n.T("selector.errorLabel", nil),
			"│ " + s.Props.Error,
			"│ " + i18n.T("selector.pressEscCancel", nil),
			"╰────────────────────────────────────────",
		}, "\n")
	}

	visible, searching := s.visibleOptions()
	highlightIndex := s.Props.SelectedIndex
	if searching {
		highlightIndex = clampInt(s.matchIndex, 0, maxInt(0, len(visible)-1))
	}

	lines := []string{s.Props.Title}
	if s.Props.Notice != "" {
		lines = append(lines, s.Props.Notice)
	}
	if s.Props.Searchable {
		lines = append(lines, i18n.T("selector.search", nil)+": "+s.query+"▋")
	}
	lines = append(lines, "")
	for index, option := range visible {
		isSelected := index == highlightIndex
		isCurrent := s.Props.CurrentID != "" && s.Props.CurrentID == option.ID
		if s.Props.RenderOption != nil {
			lines = append(lines, s.Props.RenderOption(option, isSelected, isCurrent))
			continue
		}
		prefix := "  "
		if isSelected {
			prefix = "➤ "
		}
		line := prefix + option.Name + option.DisplaySuffix
		if isCurrent {
			line += " ✔"
		}
		lines = append(lines, line)
	}
	if len(visible) == 0 {
		lines = append(lines, i18n.T("selector.noMatch", map[string]any{"query": s.query}))
	}
	lines = append(lines, "")
	if s.Props.Searchable {
		lines = append(lines, i18n.T("selector.searchHint", nil))
	} else {
		lines = append(lines, i18n.T("selector.navigateHint", nil))
	}
	return strings.Join(lines, "\n")
}

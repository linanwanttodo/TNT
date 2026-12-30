// 选区高亮调色板与应用：用实心色块与深色文字模拟终端自身选区，
// 窗口失焦时换成更安静的色块。
//
// 来源：extensions/cli/src/ui/selection/highlight.ts
package selection

import (
	"reflect"
	"sync"
)

// SelectionColors 是一组选区前景/背景色。
type SelectionColors struct {
	Background string
	Foreground string
}

// SelectionPalette 是聚焦/失焦两套选区颜色。
type SelectionPalette struct {
	Focused   SelectionColors
	Unfocused SelectionColors
}

var defaultPalette = SelectionPalette{
	Focused:   SelectionColors{Background: "#ffffff", Foreground: "#000000"},
	Unfocused: SelectionColors{Background: "#6e7681", Foreground: "#000000"},
}

var (
	paletteMu       sync.RWMutex
	palette         = defaultPalette
	terminalFocused = true
)

// SetSelectionPalette 替换当前选区调色板。
func SetSelectionPalette(next SelectionPalette) {
	paletteMu.Lock()
	palette = next
	paletteMu.Unlock()
}

// PaletteFromTheme 使用主题的 inverse 对生成选区调色板。
// theme 以 any 接收，避免 selection 包依赖 theme 包（TS tokens 反向引用 selection，
// Go 里直接导入会形成循环）。
func PaletteFromTheme(theme any) SelectionPalette {
	primary := themeField(theme, "text", "primary")
	inverse := themeField(theme, "text", "inverse")
	if inverse == "" {
		inverse = "black"
	}
	composer := themeField(theme, "background", "composer")
	return SelectionPalette{
		Focused:   SelectionColors{Background: primary, Foreground: inverse},
		Unfocused: SelectionColors{Background: composer, Foreground: primary},
	}
}

// themeField 按字段名（或 map key，大小写不敏感）取嵌套颜色值。
func themeField(theme any, group, field string) string {
	value := reflect.ValueOf(theme)
	if !value.IsValid() {
		return ""
	}
	if value.Kind() == reflect.Pointer {
		if value.IsNil() {
			return ""
		}
		value = value.Elem()
	}
	if value.Kind() == reflect.Map {
		g := value.MapIndex(reflect.ValueOf(group))
		if !g.IsValid() {
			return ""
		}
		if s, ok := g.Interface().(map[string]string); ok {
			return s[field]
		}
		return ""
	}
	if value.Kind() != reflect.Struct {
		return ""
	}
	g := value.FieldByNameFunc(func(name string) bool { return equalFold(name, group) })
	if !g.IsValid() {
		return ""
	}
	if g.Kind() == reflect.Pointer {
		if g.IsNil() {
			return ""
		}
		g = g.Elem()
	}
	if g.Kind() == reflect.Map {
		if s, ok := g.Interface().(map[string]string); ok {
			return s[field]
		}
		return ""
	}
	if g.Kind() != reflect.Struct {
		return ""
	}
	f := g.FieldByNameFunc(func(name string) bool { return equalFold(name, field) })
	if f.IsValid() && f.Kind() == reflect.String {
		return f.String()
	}
	return ""
}

func equalFold(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := 0; i < len(a); i++ {
		ca, cb := a[i], b[i]
		if 'A' <= ca && ca <= 'Z' {
			ca += 'a' - 'A'
		}
		if 'A' <= cb && cb <= 'Z' {
			cb += 'a' - 'A'
		}
		if ca != cb {
			return false
		}
	}
	return true
}

// SetTerminalFocused 标记终端窗口是否聚焦。
func SetTerminalFocused(focused bool) {
	paletteMu.Lock()
	terminalFocused = focused
	paletteMu.Unlock()
}

// IsTerminalFocused 返回终端窗口当前是否聚焦。
func IsTerminalFocused() bool {
	paletteMu.RLock()
	defer paletteMu.RUnlock()
	return terminalFocused
}

// CurrentSelectionColors 返回当前应使用的选区颜色。
func CurrentSelectionColors() SelectionColors {
	paletteMu.RLock()
	defer paletteMu.RUnlock()
	if terminalFocused {
		return palette.Focused
	}
	return palette.Unfocused
}

// SelectionStyledLine 是 Ink 的 StyledLine 中选区高亮用到的最小接口。
type SelectionStyledLine interface {
	SetBackgroundColor(index int, color string)
	SetForegroundColor(index int, color string)
}

// SelectionStyle 为单个选中单元格涂上当前调色板，而不是裸 SGR-7 反显。
func SelectionStyle(line SelectionStyledLine, index int) {
	colors := CurrentSelectionColors()
	line.SetBackgroundColor(index, colors.Background)
	line.SetForegroundColor(index, colors.Foreground)
}

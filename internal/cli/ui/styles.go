// 框样式与主题角色：选择器与对话框统一通过主题角色取边框色，
// 调色板变化可一次到达所有边框，而不是每个框钉死 ANSI 颜色名。
//
// TS 返回 Ink 的 Box props；Go 版保留同样字段的数据结构，渲染层按需读取。
//
// 来源：extensions/cli/src/ui/styles.ts
package ui

import (
	"reflect"
)

// BoxStyles 对应 Ink Box 的样式属性子集。
type BoxStyles struct {
	FlexDirection string
	PaddingX      int
	PaddingY      int
	BorderStyle   string
	BorderColor   string
}

// BaseBoxStyles 是每个主题框的基础样式（对应 TS baseBoxStyles）。
var BaseBoxStyles = BoxStyles{
	FlexDirection: "column",
	PaddingX:      2,
	PaddingY:      1,
	BorderStyle:   "round",
}

// DefaultBoxStyles 返回带边框色的基础框样式，overrides 非 nil 时覆盖字段。
func DefaultBoxStyles(borderColor string, overrides *BoxStyles) BoxStyles {
	styles := BaseBoxStyles
	styles.BorderColor = borderColor
	if overrides != nil {
		applyBoxOverrides(&styles, *overrides)
	}
	return styles
}

// ThemeRole 是框可借用主题的角色：accent 交互色、focus 强轮廓、muted 静止边框。
type ThemeRole string

const (
	ThemeRoleAccent ThemeRole = "accent"
	ThemeRoleFocus  ThemeRole = "focus"
	ThemeRoleMuted  ThemeRole = "muted"
)

// ThemeColor 按角色返回主题颜色。theme 以 any 接收以避免 ui 与 theme 包的导入环。
func ThemeColor(theme any, role ThemeRole) string {
	switch role {
	case ThemeRoleAccent:
		return readThemeColor(theme, "Accent")
	case ThemeRoleFocus:
		return readThemeColor(theme, "Border", "Focus")
	case ThemeRoleMuted:
		return readThemeColor(theme, "Border", "Default")
	}
	return ""
}

// ThemedBoxStyles 返回带主题边框色的框样式。
func ThemedBoxStyles(theme any, role ThemeRole, overrides *BoxStyles) BoxStyles {
	styles := BaseBoxStyles
	styles.BorderColor = ThemeColor(theme, role)
	if overrides != nil {
		applyBoxOverrides(&styles, *overrides)
	}
	return styles
}

func applyBoxOverrides(dst *BoxStyles, src BoxStyles) {
	if src.FlexDirection != "" {
		dst.FlexDirection = src.FlexDirection
	}
	if src.PaddingX != 0 {
		dst.PaddingX = src.PaddingX
	}
	if src.PaddingY != 0 {
		dst.PaddingY = src.PaddingY
	}
	if src.BorderStyle != "" {
		dst.BorderStyle = src.BorderStyle
	}
	if src.BorderColor != "" {
		dst.BorderColor = src.BorderColor
	}
}

func readThemeColor(theme any, path ...string) string {
	value := reflect.ValueOf(theme)
	for _, key := range path {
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
			value = value.MapIndex(reflect.ValueOf(key))
			continue
		}
		if value.Kind() != reflect.Struct {
			return ""
		}
		lower := toLowerASCII(key)
		value = value.FieldByNameFunc(func(name string) bool { return toLowerASCII(name) == lower })
	}
	if !value.IsValid() {
		return ""
	}
	if value.Kind() == reflect.Pointer {
		if value.IsNil() {
			return ""
		}
		value = value.Elem()
	}
	if value.Kind() == reflect.String {
		return value.String()
	}
	return ""
}

func toLowerASCII(s string) string {
	out := []byte(s)
	for i, c := range out {
		if 'A' <= c && c <= 'Z' {
			out[i] = c + 'a' - 'A'
		}
	}
	return string(out)
}

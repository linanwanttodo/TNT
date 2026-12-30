// 模式指示：输入框上边规则线里嵌入当前权限模式徽标（Ask/Plan/Auto/YOLO）。
//
// 来源：extensions/cli/src/ui/components/ModeIndicator.tsx
package components

import (
	uiutils "github.com/linanwanttodo/TNT/internal/cli/ui/utils"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/permissions"
	coreservices "github.com/linanwanttodo/TNT/internal/core/services"
)

type modeBadgeSpec struct {
	label string
	color func(theme compTheme) string
}

var modeBadgeTable = map[permissions.PermissionMode]modeBadgeSpec{
	permissions.PermissionModeDefault:           {label: "mode.manual", color: func(theme compTheme) string { return theme.Text.Primary }},
	permissions.PermissionModePlan:              {label: "mode.plan", color: func(theme compTheme) string { return theme.Accent }},
	permissions.PermissionModeAuto:              {label: "mode.auto", color: func(theme compTheme) string { return theme.Status.Success }},
	permissions.PermissionModeBypassPermissions: {label: "mode.bypassPermissions", color: func(theme compTheme) string { return theme.Status.Error }},
	// dontAsk 是 headless/serve 语义，不会进入 TUI；若调用方仍渲染它，标签保持诚实。
	permissions.PermissionModeDontAsk: {label: "mode.dontAsk", color: func(theme compTheme) string { return theme.Text.Secondary }},
}

// ModeIndicatorBadge 是模式徽标的标签与颜色。
type ModeIndicatorBadge struct {
	Label string
	Color string
}

// ModeBadge 返回模式徽标（对应 modeBadge(mode, theme)）。
func ModeBadge(mode permissions.PermissionMode, theme ...compTheme) ModeIndicatorBadge {
	activeTheme := compDefaultTheme
	if len(theme) > 0 {
		activeTheme = theme[0]
	}
	spec, ok := modeBadgeTable[mode]
	if !ok {
		spec = modeBadgeTable[permissions.PermissionModeDefault]
	}
	return ModeIndicatorBadge{Label: i18n.T(spec.label, nil), Color: spec.color(activeTheme)}
}

// ModeBorderColor 返回输入框边框应跟随的模式色。
func ModeBorderColor(mode permissions.PermissionMode, theme ...compTheme) string {
	return ModeBadge(mode, theme...).Color
}

// ComposerBorder 是顶部规则线的三段（ui/utils 的公共类型）。
type ComposerBorder = uiutils.ComposerBorder

// ComposeTopBorder 生成嵌入模式标签的顶部规则线（使用 ui/utils 的公共实现）。
func ComposeTopBorder(width int, label string) ComposerBorder {
	return uiutils.ComposeTopBorder(width, label)
}

// ComposeRule 是输入框下方的普通规则线（使用 ui/utils 的公共实现）。
func ComposeRule(width int) string {
	return uiutils.ComposeRule(width)
}

func currentToolPermissionMode() permissions.PermissionMode {
	result := coreservices.ServiceContainerInstance.GetSync(coreservices.ServiceNameToolPermissions)
	switch state := result.Value.(type) {
	case coreservices.ToolPermissionServiceState:
		if state.CurrentMode != "" {
			return state.CurrentMode
		}
	case *coreservices.ToolPermissionServiceState:
		if state != nil && state.CurrentMode != "" {
			return state.CurrentMode
		}
	}
	return permissions.PermissionModeAuto
}

// ModeIndicatorProps 是模式指示的属性。
type ModeIndicatorProps struct {
	Mode        permissions.PermissionMode
	BorderColor string
	Columns     int
	// ServiceMode 覆盖服务容器里的当前模式（nil 时读取服务容器）。
	ServiceMode *permissions.PermissionMode
}

// RenderModeIndicator 渲染带模式徽标的顶部规则线。
func RenderModeIndicator(props ModeIndicatorProps) string {
	currentMode := props.Mode
	if currentMode == "" {
		if props.ServiceMode != nil {
			currentMode = *props.ServiceMode
		} else {
			currentMode = currentToolPermissionMode()
		}
	}
	badge := ModeBadge(currentMode)
	lineColor := props.BorderColor
	if lineColor == "" {
		lineColor = badge.Color
	}
	columns := props.Columns
	if columns <= 0 {
		columns = 80
	}
	border := ComposeTopBorder(columns, "["+badge.Label+"]")
	return compStyle(border.Prefix, lineColor, "", false, false, false, false, false) +
		compStyle(border.Label, badge.Color, "", true, false, false, false, false) +
		compStyle(border.Suffix, lineColor, "", false, false, false, false, false)
}

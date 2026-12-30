// 右键菜单模型：条目可用性、键盘移动（跳过禁用项）与动作路由。
//
// 来源：extensions/cli/src/ui/selection/contextMenu.ts
package selection

import "os"

// ContextMenuAction 是菜单动作。
type ContextMenuAction string

const (
	ContextMenuCopy      ContextMenuAction = "copy"
	ContextMenuPaste     ContextMenuAction = "paste"
	ContextMenuSelectAll ContextMenuAction = "selectAll"
)

// ContextMenuTarget 是菜单打开的表面。
type ContextMenuTarget string

const (
	ContextMenuTargetTranscript ContextMenuTarget = "transcript"
	ContextMenuTargetComposer   ContextMenuTarget = "composer"
)

// ContextMenuAvailability 描述当前选区与目标文本状态。
type ContextMenuAvailability struct {
	HasSelection  bool
	TargetHasText bool
}

// ContextMenuLabelKey 是菜单项的 i18n key。
type ContextMenuLabelKey string

const (
	ContextMenuLabelCopy      ContextMenuLabelKey = "selection.menuCopy"
	ContextMenuLabelPaste     ContextMenuLabelKey = "selection.menuPaste"
	ContextMenuLabelSelectAll ContextMenuLabelKey = "selection.menuSelectAll"
)

// ContextMenuItem 是菜单的一行。
type ContextMenuItem struct {
	ID       ContextMenuAction
	LabelKey ContextMenuLabelKey
	Enabled  bool
}

// ContextMenuItems 构建右键菜单条目。
func ContextMenuItems(availability ContextMenuAvailability) []ContextMenuItem {
	return []ContextMenuItem{
		{ID: ContextMenuCopy, LabelKey: ContextMenuLabelCopy, Enabled: availability.HasSelection},
		{ID: ContextMenuPaste, LabelKey: ContextMenuLabelPaste, Enabled: true},
		{ID: ContextMenuSelectAll, LabelKey: ContextMenuLabelSelectAll, Enabled: availability.TargetHasText},
	}
}

// ContextMenuEnabled 报告右键菜单是否启用。
// Windows 终端和部分 Linux 配置右键即粘贴；关闭菜单可恢复该行为。
// env 为 nil 时读取进程环境；传入空 map 视为未设置变量（与 TS 传 {} 一致）。
func ContextMenuEnabled(env map[string]string) bool {
	if env == nil {
		return os.Getenv("TNT_RIGHT_CLICK_MENU") != "0"
	}
	return env["TNT_RIGHT_CLICK_MENU"] != "0"
}

// MoveMenuIndex 在菜单内移动高亮，跳过禁用项。
func MoveMenuIndex(index int, delta int, items []ContextMenuItem) int {
	if len(items) == 0 {
		return 0
	}
	next := index
	for step := 0; step < len(items); step++ {
		next = (next + delta + len(items)) % len(items)
		if items[next].Enabled {
			return next
		}
	}
	return index
}

// FirstEnabledIndex 返回第一个启用项的索引，没有时返回 0。
func FirstEnabledIndex(items []ContextMenuItem) int {
	for index, item := range items {
		if item.Enabled {
			return index
		}
	}
	return 0
}

// ContextMenuActionHandlers 注入到菜单的动作处理函数。
type ContextMenuActionHandlers struct {
	Copy      func(target ContextMenuTarget)
	Paste     func()
	SelectAll func(target ContextMenuTarget)
}

// PerformContextMenuAction 把菜单动作路由到菜单打开的表面。
func PerformContextMenuAction(action ContextMenuAction, target ContextMenuTarget, handlers ContextMenuActionHandlers) {
	switch action {
	case ContextMenuCopy:
		if handlers.Copy != nil {
			handlers.Copy(target)
		}
	case ContextMenuPaste:
		if handlers.Paste != nil {
			handlers.Paste()
		}
	default:
		if handlers.SelectAll != nil {
			handlers.SelectAll(target)
		}
	}
}

// 输入框上方的实时委托代理树：把可见行 id 同步到 SubagentBar 控制器，
// 选中行与点击打开由控制器和回调协调。
//
// 来源：extensions/cli/src/ui/components/SubagentTreeIndicator.tsx
package components

import "github.com/linanwanttodo/TNT/internal/cli/ui/contexts"

// SubagentTreeIndicatorProps 是代理树指示器的输入。
type SubagentTreeIndicatorProps struct {
	ParentSessionID string
	Active          *bool
	OnOpen          func(entryID string)
	// Entries 由 useSubagentTree hook 在 TS 提供；Go 侧由调用方注入当前事件快照。
	Entries []SubagentTreeEntry
	// Bar 是 composer 的 SubagentBar 控制器；nil 时使用分离的默认控制器。
	Bar     *contexts.SubagentBarController
	Now     func() int64
	Columns int
}

// SubagentTreeIndicator 管理控制器同步并在清理时释放高亮。
type SubagentTreeIndicator struct {
	Props SubagentTreeIndicatorProps
	bar   *contexts.SubagentBarController
}

// NewSubagentTreeIndicator 创建指示器状态。
func NewSubagentTreeIndicator(props SubagentTreeIndicatorProps) *SubagentTreeIndicator {
	bar := props.Bar
	if bar == nil {
		bar = contexts.NewSubagentBarController()
	}
	return &SubagentTreeIndicator{Props: props, bar: bar}
}

// Sync 把当前可见行 id 与打开回调写入控制器。
func (i *SubagentTreeIndicator) Sync() {
	active := true
	if i.Props.Active != nil {
		active = *i.Props.Active
	}
	now := int64(0)
	if i.Props.Now != nil {
		now = i.Props.Now()
	}
	view := SelectSubagentTreeEntries(i.Props.Entries, now, active, DefaultCollapseAfterMs)
	ids := make([]string, 0, len(view.Visible))
	for _, entry := range view.Visible {
		ids = append(ids, entry.ID)
	}
	i.bar.SetRows(ids)
	onOpen := i.Props.OnOpen
	i.bar.SetOpenHandler(func(id string) {
		if onOpen != nil {
			onOpen(id)
		}
	})
}

// Clear 在离开屏幕时清除高亮，把按键交还输入框。
func (i *SubagentTreeIndicator) Clear() {
	i.bar.Clear()
}

// Render 同步并渲染代理树。
func (i *SubagentTreeIndicator) Render() []string {
	i.Sync()
	selectedID, hasSelected := i.bar.SelectedID()
	var selected *string
	if hasSelected {
		selected = &selectedID
	}
	onOpen := i.Props.OnOpen
	return RenderSubagentTree(SubagentTreeProps{
		Entries:    i.Props.Entries,
		Active:     i.Props.Active,
		Now:        i.Props.Now,
		Columns:    i.Props.Columns,
		SelectedID: selected,
		OnOpen: func(entry SubagentTreeEntry) {
			if onOpen != nil {
				onOpen(entry.ID)
			}
		},
	})
}

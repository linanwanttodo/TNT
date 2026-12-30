// 当前活动屏幕的内容分发：按注册表找到第一个活动屏幕并渲染。
// 只有替换安装进行中才隐藏停靠区，版本检查不再隐藏输入框。
//
// 来源：extensions/cli/src/ui/components/ScreenContent.tsx
package components

import (
	"github.com/linanwanttodo/TNT/internal/cli/ui/screens"
	"github.com/linanwanttodo/TNT/internal/core/services"
)

// ScreenContentProps 是内容分发需要的最小属性集合。
type ScreenContentProps struct {
	IsScreenActive func(screen screens.ScreenID) bool
	Update         *services.UpdateServiceState
	ScreenProps    screens.ScreenProps
}

// HideScreenContent 只有在自动替换进行中（updating/updated）时才隐藏停靠区。
func HideScreenContent(state *services.UpdateServiceState) bool {
	if state == nil {
		return false
	}
	return state.IsAutoUpdate && (state.Status == services.UpdateStatusUpdating || state.Status == services.UpdateStatusUpdated)
}

// RenderScreenContent 渲染当前活动屏幕；无活动屏幕或被更新遮挡时返回 nil。
func RenderScreenContent(props ScreenContentProps) any {
	if HideScreenContent(props.Update) {
		return nil
	}
	if props.IsScreenActive == nil {
		return nil
	}
	screen, ok := screens.FindScreen(props.IsScreenActive)
	if !ok {
		return nil
	}
	return screen.Render(props.ScreenProps)
}

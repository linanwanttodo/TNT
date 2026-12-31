// 导航屏幕接线（组件侧）：主题选择器住在 components 包，ui 包不能反向依赖它，
// 因此由本包在初始化时注册 /theme 的渲染函数，wire 导入 components 后即生效。
//
// 来源：extensions/cli/src/ui/screens/registry.tsx 的 theme 条目
package components

import (
	"strings"

	"github.com/linanwanttodo/TNT/internal/cli/ui"
	"github.com/linanwanttodo/TNT/internal/cli/ui/screens"
)

// ThemeNavModel 把 ThemeSelector 适配成导航屏幕模型。
type ThemeNavModel struct {
	selector *ThemeSelector
}

// Render 返回主题选择器当前帧。
func (m *ThemeNavModel) Render() string { return strings.Join(m.selector.View(), "\n") }

// HandleKey 路由上下、Enter、Esc 与 ctrl+t。
func (m *ThemeNavModel) HandleKey(input string, key ui.KeyState) {
	switch {
	case key.Escape || (key.Ctrl && input == "c"):
		m.selector.HandleEscape()
	case key.UpArrow:
		m.selector.HandleUp()
	case key.DownArrow:
		m.selector.HandleDown()
	case key.Return:
		m.selector.HandleConfirm()
	case key.Ctrl && input == "t":
		m.selector.HandleToggleSyntax()
	}
}

// NewThemeNavModel 创建主题选择器导航模型；onSelect 为空时使用持久化默认行为。
func NewThemeNavModel(props screens.ScreenProps) *ThemeNavModel {
	return newThemeNavModelWith(props, nil)
}

func newThemeNavModelWith(props screens.ScreenProps, onSelect func(themeName string)) *ThemeNavModel {
	selector := NewThemeSelector(ThemeSelectorProps{
		OnCancel: props.CloseCurrentScreen,
		OnSelect: func(themeName string) {
			if onSelect != nil {
				onSelect(themeName)
			} else {
				PersistThemeChoice(themeName)
			}
			if props.CloseCurrentScreen != nil {
				props.CloseCurrentScreen()
			}
		},
		Columns: 100,
	})
	return &ThemeNavModel{selector: selector}
}

func init() {
	screens.ScreenRenderers[screens.ScreenTheme] = func(props screens.ScreenProps) any {
		return NewThemeNavModel(props)
	}
}

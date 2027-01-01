// Package screens 是导航上下文可解析的屏幕注册表。
//
// The screens the navigation context can resolve, as a table rather than a
// chain of identity checks. Adding a screen means adding one entry here; the
// dispatcher in `ScreenContent` does not grow.
//
// Go 侧说明：TS 版每个条目直接返回一个 React 元素；Go 的 TUI 组件（19 批）
// 与 NavigationContext（18.3）尚未全部落盘，因此本表先固定 21 个屏幕 id 与
// 分发契约，渲染函数通过 ScreenRenderers 注入（组件落地后在初始化时填入）。
//
// 来源：extensions/cli/src/ui/screens/registry.tsx
package screens

// ScreenID 是导航屏幕 id（与 TS 的 NavigationScreen 联合类型一致）。
type ScreenID string

// 全部屏幕 id。
const (
	ScreenChat      ScreenID = "chat"
	ScreenModel     ScreenID = "model"
	ScreenThinking  ScreenID = "thinking"
	ScreenAddModel  ScreenID = "addModel"
	ScreenMCP       ScreenID = "mcp"
	ScreenMCPMarket ScreenID = "mcpMarket"
	ScreenPlugins   ScreenID = "plugins"
	ScreenSkills    ScreenID = "skills"
	ScreenSession   ScreenID = "session"
	ScreenSubagents ScreenID = "subagents"
	ScreenTree      ScreenID = "tree"
	ScreenDiff      ScreenID = "diff"
	ScreenUpdate    ScreenID = "update"
	ScreenEdit      ScreenID = "edit"
	ScreenJobs      ScreenID = "jobs"
	ScreenTaskBoard ScreenID = "taskBoard"
	ScreenTeamTasks ScreenID = "teamTasks"
	ScreenExport    ScreenID = "export"
	ScreenTheme     ScreenID = "theme"
	ScreenLanguage  ScreenID = "language"
	ScreenConfig    ScreenID = "config"
	ScreenPalette   ScreenID = "palette"
	ScreenUsage     ScreenID = "usage"
)

// ScreenProps 是屏幕渲染所需属性的最小集合；完整字段见 19 批 components 包的
// ScreenContentProps。未使用的组件专属字段在接线时按需补充。
type ScreenProps struct {
	CloseCurrentScreen func()
	HandleUserMessage  func(message string)
	ShowSystemMessage  func(message string)
	// 以下为导航接线补充：打开子屏幕、切换会话与移动会话树条目。
	OpenScreen      func(id string)
	SelectSession   func(sessionID string)
	SelectTreeEntry func(entryID, mode string)
	// Columns 是当前终端列宽，供屏幕组件按宽度排版。
	Columns int
	// DiffContent 是差异查看器的内容。
	DiffContent string
	// ChatHistory 是消息编辑选择器的历史来源。
	ChatHistory []any
	// EditMessage 应用消息编辑结果。
	EditMessage func(messageIndex int, newContent string)
	// Commands 是命令面板的候选命令。
	Commands []SlashCommandItem
	// SelectedModel 是模型选择器打开时要高亮的模型名。
	SelectedModel string
	// OpenModelScreen 回到模型列表并选中给定模型名。
	OpenModelScreen func(selectedModel string)
}

// SlashCommandItem 是命令面板需要的最小命令字段。
type SlashCommandItem struct {
	Name        string
	Description string
}

// ScreenDefinition 是表里一条屏幕定义。
type ScreenDefinition struct {
	ID     ScreenID
	Render func(props ScreenProps) any
}

// ScreenRenderers 是每个屏幕的渲染函数；由组件批次在接线时注入。
// TS 里这些是内联 JSX 闭包，Go 侧投影到同一张表上。
var ScreenRenderers = map[ScreenID]func(props ScreenProps) any{}

// screensOrder 是 SCREENS 的固定顺序（与 TS 相同）。
var screensOrder = []ScreenID{
	ScreenMCP, ScreenMCPMarket, ScreenPlugins, ScreenSkills, ScreenUpdate, ScreenTheme, ScreenLanguage,
	ScreenConfig, ScreenUsage, ScreenPalette, ScreenModel, ScreenThinking, ScreenAddModel, ScreenSession,
	ScreenExport, ScreenSubagents, ScreenTree, ScreenJobs, ScreenTaskBoard, ScreenTeamTasks,
	ScreenDiff, ScreenEdit, ScreenChat,
}

// SCREENS 是当前可解析的屏幕表。
var SCREENS = func() []ScreenDefinition {
	defs := make([]ScreenDefinition, 0, len(screensOrder))
	for _, id := range screensOrder {
		screenID := id
		defs = append(defs, ScreenDefinition{ID: screenID, Render: func(props ScreenProps) any {
			render, ok := ScreenRenderers[screenID]
			if !ok || render == nil {
				return nil
			}
			return render(props)
		}})
	}
	return defs
}()

// FindReport 返回第一个 isActive 判定的屏幕定义。
func FindScreen(isActive func(screen ScreenID) bool) (ScreenDefinition, bool) {
	for _, entry := range SCREENS {
		if isActive(entry.ID) {
			return entry, true
		}
	}
	return ScreenDefinition{}, false
}

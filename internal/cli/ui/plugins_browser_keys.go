// 插件浏览器的按键处理：标签切换、列表导航、搜索输入与添加市场输入。
//
// 来源：extensions/cli/src/ui/pluginsBrowserKeys.ts
package ui

// BrowserTabs 是标签栏顺序：Plugins / Discover / Installed / Built-in / Marketplaces / Errors。
var BrowserTabs = []string{
	"plugins",
	"discover",
	"installed",
	"builtin",
	"marketplaces",
	"errors",
}

// BrowserTab 是插件浏览器的标签名。
type BrowserTab string

// 标签常量。
const (
	TabPlugins      BrowserTab = "plugins"
	TabBuiltin      BrowserTab = "builtin"
	TabInstalled    BrowserTab = "installed"
	TabOfficial     BrowserTab = "official"
	TabCurated      BrowserTab = "curated"
	TabCustom       BrowserTab = "custom"
	TabDiscover     BrowserTab = "discover"
	TabMarketplaces BrowserTab = "marketplaces"
	TabErrors       BrowserTab = "errors"
	TabServices     BrowserTab = "services"
	TabStats        BrowserTab = "stats"
)

// BrowserKey 是插件浏览器关心的 Ink Key 字段子集（Go 侧按键事件形状）。
type BrowserKey struct {
	Return     bool
	Escape     bool
	Backspace  bool
	Delete     bool
	Tab        bool
	UpArrow    bool
	DownArrow  bool
	LeftArrow  bool
	RightArrow bool
	Ctrl       bool
	Meta       bool
	Shift      bool
}

// StateSetter 对应 TS 的 React state setter：接收 updater 函数。
type StateSetter[T any] func(update func(prev T) T)

// ListKeyContext 是按键处理需要的全部状态与回调。
type ListKeyContext struct {
	AddingMarketplace    bool
	MarketplaceSource    string
	Query                string
	Rows                 []ListRow
	Selected             int
	Tab                  BrowserTab
	OnCancel             func()
	CycleTab             func(delta int)
	SetAddingMarketplace StateSetter[bool]
	SetMarketplaceSource StateSetter[string]
	// AddMarketplaceSource 对应 TS 的 `await ctx.addMarketplaceSource(...)`。
	AddMarketplaceSource  func(source string) bool
	SetSelected           StateSetter[int]
	SetQuery              StateSetter[string]
	SetDetail             StateSetter[*DetailTarget]
	RefreshMarketplaceRow func(row ListRow)
	RemoveMarketplaceRow  func(row ListRow)
	// ToggleRow 切换选中插件的启用状态；RemoveRow 卸载选中插件。
	ToggleRow func(row ListRow)
	RemoveRow func(row ListRow)
	// Reload 重新读取目录与已安装快照；OpenMCP 跳到 MCP 屏幕。
	Reload  func()
	OpenMCP func()
}

func handleMarketplaceAddInput(input string, key BrowserKey, ctx *ListKeyContext) {
	if key.Escape {
		ctx.SetAddingMarketplace(func(bool) bool { return false })
		ctx.SetMarketplaceSource(func(string) string { return "" })
		return
	}
	if key.Return {
		if ctx.AddMarketplaceSource(ctx.MarketplaceSource) {
			ctx.SetAddingMarketplace(func(bool) bool { return false })
			ctx.SetMarketplaceSource(func(string) string { return "" })
		}
		return
	}
	if key.Backspace || key.Delete {
		ctx.SetMarketplaceSource(func(prev string) string {
			runes := []rune(prev)
			if len(runes) == 0 {
				return ""
			}
			return string(runes[:len(runes)-1])
		})
		return
	}
	if !key.Ctrl && !key.Meta && input != "" {
		ctx.SetMarketplaceSource(func(prev string) string { return prev + input })
	}
}

func handleListNavigation(input string, key BrowserKey, ctx *ListKeyContext) bool {
	if key.Escape || (key.Ctrl && input == "c") {
		ctx.OnCancel()
		return true
	}
	// Left/right switch tabs the way the reference panel does; Tab cycles.
	if key.LeftArrow {
		ctx.CycleTab(-1)
		return true
	}
	if key.RightArrow {
		ctx.CycleTab(1)
		return true
	}
	if key.Tab {
		ctx.CycleTab(1)
		return true
	}
	if key.UpArrow {
		ctx.SetSelected(func(prev int) int {
			for index := prev - 1; index >= 0; index-- {
				if !ctx.Rows[index].Header {
					return index
				}
			}
			return prev
		})
		return true
	}
	if key.DownArrow {
		ctx.SetSelected(func(prev int) int {
			for index := prev + 1; index < len(ctx.Rows); index++ {
				if !ctx.Rows[index].Header {
					return index
				}
			}
			return prev
		})
		return true
	}
	return false
}

func handleListRowAction(input string, key BrowserKey, ctx *ListKeyContext) bool {
	selectedRow := func() (ListRow, bool) {
		if ctx.Selected < 0 || ctx.Selected >= len(ctx.Rows) {
			return ListRow{}, false
		}
		return ctx.Rows[ctx.Selected], true
	}
	if key.Return || input == "i" {
		row, ok := selectedRow()
		if !ok {
			return true
		}
		if ctx.Tab == TabMarketplaces || ctx.Tab == TabCustom {
			if row.Kind == "add-marketplace" {
				ctx.SetAddingMarketplace(func(bool) bool { return true })
				return true
			}
			ctx.RefreshMarketplaceRow(row)
			return true
		}
		if ctx.Tab == TabErrors || ctx.Tab == TabServices || ctx.Tab == TabStats || row.Header {
			return true
		}
		if row.Type == "MCP" || row.Type == "Skill" || row.Marketplace == "" {
			return true
		}
		target := &DetailTarget{Name: row.Name, Marketplace: row.Marketplace}
		ctx.SetDetail(func(*DetailTarget) *DetailTarget { return target })
		return true
	}
	if input == " " {
		if row, ok := selectedRow(); ok && ctx.ToggleRow != nil {
			ctx.ToggleRow(row)
		}
		return true
	}
	if input == "r" {
		if ctx.Reload != nil {
			ctx.Reload()
		}
		return true
	}
	if input == "m" {
		if ctx.OpenMCP != nil {
			ctx.OpenMCP()
		}
		return true
	}
	if ctx.Tab == TabMarketplaces || ctx.Tab == TabCustom {
		if ctx.Query == "" && (input == "d" || input == "x") {
			if row, ok := selectedRow(); ok && row.Kind != "add-marketplace" {
				ctx.RemoveMarketplaceRow(row)
			}
			return true
		}
		return false
	}
	if (input == "d" || input == "x") && ctx.RemoveRow != nil {
		if row, ok := selectedRow(); ok && row.Installed {
			ctx.RemoveRow(row)
			return true
		}
	}
	return false
}

func handleQueryInput(input string, key BrowserKey, ctx *ListKeyContext) {
	if key.Backspace || key.Delete {
		ctx.SetQuery(func(prev string) string {
			runes := []rune(prev)
			if len(runes) == 0 {
				return ""
			}
			return string(runes[:len(runes)-1])
		})
		return
	}
	if !key.Ctrl && !key.Meta && input != "" && containsNonSpace(input) {
		ctx.SetQuery(func(prev string) string { return prev + input })
		ctx.SetSelected(func(int) int { return 0 })
	}
}

func containsNonSpace(value string) bool {
	for _, r := range value {
		if r != ' ' && r != '\t' && r != '\n' && r != '\r' {
			return true
		}
	}
	return false
}

// HandleListKey 是插件浏览器列表的按键入口。
func HandleListKey(input string, key BrowserKey, ctx *ListKeyContext) {
	if ctx.AddingMarketplace {
		handleMarketplaceAddInput(input, key, ctx)
		return
	}
	if handleListNavigation(input, key, ctx) {
		return
	}
	if handleListRowAction(input, key, ctx) {
		return
	}
	handleQueryInput(input, key, ctx)
}

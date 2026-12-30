// 插件浏览器的按键处理：标签切换、列表导航、搜索输入与添加市场输入。
//
// 来源：extensions/cli/src/ui/pluginsBrowserKeys.ts
package ui

// BrowserTabs 是标签顺序：Discover / Installed / Marketplaces / Errors 在前，
// TNT 的 Services / Stats 作为扩展排在共享的四个之后。
var BrowserTabs = []string{
	"discover",
	"installed",
	"marketplaces",
	"errors",
	"services",
	"stats",
}

// BrowserTab 是插件浏览器的标签名。
type BrowserTab string

// 标签常量。
const (
	TabDiscover     BrowserTab = "discover"
	TabInstalled    BrowserTab = "installed"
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
			if prev-1 < 0 {
				return 0
			}
			return prev - 1
		})
		return true
	}
	if key.DownArrow {
		ctx.SetSelected(func(prev int) int {
			limit := len(ctx.Rows) - 1
			if limit < 0 {
				limit = 0
			}
			if prev+1 > limit {
				return limit
			}
			return prev + 1
		})
		return true
	}
	return false
}

func handleListRowAction(input string, key BrowserKey, ctx *ListKeyContext) bool {
	if key.Return {
		if ctx.Selected < 0 || ctx.Selected >= len(ctx.Rows) {
			return true
		}
		row := ctx.Rows[ctx.Selected]
		if ctx.Tab == TabMarketplaces {
			if row.Kind == "add-marketplace" {
				ctx.SetAddingMarketplace(func(bool) bool { return true })
				return true
			}
			ctx.RefreshMarketplaceRow(row)
			return true
		}
		if ctx.Tab == TabServices || ctx.Tab == TabErrors || ctx.Tab == TabStats {
			return true
		}
		target := &DetailTarget{Name: row.Name, Marketplace: row.Marketplace}
		ctx.SetDetail(func(*DetailTarget) *DetailTarget { return target })
		return true
	}
	if ctx.Tab == TabMarketplaces && ctx.Query == "" && (input == "d" || input == "x") {
		if ctx.Selected >= 0 && ctx.Selected < len(ctx.Rows) {
			row := ctx.Rows[ctx.Selected]
			if row.Kind != "add-marketplace" {
				ctx.RemoveMarketplaceRow(row)
			}
		}
		return true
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

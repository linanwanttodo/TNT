// 全屏用量面板：概览热力图/模型表、当前会话花费、上下文分布与额度查询，
// 五个页签共用一页翻页与额度排序。
//
// 来源：extensions/cli/src/ui/UsageScreen.tsx
package ui

import (
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

// UsageTab 是页签 id。
type UsageTab string

const (
	UsageTabOverview UsageTab = "overview"
	UsageTabModels   UsageTab = "models"
	UsageTabSession  UsageTab = "session"
	UsageTabContext  UsageTab = "context"
	UsageTabQuota    UsageTab = "quota"
)

var usageTabs = []UsageTab{
	UsageTabOverview,
	UsageTabModels,
	UsageTabSession,
	UsageTabContext,
	UsageTabQuota,
}

const usagePageRows = 24

// QuotaLine 是一行额度信息（对应 core/quota/providers.ts 的 QuotaLine）。
type QuotaLine struct {
	Provider  string
	Label     string
	Value     string
	Detail    string
	Status    string
	Remaining *float64
	Sort      *int
}

// UsageScreenData 是各页签的静态内容提供者。
type UsageScreenData struct {
	Overview []string
	Models   []string
	Sessions []string
}

// UsageScreenOptions 注入数据与回调。
type UsageScreenOptions struct {
	OnCancel    func()
	Columns     func() int
	LoadPages   func(width int) UsageScreenData
	LoadSession func() []string
	LoadContext func() []string
	QuotaOrder  []string
}

// UsageScreen 是用量面板模型。
type UsageScreen struct {
	opts      UsageScreenOptions
	tabIndex  int
	page      int
	quota     []QuotaLine
	quotaSet  bool
	quotaSort string
	pages     UsageScreenData
}

// NewUsageScreen 创建面板并生成首屏内容。
func NewUsageScreen(opts UsageScreenOptions) *UsageScreen {
	if opts.Columns == nil {
		opts.Columns = func() int { return 80 }
	}
	return &UsageScreen{opts: opts, quotaSort: "default"}
}

func (u *UsageScreen) width() int {
	w := u.opts.Columns() - 6
	if w < 40 {
		w = 40
	}
	return w
}

func (u *UsageScreen) loadPages() {
	if u.opts.LoadPages == nil {
		return
	}
	u.pages = u.opts.LoadPages(u.width())
}

// SetQuota 写入异步查询到的额度行。
func (u *UsageScreen) SetQuota(lines []QuotaLine) {
	u.quota = lines
	u.quotaSet = true
}

func usageSortLabel(mode string) string {
	switch mode {
	case "name":
		return i18n.T("usage.quota.sortName", nil)
	case "balance":
		return i18n.T("usage.quota.sortBalance", nil)
	default:
		return i18n.T("usage.quota.sortDefault", nil)
	}
}

func usageTabLabel(id UsageTab) string {
	switch id {
	case UsageTabOverview:
		return i18n.T("usage.tab.overview", nil)
	case UsageTabModels:
		return i18n.T("usage.tab.models", nil)
	case UsageTabSession:
		return i18n.T("usage.tab.session", nil)
	case UsageTabContext:
		return i18n.T("usage.tab.context", nil)
	case UsageTabQuota:
		return i18n.T("usage.tab.quota", nil)
	}
	return string(id)
}

func (u *UsageScreen) sortQuotaLines(lines []QuotaLine) []QuotaLine {
	order := u.opts.QuotaOrder
	rank := func(provider string) int {
		for i, p := range order {
			if p == provider {
				return i
			}
		}
		return len(order)
	}
	sorted := append([]QuotaLine(nil), lines...)
	switch u.quotaSort {
	case "name":
		sort.SliceStable(sorted, func(i, j int) bool {
			return strings.ToLower(sorted[i].Label) < strings.ToLower(sorted[j].Label)
		})
	case "balance":
		sort.SliceStable(sorted, func(i, j int) bool {
			a, b := sorted[i], sorted[j]
			aHas, bHas := a.Remaining != nil, b.Remaining != nil
			if aHas && bHas {
				return *b.Remaining < *a.Remaining
			}
			if aHas != bHas {
				return aHas
			}
			return strings.ToLower(a.Label) < strings.ToLower(b.Label)
		})
	default:
		sort.SliceStable(sorted, func(i, j int) bool {
			ri, rj := rank(sorted[i].Provider), rank(sorted[j].Provider)
			if ri != rj {
				return ri < rj
			}
			return strings.ToLower(sorted[i].Label) < strings.ToLower(sorted[j].Label)
		})
	}
	return sorted
}

func (u *UsageScreen) quotaLines() []string {
	if !u.quotaSet {
		return []string{i18n.T("usage.quota.loading", nil)}
	}
	if len(u.quota) == 0 {
		return []string{i18n.T("usage.quota.empty", nil)}
	}
	sorted := u.sortQuotaLines(u.quota)
	out := make([]string, 0, len(sorted))
	for _, line := range sorted {
		label := line.Label
		if len([]rune(label)) < 14 {
			label = label + strings.Repeat(" ", 14-len([]rune(label)))
		}
		row := label + " " + line.Value
		if line.Detail != "" {
			row += "  (" + line.Detail + ")"
		}
		out = append(out, row)
	}
	return out
}

func (u *UsageScreen) activeTab() UsageTab {
	return usageTabs[u.tabIndex]
}

func (u *UsageScreen) bodyLines() []string {
	u.loadPages()
	tab := u.activeTab()
	var lines []string
	switch tab {
	case UsageTabOverview:
		lines = append(lines, u.pages.Overview...)
	case UsageTabModels:
		lines = append(lines, u.pages.Models...)
		lines = append(lines, "")
		lines = append(lines, u.pages.Sessions...)
	case UsageTabSession:
		if u.opts.LoadSession != nil {
			lines = append(lines, u.opts.LoadSession()...)
		}
	case UsageTabContext:
		if u.opts.LoadContext != nil {
			lines = append(lines, u.opts.LoadContext()...)
		}
	case UsageTabQuota:
		lines = append(lines, u.quotaLines()...)
	}
	return lines
}

func (u *UsageScreen) pageCount() int {
	lines := u.bodyLines()
	count := int(math.Ceil(float64(len(lines)) / float64(usagePageRows)))
	if count < 1 {
		count = 1
	}
	return count
}

// HandleKey 处理一个按键；返回是否消费。
func (u *UsageScreen) HandleKey(input string, key InputKey) bool {
	if key.Name == "escape" || input == "q" {
		if u.opts.OnCancel != nil {
			u.opts.OnCancel()
		}
		return true
	}
	if input == "b" {
		if u.tabIndex > 0 {
			u.tabIndex--
			u.page = 0
		} else if u.opts.OnCancel != nil {
			u.opts.OnCancel()
		}
		return true
	}
	if key.Name == "left" || key.Name == "tab" {
		u.tabIndex = (u.tabIndex + len(usageTabs) - 1) % len(usageTabs)
		u.page = 0
		return true
	}
	if key.Name == "right" {
		u.tabIndex = (u.tabIndex + 1) % len(usageTabs)
		u.page = 0
		return true
	}
	if input == "s" && u.activeTab() == UsageTabQuota {
		switch u.quotaSort {
		case "default":
			u.quotaSort = "name"
		case "name":
			u.quotaSort = "balance"
		default:
			u.quotaSort = "default"
		}
		return true
	}
	if key.Name == "down" || input == "j" {
		if u.page < u.pageCount()-1 {
			u.page++
		}
		return true
	}
	if key.Name == "up" || input == "k" {
		if u.page > 0 {
			u.page--
		}
		return true
	}
	return false
}

// Lines 返回当前帧的逐行文本：页签行、可见内容与页脚。
func (u *UsageScreen) Lines() []string {
	// 页签行
	tabs := make([]string, 0, len(usageTabs))
	for i, id := range usageTabs {
		label := usageTabLabel(id)
		if i == u.tabIndex {
			label = "[ " + label + " ]"
		}
		tabs = append(tabs, label)
	}
	lines := []string{strings.Join(tabs, " ")}

	body := u.bodyLines()
	pageCount := u.pageCount()
	currentPage := u.page
	if currentPage > pageCount-1 {
		currentPage = pageCount - 1
	}
	if currentPage < 0 {
		currentPage = 0
	}
	start := currentPage * usagePageRows
	end := start + usagePageRows
	if end > len(body) {
		end = len(body)
	}
	if start < len(body) {
		lines = append(lines, body[start:end]...)
	}

	footer := i18n.T("usage.screenHint", nil)
	if u.activeTab() == UsageTabQuota {
		footer += " · " + i18n.T("usage.quota.sortHint", map[string]any{"mode": usageSortLabel(u.quotaSort)})
	}
	footer += fmt.Sprintf(" %d/%d", currentPage+1, pageCount)
	lines = append(lines, footer)
	return lines
}

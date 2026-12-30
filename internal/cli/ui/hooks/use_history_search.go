// Ctrl+F 历史搜索（原地）：激活时输入框显示匹配项，调用方渲染一行带 query 与位置的提示。
// Ctrl+R 已用于召回最新排队消息，所以搜索放在空闲的 Ctrl+F 上。把候选写入缓冲时
// 故意跳过斜杠面板与文件搜索的推导——以 "/" 或 "@" 开头的匹配会在搜索中途打开面板——
// 退出时再推导一次。
//
// 来源：extensions/cli/src/ui/hooks/useHistorySearch.ts
package hooks

import (
	"unicode/utf8"

	"github.com/linanwanttodo/TNT/internal/core/utils"
)

// HistorySearchState 是搜索状态（对应 TS 的 HistorySearchState）。
type HistorySearchState struct {
	Active     bool
	Query      string
	Matches    []string
	MatchIndex int
	Original   string
}

func inactiveHistorySearch() HistorySearchState {
	return HistorySearchState{MatchIndex: -1}
}

// HistorySearchBuffer 是写入候选所需的最小文本缓冲接口（*ui.TextBuffer 满足）。
type HistorySearchBuffer interface {
	SetText(text string)
	SetCursor(position int)
}

// HistorySearchOptions 是搜索的依赖与信号。
type HistorySearchOptions struct {
	Buffer               HistorySearchBuffer
	InputHistory         *utils.InputHistory
	InputText            string
	SetInputText         func(text string)
	SetShowSlashCommands func(show bool)
	SetShowFileSearch    func(show bool)
	RefreshDerivedState  func(text string)
	InputMode            bool
	ShowSlashCommands    bool
	ShowFileSearch       bool
}

// HistorySearch 是 useHistorySearch 的状态对象。
type HistorySearch struct {
	options    HistorySearchOptions
	search     HistorySearchState
	inputText  string
	initialSet bool
}

// UseHistorySearch 创建搜索状态对象。
func UseHistorySearch(options HistorySearchOptions) *HistorySearch {
	return &HistorySearch{options: options, search: inactiveHistorySearch(), inputText: options.InputText}
}

// Search 返回当前搜索状态快照。
func (h *HistorySearch) Search() HistorySearchState {
	copied := h.search
	copied.Matches = append([]string(nil), h.search.Matches...)
	return copied
}

func (h *HistorySearch) apply(next HistorySearchState) {
	h.search = next
}

func (h *HistorySearch) showMatch(entry string) {
	if h.options.Buffer != nil {
		h.options.Buffer.SetText(entry)
		h.options.Buffer.SetCursor(utf8.RuneCountInString(entry))
	}
	h.inputText = entry
	if h.options.SetInputText != nil {
		h.options.SetInputText(entry)
	}
}

func (h *HistorySearch) matchesOf(query string) []string {
	if h.options.InputHistory == nil {
		return []string{}
	}
	entries := h.options.InputHistory.SearchMatches(query)
	matches := make([]string, 0, len(entries))
	for _, entry := range entries {
		matches = append(matches, entry.Text)
	}
	return matches
}

func (h *HistorySearch) open() {
	matches := h.matchesOf(h.inputText)
	matchIndex := -1
	if len(matches) > 0 {
		matchIndex = 0
	}
	h.apply(HistorySearchState{
		Active:     true,
		Query:      h.inputText,
		Matches:    matches,
		MatchIndex: matchIndex,
		Original:   h.inputText,
	})
	if len(matches) > 0 {
		h.showMatch(matches[0])
	}
	if h.options.SetShowSlashCommands != nil {
		h.options.SetShowSlashCommands(false)
	}
	if h.options.SetShowFileSearch != nil {
		h.options.SetShowFileSearch(false)
	}
}

func (h *HistorySearch) exit(kept string) {
	h.showMatch(kept)
	h.apply(inactiveHistorySearch())
	if h.options.RefreshDerivedState != nil {
		h.options.RefreshDerivedState(kept)
	}
}

func (h *HistorySearch) refresh(query, fallback string) {
	matches := h.matchesOf(query)
	matchIndex := -1
	if len(matches) > 0 {
		matchIndex = 0
	}
	current := h.search
	current.Query = query
	current.Matches = matches
	current.MatchIndex = matchIndex
	h.apply(current)
	// 无匹配时输入框保留搜索前文本：提示行显示 0/0，输入框显示取消会恢复的内容。
	if len(matches) > 0 {
		h.showMatch(matches[0])
	} else {
		h.showMatch(fallback)
	}
}

// MaybeOpen 从空闲 composer 打开搜索；按键不是它时返回 false。
func (h *HistorySearch) MaybeOpen(key Key) bool {
	if key.Ctrl && key.Name == "f" && h.options.InputMode && !h.options.ShowSlashCommands && !h.options.ShowFileSearch {
		h.open()
		return true
	}
	return false
}

// HandleKeys 处理激活期间的按键；激活时每个键都被消费。
func (h *HistorySearch) HandleKeys(key Key) {
	current := h.search

	// Ctrl+F 走向更旧的下一个匹配，到最旧一个为止。
	if key.Ctrl && key.Name == "f" {
		if len(current.Matches) > 0 && current.MatchIndex < len(current.Matches)-1 {
			next := current.MatchIndex + 1
			h.showMatch(current.Matches[next])
			current.MatchIndex = next
			h.apply(current)
		}
		return
	}

	if key.Name == "escape" {
		h.exit(current.Original)
		return
	}

	// Enter 保留输入框显示的内容：选中的匹配，或没有匹配时的原文。选中不等于提交。
	if key.Name == "enter" && !key.Shift {
		h.exit(h.inputText)
		return
	}

	if key.Name == "backspace" || key.Name == "delete" {
		if current.Query != "" {
			runes := []rune(current.Query)
			h.refresh(string(runes[:len(runes)-1]), current.Original)
		}
		return
	}

	// 可打印输入延长 query；方向键等其余按键被吞掉，避免输入框脱离匹配移动。
	if !key.Ctrl && !key.Cmd && !key.Alt &&
		key.Name != "tab" && key.Name != "up" && key.Name != "down" &&
		key.Name != "left" && key.Name != "right" &&
		key.Insertable && len(key.Sequence) >= 1 {
		h.refresh(current.Query+key.Sequence, current.Original)
		return
	}
}

// Reset 丢弃搜索状态（对应 TS 的 reset）。
func (h *HistorySearch) Reset() {
	h.apply(inactiveHistorySearch())
}

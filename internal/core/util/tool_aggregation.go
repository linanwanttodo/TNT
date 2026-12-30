// 工具调用聚合：把一段连续工具步骤折叠成一行摘要（GUI 与 CLI 共用）。
//
// 来源：core/util/toolAggregation.ts
package util

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// ToolCategory 是工具类别。
type ToolCategory string

const (
	ToolCategoryRead   ToolCategory = "read"
	ToolCategoryList   ToolCategory = "list"
	ToolCategorySearch ToolCategory = "search"
	ToolCategoryShell  ToolCategory = "shell"
	ToolCategoryEdit   ToolCategory = "edit"
	ToolCategoryOther  ToolCategory = "other"
)

// normalizeToolName 把 snake_case / PascalCase 统一为小写字母数字，便于共用一个映射表。
func normalizeToolName(name string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(name) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

var categoryByTool = map[string]ToolCategory{
	"read":                  ToolCategoryRead,
	"readfile":              ToolCategoryRead,
	"readfilerange":         ToolCategoryRead,
	"readcurrentlyopenfile": ToolCategoryRead,
	"readskill":             ToolCategoryRead,
	"viewfile":              ToolCategoryRead,
	"notebookread":          ToolCategoryRead,
	"ls":                    ToolCategoryList,
	"list":                  ToolCategoryList,
	"listfiles":             ToolCategoryList,
	"listdirectory":         ToolCategoryList,
	"viewsubdirectory":      ToolCategoryList,
	"grep":                  ToolCategorySearch,
	"grepsearch":            ToolCategorySearch,
	"glob":                  ToolCategorySearch,
	"globfiles":             ToolCategorySearch,
	"fileglobsearch":        ToolCategorySearch,
	"search":                ToolCategorySearch,
	"searchcode":            ToolCategorySearch,
	"codesearch":            ToolCategorySearch,
	"codebase":              ToolCategorySearch,
	"codebasesearch":        ToolCategorySearch,
	"ripgrep":               ToolCategorySearch,
	"astsearch":             ToolCategorySearch,
	"findsymbol":            ToolCategorySearch,
	"websearch":             ToolCategorySearch,
	"bash":                  ToolCategoryShell,
	"shell":                 ToolCategoryShell,
	"terminal":              ToolCategoryShell,
	"exec":                  ToolCategoryShell,
	"powershell":            ToolCategoryShell,
	"runcommand":            ToolCategoryShell,
	"runterminalcommand":    ToolCategoryShell,
	"edit":                  ToolCategoryEdit,
	"editexistingfile":      ToolCategoryEdit,
	"singlefindandreplace":  ToolCategoryEdit,
	"multiedit":             ToolCategoryEdit,
	"createnewfile":         ToolCategoryEdit,
	"createfile":            ToolCategoryEdit,
	"write":                 ToolCategoryEdit,
	"writefile":             ToolCategoryEdit,
	"applypatch":            ToolCategoryEdit,
	"notebookedit":          ToolCategoryEdit,
	"delete":                ToolCategoryEdit,
	"deletefile":            ToolCategoryEdit,
}

// CategorizeToolName 返回工具类别；未知或空名称归入 other。
func CategorizeToolName(name string) ToolCategory {
	if name == "" {
		return ToolCategoryOther
	}
	if category, ok := categoryByTool[normalizeToolName(name)]; ok {
		return category
	}
	return ToolCategoryOther
}

// AggregatableToolFunction 是聚合读取的工具函数名。
type AggregatableToolFunction struct {
	Name string
}

// AggregatableToolCall 是聚合读取的工具调用状态片段。
type AggregatableToolCall struct {
	Status   string
	ToolCall AggregatableToolCallInfo
}

// AggregatableToolCallInfo 只保留工具名。
type AggregatableToolCallInfo struct {
	Function *AggregatableToolFunction
}

var activeStatuses = map[string]struct{}{
	"generating": {},
	"generated":  {},
	"calling":    {},
}

// ToolCategoryCount 是单个类别的计数。
type ToolCategoryCount struct {
	Category ToolCategory
	Count    int
	Failed   int
}

// ToolAggregate 是一段工具调用的汇总。
type ToolAggregate struct {
	Total      int
	Failed     int
	Canceled   int
	Active     int
	Categories []ToolCategoryCount
}

// AggregateToolCalls 按首次出现顺序汇总各类别数量与失败/取消/进行中数量。
func AggregateToolCalls(states []AggregatableToolCall) ToolAggregate {
	aggregate := ToolAggregate{
		Total:      len(states),
		Categories: make([]ToolCategoryCount, 0),
	}
	indexByCategory := make(map[ToolCategory]int)
	for _, state := range states {
		name := ""
		if state.ToolCall.Function != nil {
			name = state.ToolCall.Function.Name
		}
		category := CategorizeToolName(name)
		idx, ok := indexByCategory[category]
		if !ok {
			idx = len(aggregate.Categories)
			indexByCategory[category] = idx
			aggregate.Categories = append(aggregate.Categories, ToolCategoryCount{Category: category})
		}
		aggregate.Categories[idx].Count++
		switch state.Status {
		case "errored":
			aggregate.Categories[idx].Failed++
			aggregate.Failed++
		case "canceled":
			aggregate.Canceled++
		default:
			if _, active := activeStatuses[state.Status]; active {
				aggregate.Active++
			}
		}
	}
	return aggregate
}

// FormatThinkingDuration 格式化思考时长：`45s`、`3m 36s`、`1h 2m`；10 秒内保留一位小数。
func FormatThinkingDuration(ms int64, locale string) string {
	if ms < 0 {
		ms = 0
	}
	seconds := float64(ms) / 1000
	if seconds < 60 {
		var value string
		if seconds < 10 {
			value = strings.TrimSuffix(fmt.Sprintf("%.1f", seconds), ".0")
		} else {
			value = strconv.FormatInt(int64(math.Round(seconds)), 10)
		}
		if locale == "zh" {
			return value + "秒"
		}
		return value + "s"
	}
	totalSeconds := int64(math.Floor(seconds))
	minutes := totalSeconds / 60
	remainder := totalSeconds % 60
	if minutes < 60 {
		if locale == "zh" {
			return fmt.Sprintf("%d分%d秒", minutes, remainder)
		}
		return fmt.Sprintf("%dm %ds", minutes, remainder)
	}
	hours := minutes / 60
	if locale == "zh" {
		return fmt.Sprintf("%d小时%d分", hours, minutes%60)
	}
	return fmt.Sprintf("%dh %dm", hours, minutes%60)
}

// ToolAggregatePart 是摘要行的一段，便于按类型着色。
type ToolAggregatePart struct {
	Kind string
	Text string
}

// FormatToolAggregateOptions 是摘要格式选项。
type FormatToolAggregateOptions struct {
	Locale         string
	HasThinking    bool
	ThinkingMs     *int64
	ThinkingActive bool
}

type categoryPhrases struct {
	enPast    func(n int) string
	enPresent func(n int) string
	zhPast    func(n int) string
	zhPresent func(n int) string
}

func pluralize(n int, singular, plural string) string {
	if n == 1 {
		return singular
	}
	return plural
}

var categoryPhraseTable = map[ToolCategory]categoryPhrases{
	ToolCategoryRead: {
		enPast:    func(n int) string { return fmt.Sprintf("read %d %s", n, pluralize(n, "file", "files")) },
		enPresent: func(n int) string { return fmt.Sprintf("reading %d %s", n, pluralize(n, "file", "files")) },
		zhPast:    func(n int) string { return fmt.Sprintf("读取了 %d 个文件", n) },
		zhPresent: func(n int) string { return fmt.Sprintf("正在读取 %d 个文件", n) },
	},
	ToolCategoryList: {
		enPast:    func(n int) string { return fmt.Sprintf("listed %d %s", n, pluralize(n, "directory", "directories")) },
		enPresent: func(n int) string { return fmt.Sprintf("listing %d %s", n, pluralize(n, "directory", "directories")) },
		zhPast:    func(n int) string { return fmt.Sprintf("列出了 %d 个目录", n) },
		zhPresent: func(n int) string { return fmt.Sprintf("正在列出 %d 个目录", n) },
	},
	ToolCategorySearch: {
		enPast:    func(n int) string { return fmt.Sprintf("searched for %d %s", n, pluralize(n, "pattern", "patterns")) },
		enPresent: func(n int) string { return fmt.Sprintf("searching for %d %s", n, pluralize(n, "pattern", "patterns")) },
		zhPast:    func(n int) string { return fmt.Sprintf("搜索了 %d 个模式", n) },
		zhPresent: func(n int) string { return fmt.Sprintf("正在搜索 %d 个模式", n) },
	},
	ToolCategoryShell: {
		enPast:    func(n int) string { return fmt.Sprintf("ran %d shell %s", n, pluralize(n, "command", "commands")) },
		enPresent: func(n int) string { return fmt.Sprintf("running %d shell %s", n, pluralize(n, "command", "commands")) },
		zhPast:    func(n int) string { return fmt.Sprintf("运行了 %d 条命令", n) },
		zhPresent: func(n int) string { return fmt.Sprintf("正在运行 %d 条命令", n) },
	},
	ToolCategoryEdit: {
		enPast:    func(n int) string { return fmt.Sprintf("edited %d %s", n, pluralize(n, "file", "files")) },
		enPresent: func(n int) string { return fmt.Sprintf("editing %d %s", n, pluralize(n, "file", "files")) },
		zhPast:    func(n int) string { return fmt.Sprintf("编辑了 %d 个文件", n) },
		zhPresent: func(n int) string { return fmt.Sprintf("正在编辑 %d 个文件", n) },
	},
	ToolCategoryOther: {
		enPast:    func(n int) string { return fmt.Sprintf("called %d %s", n, pluralize(n, "tool", "tools")) },
		enPresent: func(n int) string { return fmt.Sprintf("calling %d %s", n, pluralize(n, "tool", "tools")) },
		zhPast:    func(n int) string { return fmt.Sprintf("调用了 %d 个工具", n) },
		zhPresent: func(n int) string { return fmt.Sprintf("正在调用 %d 个工具", n) },
	},
}

// FormatToolAggregateParts 把摘要行拆成带类型的分段；有活动调用时用进行时。
func FormatToolAggregateParts(aggregate ToolAggregate, options FormatToolAggregateOptions) []ToolAggregatePart {
	zh := options.Locale == "zh"
	running := aggregate.Active > 0
	parts := make([]ToolAggregatePart, 0)

	if options.HasThinking || options.ThinkingActive {
		thinkingMs := options.ThinkingMs
		var text string
		if options.ThinkingActive {
			if thinkingMs != nil {
				if zh {
					text = "思考中 " + FormatThinkingDuration(*thinkingMs, "zh")
				} else {
					text = "Thinking for " + FormatThinkingDuration(*thinkingMs, "en")
				}
			} else if zh {
				text = "思考中"
			} else {
				text = "Thinking"
			}
		} else if thinkingMs != nil && *thinkingMs > 0 {
			if zh {
				text = "思考了 " + FormatThinkingDuration(*thinkingMs, "zh")
			} else {
				text = "Thought for " + FormatThinkingDuration(*thinkingMs, "en")
			}
		} else if zh {
			text = "已思考"
		} else {
			text = "Thought"
		}
		parts = append(parts, ToolAggregatePart{Kind: "thinking", Text: text})
	}

	mixed := len(aggregate.Categories) > 1
	for _, entry := range aggregate.Categories {
		phrase := categoryPhraseTable[entry.Category]
		var text string
		if zh {
			if running {
				text = phrase.zhPresent(entry.Count)
			} else {
				text = phrase.zhPast(entry.Count)
			}
		} else if running {
			text = phrase.enPresent(entry.Count)
		} else {
			text = phrase.enPast(entry.Count)
		}
		if entry.Category == ToolCategoryOther && mixed {
			if zh {
				text = strings.Replace(text, "个工具", "个其他工具", 1)
			} else if entry.Count == 1 {
				text = strings.TrimSuffix(text, " tool") + " other tool"
			} else {
				text = strings.TrimSuffix(text, " tools") + " other tools"
			}
		}
		parts = append(parts, ToolAggregatePart{Kind: "category", Text: text})
	}

	if aggregate.Failed > 0 {
		text := fmt.Sprintf("%d failed", aggregate.Failed)
		if zh {
			text = fmt.Sprintf("%d 个失败", aggregate.Failed)
		}
		parts = append(parts, ToolAggregatePart{Kind: "failed", Text: text})
	}
	if aggregate.Canceled > 0 {
		text := fmt.Sprintf("%d canceled", aggregate.Canceled)
		if zh {
			text = fmt.Sprintf("%d 个已取消", aggregate.Canceled)
		}
		parts = append(parts, ToolAggregatePart{Kind: "canceled", Text: text})
	}

	// 没有思考前缀时，英文首段的首字母大写。
	if !zh && len(parts) > 0 && parts[0].Kind == "category" {
		text := parts[0].Text
		if text != "" {
			parts[0].Text = strings.ToUpper(text[:1]) + text[1:]
		}
	}
	return parts
}

// FormatToolAggregate 把摘要拼成单行字符串，失败数用中点隔开。
func FormatToolAggregate(aggregate ToolAggregate, options FormatToolAggregateOptions) string {
	parts := FormatToolAggregateParts(aggregate, options)
	mainTexts := make([]string, 0)
	tailTexts := make([]string, 0)
	for _, part := range parts {
		if part.Kind == "thinking" || part.Kind == "category" {
			mainTexts = append(mainTexts, part.Text)
		} else if part.Kind == "failed" || part.Kind == "canceled" {
			tailTexts = append(tailTexts, part.Text)
		}
	}
	joiner := ", "
	if options.Locale == "zh" {
		joiner = "，"
	}
	line := strings.Join(mainTexts, joiner)
	for _, tail := range tailTexts {
		if line != "" {
			line += " · " + tail
		} else {
			line = tail
		}
	}
	return line
}

// ToolSegmentEntry 是分段所需的最小历史条目信息。
type ToolSegmentEntry struct {
	Role string
	// HasText 是可见的助手/用户文本；文本会打断聚合。
	HasText bool
	// HasThinking 表示带思考块。
	HasThinking bool
	// ThinkingMs 是已测量的思考毫秒数。
	ThinkingMs *int64
	// ThinkingStartAt 是仍在流式输出的思考块起点。
	ThinkingStartAt *int64
	ToolCount       int
}

// TranscriptBlock 是分段结果：单条 entry 或合并后的 segment。
type TranscriptBlock struct {
	Type            string // "entry" | "segment"
	Index           int
	Indexes         []int
	HasThinking     bool
	ThinkingMs      *int64
	ThinkingStartAt *int64
	ToolCount       int
}

func isAbsorbable(entry ToolSegmentEntry) bool {
	return (entry.Role == "assistant" || entry.Role == "thinking") &&
		!entry.HasText &&
		(entry.ToolCount > 0 || entry.HasThinking)
}

// SegmentToolEntries 把记录拆成单条与聚合段；只有合并至少两条时才输出段。
func SegmentToolEntries(entries []ToolSegmentEntry) []TranscriptBlock {
	blocks := make([]TranscriptBlock, 0)
	type openSegment struct {
		indexes         []int
		absorbableCount int
		hasThinking     bool
		thinkingMs      *int64
		thinkingStartAt *int64
		toolCount       int
	}
	var open *openSegment
	closeOpen := func() {
		if open == nil {
			return
		}
		if open.toolCount > 0 && open.absorbableCount >= 2 {
			blocks = append(blocks, TranscriptBlock{
				Type:            "segment",
				Indexes:         open.indexes,
				HasThinking:     open.hasThinking,
				ThinkingMs:      open.thinkingMs,
				ThinkingStartAt: open.thinkingStartAt,
				ToolCount:       open.toolCount,
			})
		} else {
			for _, index := range open.indexes {
				blocks = append(blocks, TranscriptBlock{Type: "entry", Index: index})
			}
		}
		open = nil
	}

	for index, entry := range entries {
		if entry.Role == "tool" && open != nil {
			open.indexes = append(open.indexes, index)
			continue
		}
		if !isAbsorbable(entry) {
			closeOpen()
			blocks = append(blocks, TranscriptBlock{Type: "entry", Index: index})
			continue
		}
		// 工具已经跑过之后再出现新思考，开启下一段而不是并入上一段。
		if open != nil && entry.HasThinking && open.toolCount > 0 {
			closeOpen()
		}
		if open == nil {
			open = &openSegment{}
		}
		open.indexes = append(open.indexes, index)
		open.absorbableCount++
		if entry.HasThinking {
			open.hasThinking = true
			if entry.ThinkingMs != nil && *entry.ThinkingMs > 0 {
				sum := *entry.ThinkingMs
				if open.thinkingMs != nil {
					sum += *open.thinkingMs
				}
				open.thinkingMs = &sum
			}
			if entry.ThinkingStartAt != nil {
				start := *entry.ThinkingStartAt
				open.thinkingStartAt = &start
			}
		}
		open.toolCount += entry.ToolCount
	}
	closeOpen()
	return blocks
}

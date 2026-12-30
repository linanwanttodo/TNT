// 规则材料中的记忆部分。两个来源取代一个：
//   - memory-index 始终把每条活跃记忆列一行，查询没命中的记忆仍只差一次读文件；
//   - memory-recall 携带本次会话命中的少数记忆正文。
//
// 两者都落在易变的 userRules 通道，与相邻的旧 TNT.md 层一起。它们必须保持易变：
// 写一条记忆就会改变索引，静态主干里变一个字节都会重计机器上所有会话的缓存前缀。
// 旧文件仍整体读取：它们由单行追加约定写成、受指令上限约束，悄悄改变处理方式
// 会丢掉它们。
//
// 来源：core/agent/memorySections.ts
package agent

import (
	"fmt"
	"os"
	"path/filepath"
	"time"
	"unicode/utf8"

	"github.com/linanwanttodo/TNT/internal/core/memory"
	"github.com/linanwanttodo/TNT/internal/core/prompt"
)

// MemorySectionsInput 是构建记忆规则来源的输入。
type MemorySectionsInput struct {
	Cwd        string
	Home       string
	ActiveTeam string
	Goal       string
	Profile    string
	// Recall 为 nil 表示默认开启；false 关闭召回。
	Recall    *bool
	MaxRecall int
	Now       time.Time
}

func legacyMemoryLayers(cwd, home string) []prompt.RuleSource {
	layers := []prompt.RuleSource{}
	globalMemory := filepath.Join(home, "TNT.md")
	if _, err := os.Stat(globalMemory); err == nil {
		layers = append(layers, prompt.RuleSource{
			ID:   "userRules:memory:global",
			Text: "Global memory from TNT.md:\n" + loadInstructionFile(globalMemory),
		})
	}
	projectMemory := filepath.Join(cwd, ".tnt", "TNT.md")
	if _, err := os.Stat(projectMemory); err == nil {
		layers = append(layers, prompt.RuleSource{
			ID:   "userRules:memory:project",
			Text: "Project memory from TNT.md:\n" + loadInstructionFile(projectMemory),
		})
	}
	return layers
}

func asMemoryProfile(profile string) (memory.MemoryProfile, bool) {
	switch profile {
	case prompt.ProfileDefault:
		return memory.MemoryProfileDefault, true
	case prompt.ProfilePlan:
		return memory.MemoryProfilePlan, true
	case prompt.ProfileDebug:
		return memory.MemoryProfileDebug, true
	case prompt.ProfileReview:
		return memory.MemoryProfileReview, true
	default:
		return "", false
	}
}

// MemoryRuleSources 返回旧 TNT.md 记忆层与 memory 存储生成的索引/召回层。
func MemoryRuleSources(input MemorySectionsInput) []prompt.RuleSource {
	sources := legacyMemoryLayers(input.Cwd, input.Home)
	now := input.Now
	if now.IsZero() {
		now = time.Now()
	}
	today := memory.TodayIso(now)

	var index memory.MemoryIndex
	func() {
		defer func() {
			if recovered := recover(); recovered != nil {
				index = memory.MemoryIndex{}
			}
		}()
		locations := memory.MemoryLocations(memory.MemoryLocationOptions{
			Home:       input.Home,
			Cwd:        input.Cwd,
			ActiveTeam: input.ActiveTeam,
		})
		scanned := memory.ScanMemoryDirs(locations, memory.ScanOptions{Today: today})
		index = memory.BuildMemoryIndexCached(scanned.Headers)
	}()
	if len(index.Headers) == 0 {
		// 读不了的存储就是空存储：会话保留普通规则与旧层，而不是整个提示词构建失败。
		return sources
	}

	if indexText := memory.RenderMemoryIndex(index.Headers, today); indexText != "" {
		sources = append(sources, prompt.RuleSource{ID: "userRules:memory:index", Text: indexText})
	}

	limit := input.MaxRecall
	if limit > 10 {
		limit = 10
	}
	if input.Recall != nil && !*input.Recall {
		return sources
	}
	if limit <= 0 {
		return sources
	}

	query := memory.RecallQuery{
		Text: memory.BuildQueryText(input.Cwd, input.ActiveTeam, input.Goal),
	}
	if profile, ok := asMemoryProfile(input.Profile); ok {
		query.Profile = profile
	}

	selected := memory.SelectMemories(index, query, today, limit)
	budget := memory.MaxRecallChars
	for _, scored := range selected {
		entry, ok := memory.ReadMemoryEntry(scored.Header)
		if !ok {
			continue
		}
		text := memory.RenderMemoryRecallEntry(memory.RecallTextEntryOf(entry, scored.AgeDays), today)
		length := utf8.RuneCountInString(text)
		if length > budget {
			continue
		}
		budget -= length
		sources = append(sources, prompt.RuleSource{
			ID:   fmt.Sprintf("userRules:memory:recall:%s", scored.Header.Slug),
			Text: text,
		})
	}
	return sources
}

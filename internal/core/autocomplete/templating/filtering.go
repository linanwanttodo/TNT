// 按优先级与 token 预算筛选补全上下文片段。
// 来源：core/autocomplete/templating/filtering.ts
package templating

import (
	"math/rand"
	"sort"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/autocomplete/snippets"
	autocompleteutil "github.com/linanwanttodo/TNT/internal/core/autocomplete/util"
	"github.com/linanwanttodo/TNT/internal/core/llm"
)

const tokenBuffer = 10 // 片段描述等可能需要的额外 token

func getRemainingTokenCount(helper *autocompleteutil.HelperVars) int {
	tokenCount := llm.CountTokens(helper.PrunedCaretWindow, helper.ModelName)
	return helper.Options.MaxPromptTokens - tokenCount
}

// shuffleArray 使用 Fisher-Yates 原地洗牌，对应 TS 的 shuffleArray。
func shuffleArray[T any](array []T) []T {
	for i := len(array) - 1; i > 0; i-- {
		j := rand.Intn(i + 1)
		array[i], array[j] = array[j], array[i]
	}
	return array
}

func filterSnippetsAlreadyInCaretWindow(list []snippets.AutocompleteSnippet, caretWindow string) []snippets.AutocompleteSnippet {
	result := make([]snippets.AutocompleteSnippet, 0, len(list))
	for _, s := range list {
		trimmed := strings.TrimSpace(s.Content)
		if trimmed != "" && !strings.Contains(caretWindow, trimmed) {
			result = append(result, s)
		}
	}
	return result
}

func flatCodeList(items []snippets.AutocompleteCodeSnippet) []snippets.AutocompleteSnippet {
	out := make([]snippets.AutocompleteSnippet, len(items))
	for i, s := range items {
		out[i] = snippets.AutocompleteSnippet{Content: s.Content, Type: s.Type, Filepath: s.Filepath}
	}
	return out
}

func flatStaticList(items []snippets.AutocompleteStaticSnippet) []snippets.AutocompleteSnippet {
	out := make([]snippets.AutocompleteSnippet, len(items))
	for i, s := range items {
		out[i] = snippets.AutocompleteSnippet{Content: s.Content, Type: s.Type, Filepath: s.Filepath}
	}
	return out
}

func flatClipboardList(items []snippets.AutocompleteClipboardSnippet) []snippets.AutocompleteSnippet {
	out := make([]snippets.AutocompleteSnippet, len(items))
	for i, s := range items {
		out[i] = snippets.AutocompleteSnippet{Content: s.Content, Type: s.Type, CopiedAt: s.CopiedAt}
	}
	return out
}

func flatDiffList(items []snippets.AutocompleteDiffSnippet) []snippets.AutocompleteSnippet {
	out := make([]snippets.AutocompleteSnippet, len(items))
	for i, s := range items {
		out[i] = snippets.AutocompleteSnippet{Content: s.Content, Type: s.Type}
	}
	return out
}

func isTruthy(value any) bool {
	switch v := value.(type) {
	case nil:
		return false
	case bool:
		return v
	case float64:
		return v != 0
	case float32:
		return v != 0
	case int:
		return v != 0
	case int64:
		return v != 0
	case int32:
		return v != 0
	case string:
		return v != ""
	}
	return true
}

func priorityOf(value any, fallback int) int {
	switch v := value.(type) {
	case float64:
		return int(v)
	case float32:
		return int(v)
	case int:
		return v
	case int64:
		return int(v)
	case int32:
		return int(v)
	}
	return fallback
}

type snippetConfig struct {
	key               string
	enabledOrPriority any
	defaultPriority   int
}

// GetSnippets 按优先级处理各类片段，受剩余 token 预算约束返回最终片段列表。
func GetSnippets(helper *autocompleteutil.HelperVars, payload snippets.SnippetPayload) []snippets.AutocompleteSnippet {
	baseCandidates := make([]snippets.AutocompleteSnippet, 0,
		len(payload.RootPathSnippets)+len(payload.ImportDefinitionSnippets)+len(payload.StaticSnippet))
	baseCandidates = append(baseCandidates, flatCodeList(payload.RootPathSnippets)...)
	baseCandidates = append(baseCandidates, flatCodeList(payload.ImportDefinitionSnippets)...)
	baseCandidates = append(baseCandidates, flatStaticList(payload.StaticSnippet)...)
	base := shuffleArray(filterSnippetsAlreadyInCaretWindow(baseCandidates, helper.PrunedCaretWindow))

	lists := map[string][]snippets.AutocompleteSnippet{
		"clipboard":             flatClipboardList(payload.ClipboardSnippets),
		"recentlyVisitedRanges": flatCodeList(payload.RecentlyVisitedRangesSnippets),
		"recentlyEditedRanges":  flatCodeList(payload.RecentlyEditedRangeSnippets),
		"diff":                  flatDiffList(payload.DiffSnippets),
		"recentlyOpenedFiles":   flatCodeList(payload.RecentlyOpenedFileSnippets),
		"base":                  base,
	}

	configs := []snippetConfig{
		{key: "clipboard", enabledOrPriority: helper.Options.ExperimentalIncludeClipboard, defaultPriority: 1},
		{key: "recentlyOpenedFiles", enabledOrPriority: helper.Options.UseRecentlyOpened, defaultPriority: 2},
		{key: "recentlyVisitedRanges", enabledOrPriority: helper.Options.ExperimentalIncludeRecentlyVisitedRanges, defaultPriority: 3},
		{key: "recentlyEditedRanges", enabledOrPriority: helper.Options.ExperimentalIncludeRecentlyEditedRanges, defaultPriority: 4},
		{key: "diff", enabledOrPriority: helper.Options.ExperimentalIncludeDiff, defaultPriority: 5},
		{key: "base", enabledOrPriority: true, defaultPriority: 99},
	}

	type orderedKey struct {
		key      string
		priority int
	}
	order := make([]orderedKey, 0, len(configs))
	for _, cfg := range configs {
		if !isTruthy(cfg.enabledOrPriority) {
			continue
		}
		order = append(order, orderedKey{key: cfg.key, priority: priorityOf(cfg.enabledOrPriority, cfg.defaultPriority)})
	}
	sort.SliceStable(order, func(i, j int) bool { return order[i].priority < order[j].priority })

	finalSnippets := []snippets.AutocompleteSnippet{}
	remainingTokenCount := getRemainingTokenCount(helper)
	addedFilepaths := map[string]struct{}{}

	for _, item := range order {
		if item.key == "recentlyOpenedFiles" && helper.Options.UseRecentlyOpened {
			processed := FormatOpenedFilesContext(
				payload.RecentlyOpenedFileSnippets,
				remainingTokenCount,
				helper,
				finalSnippets,
				tokenBuffer,
			)
			for _, snippet := range processed {
				flat := snippets.AutocompleteSnippet{Content: snippet.Content, Type: snippet.Type, Filepath: snippet.Filepath}
				if !IsValidSnippet(flat) {
					continue
				}
				size := llm.CountTokens(snippet.Content, helper.ModelName) + tokenBuffer
				if remainingTokenCount >= size {
					finalSnippets = append(finalSnippets, flat)
					addedFilepaths[snippet.Filepath] = struct{}{}
					remainingTokenCount -= size
				}
			}
		} else {
			for _, snippet := range lists[item.key] {
				if snippet.Type == snippets.AutocompleteSnippetTypeCode {
					if _, exists := addedFilepaths[snippet.Filepath]; exists {
						continue
					}
				}
				if !IsValidSnippet(snippet) {
					continue
				}
				size := llm.CountTokens(snippet.Content, helper.ModelName) + tokenBuffer
				if remainingTokenCount >= size {
					finalSnippets = append(finalSnippets, snippet)
					if snippet.Filepath != "" {
						addedFilepaths[snippet.Filepath] = struct{}{}
					}
					remainingTokenCount -= size
				}
			}
		}

		if remainingTokenCount <= 0 {
			break
		}
	}

	return finalSnippets
}

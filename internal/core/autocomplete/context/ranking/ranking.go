// 代码片段排序：按与光标窗口的 Jaccard 相似度打分、合并同文件重叠区间、按 token 预算填充提示词。
//
// 来源：core/autocomplete/context/ranking/index.ts
package ranking

import (
	"regexp"
	"sort"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
	autocompleteutil "github.com/linanwanttodo/TNT/internal/core/autocomplete/util"
	"github.com/linanwanttodo/TNT/internal/core/llm"
)

// AutocompleteSnippetDeprecated 是带可选分数的文件区间片段（对应 TS 的 RangeInFileWithContents & { score? }）。
type AutocompleteSnippetDeprecated struct {
	core.RangeInFileWithContents
	Score *float64 `json:"score,omitempty"`
}

// symbolSeparatorRe 把片段文本拆成符号；对应 TS 的 /[\s.,\/#!$%\^&\*;:{}=\-_`~()\[\]]/g。
var symbolSeparatorRe = regexp.MustCompile("[\\s.,/#!$%^&*;:{}=\\-_`~()\\[\\]]")

// GetSymbolsForSnippet 按分隔符把片段拆成去重后的符号列表（保持首次出现顺序）。
func GetSymbolsForSnippet(snippet string) []string {
	seen := make(map[string]struct{})
	symbols := make([]string, 0)
	for _, part := range symbolSeparatorRe.Split(snippet, -1) {
		trimmed := strings.TrimSpace(part)
		if trimmed == "" {
			continue
		}
		if _, ok := seen[trimmed]; ok {
			continue
		}
		seen[trimmed] = struct{}{}
		symbols = append(symbols, trimmed)
	}
	return symbols
}

// jaccardSimilarity 计算两份文本共享符号数 / 符号并集大小。
func jaccardSimilarity(a, b string) float64 {
	aList := GetSymbolsForSnippet(a)
	bList := GetSymbolsForSnippet(b)
	aSet := make(map[string]struct{}, len(aList))
	for _, symbol := range aList {
		aSet[symbol] = struct{}{}
	}
	bSet := make(map[string]struct{}, len(bList))
	for _, symbol := range bList {
		bSet[symbol] = struct{}{}
	}
	union := make(map[string]struct{}, len(aSet)+len(bSet))
	for symbol := range aSet {
		union[symbol] = struct{}{}
	}
	for symbol := range bSet {
		union[symbol] = struct{}{}
	}
	if len(union) == 0 {
		return 0
	}
	intersection := 0
	for symbol := range aSet {
		if _, ok := bSet[symbol]; ok {
			intersection++
		}
	}
	return float64(intersection) / float64(len(union))
}

// RankAndOrderSnippets 给片段打分、去重合并并按分数升序返回（耗时越少越靠前）。
func RankAndOrderSnippets(ranges []AutocompleteSnippetDeprecated, helper *autocompleteutil.HelperVars) []AutocompleteSnippetDeprecated {
	prefixRunes := []rune(helper.FullPrefix)
	suffixRunes := []rune(helper.FullSuffix)
	prefixWindow := int(float64(helper.Options.SlidingWindowSize) * helper.Options.SlidingWindowPrefixPercentage)
	if prefixWindow < 0 {
		prefixWindow = 0
	}
	suffixWindow := int(float64(helper.Options.SlidingWindowSize) * (1 - helper.Options.SlidingWindowPrefixPercentage))
	if suffixWindow < 0 {
		suffixWindow = 0
	}
	windowAroundCursor := tailRunes(prefixRunes, prefixWindow) + headRunes(suffixRunes, suffixWindow)

	snippets := make([]AutocompleteSnippetDeprecated, len(ranges))
	for i, snippet := range ranges {
		if snippet.Score == nil {
			score := jaccardSimilarity(snippet.Contents, windowAroundCursor)
			snippet.Score = &score
		}
		snippets[i] = snippet
	}
	uniqueSnippets := deduplicateSnippets(snippets)
	sort.SliceStable(uniqueSnippets, func(i, j int) bool {
		return scoreOf(uniqueSnippets[i]) < scoreOf(uniqueSnippets[j])
	})
	return uniqueSnippets
}

func scoreOf(snippet AutocompleteSnippetDeprecated) float64 {
	if snippet.Score == nil {
		return 0
	}
	return *snippet.Score
}

func tailRunes(runes []rune, n int) string {
	if n <= 0 {
		// 与 TS 的 slice(-n) 一致：n 为 0 时返回整个字符串（实际调用不会触发负窗口）。
		return string(runes)
	}
	if n >= len(runes) {
		return string(runes)
	}
	return string(runes[len(runes)-n:])
}

func headRunes(runes []rune, n int) string {
	if n <= 0 {
		return ""
	}
	if n >= len(runes) {
		return string(runes)
	}
	return string(runes[:n])
}

// deduplicateSnippets 按文件分组后合并重叠区间。
func deduplicateSnippets(snippets []AutocompleteSnippetDeprecated) []AutocompleteSnippetDeprecated {
	fileGroups := make(map[string][]AutocompleteSnippetDeprecated)
	fileOrder := make([]string, 0, len(snippets))
	for _, snippet := range snippets {
		if _, ok := fileGroups[snippet.Filepath]; !ok {
			fileOrder = append(fileOrder, snippet.Filepath)
		}
		fileGroups[snippet.Filepath] = append(fileGroups[snippet.Filepath], snippet)
	}

	allRanges := make([]AutocompleteSnippetDeprecated, 0, len(snippets))
	for _, file := range fileOrder {
		allRanges = append(allRanges, mergeSnippetsByRange(fileGroups[file])...)
	}
	return allRanges
}

// mergeSnippetsByRange 合并同一文件里首尾行重叠的片段。
func mergeSnippetsByRange(snippets []AutocompleteSnippetDeprecated) []AutocompleteSnippetDeprecated {
	if len(snippets) <= 1 {
		return snippets
	}

	sorted := append([]AutocompleteSnippetDeprecated(nil), snippets...)
	sort.SliceStable(sorted, func(i, j int) bool {
		return sorted[i].Range.Start.Line < sorted[j].Range.Start.Line
	})
	merged := make([]AutocompleteSnippetDeprecated, 0, len(sorted))

	for _, next := range sorted {
		if len(merged) > 0 {
			last := &merged[len(merged)-1]
			if last.Range.End.Line >= next.Range.Start.Line {
				// 合并到上一段：分数取大，区间终点延伸到 next 的终点。
				if scoreOf(*last) < scoreOf(next) {
					score := scoreOf(next)
					last.Score = &score
				}
				last.Range.End = next.Range.End
				last.Contents = mergeOverlappingRangeContents(*last, next)
				continue
			}
		}
		merged = append(merged, next)
	}

	return merged
}

// mergeOverlappingRangeContents 用 first 的尾部重叠行拼接 second 的内容。
func mergeOverlappingRangeContents(first, second AutocompleteSnippetDeprecated) string {
	firstLines := strings.Split(first.Contents, "\n")
	numOverlapping := first.Range.End.Line - second.Range.Start.Line
	if numOverlapping < 0 {
		numOverlapping = 0
	}
	if numOverlapping > len(firstLines) {
		numOverlapping = len(firstLines)
	}
	return strings.Join(firstLines[len(firstLines)-numOverlapping:], "\n") + "\n" + second.Contents
}

// FillPromptWithSnippets 按 token 预算依次填入片段（假定片段已按分数排序）。
func FillPromptWithSnippets(snippets []AutocompleteSnippetDeprecated, maxSnippetTokens int, modelName string) []AutocompleteSnippetDeprecated {
	tokensRemaining := maxSnippetTokens
	keptSnippets := make([]AutocompleteSnippetDeprecated, 0, len(snippets))
	for _, snippet := range snippets {
		tokenCount := llm.CountTokens(snippet.Contents, modelName)
		if tokensRemaining-tokenCount >= 0 {
			tokensRemaining -= tokenCount
			keptSnippets = append(keptSnippets, snippet)
		}
	}
	return keptSnippets
}

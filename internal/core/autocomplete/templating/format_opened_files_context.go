// 把最近打开文件片段装入剩余提示词预算：优先整段保留，放不下时按最近程度与体积打分裁剪。
// 来源：core/autocomplete/templating/formatOpenedFilesContext.ts
package templating

import (
	"math"
	"sort"
	"unicode/utf8"

	"github.com/linanwanttodo/TNT/internal/core/autocomplete/snippets"
	autocompleteutil "github.com/linanwanttodo/TNT/internal/core/autocomplete/util"
	"github.com/linanwanttodo/TNT/internal/core/llm"
)

var logMin, logMax float64

const (
	numFilesConsidered    = 10
	defaultNumFilesUsed   = 5
	recencyWeight         = 0.6
	sizeWeight            = 0.4
	minSize               = 10
	minTokensInSnippet    = 125
	openedFileTokenBuffer = 10 // 片段描述等可能占用的额外 token
)

// FormatOpenedFilesContext 在剩余 token 预算内选择并裁剪打开文件的片段。
func FormatOpenedFilesContext(
	recentlyOpenedFilesSnippets []snippets.AutocompleteCodeSnippet,
	remainingTokenCount int,
	helper *autocompleteutil.HelperVars,
	alreadyAddedSnippets []snippets.AutocompleteSnippet,
	tokenBuffer int,
) []snippets.AutocompleteCodeSnippet {
	if len(recentlyOpenedFilesSnippets) == 0 {
		return []snippets.AutocompleteCodeSnippet{}
	}

	// 去重：已经加入提示词的片段不再重复包含
	for _, snippet := range alreadyAddedSnippets {
		if snippet.Type != snippets.AutocompleteSnippetTypeCode {
			continue
		}
		filtered := make([]snippets.AutocompleteCodeSnippet, 0, len(recentlyOpenedFilesSnippets))
		for _, candidate := range recentlyOpenedFilesSnippets {
			if candidate.Filepath != snippet.Filepath {
				filtered = append(filtered, candidate)
			}
		}
		recentlyOpenedFilesSnippets = filtered
	}

	// 计算能完整放进剩余 token 的片段数
	numSnippetsThatFit := 0
	totalTokens := 0
	numFilesUsed := min(defaultNumFilesUsed, len(recentlyOpenedFilesSnippets))

	for i := 0; i < len(recentlyOpenedFilesSnippets); i++ {
		snippetTokens := llm.CountTokens(recentlyOpenedFilesSnippets[i].Content, helper.ModelName)
		if totalTokens+snippetTokens < remainingTokenCount-tokenBuffer {
			totalTokens += snippetTokens
			numSnippetsThatFit++
		} else {
			break
		}
	}

	// 全部（或超过默认数量的）未裁剪片段都放得下时直接返回
	if numSnippetsThatFit >= numFilesUsed {
		return recentlyOpenedFilesSnippets[:numSnippetsThatFit]
	}

	// 放不下时按分数排序并自适应裁剪
	SetLogStats(recentlyOpenedFilesSnippets)
	topScoredSnippets := RankByScore(recentlyOpenedFilesSnippets)
	n := len(topScoredSnippets)
	for remainingTokenCount-tokenBuffer < n*minTokensInSnippet {
		topScoredSnippets = topScoredSnippets[:len(topScoredSnippets)-1]
		n = len(topScoredSnippets)
		if n == 0 {
			break
		}
	}

	trimmedSnippets := []snippets.AutocompleteCodeSnippet{}
	for n > 0 {
		w := 2.0 / float64(n+1)
		snippetTokenLimit := int(math.Floor(
			float64(minTokensInSnippet) +
				w*float64(remainingTokenCount-tokenBuffer-n*minTokensInSnippet),
		))

		trimmed := TrimSnippetForContext(topScoredSnippets[0], snippetTokenLimit, helper.ModelName)
		trimmedSnippets = append(trimmedSnippets, trimmed.NewSnippet)
		remainingTokenCount -= trimmed.NewTokens
		topScoredSnippets = topScoredSnippets[1:]
		n = len(topScoredSnippets)
	}

	return trimmedSnippets
}

type scoredSnippet struct {
	snippet       snippets.AutocompleteCodeSnippet
	originalIndex int
	score         float64
}

// RankByScore 按最近程度与体积的综合得分降序排列片段，最多保留 defaultNumFilesUsed 个。
func RankByScore(snippetsList []snippets.AutocompleteCodeSnippet) []snippets.AutocompleteCodeSnippet {
	if len(snippetsList) == 0 {
		return []snippets.AutocompleteCodeSnippet{}
	}

	topSnippets := snippetsList[:min(numFilesConsidered, len(snippetsList))]
	scored := make([]scoredSnippet, len(topSnippets))
	for i, snippet := range topSnippets {
		scored[i] = scoredSnippet{
			snippet:       snippet,
			originalIndex: i,
			score:         GetRecencyAndSizeScore(i, snippet),
		}
	}

	// JS Array.sort 是稳定排序；得分相同保持原顺序
	sort.SliceStable(scored, func(i, j int) bool { return scored[i].score > scored[j].score })

	limit := min(defaultNumFilesUsed, len(scored))
	result := make([]snippets.AutocompleteCodeSnippet, 0, limit)
	for _, item := range scored[:limit] {
		result = append(result, item.snippet)
	}
	return result
}

// GetRecencyAndSizeScore 返回最近程度（指数衰减）与体积（对数归一化）的线性组合。
func GetRecencyAndSizeScore(index int, snippet snippets.AutocompleteCodeSnippet) float64 {
	recencyScore := math.Pow(1.15, float64(-1*index))

	logCurrent := math.Log(math.Max(float64(utf8.RuneCountInString(snippet.Content)), float64(minSize)))
	sizeScore := 0.5
	if logMax != logMin {
		sizeScore = 1 - (logCurrent-logMin)/(logMax-logMin)
	}

	return recencyWeight*recencyScore + sizeWeight*sizeScore
}

// SetLogStats 根据前 10 个片段的内容长度设置 logMin/logMax 归一化基准。
func SetLogStats(snippetsList []snippets.AutocompleteCodeSnippet) {
	minVal := math.Inf(1)
	maxVal := math.Inf(-1)
	limit := min(len(snippetsList), 10)
	for i := 0; i < limit; i++ {
		size := float64(utf8.RuneCountInString(snippetsList[i].Content))
		if size < minVal {
			minVal = size
		}
		if size > maxVal {
			maxVal = size
		}
	}
	logMin = math.Log(math.Max(minVal, float64(minSize)))
	logMax = math.Log(math.Max(maxVal, float64(minSize)))
}

// TrimmedSnippet 是 trimSnippetForContext 的结果。
type TrimmedSnippet struct {
	NewSnippet snippets.AutocompleteCodeSnippet
	NewTokens  int
}

// TrimSnippetForContext 在超过 token 上限时按 token 截断片段内容。
func TrimSnippetForContext(snippet snippets.AutocompleteCodeSnippet, maxTokens int, modelName string) TrimmedSnippet {
	numTokensInSnippet := llm.CountTokens(snippet.Content, modelName)
	if numTokensInSnippet <= maxTokens {
		return TrimmedSnippet{NewSnippet: snippet, NewTokens: numTokensInSnippet}
	}

	trimmedCode := llm.PruneStringFromBottom(modelName, maxTokens, snippet.Content)
	trimmed := snippets.AutocompleteCodeSnippet{
		Content:  trimmedCode,
		Type:     snippet.Type,
		Filepath: snippet.Filepath,
	}
	return TrimmedSnippet{
		NewSnippet: trimmed,
		NewTokens:  llm.CountTokens(trimmedCode, modelName),
	}
}

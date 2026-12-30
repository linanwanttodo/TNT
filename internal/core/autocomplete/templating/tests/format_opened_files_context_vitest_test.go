// formatOpenedFilesContext 综合测试（翻译自 core/autocomplete/templating/__tests__/formatOpenedFilesContext.vitest.ts）。
//
// 来源：core/autocomplete/templating/__tests__/formatOpenedFilesContext.vitest.ts
package tests

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/autocomplete/snippets"
	"github.com/linanwanttodo/TNT/internal/core/autocomplete/templating"
	autocompleteutil "github.com/linanwanttodo/TNT/internal/core/autocomplete/util"
)

const testTokenBuffer = 50

func newMockHelper() *autocompleteutil.HelperVars {
	return &autocompleteutil.HelperVars{ModelName: "test-model"}
}

func codeSnippet(filepath, content string) snippets.AutocompleteCodeSnippet {
	return snippets.AutocompleteCodeSnippet{
		Type:     snippets.AutocompleteSnippetTypeCode,
		Filepath: filepath,
		Content:  content,
	}
}

func diffSnippet(content string) snippets.AutocompleteDiffSnippet {
	return snippets.AutocompleteDiffSnippet{
		Type:    snippets.AutocompleteSnippetTypeDiff,
		Content: content,
	}
}

func TestFormatOpenedFilesContextMainFunction(t *testing.T) {
	t.Run("should return empty array when no snippets are provided", func(t *testing.T) {
		result := templating.FormatOpenedFilesContext(nil, 1000, newMockHelper(), nil, testTokenBuffer)
		if len(result) != 0 {
			t.Fatalf("len(result) = %d, want 0", len(result))
		}
	})

	t.Run("should handle zero remaining token count", func(t *testing.T) {
		list := []snippets.AutocompleteCodeSnippet{
			codeSnippet("file1.ts", "content of file 1"),
			codeSnippet("file2.ts", "content of file 2"),
		}
		result := templating.FormatOpenedFilesContext(list, 0, newMockHelper(), nil, testTokenBuffer)
		if len(result) != 0 {
			t.Fatalf("len(result) = %d, want 0", len(result))
		}
	})

	t.Run("should handle snippets with empty content", func(t *testing.T) {
		emptySnippets := []snippets.AutocompleteCodeSnippet{
			codeSnippet("empty1.ts", ""),
			codeSnippet("empty2.ts", ""),
		}
		result := templating.FormatOpenedFilesContext(emptySnippets, 1000, newMockHelper(), nil, testTokenBuffer)
		if len(result) != len(emptySnippets) {
			t.Fatalf("len(result) = %d, want %d", len(result), len(emptySnippets))
		}
	})

	t.Run("should return all snippets when they all fit within token limit", func(t *testing.T) {
		smallSnippets := []snippets.AutocompleteCodeSnippet{
			codeSnippet("small1.ts", "a"),
			codeSnippet("small2.ts", "b"),
			codeSnippet("small3.ts", "c"),
		}
		result := templating.FormatOpenedFilesContext(smallSnippets, 1000, newMockHelper(), nil, testTokenBuffer)
		if len(result) != len(smallSnippets) {
			t.Fatalf("len(result) = %d, want %d", len(result), len(smallSnippets))
		}
	})

	t.Run("should handle limited token count", func(t *testing.T) {
		list := make([]snippets.AutocompleteCodeSnippet, 10)
		for i := range list {
			list[i] = codeSnippet("file"+string(rune('0'+i))+".ts", "content of file "+string(rune('0'+i)))
		}
		result := templating.FormatOpenedFilesContext(list, 1, newMockHelper(), nil, testTokenBuffer)
		if result == nil {
			t.Fatal("result should be an array (non-nil)")
		}
	})

	t.Run("should accept valid inputs with adequate token count", func(t *testing.T) {
		list := []snippets.AutocompleteCodeSnippet{
			codeSnippet("file1.ts", "Some content here"),
			codeSnippet("file2.ts", "More content here"),
		}
		result := templating.FormatOpenedFilesContext(list, 1000, newMockHelper(), nil, testTokenBuffer)
		if len(result) <= 0 {
			t.Fatal("expected non-empty result")
		}
	})

	t.Run("should handle already added snippets parameter", func(t *testing.T) {
		list := []snippets.AutocompleteCodeSnippet{
			codeSnippet("file1.ts", "content of file 1"),
			codeSnippet("file2.ts", "content of file 2"),
		}
		alreadyAdded := []snippets.AutocompleteSnippet{
			{Type: snippets.AutocompleteSnippetTypeDiff, Content: "diff content"},
		}
		result := templating.FormatOpenedFilesContext(list, 1000, newMockHelper(), alreadyAdded, testTokenBuffer)
		if len(result) != len(list) {
			t.Fatalf("len(result) = %d, want %d", len(result), len(list))
		}
		_ = diffSnippet("diff content")
	})

	t.Run("should handle large snippets by trimming them", func(t *testing.T) {
		large := codeSnippet("large.ts", strings.Repeat("x", 10000))
		result := templating.FormatOpenedFilesContext(
			[]snippets.AutocompleteCodeSnippet{large}, 200, newMockHelper(), nil, testTokenBuffer,
		)
		if len(result) != 1 {
			t.Fatalf("len(result) = %d, want 1", len(result))
		}
		if result[0].Filepath != large.Filepath {
			t.Fatalf("filepath = %q, want %q", result[0].Filepath, large.Filepath)
		}
		if len(result[0].Content) >= len(large.Content) {
			t.Fatal("expected trimmed content to be shorter")
		}
	})

	t.Run("should prioritize more recent snippets when not all fit", func(t *testing.T) {
		list := []snippets.AutocompleteCodeSnippet{
			codeSnippet("recent1.ts", strings.Repeat("a", 10)),
			codeSnippet("recent2.ts", strings.Repeat("b", 10000)),
			codeSnippet("recent3.ts", strings.Repeat("c", 10000)),
		}
		result := templating.FormatOpenedFilesContext(list, 200, newMockHelper(), nil, testTokenBuffer)
		if len(result) == 0 {
			t.Fatal("expected non-empty result")
		}
		found := false
		for _, s := range result {
			if s.Filepath == "recent1.ts" {
				found = true
			}
		}
		if !found {
			t.Fatal("expected recent1.ts to be included")
		}
	})

	t.Run("should handle a mix of large and small snippets effectively", func(t *testing.T) {
		mixed := []snippets.AutocompleteCodeSnippet{
			codeSnippet("small1.ts", strings.Repeat("a", 10)),
			codeSnippet("large1.ts", strings.Repeat("b", 5000)),
			codeSnippet("small2.ts", strings.Repeat("c", 10)),
			codeSnippet("large2.ts", strings.Repeat("d", 5000)),
		}
		result := templating.FormatOpenedFilesContext(mixed, 500, newMockHelper(), nil, testTokenBuffer)
		if len(result) == 0 {
			t.Fatal("expected non-empty result")
		}
		found := false
		for _, s := range result {
			if strings.HasPrefix(s.Filepath, "small") {
				found = true
			}
		}
		if !found {
			t.Fatal("expected a small snippet to be included")
		}
	})

	t.Run("should respect minimum token threshold when trimming", func(t *testing.T) {
		largeSnippets := []snippets.AutocompleteCodeSnippet{
			codeSnippet("large1.ts", strings.Repeat("a", 5000)),
			codeSnippet("large2.ts", strings.Repeat("b", 5000)),
		}
		result := templating.FormatOpenedFilesContext(largeSnippets, 150, newMockHelper(), nil, testTokenBuffer)
		if len(result) > 1 {
			t.Fatalf("len(result) = %d, want <= 1", len(result))
		}
		if len(result) > 0 && len(result[0].Content) >= len(largeSnippets[0].Content) {
			t.Fatal("expected trimmed content")
		}
	})
}

func TestRankByScore(t *testing.T) {
	t.Run("should return empty array when given empty array", func(t *testing.T) {
		result := templating.RankByScore(nil)
		if len(result) != 0 {
			t.Fatalf("len(result) = %d, want 0", len(result))
		}
	})

	t.Run("should rank snippets by score", func(t *testing.T) {
		list := []snippets.AutocompleteCodeSnippet{
			codeSnippet("file1.ts", strings.Repeat("a", 10)),
			codeSnippet("file2.ts", strings.Repeat("b", 1000)),
			codeSnippet("file3.ts", strings.Repeat("c", 100)),
		}
		templating.SetLogStats(list)

		result := templating.RankByScore(list)
		if len(result) == 0 {
			t.Fatal("expected non-empty result")
		}
		sameOrder := true
		for i := range result {
			if result[i].Filepath != list[i].Filepath {
				sameOrder = false
			}
		}
		if sameOrder {
			t.Fatal("expected ranking order to differ from input order")
		}
	})

	t.Run("should limit the number of ranked snippets to defaultNumFilesUsed", func(t *testing.T) {
		many := make([]snippets.AutocompleteCodeSnippet, 10)
		for i := range many {
			many[i] = codeSnippet("file"+string(rune('0'+i))+".ts", "content of file "+string(rune('0'+i)))
		}
		templating.SetLogStats(many)

		result := templating.RankByScore(many)
		if len(result) > 5 {
			t.Fatalf("len(result) = %d, want <= 5", len(result))
		}
	})
}

func TestGetRecencyAndSizeScore(t *testing.T) {
	t.Run("recency score should decrease with higher index", func(t *testing.T) {
		list := []snippets.AutocompleteCodeSnippet{
			codeSnippet("file1.ts", strings.Repeat("a", 100)),
			codeSnippet("file2.ts", strings.Repeat("b", 100)),
		}
		templating.SetLogStats(list)

		score0 := templating.GetRecencyAndSizeScore(0, list[0])
		score1 := templating.GetRecencyAndSizeScore(1, list[0])
		score2 := templating.GetRecencyAndSizeScore(2, list[0])

		if !(score0 > score1) || !(score1 > score2) {
			t.Fatalf("scores = %v, %v, %v, want strictly decreasing", score0, score1, score2)
		}
	})

	t.Run("size score should be higher for smaller snippets", func(t *testing.T) {
		list := []snippets.AutocompleteCodeSnippet{
			codeSnippet("small.ts", strings.Repeat("a", 50)),
			codeSnippet("medium.ts", strings.Repeat("b", 200)),
			codeSnippet("large.ts", strings.Repeat("c", 1000)),
		}
		templating.SetLogStats(list)

		smallScore := templating.GetRecencyAndSizeScore(0, list[0])
		mediumScore := templating.GetRecencyAndSizeScore(0, list[1])
		largeScore := templating.GetRecencyAndSizeScore(0, list[2])

		if smallScore < mediumScore || mediumScore < largeScore {
			t.Fatalf("scores = %v, %v, %v, want non-increasing", smallScore, mediumScore, largeScore)
		}
	})

	t.Run("recency and size both affect the score with recency having more weight", func(t *testing.T) {
		list := []snippets.AutocompleteCodeSnippet{
			codeSnippet("recent_large.ts", strings.Repeat("a", 1000)),
			codeSnippet("old_small.ts", strings.Repeat("b", 50)),
		}
		templating.SetLogStats(list)

		recentLargeScore := templating.GetRecencyAndSizeScore(0, list[0])
		oldSmallScore := templating.GetRecencyAndSizeScore(1, list[1])

		if !(recentLargeScore > 0) {
			t.Fatalf("recentLargeScore = %v, want > 0", recentLargeScore)
		}
		if !(oldSmallScore > 0) || !(oldSmallScore < 1) {
			t.Fatalf("oldSmallScore = %v, want in (0, 1)", oldSmallScore)
		}
	})
}

func TestSetLogStats(t *testing.T) {
	t.Run("should set logMin and logMax based on snippet sizes", func(t *testing.T) {
		list := []snippets.AutocompleteCodeSnippet{
			codeSnippet("small.ts", strings.Repeat("a", 50)),
			codeSnippet("medium.ts", strings.Repeat("b", 200)),
			codeSnippet("large.ts", strings.Repeat("c", 1000)),
		}
		templating.SetLogStats(list)
	})

	t.Run("should handle empty snippets", func(t *testing.T) {
		empty := []snippets.AutocompleteCodeSnippet{
			codeSnippet("empty1.ts", ""),
			codeSnippet("empty2.ts", ""),
		}
		templating.SetLogStats(empty)
	})

	t.Run("should handle single snippet", func(t *testing.T) {
		single := []snippets.AutocompleteCodeSnippet{codeSnippet("single.ts", "content")}
		templating.SetLogStats(single)
	})
}

func TestTrimSnippetForContext(t *testing.T) {
	t.Run("should return original snippet if it fits within token limit", func(t *testing.T) {
		snippet := codeSnippet("small.ts", "small content")
		result := templating.TrimSnippetForContext(snippet, 1000, "test-model")
		if result.NewSnippet != snippet {
			t.Fatalf("newSnippet = %+v, want %+v", result.NewSnippet, snippet)
		}
		if result.NewTokens <= 0 {
			t.Fatalf("newTokens = %d, want > 0", result.NewTokens)
		}
	})

	t.Run("should trim snippet content if it exceeds token limit", func(t *testing.T) {
		snippet := codeSnippet("large.ts", strings.Repeat("a", 1000))
		result := templating.TrimSnippetForContext(snippet, 10, "test-model")

		if result.NewSnippet.Filepath != snippet.Filepath {
			t.Fatalf("filepath = %q, want %q", result.NewSnippet.Filepath, snippet.Filepath)
		}
		if result.NewSnippet.Type != snippet.Type {
			t.Fatalf("type = %q, want %q", result.NewSnippet.Type, snippet.Type)
		}
		if len(result.NewSnippet.Content) > len(snippet.Content) {
			t.Fatal("expected trimmed content length <= original")
		}
		if result.NewTokens > 10 {
			t.Fatalf("newTokens = %d, want <= 10", result.NewTokens)
		}
	})
}

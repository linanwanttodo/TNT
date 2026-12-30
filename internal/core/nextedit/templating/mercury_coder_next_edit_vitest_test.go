// 文件用途：Mercury Coder 提示词片段构造的等价测试（翻译自 TS vitest）。
// 来源：core/nextEdit/templating/mercuryCoderNextEdit.vitest.ts
package templating

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/nextedit"
)

func TestRecentlyViewedCodeSnippetsBlock(t *testing.T) {
	t.Run("should format a list of code snippets correctly", func(t *testing.T) {
		snippets := []MercuryCodeSnippet{
			{Filepath: "/path/to/file1.ts", Content: "const a = 1;"},
			{Filepath: "/path/to/file2.ts", Content: "function test() { return true; }"},
		}

		result := RecentlyViewedCodeSnippetsBlock(snippets)

		expected := nextedit.MercuryRecentlyViewedCodeSnippetOpen + "\n" +
			"code_snippet_file_path: /path/to/file1.ts\n" +
			"const a = 1;\n" +
			nextedit.MercuryRecentlyViewedCodeSnippetClose + "\n" +
			nextedit.MercuryRecentlyViewedCodeSnippetOpen + "\n" +
			"code_snippet_file_path: /path/to/file2.ts\n" +
			"function test() { return true; }\n" +
			nextedit.MercuryRecentlyViewedCodeSnippetClose
		if result != expected {
			t.Fatalf("got:\n%q\nwant:\n%q", result, expected)
		}
	})

	t.Run("should handle empty snippets array", func(t *testing.T) {
		if got := RecentlyViewedCodeSnippetsBlock([]MercuryCodeSnippet{}); got != "" {
			t.Fatalf("got %q, want empty", got)
		}
	})
}

func TestMercuryMercuryCurrentFileContentBlock(t *testing.T) {
	t.Run("should correctly format current file content with editable region and cursor", func(t *testing.T) {
		fileContent := "line 1\nline 2\nline 3\nline 4\nline 5"
		result := MercuryCurrentFileContentBlock(fileContent, 1, 3, core.Position{Line: 2, Character: 3})

		expected := "line 1\n" +
			nextedit.MercuryCodeToEditOpen + "\n" +
			"line 2\n" +
			"lin" + nextedit.MercuryCursor + "e 3\n" +
			"line 4\n" +
			nextedit.MercuryCodeToEditClose + "\n" +
			"line 5"
		if result != expected {
			t.Fatalf("got:\n%q\nwant:\n%q", result, expected)
		}
	})

	t.Run("should handle cursor at the beginning of a line", func(t *testing.T) {
		result := MercuryCurrentFileContentBlock("line 1\nline 2\nline 3", 0, 2, core.Position{Line: 1, Character: 0})
		if !strings.Contains(result, nextedit.MercuryCodeToEditOpen) ||
			!strings.Contains(result, nextedit.MercuryCursor+"line 2") ||
			!strings.Contains(result, nextedit.MercuryCodeToEditClose) {
			t.Fatalf("unexpected result: %q", result)
		}
	})

	t.Run("should handle cursor at the end of a line", func(t *testing.T) {
		result := MercuryCurrentFileContentBlock("line 1\nline 2\nline 3", 0, 2, core.Position{Line: 1, Character: 6})
		if !strings.Contains(result, "line 2"+nextedit.MercuryCursor) {
			t.Fatalf("unexpected result: %q", result)
		}
	})
}

func TestMercuryEditHistoryBlock(t *testing.T) {
	t.Run("should return the edit diff history unchanged", func(t *testing.T) {
		diffHistory := "diff --git a/file.ts b/file.ts\n==============================\n@@ -1,3 +1,4 @@"
		if got := MercuryEditHistoryBlock([]string{diffHistory}); got != "@@ -1,3 +1,4 @@" {
			t.Fatalf("got %q", got)
		}
	})

	t.Run("should handle empty diff history", func(t *testing.T) {
		if got := MercuryEditHistoryBlock([]string{}); got != "" {
			t.Fatalf("got %q, want empty", got)
		}
	})
}

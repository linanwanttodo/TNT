// markdownUtils 测试：围栏头判定、markdown 文件判定、嵌套代码块状态与流收集。
//
// 来源：core/utils/markdownUtils.vitest.ts
package utils

import (
	"reflect"
	"slices"
	"testing"
)

func TestHeaderIsMarkdown(t *testing.T) {
	cases := []struct {
		header string
		want   bool
	}{
		{"md", true}, {"markdown", true}, {"gfm", true}, {"github-markdown", true},
		{"lang md", true}, {"something markdown", true}, {"language gfm", true}, {"spec github-markdown", true},
		{"example.md", true}, {"document.markdown", true}, {"readme.gfm", true},
		{"example.md additional text", true}, {"document.markdown with some description", true}, {"readme.gfm v2.0", true},
		{"javascript", false}, {"typescript", false}, {"plain", false}, {"python", false},
		{"", false}, {"mdx", false}, {"readme md", true}, {"md.js", false},
		{"MD", false}, {"MARKDOWN", false}, {"example.MD", false}, {"lang MD", false},
		{"  md", true}, {"md  ", true}, {"hello-md", false}, {"markdown:", false},
	}
	for _, tc := range cases {
		if got := HeaderIsMarkdown(tc.header); got != tc.want {
			t.Errorf("HeaderIsMarkdown(%q) = %v, want %v", tc.header, got, tc.want)
		}
	}
}

func TestIsMarkdownFile(t *testing.T) {
	matching := []string{
		"README.md", "docs/guide.md", "/path/to/file.md",
		"README.markdown", "docs/guide.markdown", "/path/to/file.markdown",
		"README.gfm", "docs/guide.gfm", "/path/to/file.gfm",
		"README.MD", "guide.MARKDOWN", "file.GFM",
		"file.backup.md",
	}
	for _, path := range matching {
		if !IsMarkdownFile(path) {
			t.Errorf("IsMarkdownFile(%q) = false, want true", path)
		}
	}
	nonMatching := []string{
		"script.js", "style.css", "data.json", "document.txt",
		"", "README", "Dockerfile", "config.test.js",
	}
	for _, path := range nonMatching {
		if IsMarkdownFile(path) {
			t.Errorf("IsMarkdownFile(%q) = true, want false", path)
		}
	}
}

func TestMarkdownBlockStateTracker(t *testing.T) {
	t.Run("initializes with empty lines", func(t *testing.T) {
		tracker := NewMarkdownBlockStateTracker(nil)
		if tracker.ShouldStopAtPosition(0) {
			t.Fatal("want false for empty tracker")
		}
	})

	t.Run("initializes with non-markdown lines", func(t *testing.T) {
		tracker := NewMarkdownBlockStateTracker([]string{"const x = 5;", "console.log(x);"})
		if tracker.ShouldStopAtPosition(0) || tracker.ShouldStopAtPosition(1) {
			t.Fatal("want false for non-markdown lines")
		}
	})

	t.Run("detects simple markdown blocks", func(t *testing.T) {
		tracker := NewMarkdownBlockStateTracker([]string{"```markdown", "# Title", "```"})
		if tracker.ShouldStopAtPosition(0) {
			t.Fatal("opening should not stop")
		}
		if tracker.ShouldStopAtPosition(1) {
			t.Fatal("content should not stop")
		}
		if !tracker.ShouldStopAtPosition(2) {
			t.Fatal("closing should stop")
		}
	})

	t.Run("handles nested code blocks within markdown", func(t *testing.T) {
		tracker := NewMarkdownBlockStateTracker([]string{
			"```md", "Here's some code:", "```javascript", "console.log('hello');", "```", "More content", "```",
		})
		if tracker.ShouldStopAtPosition(2) || tracker.ShouldStopAtPosition(4) {
			t.Fatal("nested fences should not stop")
		}
		if !tracker.ShouldStopAtPosition(6) {
			t.Fatal("outer closing should stop")
		}
	})

	t.Run("handles multiple bare backticks", func(t *testing.T) {
		tracker := NewMarkdownBlockStateTracker([]string{
			"```markdown", "Content with ```inline``` code", "```", "More content", "```",
		})
		if tracker.ShouldStopAtPosition(2) {
			t.Fatal("first bare backticks should not stop")
		}
		if !tracker.ShouldStopAtPosition(4) {
			t.Fatal("last bare backticks should stop")
		}
	})

	t.Run("handles non-markdown code blocks", func(t *testing.T) {
		tracker := NewMarkdownBlockStateTracker([]string{"```javascript", "console.log('hello');", "```"})
		if tracker.ShouldStopAtPosition(2) {
			t.Fatal("non-markdown block should not stop")
		}
	})

	t.Run("handles mixed markdown types", func(t *testing.T) {
		tracker := NewMarkdownBlockStateTracker([]string{"```gfm", "# GitHub Flavored Markdown", "```"})
		if !tracker.ShouldStopAtPosition(2) {
			t.Fatal("gfm block should stop")
		}
	})

	t.Run("handles state persistence across multiple calls", func(t *testing.T) {
		tracker := NewMarkdownBlockStateTracker([]string{
			"```markdown", "# Documentation", "```typescript", "interface Config {}", "```", "Final notes", "```",
		})
		if tracker.ShouldStopAtPosition(2) || tracker.ShouldStopAtPosition(4) {
			t.Fatal("inner fences should not stop")
		}
		if !tracker.ShouldStopAtPosition(6) {
			t.Fatal("outer closing should stop")
		}
	})

	t.Run("handles lines that are not closing backticks", func(t *testing.T) {
		tracker := NewMarkdownBlockStateTracker([]string{"```markdown", "Regular content line", "```"})
		if tracker.ShouldStopAtPosition(1) {
			t.Fatal("regular content should not stop")
		}
	})

	t.Run("provides access to trimmed lines", func(t *testing.T) {
		tracker := NewMarkdownBlockStateTracker([]string{"  ```markdown  ", "  # Title  ", "  ```  "})
		want := []string{"```markdown", "# Title", "```"}
		if !reflect.DeepEqual(tracker.GetTrimmedLines(), want) {
			t.Fatalf("got %v, want %v", tracker.GetTrimmedLines(), want)
		}
	})

	t.Run("identifies bare backtick lines correctly", func(t *testing.T) {
		tracker := NewMarkdownBlockStateTracker([]string{"```markdown", "```", "content", "```"})
		want := []bool{false, true, false, true}
		for i, expected := range want {
			if got := tracker.IsBareBacktickLine(i); got != expected {
				t.Errorf("IsBareBacktickLine(%d) = %v, want %v", i, got, expected)
			}
		}
	})

	t.Run("counts remaining bare backticks correctly", func(t *testing.T) {
		tracker := NewMarkdownBlockStateTracker([]string{"```markdown", "```", "content", "```", "more content", "```"})
		cases := map[int]int{0: 3, 1: 2, 3: 1, 5: 0}
		for index, expected := range cases {
			if got := tracker.GetRemainingBareBackticksAfter(index); got != expected {
				t.Errorf("GetRemainingBareBackticksAfter(%d) = %d, want %d", index, got, expected)
			}
		}
	})
}

func TestCollectAllLines(t *testing.T) {
	t.Run("collects all lines from a stream", func(t *testing.T) {
		if got := CollectAllLines(slices.Values([]string{"line1", "line2", "line3"})); !reflect.DeepEqual(got, []string{"line1", "line2", "line3"}) {
			t.Fatalf("got %v", got)
		}
	})
	t.Run("handles empty streams", func(t *testing.T) {
		if got := CollectAllLines(slices.Values([]string{})); len(got) != 0 {
			t.Fatalf("got %v", got)
		}
	})
	t.Run("handles streams with mixed types", func(t *testing.T) {
		want := []any{1, "text", nil, true}
		if got := CollectAllLines(slices.Values(want)); !reflect.DeepEqual(got, want) {
			t.Fatalf("got %v", got)
		}
	})
	t.Run("handles streams with empty strings", func(t *testing.T) {
		want := []string{"", "line2", "", "line4"}
		if got := CollectAllLines(slices.Values(want)); !reflect.DeepEqual(got, want) {
			t.Fatalf("got %v", got)
		}
	})
	t.Run("handles large streams", func(t *testing.T) {
		large := make([]string, 1000)
		for i := range large {
			large[i] = "line" + string(rune('0'+i%10))
		}
		if got := CollectAllLines(slices.Values(large)); !reflect.DeepEqual(got, large) {
			t.Fatal("large stream mismatch")
		}
	})
	t.Run("handles object streams", func(t *testing.T) {
		type lineItem struct {
			Type string
			Line string
		}
		want := []lineItem{{"new", "const x = 5;"}, {"old", "let y = 10;"}}
		if got := CollectAllLines(slices.Values(want)); !reflect.DeepEqual(got, want) {
			t.Fatalf("got %v", got)
		}
	})
}

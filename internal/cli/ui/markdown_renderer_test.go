// Markdown 渲染器基础测试：强调、删除线、行内代码、标题、代码块、链接与 OSC 8。
//
// 来源：extensions/cli/src/ui/MarkdownRenderer.test.tsx
package ui

import (
	"strings"
	"testing"
)

func tnt250MDOf(content string) string {
	return RenderMarkdownString(content, nil)
}

func tnt250MDPlain(frame string) string {
	return tnt250ANSIRe.ReplaceAllString(frame, "")
}

func tnt250MDParts(content string) []MarkdownSegment {
	return ParseMarkdownSegments(&content, nil)
}

func tnt250MDFind(t *testing.T, parts []MarkdownSegment, predicate func(MarkdownSegment) bool) MarkdownSegment {
	t.Helper()
	for _, part := range parts {
		if predicate(part) {
			return part
		}
	}
	t.Fatalf("no segment matched; parts=%+v", parts)
	return MarkdownSegment{}
}

func TestTNT250MarkdownRenderer(t *testing.T) {
	t.Run("renders plain text without formatting", func(t *testing.T) {
		result := tnt250MDParts("Hello world")
		if len(result) != 1 || result[0].Text != "Hello world" {
			t.Fatalf("result = %+v", result)
		}
	})

	t.Run("renders bold text", func(t *testing.T) {
		result := tnt250MDParts("This is **bold** text")
		if len(result) != 3 || result[0].Text != "This is " || !result[1].Bold || result[1].Text != "bold" || result[2].Text != " text" {
			t.Fatalf("result = %+v", result)
		}
	})

	t.Run("renders italic text with asterisks", func(t *testing.T) {
		result := tnt250MDParts("This is *italic* text")
		if len(result) != 3 || result[0].Text != "This is " || !result[1].Italic || result[1].Text != "italic" || result[2].Text != " text" {
			t.Fatalf("result = %+v", result)
		}
	})

	t.Run("renders italic text with underscores", func(t *testing.T) {
		result := tnt250MDParts("This is _italic_ text")
		if len(result) != 3 || result[0].Text != "This is " || !result[1].Italic || result[1].Text != "italic" || result[2].Text != " text" {
			t.Fatalf("result = %+v", result)
		}
	})

	t.Run("renders strikethrough text", func(t *testing.T) {
		result := tnt250MDParts("This is ~~strikethrough~~ text")
		if len(result) != 3 || result[0].Text != "This is " || !result[1].Strikethrough || result[1].Text != "strikethrough" || result[2].Text != " text" {
			t.Fatalf("result = %+v", result)
		}
	})

	t.Run("renders code text", func(t *testing.T) {
		result := tnt250MDParts("This is `code` text")
		if len(result) != 3 || result[0].Text != "This is " || result[1].Color != uiDefaultTheme.Accent || result[1].Text != "code" || result[2].Text != " text" {
			t.Fatalf("result = %+v", result)
		}
	})

	t.Run("handles empty string", func(t *testing.T) {
		if result := tnt250MDParts(""); len(result) != 0 {
			t.Fatalf("result = %+v", result)
		}
	})

	t.Run("handles text without formatting", func(t *testing.T) {
		result := tnt250MDParts("Just plain text")
		if len(result) != 1 || result[0].Text != "Just plain text" {
			t.Fatalf("result = %+v", result)
		}
	})

	t.Run("handles multiple formatting types", func(t *testing.T) {
		result := tnt250MDParts("**Bold** and *italic*")
		if len(result) != 3 || !result[0].Bold || result[0].Text != "Bold" || result[1].Text != " and " || !result[2].Italic || result[2].Text != "italic" {
			t.Fatalf("result = %+v", result)
		}
	})

	t.Run("handles overlapping patterns by prioritizing first match", func(t *testing.T) {
		result := tnt250MDParts("**bold*italic**")
		if len(result) != 1 || !result[0].Bold || result[0].Text != "bold*italic" {
			t.Fatalf("result = %+v", result)
		}
	})

	t.Run("headings render as bold", func(t *testing.T) {
		cases := []struct {
			input string
			want  string
		}{
			{"# Main Title", "Main Title"},
			{"## Section Title", "Section Title"},
			{"### Subsection", "Subsection"},
			{"###### Deep Heading", "Deep Heading"},
			{"# This is a long heading with multiple words", "This is a long heading with multiple words"},
		}
		for _, tc := range cases {
			result := tnt250MDParts(tc.input)
			if len(result) != 1 || !result[0].Bold || result[0].Text != tc.want {
				t.Fatalf("%q -> %+v", tc.input, result)
			}
		}
	})

	t.Run("handles mixed content with headings", func(t *testing.T) {
		result := tnt250MDParts("# Title\nNormal text **bold** text")
		if len(result) != 4 || !result[0].Bold || result[0].Text != "Title" ||
			result[1].Text != "\nNormal text " || !result[2].Bold || result[2].Text != "bold" || result[3].Text != " text" {
			t.Fatalf("result = %+v", result)
		}
	})

	t.Run("renders code blocks", func(t *testing.T) {
		cases := []struct {
			name  string
			input string
		}{
			{"triple backticks", "```\nconst x = 1;\nconsole.log(x);\n```"},
			{"single line", "```console.log('hello')```"},
			{"with language", "```javascript\nconst x = 1;\n```"},
		}
		for _, tc := range cases {
			result := tnt250MDParts(tc.input)
			if len(result) != 1 || result[0].Kind != "codeblock" || result[0].Text == "" {
				t.Fatalf("%s -> %+v", tc.name, result)
			}
		}
	})

	t.Run("handles code blocks mixed with other formatting", func(t *testing.T) {
		result := tnt250MDParts("Here's some code:\n```\nfunction test() {\n  return 42;\n}\n```\nAnd **bold** text")
		if len(result) != 5 || result[0].Text != "Here's some code:\n" || result[1].Kind != "codeblock" ||
			result[2].Text != "\nAnd " || !result[3].Bold || result[3].Text != "bold" || result[4].Text != " text" {
			t.Fatalf("result = %+v", result)
		}
	})

	t.Run("handles empty code blocks", func(t *testing.T) {
		result := tnt250MDParts("``````")
		if len(result) != 1 || result[0].Kind != "codeblock" {
			t.Fatalf("result = %+v", result)
		}
	})
}

func TestTNT250MarkdownLinks(t *testing.T) {
	t.Run("renders the label, opened where the terminal understands OSC 8", func(t *testing.T) {
		parts := tnt250MDParts("read [the docs](https://example.com/docs) first")
		link := tnt250MDFind(t, parts, func(s MarkdownSegment) bool { return s.Underline })
		if !strings.Contains(link.Text, "the docs") {
			t.Fatalf("link text = %q", link.Text)
		}
		if !strings.Contains(link.Text, "\x1b]8;;https://example.com/docs") {
			t.Fatalf("link text missing OSC 8 target: %q", link.Text)
		}
	})

	t.Run("renders the bare label when hyperlinks are turned off", func(t *testing.T) {
		t.Setenv("TNT_HYPERLINKS", "0")
		parts := tnt250MDParts("[the docs](https://example.com/docs)")
		link := tnt250MDFind(t, parts, func(s MarkdownSegment) bool { return s.Underline })
		if link.Text != "the docs" {
			t.Fatalf("link text = %q, want the docs", link.Text)
		}
	})

	t.Run("links a bare URL the way it links written markdown", func(t *testing.T) {
		parts := tnt250MDParts("open http://127.0.0.1:47693/#token=abc to view")
		link := tnt250MDFind(t, parts, func(s MarkdownSegment) bool { return s.Underline })
		if !strings.Contains(link.Text, "\x1b]8;;http://127.0.0.1:47693/#token=abc") {
			t.Fatalf("link text = %q", link.Text)
		}
	})

	t.Run("does not relink the URL inside a written markdown link", func(t *testing.T) {
		parts := tnt250MDParts("[the docs](https://example.com/docs)")
		count := 0
		for _, part := range parts {
			if part.Underline {
				count++
			}
		}
		if count != 1 {
			t.Fatalf("underline segments = %d, want 1", count)
		}
	})

	t.Run("renders non-http links as plain label without an OSC 8 target", func(t *testing.T) {
		for _, target := range []string{
			"command:tnt.openAgent",
			"javascript:alert(1)",
			"file:///etc/passwd",
			"data:text/html,<script>alert(1)</script>",
		} {
			parts := tnt250MDParts("see [the docs](" + target + ") here")
			link := tnt250MDFind(t, parts, func(s MarkdownSegment) bool { return s.Underline })
			if link.Text != "the docs" || strings.Contains(link.Text, "\x1b]8;;") {
				t.Fatalf("target %q -> %q", target, link.Text)
			}
		}
	})
}

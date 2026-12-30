// 流式 Markdown 测试：分块保持文本不变、未闭合围栏归入增长块、流式与单次渲染同帧。
//
// 来源：extensions/cli/src/ui/MarkdownRenderer.streaming.test.tsx
package ui

import (
	"reflect"
	"testing"
)

func TestTNT250StreamingMarkdown(t *testing.T) {
	t.Run("splits paragraphs and fenced code blocks without changing their text", func(t *testing.T) {
		if got := SplitMarkdownBlocks("a\n\nb"); !reflect.DeepEqual(got, []string{"a\n", "b"}) {
			t.Fatalf("split = %#v", got)
		}
		got := SplitMarkdownBlocks("text\n```ts\nconst x = 1;\n```\nmore")
		want := []string{"text", "```ts\nconst x = 1;\n```", "more"}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("split = %#v, want %#v", got, want)
		}
	})

	t.Run("keeps an unclosed fence in the growing block", func(t *testing.T) {
		got := SplitMarkdownBlocks("intro\n```ts\nconst x = 1;")
		want := []string{"intro", "```ts\nconst x = 1;"}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("split = %#v, want %#v", got, want)
		}
	})

	t.Run("renders the same frame as the single-text renderer", func(t *testing.T) {
		samples := []string{
			"Hello world",
			"para1\n\npara2",
			"Here's some code:\n```\nfunction test() {\n  return 42;\n}\n```\nAnd **bold** text",
			"Intro\n\n```ts\nconst x = 1;\n```\n\nOutro with **bold** and `code`.\n\n- one\n- two",
		}
		for _, content := range samples {
			single := RenderMarkdownString(content, nil)
			streamed := RenderStreamingMarkdown(content, nil, "")
			if streamed != single {
				t.Fatalf("streamed mismatch for %q:\nstreamed=%q\nsingle=%q", content, streamed, single)
			}
		}
	})
}

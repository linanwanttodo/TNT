// 流式拆分点测试。
// 来源：extensions/cli/src/ui/utils/streamSplit.test.ts
package utils

import "testing"

func TestFindLastSafeStreamSplitPoint(t *testing.T) {
	t.Run("splits after the last blank line outside a fence", func(t *testing.T) {
		if got := FindLastSafeStreamSplitPoint("a\n\nb"); got != 3 {
			t.Fatalf("got %d, want 3", got)
		}
		if got := FindLastSafeStreamSplitPoint("a\n\nb\n\nc"); got != 6 {
			t.Fatalf("got %d, want 6", got)
		}
	})

	t.Run("keeps an unclosed fence in the live tail", func(t *testing.T) {
		content := "a\n\n```ts\nconst x = 1;"
		if got := FindLastSafeStreamSplitPoint(content); got != 3 {
			t.Fatalf("got %d, want 3", got)
		}
	})

	t.Run("splits after a closed fence", func(t *testing.T) {
		content := "```\ncode\n```\n\ntail"
		if got := FindLastSafeStreamSplitPoint(content); got != len(content)-4 {
			t.Fatalf("got %d, want %d", got, len(content)-4)
		}
	})

	t.Run("returns the whole length when no safe boundary exists", func(t *testing.T) {
		if got := FindLastSafeStreamSplitPoint("a\nb"); got != 3 {
			t.Fatalf("got %d, want 3", got)
		}
		if got := FindLastSafeStreamSplitPoint(""); got != 0 {
			t.Fatalf("got %d, want 0", got)
		}
	})
}

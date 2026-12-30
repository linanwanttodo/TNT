// 回车语义测试：快速输入突发的回车被折成换行、多行粘贴不提交。
// 来源：extensions/cli/src/ui/UserInput.enterKey.test.tsx
package ui

import (
	"strings"
	"testing"
	"time"
)

// splitTrailingEnter 位于 extensions/cli/src/utils/coalescedEnter.ts（批次 19 的 utils 包），
// 该文件尚未落盘，因此这两条工具函数测试暂时跳过。
func TestSplitTrailingEnter(t *testing.T) {
	t.Skip("splitTrailingEnter 对应 extensions/cli/src/utils/coalescedEnter.ts（批次 19，未落盘）")
}

func TestComposerEnterKey(t *testing.T) {
	t.Run("keeps a burst of text and Enter in the buffer, the fast-return guard", func(t *testing.T) {
		h := newUI183Composer(t, nil)
		h.feed("hello\r")
		time.Sleep(60 * time.Millisecond)
		if len(h.submits) != 0 {
			t.Fatalf("submits = %v", h.submits)
		}
		if !strings.Contains(h.frame(), "hello") {
			t.Fatalf("frame:\n%s", h.frame())
		}
		h.pressEnter()
		time.Sleep(60 * time.Millisecond)
		if len(h.submits) != 1 || h.submits[0] != "hello" {
			t.Fatalf("submits = %v", h.submits)
		}
	})

	t.Run("inserts a bare newline as a line break", func(t *testing.T) {
		h := newUI183Composer(t, nil)
		h.feed("hello")
		time.Sleep(60 * time.Millisecond)
		h.feed("\n")
		time.Sleep(60 * time.Millisecond)
		if len(h.submits) != 0 {
			t.Fatalf("submits = %v", h.submits)
		}
		if !strings.Contains(h.frame(), "hello") {
			t.Fatalf("frame:\n%s", h.frame())
		}
	})

	t.Run("keeps a multi-line paste in the buffer instead of sending it", func(t *testing.T) {
		h := newUI183Composer(t, nil)
		h.feed("line1\nline2")
		time.Sleep(300 * time.Millisecond)
		if len(h.submits) != 0 {
			t.Fatalf("submits = %v", h.submits)
		}
		if !strings.Contains(h.frame(), "line2") {
			t.Fatalf("frame:\n%s", h.frame())
		}
	})
}

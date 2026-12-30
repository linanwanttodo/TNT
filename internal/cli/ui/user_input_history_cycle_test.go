// 输入历史循环测试：从最新条目按 ↓ 回到空 composer，即便召回的行以 / 开头。
// 来源：extensions/cli/src/ui/UserInput.historyCycle.test.tsx
package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInputHistoryCycle(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TNT_INPUT_HISTORY_DIR", dir)
	historyFile := filepath.Join(dir, "input_history.json")
	if err := os.WriteFile(historyFile, []byte(`[{"text":"/help me","timestamp":2},{"text":"hello there","timestamp":1}]`), 0o644); err != nil {
		t.Fatal(err)
	}

	h := newUI183Composer(t, func(opts *UserInputOptions) {
		opts.AssistantLoaded = true
	})
	h.feed("\x1b[A")
	if !strings.Contains(h.frame(), "/help me") {
		t.Fatalf("after up:\n%s", h.frame())
	}

	h.feed("\x1b[B")
	frame := h.frame()
	if strings.Contains(frame, "/help me") {
		t.Fatalf("recalled line still visible:\n%s", frame)
	}
	if !strings.Contains(frame, "Ask anything") {
		t.Fatalf("expected empty placeholder:\n%s", frame)
	}
}

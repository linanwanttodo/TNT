package selection_test

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/tools/selection"
)

func userItem(text string) core.ChatHistoryItem {
	return core.ChatHistoryItem{Message: core.ChatMessage{Role: "user", Content: text}}
}

func TestIsLargeTaskHistory(t *testing.T) {
	if selection.IsLargeTaskHistory([]core.ChatHistoryItem{userItem("fix the typo in README")}) {
		t.Fatal("a short focused request is a small task")
	}
	if !selection.IsLargeTaskHistory([]core.ChatHistoryItem{userItem("重构整个 tools 包的注册逻辑")}) {
		t.Fatal("a refactor request is a large task")
	}
	if !selection.IsLargeTaskHistory([]core.ChatHistoryItem{userItem(strings.Repeat("a", 400))}) {
		t.Fatal("a long request is a large task")
	}
	followUp := []core.ChatHistoryItem{userItem("migrate the session store to sqlite"), userItem("继续")}
	if !selection.IsLargeTaskHistory(followUp) {
		t.Fatal("a follow-up keeps the large task tier")
	}
}

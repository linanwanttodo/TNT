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
	reminder := "<system-reminder>\nHere is useful information about the environment you are running in:\n" +
		strings.Repeat("context ", 60) + "\n</system-reminder>\n\nfix the typo in README"
	if selection.IsLargeTaskHistory([]core.ChatHistoryItem{userItem(reminder)}) {
		t.Fatal("harness reminder context must not make a short request large")
	}
	if selection.IsLargeTaskHistory([]core.ChatHistoryItem{userItem(strings.Repeat("<system-reminder>context</system-reminder>", 20))}) {
		t.Fatal("reminder-only messages are not a large task")
	}
	if !selection.IsLargeTaskHistory([]core.ChatHistoryItem{userItem("<system-reminder>" + strings.Repeat("context ", 60) + "</system-reminder>\n\nrefactor the module")}) {
		t.Fatal("large-task keywords in the user's own text still upgrade")
	}
}

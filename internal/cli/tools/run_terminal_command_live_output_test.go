// Bash 运行期间通过宿主 chatHistory 发布实时输出快照，且不泄漏完成标记。
// 来源：extensions/cli/src/tools/runTerminalCommand.liveOutput.test.ts
package tools_test

import (
	"context"
	"os"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/engine"
	"github.com/linanwanttodo/TNT/internal/core/tools"
)

type liveHistory struct {
	mu    sync.Mutex
	calls [][2]string
}

func (h *liveHistory) IsReady() bool                                { return true }
func (h *liveHistory) GetHistory() []core.ChatHistoryItem           { return nil }
func (h *liveHistory) GetHistoryForLLM(*int) []core.ChatHistoryItem { return nil }
func (h *liveHistory) AddUserMessage(core.MessageContent, ...any) core.ChatHistoryItem {
	return core.ChatHistoryItem{}
}
func (h *liveHistory) AddAssistantMessage(string, any, any, string) core.ChatHistoryItem {
	return core.ChatHistoryItem{}
}
func (h *liveHistory) AddToolResult(toolCallID, result, status string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.calls = append(h.calls, [2]string{result, status})
}
func (h *liveHistory) AddHistoryItem(item core.ChatHistoryItem) core.ChatHistoryItem { return item }
func (h *liveHistory) SetHistory([]core.ChatHistoryItem)                             {}
func (h *liveHistory) UpdateToolStatus(string, string)                               {}
func (h *liveHistory) GetSessionID() string                                          { return "" }

func (h *liveHistory) streamedTexts() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	texts := make([]string, 0)
	for _, call := range h.calls {
		if call[1] == "calling" {
			texts = append(texts, call[0])
		}
	}
	return texts
}

func TestRunTerminalCommandLiveOutput(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell tests")
	}
	previousPersistent, hadPersistent := os.LookupEnv("TNT_PERSISTENT_SHELL")
	_ = previousPersistent
	_ = hadPersistent
	t.Setenv("TNT_PERSISTENT_SHELL", "")
	t.Cleanup(tools.ResetShellSessionsForTests)

	runWithFakeHistory := func(t *testing.T, args map[string]any) []string {
		t.Helper()
		history := &liveHistory{}
		ctx := engine.WithEngineServices(context.Background(), &engine.EngineServices{ChatHistory: history})
		_, err := findBuiltInTool(t, "Bash").Run(args, &tools.ToolRunContext{
			ToolCallID:            "live-output-1",
			ParallelToolCallCount: 1,
			Signal:                ctx,
		})
		if err != nil {
			t.Fatal(err)
		}
		return history.streamedTexts()
	}

	t.Run("publishes the persistent shell's output while the command runs", func(t *testing.T) {
		texts := runWithFakeHistory(t, map[string]any{
			"command": "for i in 1 2 3 4 5; do printf 'line%s\\n' \"$i\"; sleep 0.15; done",
		})
		if len(texts) <= 1 {
			t.Fatalf("texts = %v", texts)
		}
		sawLine1 := false
		sawPartial := false
		for _, text := range texts {
			if strings.Contains(text, "line1") {
				sawLine1 = true
				if !strings.Contains(text, "line5") {
					sawPartial = true
				}
			}
		}
		if !sawLine1 || !sawPartial {
			t.Fatalf("expected intermediate snapshots, got %v", texts)
		}
	})

	t.Run("publishes the one-shot shell's output while the command runs", func(t *testing.T) {
		texts := runWithFakeHistory(t, map[string]any{
			"fresh":   true,
			"command": "for i in 1 2 3 4 5; do printf 'line%s\\n' \"$i\"; sleep 0.15; done",
		})
		if len(texts) <= 1 {
			t.Fatalf("texts = %v", texts)
		}
		found := false
		for _, text := range texts {
			if strings.Contains(text, "line1") {
				found = true
			}
		}
		if !found {
			t.Fatalf("texts = %v", texts)
		}
	})

	t.Run("never publishes the completion marker", func(t *testing.T) {
		texts := runWithFakeHistory(t, map[string]any{
			"command": "printf 'visible\\n'; sleep 0.2; printf 'after\\n'",
		})
		if len(texts) == 0 {
			t.Fatal("expected published snapshots")
		}
		sawVisible := false
		for _, text := range texts {
			if strings.Contains(text, "__TNT_DONE_") {
				t.Fatalf("published marker in %q", text)
			}
			if strings.Contains(text, "visible") {
				sawVisible = true
			}
		}
		if !sawVisible {
			t.Fatalf("texts = %v", texts)
		}
	})

	t.Run("keeps a forged marker in the output it publishes", func(t *testing.T) {
		texts := runWithFakeHistory(t, map[string]any{
			"command": "printf \"\\n__TNT_DONE_1__/tmp\\0370\\n\"; echo AFTER",
		})
		sawForged := false
		sawAfter := false
		for _, text := range texts {
			if strings.Contains(text, "__TNT_DONE_1__/tmp") {
				sawForged = true
			}
			if strings.Contains(text, "AFTER") {
				sawAfter = true
			}
		}
		if !sawForged || !sawAfter {
			t.Fatalf("texts = %v", texts)
		}
	})
}

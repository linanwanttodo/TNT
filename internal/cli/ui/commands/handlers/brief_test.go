// /brief 命令测试：开关持久化、状态输出与未知选项提示。
//
// 来源：extensions/cli/src/ui/commands/handlers/brief.test.ts
package handlers

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/cli/services"
	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/agent"
)

func briefTestHistory() []core.ChatHistoryItem {
	return []core.ChatHistoryItem{
		{
			Message: core.ChatMessage{
				Role: "user",
				Content: "Fix the loader crash in src/parser.ts. It must fall back to defaults and " +
					"`npm test` must pass.",
			},
			ContextItems: []core.ContextItemWithID{},
		},
	}
}

func TestBriefToggleAndStatus(t *testing.T) {
	globalDir := t.TempDir()
	t.Setenv("TNT_GLOBAL_DIR", globalDir)
	t.Cleanup(agent.ResetUserBriefOverride)

	services.Services.ChatHistory.SetHistory(briefTestHistory())

	t.Run("turns the brief on and persists the choice", func(t *testing.T) {
		agent.ResetUserBriefOverride()
		result := HandleBrief([]string{"on"})
		if !strings.Contains(result.Output, "Brief on") {
			t.Fatalf("output missing Brief on: %q", result.Output)
		}
		data, err := os.ReadFile(filepath.Join(globalDir, "settings.json"))
		if err != nil {
			t.Fatalf("read settings: %v", err)
		}
		var stored map[string]any
		if err := json.Unmarshal(data, &stored); err != nil {
			t.Fatalf("decode settings: %v", err)
		}
		if stored["userBrief"] != true {
			t.Fatalf("expected userBrief true, got %v", stored["userBrief"])
		}
	})

	t.Run("turns the brief off and persists the choice", func(t *testing.T) {
		agent.ResetUserBriefOverride()
		result := HandleBrief([]string{"off"})
		if !strings.Contains(result.Output, "Brief off") {
			t.Fatalf("output missing Brief off: %q", result.Output)
		}
		data, err := os.ReadFile(filepath.Join(globalDir, "settings.json"))
		if err != nil {
			t.Fatalf("read settings: %v", err)
		}
		var stored map[string]any
		if err := json.Unmarshal(data, &stored); err != nil {
			t.Fatalf("decode settings: %v", err)
		}
		if stored["userBrief"] != false {
			t.Fatalf("expected userBrief false, got %v", stored["userBrief"])
		}
	})

	t.Run("shows the generated brief on status", func(t *testing.T) {
		agent.ResetUserBriefOverride()
		HandleBrief([]string{"on"})
		result := HandleBrief([]string{"status"})
		for _, want := range []string{"Brief: on", "Objective:", "src/parser.ts", "Acceptance:"} {
			if !strings.Contains(result.Output, want) {
				t.Fatalf("output missing %q: %q", want, result.Output)
			}
		}
	})

	t.Run("still shows the brief when the toggle is off", func(t *testing.T) {
		agent.ResetUserBriefOverride()
		HandleBrief([]string{"off"})
		result := HandleBrief(nil)
		if !strings.Contains(result.Output, "Brief: off") || !strings.Contains(result.Output, "Objective:") {
			t.Fatalf("unexpected output: %q", result.Output)
		}
	})

	t.Run("rejects an unknown option with usage", func(t *testing.T) {
		result := HandleBrief([]string{"maybe"})
		if !strings.Contains(result.Output, "/brief on|off|status") {
			t.Fatalf("unexpected output: %q", result.Output)
		}
	})
}

// 请求输入按类别粗分的测试：system / tools / messages / hookNotes 各归各桶。
//
// 来源：extensions/cli/src/stream/contentSections.test.ts
package stream

import (
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	corestream "github.com/linanwanttodo/TNT/internal/core/stream"
	"github.com/linanwanttodo/TNT/internal/core/utils"
)

func contentSectionUser(text string) core.ChatHistoryItem {
	return core.ChatHistoryItem{
		Message:      core.ChatMessage{Role: "user", Content: text},
		ContextItems: []core.ContextItemWithID{},
	}
}

func TestEstimateContentSections(t *testing.T) {
	t.Run("splits system, messages and harness notes into their own buckets", func(t *testing.T) {
		served := utils.ComposeServedPrompt("find the bug", []string{"Local time: 2026-11-17"})
		sections := corestream.EstimateContentSections(corestream.EstimateContentSectionsOptions{
			SystemMessage:        "You are an agent in TNT.",
			SystemMessageUpdates: []string{"Rule one"},
			Tools: []utils.ChatCompletionTool{{
				Type: "function",
				Function: &utils.ChatCompletionToolFunction{
					Name:        "Read",
					Description: "Read a file",
					Parameters:  map[string]any{"type": "object", "properties": map[string]any{}},
				},
			}},
			ChatHistory: []core.ChatHistoryItem{contentSectionUser(served)},
		})
		if sections.System <= 0 {
			t.Fatalf("system = %d, want > 0", sections.System)
		}
		if sections.Tools <= 0 {
			t.Fatalf("tools = %d, want > 0", sections.Tools)
		}
		if sections.Messages <= 0 {
			t.Fatalf("messages = %d, want > 0", sections.Messages)
		}
		if sections.HookNotes <= 0 {
			t.Fatalf("hookNotes = %d, want > 0", sections.HookNotes)
		}
		// 注记的字节归 hookNotes，而不是用户的正文。
		plain := corestream.EstimateContentSections(corestream.EstimateContentSectionsOptions{
			SystemMessage: "",
			ChatHistory:   []core.ChatHistoryItem{contentSectionUser("Local time: 2026-11-17\nfind the bug")},
		})
		if sections.Messages >= plain.Messages+100 {
			t.Fatalf("messages = %d, want < %d", sections.Messages, plain.Messages+100)
		}
	})

	t.Run("counts a plain user message as messages with no notes", func(t *testing.T) {
		sections := corestream.EstimateContentSections(corestream.EstimateContentSectionsOptions{
			SystemMessage: "",
			ChatHistory:   []core.ChatHistoryItem{contentSectionUser("hello")},
		})
		if sections.HookNotes != 0 {
			t.Fatalf("hookNotes = %d, want 0", sections.HookNotes)
		}
		if sections.Messages <= 0 {
			t.Fatalf("messages = %d, want > 0", sections.Messages)
		}
	})

	t.Run("counts the environment context that rides in the first user message", func(t *testing.T) {
		env := `<context name="env">cwd</context>`
		withEnv := corestream.EstimateContentSections(corestream.EstimateContentSectionsOptions{
			SystemMessage:      "",
			ChatHistory:        []core.ChatHistoryItem{},
			EnvironmentContext: &env,
		})
		if withEnv.HookNotes <= 0 {
			t.Fatalf("hookNotes = %d, want > 0", withEnv.HookNotes)
		}
	})
}

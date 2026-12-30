// 对话压缩测试：带上上下文条目、写入摘要、text-only 提纲提示与 <summary> 提取。
// 来源：core/util/conversationCompaction.vitest.ts
package util

import (
	"context"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
)

type fakeCompactionModel struct {
	captured [][]core.ChatMessage
	content  string
}

func (f *fakeCompactionModel) Chat(_ context.Context, messages []core.ChatMessage, _ *core.LLMFullCompletionOptions) (core.ChatMessage, error) {
	f.captured = append(f.captured, messages)
	return core.ChatMessage{Role: "assistant", Content: f.content}, nil
}

type fakeHistoryStore struct {
	history []core.ChatHistoryItem
	saved   []*core.Session
}

func (f *fakeHistoryStore) Load(sessionID string) (*core.Session, error) {
	return &core.Session{
		SessionID:          "session-1",
		Title:              "t",
		WorkspaceDirectory: "",
		History:            append([]core.ChatHistoryItem(nil), f.history...),
	}, nil
}

func (f *fakeHistoryStore) Save(session *core.Session) error {
	f.saved = append(f.saved, session)
	return nil
}

func TestCompactConversation(t *testing.T) {
	ctx := context.Background()

	t.Run("includes attached context items in the summarization request", func(t *testing.T) {
		model := &fakeCompactionModel{content: "summary"}
		store := &fakeHistoryStore{history: []core.ChatHistoryItem{
			{
				Message: core.ChatMessage{Role: "user", Content: "Explain this file"},
				ContextItems: []core.ContextItemWithID{{
					ContextItem: core.ContextItem{
						Name:        "index.ts",
						Description: "file",
						Content:     "export const answer = 42;",
						URI:         &core.ContextItemUri{Type: "file", Value: "/repo/index.ts"},
					},
					ID: core.ContextItemID{ProviderTitle: "file", ItemID: "index.ts"},
				}},
			},
			{
				Message:      core.ChatMessage{Role: "assistant", Content: "It exports the answer."},
				ContextItems: []core.ContextItemWithID{},
			},
		}}

		if err := CompactConversation(ctx, CompactionParams{
			SessionID: "session-1", Index: 1, HistoryManager: store, CurrentModel: model,
		}); err != nil {
			t.Fatal(err)
		}

		sent := model.captured[0]
		if sent[0].Role != "user" {
			t.Errorf("first sent role = %q, want user", sent[0].Role)
		}
		content, _ := sent[0].Content.(string)
		if !strings.Contains(content, "export const answer = 42;") {
			t.Errorf("content missing context item: %q", content)
		}
		if !strings.Contains(content, "Explain this file") {
			t.Errorf("content missing user message: %q", content)
		}
	})

	t.Run("stores the summary on the target message", func(t *testing.T) {
		model := &fakeCompactionModel{content: "compacted recap"}
		store := &fakeHistoryStore{history: []core.ChatHistoryItem{
			{Message: core.ChatMessage{Role: "user", Content: "first"}},
			{Message: core.ChatMessage{Role: "assistant", Content: "second"}},
		}}
		if err := CompactConversation(ctx, CompactionParams{
			SessionID: "session-1", Index: 1, HistoryManager: store, CurrentModel: model,
		}); err != nil {
			t.Fatal(err)
		}
		if len(store.saved) != 1 {
			t.Fatalf("saved %d sessions, want 1", len(store.saved))
		}
		saved := store.saved[0]
		if saved.History[1].ConversationSummary != "compacted recap" {
			t.Errorf("target summary = %q, want compacted recap", saved.History[1].ConversationSummary)
		}
		if saved.History[0].ConversationSummary != "" {
			t.Errorf("first summary = %q, want empty", saved.History[0].ConversationSummary)
		}
	})

	t.Run("asks for a text-only structured handoff brief", func(t *testing.T) {
		model := &fakeCompactionModel{content: "summary"}
		store := &fakeHistoryStore{history: []core.ChatHistoryItem{
			{Message: core.ChatMessage{Role: "user", Content: "first"}},
			{Message: core.ChatMessage{Role: "assistant", Content: "second"}},
		}}
		if err := CompactConversation(ctx, CompactionParams{
			SessionID: "session-1", Index: 1, HistoryManager: store, CurrentModel: model,
		}); err != nil {
			t.Fatal(err)
		}
		sent := model.captured[0]
		prompt, _ := sent[len(sent)-1].Content.(string)
		for _, want := range []string{
			"Respond with TEXT ONLY",
			"1. Goal:",
			"3. Done:",
			"5. Pending:",
			"10. Resume point:",
			"Preserve exact identifiers verbatim",
			"Distinguish what was verified",
		} {
			if !strings.Contains(prompt, want) {
				t.Errorf("prompt missing %q", want)
			}
		}
	})

	t.Run("keeps only the summary block when the model returns analysis", func(t *testing.T) {
		model := &fakeCompactionModel{content: "<analysis>draft notes</analysis>\n<summary>final recap</summary>"}
		store := &fakeHistoryStore{history: []core.ChatHistoryItem{
			{Message: core.ChatMessage{Role: "user", Content: "first"}},
			{Message: core.ChatMessage{Role: "assistant", Content: "second"}},
		}}
		if err := CompactConversation(ctx, CompactionParams{
			SessionID: "session-1", Index: 1, HistoryManager: store, CurrentModel: model,
		}); err != nil {
			t.Fatal(err)
		}
		if got := store.saved[0].History[1].ConversationSummary; got != "final recap" {
			t.Errorf("summary = %q, want final recap", got)
		}
	})
}

// 压缩落盘重写测试：多次压缩后 transcript 大小有界、旧内容进归档（最多 2 份）、可重新加载续跑。
package session

import (
	"compress/gzip"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
)

func TestCompactionRewritesTranscriptAndKeepsArchiveBounded(t *testing.T) {
	tempRoot := t.TempDir()
	t.Setenv("TNT_GLOBAL_DIR", filepath.Join(tempRoot, "tnt"))
	workspace := filepath.Join(tempRoot, "workspace")
	if err := os.MkdirAll(workspace, 0o755); err != nil {
		t.Fatal(err)
	}
	store := NewSessionStore()
	defer store.ReleaseAll()
	sessionID := "compact-rewrite"
	session := core.Session{
		SessionID:          sessionID,
		Title:              "Compact",
		WorkspaceDirectory: workspace,
		History: []core.ChatHistoryItem{
			{Message: core.ChatMessage{Role: "user", Content: "seed question"}},
			{Message: core.ChatMessage{Role: "assistant", Content: "seed answer"}},
		},
	}
	if err := store.EnsureSession(session, EnsureSessionOptions{Source: SourceCLI, PersistEmpty: true}); err != nil {
		t.Fatalf("ensure: %v", err)
	}
	transcriptPath := GetTranscriptPath(sessionID)
	bigPayload := strings.Repeat("tool output line\n", 2000)
	totalOldBytes := 0
	for round := 1; round <= 4; round++ {
		session.History = append(session.History,
			core.ChatHistoryItem{Message: core.ChatMessage{Role: "user", Content: fmt.Sprintf("old-question-%d\n%s", round, bigPayload)}},
			core.ChatHistoryItem{Message: core.ChatMessage{Role: "assistant", Content: fmt.Sprintf("old-answer-%d", round)}},
		)
		totalOldBytes += len(bigPayload)
		if err := store.Sync(session); err != nil {
			t.Fatalf("round %d sync: %v", round, err)
		}
		summary := fmt.Sprintf("summary-%d", round)
		session.History = []core.ChatHistoryItem{
			{
				Message:              core.ChatMessage{Role: "assistant", Content: summary},
				ConversationSummary:  summary,
				CompactionCheckpoint: &core.CompactionCheckpoint{Kind: "compact-checkpoint", CompactionID: fmt.Sprintf("compact-%d", round)},
			},
			{Message: core.ChatMessage{Role: "user", Content: fmt.Sprintf("kept-question-%d", round)}},
			{Message: core.ChatMessage{Role: "assistant", Content: fmt.Sprintf("kept-answer-%d", round)}},
		}
		if err := store.Sync(session); err != nil {
			t.Fatalf("round %d compaction sync: %v", round, err)
		}
		info, err := os.Stat(transcriptPath)
		if err != nil {
			t.Fatalf("round %d stat: %v", round, err)
		}
		if info.Size() > 16*1024 {
			t.Fatalf("round %d transcript size = %d, want bounded under 16KiB", round, info.Size())
		}
	}
	entries, err := os.ReadDir(GetSessionRoot(sessionID))
	if err != nil {
		t.Fatal(err)
	}
	archives := []string{}
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".archive.jsonl.gz") {
			archives = append(archives, entry.Name())
		}
	}
	if len(archives) != 2 {
		t.Fatalf("archives = %v, want at most 2 kept", archives)
	}
	raw, err := os.ReadFile(filepath.Join(GetSessionRoot(sessionID), archives[len(archives)-1]))
	if err != nil {
		t.Fatal(err)
	}
	reader, err := gzip.NewReader(strings.NewReader(string(raw)))
	if err != nil {
		t.Fatalf("gzip open: %v", err)
	}
	archived, err := io.ReadAll(reader)
	_ = reader.Close()
	if err != nil {
		t.Fatalf("gzip read: %v", err)
	}
	if !strings.Contains(string(archived), "old-question-") {
		t.Fatalf("latest archive should hold pre-rewrite history")
	}

	reloaded := NewSessionStore().Load(sessionID)
	if reloaded == nil {
		t.Fatalf("reload failed")
	}
	history := reloaded.Session.History
	if len(history) != 3 {
		t.Fatalf("reloaded history len = %d, want 3: %+v", len(history), history)
	}
	if history[0].ConversationSummary != "summary-4" || history[1].Message.Content != "kept-question-4" {
		t.Fatalf("reloaded history = %+v", history)
	}
	for _, item := range history {
		if text, ok := item.Message.Content.(string); ok && strings.Contains(text, "old-question-") {
			t.Fatalf("old history should not reload by default")
		}
	}
	// 续跑：重新加载后追加新消息仍能正常落盘。
	fresh := NewSessionStore()
	fresh.Load(sessionID)
	reloaded.Session.History = append(reloaded.Session.History, core.ChatHistoryItem{Message: core.ChatMessage{Role: "user", Content: "resume-question"}})
	if err := fresh.Sync(reloaded.Session); err != nil {
		t.Fatalf("resume sync: %v", err)
	}
	again := NewSessionStore().Load(sessionID)
	if again == nil || len(again.Session.History) != 4 || again.Session.History[3].Message.Content != "resume-question" {
		t.Fatalf("resume reload = %+v", again)
	}
}

// 文件检查点测试：回合首字节、回滚恢复、删除新建文件、失败保留与重试、落盘位置。
//
// 来源：extensions/cli/src/session/checkpoints.test.ts
package session

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	coresession "github.com/linanwanttodo/TNT/internal/core/session"
)

func cpUser(text string) core.ChatHistoryItem {
	return core.ChatHistoryItem{Message: core.ChatMessage{Role: "user", Content: text}, ContextItems: []core.ContextItemWithID{}}
}

func TestFileCheckpoints(t *testing.T) {
	sessionID := "checkpoint-session"
	ctx := context.Background()

	setup := func(t *testing.T) (string, string) {
		t.Helper()
		t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
		t.Setenv("TNT_TEST_SESSION_ID", sessionID)
		coresession.ClearSession()
		coresession.UpdateSessionHistory([]core.ChatHistoryItem{cpUser("one")})
		dir := os.Getenv("TNT_GLOBAL_DIR")
		file := filepath.Join(dir, "work.txt")
		if err := os.WriteFile(file, []byte("original"), 0o644); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			coresession.ClearSession()
		})
		return dir, file
	}

	t.Run("keeps the first bytes of a turn and restores them on rewind", func(t *testing.T) {
		_, file := setup(t)
		coresession.SnapshotBeforeWrite(ctx, file)
		_ = os.WriteFile(file, []byte("first edit"), 0o644)
		coresession.SnapshotBeforeWrite(ctx, file)
		_ = os.WriteFile(file, []byte("second edit"), 0o644)

		coresession.UpdateSessionHistory([]core.ChatHistoryItem{cpUser("one"), cpUser("two")})
		coresession.SnapshotBeforeWrite(ctx, file)
		_ = os.WriteFile(file, []byte("third edit"), 0o644)

		history := []core.ChatHistoryItem{cpUser("one"), cpUser("two")}
		restored := coresession.RestoreFilesAfterMessage(ctx, sessionID, 0, history)
		if len(restored.Restored) != 1 || restored.Restored[0] != file {
			t.Fatalf("restored = %v", restored.Restored)
		}
		data, _ := os.ReadFile(file)
		if string(data) != "original" {
			t.Fatalf("content = %q", string(data))
		}
	})

	t.Run("deletes a file that the turn created", func(t *testing.T) {
		dir, _ := setup(t)
		created := filepath.Join(dir, "created.txt")
		coresession.SnapshotBeforeWrite(ctx, created)
		_ = os.WriteFile(created, []byte("new file"), 0o644)

		result := coresession.RestoreFilesAfterMessage(ctx, sessionID, 0, []core.ChatHistoryItem{cpUser("one")})
		if len(result.Deleted) != 1 || result.Deleted[0] != created {
			t.Fatalf("deleted = %v", result.Deleted)
		}
		if _, err := os.Stat(created); !os.IsNotExist(err) {
			t.Fatal("created file should be deleted")
		}
	})

	t.Run("keeps a checkpoint whose restore failed so a later rewind can retry", func(t *testing.T) {
		_, file := setup(t)
		coresession.SnapshotBeforeWrite(ctx, file)
		_ = os.Remove(file)
		_ = os.MkdirAll(file, 0o755)
		_ = os.WriteFile(filepath.Join(file, "blocker"), []byte("x"), 0o644)

		history := []core.ChatHistoryItem{cpUser("one")}
		failed := coresession.RestoreFilesAfterMessage(ctx, sessionID, 0, history)
		if len(failed.Restored) != 0 {
			t.Fatalf("restored = %v", failed.Restored)
		}

		_ = os.RemoveAll(file)
		retried := coresession.RestoreFilesAfterMessage(ctx, sessionID, 0, history)
		if len(retried.Restored) != 1 || retried.Restored[0] != file {
			t.Fatalf("retried restored = %v", retried.Restored)
		}
		data, _ := os.ReadFile(file)
		if string(data) != "original" {
			t.Fatalf("content = %q", string(data))
		}
	})

	t.Run("writes the checkpoint file under the session root", func(t *testing.T) {
		_, file := setup(t)
		coresession.SnapshotBeforeWrite(ctx, file)
		path := filepath.Join(coresession.GetSessionRoot(sessionID), "checkpoints.json")
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("checkpoint file missing: %v", err)
		}
		coresession.ClearCheckpoints(sessionID)
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatal("checkpoint file should be removed")
		}
	})
}

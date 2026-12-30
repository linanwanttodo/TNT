// /checkpoint 命令测试：列出、空列表、按 id/轮次恢复、缺失参数、未知快照与未知子命令。
//
// 来源：extensions/cli/src/ui/commands/handlers/checkpoint.test.ts
package handlers

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/session"
)

func checkpointTestGit(t *testing.T, repo string, args ...string) string {
	t.Helper()
	command := exec.Command("git", append([]string{"-C", repo}, args...)...)
	command.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=test", "GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=test", "GIT_COMMITTER_EMAIL=test@example.com")
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v failed: %v: %s", args, err, string(output))
	}
	return strings.TrimSpace(string(output))
}

func setupCheckpointRepo201(t *testing.T) string {
	t.Helper()
	tempRoot := t.TempDir()
	t.Setenv("TNT_GLOBAL_DIR", filepath.Join(tempRoot, "tnt"))
	repo := filepath.Join(tempRoot, "repo")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	checkpointTestGit(t, repo, "init", "-q")
	if err := os.WriteFile(filepath.Join(repo, "a.txt"), []byte("v1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	checkpointTestGit(t, repo, "add", "a.txt")
	checkpointTestGit(t, repo, "commit", "-qm", "init")
	session.GetSessionManager().SetSession(core.Session{
		SessionID:          "session-1",
		WorkspaceDirectory: repo,
		History:            []core.ChatHistoryItem{},
	})
	return repo
}

func TestHandleCheckpoint(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not available")
	}

	t.Run("lists checkpoints with no arguments", func(t *testing.T) {
		repo := setupCheckpointRepo201(t)
		if _, err := session.CreateWorkspaceCheckpoint(session.CreateWorkspaceCheckpointOptions{
			SessionID: "session-1", WorkspaceDir: repo, TurnIndex: 1, Label: "before turn 1",
		}); err != nil {
			t.Fatalf("create checkpoint: %v", err)
		}
		_ = os.WriteFile(filepath.Join(repo, "a.txt"), []byte("v2\n"), 0o644)
		if _, err := session.CreateWorkspaceCheckpoint(session.CreateWorkspaceCheckpointOptions{
			SessionID: "session-1", WorkspaceDir: repo, TurnIndex: 2, Label: "before turn 2",
		}); err != nil {
			t.Fatalf("create checkpoint 2: %v", err)
		}
		result := HandleCheckpoint(nil)
		for _, want := range []string{"cp-1", "cp-2", "turn 1"} {
			if !strings.Contains(result.Output, want) {
				t.Fatalf("output missing %q: %q", want, result.Output)
			}
		}
	})

	t.Run("says so when a session has no checkpoints", func(t *testing.T) {
		setupCheckpointRepo201(t)
		result := HandleCheckpoint([]string{"list"})
		if !strings.Contains(result.Output, "No checkpoints") {
			t.Fatalf("unexpected output: %q", result.Output)
		}
	})

	t.Run("restores by id or turn and reports the counts", func(t *testing.T) {
		repo := setupCheckpointRepo201(t)
		if _, err := session.CreateWorkspaceCheckpoint(session.CreateWorkspaceCheckpointOptions{
			SessionID: "session-1", WorkspaceDir: repo, TurnIndex: 1,
		}); err != nil {
			t.Fatalf("create checkpoint: %v", err)
		}
		_ = os.WriteFile(filepath.Join(repo, "a.txt"), []byte("changed\n"), 0o644)
		result := HandleCheckpoint([]string{"restore", "1"})
		if !strings.Contains(result.Output, "cp-1") {
			t.Fatalf("output missing cp-1: %q", result.Output)
		}
		if !strings.Contains(result.Output, "1 files written") {
			t.Fatalf("output missing counts: %q", result.Output)
		}
	})

	t.Run("reports a missing restore argument", func(t *testing.T) {
		setupCheckpointRepo201(t)
		result := HandleCheckpoint([]string{"restore"})
		if !strings.Contains(result.Output, "/checkpoint restore") {
			t.Fatalf("unexpected output: %q", result.Output)
		}
	})

	t.Run("reports an unknown checkpoint", func(t *testing.T) {
		setupCheckpointRepo201(t)
		result := HandleCheckpoint([]string{"restore", "99"})
		if !strings.Contains(result.Output, "No checkpoint matches 99") {
			t.Fatalf("unexpected output: %q", result.Output)
		}
	})

	t.Run("rejects an unknown subcommand", func(t *testing.T) {
		setupCheckpointRepo201(t)
		result := HandleCheckpoint([]string{"frobnicate"})
		if !strings.Contains(result.Output, "frobnicate") {
			t.Fatalf("unexpected output: %q", result.Output)
		}
	})
}

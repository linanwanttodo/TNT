// 来源：core/session/workspaceCheckpoints.vitest.ts
package session

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const checkpointTestSessionID = "checkpoint-session"

func runTestGit(t *testing.T, repo string, args ...string) string {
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

func initCheckpointRepo(t *testing.T, tempRoot string) string {
	t.Helper()
	dir := filepath.Join(tempRoot, "repo")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	runTestGit(t, dir, "init", "-q")
	if err := os.WriteFile(filepath.Join(dir, "tracked.txt"), []byte("v1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".gitignore"), []byte("ignored.txt\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runTestGit(t, dir, "add", "tracked.txt", ".gitignore")
	runTestGit(t, dir, "commit", "-qm", "init")
	return dir
}

// normalizeCheckpointText 统一换行：Windows 上 git checkout 可能按 core.autocrlf 写出 CRLF。
func normalizeCheckpointText(text string) string {
	return strings.ReplaceAll(text, "\r\n", "\n")
}

func TestWorkspaceCheckpoints(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not available")
	}
	setup := func(t *testing.T) (string, string) {
		t.Helper()
		tempRoot := t.TempDir()
		t.Setenv("TNT_GLOBAL_DIR", filepath.Join(tempRoot, "tnt"))
		repo := initCheckpointRepo(t, tempRoot)
		return tempRoot, repo
	}

	t.Run("captures modified and untracked files and restores them", func(t *testing.T) {
		_, repo := setup(t)
		_ = os.WriteFile(filepath.Join(repo, "tracked.txt"), []byte("modified before checkpoint\n"), 0o644)
		_ = os.WriteFile(filepath.Join(repo, "untracked.txt"), []byte("untracked at checkpoint\n"), 0o644)
		checkpoint, err := CreateWorkspaceCheckpoint(CreateWorkspaceCheckpointOptions{SessionID: checkpointTestSessionID, WorkspaceDir: repo, TurnIndex: 1})
		if err != nil || checkpoint == nil {
			t.Fatalf("checkpoint = %v, err = %v", checkpoint, err)
		}
		if checkpoint.ID != "cp-1" {
			t.Errorf("id = %s, want cp-1", checkpoint.ID)
		}
		if len(checkpoint.Tree) != 40 || strings.Trim(checkpoint.Tree, "0123456789abcdef") != "" {
			t.Errorf("tree = %s, want 40 hex chars", checkpoint.Tree)
		}
		_ = os.WriteFile(filepath.Join(repo, "tracked.txt"), []byte("changed after checkpoint\n"), 0o644)
		_ = os.WriteFile(filepath.Join(repo, "untracked.txt"), []byte("changed untracked\n"), 0o644)
		_ = os.WriteFile(filepath.Join(repo, "created-later.txt"), []byte("new file\n"), 0o644)
		_ = os.WriteFile(filepath.Join(repo, "ignored.txt"), []byte("ignored stays mine\n"), 0o644)
		result, err := RestoreWorkspaceCheckpoint(RestoreWorkspaceCheckpointOptions{SessionID: checkpointTestSessionID, WorkspaceDir: repo, CheckpointID: checkpoint.ID})
		if err != nil {
			t.Fatalf("restore err = %v", err)
		}
		read := func(name string) string {
			data, _ := os.ReadFile(filepath.Join(repo, name))
			return normalizeCheckpointText(string(data))
		}
		if read("tracked.txt") != "modified before checkpoint\n" {
			t.Errorf("tracked.txt = %q", read("tracked.txt"))
		}
		if read("untracked.txt") != "untracked at checkpoint\n" {
			t.Errorf("untracked.txt = %q", read("untracked.txt"))
		}
		if _, err := os.Stat(filepath.Join(repo, "created-later.txt")); err == nil {
			t.Errorf("created-later.txt should be deleted")
		}
		if read("ignored.txt") != "ignored stays mine\n" {
			t.Errorf("ignored.txt = %q", read("ignored.txt"))
		}
		if !contains(result.Deleted, "created-later.txt") {
			t.Errorf("deleted = %v", result.Deleted)
		}
		if !contains(result.Restored, "tracked.txt") || !contains(result.Restored, "untracked.txt") {
			t.Errorf("restored = %v", result.Restored)
		}
	})

	t.Run("leaves the user's index, HEAD and stash list untouched", func(t *testing.T) {
		_, repo := setup(t)
		if _, err := CreateWorkspaceCheckpoint(CreateWorkspaceCheckpointOptions{SessionID: checkpointTestSessionID, WorkspaceDir: repo, TurnIndex: 1}); err != nil {
			t.Fatal(err)
		}
		_ = os.WriteFile(filepath.Join(repo, "tracked.txt"), []byte("staged change\n"), 0o644)
		runTestGit(t, repo, "add", "tracked.txt")
		indexBefore, _ := os.ReadFile(filepath.Join(repo, ".git", "index"))
		headBefore := runTestGit(t, repo, "rev-parse", "HEAD")
		if _, err := RestoreWorkspaceCheckpoint(RestoreWorkspaceCheckpointOptions{SessionID: checkpointTestSessionID, WorkspaceDir: repo, CheckpointID: "cp-1"}); err != nil {
			t.Fatal(err)
		}
		indexAfter, _ := os.ReadFile(filepath.Join(repo, ".git", "index"))
		if string(indexBefore) != string(indexAfter) {
			t.Errorf(".git/index changed")
		}
		if runTestGit(t, repo, "rev-parse", "HEAD") != headBefore {
			t.Errorf("HEAD changed")
		}
		if runTestGit(t, repo, "stash", "list") != "" {
			t.Errorf("stash list not empty")
		}
		if runTestGit(t, repo, "diff", "--cached", "--name-only") != "tracked.txt" {
			t.Errorf("staged diff changed")
		}
		data, _ := os.ReadFile(filepath.Join(repo, "tracked.txt"))
		if normalizeCheckpointText(string(data)) != "v1\n" {
			t.Errorf("tracked.txt = %q", string(data))
		}
		if runTestGit(t, repo, "show", ":tracked.txt") != "staged change" {
			t.Errorf("staged blob changed")
		}
	})

	t.Run("restores an earlier point after a later checkpoint exists", func(t *testing.T) {
		_, repo := setup(t)
		_ = os.WriteFile(filepath.Join(repo, "tracked.txt"), []byte("B\n"), 0o644)
		if _, err := CreateWorkspaceCheckpoint(CreateWorkspaceCheckpointOptions{SessionID: checkpointTestSessionID, WorkspaceDir: repo, TurnIndex: 1}); err != nil {
			t.Fatal(err)
		}
		_ = os.WriteFile(filepath.Join(repo, "tracked.txt"), []byte("C\n"), 0o644)
		second, err := CreateWorkspaceCheckpoint(CreateWorkspaceCheckpointOptions{SessionID: checkpointTestSessionID, WorkspaceDir: repo, TurnIndex: 2})
		if err != nil || second == nil {
			t.Fatalf("second = %v, err = %v", second, err)
		}
		_ = os.WriteFile(filepath.Join(repo, "tracked.txt"), []byte("D\n"), 0o644)
		if _, err := RestoreWorkspaceCheckpoint(RestoreWorkspaceCheckpointOptions{SessionID: checkpointTestSessionID, WorkspaceDir: repo, CheckpointID: "1"}); err != nil {
			t.Fatal(err)
		}
		data, _ := os.ReadFile(filepath.Join(repo, "tracked.txt"))
		if normalizeCheckpointText(string(data)) != "B\n" {
			t.Errorf("tracked.txt = %q", string(data))
		}
		if _, err := RestoreWorkspaceCheckpoint(RestoreWorkspaceCheckpointOptions{SessionID: checkpointTestSessionID, WorkspaceDir: repo, CheckpointID: second.ID}); err != nil {
			t.Fatal(err)
		}
		data, _ = os.ReadFile(filepath.Join(repo, "tracked.txt"))
		if normalizeCheckpointText(string(data)) != "C\n" {
			t.Errorf("tracked.txt = %q", string(data))
		}
		listed := ListWorkspaceCheckpoints(checkpointTestSessionID)
		ids := []string{}
		for _, entry := range listed {
			ids = append(ids, entry.ID)
		}
		if strings.Join(ids, ",") != "cp-1,cp-2" {
			t.Errorf("ids = %v", ids)
		}
		found := FindWorkspaceCheckpoint(checkpointTestSessionID, "2")
		if found == nil || found.Tree != second.Tree {
			t.Errorf("find 2 = %v", found)
		}
	})

	t.Run("rolls back when a restore fails partway through", func(t *testing.T) {
		_, repo := setup(t)
		if _, err := CreateWorkspaceCheckpoint(CreateWorkspaceCheckpointOptions{SessionID: checkpointTestSessionID, WorkspaceDir: repo, TurnIndex: 1}); err != nil {
			t.Fatal(err)
		}
		_ = os.WriteFile(filepath.Join(repo, "tracked.txt"), []byte("keep me\n"), 0o644)
		_ = os.WriteFile(filepath.Join(repo, "extra.txt"), []byte("also keep me\n"), 0o644)
		_, err := RestoreWorkspaceCheckpoint(RestoreWorkspaceCheckpointOptions{
			SessionID:    checkpointTestSessionID,
			WorkspaceDir: repo,
			CheckpointID: "cp-1",
			OnApplied:    func() error { return os.ErrInvalid },
		})
		if err == nil || !strings.Contains(err.Error(), "invalid argument") {
			t.Errorf("expected injected failure error, got %v", err)
		}
		tracked, _ := os.ReadFile(filepath.Join(repo, "tracked.txt"))
		extra, _ := os.ReadFile(filepath.Join(repo, "extra.txt"))
		if normalizeCheckpointText(string(tracked)) != "keep me\n" {
			t.Errorf("tracked.txt = %q", string(tracked))
		}
		if normalizeCheckpointText(string(extra)) != "also keep me\n" {
			t.Errorf("extra.txt = %q", string(extra))
		}
		if strings.Contains(runTestGit(t, repo, "for-each-ref", "--format=%(refname)", "refs/tnt/checkpoints"), "tx-") {
			t.Errorf("tx ref should be deleted")
		}
	})

	t.Run("stores checkpoint metadata under the session directory", func(t *testing.T) {
		_, repo := setup(t)
		if _, err := CreateWorkspaceCheckpoint(CreateWorkspaceCheckpointOptions{SessionID: checkpointTestSessionID, WorkspaceDir: repo, TurnIndex: 1}); err != nil {
			t.Fatal(err)
		}
		dir := filepath.Join(GetSessionRoot(checkpointTestSessionID), "checkpoints")
		if _, err := os.Stat(filepath.Join(dir, "workspace-checkpoints.json")); err != nil {
			t.Errorf("manifest missing: %v", err)
		}
		entries, _ := os.ReadDir(dir)
		hasIndex := false
		for _, entry := range entries {
			if strings.HasPrefix(entry.Name(), "index-") {
				hasIndex = true
			}
		}
		if !hasIndex {
			t.Errorf("scratch index file missing")
		}
		repoEntries, _ := os.ReadDir(repo)
		for _, entry := range repoEntries {
			if strings.HasPrefix(entry.Name(), ".tnt") {
				t.Errorf("unexpected workspace file %s", entry.Name())
			}
		}
	})

	t.Run("skips workspaces that are not git repositories", func(t *testing.T) {
		tempRoot, _ := setup(t)
		plain := filepath.Join(tempRoot, "plain")
		_ = os.MkdirAll(plain, 0o755)
		_ = os.WriteFile(filepath.Join(plain, "file.txt"), []byte("hi\n"), 0o644)
		checkpoint, err := CreateWorkspaceCheckpoint(CreateWorkspaceCheckpointOptions{SessionID: checkpointTestSessionID, WorkspaceDir: plain, TurnIndex: 1})
		if err != nil || checkpoint != nil {
			t.Errorf("checkpoint = %v, err = %v", checkpoint, err)
		}
		_, err = RestoreWorkspaceCheckpoint(RestoreWorkspaceCheckpointOptions{SessionID: checkpointTestSessionID, WorkspaceDir: plain, CheckpointID: "cp-1"})
		if err == nil || !strings.Contains(err.Error(), "Unknown checkpoint") {
			t.Errorf("err = %v, want Unknown checkpoint", err)
		}
	})

	t.Run("previews per-file diffs without changing the worktree", func(t *testing.T) {
		_, repo := setup(t)
		_ = os.WriteFile(filepath.Join(repo, "tracked.txt"), []byte("at checkpoint\n"), 0o644)
		_ = os.WriteFile(filepath.Join(repo, "extra.txt"), []byte("at checkpoint\n"), 0o644)
		checkpoint, err := CreateWorkspaceCheckpoint(CreateWorkspaceCheckpointOptions{SessionID: checkpointTestSessionID, WorkspaceDir: repo, TurnIndex: 1})
		if err != nil || checkpoint == nil {
			t.Fatalf("checkpoint = %v, err = %v", checkpoint, err)
		}
		_ = os.WriteFile(filepath.Join(repo, "tracked.txt"), []byte("now changed\n"), 0o644)
		_ = os.Remove(filepath.Join(repo, "extra.txt"))
		_ = os.WriteFile(filepath.Join(repo, "late.txt"), []byte("created later\n"), 0o644)
		diff, err := DiffWorkspaceCheckpoint(DiffWorkspaceCheckpointOptions{SessionID: checkpointTestSessionID, WorkspaceDir: repo, CheckpointID: checkpoint.ID})
		if err != nil {
			t.Fatalf("diff err = %v", err)
		}
		byPath := map[string]WorkspaceFileDiff{}
		for _, entry := range diff.Files {
			byPath[entry.Path] = entry
		}
		if byPath["tracked.txt"].Status != "modified" || !strings.Contains(byPath["tracked.txt"].Patch, "-now changed") || !strings.Contains(byPath["tracked.txt"].Patch, "+at checkpoint") {
			t.Errorf("tracked diff = %+v", byPath["tracked.txt"])
		}
		if byPath["extra.txt"].Status != "added" || !strings.Contains(byPath["extra.txt"].Patch, "+at checkpoint") {
			t.Errorf("extra diff = %+v", byPath["extra.txt"])
		}
		if byPath["late.txt"].Status != "deleted" || !strings.Contains(byPath["late.txt"].Patch, "-created later") {
			t.Errorf("late diff = %+v", byPath["late.txt"])
		}
		read := func(name string) string {
			data, _ := os.ReadFile(filepath.Join(repo, name))
			return normalizeCheckpointText(string(data))
		}
		if read("tracked.txt") != "now changed\n" || read("late.txt") != "created later\n" {
			t.Errorf("diff must not touch the worktree")
		}
		if _, err := os.Stat(filepath.Join(repo, "extra.txt")); err == nil {
			t.Errorf("diff must not recreate deleted file")
		}
	})

	t.Run("restores only the requested path", func(t *testing.T) {
		_, repo := setup(t)
		_ = os.WriteFile(filepath.Join(repo, "tracked.txt"), []byte("at checkpoint\n"), 0o644)
		_ = os.WriteFile(filepath.Join(repo, "extra.txt"), []byte("extra at checkpoint\n"), 0o644)
		checkpoint, err := CreateWorkspaceCheckpoint(CreateWorkspaceCheckpointOptions{SessionID: checkpointTestSessionID, WorkspaceDir: repo, TurnIndex: 1})
		if err != nil || checkpoint == nil {
			t.Fatalf("checkpoint = %v, err = %v", checkpoint, err)
		}
		_ = os.WriteFile(filepath.Join(repo, "tracked.txt"), []byte("changed\n"), 0o644)
		_ = os.WriteFile(filepath.Join(repo, "extra.txt"), []byte("also changed\n"), 0o644)
		_ = os.WriteFile(filepath.Join(repo, "late.txt"), []byte("late\n"), 0o644)
		result, err := RestoreWorkspaceCheckpoint(RestoreWorkspaceCheckpointOptions{
			SessionID:    checkpointTestSessionID,
			WorkspaceDir: repo,
			CheckpointID: checkpoint.ID,
			Paths:        []string{"tracked.txt"},
		})
		if err != nil {
			t.Fatalf("partial restore err = %v", err)
		}
		read := func(name string) string {
			data, _ := os.ReadFile(filepath.Join(repo, name))
			return normalizeCheckpointText(string(data))
		}
		if read("tracked.txt") != "at checkpoint\n" {
			t.Errorf("tracked.txt = %q", read("tracked.txt"))
		}
		if read("extra.txt") != "also changed\n" || read("late.txt") != "late\n" {
			t.Errorf("unrelated files must stay untouched")
		}
		if !contains(result.Restored, "tracked.txt") || len(result.Deleted) != 0 {
			t.Errorf("result = %+v", result)
		}
		deleted, err := RestoreWorkspaceCheckpoint(RestoreWorkspaceCheckpointOptions{
			SessionID:    checkpointTestSessionID,
			WorkspaceDir: repo,
			CheckpointID: checkpoint.ID,
			Paths:        []string{"late.txt"},
		})
		if err != nil {
			t.Fatalf("delete restore err = %v", err)
		}
		if _, err := os.Stat(filepath.Join(repo, "late.txt")); err == nil {
			t.Errorf("late.txt should be deleted")
		}
		if !contains(deleted.Deleted, "late.txt") {
			t.Errorf("deleted = %v", deleted.Deleted)
		}
		if read("extra.txt") != "also changed\n" {
			t.Errorf("unrelated file changed")
		}
	})

	t.Run("refuses paths outside the workspace", func(t *testing.T) {
		_, repo := setup(t)
		checkpoint, err := CreateWorkspaceCheckpoint(CreateWorkspaceCheckpointOptions{SessionID: checkpointTestSessionID, WorkspaceDir: repo, TurnIndex: 1})
		if err != nil || checkpoint == nil {
			t.Fatalf("checkpoint = %v, err = %v", checkpoint, err)
		}
		_, err = RestoreWorkspaceCheckpoint(RestoreWorkspaceCheckpointOptions{
			SessionID:    checkpointTestSessionID,
			WorkspaceDir: repo,
			CheckpointID: checkpoint.ID,
			Paths:        []string{"../outside.txt"},
		})
		if err == nil || !strings.Contains(err.Error(), "outside the workspace") {
			t.Errorf("err = %v", err)
		}
	})
}

func contains(values []string, wanted string) bool {
	for _, value := range values {
		if value == wanted {
			return true
		}
	}
	return false
}

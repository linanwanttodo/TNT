// `ls --format json` / `ls --json` 端到端测试：真实磁盘会话、根 --format 透传与空库行为。
// 来源：extensions/cli/e2e/ls-json.test.ts
package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

type lsJSONResult struct {
	Sessions []struct {
		ID    string `json:"id"`
		Title string `json:"title"`
	} `json:"sessions"`
}

func TestLsJSONListsSessionOnDisk(t *testing.T) {
	ctx := createTestContext(t)
	globalDir := filepath.Join(ctx.TestDir, ".tnt")
	sessionID := "e2e-listed-session"
	sessionRoot := filepath.Join(globalDir, "sessions", sessionID)
	if err := os.MkdirAll(sessionRoot, 0o755); err != nil {
		t.Fatalf("mkdir session root: %v", err)
	}

	now := time.Now().UTC().Format(time.RFC3339)
	header := map[string]any{
		"type":      "session",
		"version":   2,
		"sessionId": sessionID,
		"createdAt": now,
		"cwd":       ctx.TestDir,
		"title":     "written by the e2e",
		"source":    "cli",
	}
	message := map[string]any{
		"type":      "message",
		"messageId": "e2e-message-1",
		"item": map[string]any{
			"messageId":    "e2e-message-1",
			"message":      map[string]any{"role": "user", "content": "written by the e2e"},
			"contextItems": []any{},
		},
	}
	headerLine, _ := json.Marshal(header)
	messageLine, _ := json.Marshal(message)
	transcript := string(headerLine) + "\n" + string(messageLine) + "\n"
	if err := os.WriteFile(filepath.Join(sessionRoot, "session.jsonl"), []byte(transcript), 0o644); err != nil {
		t.Fatalf("write session.jsonl: %v", err)
	}

	result := runCLI(t, ctx, CLIRunOptions{
		Args:    []string{"ls", "--json"},
		Env:     map[string]string{"TNT_GLOBAL_DIR": globalDir},
		Timeout: 30 * time.Second,
	})

	if result.ExitCode != 0 {
		t.Fatalf("exit code = %d, want 0; stderr=%q", result.ExitCode, result.Stderr)
	}
	var parsed lsJSONResult
	if err := json.Unmarshal([]byte(result.Stdout), &parsed); err != nil {
		t.Fatalf("stdout is not JSON: %v\n%s", err, result.Stdout)
	}
	if parsed.Sessions == nil {
		t.Fatalf("parsed.sessions is not an array: %s", result.Stdout)
	}
	found := false
	for _, session := range parsed.Sessions {
		if session.ID == sessionID {
			found = true
			if session.Title != "written by the e2e" {
				t.Errorf("title = %q, want %q", session.Title, "written by the e2e")
			}
		}
	}
	if !found {
		t.Errorf("session %q not listed: %s", sessionID, result.Stdout)
	}
}

func TestLsJSONHonoursRootFormatFlag(t *testing.T) {
	ctx := createTestContext(t)
	globalDir := filepath.Join(ctx.TestDir, ".tnt")
	if err := os.MkdirAll(filepath.Join(globalDir, "sessions"), 0o755); err != nil {
		t.Fatalf("mkdir sessions: %v", err)
	}

	result := runCLI(t, ctx, CLIRunOptions{
		Args:    []string{"ls", "--format", "json"},
		Env:     map[string]string{"TNT_GLOBAL_DIR": globalDir},
		Timeout: 30 * time.Second,
	})

	if result.ExitCode != 0 {
		t.Fatalf("exit code = %d, want 0; stderr=%q", result.ExitCode, result.Stderr)
	}
	var parsed map[string]any
	if err := json.Unmarshal([]byte(result.Stdout), &parsed); err != nil {
		t.Fatalf("stdout is not JSON: %v\n%s", err, result.Stdout)
	}
	if _, ok := parsed["sessions"].([]any); !ok {
		t.Errorf("parsed.sessions is not an array: %s", result.Stdout)
	}
}

func TestLsJSONEmptyStore(t *testing.T) {
	ctx := createTestContext(t)
	globalDir := filepath.Join(ctx.TestDir, ".tnt")
	if err := os.MkdirAll(globalDir, 0o755); err != nil {
		t.Fatalf("mkdir global dir: %v", err)
	}

	result := runCLI(t, ctx, CLIRunOptions{
		Args:    []string{"ls", "--json"},
		Env:     map[string]string{"TNT_GLOBAL_DIR": globalDir},
		Timeout: 30 * time.Second,
	})

	if result.ExitCode != 0 {
		t.Fatalf("exit code = %d, want 0; stderr=%q", result.ExitCode, result.Stderr)
	}
	var parsed map[string]any
	if err := json.Unmarshal([]byte(result.Stdout), &parsed); err != nil {
		t.Fatalf("stdout is not JSON: %v\n%s", err, result.Stdout)
	}
	sessions, ok := parsed["sessions"].([]any)
	if !ok || len(sessions) != 0 || len(parsed) != 1 {
		t.Errorf("stdout = %s, want {\"sessions\":[]}", result.Stdout)
	}
}

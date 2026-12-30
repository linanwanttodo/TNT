// 会话级批准：“本次会话不再询问”只能覆盖用户看过的那次调用，且不跨会话继承。
// 来源：extensions/cli/src/permissions/sessionApprovals.test.ts
//
// 移植说明：Go 侧的绑定入口在 core 包以 CLI* 前缀导出、键以空串表示“不可持久化”。
// TS 用例依赖 core/session 单例切换会话；Go 的会话包属 batch 14 尚未落盘，
// 这里改用 SessionApprovalStore 的 sessionIdProvider 注入会话 id，语义等价。
package permissions

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	coreperm "github.com/linanwanttodo/TNT/internal/core/permissions"
)

func TestCLISessionApprovalKeyNormalizesShellLine(t *testing.T) {
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	key := coreperm.CLISessionApprovalKey("Bash", map[string]any{"command": "  ls   -la  "})
	want := "Bash(" + cwd + "::ls -la)"
	if key != want {
		t.Fatalf("key = %q, want %q", key, want)
	}

	chain := coreperm.CLISessionApprovalKey("Bash", map[string]any{"command": "git add . && git commit"})
	if chain != "Bash("+cwd+"::git add . && git commit)" {
		t.Fatalf("chain key = %q", chain)
	}
	half := coreperm.CLISessionApprovalKey("Bash", map[string]any{"command": "git add ."})
	if half == chain {
		t.Error("chain and its first half must not share a key")
	}
}

func TestCLISessionApprovalKeyScopesPerWorkingDirectory(t *testing.T) {
	// 同一个相对命令在不同工作区解析出的文件不同，键必须带上工作区根目录。
	one := coreperm.NewSessionApprovalStore(coreperm.SessionApprovalStoreOptions{Boundary: coreperm.NewWorkspaceBoundary("/repo/one")})
	two := coreperm.NewSessionApprovalStore(coreperm.SessionApprovalStoreOptions{Boundary: coreperm.NewWorkspaceBoundary("/repo/two")})
	args := map[string]any{"command": "rm notes.txt"}

	fromOne := one.Key("Bash", args)
	fromTwo := two.Key("Bash", args)
	if fromOne == "" || fromTwo == "" {
		t.Fatal("keys should exist")
	}
	if fromOne == fromTwo {
		t.Error("same relative command in different directories must differ")
	}
	if !strings.Contains(fromOne, "/repo/one::rm notes.txt") || !strings.Contains(fromTwo, "/repo/two::rm notes.txt") {
		t.Errorf("keys = %q / %q", fromOne, fromTwo)
	}
}

func TestCLISessionApprovalKeyScopesWriteToToolAndFile(t *testing.T) {
	edit := coreperm.CLISessionApprovalKey("Edit", map[string]any{"filepath": "src/a.ts"})
	write := coreperm.CLISessionApprovalKey("Write", map[string]any{"filepath": "src/a.ts"})
	elsewhere := coreperm.CLISessionApprovalKey("Edit", map[string]any{"filepath": "./src/../src/a.ts"})

	if edit == "" || write == "" || elsewhere == "" {
		t.Fatal("keys should exist")
	}
	if !strings.Contains(edit, "Edit(") {
		t.Errorf("edit key = %q", edit)
	}
	if edit == write {
		t.Error("Edit and Write must not share a key")
	}
	if edit != elsewhere {
		t.Errorf("resolved path should equal: %q vs %q", edit, elsewhere)
	}
	abs, err := filepath.Abs("src/a.ts")
	if err != nil {
		t.Fatal(err)
	}
	if edit != "Edit("+abs+")" {
		t.Errorf("edit key = %q, want Edit(%s)", edit, abs)
	}
}

func TestCLISessionApprovalKeyRefusesUnbounded(t *testing.T) {
	cases := []struct {
		tool string
		args any
	}{
		{"mcp__github__push_files", map[string]any{"a": 1}},
		{"Read", map[string]any{"filepath": "src/a.ts"}},
		{"Bash", map[string]any{"command": "   "}},
		{"Bash", map[string]any{"command": "git wipe"}},
		{"Edit", map[string]any{}},
		{"Bash", nil},
	}
	for _, tc := range cases {
		if key := coreperm.CLISessionApprovalKey(tc.tool, tc.args); key != "" {
			t.Errorf("CLISessionApprovalKey(%s) = %q, want empty", tc.tool, key)
		}
	}
	if key := coreperm.CLISessionApprovalKey("Bash", map[string]any{"command": "git status"}); key == "" {
		t.Error("git status should have a key")
	}
}

func TestSessionApprovalNeverHoldsDestructiveCommand(t *testing.T) {
	for _, command := range []string{
		"git reset --hard",
		"git clean -fd",
		"git checkout -- src/app.ts",
		"rm -rf /tmp/outside",
	} {
		args := map[string]any{"command": command}
		if coreperm.CLISessionApprovalKey("Bash", args) != "" {
			t.Errorf("CLISessionApprovalKey(%q) should be empty", command)
		}
		if coreperm.CLIRememberSessionApproval("Bash", args) != "" {
			t.Errorf("CLIRememberSessionApproval(%q) should be empty", command)
		}
		if coreperm.CLIHasSessionApproval("Bash", args) {
			t.Errorf("CLIHasSessionApproval(%q) should be false", command)
		}
	}
	if key := coreperm.CLISessionApprovalKey("Bash", map[string]any{"command": "git status"}); !strings.Contains(key, "git status") {
		t.Errorf("git status key = %q", key)
	}
}

func newSessionSwitchingStore(sessionID *string) *coreperm.SessionApprovalStore {
	return coreperm.NewSessionApprovalStore(coreperm.SessionApprovalStoreOptions{
		SessionIDProvider: func() string { return *sessionID },
		Boundary:          coreperm.DefaultWorkspaceBoundary,
	})
}

func TestSessionApprovalStoreRemembersWhatItWasGiven(t *testing.T) {
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	sessionID := "approvals-test-one"
	store := newSessionSwitchingStore(&sessionID)

	if store.Has("Bash", map[string]any{"command": "npm run build"}, "") {
		t.Fatal("approval should start empty")
	}
	key := store.Remember("Bash", map[string]any{"command": "npm  run  build"}, "")
	want := "Bash(" + cwd + "::npm run build)"
	if key != want {
		t.Fatalf("key = %q, want %q", key, want)
	}
	if !store.Has("Bash", map[string]any{"command": "npm run build"}, "") {
		t.Error("approved command should be remembered")
	}
	if store.Has("Bash", map[string]any{"command": "npm test"}, "") {
		t.Error("other command must not be remembered")
	}
	keys := store.Keys("")
	if len(keys) != 1 || keys[0] != want {
		t.Errorf("keys = %v, want [%s]", keys, want)
	}
}

func TestSessionApprovalStoreKeepsNothingUnbounded(t *testing.T) {
	sessionID := "approvals-test-one"
	store := newSessionSwitchingStore(&sessionID)
	if key := store.Remember("mcp__x__y", map[string]any{"q": 1}, ""); key != "" {
		t.Errorf("mcp key = %q, want empty", key)
	}
	if keys := store.Keys(""); len(keys) != 0 {
		t.Errorf("keys = %v, want empty", keys)
	}
}

func TestSessionApprovalStoreIsolatedBetweenSessions(t *testing.T) {
	sessionID := "session-one"
	store := newSessionSwitchingStore(&sessionID)
	store.Remember("Bash", map[string]any{"command": "npm test"}, "")
	if !store.Has("Bash", map[string]any{"command": "npm test"}, "") {
		t.Fatal("approval should exist in current session")
	}

	sessionID = "session-two"
	if store.Has("Bash", map[string]any{"command": "npm test"}, "") {
		t.Error("grant must not carry into another session")
	}
	if keys := store.Keys(""); len(keys) != 0 {
		t.Errorf("keys = %v, want empty", keys)
	}
}

func TestSessionApprovalStoreCanBeCleared(t *testing.T) {
	sessionID := "approvals-test-clear"
	store := newSessionSwitchingStore(&sessionID)
	store.Remember("Edit", map[string]any{"filepath": "src/a.ts"}, "")
	if !store.Has("Edit", map[string]any{"filepath": "src/a.ts"}, "") {
		t.Fatal("approval should exist")
	}
	store.Clear("")
	if store.Has("Edit", map[string]any{"filepath": "src/a.ts"}, "") {
		t.Error("clear must drop the store")
	}
}

func TestSessionFullAccessOnlyInGrantedSession(t *testing.T) {
	sessionID := "full-access-one"
	store := newSessionSwitchingStore(&sessionID)
	if store.HasFullAccess("") {
		t.Fatal("full access should start false")
	}
	store.GrantFullAccess("")
	if !store.HasFullAccess("") {
		t.Fatal("full access should be granted")
	}

	sessionID = "full-access-two"
	if store.HasFullAccess("") {
		t.Error("full access must not carry into another session")
	}
}

func TestSessionFullAccessRevokedWithApprovals(t *testing.T) {
	sessionID := "full-access-revoke"
	store := newSessionSwitchingStore(&sessionID)
	store.GrantFullAccess("")
	if !store.HasFullAccess("") {
		t.Fatal("full access should be granted")
	}
	store.Clear("")
	if store.HasFullAccess("") {
		t.Error("clearing approvals must revoke full access")
	}
}

func TestSessionFullAccessCanBeClearedForOneSession(t *testing.T) {
	sessionID := "full-access-named"
	store := newSessionSwitchingStore(&sessionID)
	store.GrantFullAccess("")
	store.ClearFullAccess(sessionID)
	if store.HasFullAccess("") {
		t.Error("ClearFullAccess(session) must revoke it")
	}
}

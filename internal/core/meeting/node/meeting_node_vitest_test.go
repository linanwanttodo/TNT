// 会议节点测试：内核注册表、范围闸门、worktree 隔离、外部 ACP 成员端到端与房间联动。
// 逐条对应 meetingNode.vitest.ts。
package node

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/meeting"
)

func runGit(t *testing.T, cwd string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = cwd
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, out)
	}
	return string(out)
}

func makeRepo(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	repo := t.TempDir()
	runGit(t, repo, "init", "-q", "-b", "main")
	runGit(t, repo, "config", "user.email", "test@tnt.local")
	runGit(t, repo, "config", "user.name", "Test")
	if err := os.WriteFile(filepath.Join(repo, "shared.txt"), []byte("base\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, repo, "add", "-A")
	runGit(t, repo, "commit", "-qm", "base")
	return repo
}

func testMember(overrides func(*meeting.MeetingMember)) meeting.MeetingMember {
	member := meeting.MeetingMember{
		ID:           "ext",
		Name:         "外部",
		Role:         "external",
		Status:       meeting.MemberStatusIdle,
		RoundsSpoken: 0,
		Kind:         meeting.MemberKindACP,
		KernelID:     "mock",
		KernelName:   "Mock",
	}
	if overrides != nil {
		overrides(&member)
	}
	return member
}

func mockSession(t *testing.T, cwd, mode string) *AcpMemberSession {
	t.Helper()
	nodePath, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	fixture, err := filepath.Abs(filepath.Join("testdata", "mockAcpAgent.mjs"))
	if err != nil {
		t.Fatal(err)
	}
	return NewAcpMemberSession(AcpMemberOptions{
		Kernel: KernelConfig{
			ID:      "mock",
			Name:    "Mock",
			Command: nodePath,
			Args:    []string{fixture},
			Env:     map[string]string{"MOCK_ACP_MODE": mode},
		},
		Cwd: cwd,
	})
}

func TestKernelRegistry(t *testing.T) {
	kernels, errs := ParseKernelRegistry([]any{
		map[string]any{"id": "a", "name": "A", "command": "agent-a"},
		map[string]any{"id": "bad id!", "name": "B", "command": "x"},
		map[string]any{"id": "a", "name": "A2", "command": "agent-a2", "args": []any{"--acp"}},
		"nope",
	})
	if len(kernels) != 1 {
		t.Fatalf("kernels = %+v", kernels)
	}
	if kernels[0].Command != "agent-a2" {
		t.Fatalf("command = %q", kernels[0].Command)
	}
	if len(errs) != 2 {
		t.Fatalf("errors = %v", errs)
	}
	_, err := ResolveKernel(kernels, "missing")
	if err == nil || !strings.Contains(err.Error(), "Configured kernels: a") {
		t.Fatalf("resolve error = %v", err)
	}
	infos := ListKernels(kernels, func(string) bool { return false })
	if infos[0].Installed {
		t.Fatalf("installed should be false")
	}
}

func TestScopeGateAdversarial(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "link-out")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "nope.txt"), filepath.Join(root, "dangling.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "sub"), filepath.Join(root, "link-in")); err != nil {
		t.Fatal(err)
	}

	resolved, err := AssertPathInScope(root, "sub/file.txt", ScopeOptions{Write: true})
	if err != nil || !strings.Contains(resolved, "sub") {
		t.Fatalf("sub/file.txt -> %q, err=%v", resolved, err)
	}
	if _, err := AssertPathInScope(root, "link-in/file.txt", ScopeOptions{Write: true}); err != nil {
		t.Fatalf("link-in/file.txt err=%v", err)
	}
	targets := []string{
		"../escape.txt",
		filepath.Join(outside, "evil.txt"),
		".git/config",
		"sub/../../escape.txt",
		"link-out/evil.txt",
		"dangling.txt",
	}
	for _, target := range targets {
		_, err := AssertPathInScope(root, target, ScopeOptions{Write: true})
		var violation *ScopeViolation
		if !errors.As(err, &violation) {
			t.Fatalf("target %q: want ScopeViolation, got %v", target, err)
		}
	}
	_, err = AssertPathInScope(root, "dangling.txt", ScopeOptions{Write: false})
	var violation *ScopeViolation
	if !errors.As(err, &violation) {
		t.Fatalf("reading dangling symlink: want ScopeViolation, got %v", err)
	}
}

func TestWorktreeIsolationAndMerge(t *testing.T) {
	ctx := context.Background()

	t.Run("isolates member writes, plans, requires confirmation, merges", func(t *testing.T) {
		repo := makeRepo(t)
		manager := NewWorktreeManager(repo, "room1")
		if !manager.IsUsable(ctx) {
			t.Fatalf("repo should be usable")
		}
		wt, err := manager.CreateFor(ctx, "alice")
		if err != nil {
			t.Fatalf("CreateFor: %v", err)
		}
		if wt.Branch != "tnt-meeting/room1/alice" {
			t.Fatalf("branch = %q", wt.Branch)
		}
		if err := os.WriteFile(filepath.Join(wt.Path, "alice.txt"), []byte("alice work\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(repo, "alice.txt")); err == nil {
			t.Fatalf("host tree was touched while member works")
		}
		plan, err := manager.PlanMerge(ctx, "alice")
		if err != nil {
			t.Fatalf("PlanMerge: %v", err)
		}
		if len(plan.ChangedFiles) != 1 || plan.ChangedFiles[0] != "alice.txt" || len(plan.Conflicts) != 0 || plan.Empty {
			t.Fatalf("plan = %+v", plan)
		}
		if _, err := manager.ApplyMerge(ctx, "alice", false); err == nil || !strings.Contains(err.Error(), "explicit host confirmation") {
			t.Fatalf("unconfirmed merge err = %v", err)
		}
		if _, err := os.Stat(filepath.Join(repo, "alice.txt")); err == nil {
			t.Fatalf("host tree changed after unconfirmed merge")
		}
		if _, err := manager.ApplyMerge(ctx, "alice", true); err != nil {
			t.Fatalf("ApplyMerge: %v", err)
		}
		data, err := os.ReadFile(filepath.Join(repo, "alice.txt"))
		// Windows 上 git 合并可能写入 CRLF 换行。
		if err != nil || strings.ReplaceAll(string(data), "\r\n", "\n") != "alice work\n" {
			t.Fatalf("merged content = %q, err=%v", data, err)
		}
		if err := manager.Remove(ctx, "alice", false); err != nil {
			t.Fatalf("Remove: %v", err)
		}
	})

	t.Run("names conflicts and applies nothing", func(t *testing.T) {
		repo := makeRepo(t)
		manager := NewWorktreeManager(repo, "room2")
		wt, err := manager.CreateFor(ctx, "bob")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(wt.Path, "shared.txt"), []byte("bob version\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := manager.CommitMemberWork(ctx, "bob", "bob"); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(repo, "shared.txt"), []byte("host version\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		runGit(t, repo, "commit", "-qam", "host move")
		plan, err := manager.PlanMerge(ctx, "bob")
		if err != nil {
			t.Fatalf("PlanMerge: %v", err)
		}
		foundConflict := false
		for _, c := range plan.Conflicts {
			if c == "shared.txt" {
				foundConflict = true
			}
		}
		if !foundConflict {
			t.Fatalf("conflicts = %v", plan.Conflicts)
		}
		if _, err := manager.ApplyMerge(ctx, "bob", true); err == nil || !strings.Contains(err.Error(), "would conflict in: shared.txt") {
			t.Fatalf("ApplyMerge err = %v", err)
		}
		data, err := os.ReadFile(filepath.Join(repo, "shared.txt"))
		if err != nil || string(data) != "host version\n" {
			t.Fatalf("host shared.txt = %q, err=%v", data, err)
		}
		if status := strings.TrimSpace(runGit(t, repo, "status", "--porcelain")); status != "" {
			t.Fatalf("host status = %q", status)
		}
		if err := manager.Remove(ctx, "bob", true); err != nil {
			t.Fatalf("Remove: %v", err)
		}
	})

	t.Run("refuses to merge over a dirty host tree", func(t *testing.T) {
		repo := makeRepo(t)
		manager := NewWorktreeManager(repo, "room3")
		wt, err := manager.CreateFor(ctx, "carol")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(wt.Path, "carol.txt"), []byte("x\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(repo, "shared.txt"), []byte("dirty\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := manager.ApplyMerge(ctx, "carol", true); err == nil || !strings.Contains(err.Error(), "uncommitted changes") {
			t.Fatalf("ApplyMerge err = %v", err)
		}
		if err := manager.Remove(ctx, "carol", true); err != nil {
			t.Fatalf("Remove: %v", err)
		}
	})
}

func stringPtr(s string) *string { return &s }

func TestExternalACPMemberEndToEnd(t *testing.T) {
	t.Run("syncs body only, forwards permission, writes inside scope, reuses session", func(t *testing.T) {
		cwd := t.TempDir()
		session := mockSession(t, cwd, "normal")
		asks := []string{}
		mu := &sync.Mutex{}
		runCtx := &meeting.MemberRunContext{
			RequestPermission: func(ask meeting.MeetingPermissionAsk) *string {
				mu.Lock()
				asks = append(asks, ask.Title)
				mu.Unlock()
				return stringPtr("allow-once")
			},
		}
		first, err := session.Run(context.Background(), testMember(nil), "## Board\nGoal: x", runCtx)
		if err != nil {
			t.Fatalf("first run: %v", err)
		}
		if !strings.Contains(first.Body, "permission granted") || strings.Contains(first.Body, "SECRET") {
			t.Fatalf("first body = %q", first.Body)
		}
		if !strings.Contains(first.ProcessLog, "SECRET-TOOL") {
			t.Fatalf("process log = %q", first.ProcessLog)
		}
		if first.Usage == nil || first.Usage.Tokens != 150 {
			t.Fatalf("usage = %+v", first.Usage)
		}
		if _, err := os.Stat(filepath.Join(cwd, "notes.txt")); err != nil {
			t.Fatalf("notes.txt missing: %v", err)
		}
		mu.Lock()
		if len(asks) != 1 {
			t.Fatalf("asks = %v", asks)
		}
		mu.Unlock()
		second, err := session.Run(context.Background(), testMember(nil), "again", runCtx)
		if err != nil {
			t.Fatalf("second run: %v", err)
		}
		if !strings.Contains(second.Body, "round 2") {
			t.Fatalf("second body = %q", second.Body)
		}
		if second.SessionID != first.SessionID {
			t.Fatalf("session changed: %q -> %q", first.SessionID, second.SessionID)
		}
		session.Dispose()
	})

	t.Run("denied permission means no write, and the body says so", func(t *testing.T) {
		cwd := t.TempDir()
		session := mockSession(t, cwd, "normal")
		result, err := session.Run(context.Background(), testMember(nil), "hi", &meeting.MemberRunContext{
			RequestPermission: func(meeting.MeetingPermissionAsk) *string { return nil },
		})
		if err != nil {
			t.Fatalf("run: %v", err)
		}
		if !strings.Contains(result.Body, "permission denied") {
			t.Fatalf("body = %q", result.Body)
		}
		if _, err := os.Stat(filepath.Join(cwd, "notes.txt")); err == nil {
			t.Fatalf("notes.txt should not exist")
		}
		session.Dispose()
	})

	t.Run("scope gate refuses every escape the agent attempts", func(t *testing.T) {
		repo := makeRepo(t)
		manager := NewWorktreeManager(repo, "roomX")
		wt, err := manager.CreateFor(context.Background(), "ext")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(repo, filepath.Join(wt.Path, "link-out")); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.Join(repo, "nope.txt"), filepath.Join(wt.Path, "dangling.txt")); err != nil {
			t.Fatal(err)
		}
		session := mockSession(t, wt.Path, "escape")
		result, err := session.Run(context.Background(), testMember(nil), "try", &meeting.MemberRunContext{
			RequestPermission: func(meeting.MeetingPermissionAsk) *string { return stringPtr("allow-once") },
		})
		if err != nil {
			t.Fatalf("run: %v", err)
		}
		for _, needle := range []string{"escape.txt:refused", "tnt-meeting-escape.txt:refused", "config:refused", "evil.txt:refused", "dangling.txt:refused"} {
			if !strings.Contains(result.Body, needle) {
				t.Fatalf("body %q missing %q", result.Body, needle)
			}
		}
		if strings.Contains(result.Body, "WROTE") {
			t.Fatalf("body indicates a write: %q", result.Body)
		}
		if _, err := os.Stat(filepath.Join(repo, "evil.txt")); err == nil {
			t.Fatalf("evil.txt exists outside worktree")
		}
		session.Dispose()
		if err := manager.Remove(context.Background(), "ext", true); err != nil {
			t.Fatalf("Remove: %v", err)
		}
	})

	t.Run("empty body and crashed agent are explicit failures", func(t *testing.T) {
		cwd := t.TempDir()
		empty := mockSession(t, cwd, "empty")
		if _, err := empty.Run(context.Background(), testMember(nil), "hi", nil); err == nil || !strings.Contains(err.Error(), "no conclusion body") {
			t.Fatalf("empty err = %v", err)
		}
		empty.Dispose()

		failing := mockSession(t, cwd, "fail")
		if _, err := failing.Run(context.Background(), testMember(nil), "hi", nil); err == nil || !strings.Contains(err.Error(), "External member") {
			t.Fatalf("fail err = %v", err)
		}
		failing.Dispose()

		missing := NewAcpMemberSession(AcpMemberOptions{
			Kernel: KernelConfig{ID: "ghost", Name: "Ghost", Command: "tnt-no-such-agent-binary"},
			Cwd:    cwd,
		})
		member := testMember(func(m *meeting.MeetingMember) { m.KernelID = "ghost" })
		if _, err := missing.Run(context.Background(), member, "hi", nil); err == nil || !strings.Contains(err.Error(), "failed to start") {
			t.Fatalf("missing err = %v", err)
		}
		missing.Dispose()
	})

	t.Run("kernel lock: a member cannot run on a different kernel", func(t *testing.T) {
		session := mockSession(t, t.TempDir(), "normal")
		member := testMember(func(m *meeting.MeetingMember) { m.KernelID = "other" })
		if _, err := session.Run(context.Background(), member, "hi", nil); err == nil || !strings.Contains(err.Error(), `locked to kernel "other"`) {
			t.Fatalf("kernel lock err = %v", err)
		}
		session.Dispose()
	})
}

func TestRoomWithExternalMemberPermissionForwarding(t *testing.T) {
	cwd := t.TempDir()
	session := mockSession(t, cwd, "normal")
	room, err := meeting.NewMeetingRoom(meeting.MeetingRoomOptions{
		Topic: "外部成员联调",
		Members: []meeting.MeetingRoomMemberOption{
			{ID: "ext", Name: "外部", Role: "external", Kind: meeting.MemberKindACP, KernelID: "mock", KernelName: "Mock"},
			{ID: "nat", Name: "原生", Role: "explore"},
		},
		Runner: func(ctx context.Context, m meeting.MeetingMember, prompt string, runCtx *meeting.MemberRunContext) (meeting.MemberRunResult, error) {
			if m.Kind == meeting.MemberKindACP {
				return session.Run(ctx, m, prompt, runCtx)
			}
			return meeting.MemberRunResult{Body: "原生汇报", ProcessLog: "SECRET-NATIVE"}, nil
		},
	})
	if err != nil {
		t.Fatalf("NewMeetingRoom: %v", err)
	}
	permissionEvents := []string{}
	mu := &sync.Mutex{}
	room.On(func(event meeting.MeetingEvent) {
		if event.Type == "permission" {
			mu.Lock()
			permissionEvents = append(permissionEvents, event.Request.ID)
			mu.Unlock()
			// 未知选项不得批准任何东西。
			if room.ResolvePermission(event.Request.ID, stringPtr("bogus")) {
				t.Errorf("bogus option should not resolve")
			}
			if !room.ResolvePermission(event.Request.ID, stringPtr("allow-once")) {
				t.Errorf("allow-once should resolve")
			}
		}
	})
	if err := room.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	mu.Lock()
	gotEvents := append([]string(nil), permissionEvents...)
	mu.Unlock()
	if len(gotEvents) != 1 {
		t.Fatalf("permission events = %v", gotEvents)
	}
	snapshot := room.Snapshot()
	bodies := make([]string, 0, len(snapshot.Messages))
	for _, message := range snapshot.Messages {
		bodies = append(bodies, message.Body)
	}
	joined := strings.Join(bodies, "\n")
	if !strings.Contains(joined, "external member synced body only") {
		t.Fatalf("bodies = %q", joined)
	}
	if strings.Contains(joined, "SECRET") {
		t.Fatalf("bodies leaked secret: %q", joined)
	}
	foundFinding := false
	for _, f := range snapshot.Board.Findings {
		if f == "external member synced body only" {
			foundFinding = true
		}
	}
	if !foundFinding {
		t.Fatalf("findings = %v", snapshot.Board.Findings)
	}
	if log, _ := room.ProcessLogOf("ext"); !strings.Contains(log, "SECRET-TOOL") {
		t.Fatalf("process log = %q", log)
	}
	ledger := room.ContextLedger("next")
	if len(ledger) != 2 {
		t.Fatalf("ledger = %+v", ledger)
	}
	for _, entry := range ledger {
		if entry.SyncedBytes <= 0 {
			t.Fatalf("ledger entry = %+v", entry)
		}
	}
	contextText := room.ContextFor(snapshot.Members[0], "next")
	if strings.Contains(contextText, "SECRET") {
		t.Fatalf("context leaked secret: %q", contextText)
	}
	session.Dispose()
}

func TestRoomExternalMemberFailureExplicit(t *testing.T) {
	room, err := meeting.NewMeetingRoom(meeting.MeetingRoomOptions{
		Topic:   "失败明示",
		Members: []meeting.MeetingRoomMemberOption{{ID: "a", Name: "甲", Role: "explore"}},
		Runner: func(ctx context.Context, m meeting.MeetingMember, prompt string, runCtx *meeting.MemberRunContext) (meeting.MemberRunResult, error) {
			return meeting.MemberRunResult{}, errors.New("provider exploded")
		},
	})
	if err != nil {
		t.Fatalf("NewMeetingRoom: %v", err)
	}
	if err := room.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	snapshot := room.Snapshot()
	if snapshot.Members[0].Status != meeting.MemberStatusFailed {
		t.Fatalf("status = %s", snapshot.Members[0].Status)
	}
	if snapshot.Members[0].Failure != "provider exploded" {
		t.Fatalf("failure = %q", snapshot.Members[0].Failure)
	}
	found := false
	for _, m := range snapshot.Messages {
		if strings.Contains(m.Body, "provider exploded") {
			found = true
		}
	}
	if !found {
		t.Fatalf("failure message missing")
	}
}
